package commerce

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPaymentReconciliationPostgresLeaseAndCursorSurviveStoreReopen(t *testing.T) {
	ctx := context.Background()
	open := reconciliationFixture(t, "lpbs_reconcile_test")
	db := open()
	if _, err := db.Exec(FinancialSchema()); err != nil {
		t.Fatalf("apply isolated in-memory test schema: %v", err)
	}
	first, _ := NewSQLPaymentReconciliationStateStore(db)
	second, _ := NewSQLPaymentReconciliationStateStore(db)
	now := time.Now().UTC()
	type claimResult struct {
		store *SQLPaymentReconciliationStateStore
		lease PaymentReconciliationLease
		err   error
	}
	start := make(chan struct{})
	claims := make(chan claimResult, 2)
	for _, candidate := range []struct {
		store *SQLPaymentReconciliationStateStore
		owner string
	}{{first, "worker-one"}, {second, "worker-two"}} {
		candidate := candidate
		go func() {
			<-start
			lease, claimErr := candidate.store.Claim(ctx, candidate.owner, now, now.Add(250*time.Millisecond))
			claims <- claimResult{store: candidate.store, lease: lease, err: claimErr}
		}()
	}
	close(start)
	var lease1 PaymentReconciliationLease
	var firstStore *SQLPaymentReconciliationStateStore
	won, held := 0, 0
	for range 2 {
		claim := <-claims
		if claim.err == nil {
			won++
			lease1, firstStore = claim.lease, claim.store
		} else if errors.Is(claim.err, ErrReconciliationLeaseHeld) {
			held++
		} else {
			t.Fatalf("concurrent claim: %v", claim.err)
		}
	}
	if won != 1 || held != 1 {
		t.Fatalf("concurrent lease results: %d winner(s), %d held", won, held)
	}
	cursor := PaymentReconciliationCursor{CreatedAt: now.Add(-time.Hour), EventID: "evt_checkpointed"}
	if err := firstStore.Advance(ctx, lease1, cursor, now); err != nil {
		t.Fatal(err)
	}
	// A new store instance simulates process restart. It cannot claim until the
	// old lease expires, then must resume from the last committed cursor.
	restarted, _ := NewSQLPaymentReconciliationStateStore(db)
	time.Sleep(300 * time.Millisecond)
	claimNow := time.Now().UTC()
	lease2, err := restarted.Claim(ctx, "worker-two", claimNow, claimNow.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if lease2.Generation <= lease1.Generation || !lease2.HasCursor || lease2.Cursor != (PaymentReconciliationCursor{CreatedAt: cursor.CreatedAt.Truncate(time.Microsecond), EventID: cursor.EventID}) {
		t.Fatalf("reopened lease = %+v; want later generation and persisted cursor %+v", lease2, cursor)
	}
	if _, err := first.Renew(ctx, lease1, claimNow, claimNow.Add(time.Minute)); !errors.Is(err, ErrReconciliationLeaseLost) {
		t.Fatalf("stale owner renewed after takeover: %v", err)
	}
	if err := first.Advance(ctx, lease1, PaymentReconciliationCursor{CreatedAt: now, EventID: "evt_stale"}, claimNow); !errors.Is(err, ErrReconciliationLeaseLost) {
		t.Fatalf("stale generation advanced cursor: %v", err)
	}
	if err := restarted.Release(ctx, lease2); err != nil {
		t.Fatal(err)
	}
}
