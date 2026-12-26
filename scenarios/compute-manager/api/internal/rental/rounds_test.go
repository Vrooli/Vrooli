package rental

import (
	"slices"
	"testing"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/provider"

	"github.com/google/uuid"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// nights are the next n nights at two o'clock.
func (w *world) nights(n int) []time.Time {
	now := w.clock().Local()
	var out []time.Time
	for i := range n {
		out = append(out, time.Date(now.Year(), now.Month(), now.Day()+1+i, 2, 0, 0, 0, time.Local))
	}
	return out
}

// nightly is one task that rents each round and is done half an hour after its
// computer is on.
type nightly struct {
	*world
	tasks    *fakeTasks
	approval string
	nights   []time.Time
}

// everyNight agrees to the first round now and n more at two o'clock.
func everyNight(t *testing.T, n int) *nightly {
	t.Helper()
	w := newWorld(t)
	one := &nightly{world: w, tasks: &fakeTasks{tasks: []Task{{ID: "t1", Title: "Render"}}}, nights: w.nights(n)}
	w.Tasks = one.tasks
	op, _ := w.do(rentForTasks(smallOffer, 30*time.Minute, one.nights, "t1"))
	one.approval = op.ID
	w.pass(0)
	return one
}

// live lets days pass, looking every ten minutes. A round's work ends half an
// hour after its computer came, and System Monitor then says so.
func (n *nightly) live(d time.Duration) {
	n.Helper()
	for end := n.clock().Add(d); n.clock().Before(end); {
		n.jump(min(10*time.Minute, end.Sub(n.clock())))
		// One look rents, the next ones start it and end it.
		for range 3 {
			if err := n.Tick(n.Context()); err != nil {
				n.Logf("look: %v", err)
			}
		}
		for _, r := range n.rentalsOn() {
			if n.tasks != nil && n.clock().Sub(r.StartedAt) >= 30*time.Minute {
				n.tasks.tasks[0].DoneOn = r.ComputerID()
			}
		}
	}
}

// jump moves the clock while this computer is off.
func (w *world) jump(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.at = w.at.Add(d)
}

func (n *nightly) rented() []*Rental {
	n.Helper()
	all, err := n.rentals(n.Context(), n.DB, `WHERE server_id<>'' ORDER BY started_at`)
	if err != nil {
		n.Fatal(err)
	}
	return all
}

func (n *nightly) round(at time.Time) *Operation {
	n.Helper()
	op, err := n.OperationByKey(n.Context(), person, RoundKey(n.approval, at))
	if err != nil {
		n.Fatal(err)
	}
	return op
}

func (n *nightly) change(c *rentalv1.ChangeRounds) (*Operation, *rentalv1.Review, error) {
	n.Helper()
	c.ApprovalId = n.approval
	return n.try(person, &rentalv1.Change{Action: &rentalv1.Change_ChangeRounds{ChangeRounds: c}})
}

func (n *nightly) due() int64 {
	n.Helper()
	check, err := n.Limit.Due(n.Context())
	if err != nil {
		n.Fatal(err)
	}
	return check.Due.Micros
}

func (w *world) rentalsOn() []*Rental {
	w.Helper()
	on, err := w.rentals(w.Context(), w.DB, `WHERE state='on'`)
	if err != nil {
		w.Fatal(err)
	}
	return on
}

func stamps(times ...time.Time) []*timestamppb.Timestamp {
	var out []*timestamppb.Timestamp
	for _, at := range times {
		out = append(out, timestamppb.New(at))
	}
	return out
}

func TestAWeekOfNightsWithOneSkipped(t *testing.T) {
	n := everyNight(t, 6)
	before := n.due()
	if _, review, err := n.change(&rentalv1.ChangeRounds{LeaveOut: stamps(n.nights[2])}); err != nil || review.AtMost.Micros >= 0 || len(review.Rounds.At) != 5 {
		t.Fatalf("leaving a night out: %v %v", review, err)
	}
	if n.due() >= before {
		t.Fatal("a skipped night still holds money")
	}
	n.live(7 * 24 * time.Hour)

	rented := n.rented()
	if len(rented) != 6 || n.fake.CreateCalls != 6 {
		t.Fatalf("%d computers after %d orders, want six", len(rented), n.fake.CreateCalls)
	}
	for _, r := range rented {
		if r.State != Ended || r.EndedBy != ByTasksDone || r.EndedAt.Sub(r.StartedAt) > time.Hour {
			t.Fatalf("a night's computer is %s, ended by %q after %v", r.State, r.EndedBy, r.EndedAt.Sub(r.StartedAt))
		}
		if r.StartedAt.Local().Day() == n.nights[2].Day() {
			t.Fatal("rented on the skipped night")
		}
	}
	for i, at := range n.nights {
		op := n.round(at)
		if i == 2 {
			if op.State != rentalv1.OperationState_OPERATION_STATE_CANCELLED || op.RentalID != "" {
				t.Fatalf("the skipped night is %v", op.State)
			}
		} else if op.RentalID == "" || n.get(op.RentalID).StartedAt.Sub(at) > 2*time.Minute {
			t.Fatalf("the night of %v was rented as %q", at, op.RentalID)
		}
	}
	if missed, _ := n.MissedRounds(n.Context()); len(missed) != 0 {
		t.Fatalf("a skipped night needs nobody: %v", missed)
	}
}

func TestTheReviewNamesEveryRoundAndTheirPrice(t *testing.T) {
	w := newWorld(t)
	nights := w.nights(5)
	review, err := w.Review(t.Context(), person, rentForTasks(smallOffer, time.Hour, nights, "t1"))
	if err != nil {
		t.Fatal(err)
	}
	if len(review.Rounds.At) != 5 || !review.Rounds.At[4].AsTime().Equal(nights[4]) || review.Rounds.AtMostEach.Micros != review.AtMost.Micros || review.Limit.Adds.Micros != 6*review.AtMost.Micros {
		t.Fatalf("%v", review)
	}
	fewer, err := w.Review(t.Context(), person, rentForTasks(smallOffer, time.Hour, nights[:4], "t1"))
	if err != nil || fewer.Digest == review.Digest {
		t.Fatalf("other rounds share a digest: %v", err)
	}
	for name, at := range map[string]time.Time{"before the first": w.clock().Add(-time.Hour), "next month": w.clock().AddDate(0, 1, 0)} {
		if _, err := w.Review(t.Context(), person, rentForTasks(smallOffer, time.Hour, []time.Time{at}, "t1")); err == nil {
			t.Errorf("a round %s was accepted", name)
		}
	}
}

// The money for later rounds is held from the yes on, and each round takes its
// own part of it and no more.
func TestEachRoundUsesTheMoneyHeldForIt(t *testing.T) {
	n := everyNight(t, 3)
	first, err := n.Operation(t.Context(), person, n.approval)
	if err != nil {
		t.Fatal(err)
	}
	most := first.AtMost.Micros
	if got := n.due(); got != 4*most {
		t.Fatalf("%d is promised, want four times %d", got, most)
	}
	n.live(time.Hour)
	n.live(n.nights[0].Sub(n.clock()))
	if len(n.rented()) != 2 {
		t.Fatalf("%d computers", len(n.rented()))
	}
	if got := n.due(); got > 4*most {
		t.Fatalf("a round was counted twice: %d is more than four times %d", got, most)
	}
}

func TestARoundIsRentedOnceWhateverHappens(t *testing.T) {
	for name, trouble := range map[string]func(*nightly){
		"it stops in the middle of a round": func(n *nightly) {},
		"the provider's reply is lost":      func(n *nightly) { n.fake.Set(func(f *provider.Fake) { f.LoseCreateResponse = true }) },
	} {
		t.Run(name, func(t *testing.T) {
			n := everyNight(t, 1)
			n.live(time.Hour)
			n.live(n.nights[0].Sub(n.clock()) - 10*time.Minute)
			trouble(n)
			n.jump(n.nights[0].Sub(n.clock()))
			// Every look is a new process on the same records, and two of them
			// look at once.
			for range 6 {
				first, second := n.restart(n.DB), n.restart(n.DB)
				done := make(chan struct{})
				go func() { defer close(done); _ = first.Tick(t.Context()) }()
				_ = second.Tick(t.Context())
				<-done
				n.jump(20 * time.Second)
			}
			if n.fake.CreateCalls != 2 || len(n.fake.Instances) != 1 {
				t.Fatalf("%d orders, %d servers are on", n.fake.CreateCalls, len(n.fake.Instances))
			}
			op := n.round(n.nights[0])
			if r := n.get(op.RentalID); r.State != On || !slices.Equal(r.TaskIDs, []string{"t1"}) {
				t.Fatalf("the round's computer is %s", r.State)
			}
		})
	}
}

func TestARoundThatCannotBeRentedSpendsNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*nightly)
		says   string
	}{
		"the price went up": {func(n *nightly) {
			n.fake.Set(func(f *provider.Fake) { f.Sells[0].Hourly = usd(0.02) })
		}, "The price went up after you agreed to it."},
		"the limit was lowered": {func(n *nightly) { n.limitTo(usd(0.001)) }, "This goes over your monthly limit."},
		"it is not sold any more": {func(n *nightly) {
			n.fake.Set(func(f *provider.Fake) { f.Sells = f.Sells[1:] })
		}, "Fake Cloud no longer offers this."},
	} {
		t.Run(name, func(t *testing.T) {
			n := everyNight(t, 2)
			n.live(time.Hour)
			tc.change(n)
			n.live(n.nights[0].Sub(n.clock()) + 10*time.Minute)
			op := n.round(n.nights[0])
			if op.State != rentalv1.OperationState_OPERATION_STATE_REFUSED || op.Reason != tc.says || n.fake.CreateCalls != 1 {
				t.Fatalf("%v %q after %d orders", op.State, op.Reason, n.fake.CreateCalls)
			}
			missed, err := n.MissedRounds(t.Context())
			if err != nil || len(missed) != 1 || missed[0].ID != op.ID {
				t.Fatalf("needs you: %v %v", missed, err)
			}
			if next := n.round(n.nights[1]); !next.unrented() {
				t.Fatalf("the next night is %v", next.State)
			}
		})
	}
}

// A computer that is still on would be paid for twice, and a round nobody can
// use any more is not worth paying for.
func TestARoundWaitsForTheOneBeforeUntilItIsTooLate(t *testing.T) {
	w := newWorld(t)
	tasks := &fakeTasks{tasks: []Task{{ID: "t1", Running: true}}}
	w.Tasks = tasks
	soon, late := w.clock().Add(4*time.Hour), w.clock().Add(9*time.Hour)
	op, _ := w.do(rentForTasks(smallOffer, 4*time.Hour, []time.Time{soon, late}, "t1"))
	n := &nightly{world: w, tasks: tasks, approval: op.ID, nights: []time.Time{soon, late}}
	n.pass(4*time.Hour + 10*time.Minute)
	if got := n.round(soon); !got.unrented() || n.fake.CreateCalls != 1 {
		t.Fatalf("rented beside the one before: %v", got.State)
	}
	tasks.tasks[0].DoneOn = ComputerID(op.RentalID)
	n.pass(10 * time.Minute)
	if got := n.round(soon); got.RentalID == "" {
		t.Fatalf("not rented after the one before ended: %v %q", got.State, got.Reason)
	}
	n.jump(late.Add(startGrace + time.Minute).Sub(n.clock()))
	calls := n.fake.CreateCalls
	n.pass(time.Minute)
	if got := n.round(late); got.State != rentalv1.OperationState_OPERATION_STATE_REFUSED || n.fake.CreateCalls != calls {
		t.Fatalf("a late round is %v after %d orders", got.State, n.fake.CreateCalls-calls)
	}
}

func TestStoppingTakesBackEverythingStillToCome(t *testing.T) {
	w := newWorld(t)
	nights := w.nights(4)
	c := rentForTasks(smallOffer, time.Hour, nights[1:], "t1")
	c.GetRent().StartAt = timestamppb.New(nights[0])
	op, _ := w.do(c)
	n := &nightly{world: w, approval: op.ID, nights: nights}
	// The provider is away. Stopping asks nothing of it.
	n.fake.FailWith("offers", provider.ErrKeyRefused)
	if _, review, err := n.change(&rentalv1.ChangeRounds{LeaveOutRest: true}); err != nil || len(review.Rounds.GetAt()) != 0 {
		t.Fatalf("%v %v", review, err)
	}
	if got := n.due(); got != 0 {
		t.Fatalf("%d is still promised", got)
	}
	n.live(3 * 24 * time.Hour)
	if n.fake.CreateCalls != 0 {
		t.Fatalf("rented %d times after it was stopped", n.fake.CreateCalls)
	}
}

func TestMovingAndBringingBackRounds(t *testing.T) {
	n := everyNight(t, 3)
	if _, _, err := n.change(&rentalv1.ChangeRounds{LeaveOut: stamps(n.nights[1])}); err != nil {
		t.Fatal(err)
	}
	_, review, err := n.change(&rentalv1.ChangeRounds{Add: stamps(n.nights[1])})
	if err != nil || len(review.Rounds.At) != 3 || review.AtMost.Micros <= 0 || !n.round(n.nights[1]).unrented() {
		t.Fatalf("bringing a night back: %v %v", review, err)
	}
	later := []time.Time{n.nights[0].Add(time.Hour), n.nights[1].Add(time.Hour), n.nights[2].Add(time.Hour)}
	if _, review, err = n.change(&rentalv1.ChangeRounds{Add: stamps(later...), LeaveOutRest: true}); err != nil || review.AtMost.Micros != 0 {
		t.Fatalf("another hour costs %v, %v", review.GetAtMost(), err)
	}
	n.live(4 * 24 * time.Hour)
	if got := n.rented(); len(got) != 4 || got[1].StartedAt.Before(later[0].Add(-taskSetup(got[1].Offer))) || got[1].StartedAt.After(later[0]) {
		t.Fatalf("%d computers, the first night's at %v", len(got), got[1].StartedAt)
	}
}

// tonight rents one computer for a task six hours from now.
func tonight(t *testing.T) (*nightly, *Operation, *rentalv1.Review, time.Time) {
	t.Helper()
	w := newWorld(t)
	at := w.clock().Add(6 * time.Hour).Truncate(time.Second)
	c := rentForTasks(smallOffer, time.Hour, nil, "t1")
	c.GetRent().StartAt = timestamppb.New(at)
	op, review := w.do(c)
	return &nightly{world: w, approval: op.ID}, op, review, at
}

// It starts early enough to be ready, and stays the same computer when its
// task moves.
func TestAComputerForTonightMovesWithItsTask(t *testing.T) {
	n, op, review, at := tonight(t)
	const setup = 2*time.Minute + monitorSetup
	r := n.want(op.RentalID, Held)
	if !r.StartsAt.Equal(at.Add(-setup)) || !review.ReadyAbout.AsTime().Equal(at) {
		t.Fatalf("it starts at %v and is ready at %v for %v", r.StartsAt, review.ReadyAbout.AsTime(), at)
	}
	due, length := n.due(), r.EndsAt.Sub(r.StartsAt)
	// The last move goes back to a time it had before.
	for _, later := range []time.Duration{time.Hour, 2 * time.Hour, time.Hour} {
		_, review, err := n.change(&rentalv1.ChangeRounds{Add: stamps(at.Add(later)), LeaveOutRest: true})
		if err != nil || review.AtMost.Micros != 0 || n.due() != due {
			t.Fatalf("moving it costs %v, %d is promised instead of %d, %v", review.GetAtMost(), n.due(), due, err)
		}
		r = n.want(op.RentalID, Held)
		if !r.StartsAt.Equal(at.Add(later-setup)) || r.EndsAt.Sub(r.StartsAt) != length || n.round(at.Add(later)).RentalID != r.ID {
			t.Fatalf("moved by %v, it starts at %v and ends at %v", later, r.StartsAt, r.EndsAt)
		}
	}
	n.jump(at.Add(time.Hour - setup - time.Minute).Sub(n.clock()))
	n.pass(0)
	if n.fake.CreateCalls != 0 {
		t.Fatal("it started before its time")
	}
	n.pass(time.Minute)
	n.want(op.RentalID, On)
	if n.fake.CreateCalls != 1 {
		t.Fatalf("%d orders", n.fake.CreateCalls)
	}
}

func TestAMovedComputerCanStillBeTakenBack(t *testing.T) {
	n, op, _, at := tonight(t)
	for _, c := range []*rentalv1.ChangeRounds{{Add: stamps(at.Add(time.Hour)), LeaveOutRest: true}, {LeaveOutRest: true}} {
		if _, _, err := n.change(c); err != nil {
			t.Fatal(err)
		}
	}
	n.want(op.RentalID, NeverStarted)
	n.jump(8 * time.Hour)
	n.pass(0)
	if n.due() != 0 || n.fake.CreateCalls != 0 {
		t.Fatalf("%d is promised after %d orders", n.due(), n.fake.CreateCalls)
	}
}

// The yes was for the month of the task, so no money moves to the one before.
func TestARoundJustAfterMidnightStaysInItsMonth(t *testing.T) {
	first := limit.MonthOf(time.Date(2026, 6, 10, 12, 0, 0, 0, time.Local)).End
	if got := startFor(first.Add(time.Minute), 5*time.Minute); !got.Equal(first) {
		t.Fatalf("it starts at %v", got)
	}
	if got := startFor(first.Add(time.Hour), 5*time.Minute); !got.Equal(first.Add(55 * time.Minute)) {
		t.Fatalf("it starts at %v", got)
	}
}

// The list and the review of the same rent say the same.
func TestAnOfferForATaskCostsWhatItsReviewSays(t *testing.T) {
	w := newWorld(t)
	for name, at := range map[string]*timestamppb.Timestamp{"now": nil, "tonight": timestamppb.New(w.clock().Add(6 * time.Hour))} {
		c := rentForTasks(smallOffer, time.Hour, nil, "t1")
		c.GetRent().StartAt = at
		review, err := w.Review(t.Context(), person, c)
		if err != nil {
			t.Fatal(err)
		}
		list, err := w.ListOffers(t.Context(), OfferQuery{ForTasks: c.GetRent().GetForTasks(), StartAt: at})
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(list.Offers, func(o *rentalv1.Offer) bool { return o.Id == smallOffer })
		if i < 0 || list.Offers[i].AtMost.GetMicros() != review.AtMost.GetMicros() || list.Offers[i].About.GetMicros() != review.About.GetMicros() {
			t.Fatalf("%s: the list says %v, the review %v", name, list.Offers, review.AtMost)
		}
	}
}

// A task has one yes. Renting for it somewhere else takes back the old one,
// also a first computer that has not started.
func TestANewYesReplacesTheOldOne(t *testing.T) {
	w := newWorld(t)
	nights := w.nights(3)
	c := rentForTasks(smallOffer, time.Hour, nights[1:], "t1")
	c.GetRent().StartAt = timestamppb.New(nights[0])
	old, _ := w.do(c)
	c = rentForTasks(bigOffer, time.Hour, nights[1:], "t1")
	c.GetRent().StartAt = timestamppb.New(nights[0])
	w.do(c)
	w.want(old.RentalID, NeverStarted)
	w.Tasks = &fakeTasks{tasks: []Task{{ID: "t1"}}}
	w.jump(nights[0].Sub(w.clock()))
	w.pass(time.Minute)
	if w.fake.CreateCalls != 1 || !slices.ContainsFunc(w.rentalsOn(), func(r *Rental) bool { return r.Size == "big" }) {
		t.Fatalf("%d orders, %v", w.fake.CreateCalls, w.fake.Instances)
	}
}

func TestOnlyAPersonAgreesToLaterRounds(t *testing.T) {
	n := everyNight(t, 2)
	robot := Actor{Owner: "me", Everything: true, Agent: &Agent{ID: "a1", Name: "Scout"}}
	n.Allowance = &allowance{verdict: Verdict{Allowed: true}}
	for name, c := range map[string]*rentalv1.Change{
		"rent again later": rentForTasks(smallOffer, time.Hour, n.nights, "t2"),
		"add a round":      {Action: &rentalv1.Change_ChangeRounds{ChangeRounds: &rentalv1.ChangeRounds{ApprovalId: n.approval, Add: stamps(n.nights[0].Add(time.Hour))}}},
	} {
		for who, actor := range map[string]Actor{"an agent": robot, "another app": {Owner: "deployment-manager", Service: true, Everything: true}} {
			if op, _, err := n.try(actor, c); !refusedWith(err, rentalv1.Gate_GATE_CANNOT) {
				t.Errorf("%s could %s: %v %v", who, name, op, err)
			}
		}
	}
}

func TestTheMonthEndsWithAQuestion(t *testing.T) {
	n := everyNight(t, 21) // From the 10th to the 31st of March.
	april := n.nights[20].AddDate(0, 0, 1)
	goOn := &rentalv1.Change{Action: &rentalv1.Change_ChangeRounds{ChangeRounds: &rentalv1.ChangeRounds{ApprovalId: n.approval, Add: stamps(april, april.AddDate(0, 0, 1))}}}
	n.tasks.goOn = goOn
	ask := func() []GoOn {
		t.Helper()
		list, err := n.AskToGoOn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	n.live(10 * 24 * time.Hour)
	if got := ask(); len(got) != 0 {
		t.Fatalf("asked ten days too early: %+v", got)
	}
	n.live(8 * 24 * time.Hour)
	got := ask()
	if len(got) != 1 || got[0].TaskID != "t1" || got[0].Month.Start.Month() != time.April || len(got[0].Rounds.At) != 2 || got[0].Rounds.AtMost.GetMicros() != 2*got[0].Rounds.AtMostEach.GetMicros() {
		t.Fatalf("%+v", got)
	}
	// Nobody answers.
	n.live(6 * 24 * time.Hour)
	last := n.rented()[len(n.rented())-1]
	if last.StartedAt.Local().Month() != time.March || last.StartedAt.Local().Day() != 31 {
		t.Fatalf("the last computer is from %v", last.StartedAt)
	}
	if got := ask(); len(got) != 1 || got[0].AskedFrom != limit.MonthOf(april).Start.Add(-askAhead) {
		t.Fatalf("the question went away unanswered, or became another: %+v", got)
	}
	// A yes, even a late one, covers April only.
	later := stamps(n.nights[20].AddDate(0, 0, 6), n.nights[20].AddDate(0, 0, 7))
	goOn.GetChangeRounds().Add = later
	if _, _, err := n.try(person, goOn); err != nil {
		t.Fatal(err)
	}
	if got := ask(); len(got) != 0 {
		t.Fatalf("asked again after a yes: %+v", got)
	}
	n.live(4 * 24 * time.Hour)
	if last := n.rented()[len(n.rented())-1]; last.StartedAt.Local().Month() != time.April {
		t.Fatalf("nothing was rented after the yes; the last is from %v", last.StartedAt)
	}
}

func TestCancellingOneRoundLeavesTheOthers(t *testing.T) {
	n := everyNight(t, 2)
	if _, err := n.Cancel(t.Context(), person, n.round(n.nights[0]).ID); err != nil {
		t.Fatal(err)
	}
	n.live(3 * 24 * time.Hour)
	if got := n.rented(); len(got) != 2 || got[1].StartedAt.Local().Day() != n.nights[1].Day() {
		t.Fatalf("%d computers", len(got))
	}
	// What was rented cannot be left out any more, and says so.
	if _, err := n.Cancel(t.Context(), person, n.round(n.nights[1]).ID); err == nil {
		t.Fatal("cancelled a round that already ran")
	}
}

func TestTheSamePressForRoundsCountsOnce(t *testing.T) {
	w := newWorld(t)
	review, err := w.Review(t.Context(), person, rentForTasks(smallOffer, time.Hour, w.nights(3), "t1"))
	if err != nil {
		t.Fatal(err)
	}
	key := uuid.NewString()
	for range 3 {
		if _, err := w.Apply(t.Context(), person, review.Digest, key); err != nil {
			t.Fatal(err)
		}
	}
	open, err := w.Operations(t.Context(), person, true, "")
	if err != nil || len(open) != 4 {
		t.Fatalf("%d open operations, want the first and three later: %v", len(open), err)
	}
}
