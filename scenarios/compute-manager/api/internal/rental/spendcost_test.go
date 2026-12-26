package rental

import (
	"errors"
	"testing"
	"time"

	"compute-manager/internal/provider"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
)

const (
	costOpen   = rentalv1.SpendCostState_SPEND_COST_STATE_OPEN
	costFinal  = rentalv1.SpendCostState_SPEND_COST_STATE_FINAL
	costUnused = rentalv1.SpendCostState_SPEND_COST_STATE_UNUSED
)

var robot = Actor{Owner: "me", Agent: &Agent{ID: "a1", Name: "Rigel"}}

func (w *world) cost(digest string) (rentalv1.SpendCostState, int64) {
	w.Helper()
	got, err := w.SpendCosts(w.Context(), person, []string{digest}, "USD")
	if err != nil || len(got) != 1 || got[0].ReviewDigest != digest {
		w.Fatalf("%v %v", got, err)
	}
	return got[0].State, got[0].CostMinor
}

func (w *world) wantCost(digest string, state rentalv1.SpendCostState) int64 {
	w.Helper()
	got, cents := w.cost(digest)
	if got != state || state != costFinal && cents != 0 {
		w.Fatalf("%v at %d cents, want %v", got, cents, state)
	}
	return cents
}

func (w *world) agents() *allowance {
	a := &allowance{verdict: Verdict{Allowed: true}}
	w.Allowance = a
	return a
}

// The allowance gets its money back for a review nobody pressed, so nobody may
// press it afterwards.
func TestAnUnusedReviewCanNeverBePressedAgain(t *testing.T) { // [REQ:COMPUTEM-P2-005]
	w := newWorld(t)
	w.agents()
	same := rentFor(smallOffer, time.Hour)
	review, err := w.Review(t.Context(), robot, same)
	if err != nil {
		t.Fatal(err)
	}
	w.wantCost(review.Digest, costOpen)
	if again, err := w.Review(t.Context(), robot, same); err != nil || again.Digest != review.Digest {
		t.Fatalf("two open tabs could rent twice: %v", err)
	}
	w.jump(reviewLife)
	w.wantCost(review.Digest, costUnused)
	if _, err := w.Apply(t.Context(), robot, review.Digest, "a late press"); !errors.Is(err, ErrReviewChanged) {
		t.Fatalf("got %v", err)
	}
	next, err := w.Review(t.Context(), robot, same)
	if err != nil || next.Digest == review.Digest {
		t.Fatalf("the settled review came back: %v", err)
	}
	w.wantCost(review.Digest, costUnused)
	w.wantCost(next.Digest, costOpen)
}

// The press is with Treasury when its review runs out and Treasury asks.
func TestAPressLosesToTheAnswerThatItWasUnused(t *testing.T) { // [REQ:COMPUTEM-P2-005]
	for name, verdict := range map[string]Verdict{"allowed": {Allowed: true}, "a person is asked": {Ask: true, Approval: "ask-1"}} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			a := w.agents()
			a.verdict = verdict
			review, err := w.Review(t.Context(), robot, rentFor(smallOffer, time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			a.during = func() {
				w.jump(reviewLife)
				w.wantCost(review.Digest, costUnused)
			}
			if op, err := w.Apply(t.Context(), robot, review.Digest, "a slow press"); !errors.Is(err, ErrReviewChanged) {
				t.Fatalf("%v %v", op, err)
			}
			w.pass(time.Minute)
			if w.fake.CreateCalls != 0 {
				t.Fatal("it rented on money that was given back")
			}
			w.wantCost(review.Digest, costUnused)
		})
	}
	// The other way round: a press that was written first is never unused.
	w := newWorld(t)
	w.agents()
	_, review, err := w.try(robot, rentFor(smallOffer, time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	w.jump(reviewLife)
	w.wantCost(review.Digest, costOpen)
}

func TestWhatAnAgentsRentalReallyCost(t *testing.T) { // [REQ:COMPUTEM-P2-005]
	w := newWorld(t)
	w.agents()
	op, review, err := w.try(robot, rentFor(bigOffer, 10*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	w.pass(2 * time.Hour)
	w.wantCost(review.Digest, costOpen)
	w.do(on(op.RentalID, &rentalv1.EndNow{}))
	w.pass(5 * time.Minute)
	r := w.want(op.RentalID, Ended)
	most := inCents(review.AtMost.Micros)
	if cents := w.wantCost(review.Digest, costFinal); cents != inCents(r.Cost.Micros) || cents <= 0 || cents >= most {
		t.Fatalf("%d cents, for %v of at most %d", cents, r.Cost, most)
	}

	// One that is ended and still charges is not over.
	op, review, err = w.try(robot, rentFor(bigOffer, time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	w.pass(time.Minute)
	w.fake.Set(func(f *provider.Fake) {
		f.Fail = map[string]error{"end": provider.ErrFakeOffline, "confirm": provider.ErrFakeOffline}
	})
	w.pass(2 * time.Hour)
	w.want(op.RentalID, StillCharging)
	w.wantCost(review.Digest, costOpen)

	// A parked one goes on costing.
	w.fake.Set(func(f *provider.Fake) { f.Fail = nil })
	w.pass(5 * time.Minute)
	w.want(op.RentalID, Ended)
	w.wantCost(review.Digest, costFinal)
	op, review, err = w.try(robot, rentFor(bigOffer, 10*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	w.pass(time.Minute)
	w.do(on(op.RentalID, &rentalv1.Park{}))
	w.pass(5 * time.Minute)
	w.want(op.RentalID, Parked)
	w.wantCost(review.Digest, costOpen)
}

// Everybody pays for their own time, and together no more than it cost.
func TestTimeAPersonAddsIsNotTheAgents(t *testing.T) { // [REQ:COMPUTEM-P2-005]
	w := newWorld(t)
	w.agents()
	op, first, err := w.try(robot, rentFor(bigOffer, 2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	w.pass(time.Hour)
	at := w.get(op.RentalID).EndsAt
	_, mine := w.do(on(op.RentalID, at.Add(5*time.Hour)))
	_, last, err := w.try(robot, on(op.RentalID, at.Add(8*time.Hour)))
	if err != nil {
		t.Fatal(err)
	}
	w.pass(20 * time.Hour)
	r := w.want(op.RentalID, Ended)
	a, b, c := w.wantCost(first.Digest, costFinal), w.wantCost(mine.Digest, costFinal), w.wantCost(last.Digest, costFinal)
	if a+b+c > inCents(r.Cost.Micros) {
		t.Fatalf("%d, %d and %d cents are more than %v", a, b, c, r.Cost)
	}
	if a != inCents(first.AtMost.Micros) || b <= 0 || c <= 0 || a+c > inCents(r.Cost.Micros-mine.AtMost.Micros)+1 {
		t.Fatalf("the agent is charged %d and %d cents, the person added %v of %v", a, c, mine.AtMost, r.Cost)
	}
}

func TestAMoveIsOneCost(t *testing.T) { // [REQ:COMPUTEM-P2-005]
	w := newWorld(t)
	w.agents()
	w.Copier, w.Tasks = &fakeCopier{verified: true}, &fakeTasks{}
	op, rent, err := w.try(robot, rentFor(bigOffer, 48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	w.pass(time.Minute)
	_, move, err := w.try(robot, on(op.RentalID, &rentalv1.MoveToSmaller{OfferId: smallOffer}))
	if err != nil {
		t.Fatal(err)
	}
	w.pass(time.Hour)
	old := w.want(op.RentalID, Ended)
	next := w.want(old.MovedTo, On)
	w.wantCost(rent.Digest, costOpen)
	w.pass(48 * time.Hour)
	next = w.want(next.ID, Ended)
	whole := inCents(old.Cost.Micros + next.Cost.Micros)
	if got := w.wantCost(rent.Digest, costFinal) + w.wantCost(move.Digest, costFinal); got > whole || got < whole-1 {
		t.Fatalf("%d cents of %d", got, whole)
	}
}

func TestACostNobodyCanTellStaysOpen(t *testing.T) { // [REQ:COMPUTEM-P2-005]
	w := newWorld(t)
	w.agents()
	op, review, err := w.try(robot, rentFor(bigOffer, time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	w.pass(2 * time.Hour)
	w.want(op.RentalID, Ended)
	for name, ask := range map[string]struct {
		who      Actor
		currency string
	}{"no exchange rate": {person, "SEK"}, "somebody else's": {Actor{Owner: "them"}, "USD"}} {
		got, err := w.SpendCosts(t.Context(), ask.who, []string{review.Digest}, ask.currency)
		if err != nil || got[0].State != costOpen || got[0].CostMinor != 0 {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	if _, err := w.SpendCosts(t.Context(), person, make([]string, spendCostsAtOnce+1), "USD"); err == nil {
		t.Error("any number of questions is answered")
	}
}
