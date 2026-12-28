package foldercarry

import (
	"context"
	"errors"
	"time"

	"github.com/vrooli/api-core/folders"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
)

const (
	reportEvery  = 2 * time.Second
	measureEvery = 5 * time.Minute
	// rescans is how often a folder that keeps changing is read again.
	rescans = 3
	// defaultCheckPeer is how often two nodes try each other while they wait.
	defaultCheckPeer = time.Minute
	// defaultRetryLeaving is the pause between rounds when nobody can take a
	// folder.
	defaultRetryLeaving = 15 * time.Second
)

func (c *Carrier) work(ctx context.Context, j *job) {
	r := j.snapshot()
	allowed, end := c.allowed(ctx, r.Path)
	defer end()
	var err error
	switch {
	case r.Action == channelv1.FolderAction_FOLDER_ACTION_TAKE:
		err = c.take(ctx, allowed, j)
	case r.Action == channelv1.FolderAction_FOLDER_ACTION_HOLD:
		err = c.hold(ctx, allowed, j)
	default:
		err = c.give(ctx, allowed, j)
	}
	if err == nil || ctx.Err() != nil {
		return
	}
	c.logger.Printf("folders: %s stopped: %v", r.ID, err)
	if lostRight(err) {
		c.giveUp(j, err)
		return
	}
	report := refusalReport(err)
	report.Done = j.moved.Load()
	c.tell(ctx, r.ID, report)
}

// progress reports movement now and then. It never delays the movement.
func (c *Carrier) progress(ctx context.Context, j *job) func(int64) {
	id := j.snapshot().ID
	var last time.Time
	latest := make(chan int64, 1)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case done := <-latest:
				attempt, cancel := context.WithTimeout(ctx, 10*time.Second)
				_ = c.control.Report(attempt, id, folders.Report{State: folders.ReportMoving, Done: done})
				cancel()
			}
		}
	}()
	gate := make(chan struct{}, 1)
	return func(done int64) {
		j.moved.Store(done)
		select {
		case gate <- struct{}{}:
			defer func() { <-gate }()
		default:
			return
		}
		if time.Since(last) < reportEvery {
			return
		}
		last = time.Now()
		select {
		case latest <- done:
		default:
		}
	}
}

// take collects a folder from the control plane while that is allowed.
func (c *Carrier) take(ctx, allowed context.Context, j *job) error {
	r := j.snapshot()
	if r.Done == "" {
		if allowed.Err() != nil {
			return context.Cause(allowed)
		}
		receiver, err := folders.OpenReceiver(r.ID, *r.Description, folders.Destination{Path: r.Path, IfThere: r.IfThere}, c.rooms)
		if err != nil {
			return err
		}
		j.mu.Lock()
		j.receiver = receiver
		j.mu.Unlock()
		moving, stop := context.WithCancel(ctx)
		err = c.control.Pull(allowed, r.ID, receiver, folders.DefaultPatience, c.progress(moving, j))
		stop()
		if err != nil {
			if allowed.Err() != nil {
				return context.Cause(allowed)
			}
			if folders.Final(err) {
				_ = receiver.Discard()
			}
			return err
		}
		r.Done = receiver.Placed()
		// Only a new folder of this agent's own is marked. One that took the
		// place of another, or the whole files folder, is never removed.
		if r.IfThere != folders.IfThereReplace && r.Done != c.filesDir && beneath(c.filesDir, r.Done) {
			if err := folders.Mark(r.Done, r.ID); err != nil {
				c.logger.Printf("folders: %s stays unmarked: %v", r.Done, err)
			}
		}
		if err := c.update(j, func(x *record) { x.Done = r.Done }); err != nil {
			return err
		}
		if err := receiver.Discard(); err != nil {
			c.logger.Printf("folders: clear the stage of %s: %v", r.ID, err)
		}
	}
	c.tell(ctx, r.ID, folders.Report{State: folders.ReportPlaced, Path: r.Done, Done: r.Description.Bytes})
	return nil
}

// give sends a folder home, now or when it has to leave. This computer's own
// folder is only read while allowed lasts. What home had by then may be all it
// needs, so an order that was being sent still hears how it ends.
func (c *Carrier) give(ctx, allowed context.Context, j *job) error {
	c.listenIfNeeded()
	if j.snapshot().Path == "" {
		allowed = ctx // Another computer's files, and maybe the only copy.
	}
	changes := 0
	for {
		r := j.snapshot()
		if r.Given {
			return nil
		}
		if !r.Asked {
			if err := c.waitToLeave(allowed, j); err != nil {
				return err
			}
		}
		err := c.leave(ctx, allowed, j)
		if err == nil {
			return c.update(j, func(x *record) { x.Given = true })
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if lostRight(err) {
			return err
		}
		if changes++; folders.ReasonOf(err) == folders.ReasonChanged && changes < rescans && r.Path != "" {
			j.release()
			continue
		}
		if folders.Final(err) {
			if !c.now().Before(r.LeaveAt) || r.Action == channelv1.FolderAction_FOLDER_ACTION_HOLD {
				return err
			}
			// Home refused it for now, but it still has to leave later.
			c.tell(ctx, r.ID, refusalReport(err))
			if err := c.update(j, func(x *record) { x.Asked = false }); err != nil {
				return err
			}
			j.release()
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(c.retryLeaving):
		}
	}
}

// waitToLeave keeps the order current until its time, or until it is asked for.
func (c *Carrier) waitToLeave(ctx context.Context, j *job) error {
	r := j.snapshot()
	for {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		c.tryPeer(ctx, j)
		c.reportStanding(ctx, j, nil)
		left := r.LeaveAt.Sub(c.now())
		if left <= 0 {
			return nil
		}
		select {
		case <-ctx.Done():
		case <-j.wake:
		case <-time.After(min(left, c.checkPeer)):
		}
	}
}

// leave makes one round: home first, then the other node if the time has come
// and home does not answer.
func (c *Carrier) leave(ctx, allowed context.Context, j *job) error {
	r := j.snapshot()
	if err := c.prepare(allowed, j); err != nil {
		return err
	}
	j.mu.Lock()
	source, offer := j.source, *j.record.Offer
	j.mu.Unlock()
	patience := folders.DefaultPatience
	patience.GiveUp = c.away
	moving, stop := context.WithCancel(ctx)
	err := c.control.Push(ctx, r.ID, source, offer, patience, c.progress(moving, j))
	stop()
	if err == nil {
		c.noteHome(j.snapshot())
		return nil
	}
	if !homeCannot(err) || r.Action != channelv1.FolderAction_FOLDER_ACTION_GIVE_LATER || r.Peer == nil || c.now().Before(r.LeaveAt) || allowed.Err() != nil {
		return err
	}
	j.mu.Lock()
	j.alone = true
	taken := j.record.Given
	j.mu.Unlock()
	if taken {
		return nil // The other node collected it meanwhile.
	}
	if c.tryPeer(ctx, j); j.reachable() == "" {
		return folders.ErrNotAnswering
	}
	c.logger.Printf("folders: home does not answer; %s goes to %s", r.ID, r.Peer.NodeID)
	if peerErr := c.peerClient(j).Push(ctx, r.ID, source, offer, patience, nil); peerErr != nil {
		c.logger.Printf("folders: %s did not take %s: %v", r.Peer.NodeID, r.ID, peerErr)
		return folders.ErrNotAnswering // Either of them may still come round.
	}
	return nil
}

// sizeOf is how large the folder that has to leave is. It grows while work
// runs, so it is measured again now and then.
func (c *Carrier) sizeOf(ctx context.Context, j *job) *int64 {
	r := j.snapshot()
	j.mu.Lock()
	size, fresh := j.size, c.now().Sub(j.sizedAt) < measureEvery
	j.mu.Unlock()
	if r.Path == "" || size != nil && fresh {
		return size
	}
	measured, err := folders.Measure(ctx, r.Path, c.leaveOut(ctx, r)...)
	if err != nil {
		return nil // Leaving will say what is wrong.
	}
	j.mu.Lock()
	j.size, j.sizedAt = &measured, c.now()
	j.mu.Unlock()
	return &measured
}

// homeCannot reports whether another computer could do what home did not:
// home is silent, or has no space.
func homeCannot(err error) bool {
	reason := folders.ReasonOf(err)
	return !folders.Final(err) || reason == folders.ReasonNoRoom || reason == folders.ReasonCannotWrite
}

// prepare reads the folder and signs its description, or reuses what is held.
func (c *Carrier) prepare(ctx context.Context, j *job) error {
	j.mu.Lock()
	r, ready := j.record, j.source != nil
	j.mu.Unlock()
	if ready {
		return nil
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	folder := r.Path
	if folder == "" {
		folder = r.Done
	}
	if folder == "" || r.Path == "" && r.Offer == nil {
		return folders.Refuse(folders.ReasonMissing, "this computer holds nothing for that transfer")
	}
	if r.Path != "" {
		began := c.now().UTC()
		d, left, err := folders.Scan(ctx, folder, c.workDir(r.ID), c.leaveOut(ctx, r)...)
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if err != nil {
			return err
		}
		r.Offer = &folders.Offer{Description: d, LeftOut: left, Signature: c.credential.SignFolderOffer(folders.SignedPayload(r.ID, d))}
		if err := c.update(j, func(x *record) { x.Offer, x.ReadAt = r.Offer, began }); err != nil {
			return err
		}
	}
	source, err := folders.OpenSource(folder, c.workDir(r.ID), r.Offer.Description)
	if err != nil {
		return err
	}
	if r.Path != "" {
		source.Guard(func() error { return c.mayRead(r.Path) })
	}
	j.mu.Lock()
	j.source = source
	j.mu.Unlock()
	return nil
}

// hold keeps a place for another node's folder while that is allowed, and keeps
// a folder that came until the control plane has it.
func (c *Carrier) hold(ctx, allowed context.Context, j *job) error {
	c.listenIfNeeded()
	for !j.arrived(allowed.Err() != nil) {
		if allowed.Err() != nil {
			return context.Cause(allowed)
		}
		r := j.snapshot()
		c.tryPeer(allowed, j)
		room, err := c.rooms.Check(c.waitingDir(r.ID), r.ExpectBytes)
		if err != nil {
			return err
		}
		c.reportStanding(allowed, j, &room)
		wait := c.checkPeer
		if left := r.LeaveAt.Sub(c.now()); left > 0 {
			wait = min(wait, left)
		} else {
			wait = c.retryLeaving
			if err := c.fetchFromPeer(ctx, allowed, j); err != nil && allowed.Err() == nil && folders.ReasonOf(err) != folders.ReasonNotReady {
				c.logger.Printf("folders: %s cannot be collected yet: %v", r.ID, err)
			}
			if j.snapshot().Done != "" {
				continue
			}
		}
		select {
		case <-allowed.Done():
		case <-j.wake:
		case <-time.After(wait):
		}
	}
	r := j.snapshot()
	c.tell(ctx, r.ID, folders.Report{State: folders.ReportHeld, Path: r.Done, Done: r.Offer.Description.Bytes, Offer: r.Offer, Settings: r.Settings})
	if r.Asked {
		return c.give(ctx, allowed, j)
	}
	return nil
}

// fetchFromPeer collects the folder when this node can reach the other one but
// not the reverse, as when this one is behind a home router.
func (c *Carrier) fetchFromPeer(ctx, allowed context.Context, j *job) error {
	if j.reachable() == "" {
		return folders.ErrNotAnswering
	}
	r, client := j.snapshot(), c.peerClient(j)
	offer, err := client.Offered(allowed, r.ID)
	if err != nil {
		return err
	}
	receiver, err := c.receiveFrom(j, offer)
	if err != nil {
		return err
	}
	patience := folders.DefaultPatience
	patience.GiveUp = c.away
	if err := client.Pull(allowed, r.ID, receiver, patience, nil); err != nil {
		return err
	}
	if err := c.keepHeld(j); err != nil {
		return err
	}
	return client.Report(ctx, r.ID, folders.Report{State: folders.ReportPlaced})
}

// arrived reports whether the folder it holds a place for is here whole. If not
// and last is set, nothing more is let in, so that the answer stays true.
func (j *job) arrived(last bool) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.over = j.over || last && j.record.Done == ""
	return j.record.Done != ""
}

// keepHeld records a folder that was read back here, before anyone is told.
func (c *Carrier) keepHeld(j *job) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.record.Done != "" {
		return nil
	}
	if j.over {
		return errStopped
	}
	if j.receiver == nil || j.receiver.Placed() == "" {
		return folders.Refuse(folders.ReasonNotReady, "the folder is still arriving")
	}
	if err := j.receiver.KeepIndex(c.workDir(j.record.ID)); err != nil {
		return err
	}
	j.record.Done = j.receiver.Placed()
	if err := c.save(j.record); err != nil {
		j.record.Done = ""
		return err
	}
	if err := j.receiver.Discard(); err != nil {
		c.logger.Printf("folders: clear the stage of %s: %v", j.record.ID, err)
	}
	j.poke()
	return nil
}

// reportStanding tells the control plane how an order for later stands. It is
// worth one try: the next round repeats it.
func (c *Carrier) reportStanding(ctx context.Context, j *job, room *folders.Room) {
	r := j.snapshot()
	standing := &folders.Standby{Reaches: j.reachable() != "", Room: room}
	c.mu.Lock()
	if c.server != nil {
		standing.Port, standing.Addresses = c.server.port, c.server.addresses()
	}
	c.mu.Unlock()
	attempt, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := c.control.Report(attempt, r.ID, folders.Report{State: folders.ReportArmed, Settings: r.Settings, Standby: standing, Size: c.sizeOf(ctx, j)}); err != nil && !errors.Is(err, context.Canceled) {
		c.logger.Printf("folders: home did not hear how %s stands: %v", r.ID, err)
	}
}
