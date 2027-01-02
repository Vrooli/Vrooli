package rental

import (
	"errors"
	"testing"
	"time"

	"compute-manager/internal/provider"
)

// A rental the provider refused never started and never billed. Its record must
// stop asking for attention once it is taken back, by the id a person sees.
func TestARefusedRentalCanBeTakenBack(t *testing.T) { // [REQ:COMPUTEM-P0-002]
	w := newWorld(t)
	w.fake.FailWith("create", errors.Join(provider.ErrKeyRefused, &provider.Refusal{Provider: "Fake Cloud", Status: 403}))
	op, _ := w.do(rentFor(smallOffer, time.Hour))
	w.pass(0)

	r := w.want(op.RentalID, NeverStarted)
	if r.Failure == "" {
		t.Fatal("a provider-refused rental must keep the reason it failed")
	}

	// By the rental id a person sees, and again by its computer id: both find
	// the same operation, and taking it back twice changes nothing.
	if _, err := w.Cancel(t.Context(), person, op.RentalID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Cancel(t.Context(), person, ComputerID(op.RentalID)); err != nil {
		t.Fatal(err)
	}
	back := w.get(op.RentalID)
	if !back.Dismissed || back.State != NeverStarted || back.Failure == "" {
		t.Fatalf("dismissed=%v state=%s failure=%q, want it taken back with its reason kept", back.Dismissed, back.State, back.Failure)
	}

	// A computer that is on cannot be taken back this way: it has to be ended.
	w.fake.FailWith("create", nil)
	on := w.rent(bigOffer, 1)
	if _, err := w.Cancel(t.Context(), person, on); err == nil {
		t.Fatal("a computer that is on was taken back")
	}
}
