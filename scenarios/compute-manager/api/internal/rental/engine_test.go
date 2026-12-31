package rental

import (
	"compute-manager/internal/limit"
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"compute-manager/internal/provider"

	"github.com/google/uuid"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestEndsOnTimeAndProvesEveryPartIsGone(t *testing.T) { // [REQ:COMPUTEM-P0-006] [REQ:COMPUTEM-P1-007]
	w := newWorld(t)
	id := w.rent(smallOffer, 2)
	if got := w.get(id); got.MachineID == "" || len(got.Resources) != 3 {
		t.Fatalf("joined as %q with %v, want a joined computer with a server, a disk and an address", got.MachineID, got.Resources)
	}
	w.pass(2 * time.Hour)
	w.want(id, Ended)
	if left := w.fake.Charging(); len(left) != 0 {
		t.Fatalf("still charging for %v", left)
	}
	receipt, err := w.Receipt(t.Context(), person, id)
	if err != nil {
		t.Fatal(err)
	}
	if !receipt.ReallyGone || len(receipt.Gone) != 3 || receipt.EndedBy != ByEndTime {
		t.Fatalf("receipt %v", receipt)
	}
	if receipt.Cost.Micros != 20_000 || receipt.Cost.Micros > receipt.AtMost.Micros {
		t.Fatalf("two hours cost %v, at most %v", receipt.Cost, receipt.AtMost)
	}
}

func TestRestartInTheMiddleOfAnEnd(t *testing.T) { // [REQ:COMPUTEM-P0-006]
	w := newWorld(t)
	id := w.rent(smallOffer, 1)
	w.fake.FailWith("confirm", provider.ErrFakeOffline)
	w.pass(time.Hour)
	w.want(id, StillCharging)
	w.fake.FailWith("confirm", nil)
	w.Engine = w.restart(w.DB)
	w.pass(2 * time.Minute)
	w.want(id, Ended)
	if left := w.fake.Charging(); len(left) != 0 {
		t.Fatalf("still charging for %v", left)
	}
}

func TestLostCreateReplyIsNeverBoughtTwice(t *testing.T) { // [REQ:COMPUTEM-P0-002]
	w := newWorld(t)
	w.fake.Set(func(f *provider.Fake) { f.LoseCreateResponse = true })
	op, _ := w.do(rentFor(smallOffer, 2*time.Hour))
	w.pass(0)
	w.Engine = w.restart(w.DB)
	w.pass(time.Minute)
	w.want(op.RentalID, On)
	if w.fake.CreateCalls != 1 {
		t.Fatalf("asked %d times", w.fake.CreateCalls)
	}
	w.pass(2 * time.Hour)
	w.want(op.RentalID, Ended)
}

// Nothing seems to happen for a quarter of an hour, so it has to say why.
func TestAWaitAfterALostReplySaysWhy(t *testing.T) {
	w := newWorld(t)
	w.fake.FailWith("create", provider.ErrCreateResponseLost)
	rent, _ := w.do(rentFor(smallOffer, 2*time.Hour))
	w.pass(time.Minute)
	why := func(id string) string {
		op, err := w.Operation(t.Context(), person, id)
		if err != nil || !op.Open() {
			t.Fatalf("%v, %v", op, err)
		}
		return op.Reason
	}
	if why(rent.ID) == "" {
		t.Fatal("the start waits and does not say why")
	}
	end, _ := w.do(on(rent.RentalID, &rentalv1.EndNow{}))
	w.pass(time.Minute)
	if why(end.ID) == "" {
		t.Fatal("the end waits and does not say why")
	}
	w.pass(lostAfter)
	if op, _ := w.Operation(t.Context(), person, end.ID); op.Open() {
		t.Fatalf("it still waits: %v", op)
	}
}

// The limit is for the whole bill of an account, whoever made what is in it.
// What others made in the account is reported and named, and never takes room:
// a server a person started by hand is not this manager's to hold back. What
// this manager started still counts.
func TestWhatOthersMadeInTheAccountIsReportedAndTakesNoRoom(t *testing.T) {
	w := newWorld(t)
	theirs := limit.Commitment{ID: "found:fake/1", Price: limit.Price{Currency: "USD", MonthlyMicros: 90_000_000}, From: limit.MonthOf(w.clock()).Start}
	w.Limit.Elsewhere = func(context.Context, limit.Querier) ([]limit.Commitment, []limit.Unpriced, error) {
		return []limit.Commitment{theirs}, []limit.Unpriced{{ID: "found:fake/2", Name: "Old box"}}, nil
	}
	id := w.rent(smallOffer, 1)
	due, err := w.Limit.Due(t.Context())
	if err != nil || due.Due.Micros <= 0 {
		t.Fatalf("what this manager started is not counted: %v, %v", due.Due, err)
	}
	if due.Account == nil || due.Account.Micros < 90_000_000 {
		t.Fatalf("a person's own server is not reported: %v", due.Account)
	}
	// Far more than the limit, and the ceiling still lets this manager rent:
	// only its own spending is gated.
	theirs.Price.MonthlyMicros = 900_000_000
	if _, _, err := w.try(person, rentFor(smallOffer, time.Hour)); err != nil {
		t.Fatalf("a person's own server held this manager back: %v", err)
	}
	// What nobody knows the price of is named.
	seen, err := w.Review(t.Context(), person, rentFor(smallOffer, time.Hour))
	if err != nil || !slices.ContainsFunc(seen.Consequences, func(c *rentalv1.Consequence) bool { return c.Kind == "price_unknown" && c.Subject == "Old box" }) {
		t.Fatalf("%v, %v", seen, err)
	}
	// What is on stays on, and can always be made shorter.
	w.pass(time.Minute)
	w.want(id, On)
	w.do(on(id, &rentalv1.EndNow{}))
	w.pass(time.Minute)
	w.want(id, Ended)
}

func TestLostReplyWithNoServerFreesTheMoney(t *testing.T) { // [REQ:COMPUTEM-P0-002]
	w := newWorld(t)
	w.fake.FailWith("create", provider.ErrCreateResponseLost)
	op, _ := w.do(rentFor(smallOffer, 2*time.Hour))
	w.fake.FailWith("list", provider.ErrFakeOffline)
	w.pass(30 * time.Minute)
	w.want(op.RentalID, Starting)
	w.fake.FailWith("list", nil)
	w.pass(time.Minute)
	w.want(op.RentalID, NeverStarted)
	due, err := w.Limit.Due(t.Context())
	if err != nil || due.Due.Micros != 0 || w.fake.CreateCalls != 1 {
		t.Fatalf("due %v after %d orders, %v", due.Due, w.fake.CreateCalls, err)
	}
}

func TestRefusedEndKeepsTryingAndCounting(t *testing.T) { // [REQ:COMPUTEM-P0-007]
	for name, cause := range map[string]error{"refused key": provider.ErrKeyRefused, "no answer": provider.ErrFakeOffline} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			id := w.rent(smallOffer, 1)
			w.fake.Set(func(f *provider.Fake) { f.Fail = map[string]error{"end": cause, "confirm": cause} })
			w.pass(time.Hour)
			first := w.want(id, StillCharging)
			before, _, _ := w.SoFar(t.Context(), first)
			w.pass(5 * time.Hour)
			later := w.want(id, StillCharging)
			after, _, _ := w.SoFar(t.Context(), later)
			if later.Tries-first.Tries < 280 || after.Micros <= before.Micros {
				t.Fatalf("%d tries, %v then %v: it must try every minute and keep counting", later.Tries-first.Tries, before, after)
			}
			w.fake.Set(func(f *provider.Fake) { f.Fail = nil })
			w.pass(2 * time.Minute)
			done := w.want(id, Ended)
			if done.Cost.Micros < after.Micros {
				t.Fatalf("settled at %v, below the %v already counted", done.Cost, after)
			}
		})
	}
}

// Another account's key answers "not found" for every server of this one.
func TestAnotherAccountsKeyProvesNothing(t *testing.T) { // [REQ:COMPUTEM-P0-006]
	w := newWorld(t)
	id := w.rent(smallOffer, 1)
	w.fake.Set(func(f *provider.Fake) { f.Account = "someone else"; f.Instances = nil })
	w.pass(2 * time.Hour)
	if r := w.want(id, StillCharging); len(r.remaining()) != 3 {
		t.Fatalf("believed %v", r.Resources)
	}
}

func TestEndedOnTheProvidersOwnSite(t *testing.T) {
	w := newWorld(t)
	id := w.rent(smallOffer, 5)
	if err := w.fake.Destroy(t.Context(), w.get(id).ServerID); err != nil {
		t.Fatal(err)
	}
	w.pass(20 * time.Minute)
	if r := w.want(id, Ended); r.EndedBy != ByOutside || len(w.fake.Charging()) != 0 {
		t.Fatalf("ended by %q with %v left", r.EndedBy, w.fake.Charging())
	}
}

func TestTwoAtOnceCannotBothTakeTheLastRoom(t *testing.T) { // [REQ:COMPUTEM-P0-008]
	w := newWorld(t)
	w.limitTo(usd(0.45))
	var digests []string
	for _, name := range []string{"one", "two"} {
		c := rentFor(bigOffer, 3*time.Hour)
		c.GetRent().Name = name
		review, err := w.Review(t.Context(), person, c)
		if err != nil || review.Gate != rentalv1.Gate_GATE_UNSPECIFIED {
			t.Fatalf("%v %v", review, err)
		}
		digests = append(digests, review.Digest)
	}
	var wg sync.WaitGroup
	errs := make([]error, len(digests))
	for i, digest := range digests {
		wg.Go(func() { _, errs[i] = w.Apply(t.Context(), person, digest, uuid.NewString()) })
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) || !refusedWith(errs[0], rentalv1.Gate_GATE_OVER_LIMIT) && !refusedWith(errs[1], rentalv1.Gate_GATE_OVER_LIMIT) {
		t.Fatalf("want exactly one refused at the limit, got %v and %v", errs[0], errs[1])
	}
}

func TestSamePressTwiceRentsOnce(t *testing.T) { // [REQ:COMPUTEM-P0-002]
	w := newWorld(t)
	review, err := w.Review(t.Context(), person, rentFor(smallOffer, time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	ops := make([]*Operation, 4)
	for i := range ops {
		wg.Go(func() { ops[i], _ = w.Apply(t.Context(), person, review.Digest, "one single press") })
	}
	wg.Wait()
	w.pass(0)
	for _, op := range ops {
		if op == nil || op.ID != ops[0].ID {
			t.Fatalf("got %v", ops)
		}
	}
	if w.fake.CreateCalls != 1 {
		t.Fatalf("rented %d times", w.fake.CreateCalls)
	}
}

func TestNoLimitMeansNoRenting(t *testing.T) { // [REQ:COMPUTEM-P0-008]
	w := newWorld(t)
	if _, err := w.DB.Exec(`DELETE FROM spending_limit`); err != nil {
		t.Fatal(err)
	}
	_, review, err := w.try(person, rentFor(smallOffer, time.Hour))
	if review.GetGate() != rentalv1.Gate_GATE_NO_LIMIT_SET || !refusedWith(err, rentalv1.Gate_GATE_NO_LIMIT_SET) || w.fake.CreateCalls != 0 {
		t.Fatalf("%v, %v", review, err)
	}
}

// Everything that can cost money is refused at the limit, in the review and
// again when it is applied, and what is already on stays on.
func TestEveryPaidActionStopsAtTheLimit(t *testing.T) { // [REQ:COMPUTEM-P0-008]
	far := func(w *world) time.Time { return w.clock().Add(200 * time.Hour) }
	actions := map[string]func(w *world) *rentalv1.Change{
		"rent for hours":            func(w *world) *rentalv1.Change { return rentFor(bigOffer, time.Hour) },
		"rent to keep":              func(w *world) *rentalv1.Change { return rentToKeep(smallOffer) },
		"rent for a task":           func(w *world) *rentalv1.Change { return rentForTasks(bigOffer, time.Hour, nil, "t1") },
		"rent for a repeating task": func(w *world) *rentalv1.Change { return rentForTasks(smallOffer, time.Hour, w.nights(20), "t1") },
		"make it longer":            func(w *world) *rentalv1.Change { return on(w.rent(smallOffer, 2), far(w)) },
		"keep it for a slow task":   func(w *world) *rentalv1.Change { return on(w.rent(smallOffer, 2), &rentalv1.Keep{}) },
		"end when tasks are done": func(w *world) *rentalv1.Change {
			w.Tasks = &fakeTasks{tasks: []Task{{ID: "t1", Running: true, EndsAt: far(w)}}}
			return on(w.rent(smallOffer, 2), &rentalv1.EndAfterTasks{})
		},
		"a planned task makes it longer": func(w *world) *rentalv1.Change {
			w.Tasks = &fakeTasks{tasks: []Task{{ID: "t1", Running: true, EndsAt: w.clock().Add(time.Hour)}}}
			op, _ := w.do(rentForTasks(smallOffer, time.Hour, nil, "t1"))
			w.pass(0)
			return on(op.RentalID, far(w))
		},
		"bring back an ended one": func(w *world) *rentalv1.Change {
			w.Copier = &fakeCopier{verified: true, kept: w.clock().Add(30 * 24 * time.Hour)}
			id := w.rent(smallOffer, 2)
			w.do(on(id, &rentalv1.EndNow{CopyFiles: true}))
			w.pass(5 * time.Minute)
			w.want(id, Ended)
			return on(id, &rentalv1.BringBack{Duration: durationpb.New(100 * time.Hour)})
		},
		"bring back a parked one": func(w *world) *rentalv1.Change {
			id := w.rent(smallOffer, 2)
			w.do(on(id, &rentalv1.Park{}))
			w.pass(5 * time.Minute)
			w.want(id, Parked)
			return on(id, &rentalv1.BringBack{Duration: durationpb.New(100 * time.Hour)})
		},
	}
	for name, action := range actions {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			c := action(w)
			if review, err := w.Review(t.Context(), person, c); err != nil || review.Gate != rentalv1.Gate_GATE_UNSPECIFIED {
				t.Fatalf("with room it must be allowed: %v %v", review, err)
			}
			due, err := w.Limit.Due(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			due.Due.Micros += 50_000
			w.limitTo(due.Due)
			calls := w.fake.CreateCalls
			_, review, err := w.try(person, c)
			if review.GetGate() != rentalv1.Gate_GATE_OVER_LIMIT || review.GetLimit().GetOverBy() == nil || !refusedWith(err, rentalv1.Gate_GATE_OVER_LIMIT) {
				t.Fatalf("review %v, apply %v", review, err)
			}
			w.pass(time.Minute)
			if w.fake.CreateCalls != calls {
				t.Fatal("the provider was asked anyway")
			}
		})
	}
}

func TestOverTheLimitNeverEndsWhatIsOn(t *testing.T) { // [REQ:COMPUTEM-P0-008]
	w := newWorld(t)
	id := w.rent(bigOffer, 10)
	w.limitTo(usd(0.01))
	w.pass(time.Hour)
	w.want(id, On)
	if _, _, err := w.try(person, on(id, w.clock().Add(2*time.Hour))); err != nil {
		t.Fatalf("making it shorter needs no room: %v", err)
	}
}

func TestLaterAndEarlierEnds(t *testing.T) { // [REQ:COMPUTEM-P0-010]
	for _, tc := range []struct {
		name          string
		chosen, awake bool
		laterCounts   bool
	}{
		{"the watcher confirms", true, true, true},
		{"the watcher is quiet", true, false, false},
		{"nobody keeps watch", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			watch := &fakeWatch{chosen: tc.chosen, awake: tc.awake, engine: func() *Engine { return w.Engine }}
			w.Watch = watch
			id := w.rent(smallOffer, 4)
			old := w.get(id).EndsAt
			later := w.clock().Add(8 * time.Hour)
			due, _ := w.Limit.Due(t.Context())
			op, _ := w.do(on(id, later))
			got := w.get(id)
			if counts := got.EndsAt.Equal(later); counts != tc.laterCounts || !counts && !got.EndsAt.Equal(old) {
				t.Fatalf("ends %v, was %v, asked %v", got.EndsAt, old, later)
			}
			if tc.laterCounts != (op.State == rentalv1.OperationState_OPERATION_STATE_DONE) {
				t.Fatalf("operation %v %q", op.State, op.Reason)
			}
			if now, _ := w.Limit.Due(t.Context()); !tc.laterCounts && now.Due.Micros != due.Due.Micros {
				t.Fatalf("a refused end still costs %v instead of %v", now.Due, due.Due)
			}
			if tc.chosen && tc.awake {
				if last := watch.lists[len(watch.lists)-1]; len(last.Entries) != 1 || !last.Entries[0].EndsAt.Equal(later) || len(last.Entries[0].Resources) != 3 || last.Entries[0].Account != "acme" {
					t.Fatalf("the watcher holds %+v", last)
				}
			}
			sooner := w.clock().Add(time.Hour)
			w.do(on(id, sooner))
			if got := w.get(id); !got.EndsAt.Equal(sooner) {
				t.Fatalf("a shorter end must stand anyway, got %v", got.EndsAt)
			}
			w.pass(time.Hour + 5*time.Minute)
			w.want(id, Ended)
		})
	}
}

func TestOnlyANamedChoiceHasNoEnd(t *testing.T) { // [REQ:COMPUTEM-P0-010]
	w := newWorld(t)
	for name, c := range map[string]*rentalv1.Change{
		"no term":       {Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{OfferId: smallOffer}}},
		"zero duration": rentFor(smallOffer, 0),
		"keep unset":    {Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{OfferId: smallOffer, Term: &rentalv1.Rent_Keep{}}}},
	} {
		if _, _, err := w.try(person, c); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	id := w.rent(smallOffer, 1)
	if _, _, err := w.try(person, &rentalv1.Change{ComputerId: ComputerID(id), Action: &rentalv1.Change_ChangeEnd{ChangeEnd: &rentalv1.ChangeEnd{EndsAt: &timestamppb.Timestamp{}}}}); err == nil {
		t.Error("a zero end was accepted")
	}
	if _, _, err := w.try(person, &rentalv1.Change{ComputerId: ComputerID(id), Action: &rentalv1.Change_ChangeEnd{ChangeEnd: &rentalv1.ChangeEnd{}}}); err == nil {
		t.Error("a missing end was accepted")
	}
	if _, _, err := w.try(Actor{Owner: "deployment-manager", Service: true, Everything: true}, on(id, &rentalv1.Keep{})); err == nil {
		t.Error("another app kept a computer on")
	}
	w.do(on(id, &rentalv1.Keep{}))
	w.pass(3 * time.Hour)
	if r := w.want(id, On); !r.Kept {
		t.Fatal("a person kept it on")
	}
	due, _ := w.Limit.Due(t.Context())
	if due.Due.Micros < 4_900_000 {
		t.Fatalf("a kept computer counts to the end of the month, got %v", due.Due)
	}
}

func TestTenRentalsNeverCostMoreThanAtMost(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	w := newWorld(t)
	var ids []string
	for i := range 10 {
		hours := 0.5 + float64(i)*0.73
		ids = append(ids, w.rent([]string{smallOffer, bigOffer}[i%2], hours))
		w.pass(time.Duration(i*7) * time.Minute)
	}
	w.pass(9 * time.Hour)
	for _, id := range ids {
		r := w.want(id, Ended)
		if r.Cost.Micros > r.AtMost.Micros || r.Cost.Micros == 0 {
			t.Errorf("cost %v, at most %v", r.Cost, r.AtMost)
		}
	}
}

func TestCancelBeforeTheStart(t *testing.T) {
	w := newWorld(t)
	c := rentFor(smallOffer, time.Hour)
	c.GetRent().StartAt = timestamppb.New(w.clock().Add(3 * time.Hour))
	op, _ := w.do(c)
	if op.State != rentalv1.OperationState_OPERATION_STATE_HELD {
		t.Fatalf("state %v", op.State)
	}
	w.pass(time.Hour)
	if _, err := w.Cancel(t.Context(), person, op.ID); err != nil {
		t.Fatal(err)
	}
	w.pass(4 * time.Hour)
	due, _ := w.Limit.Due(t.Context())
	if w.fake.CreateCalls != 0 || due.Due.Micros != 0 {
		t.Fatalf("%d orders, %v promised", w.fake.CreateCalls, due.Due)
	}
}

func TestHeldStartChecksPriceAndStockAgain(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	for name, change := range map[string]func(*provider.Offer){
		"sold out": func(o *provider.Offer) { o.Available = new(bool) },
		"dearer":   func(o *provider.Offer) { o.Hourly = usd(0.02) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			c := rentFor(smallOffer, time.Hour)
			c.GetRent().StartAt = timestamppb.New(w.clock().Add(time.Hour))
			op, _ := w.do(c)
			w.fake.Set(func(f *provider.Fake) {
				f.Sells = slices.Clone(f.Sells)
				change(&f.Sells[0])
			})
			w.pass(time.Hour + time.Minute)
			w.want(op.RentalID, NeverStarted)
			got, _ := w.Operation(t.Context(), person, op.ID)
			if w.fake.CreateCalls != 0 || got.State != rentalv1.OperationState_OPERATION_STATE_REFUSED || got.NextBest.GetId() != bigOffer {
				t.Fatalf("%d orders, %v", w.fake.CreateCalls, got)
			}
		})
	}
}

func TestOwnAccountNeedsNoVrooliCredit(t *testing.T) { // [REQ:COMPUTEM-P0-011]
	w := newWorld(t)
	w.Credits = fakeCredits{err: provider.ErrFakeOffline}
	id := w.rent(smallOffer, 1)
	w.pass(time.Hour)
	w.want(id, Ended)
}

func TestPriceThatChangedNeedsAnotherLook(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	w := newWorld(t)
	review, err := w.Review(t.Context(), person, rentFor(smallOffer, time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	w.fake.Set(func(f *provider.Fake) { f.Sells = slices.Clone(f.Sells); f.Sells[0].Hourly = usd(0.05) })
	if _, err := w.Apply(t.Context(), person, review.Digest, uuid.NewString()); err != ErrReviewChanged || w.fake.CreateCalls != 0 {
		t.Fatalf("rented %d at a price nobody saw, %v", w.fake.CreateCalls, err)
	}
	_, again := w.do(rentFor(smallOffer, time.Hour))
	if again.AtMost.Micros != usd(0.05).Micros {
		t.Fatalf("the next look still says %v", again.AtMost)
	}
}

func TestSoldOut(t *testing.T) {
	w := newWorld(t)
	set := func(stock bool) {
		w.fake.Set(func(f *provider.Fake) { f.Sells = slices.Clone(f.Sells); f.Sells[0].Available = &stock })
	}
	seen, err := w.Review(t.Context(), person, rentFor(smallOffer, time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	set(false)
	op, err := w.Apply(t.Context(), person, seen.Digest, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	w.pass(0)
	if op, err = w.Operation(t.Context(), person, op.ID); err != nil || op.State != rentalv1.OperationState_OPERATION_STATE_REFUSED || op.NextBest == nil || w.fake.CreateCalls != 0 {
		t.Fatalf("sold out since the look must say so, with the next best: %v, %v", op, err)
	}
	// Whoever was shown that it is sold out cannot press it.
	if _, review, err := w.try(person, rentFor(smallOffer, time.Hour)); !errors.Is(err, ErrReviewChanged) {
		t.Fatalf("got %v after %v", err, review)
	}
}

// The price may move after the press too, while the start is prepared.
func TestNothingIsBoughtAtAPriceNobodySaw(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	dearer := func(f *provider.Fake) { f.Sells = slices.Clone(f.Sells); f.Sells[0].Hourly = usd(0.05) }
	silent := func(f *provider.Fake) { f.Fail = map[string]error{"offers": provider.ErrFakeOffline} }
	for name, c := range map[string]struct {
		change func(*provider.Fake)
		wait   time.Duration
	}{"it went up": {dearer, time.Minute}, "it cannot be read": {silent, 2 * time.Hour}} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			op, _ := w.do(rentFor(smallOffer, 3*time.Hour))
			w.fake.Set(c.change)
			w.pass(c.wait)
			r := w.want(op.RentalID, NeverStarted)
			due, err := w.Limit.Due(t.Context())
			if err != nil || w.fake.CreateCalls != 0 || due.Due.GetMicros() != 0 || r.Failure == "" {
				t.Fatalf("rented %d, %v promised, %q, %v", w.fake.CreateCalls, due.Due, r.Failure, err)
			}
		})
	}
}

func TestTwoWindowsWithOneReviewRentOnce(t *testing.T) { // [REQ:COMPUTEM-P0-002]
	w := newWorld(t)
	var digest string
	for range 2 {
		review, err := w.Review(t.Context(), person, rentFor(smallOffer, time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		digest = review.Digest
	}
	ops, errs := make([]*Operation, 6), make([]error, 6)
	var wg sync.WaitGroup
	for i := range ops {
		wg.Go(func() { ops[i], errs[i] = w.Apply(t.Context(), person, digest, uuid.NewString()) })
	}
	wg.Wait()
	w.pass(time.Minute)
	for i, op := range ops {
		if errs[i] != nil || op.ID != ops[0].ID {
			t.Fatalf("press %d got %v, %v: every press must get the first rental", i, op, errs[i])
		}
	}
	if w.fake.CreateCalls != 1 {
		t.Fatalf("rented %d", w.fake.CreateCalls)
	}
	stranger := Actor{Owner: "someone else"}
	if op, err := w.Apply(t.Context(), stranger, digest, uuid.NewString()); err == nil {
		t.Fatalf("a stranger got %v", op)
	}
	// Who looks again and still wants another one gets it.
	w.rent(smallOffer, 1)
}

// What was agreed to, "at most", and what the limit holds back are one number,
// for every way to give a rental an end. Providers cut the time a server was
// made to whole seconds.
func TestTheLimitCountsWhatTheReviewSaid(t *testing.T) {
	agree := func(w *world, id string, review *rentalv1.Review, before int64) {
		w.Helper()
		due, err := w.Limit.Due(w.Context())
		r := w.get(id)
		if err != nil || due.Due.Micros-before != review.AtMost.Micros || r.AtMost.Micros != due.Due.Micros {
			w.Fatalf("the limit counts %v after %d, the review added %v, the rental says at most %v, %v", due.Due, before, review.AtMost, r.AtMost, err)
		}
	}
	for _, d := range []time.Duration{20 * time.Minute, time.Hour, 90 * time.Minute, 2 * time.Hour, 24 * time.Hour} {
		t.Run(d.String(), func(t *testing.T) {
			w := newWorld(t)
			w.fake.Now = func() time.Time { return w.clock().Add(-time.Second) }
			op, review := w.do(rentFor(smallOffer, d))
			agree(w, op.RentalID, review, 0)
			w.pass(time.Minute)
			r := w.want(op.RentalID, On)
			agree(w, op.RentalID, review, 0)
			for _, end := range []time.Time{r.EndsAt.Add(5 * time.Hour), r.EndsAt.Add(time.Minute)} {
				before := w.get(op.RentalID).AtMost.Micros
				_, review := w.do(on(op.RentalID, end))
				agree(w, op.RentalID, review, before)
			}
			w.pass(d + time.Hour)
			if done := w.want(op.RentalID, Ended); done.Cost.Micros > done.AtMost.Micros {
				t.Fatalf("it cost %v, over at most %v", done.Cost, done.AtMost)
			}
		})
	}
}

func TestAFailedEndCanBeTriedNow(t *testing.T) { // [REQ:COMPUTEM-P0-007]
	w := newWorld(t)
	id := w.rent(smallOffer, 3)
	w.fake.Set(func(f *provider.Fake) {
		f.Fail = map[string]error{"end": provider.ErrFakeOffline, "confirm": provider.ErrFakeOffline}
	})
	w.do(on(id, &rentalv1.EndNow{}))
	w.pass(5 * time.Second)
	w.want(id, StillCharging)
	w.fake.Set(func(f *provider.Fake) { f.Fail = nil })
	op, review := w.do(on(id, &rentalv1.EndNow{}))
	if review.AtMost.GetMicros() > 0 {
		t.Fatalf("trying again costs %v", review.AtMost)
	}
	w.pass(0)
	if r := w.want(id, Ended); r.EndedBy != ByPerson {
		t.Fatalf("ended by %q", r.EndedBy)
	}
	if done, err := w.Operation(t.Context(), person, op.ID); err != nil || done.State != rentalv1.OperationState_OPERATION_STATE_DONE {
		t.Fatalf("%v, %v", done, err)
	}
}

// Without a key nobody can read a price, and the reason is what matters.
func TestAProviderThatIsNotConnectedSaysSo(t *testing.T) {
	w := newWorld(t)
	w.Accounts = locked{}
	w.fake.FailWith("offers", provider.ErrKeyRefused)
	_, review, err := w.try(person, rentFor(smallOffer, time.Hour))
	if review.GetGate() != rentalv1.Gate_GATE_NOT_CONNECTED || review.GetGateReason() == "" || !refusedWith(err, rentalv1.Gate_GATE_NOT_CONNECTED) {
		t.Fatalf("%v, %v", review, err)
	}
}

func TestWithoutTodaysRateThePressIsRefusedBeforehand(t *testing.T) {
	w := newWorld(t)
	if err := w.Limit.SetLimit(t.Context(), limit.Money("EUR", 50_000_000), "me"); err != nil {
		t.Fatal(err)
	}
	review, err := w.Review(t.Context(), person, rentFor(smallOffer, time.Hour))
	if err != nil || review.Gate != rentalv1.Gate_GATE_CANNOT || review.GateReason == "" {
		t.Fatalf("the review does not say it: %v %v", review, err)
	}
	offers, err := w.ListOffers(t.Context(), OfferQuery{})
	if err != nil || len(offers.Offers) == 0 || offers.Offers[0].Gate != rentalv1.Gate_GATE_CANNOT {
		t.Fatalf("the offer does not say it: %v %v", offers, err)
	}
	if _, err := w.Apply(t.Context(), person, review.Digest, "a press anyway"); !refusedWith(err, rentalv1.Gate_GATE_CANNOT) {
		t.Fatalf("got %v", err)
	}
}
