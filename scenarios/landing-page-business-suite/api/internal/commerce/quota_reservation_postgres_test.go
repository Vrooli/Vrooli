package commerce

import (
	"context"
	"errors"
	"testing"
	"time"
)

type computeMinuteLimits struct{ fixedAccountLimits }

func (computeMinuteLimits) GetLimit(_ context.Context, tier, key string, _ *string) (*TierLimit, error) {
	return &TierLimit{TierID: tier, LimitKey: key, LimitType: "count_based", LimitValue: 60}, nil
}
func TestComputeMinutesPostgresConcurrentSettlement(t *testing.T) {
	db, _ := newCommercePostgres(t)
	ctx := t.Context()
	const actor = "buyer@example.test"
	denied := errors.New("insufficient minutes")
	svc := NewQuotaReservationService(db, computeMinuteLimits{}, "postgres", denied)
	type result struct {
		id  string
		err error
	}
	const count = 8
	start := make(chan struct{})
	results := make(chan result, count)
	for range count {
		go func() {
			<-start
			hold, err := svc.Reserve(ctx, QuotaRequest{Actor: actor, Tier: "solo", LimitKey: "compute_minutes", Amount: 60, Window: time.Hour})
			results <- result{hold.ID, err}
		}()
	}
	close(start)
	var id string
	for range count {
		r := <-results
		if errors.Is(r.err, denied) {
			continue
		}
		if r.err != nil {
			t.Errorf("reserve: %v", r.err)
			continue
		}
		if id != "" {
			t.Errorf("multiple reservations admitted")
		}
		id = r.id
	}
	if id == "" {
		t.Fatal("no reservation admitted")
	}
	for range count {
		go func() { results <- result{err: svc.Finalize(ctx, actor, "solo", id, 42)} }()
	}
	for range count {
		if r := <-results; r.err != nil {
			t.Errorf("settlement retry: %v", r.err)
		}
	}
	if err := svc.Release(ctx, actor, "solo", id); !errors.Is(err, ErrQuotaConflict) {
		t.Fatalf("unexpected release result: %v", err)
	}
	var used int64
	if err := db.QueryRowContext(ctx, "SELECT SUM(usage_amount) FROM usage_records WHERE user_identity=$1", actor).Scan(&used); err != nil || used != 42 {
		t.Fatalf("usage %d error %v", used, err)
	}
	if _, err := svc.Reserve(ctx, QuotaRequest{Actor: actor, Tier: "solo", LimitKey: "compute_minutes", Amount: 19, Window: time.Hour}); !errors.Is(err, denied) {
		t.Fatalf("admitted above remaining allowance: %v", err)
	}
	if _, err := svc.Reserve(ctx, QuotaRequest{Actor: actor, Tier: "solo", LimitKey: "compute_minutes", Amount: 18, Window: time.Hour}); err != nil {
		t.Fatal(err)
	}
}
