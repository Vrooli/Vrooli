package commerce

import (
	"errors"
	"testing"
	"time"
)

func TestComputeQuotaExactReservationSurvivesConcurrentRetries(t *testing.T) {
	db, _ := newCommercePostgres(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	svc := NewQuotaReservationService(db, computeMinuteLimits{}, "postgres", errors.New("insufficient minutes"))
	svc.now = func() time.Time { return now }
	request := QuotaRequest{Actor: "owner@example.test", Tier: "solo", LimitKey: "compute_minutes", Amount: 60, Window: time.Hour, IdempotencyKey: "verification-executor"}
	type result struct {
		hold QuotaHold
		err  error
	}
	const callers = 8
	start := make(chan struct{})
	done := make(chan result, callers)
	for range callers {
		go func() {
			<-start
			h, err := svc.Reserve(ctx, request)
			done <- result{h, err}
		}()
	}
	close(start)
	var first QuotaHold
	for range callers {
		got := <-done
		if got.err != nil {
			t.Errorf("same-key reserve: %v", got.err)
			continue
		}
		if first.ID == "" {
			first = got.hold
		}
		if got.hold != first {
			t.Errorf("replay returned another hold %+v", got.hold)
		}
	}
	if first.ID == "" || !first.ExpiresAt.Equal(now.Add(request.Window)) || first.Amount != request.Amount ||
		first.LimitKey != request.LimitKey || first.Status != "pending" {
		t.Fatalf("incomplete authorization %+v", first)
	}
	now = now.Add(time.Minute)
	again, err := svc.Reserve(ctx, request)
	if err != nil || again != first {
		t.Fatalf("retry extended authorization %+v %v", again, err)
	}
	for _, mutate := range []func(*QuotaRequest){func(r *QuotaRequest) { r.Amount-- }, func(r *QuotaRequest) { r.Window += time.Minute }} {
		other := request
		mutate(&other)
		if _, err := svc.Reserve(ctx, other); !errors.Is(err, ErrQuotaConflict) {
			t.Fatalf("changed terms allowed: %v", err)
		}
	}
	if err := svc.Finalize(ctx, request.Actor, request.Tier, first.ID, 61); !errors.Is(err, ErrQuotaConflict) {
		t.Fatalf("overrun accepted: %v", err)
	}
	now = first.ExpiresAt
	if err := svc.Finalize(ctx, request.Actor, request.Tier, first.ID, 1); !errors.Is(err, ErrQuotaConflict) {
		t.Fatalf("expired hold accepted: %v", err)
	}
	if _, err := svc.Reserve(ctx, request); !errors.Is(err, ErrQuotaConflict) {
		t.Fatalf("expired authorization replayed: %v", err)
	}
	request.IdempotencyKey = "another-job"
	second, err := svc.Reserve(ctx, request)
	if err != nil || first.ID == second.ID {
		t.Fatalf("expired capacity stayed occupied: %+v %v", second, err)
	}
	if err := svc.Finalize(ctx, request.Actor, request.Tier, second.ID, 42); err != nil {
		t.Fatal(err)
	}
	now = second.ExpiresAt.Add(time.Hour)
	if err := svc.Finalize(ctx, request.Actor, request.Tier, second.ID, 42); err != nil {
		t.Fatalf("terminal receipt did not replay: %v", err)
	}
	var count, used int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM credit_reservations WHERE user_identity=$1", request.Actor).Scan(&count); err != nil || count != 2 {
		t.Fatalf("holds=%d err=%v", count, err)
	}
	if err := db.QueryRowContext(ctx, "SELECT SUM(usage_amount) FROM usage_records WHERE user_identity=$1", request.Actor).Scan(&used); err != nil || used != 42 {
		t.Fatalf("usage=%d err=%v", used, err)
	}
}

func TestComputeQuotaRefreshAtFullCapacityDoesNotChangeTheLease(t *testing.T) {
	db, _ := newCommercePostgres(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	denied := errors.New("insufficient minutes")
	svc := NewQuotaReservationService(db, computeMinuteLimits{}, "postgres", denied)
	svc.now = func() time.Time { return now }
	request := QuotaRequest{Actor: "owner@example.test", Tier: "solo", LimitKey: "compute_minutes", Amount: 60, Window: time.Hour, IdempotencyKey: "same-job"}
	first, err := svc.Reserve(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Refresh(ctx, first.ID, first.ExpiresAt, request); !errors.Is(err, ErrQuotaConflict) {
		t.Fatalf("premature refresh: %v", err)
	}
	now = now.Add(30 * time.Minute)
	for _, mutate := range []func(*QuotaRequest){
		func(r *QuotaRequest) { r.Actor = "other@example.test" },
		func(r *QuotaRequest) { r.Amount-- },
		func(r *QuotaRequest) { r.Window *= 2 },
		func(r *QuotaRequest) { r.LimitKey = "other" },
	} {
		other := request
		mutate(&other)
		if _, err := svc.Refresh(ctx, first.ID, first.ExpiresAt, other); err == nil {
			t.Errorf("changed authority: %+v", other)
		}
	}
	type result struct {
		h   QuotaHold
		err error
	}
	const workers = 8
	results := make(chan result, workers)
	for range workers {
		go func() { h, err := svc.Refresh(ctx, first.ID, first.ExpiresAt, request); results <- result{h, err} }()
	}
	want := first
	want.ExpiresAt = want.ExpiresAt.Add(request.Window / 2)
	for range workers {
		got := <-results
		if got.err != nil || got.h != want {
			t.Errorf("refresh mismatch got=%+v want=%+v err=%v", got.h, want, got.err)
		}
	}
	if h, err := svc.Reserve(ctx, request); err != nil || h != want {
		t.Fatalf("lost reservation reply: %+v %v", h, err)
	}
	other := request
	other.Amount = 1
	other.IdempotencyKey = "another-job"
	if _, err := svc.Reserve(ctx, other); !errors.Is(err, denied) {
		t.Fatalf("renewal allowed more than 60 minutes: %v", err)
	}
	now = first.ExpiresAt
	if err := svc.Finalize(ctx, request.Actor, request.Tier, first.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Refresh(ctx, first.ID, want.ExpiresAt, request); !errors.Is(err, ErrQuotaConflict) {
		t.Fatalf("refreshed a closed hold: %v", err)
	}
	other.Amount = 59
	second, err := svc.Reserve(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	now = second.ExpiresAt
	if _, err := svc.Refresh(ctx, second.ID, second.ExpiresAt, other); !errors.Is(err, ErrQuotaConflict) {
		t.Fatalf("expired hold resurrected: %v", err)
	}
}
