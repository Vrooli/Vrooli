package artifacts

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/vrooli/api-core/folders"
)

// FolderDesk answers the nodes' own requests. The caller has proved which node
// it is; here it is checked that the transfer is its business.
type FolderDesk struct{ service *FolderService }

var _ folders.Desk = FolderDesk{}

func (s *FolderService) Desk() FolderDesk { return FolderDesk{s} }

type callerAddress struct{}

// WithCallerAddress notes where a node's request came from, which is one of
// the places another node may reach it.
func WithCallerAddress(ctx context.Context, host string) context.Context {
	return context.WithValue(ctx, callerAddress{}, host)
}

func (d FolderDesk) transfer(ctx context.Context, caller, id string, direction FolderDirection) (FolderTransfer, error) {
	t, err := d.service.cfg.Repository.Get(ctx, id)
	if errors.Is(err, ErrFolderTransferNotFound) {
		return t, folders.Refuse(folders.ReasonNotKnown, "there is no such transfer")
	}
	if err != nil {
		return t, err
	}
	if t.Direction != direction || caller != t.NodeID && caller != t.StandbyID && caller != t.HeldBy {
		return t, folders.Refuse(folders.ReasonNotKnown, "there is no such transfer")
	}
	return t, nil
}

// Source serves the folder being sent.
func (d FolderDesk) Source(ctx context.Context, caller, id string) (*folders.Source, error) {
	t, err := d.transfer(ctx, caller, id, FolderSend)
	if err != nil {
		return nil, err
	}
	if t.State != FolderSending {
		return nil, folders.Refuse(folders.ReasonCancelled, "this transfer is over")
	}
	live := d.service.of(id)
	live.mu.Lock()
	defer live.mu.Unlock()
	if err := d.withinLimit(ctx, caller, t, live); err != nil {
		return nil, err
	}
	if live.scanning || t.Description == nil {
		return nil, folders.Refuse(folders.ReasonNotReady, "the folder is being read")
	}
	live.saidAt = d.service.cfg.Now()
	if live.source == nil {
		if live.source, err = folders.OpenSource(t.Here, d.service.workDir(id), *t.Description); err != nil {
			return nil, err
		}
	}
	return live.source, nil
}

func (d FolderDesk) Offered(context.Context, string, string) (folders.Offer, error) {
	return folders.Offer{}, folders.Refuse(folders.ReasonNotKnown, "the signed command describes the folder")
}

// Open accepts a folder that comes home, from the node it was on or from the
// one that held it.
func (d FolderDesk) Open(ctx context.Context, caller, id string, offer folders.Offer) (folders.Progress, error) {
	t, err := d.transfer(ctx, caller, id, FolderReturn)
	if err != nil {
		return folders.Progress{}, err
	}
	if done, over, err := over(t); over {
		return done, err
	}
	if !ed25519.Verify(t.NodeKey, folders.SignedPayload(id, offer.Description), offer.Signature) {
		return folders.Progress{}, folders.Refuse(folders.ReasonNotAllowed, "the folder is not signed by the computer it should come from")
	}
	live, digest := d.service.of(id), offer.Description.Digest()
	live.mu.Lock()
	if err := d.withinLimit(ctx, caller, t, live); err != nil {
		live.mu.Unlock()
		return folders.Progress{}, err
	}
	if live.receiver != nil && live.digest != digest {
		if live.from == t.NodeID && caller != t.NodeID {
			live.mu.Unlock()
			return folders.Progress{}, folders.Refuse(folders.ReasonNotReady, "the computer itself is sending a newer version")
		}
		err = live.receiver.Discard()
		live.receiver, live.done = nil, 0
	}
	if err == nil && live.receiver == nil {
		live.receiver, err = folders.OpenReceiver(id, offer.Description, folders.Destination{Path: t.Here, IfThere: t.IfThere}, d.service.cfg.Rooms)
		if err != nil {
			live.receiver = nil // Not a typed nil: the next offer starts over.
		} else {
			live.digest, live.from = digest, caller
		}
	}
	live.saidAt = d.service.cfg.Now()
	live.mu.Unlock()
	if err != nil {
		return folders.Progress{}, err
	}
	if _, err := d.service.change(ctx, id, func(t *FolderTransfer) error {
		if !t.State.Settled() {
			t.set(FolderReturning, "", "")
			t.Description, t.LeftOut = &offer.Description, offer.LeftOut
		}
		return nil
	}); err != nil {
		return folders.Progress{}, err
	}
	return d.Progress(ctx, caller, id)
}

// over answers for a transfer that is settled.
func over(t FolderTransfer) (folders.Progress, bool, error) {
	switch {
	case t.State == FolderHome:
		return folders.Progress{Stage: folders.StagePlaced, Done: t.Description.Bytes}, true, nil
	case t.State.Settled():
		return folders.Progress{}, true, folders.Refuse(folders.ReasonCancelled, "this transfer is over")
	}
	return folders.Progress{}, false, nil
}

func (d FolderDesk) Receiver(ctx context.Context, caller, id string) (*folders.Receiver, error) {
	t, err := d.transfer(ctx, caller, id, FolderReturn)
	if err != nil {
		return nil, err
	}
	if _, over, err := over(t); over && err != nil {
		return nil, err
	}
	live := d.service.of(id)
	live.mu.Lock()
	defer live.mu.Unlock()
	if err := d.withinLimit(ctx, caller, t, live); err != nil {
		return nil, err
	}
	if live.receiver == nil {
		// It may have ended since it was looked up.
		if t, err = d.transfer(ctx, caller, id, FolderReturn); err != nil {
			return nil, err
		}
		if t.Description == nil || t.State.Settled() {
			return nil, folders.Refuse(folders.ReasonNotReady, "nothing was offered")
		}
		// This computer restarted. What is staged on disk still counts.
		receiver, err := folders.OpenReceiver(id, *t.Description, folders.Destination{Path: t.Here, IfThere: t.IfThere}, d.service.cfg.Rooms)
		if err != nil {
			return nil, err
		}
		live.receiver, live.digest, live.from = receiver, t.Description.Digest(), caller
	}
	live.saidAt = d.service.cfg.Now()
	return live.receiver, nil
}

func (d FolderDesk) Progress(ctx context.Context, caller, id string) (folders.Progress, error) {
	t, err := d.transfer(ctx, caller, id, FolderReturn)
	if err != nil {
		return folders.Progress{}, err
	}
	if done, over, err := over(t); over {
		return done, err
	}
	receiver, err := d.Receiver(ctx, caller, id)
	if err != nil {
		return folders.Progress{}, err
	}
	progress, err := receiver.Answer()
	if err != nil {
		return progress, err
	}
	d.service.of(id).heard(d.service.cfg.Now(), progress.Done)
	if progress.Stage != folders.StagePlaced {
		return progress, nil
	}
	// The computer it came from may be deleted once it hears "placed", so this
	// is written down before it is said.
	if _, err := d.service.arrived(ctx, id, receiver.Placed()); err != nil {
		return folders.Progress{}, err
	}
	d.soon(id)
	return progress, nil
}

func (d FolderDesk) Finish(ctx context.Context, caller, id string) (folders.Progress, error) {
	t, err := d.transfer(ctx, caller, id, FolderReturn)
	if err != nil {
		return folders.Progress{}, err
	}
	if done, over, err := over(t); over {
		return done, err
	}
	receiver, err := d.Receiver(ctx, caller, id)
	if err != nil {
		return folders.Progress{}, err
	}
	receiver.FinishSoon(d.service.context())
	return d.Progress(ctx, caller, id)
}

// soon goes on with a transfer after this request has been answered.
func (d FolderDesk) soon(id string) {
	d.service.of(id).allowPush()
	d.goOn(id)
}

// goOn is soon without repeating what the nodes were just told.
func (d FolderDesk) goOn(id string) {
	go func() {
		ctx := d.service.context()
		if err := d.service.advance(ctx, id); err != nil && ctx.Err() == nil {
			d.service.cfg.Logger.Printf("folders: %s: %v", id, err)
		}
	}()
}

func (d FolderDesk) Report(ctx context.Context, caller, id string, report folders.Report) error {
	// A node that is told to let go ends its own requests. What it had said by
	// then still counts.
	ctx = context.WithoutCancel(ctx)
	t, err := d.service.cfg.Repository.Get(ctx, id)
	if errors.Is(err, ErrFolderTransferNotFound) {
		return folders.Refuse(folders.ReasonNotKnown, "there is no such transfer")
	}
	if err != nil {
		return err
	}
	if report.State == folders.ReportForgotten {
		return d.forgotten(ctx, caller, t, report)
	}
	if caller != t.NodeID && caller != t.StandbyID && caller != t.HeldBy {
		return folders.Refuse(folders.ReasonNotKnown, "there is no such transfer")
	}
	now := d.service.cfg.Now().UTC()
	if t.State.Settled() {
		if t.State != FolderFailed || report.State != folders.ReportPlaced {
			return d.removed(ctx, caller, t, report)
		}
	} else {
		d.service.of(id).heard(now, report.Done)
	}
	if report.State == folders.ReportArmed && caller == t.StandbyID {
		if node, err := d.service.node(ctx, caller); err != nil || !node.takesFiles() {
			return err // It agrees, but the person who joined it did not.
		}
	}
	again := false
	if report.State == folders.ReportMoving {
		return nil
	}
	_, err = d.service.change(ctx, id, func(t *FolderTransfer) error {
		if report.State == folders.ReportPlaced {
			again = t.Direction == FolderSend && caller == t.NodeID && t.placedThere(report.Path, now)
			return nil
		}
		if t.State.Settled() {
			return nil
		}
		switch report.State {
		case folders.ReportRefused:
			again = refused(t, caller, report, d.service)
		case folders.ReportArmed:
			if caller == t.NodeID && t.heldBack() {
				return nil // It has yet to hear of the limit, or that it is lifted.
			}
			again = armed(t, caller, standingOf(ctx, report, now))
			if caller == t.NodeID && t.State == FolderWaiting && t.Reason == folders.ReasonNotAllowed {
				t.set(FolderWaiting, ReasonPrepared, "") // It is allowed again.
			}
			if caller == t.NodeID && report.Size != nil {
				t.Size, t.MeasuredAt = *report.Size, now
				if t.Size > t.ExpectBytes {
					// The other computer keeps room for what was expected and
					// refuses much more, so it has to know.
					t.ExpectBytes = t.Size + t.Size/4
					t.Settings++
					again = true
				}
			}
		case folders.ReportHeld:
			again = d.held(t, caller, report)
		}
		return nil
	})
	if err == nil && again {
		d.soon(id)
	}
	return err
}

func (d FolderDesk) forgotten(ctx context.Context, caller string, t FolderTransfer, report folders.Report) error {
	if !slices.Contains(t.Forget, caller) {
		return nil
	}
	left := ""
	if t.Direction == FolderSend && caller == t.NodeID && report.Refusal != nil {
		// A folder that the send was to replace could not go back there. If that
		// is why it failed, it is said already.
		if text := plainText(report.Refusal.Detail); text != "" && !strings.Contains(t.Detail, text) {
			left = "On " + d.service.NodeName(ctx, caller) + ": " + text
		}
	}
	t, err := d.service.change(ctx, t.ID, func(t *FolderTransfer) error {
		if left != "" && slices.Contains(t.Forget, caller) {
			t.Detail = strings.TrimSpace(t.Detail + " " + left)
		}
		t.Forget = slices.DeleteFunc(t.Forget, func(n string) bool { return n == caller })
		return nil
	})
	if err == nil && len(t.Forget) == 0 {
		d.soon(t.ID)
	}
	return err
}

// plainText makes one short line of what another computer wrote. The middle goes
// first: such a text begins with what happened and ends with a path.
func plainText(text string) string {
	const most = 1000
	line := []rune(strings.Join(strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsPrint(r) || r == unicode.ReplacementChar
	}), " "))
	if len(line) > most {
		line = slices.Concat(line[:most/2], []rune(" … "), line[len(line)-most/2:])
	}
	return strings.TrimSpace(string(line))
}

// removed hears whether the folder a transfer made is gone from its node.
func (d FolderDesk) removed(ctx context.Context, caller string, t FolderTransfer, report folders.Report) error {
	if !t.removing() || caller != t.NodeID || report.State != folders.ReportRemoved && report.State != folders.ReportRefused {
		return nil
	}
	t, err := d.service.change(ctx, t.ID, func(t *FolderTransfer) error {
		if report.State == folders.ReportRemoved {
			t.RemovedAt, t.StaysBecause = d.service.cfg.Now().UTC(), ""
			return nil
		}
		t.StaysBecause = folders.ReasonCannotWrite
		if report.Refusal != nil {
			t.StaysBecause = report.Refusal.Reason
		}
		return nil
	})
	if err == nil && !t.open() {
		d.service.drop(ctx, t.ID)
	}
	return err
}

// refused records why a node could not do its part, and whether to go on.
func refused(t *FolderTransfer, caller string, report folders.Report, s *FolderService) bool {
	reason, detail := folders.ReasonCannotRead, ""
	if report.Refusal != nil {
		reason, detail = report.Refusal.Reason, report.Refusal.Detail
	}
	switch {
	case t.Direction == FolderSend && reason == folders.ReasonChanged && t.Rescans < folderRescans:
		t.Rescans++
		t.Description = nil
		return true
	case caller != t.NodeID:
		// The other computer's trouble. The files are still where they were.
		if caller == t.HeldBy {
			t.set(FolderWaiting, reason, detail)
			return false
		}
		if reason != folders.ReasonNotAllowed {
			t.StandbySide = nil
			return false
		}
		// Its own word: it takes none, and has none.
		t.refuseStandby(reason, detail)
		t.StandbySide.Settings = 0
		return true
	case t.HeldBy != "":
		return false // The files are safe on the other computer and come from there.
	case !t.LeaveAt.IsZero() && s.cfg.Now().Before(t.LeaveAt):
		// It still leaves at its time, so nothing is lost yet.
		t.Asked = false
		t.set(FolderWaiting, reason, detail)
		return false
	case !t.LeaveAt.IsZero() && t.StandbyID != "" && reason == folders.ReasonNoRoom:
		t.set(FolderWaiting, reason, detail)
		return false
	}
	t.Done = max(t.Done, report.Done)
	t.settle(FolderFailed, reason, detail, s.cfg.Now().UTC())
	return true
}

func standingOf(ctx context.Context, report folders.Report, now time.Time) *Standing {
	side := &Standing{At: now, Settings: report.Settings}
	if report.Standby == nil {
		return side
	}
	side.Reaches, side.Room = report.Standby.Reaches, report.Standby.Room
	if report.Standby.Port == 0 {
		return side
	}
	hosts := report.Standby.Addresses
	// The address it called from, for one whose own interfaces only show a
	// private network.
	if seen, _ := ctx.Value(callerAddress{}).(string); seen != "" && !slices.Contains(hosts, seen) {
		if ip := net.ParseIP(seen); ip != nil && !ip.IsLoopback() {
			hosts = append([]string{seen}, hosts...)
		}
	}
	for _, host := range hosts {
		if len(side.Addresses) < 16 && net.ParseIP(host) != nil {
			side.Addresses = append(side.Addresses, net.JoinHostPort(host, strconv.Itoa(report.Standby.Port)))
		}
	}
	return side
}

// armed keeps a computer's standing. When it can be reached somewhere new, the
// other one has to learn that.
func armed(t *FolderTransfer, caller string, side *Standing) bool {
	kept := &t.NodeSide
	if caller != t.NodeID {
		kept = &t.StandbySide
	}
	var before []string
	again := false
	if *kept != nil {
		before, again = (*kept).Addresses, (*kept).Refused != ""
	}
	*kept = side
	if t.StandbyID == "" || !again && slices.Equal(before, side.Addresses) {
		return side.Settings < t.Settings
	}
	t.Settings++
	return true
}

// held accepts another computer's word that it has the files, if they are
// signed by the computer they came from.
func (d FolderDesk) held(t *FolderTransfer, caller string, report folders.Report) bool {
	if t.Direction != FolderReturn || caller != t.StandbyID || report.Offer == nil ||
		!ed25519.Verify(t.NodeKey, folders.SignedPayload(t.ID, report.Offer.Description), report.Offer.Signature) {
		return false
	}
	if t.HeldBy == caller {
		return false
	}
	t.HeldBy = caller
	t.Description, t.LeftOut = &report.Offer.Description, report.Offer.LeftOut
	t.set(FolderWaiting, ReasonHeld, "")
	return true
}
