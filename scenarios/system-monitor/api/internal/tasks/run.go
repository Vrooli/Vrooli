package tasks

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/schedule"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
)

const (
	turnEvery    = 5 * time.Second
	turnPatience = 20 * time.Second
	rentalsEvery = 30 * time.Second
)

// Run keeps tasks moving until ctx ends: it sends what waits for a computer
// that is back, follows what runs, and plans the next rounds.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(turnEvery)
	defer ticker.Stop()
	var rentals time.Time
	for {
		turn, stop := context.WithTimeout(ctx, turnPatience)
		// A person waits for what goes on when its computer is back.
		rests, _ := s.db.rests(turn)
		if len(rests) > 0 || time.Since(rentals) >= rentalsEvery {
			rentals = time.Now()
			s.FollowRentals(turn)
		}
		s.Turn(turn)
		stop()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.wake:
		}
	}
}

// Turn looks at every unfinished run once.
func (s *Service) Turn(ctx context.Context) {
	s.turnFiles(ctx)
	open, err := s.db.runsWhere(ctx, `phase <> 'settled'`)
	if err != nil {
		warn("tasks could not be read", err)
		return
	}
	if len(open) == 0 {
		return
	}
	// One computer that is slow to answer holds up only its own tasks.
	var wg sync.WaitGroup
	for _, group := range byPlace(open) {
		wg.Go(func() {
			answers, _ := s.ask(ctx, group, false)
			for _, a := range answers {
				s.take(ctx, a, group)
			}
			for _, r := range group {
				if err := s.holding(ctx, r, func(t *task, r *run) error { return s.advance(ctx, t, r) }); err != nil && !errors.Is(err, errAway) {
					warn("a task did not move on", err, "task", r.TaskID)
				}
			}
		})
	}
	wg.Wait()
}

func byPlace(runs []*run) [][]*run {
	var out [][]*run
	for _, r := range runs {
		if i := slices.IndexFunc(out, func(group []*run) bool { return group[0].Place.same(r.Place) }); i >= 0 {
			out[i] = append(out[i], r)
			continue
		}
		out = append(out, []*run{r})
	}
	return out
}

// holding does something with an unfinished run while nothing else changes its
// task. A task that is busy is left for the next look. A replaced run waits its
// turn instead: the run that took its place is on another computer, is looked at
// at the same time, and must not keep it from being ended.
func (s *Service) holding(ctx context.Context, seen *run, do func(*task, *run) error) error {
	mu := s.lock(seen.TaskID)
	if seen.Wanted == superseded {
		mu.Lock()
	} else if !mu.TryLock() {
		return nil
	}
	defer mu.Unlock()
	return s.asItIs(ctx, seen, do)
}

// asItIs does something with an unfinished run as it is stored now. The caller
// holds the task's lock.
func (s *Service) asItIs(ctx context.Context, seen *run, do func(*task, *run) error) error {
	runs, err := s.db.runsWhere(ctx, `id = ? AND phase <> 'settled'`, seen.ID)
	if err != nil || len(runs) == 0 {
		return err
	}
	r := runs[0]
	t, err := s.db.task(ctx, r.TaskID)
	if err != nil {
		return err
	}
	return do(t, r)
}

// advance does the next thing a run needs.
func (s *Service) advance(ctx context.Context, t *task, r *run) error {
	if !r.Place.joined() {
		return nil
	}
	if r.Wanted == superseded {
		if _, err := s.node(ctx, r.Place); errors.Is(err, errGone) {
			// It can never be told. The other run has its place already.
			return s.db.save(ctx, s.now(), s.settle(t, r))
		}
		return s.endReplaced(ctx, t, r)
	}
	if _, err := s.node(ctx, r.Place); errors.Is(err, errGone) {
		left := false
		if r.Wanted != cancel {
			if rests, err := s.resting(ctx, r.Place); err != nil || rests {
				return err // It is parked, so it comes back.
			}
			if back, err := s.rejoined(ctx, r.Place); err != nil || back {
				return err // The next look finds it.
			}
			// Lost or meant decides whether it starts over, so that has to be known.
			if left, err = s.departed(ctx, r.Place, nil); err != nil {
				return err
			}
		}
		return s.evacuate(ctx, t, r, left)
	}
	switch {
	case r.Wanted == cancel:
		return s.callOff(ctx, t, r)
	case r.Wanted == startOver:
		return s.interrupt(ctx, t, r)
	case r.Phase == sent && r.Job.GetState() != string(schedule.StateRunning) && !t.Canceled:
		if no := s.allowed(ctx, t.Who, r.Place, lately); no != nil {
			return s.standDown(ctx, t, r, no)
		}
	case r.Phase == waiting && s.now().Sub(latest(r.TriedAt, r.ObservedAt)) >= sendAgain:
		var refused *Refusal
		if err := s.send(ctx, t, r); !errors.As(err, &refused) {
			return err
		}
	}
	return nil
}

// evacuate deals with a computer that is gone for good. What was planned there
// goes to a free computer where it fits, or back to waiting for one. It is
// never sent somewhere that costs money. What ran there is lost, unless it was
// a rental that ended: that was meant, so the task waits and starts over. It
// does so on the computer that took over from its rental, or else where a person
// says, as does a task whose rental never got going.
func (s *Service) evacuate(ctx context.Context, t *task, r *run, ended bool) error {
	if r.Wanted == superseded {
		// Its server is gone, and its run with it.
		return s.db.save(ctx, s.now(), s.settle(t, r))
	}
	why := t.Place.Name + " is no longer connected"
	if ended {
		var err error
		if why, err = s.whyEnded(ctx, r.Place, t.Place.Name); err != nil {
			return err
		}
	}
	if t.Approval != "" && t.repeats() && !t.Canceled && !r.began() {
		// The next round gets its own computer again.
		r.Refusal = why
		return s.db.save(ctx, s.now(), s.settle(t, r))
	}
	next, moved, err := s.successor(ctx, r.Place)
	if err != nil {
		return err
	}
	switch r.Phase = settled; {
	case !r.began():
		r.Wanted = withdraw
	case ended || r.Wanted == cancel:
		r.Job.State, r.Job.Reason = string(schedule.StateCanceled), why
	default:
		r.Job.State, r.Job.FailureKind, r.Job.Reason = string(schedule.StateFailed), string(schedule.FailureLeaseLost), why
	}
	v := saving{task: t, runs: []*run{r}}
	if t.Approval != "" && t.repeats() && !t.Canceled {
		return s.db.save(ctx, s.now(), s.plannedAfter(t, r, v))
	}
	if t.Canceled || r.began() && !ended && !t.repeats() && !t.Spec.GetAlwaysOn() {
		return s.db.save(ctx, s.now(), v)
	}
	if moved {
		return s.db.save(ctx, s.now(), s.movedTo(t, r, next, v))
	}
	t.Place, t.OperationID, t.OperationState = Place{}, "", 0
	r.Refusal = why
	broken, err := s.interrupted(ctx, r)
	if err != nil {
		return err
	}
	if ended && (r.began() || broken || !r.Place.joined()) {
		return s.db.save(ctx, s.now(), v)
	}
	start, round := r.Start, r.Round
	if r.began() && t.repeats() {
		if next := s.nextRound(t, r, latest(s.now(), r.Round)); next != nil {
			start, round = next.Start, next.Round
		}
	}
	who := Caller{Who: t.Who}
	placements, err := s.Places(ctx, who, &tasksv1.FindPlacesRequest{Spec: t.Spec, TaskId: t.ID})
	if err != nil {
		warn("no other computer could be looked for", err, "task", t.ID)
	}
	for _, p := range placements {
		if !p.GetSuggested() || p.GetRentalChange() != nil || p.GetOffer() != nil {
			continue
		}
		if t.Place, err = s.place(ctx, who, p.GetId()); err == nil {
			v.runs = append(v.runs, s.newRun(t, r, start, round))
		}
	}
	return s.db.save(ctx, s.now(), v)
}

// nameComputers keeps Compute Manager's id for each node, so work found in a
// rented computer's queue is listed under its rental, and which are parked. It
// returns what it read.
func (s *Service) nameComputers(ctx context.Context) ([]*computersv1.Computer, error) {
	asked := s.now()
	list, err := s.compute.Computers(ctx, Caller{})
	if err != nil {
		s.mu.Lock()
		s.unlistedAt = asked
		s.mu.Unlock()
		return nil, err
	}
	names, parked := map[string]string{}, map[string]string{}
	for _, c := range list {
		switch c.GetState() {
		case computersv1.ComputerState_COMPUTER_STATE_PARKING:
			parked[c.GetId()] = "being parked"
		case computersv1.ComputerState_COMPUTER_STATE_PARKED:
			parked[c.GetId()] = "parked"
		case computersv1.ComputerState_COMPUTER_STATE_RETURNING:
			parked[c.GetId()] = "coming back"
		}
		if c.GetNodeId() != "" {
			names[c.GetNodeId()] = c.GetId()
		}
	}
	s.mu.Lock()
	if !asked.Before(s.listedAt) { // An answer that took long may be the older one.
		s.computers, s.parked, s.list, s.listedAt = names, parked, list, asked
	}
	s.mu.Unlock()
	return list, nil
}
