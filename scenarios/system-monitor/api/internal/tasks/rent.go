package tasks

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/schedule"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// renting marks a task whose rental was asked for, before Compute Manager
// said yes. It is not a task yet: it becomes one with its computer, or goes.
const renting int32 = -1

func (t *task) renting() bool { return t.OperationState == renting }

// open says its rental can still change without anyone here doing anything.
func (t *task) open() bool {
	switch rentalv1.OperationState(t.OperationState) {
	case rentalv1.OperationState_OPERATION_STATE_HELD, rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER,
		rentalv1.OperationState_OPERATION_STATE_WORKING, rentalv1.OperationState_OPERATION_STATE_RETRYING:
		return true
	}
	return t.OperationID != "" && !t.Place.joined()
}

// planWithRental makes a task and its computer together or not at all. The
// intent is kept first, so an answer that never came is found again by its
// key instead of being paid for twice.
func (s *Service) planWithRental(ctx context.Context, who Caller, t *task, computerID, digest string) (*tasksv1.Task, error) {
	if who.agent() {
		return nil, denied("agents cannot rent a computer yet")
	}
	if s.compute == nil {
		return nil, cannot("Compute Manager is not set up here")
	}
	if !t.renting() {
		t.OperationState = renting
		t.Place = Place{ComputerID: computerID}
		if err := s.db.save(ctx, s.now(), saving{task: t}); err != nil {
			return nil, err
		}
	}
	operation, err := s.compute.Apply(ctx, who, digest, rentalKey(t.Key))
	var refused *Refusal
	if err == nil && operation.GetState() == rentalv1.OperationState_OPERATION_STATE_REFUSED {
		err = &Refusal{Detail: operation.GetReason()}
	}
	if answer := forThePage(err); answer != nil || errors.As(err, &refused) {
		if err := s.db.save(ctx, s.now(), saving{drop: t.ID}); err != nil {
			return nil, err
		}
		if answer != nil {
			return nil, answer
		}
		return nil, cannot("%s", refused.Detail)
	}
	if err != nil {
		return nil, away("Compute Manager did not answer. Press again to see if the computer was rented. It is never rented twice")
	}
	return s.rented(ctx, who, t, operation)
}

// rentedID says whether Compute Manager rents the computer with this id.
const rentalPrefix = "rental:"

// tookNoTasks is Receipt.ended_by of a rental that was only for tasks, and
// could not be made to take any.
const tookNoTasks = "cannot_take_tasks"

func rentedID(computerID string) bool { return strings.HasPrefix(computerID, rentalPrefix) }

func rentalKey(key string) string { return "task:" + key }

// rented turns the intent into the task Compute Manager already knows by id.
func (s *Service) rented(ctx context.Context, who Caller, t *task, operation *rentalv1.Operation) (*tasksv1.Task, error) {
	intent, made := t.ID, *t
	if ids := operation.GetChange().GetRent().GetForTasks().GetTaskIds(); len(ids) == 1 && ids[0] != "" {
		if _, err := s.db.task(ctx, ids[0]); errors.Is(err, errNotFound) {
			made.ID = ids[0]
		}
	}
	made.rentedUnder(operation)
	made.Place = s.rentedPlace(ctx, who, t.Place.ComputerID, operation)
	if intent == made.ID {
		intent = ""
	}
	return s.begin(ctx, who, &made, intent)
}

func (s *Service) rentedPlace(ctx context.Context, who Caller, asked string, operation *rentalv1.Operation) Place {
	id := operation.GetComputerId()
	if id == "" {
		id = asked
	}
	if p, err := s.place(ctx, who, id); err == nil {
		return p
	}
	name := operation.GetChange().GetRent().GetName()
	if name == "" {
		name = "A rented computer"
	}
	return Place{ComputerID: id, Name: name}
}

// FollowRentals keeps up with the rentals tasks wait for and run on.
func (s *Service) FollowRentals(ctx context.Context) {
	if s.compute == nil {
		return
	}
	asked := s.now()
	if listed, err := s.nameComputers(ctx); err == nil {
		s.leaveRentals(ctx, listed)
		if err := s.endRests(ctx, listed, asked); err != nil {
			warn("a computer that was parked could not be given its tasks again", err)
		}
	}
	list, err := s.db.tasks(ctx)
	if err != nil {
		warn("tasks could not be read", err)
		return
	}
	for _, t := range list {
		if t.Canceled && !t.renting() || !t.renting() && !t.open() && !t.awaits() {
			continue
		}
		if err := s.followRental(ctx, t.ID); err != nil {
			warn("a task's rental could not be read", err, "task", t.ID)
		}
	}
}

// leaveRentals takes tasks off rentals whose server is gone. Bridge may go on
// listing such a computer as one that is off, so only Compute Manager can tell.
func (s *Service) leaveRentals(ctx context.Context, listed []*computersv1.Computer) {
	open, err := s.db.runsWhere(ctx, `phase <> 'settled'`)
	if err != nil {
		warn("tasks could not be read", err)
		return
	}
	for _, group := range byPlace(open) {
		p := group[0].Place
		var c *computersv1.Computer
		if i := slices.IndexFunc(listed, func(c *computersv1.Computer) bool { return c.GetId() == p.ComputerID }); i >= 0 {
			c = listed[i]
		}
		if err := s.moveOn(ctx, group); err != nil {
			warn("tasks did not follow to the computer that took over", err, "computer", p.ComputerID)
		}
		left, err := s.departed(ctx, p, c)
		if err != nil {
			warn("a rental could not be read", err, "computer", p.ComputerID)
		}
		if !left {
			continue
		}
		for _, r := range group {
			if err := s.holding(ctx, r, func(t *task, r *run) error {
				if !r.Place.same(p) {
					return nil
				}
				return s.evacuate(ctx, t, r, true)
			}); err != nil {
				warn("a task did not leave a rental whose server is gone", err, "task", r.TaskID)
			}
		}
	}
}

// moveOn sends what has not started to the computer that took over from its
// rental. What runs goes on until its server ends, and starts over there.
func (s *Service) moveOn(ctx context.Context, group []*run) error {
	next, moved, err := s.successor(ctx, group[0].Place)
	if err != nil || !moved {
		return err
	}
	for _, r := range group {
		err = errors.Join(err, s.holding(ctx, r, func(t *task, r *run) error {
			if t.Canceled || r.began() || !r.Place.same(group[0].Place) {
				return nil
			}
			switch err := s.pull(ctx, t, r); {
			case errors.Is(err, errBegan), errors.Is(err, errMaybe):
				return nil // It is decided once the server is gone.
			case err != nil:
				return err
			}
			return s.db.save(ctx, s.now(), s.movedTo(t, r, next, saving{task: t, runs: []*run{r}}))
		}))
	}
	return err
}

// movedTo has a task go on at the computer that took over. It keeps its time,
// and what had begun starts over.
func (s *Service) movedTo(t *task, r *run, next Place, v saving) saving {
	t.Place, t.OperationID, t.OperationState = next, "", 0
	start := r.Start
	if r.began() {
		start = string(schedule.StartNow)
	}
	v.runs = append(v.runs, s.newRun(t, r, start, r.Round))
	return v
}

// successor is the computer that took over from a rental, if one did.
func (s *Service) successor(ctx context.Context, p Place) (Place, bool, error) {
	if s.compute == nil || !rentedID(p.ComputerID) {
		return Place{}, false, nil
	}
	seen := map[string]bool{}
	id := p.ComputerID
	for !seen[id] {
		seen[id] = true
		c, err := s.compute.Computer(ctx, Caller{}, id)
		if err != nil {
			return Place{}, false, err
		}
		if c.GetMovedToId() == "" {
			found := id != p.ComputerID && c.GetState() != computersv1.ComputerState_COMPUTER_STATE_ENDED
			return Place{ComputerID: id, Name: c.GetName(), NodeID: c.GetNodeId()}, found, nil
		}
		id = c.GetMovedToId()
	}
	return Place{}, false, nil
}

// whyEnded says why a rental ended, as far as that matters to its tasks.
func (s *Service) whyEnded(ctx context.Context, p Place, name string) (string, error) {
	receipt, err := s.compute.Receipt(ctx, Caller{}, strings.TrimPrefix(p.ComputerID, rentalPrefix))
	if err != nil {
		return "", err
	}
	if receipt.GetEndedBy() == tookNoTasks {
		return name + " could not take tasks, so its rental ended", nil
	}
	return "The rental of " + name + " ended", nil
}

// departed says that a rental's server is gone and will not be back, which can
// be long before the rental ends, as while a disk is still charged. A parked
// one comes back, and its tasks wait for it. Without c it is looked up.
func (s *Service) departed(ctx context.Context, p Place, c *computersv1.Computer) (bool, error) {
	id, rented := strings.CutPrefix(p.ComputerID, rentalPrefix)
	if s.compute == nil || !rented {
		return false, nil
	}
	if c == nil {
		var err error
		if c, err = s.compute.Computer(ctx, Caller{}, p.ComputerID); err != nil {
			return false, err
		}
	}
	switch c.GetState() {
	case computersv1.ComputerState_COMPUTER_STATE_ENDED:
		return true, nil
	case computersv1.ComputerState_COMPUTER_STATE_ENDING, computersv1.ComputerState_COMPUTER_STATE_STILL_CHARGING:
	default:
		return false, nil
	}
	receipt, err := s.compute.Receipt(ctx, Caller{}, id)
	if err != nil {
		return false, err
	}
	gone := false
	for _, part := range receipt.GetGone() {
		switch part.GetKind() {
		case "server", "image":
			// An image that is still there may be what it is parked in.
			if part.GetConfirmedGoneAt() == nil {
				return false, nil
			}
			gone = gone || part.GetKind() == "server"
		}
	}
	return gone, nil
}

func (s *Service) followRental(ctx context.Context, id string) error {
	t, err := s.db.task(ctx, id)
	if err != nil {
		return err
	}
	if t.renting() {
		plan := s.lock("plan:" + t.Key)
		if !plan.TryLock() {
			return nil
		}
		defer plan.Unlock()
		if t, err = s.db.task(ctx, id); err != nil || !t.renting() {
			return nil
		}
		operation, err := s.compute.Operation(ctx, Caller{}, &rentalv1.GetOperationRequest{Ref: &rentalv1.GetOperationRequest_IdempotencyKey{IdempotencyKey: rentalKey(t.Key)}})
		switch {
		case err != nil:
			return err
		case operation != nil:
			_, err = s.rented(ctx, Caller{Who: t.Who}, t, operation)
			return err
		case s.now().Sub(t.CreatedAt) > inFlight:
			return s.db.save(ctx, s.now(), saving{drop: t.ID})
		}
		return nil
	}
	mu := s.lock(id)
	mu.Lock()
	defer mu.Unlock()
	if t, err = s.db.task(ctx, id); err != nil {
		return err
	}
	runs, err := s.db.ofTask(ctx, t.ID)
	if err != nil {
		return err
	}
	if t.awaits() {
		return s.followRound(ctx, t, runs)
	}
	operation, err := s.compute.Operation(ctx, Caller{}, &rentalv1.GetOperationRequest{Ref: &rentalv1.GetOperationRequest_Id{Id: t.OperationID}})
	if err != nil || operation == nil {
		return err
	}
	t.OperationState = int32(operation.GetState())
	v := saving{task: t}
	switch operation.GetState() {
	case rentalv1.OperationState_OPERATION_STATE_REFUSED, rentalv1.OperationState_OPERATION_STATE_CANCELLED:
		if r := first(runs); t.Approval != "" && r != nil && r.Phase == waiting && !r.mayBeThere() {
			return s.db.save(ctx, s.now(), s.lose(t, r, operation))
		}
		// The task stays, without a computer.
		for _, r := range runs {
			if r.Phase == waiting && !r.mayBeThere() {
				r.Phase, r.Wanted, r.Refusal = settled, withdraw, operation.GetReason()
				v.runs = append(v.runs, r)
			}
		}
		t.Place, t.OperationID, t.OperationState = Place{}, "", 0
	default:
		if t.Place.joined() {
			break
		}
		if p, err := s.place(ctx, Caller{}, t.Place.ComputerID); err == nil && p.joined() {
			t.Place = p
			for _, r := range runs {
				if r.Phase == waiting && !r.mayBeThere() {
					r.Place = p
					v.runs = append(v.runs, r)
				}
			}
		}
	}
	return s.db.save(ctx, s.now(), v)
}

// ---- time on a rented computer ----

// spare is what a rental keeps after its last task, for its files.
const spare = 15 * time.Minute

// endOf is when a computer goes away. Zero means it stays.
func endOf(c *computersv1.Computer) time.Time {
	terms := c.GetRental()
	if terms == nil || c.GetTenure() != computersv1.Tenure_TENURE_UNTIL {
		return time.Time{}
	}
	if terms.GetLatestEndAt() != nil {
		return terms.GetLatestEndAt().AsTime()
	}
	if terms.GetEndsAt() != nil {
		return terms.GetEndsAt().AsTime()
	}
	return time.Time{}
}

// longer is the change that keeps a rented computer until a task is done, or
// nil when it already stays that long.
func longer(c *computersv1.Computer, done time.Time) *rentalv1.Change {
	end := endOf(c)
	if end.IsZero() || !done.After(end) {
		return nil
	}
	return &rentalv1.Change{ComputerId: c.GetId(), Action: &rentalv1.Change_ChangeEnd{ChangeEnd: &rentalv1.ChangeEnd{EndsAt: timestamppb.New(done.Add(spare))}}}
}

// FindRentalChange says which rental change a wish needs.
func (s *Service) FindRentalChange(ctx context.Context, who Caller, req *tasksv1.FindRentalChangeRequest) (*rentalv1.Change, error) {
	t, runs, err := s.known(ctx, req.GetTaskId())
	if err != nil {
		return nil, err
	}
	var done time.Time
	switch wish := req.GetWish().(type) {
	case *tasksv1.FindRentalChangeRequest_KeepGoing:
		if !wish.KeepGoing.IsValid() || wish.KeepGoing.AsDuration() <= 0 {
			return nil, invalid("say how much longer")
		}
		limit, err := keepGoing(t, first(runs), wish.KeepGoing.AsDuration())
		if err != nil {
			return nil, err
		}
		done = at(first(runs).Job.GetStartedAt()).Add(limit)
	case *tasksv1.FindRentalChangeRequest_Reschedule:
		if err := checkWhen(wish.Reschedule); err != nil {
			return nil, err
		}
		change, err := s.anotherTime(ctx, t, wish.Reschedule)
		if err != nil || change != nil {
			return change, err
		}
		done = s.doneBy(t, wish.Reschedule)
	case *tasksv1.FindRentalChangeRequest_RestoreRound:
		return s.backAgain(ctx, t, wish.RestoreRound.AsTime())
	case *tasksv1.FindRentalChangeRequest_StartNow:
		if change := s.early(t, first(runs)); change != nil {
			return change, nil
		}
		done = s.now().Add(takes(t.Spec, true))
	case *tasksv1.FindRentalChangeRequest_GoOn:
		return s.goOn(t, first(runs))
	default:
		return nil, invalid("say what should change")
	}
	return s.rentalChange(ctx, who, t.Place.ComputerID, done)
}

// doneBy is the latest a task ends when it starts then.
func (s *Service) doneBy(t *task, when *tasksv1.When) time.Time {
	_, start := startOf(when, s.now())
	return start.Add(takes(t.Spec, true))
}

// takes is the longest a task may run.
func takes(spec *tasksv1.TaskSpec, rented bool) time.Duration {
	if limit := limitOf(spec, rented); limit != nil {
		return limit.AsDuration()
	}
	return spec.GetNeed().GetExpected().AsDuration()
}

func (s *Service) rentalChange(ctx context.Context, who Caller, computerID string, done time.Time) (*rentalv1.Change, error) {
	// Only a rented computer ends. An owned one is never kept waiting for an
	// app that knows about rentals.
	if !rentedID(computerID) || s.compute == nil {
		return nil, nil
	}
	list, err := s.compute.Computers(ctx, who)
	if answer := forThePage(err); answer != nil {
		return nil, answer
	}
	if err != nil {
		return nil, away("Compute Manager is not answering, so nobody can tell how long that computer stays")
	}
	for _, c := range list {
		if c.GetId() == computerID {
			return longer(c, done), nil
		}
	}
	return nil, nil
}

// afford makes sure a computer stays as long as a task is about to be
// promised, by applying the change a person reviewed.
func (s *Service) afford(ctx context.Context, who Caller, computerID string, done time.Time, digest, key string) error {
	if digest == "" {
		change, err := s.rentalChange(ctx, who, computerID, done)
		if err != nil {
			return err
		}
		if change != nil {
			return cannot("that computer ends before then. Review keeping it longer first")
		}
		return nil
	}
	_, err := s.apply(ctx, who, digest, key)
	return err
}

func (s *Service) apply(ctx context.Context, who Caller, digest, key string) (*rentalv1.Operation, error) {
	if who.agent() {
		return nil, denied("agents cannot rent a computer yet")
	}
	if s.compute == nil {
		return nil, cannot("Compute Manager is not set up here")
	}
	operation, err := s.compute.Apply(ctx, who, digest, rentalKey(key))
	if answer := forThePage(err); answer != nil {
		return nil, answer
	}
	var refused *Refusal
	if errors.As(err, &refused) {
		return nil, cannot("%s", refused.Detail)
	}
	if err != nil {
		return nil, away("Compute Manager did not answer. Press again to see if it was done. It is never paid for twice")
	}
	if operation.GetState() == rentalv1.OperationState_OPERATION_STATE_REFUSED {
		return nil, cannot("%s", operation.GetReason())
	}
	return operation, nil
}
