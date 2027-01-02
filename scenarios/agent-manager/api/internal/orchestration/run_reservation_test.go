package orchestration

import (
	"agent-manager/internal/domain"
	"agent-manager/internal/repository"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type reservationFixture struct {
	repository.IdempotencyRepository
	calls  int
	first  error
	repeat bool
}

func (r *reservationFixture) Reserve(ctx context.Context, key string, ttl time.Duration) (*domain.IdempotencyRecord, error) {
	r.calls++
	if r.calls == 1 || r.repeat {
		return nil, r.first
	}
	return &domain.IdempotencyRecord{}, nil
}
func TestCreationReservationErrors(t *testing.T) {
	busy := &domain.DatabaseError{Operation: "reserve_idempotency", IsTransient: true}
	for _, tc := range []struct {
		name   string
		err    error
		repeat bool
		want   int
	}{
		{"busy", busy, false, 2}, {"persistent", busy, true, 3}, {"cancelled", busy, true, 1}, {"held", domain.ErrReservationHeld, false, 1}, {"unknown", &domain.DatabaseError{Operation: "reserve_idempotency_result", IsTransient: true}, false, 1}, {"permanent", errors.New("storage failure"), false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &reservationFixture{first: tc.err, repeat: tc.repeat}
			f := createRunFlow{o: &Orchestrator{idempotency: repo}, req: CreateRunRequest{IdempotencyKey: "test"}}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.name == "cancelled" {
				cancel()
			}
			err := f.reserveIdempotency(ctx)
			if repo.calls != tc.want {
				t.Fatal(repo.calls)
			}
			switch tc.name {
			case "busy":
				if err != nil {
					t.Fatal(err)
				}
			case "held":
				if err == nil || !strings.Contains(err.Error(), "already in progress") {
					t.Fatal(err)
				}
			case "cancelled":
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			default:
				if !errors.Is(err, tc.err) {
					t.Fatal("lost cause", err)
				}
			}
		})
	}
}
