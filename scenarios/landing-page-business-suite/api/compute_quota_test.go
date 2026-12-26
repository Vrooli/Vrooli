package main

import (
	"errors"
	"testing"
	"time"

	"landing-page-business-suite-api/internal/commerce"
)

// Use the same subscription catalogue that a new LPBS installation reads.
// A handcrafted global limit would hide a bundle-scoping regression.
func TestSeededComputeMinutesAuthorizeOnlyTheActiveSubscription(t *testing.T) {
	t.Setenv("TEST_DATABASE_URL", "")
	t.Setenv("BUNDLE_KEY", "business_suite")
	db := setupTestDB(t)
	if err := seedTierLimitsDefaults(db); err != nil {
		t.Fatal(err)
	}
	limits := commerce.NewLimitsService(db, "postgres", nil)
	plans := NewPlanService(db)
	usage := newRuntimeUsageService(db, limits, "postgres", plans.BundleKey())
	req := commerce.QuotaRequest{Actor: "compute-owner@example.test", Tier: "solo", LimitKey: "compute_minutes", Amount: 60, Window: time.Hour, IdempotencyKey: "original"}
	ctx := t.Context()
	scope := plans.BundleKey()
	selected, err := limits.GetLimit(ctx, req.Tier, req.LimitKey, &scope)
	if err != nil || selected == nil || selected.LimitValue != req.Amount {
		t.Fatalf("scoped catalogue does not supply expected allowance: %+v %v", selected, err)
	}
	hold, err := usage.ReserveQuota(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	again, err := usage.ReserveQuota(ctx, req)
	if err != nil || again != hold {
		t.Fatalf("reserve retry: %+v %v", again, err)
	}
	if allowed, left, err := usage.CheckLimit(ctx, req.Actor, req.Tier, req.LimitKey, 1); err != nil || allowed || left != 0 {
		t.Fatalf("capacity check ignored live hold: %v %d %v", allowed, left, err)
	}
	fromOtherBundle := newRuntimeUsageService(db, limits, "postgres", "other_bundle")
	if _, err := fromOtherBundle.ReserveQuota(ctx, req); err == nil {
		t.Fatal("another plan consumed a scoped quota")
	}
	if err := fromOtherBundle.ReleaseQuota(ctx, req.Actor, req.Tier, hold.ID); err == nil {
		t.Fatal("another plan released a scoped quota")
	}
	other := req
	other.IdempotencyKey = "another"
	other.Amount = 1
	if _, err := usage.ReserveQuota(ctx, other); err == nil {
		t.Fatal("admitted above the owner's subscription allowance")
	}
	if err := usage.FinalizeQuota(ctx, req.Actor, req.Tier, hold.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := usage.FinalizeQuota(ctx, req.Actor, req.Tier, hold.ID, 2); !errors.Is(err, commerce.ErrQuotaConflict) {
		t.Fatalf("changed settlement accepted: %v", err)
	}
	var bundle string
	if err := db.QueryRowContext(ctx, "SELECT app_bundle_key FROM usage_records WHERE user_identity=$1 AND limit_key=$2", req.Actor, req.LimitKey).Scan(&bundle); err != nil || bundle != scope {
		t.Fatalf("meter accounting lost scope %q %v", bundle, err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO subscription_tier_limits(tier_id,limit_type,limit_key,limit_value) VALUES('solo','count_based','compute_minutes',2)"); err != nil {
		t.Fatal(err)
	}
	if allowed, left, err := usage.CheckLimit(ctx, req.Actor, req.Tier, req.LimitKey, 2); err != nil || allowed || left != 1 {
		t.Fatalf("global cap did not restrict app: %v %d %v", allowed, left, err)
	}
	remainder, err := usage.ReserveQuota(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	if err = usage.ReleaseQuota(ctx, req.Actor, req.Tier, remainder.ID); err != nil {
		t.Fatal(err)
	}
}
