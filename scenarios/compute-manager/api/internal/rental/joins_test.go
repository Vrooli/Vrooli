package rental

import (
	"context"
	"errors"
	"strings"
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

type registrationFailure struct {
	Bridge
	err error
}

func (b registrationFailure) RegisterRental(context.Context, string, int, time.Time) (string, error) {
	return "", b.err
}

func TestRegistrationProblemIsVisibleUntilRecovery(t *testing.T) {
	for _, problem := range []error{ErrRegistrationOwner, ErrRegistrationUnavailable, ErrRegistrationInput, ErrRegistrationRejected, ErrRegistrationMismatch, errors.New("private RPC details")} {
		w := newWorld(t)
		w.Bridge = registrationFailure{w.Bridge, problem}
		id := w.rent(smallOffer, 6)
		w.pass(time.Minute)
		ops, err := w.Operations(t.Context(), person, true, id)
		if err != nil || len(ops) != 1 || !ops[0].shows(stepJoin, stepWorking, Why{Reason: registrationReason(problem)}) || len(w.bridge.ops) != 0 || strings.Contains(registrationReason(problem), "private") {
			t.Fatalf("registration %v: operations %+v, err %v, onboarding %d", problem, ops, err, len(w.bridge.ops))
		}
		w.Bridge = w.bridge
		w.pass(3 * time.Minute)
		ops, err = w.Operations(t.Context(), person, false, id)
		if err != nil || len(ops) == 0 || !ops[0].shows(stepJoin, stepDone, Why{}) {
			t.Fatalf("recovery: %+v %v", ops, err)
		}
	}
}
