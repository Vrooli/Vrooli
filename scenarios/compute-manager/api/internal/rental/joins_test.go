package rental

import (
	"testing"
	"time"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
)

// A server that Bridge cannot join would only cost money, so nothing is bought
// for a person while Bridge does not say that it can join one.
func TestNothingIsBoughtThatBridgeCannotJoin(t *testing.T) { // [REQ:COMPUTEM-P0-002]
	w := newWorld(t)
	before := w.rent(smallOffer, 6)
	w.bridge.old = true
	_, review, err := w.try(person, rentFor(smallOffer, 6*time.Hour))
	if err == nil || review.GetGate() != rentalv1.Gate_GATE_CANNOT || review.GetGateReason() != whyBridgeCannotJoin.Reason {
		t.Fatalf("review says %v %q, %v", review.GetGate(), review.GetGateReason(), err)
	}
	// What is rented already is not touched by it.
	w.pass(0)
	w.want(before, On)
}
