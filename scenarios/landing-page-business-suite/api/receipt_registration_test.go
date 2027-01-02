package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"landing-page-business-suite-api/internal/commerce"
)

func TestNewReceiptValidatorsRegistersAppleAndGoogle(t *testing.T) {
	validators := newReceiptValidators(nil, nil)
	if len(validators) != 2 {
		t.Fatalf("receipt validator registry has %d entries, want Apple and Google", len(validators))
	}
	if _, ok := validators["apple"].(commerce.AppleSignedTransactionValidator); !ok {
		t.Fatalf("apple validator type = %T", validators["apple"])
	}
	if _, ok := validators["google"].(commerce.GooglePlayDeveloperValidator); !ok {
		t.Fatalf("google validator type = %T", validators["google"])
	}
}

func TestReceiptRenewalAndRestore(t *testing.T) {
	t.Setenv("TEST_DATABASE_URL", "")
	db := setupTestDB(t)
	plans := commerce.NewPlanStoreWithOptions(commerce.PlanStoreOptions{BundleKey: "business_suite", DisplayEnv: "test"})
	service := commerce.NewService(db, commerce.NewPlanServiceWithPlanStore(plans), commerce.Runtime{})
	start := time.Now().UTC().Truncate(time.Second)
	for _, source := range []string{"apple", "google"} {
		t.Run(source, func(t *testing.T) {
			const email = "renew@example.invalid"
			account := "owner-" + source
			issue := func(period int, owner string, restore bool) (*commerce.EntitlementPayload, error) {
				stable := source + "-stable"
				event := fmt.Sprintf("%s-order-%d", source, period)
				id, external := stable, event
				if source == "google" {
					id, external = event, stable
				}
				validators := commerce.ReceiptValidators{source: commerce.VerifiedReceiptFunc(func(context.Context, commerce.Receipt) (commerce.NormalizedSubscription, error) {
					return commerce.NormalizedSubscription{SubscriptionID: id, ExternalSubscription: external, UserIdentity: email, PlanTier: "pro", BundleKey: "business_suite", PriceID: "monthly", Status: "active", ExpiresAt: start.Add(time.Duration(period) * time.Hour)}, nil
				})}
				return service.RegisterReceipt(t.Context(), validators, commerce.Receipt{Source: source, Token: "verified-fixture", BusinessAccountID: owner, UserIdentity: email, Restore: restore})
			}
			if _, err := issue(1, account, false); err != nil {
				t.Fatal(err)
			}
			if _, err := issue(1, account, false); !errors.Is(err, commerce.ErrReceiptReplay) {
				t.Fatalf("duplicate: %v", err)
			}
			if _, err := issue(1, "other", true); !errors.Is(err, commerce.ErrReceiptBound) {
				t.Fatalf("foreign restore: %v", err)
			}
			if _, err := issue(4, "other", true); !errors.Is(err, commerce.ErrReceiptBound) {
				t.Fatalf("foreign renewal: %v", err)
			}
			results := make(chan error, 2)
			for _, period := range []int{2, 3} {
				go func() { _, err := issue(period, account, false); results <- err }()
			}
			for range 2 {
				if err := <-results; err != nil && !errors.Is(err, commerce.ErrReceiptReplay) {
					t.Fatal(err)
				}
			}
			if _, err := issue(1, account, false); !errors.Is(err, commerce.ErrReceiptReplay) {
				t.Fatalf("late receipt: %v", err)
			}
			read := func() (int, time.Time) {
				t.Helper()
				var count int
				var updated time.Time
				if err := db.QueryRow("SELECT count(*),max(updated_at) FROM subscriptions WHERE source=$1", source).Scan(&count, &updated); err != nil {
					t.Fatal(err)
				}
				return count, updated
			}
			count, before := read()
			restored, err := issue(3, account, true)
			if err != nil || restored.Status != "active" || !restored.NotAfter.Equal(start.Add(3*time.Hour)) {
				t.Fatalf("latest renewal not restored: %v %v", restored, err)
			}
			if after, ts := read(); count != 1 || after != 1 || !before.Equal(ts) {
				t.Fatal("restore changed the existing subscription")
			}
			if _, err = db.Exec("UPDATE subscriptions SET status='canceled' WHERE source=$1", source); err != nil {
				t.Fatal(err)
			}
			if _, err := issue(4, account, true); !errors.Is(err, commerce.ErrReceiptBound) {
				t.Fatalf("canceled subscription revived: %v", err)
			}
		})
	}
}
