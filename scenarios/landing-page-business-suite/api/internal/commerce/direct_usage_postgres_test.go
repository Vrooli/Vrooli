package commerce

import (
	"errors"
	"strings"
	"testing"
)

func TestDirectUsageReceiptsPostgres(t *testing.T) {
	ctx := t.Context()
	db, _ := newCommercePostgres(t)
	if _, err := db.ExecContext(ctx, `INSERT INTO subscription_tier_limits(tier_id,limit_type,limit_key,limit_value)
	VALUES ('solo','count_based','compute_minutes',60)`); err != nil {
		t.Fatal(err)
	}
	open := func() *UsageService {
		return NewUsageServiceWithOptions(UsageServiceOptions{DB: db, Dialect: "postgres", LimitsService: NewLimitsService(db, "postgres", nil)})
	}
	const first = "aabbccdd-1111-2222-3333-444455556666"
	const second = "aabbccdd-1111-2222-3333-444455556667"
	const legacy = "aabbccdd-1111-2222-3333-444455556668"
	request := func(id string, amount int64) UsageReportRequest {
		return UsageReportRequest{Tier: "solo", UserIdentity: "verified@example.test", LimitKey: "compute_minutes", Amount: amount, OperationID: &id}
	}
	svc := open()
	const clients = 8
	replies := make(chan error, clients)
	for i := range clients {
		key := first
		if i%2 == 1 {
			key = strings.ToUpper(key)
		}
		go func() { replies <- svc.RecordUsage(ctx, request(key, 2)) }()
	}
	for range clients {
		if err := <-replies; err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.RecordUsage(ctx, request(second, 3)); err != nil {
		t.Fatal(err)
	}
	svc = open()
	if err := svc.RecordUsage(ctx, request(first, 2)); err != nil {
		t.Fatal(err)
	}
	mismatch := request(first, 2)
	mismatch.UserIdentity = "different@example.test"
	for _, bad := range []UsageReportRequest{mismatch, request(first, 3)} {
		if err := svc.RecordUsageBatch(ctx, []UsageReportRequest{request(legacy, 10), bad}); !errors.Is(err, ErrUsageOperationConflict) {
			t.Fatalf("cross-operation conflict %v", err)
		}
	}
	var amount, receipts int
	if err := db.QueryRowContext(ctx, `SELECT SUM(usage_amount),(SELECT count(*) FROM direct_usage_receipts) FROM usage_records`).Scan(&amount, &receipts); err != nil || amount != 5 || receipts != 2 {
		t.Fatalf("amount=%d receipts=%d err=%v", amount, receipts, err)
	}
	// Preserve the only historical marker. A later increment cannot make it
	// safe to treat an unverified legacy retry as a new event.
	if _, err := db.ExecContext(ctx, `UPDATE usage_records SET operation_id=$1`, legacy); err != nil {
		t.Fatal(err)
	}
	if err := svc.RecordUsage(ctx, request("aabbccdd-1111-2222-3333-444455556669", 1)); err != nil {
		t.Fatal(err)
	}
	if err := svc.RecordUsage(ctx, request(legacy, 2)); !errors.Is(err, ErrUsageOperationConflict) {
		t.Fatalf("legacy summary was acknowledged without proof: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT SUM(usage_amount),(SELECT count(*) FROM direct_usage_receipts) FROM usage_records`).Scan(&amount, &receipts); err != nil || amount != 6 || receipts != 3 {
		t.Fatalf("amount=%d receipts=%d err=%v", amount, receipts, err)
	}
	t.Log("eight concurrent and reordered same-key retries recorded once, changed terms and unresolved legacy operation rolled back")
}
