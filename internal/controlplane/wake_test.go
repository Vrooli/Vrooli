package controlplane

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func TestWakingStartsASleepingAppOnce(t *testing.T) {
	h := newHome(t)
	h.app("notes", nil)
	h.settings(fields{"apps": fields{"notes": fields{"mode": "when_needed"}}})
	woken, err := h.door.Wake(t.Context(), "notes")
	if err != nil || woken.State != StateRunning || !woken.WasAsleep {
		t.Fatalf("Wake = %+v, %v", woken, err)
	}
	h.askedFor("scenario start notes")

	h.clock.Advance(9 * time.Minute)
	if woken, err = h.door.Wake(t.Context(), "notes"); err != nil || woken.State != StateRunning || woken.WasAsleep {
		t.Fatalf("Wake again = %+v, %v", woken, err)
	}
	h.askedFor()
	if claimed, err := h.store.ClaimDemandStopCandidates(t.Context(), h.clock.Now().Add(scenarioruntime.DemandIdleGrace-time.Second), "quiet"); err != nil || len(claimed) != 0 {
		t.Fatalf("it may sleep right after it was opened: %+v, %v", claimed, err)
	}
}

func TestAnAppThatWasPutAwayDoesNotWake(t *testing.T) {
	h := newHome(t)
	h.app("notes", nil)
	h.settings(fields{"apps": fields{"notes": fields{"mode": "put_away"}}})
	if _, err := h.door.Wake(t.Context(), "notes"); !errors.Is(err, ErrPutAway) {
		t.Fatalf("Wake = %v, want ErrPutAway", err)
	}
	h.askedFor()
}

func TestWakingSaysWhyAnAppDidNotStart(t *testing.T) {
	h := newHome(t)
	h.app("notes", nil)
	h.fail["scenario start notes"] = errRefused
	if _, err := h.door.Wake(t.Context(), "notes"); !errors.Is(err, errRefused) {
		t.Fatalf("Wake = %v", err)
	}
}

func TestAWaitThatEndsEarlyDoesNotStopTheStart(t *testing.T) {
	h := newHome(t)
	h.app("notes", nil)
	h.settings(fields{"apps": fields{"notes": fields{"mode": operatorstate.ModeWhenNeeded}}})
	ctx, stopWaiting := context.WithCancel(t.Context())
	finish, finished := make(chan struct{}), make(chan error, 1)
	h.door.command = func(start context.Context, args ...string) ([]byte, error) {
		stopWaiting()
		<-finish
		finished <- start.Err()
		return nil, start.Err()
	}
	woken, err := h.door.Wake(ctx, "notes")
	if err != nil || woken.State != StateStarting || !woken.WasAsleep {
		t.Fatalf("Wake = %+v, %v", woken, err)
	}
	close(finish)
	if err := <-finished; err != nil {
		t.Fatalf("the start was cut off: %v", err)
	}
}
