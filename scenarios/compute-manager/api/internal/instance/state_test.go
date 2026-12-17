package instance

import (
	"errors"
	"testing"
)

func TestTransitionRejectsProviderBillingDangerStates(t *testing.T) { // [REQ:COMPUTEM-P0-007]
	if err := Transition(Running, Destroyed); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("running -> destroyed = %v, want typed invalid transition", err)
	}
	if err := Transition(Running, Draining); err != nil {
		t.Fatalf("running -> draining: %v", err)
	}
}
