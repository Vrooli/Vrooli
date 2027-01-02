package tasks_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/tasks"
)

// lender is Compute Manager as far as later rounds go: it keeps a person's yes
// and rents each round by itself when its time comes.
type lender struct {
	*world
	off      bool
	reviewed map[string]*rentalv1.Change
	// byKey holds every operation under the key it can be looked up with.
	byKey     map[string]*rentalv1.Operation
	computers []*computersv1.Computer
	refuses   string
}

const refusedState, cancelledState, heldState = rentalv1.OperationState_OPERATION_STATE_REFUSED, rentalv1.OperationState_OPERATION_STATE_CANCELLED, rentalv1.OperationState_OPERATION_STATE_HELD

func newLender(t *testing.T, others ...string) *lender {
	// Money's month is this installation's.
	zone := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = zone })
	l := &lender{world: newWorld(t, others...), reviewed: map[string]*rentalv1.Change{}, byKey: map[string]*rentalv1.Operation{}}
	l.with(l)
	return l
}

func (l *lender) answer() error {
	if l.off {
		return errors.New("connection refused")
	}
	return nil
}

func (l *lender) Computers(ctx context.Context, who tasks.Caller) ([]*computersv1.Computer, error) {
	if l.off {
		return nil, l.answer()
	}
	own, _ := (&renter{w: l.world}).Computers(ctx, who)
	out := l.computers
	for _, c := range own {
		if !strings.HasPrefix(c.NodeId, "rented") {
			out = append(out, c)
		}
	}
	return out, nil
}

func (l *lender) Computer(context.Context, tasks.Caller, string) (*computersv1.Computer, error) {
	return nil, l.answer()
}

func (l *lender) Receipt(context.Context, tasks.Caller, string) (*rentalv1.Receipt, error) {
	return nil, l.answer()
}

func (l *lender) Offers(context.Context, tasks.Caller, *rentalv1.ListOffersRequest) ([]*rentalv1.Offer, error) {
	return []*rentalv1.Offer{{Id: "cloud/eu/small", Name: "Small", AtMost: &sharedv1.Money{Currency: "USD", Micros: 10}}}, l.answer()
}

func (l *lender) Review(_ context.Context, _ tasks.Caller, change *rentalv1.Change) (*rentalv1.Review, error) {
	if l.off {
		return nil, l.answer()
	}
	digest := fmt.Sprintf("r1-%040d", len(l.reviewed))
	l.reviewed[digest] = change
	most := int64(-10)
	if len(change.GetChangeRounds().GetAdd()) > 0 {
		most = 10
	}
	return &rentalv1.Review{Digest: digest, AtMost: &sharedv1.Money{Currency: "USD", Micros: most}}, nil
}

func (l *lender) hold(approval string, at time.Time) {
	l.byKey[fmt.Sprintf("round:%s:%d", approval, at.Unix())] = &rentalv1.Operation{Id: fmt.Sprintf("op-%d", at.Unix()), State: heldState,
		Change: &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{Name: "Small", StartAt: timestamppb.New(at)}}}}
}

func (l *lender) Apply(_ context.Context, who tasks.Caller, digest, key string) (*rentalv1.Operation, error) {
	if l.off {
		return nil, l.answer()
	}
	if done := l.byKey[key]; done != nil {
		return done, nil
	}
	change := l.reviewed[digest]
	if change == nil || who.Who.GetKind() != "person" {
		return nil, &tasks.Refusal{Detail: "look again before you decide"}
	}
	op := &rentalv1.Operation{Id: "yes-" + digest[len(digest)-3:], State: rentalv1.OperationState_OPERATION_STATE_DONE, Change: change}
	l.byKey[key] = op
	if rent := change.GetRent(); rent != nil {
		for _, at := range rent.GetRounds() {
			l.hold(op.Id, at.AsTime())
		}
		if op.State = heldState; rent.StartAt == nil {
			l.start(op)
		} else {
			op.ComputerId = "rental:" + op.Id
		}
		return op, nil
	}
	c := change.GetChangeRounds()
	prefix := "round:" + c.ApprovalId + ":"
	for key, o := range l.byKey {
		if o.State != heldState || !strings.HasPrefix(key, prefix) && o.Id != c.ApprovalId {
			continue
		}
		out := c.LeaveOutRest
		for _, at := range c.LeaveOut {
			out = out || at.AsTime().Equal(o.Change.GetRent().GetStartAt().AsTime())
		}
		if out {
			o.State = cancelledState
		}
	}
	for _, at := range c.Add {
		l.hold(c.ApprovalId, at.AsTime())
	}
	return op, nil
}

func (l *lender) Operation(_ context.Context, _ tasks.Caller, req *rentalv1.GetOperationRequest) (*rentalv1.Operation, error) {
	if l.off {
		return nil, l.answer()
	}
	if key := req.GetIdempotencyKey(); key != "" {
		return l.byKey[key], nil
	}
	for _, o := range l.byKey {
		if o.Id == req.GetId() {
			return o, nil
		}
	}
	return nil, nil
}

// start is a rented computer that came and joined.
func (l *lender) start(o *rentalv1.Operation) {
	if o.State = rentalv1.OperationState_OPERATION_STATE_WORKING; l.refuses != "" {
		o.State, o.Reason = refusedState, l.refuses
		return
	}
	id := "rented-" + o.Id
	l.add(id, false)
	o.ComputerId = "rental:" + o.Id
	l.computers = append(l.computers, &computersv1.Computer{Id: o.ComputerId, Name: "Small", NodeId: id, HasSystemMonitor: true, Tenure: computersv1.Tenure_TENURE_UNTIL})
}

// until lets time pass on every computer, looking each quarter of an hour. It
// returns when each run began, by computer.
func (l *lender) until(end time.Time) (ran []string) {
	l.t.Helper()
	for l.now.Before(end) {
		l.now = l.now.Add(15 * time.Minute)
		for _, o := range l.byKey {
			if o.State == heldState && !o.Change.GetRent().GetStartAt().AsTime().After(l.now) && !l.off {
				l.start(o)
			}
		}
		for range 2 {
			l.service.FollowRentals(context.Background())
			l.service.Turn(context.Background())
		}
		for id, c := range l.world.computers {
			for range c.work(l.now, nil) {
				ran = append(ran, l.now.Format("Mon 15:04 ")+id)
			}
		}
		l.now = l.now.Add(30 * time.Second)
		l.service.Turn(context.Background())
		l.now = l.now.Add(-30 * time.Second)
	}
	return ran
}

func (l *lender) held() (n int) {
	for _, o := range l.byKey {
		if o.State == heldState {
			n++
		}
	}
	return n
}

func daily(first time.Time) *tasksv1.TaskSpec {
	spec := command(when(first))
	spec.Repeat = &tasksv1.Repeat{Rule: tasksv1.RepeatRule_REPEAT_RULE_DAILY, TimeZone: "UTC"}
	return spec
}

// nightly plans it on a computer rented each night, the way a person does: by
// looking at places, reviewing one, and pressing once.
func (l *lender) nightly(first time.Time) (*tasksv1.Task, *rentalv1.Rent) {
	l.t.Helper()
	spec := daily(first)
	places, err := l.service.Places(context.Background(), someone, &tasksv1.FindPlacesRequest{Spec: spec, IncludeOffers: true})
	if err != nil {
		l.t.Fatal(err)
	}
	var change *rentalv1.Change
	for _, p := range places {
		if p.GetOffer() != nil {
			change = p.GetRentalChange()
		}
	}
	review, _ := l.Review(context.Background(), someone, change)
	task, err := l.service.Plan(context.Background(), someone, &tasksv1.PlanTaskRequest{IdempotencyKey: "plan-nightly", Spec: spec, RentalDigest: review.Digest})
	if err != nil {
		l.t.Fatal(err)
	}
	return task, change.GetRent()
}

// wish finds what a wish needs, and reviews it.
func (l *lender) wish(req *tasksv1.FindRentalChangeRequest) (*rentalv1.Change, string) {
	l.t.Helper()
	change, err := l.service.FindRentalChange(context.Background(), someone, req)
	if err != nil {
		l.t.Fatal(err)
	}
	if change == nil {
		return nil, ""
	}
	review, _ := l.Review(context.Background(), someone, change)
	return change, review.Digest
}

func at2(day int) time.Time { return time.Date(2026, 3, day, 2, 0, 0, 0, time.UTC) }

func TestEachNightRunsOnItsOwnRentedComputer(t *testing.T) {
	l := newLender(t)
	task, rent := l.nightly(at2(3))
	if len(rent.Rounds) != 28 || !rent.Rounds[27].AsTime().Equal(at2(31)) || !rent.GetForTasks().GetRepeats() {
		t.Fatalf("the review names %d later rounds", len(rent.Rounds))
	}
	l.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_SkipNext{SkipNext: true}})
	ran := l.until(at2(5).Add(time.Hour))
	if len(ran) != 2 || !strings.HasPrefix(ran[0], "Wed 02:00 rented") || !strings.HasPrefix(ran[1], "Thu 02:00 rented") {
		t.Fatalf("after skipping Tuesday it ran %v", ran)
	}
	got := l.state(task.Id, planned)
	if !strings.HasPrefix(got.DoneOnComputerId, "rental:op-") || got.ComputerId != "" || !got.StartsAt.AsTime().Equal(at2(6)) {
		t.Fatalf("between rounds: done on %q, on %q, next %v", got.DoneOnComputerId, got.ComputerId, got.StartsAt.AsTime())
	}
	// A skipped night in the middle, brought back, needs the person to look.
	l.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_SkipNext{SkipNext: true}})
	back := &tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_RestoreRound{RestoreRound: timestamppb.New(at2(6))}}
	if _, err := l.change(back); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("a night was brought back without looking at its price: %v", err)
	}
	_, back.RentalDigest = l.wish(&tasksv1.FindRentalChangeRequest{TaskId: task.Id, Wish: &tasksv1.FindRentalChangeRequest_RestoreRound{RestoreRound: timestamppb.New(at2(6))}})
	back.IdempotencyKey = "bring it back"
	l.must(back)
	if ran := l.until(at2(8).Add(time.Hour)); len(ran) != 3 || !strings.HasPrefix(ran[0], "Fri") {
		t.Fatalf("then it ran %v", ran)
	}
}

func TestARoundSurvivesARestart(t *testing.T) {
	l := newLender(t)
	task, _ := l.nightly(at2(3))
	l.until(at2(4).Add(-15 * time.Minute))
	// The computer is there, and System Monitor stops before it is told.
	l.now = at2(4)
	for _, o := range l.byKey {
		if o.State == heldState && !o.Change.GetRent().GetStartAt().AsTime().After(l.now) {
			l.start(o)
		}
	}
	l.service.FollowRentals(context.Background())
	l.with(l)
	ran := l.until(at2(4).Add(2 * time.Hour))
	l.with(l)
	if ran = append(ran, l.until(at2(4).Add(4*time.Hour))...); len(ran) != 1 {
		t.Fatalf("it ran %v", ran)
	}
	l.state(task.Id, planned)
}

// A task never looks stopped while a computer would still be rented for it.
func TestNothingChangesWhileComputeManagerIsOff(t *testing.T) {
	l := newLender(t, "tower")
	task, _ := l.nightly(at2(3))
	l.until(at2(3).Add(time.Hour))
	before, held := l.get(task.Id), l.held()
	l.off = true
	for name, req := range map[string]*tasksv1.UpdateTaskRequest{
		"remove":         {Action: &tasksv1.UpdateTaskRequest_Cancel{Cancel: true}},
		"stop":           {Action: &tasksv1.UpdateTaskRequest_Stop{Stop: true}},
		"stop repeating": {Action: &tasksv1.UpdateTaskRequest_StopRepeating{StopRepeating: true}},
		"skip":           {Action: &tasksv1.UpdateTaskRequest_SkipNext{SkipNext: true}},
		"another time":   {Action: &tasksv1.UpdateTaskRequest_Reschedule{Reschedule: when(at2(4).Add(time.Hour))}},
	} {
		req.Id = task.Id
		if _, err := l.change(req); connect.CodeOf(err) != connect.CodeUnavailable {
			t.Errorf("%s: %v", name, err)
		}
		if got := l.get(task.Id); got.State != before.State || got.Spec.Repeat == nil || len(got.Spec.Repeat.Skipped) != 0 || !got.StartsAt.AsTime().Equal(before.StartsAt.AsTime()) {
			t.Errorf("%s: the task looks changed: %v", name, got)
		}
	}
	l.off = false
	if l.held() != held {
		t.Fatalf("%d rounds are held, not %d", l.held(), held)
	}
	l.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_StopRepeating{StopRepeating: true}})
	if l.held() != 0 {
		t.Fatalf("%d rounds would still be rented", l.held())
	}
	if ran := l.until(at2(6)); len(ran) != 0 {
		t.Fatalf("it still ran %v", ran)
	}
	if got := l.get(task.Id); got.State != tasksv1.TaskState_TASK_STATE_DONE || len(got.NextRounds) != 0 {
		t.Fatalf("a stopped task is %v with %d rounds", got.State, len(got.NextRounds))
	}
}

func TestATaskSaysWhyARoundGotNoComputer(t *testing.T) {
	l := newLender(t)
	task, _ := l.nightly(at2(3))
	l.until(at2(3).Add(time.Hour))
	l.refuses = "The price went up after you agreed to it."
	if ran := l.until(at2(4).Add(time.Hour)); len(ran) != 0 {
		t.Fatalf("it ran %v", ran)
	}
	got := l.state(task.Id, planned)
	if got.Failure.GetDetail() != "The price went up after you agreed to it" && got.Failure.GetDetail() != l.refuses || !got.StartsAt.AsTime().Equal(at2(5)) {
		t.Fatalf("it says %q and goes on at %v", got.Failure.GetDetail(), got.StartsAt.AsTime())
	}
	l.refuses = ""
	if ran := l.until(at2(5).Add(time.Hour)); len(ran) != 1 {
		t.Fatalf("the next night ran %v", ran)
	}
}

func TestTheYesEndsWithTheMonth(t *testing.T) {
	l := newLender(t)
	l.now = at2(28).Add(-14 * time.Hour)
	task, _ := l.nightly(at2(28))
	l.until(at2(30))
	change, _ := l.wish(&tasksv1.FindRentalChangeRequest{TaskId: task.Id, Wish: &tasksv1.FindRentalChangeRequest_GoOn{GoOn: true}})
	add := change.GetChangeRounds().GetAdd()
	if last := add[len(add)-1].AsTime(); last.Month() != time.April || last.Day() != 30 {
		t.Fatalf("going on is until %v", last)
	}
	// Nobody answers. April starts, and nothing runs.
	if ran := l.until(at2(31).AddDate(0, 0, 4)); len(ran) != 1 {
		t.Fatalf("without a yes it ran %v", ran)
	}
	got := l.state(task.Id, tasksv1.TaskState_TASK_STATE_NEEDS_COMPUTER)
	if got.Hold != "needs_yes" || !strings.Contains(got.HoldDetail, "April") || len(got.NextRounds) != 0 {
		t.Fatalf("%q %q", got.Hold, got.HoldDetail)
	}
	// The yes is given in Compute Manager, and the task finds out by looking.
	change, digest := l.wish(&tasksv1.FindRentalChangeRequest{TaskId: task.Id, Wish: &tasksv1.FindRentalChangeRequest_GoOn{GoOn: true}})
	if n := len(change.GetChangeRounds().GetAdd()); n != 26 {
		t.Fatalf("a late yes covers %d rounds, want the 26 left in April", n)
	}
	if _, err := l.Apply(context.Background(), someone, digest, "said in Compute Manager"); err != nil {
		t.Fatal(err)
	}
	if ran := l.until(at2(31).AddDate(0, 0, 6)); len(ran) != 2 {
		t.Fatalf("after the yes it ran %v", ran)
	}
}

func TestAnotherTimeMovesEveryRound(t *testing.T) {
	l := newLender(t)
	task, _ := l.nightly(at2(3))
	four := when(at2(3).Add(2 * time.Hour))
	req := &tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_Reschedule{Reschedule: four}}
	if _, err := l.change(req); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("moved without looking: %v", err)
	}
	_, req.RentalDigest = l.wish(&tasksv1.FindRentalChangeRequest{TaskId: task.Id, Wish: &tasksv1.FindRentalChangeRequest_Reschedule{Reschedule: four}})
	req.IdempotencyKey = "at four"
	l.must(req)
	if l.held() != 29 {
		t.Fatalf("%d rounds are held, want 29", l.held())
	}
	if ran := l.until(at2(5)); len(ran) != 2 || !strings.HasPrefix(ran[0], "Tue 04:00") || !strings.HasPrefix(ran[1], "Wed 04:00") {
		t.Fatalf("it ran %v", ran)
	}
}

func TestStartingARoundEarly(t *testing.T) {
	l := newLender(t)
	task, _ := l.nightly(at2(3))
	l.until(at2(3).Add(time.Hour))
	req := &tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_StartNow{StartNow: true}}
	if _, err := l.change(req); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("rented without looking: %v", err)
	}
	_, req.RentalDigest = l.wish(&tasksv1.FindRentalChangeRequest{TaskId: task.Id, Wish: &tasksv1.FindRentalChangeRequest_StartNow{StartNow: true}})
	req.IdempotencyKey = "right now"
	l.must(req)
	if ran := l.until(at2(5).Add(time.Hour)); len(ran) != 2 || !strings.HasPrefix(ran[0], "Tue 03:15") || !strings.HasPrefix(ran[1], "Thu 02:00") {
		t.Fatalf("it ran %v", ran)
	}
}

func TestMovingToYourOwnComputerRentsNothingMore(t *testing.T) {
	l := newLender(t, "tower")
	task, _ := l.nightly(at2(3))
	l.until(at2(3).Add(time.Hour))
	l.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_Move{Move: &tasksv1.MoveTo{ComputerId: "node:tower"}}})
	if l.held() != 0 {
		t.Fatalf("%d rounds would still be rented", l.held())
	}
	if ran := l.until(at2(5).Add(time.Hour)); len(ran) != 2 || ran[0] != "Wed 02:00 tower" {
		t.Fatalf("it ran %v", ran)
	}
}

// A task that runs once and has not started is held in the same way.
func TestRemovingATaskBeforeItsComputerIsRented(t *testing.T) {
	l := newLender(t)
	spec := command(when(at2(3)))
	places, err := l.service.Places(context.Background(), someone, &tasksv1.FindPlacesRequest{Spec: spec, IncludeOffers: true})
	if err != nil {
		t.Fatal(err)
	}
	review, _ := l.Review(context.Background(), someone, places[len(places)-1].GetRentalChange())
	task, err := l.service.Plan(context.Background(), someone, &tasksv1.PlanTaskRequest{IdempotencyKey: "plan-once", Spec: spec, RentalDigest: review.Digest})
	if err != nil {
		t.Fatal(err)
	}
	l.state(task.Id, planned)
	later := when(at2(4))
	_, digest := l.wish(&tasksv1.FindRentalChangeRequest{TaskId: task.Id, Wish: &tasksv1.FindRentalChangeRequest_Reschedule{Reschedule: later}})
	l.must(&tasksv1.UpdateTaskRequest{Id: task.Id, RentalDigest: digest, Action: &tasksv1.UpdateTaskRequest_Reschedule{Reschedule: later}})
	if ran := l.until(at2(3).Add(time.Hour)); len(ran) != 0 || l.held() != 1 {
		t.Fatalf("it ran %v at the old time, %d held", ran, l.held())
	}
	l.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_Cancel{Cancel: true}})
	if ran := l.until(at2(4).Add(time.Hour)); len(ran) != 0 || l.held() != 0 {
		t.Fatalf("a removed task ran %v, %d held", ran, l.held())
	}
}
