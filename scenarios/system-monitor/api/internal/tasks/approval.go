package tasks

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/schedule"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// A task that rents a computer each round does so under a yes that Compute
// Manager keeps and acts on. Nothing here can rent for a later round: this
// side only looks whether one was rented, and changes the yes when the person
// it belongs to changes the task.

// noYes marks a task whose next round nobody agreed to renting for.
const noYes int32 = -2

const heldOperation = int32(rentalv1.OperationState_OPERATION_STATE_HELD)

// awaits says the coming round has no computer yet. It gets its own.
func (t *task) awaits() bool { return t.Approval != "" && t.Place.ComputerID == "" }

// await forgets the last round's computer.
func (t *task) await() { t.Place, t.OperationID, t.OperationState = Place{}, "", 0 }

// yes is the operation Compute Manager still rents under for this task: a
// repeating one's, or one whose computer has not started.
func (t *task) yes() string {
	if t.Approval == "" && t.OperationState == heldOperation {
		return t.OperationID
	}
	return t.Approval
}

// rentedUnder takes over what a person agreed to when a computer was rented.
func (t *task) rentedUnder(operation *rentalv1.Operation) {
	t.OperationID, t.OperationState, t.Approval = operation.GetId(), int32(operation.GetState()), ""
	if !t.repeats() || operation.GetChange().GetRent() == nil {
		return
	}
	t.Approval = operation.GetId()
	// The review named exact times, so those are the task's rounds.
	if rounds := operation.GetChange().GetRent().GetRounds(); len(rounds) > 0 {
		t.FirstRound = rounds[0].AsTime()
	}
}

// roundKey is the key Compute Manager rents one round under, as its contract
// says.
func roundKey(approval string, round time.Time) string {
	return "round:" + approval + ":" + strconv.FormatInt(round.Unix(), 10)
}

func (s *Service) roundOperation(ctx context.Context, approval string, round time.Time) (*rentalv1.Operation, error) {
	return s.compute.Operation(ctx, Caller{}, &rentalv1.GetOperationRequest{Ref: &rentalv1.GetOperationRequest_IdempotencyKey{IdempotencyKey: roundKey(approval, round)}})
}

// followRound looks what became of the coming round's computer. The caller
// holds the task's lock.
func (s *Service) followRound(ctx context.Context, t *task, runs []*run) error {
	r := first(runs)
	if r == nil || r.Phase != waiting || r.mayBeThere() {
		return nil
	}
	operation, err := s.roundOperation(ctx, t.Approval, r.Round)
	if err != nil {
		if r.Round.After(s.now()) || r.Refusal != "" {
			return err
		}
		r.Refusal = "Compute Manager is not answering, so nobody can tell whether its computer was rented"
		return errors.Join(err, s.db.save(ctx, s.now(), saving{runs: []*run{r}}))
	}
	r.Refusal = ""
	switch operation.GetState() {
	case rentalv1.OperationState_OPERATION_STATE_UNSPECIFIED:
		// There is no such round. A yes may still come, for later ones.
		t.OperationID, t.OperationState = "", noYes
		if r.Round.Before(s.now()) && t.repeats() {
			if next := s.nextRound(t, r, s.now()); next != nil {
				r.Round = next.Round
			}
		}
	case rentalv1.OperationState_OPERATION_STATE_HELD:
		t.OperationID, t.OperationState = operation.GetId(), int32(operation.GetState())
	case rentalv1.OperationState_OPERATION_STATE_REFUSED, rentalv1.OperationState_OPERATION_STATE_CANCELLED:
		return s.db.save(ctx, s.now(), s.lose(t, r, operation))
	default:
		t.OperationID, t.OperationState = operation.GetId(), int32(operation.GetState())
		t.Place = s.rentedPlace(ctx, Caller{}, "", operation)
		r.Place = t.Place
		if !t.repeats() {
			t.Approval = ""
		}
	}
	return s.db.save(ctx, s.now(), saving{task: t, runs: []*run{r}})
}

// lose ends a round that gets no computer. A repeating task goes on with its
// next one, and says why this one did not run.
func (s *Service) lose(t *task, r *run, operation *rentalv1.Operation) saving {
	if operation.GetState() == rentalv1.OperationState_OPERATION_STATE_CANCELLED && t.repeats() {
		// It was left out in Compute Manager, which is a skipped round.
		t.skip(r.Round)
	} else {
		r.Refusal = operation.GetReason()
	}
	if !t.repeats() {
		r.Phase, r.Wanted = settled, withdraw
		t.await()
		t.Approval = ""
		return saving{task: t, runs: []*run{r}}
	}
	if r.Refusal == "" {
		r.Phase, r.Wanted = settled, withdraw
		return s.plannedAfter(t, r, saving{runs: []*run{r}})
	}
	return s.settle(t, r)
}

// plannedAfter adds a repeating task's next round after one that is over.
func (s *Service) plannedAfter(t *task, r *run, v saving) saving {
	next := s.nextRound(t, r, latest(s.now(), r.Round))
	if next == nil {
		return v
	}
	if t.Approval != "" {
		t.await()
		v.task = t
	}
	v.runs = append(v.runs, next)
	return v
}

func (t *task) skip(round time.Time) {
	for _, at := range t.Spec.Repeat.Skipped {
		if at.AsTime().Unix() == round.Unix() {
			return
		}
	}
	t.Spec.Repeat.Skipped = append(t.Spec.Repeat.Skipped, timestamppb.New(round))
}

// doneOn is the rented computer the last round is over on. Its files have to
// be home first, because the computer goes when this names it.
func (s *Service) doneOn(ctx context.Context, runs []*run) string {
	for i, r := range runs {
		if r.Phase != settled || !rentedID(r.Place.ComputerID) {
			continue
		}
		for _, newer := range runs[:i] {
			if newer.Phase != settled && newer.Place.ComputerID == r.Place.ComputerID {
				return ""
			}
		}
		if f, err := s.db.folder(ctx, r.ID); err != nil && !errors.Is(err, errNotFound) || err == nil && f.Open {
			return ""
		}
		return r.Place.ComputerID
	}
	return ""
}

// ---- changing the yes ----

// monthEnd is where money's month ends: the calendar of this installation, the
// same one Compute Manager counts by.
func monthEnd(at time.Time) time.Time {
	local := at.Local()
	return time.Date(local.Year(), local.Month()+1, 1, 0, 0, 0, 0, time.Local)
}

// between lists the rounds from a moment until another.
func (r rule) between(from, until time.Time) []*timestamppb.Timestamp {
	var out []*timestamppb.Timestamp
	for round := r.after(from.Add(-time.Second)); !round.IsZero() && round.Before(until); round = r.after(round) {
		out = append(out, timestamppb.New(round))
	}
	return out
}

func changeRounds(c *rentalv1.ChangeRounds) *rentalv1.Change {
	return &rentalv1.Change{Action: &rentalv1.Change_ChangeRounds{ChangeRounds: c}}
}

// goOn is the yes for the next month, or for the rest of this one when nobody
// agreed to it.
func (s *Service) goOn(t *task, r *run) (*rentalv1.Change, error) {
	if !t.repeats() || t.Approval == "" || t.Canceled || r == nil {
		return nil, nil
	}
	rule, err := newRule(t.Spec.GetRepeat(), t.FirstRound)
	if err != nil {
		return nil, err
	}
	now := s.now()
	until := monthEnd(latest(now, r.Round))
	if t.OperationState != noYes || r.Phase != waiting {
		until = monthEnd(monthEnd(now))
	}
	return changeRounds(&rentalv1.ChangeRounds{ApprovalId: t.Approval, Add: rule.between(now.Add(time.Second), until)}), nil
}

// anotherTime is the yes for a task whose computers are still to be rented and
// should come at another time.
func (s *Service) anotherTime(ctx context.Context, t *task, when *tasksv1.When) (*rentalv1.Change, error) {
	if t.yes() == "" || t.OperationState == noYes {
		return nil, nil
	}
	_, from := startOf(when, s.now())
	c := &rentalv1.ChangeRounds{ApprovalId: t.yes(), Add: []*timestamppb.Timestamp{timestamppb.New(from)}, LeaveOutRest: true}
	if t.repeats() {
		old, err := newRule(t.Spec.GetRepeat(), t.FirstRound)
		if err != nil {
			return nil, err
		}
		until := monthEnd(s.now())
		// Near the end of a month, the next one may be agreed to already.
		if next := old.after(until.Add(-time.Second)); !next.IsZero() {
			agreed, err := s.roundOperation(ctx, t.yes(), next)
			if err != nil {
				return nil, away("Compute Manager is not answering, so nobody can tell what was agreed to")
			}
			if agreed.GetState() == rentalv1.OperationState_OPERATION_STATE_HELD {
				until = monthEnd(until)
			}
		}
		rule, err := newRule(t.Spec.GetRepeat(), from)
		if err != nil {
			return nil, err
		}
		c.Add = rule.between(latest(from, s.now()), until)
	}
	return changeRounds(c), nil
}

// backAgain is the yes for a round that was skipped, or nil when nobody ever
// agreed to renting for it.
func (s *Service) backAgain(ctx context.Context, t *task, round time.Time) (*rentalv1.Change, error) {
	if t.Approval == "" {
		return nil, nil
	}
	operation, err := s.roundOperation(ctx, t.Approval, round)
	if err != nil {
		return nil, away("Compute Manager is not answering, so nobody can tell what was agreed to")
	}
	if operation.GetState() != rentalv1.OperationState_OPERATION_STATE_CANCELLED {
		return nil, nil
	}
	return changeRounds(&rentalv1.ChangeRounds{ApprovalId: t.Approval, Add: []*timestamppb.Timestamp{timestamppb.New(round)}}), nil
}

// early is the yes for the coming round now instead of at its time.
func (s *Service) early(t *task, r *run) *rentalv1.Change {
	if !t.awaits() || r == nil || r.Phase != waiting {
		return nil
	}
	return changeRounds(&rentalv1.ChangeRounds{ApprovalId: t.Approval, Add: []*timestamppb.Timestamp{timestamppb.New(s.now().Truncate(time.Second))}, LeaveOut: []*timestamppb.Timestamp{timestamppb.New(r.Round)}})
}

// leaveOut makes sure nothing more is rented for these rounds, or for any. It
// comes before the task changes: a task never looks stopped while a computer
// would still be rented for it. Leaving out costs nothing, so there is nothing
// to show the person first; it is still their own proof that does it.
func (u *updating) leaveOut(ctx context.Context, c *rentalv1.ChangeRounds) error {
	if c.ApprovalId = u.task.yes(); c.ApprovalId == "" {
		return nil
	}
	if u.compute == nil {
		return away("Compute Manager is not set up here, so its later computers cannot be taken back. Nothing was changed")
	}
	review, err := u.compute.Review(ctx, u.who, changeRounds(c))
	var refused *Refusal
	switch {
	case forThePage(err) != nil:
		return forThePage(err)
	case errors.As(err, &refused):
		return cannot("%s", refused.Detail)
	case err != nil:
		return away("Compute Manager is not answering, so a computer could still be rented for this task. Nothing was changed. Try again when it answers")
	case review.GetGate() != rentalv1.Gate_GATE_UNSPECIFIED:
		return cannot("%s", review.GetGateReason())
	case review.GetAtMost().GetMicros() > 0:
		return errors.New("leaving rounds out must not cost anything")
	}
	// What is left out differs after a lost answer, so each review has its own
	// key. Leaving the same round out twice changes nothing.
	_, err = u.Service.apply(ctx, u.who, review.GetDigest(), fmt.Sprintf("%s:%.20s", u.key, review.GetDigest()))
	return err
}

// agree applies the rounds a person reviewed, and returns the first of them.
func (u *updating) agree(ctx context.Context, change *rentalv1.Change, first string) (time.Time, error) {
	if u.req.GetRentalDigest() == "" {
		return time.Time{}, cannot("%s. Review it first", first)
	}
	operation, err := u.Service.apply(ctx, u.who, u.req.GetRentalDigest(), u.key)
	if err != nil {
		return time.Time{}, err
	}
	agreed := operation.GetChange().GetChangeRounds()
	if agreed.GetApprovalId() != change.GetChangeRounds().GetApprovalId() || len(agreed.GetAdd()) == 0 {
		return time.Time{}, cannot("that review was for something else")
	}
	return agreed.GetAdd()[0].AsTime(), nil
}

// ---- showing it ----

func (s *Service) viewAwaiting(out *tasksv1.Task, t *task, r *run) {
	out.State, out.Hold = tasksv1.TaskState_TASK_STATE_PLANNED, "not_due"
	out.StartsAt = stamp(r.Round)
	out.EndsAt = stamp(r.Round.Add(t.Spec.GetNeed().GetExpected().AsDuration()))
	switch {
	case r.Refusal != "":
		out.HoldDetail = sentence(r.Refusal)
	case t.OperationState == noYes:
		out.State, out.Hold = tasksv1.TaskState_TASK_STATE_NEEDS_COMPUTER, "needs_yes"
		out.HoldDetail = fmt.Sprintf("Nobody agreed to renting for it in %s, so it does not run. Say whether it goes on", r.Round.Local().Format("January"))
		out.NextRounds = nil
	case t.OperationState == heldOperation:
		out.HoldDetail = "A computer is rented for it then"
	default:
		out.HoldDetail = "Waiting to hear from Compute Manager"
	}
	if r.Start != string(schedule.StartAt) && t.OperationState != noYes && !r.Round.After(s.now()) {
		out.StartsAt, out.EndsAt = nil, nil
	}
}
