package main

import (
	"context"
	"testing"
	"time"

	"landing-page-business-suite-api/internal/commerce"
)

func TestVerificationCleanupLifecycle(t *testing.T) {
	var s Server
	if s.startVerificationCleanup() != nil {
		t.Fatal("ordinary server started a verification worker")
	}
	started, finished := make(chan struct{}), make(chan struct{})
	s.sweepVerifications = func(ctx context.Context) (commerce.VerificationCleanup, error) {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 25*time.Second {
			t.Error("missing cleanup bound")
		}
		close(started)
		<-ctx.Done()
		close(finished)
		return commerce.VerificationCleanup{}, ctx.Err()
	}
	stop := s.startVerificationCleanup()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		stop()
		t.Fatal("no startup cleanup")
	}
	stop()
	select {
	case <-finished:
	default:
		t.Fatal("shutdown returned before cleanup")
	}
}
