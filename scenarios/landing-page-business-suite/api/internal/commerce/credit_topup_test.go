package commerce

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strconv"
	"testing"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
)

type creditTopupPlansFake struct {
	bundle *BundleProduct
	err    error
}

func (f creditTopupPlansFake) GetBundleProduct() (*BundleProduct, error) { return f.bundle, f.err }

type creditTopupWalletFake struct {
	account, email, kind, event string
	credits                     int64
	metadata                    map[string]interface{}
	ctx                         context.Context
	grants                      map[string]string
	grantCount                  int
}

func (f *creditTopupWalletFake) AddCreditsForBusinessAccountTx(ctx context.Context, tx *sql.Tx, account, email string, credits int64, kind, source, event string, metadata map[string]interface{}) error {
	return f.AddCreditsForBusinessAccountContext(ctx, account, email, credits, kind, source, event, metadata)
}

func (f *creditTopupWalletFake) AddCreditsForBusinessAccountContext(ctx context.Context, account, email string, credits int64, kind, source, event string, metadata map[string]interface{}) error {
	f.ctx = ctx
	if f.grants == nil {
		f.grants = make(map[string]string)
	}
	key := source + ":" + event
	grant := account + ":" + email + ":" + kind + ":" + strconv.FormatInt(credits, 10)
	if previous, exists := f.grants[key]; exists {
		if previous != grant {
			return errors.New("event replay differs from original grant")
		}
		return nil
	}
	f.grants[key] = grant
	f.grantCount++
	f.account, f.email, f.credits, f.kind, f.event, f.metadata = account, email, credits, kind, event, metadata
	return nil
}
func (*creditTopupWalletFake) BalanceForBusinessAccountContext(context.Context, string, string) (int64, error) {
	return 0, nil
}

func TestCreditTopupServiceApplyRecordsReplaySafeWalletCredit(t *testing.T) {
	wallet := &creditTopupWalletFake{}
	service := NewCreditTopupService(creditTopupPlansFake{bundle: &BundleProduct{CreditsPerUsd: 150}}, wallet, nil)
	metadata := map[string]interface{}{"checkout_session": "cs_123", "business_account_id": "acct:one", "livemode": false}

	ctx := context.WithValue(context.Background(), struct{}{}, "request-context")
	plan := &PlanOption{StripePriceId: "price_123", PlanTier: "credits", AmountCents: 1000}
	err := service.ApplyContext(ctx, "buyer@example.test", 1000, plan, "evt_123", metadata)
	if err != nil {
		t.Fatalf("ApplyContext() error = %v", err)
	}
	if wallet.account != "acct:one" || wallet.email != "buyer@example.test" || wallet.credits != 1500 || wallet.kind != "credit_topup" || wallet.event != "evt_123" {
		t.Fatalf("wallet call = %#v, want normalized top-up credit", wallet)
	}
	if got := wallet.metadata["price_id"]; got != "price_123" {
		t.Fatalf("metadata price_id = %v, want price_123", got)
	}
	if got := wallet.metadata["session_type"]; got != "credits_topup" {
		t.Fatalf("metadata session_type = %v, want credits_topup", got)
	}
	if wallet.ctx != ctx {
		t.Fatal("top-up did not preserve the caller context")
	}
	if wallet.grantCount != 1 {
		t.Fatalf("context grant count = %d; want one account grant", wallet.grantCount)
	}
	if err := service.ApplyContext(ctx, "buyer@example.test", 1000, plan, "evt_123", map[string]interface{}{"checkout_session": "cs_123", "business_account_id": "acct:one", "livemode": false}); err != nil {
		t.Fatalf("identical provider event replay error = %v", err)
	}
	if wallet.grantCount != 1 {
		t.Fatalf("identical provider event replay created %d grants, want 1", wallet.grantCount)
	}
}

func TestCreditTopupServiceApplyRejectsMissingPlanAndCatalog(t *testing.T) {
	service := NewCreditTopupService(nil, &creditTopupWalletFake{}, nil)
	if err := service.ApplyContext(context.Background(), "buyer@example.test", 100, nil, "evt_123", nil); err == nil {
		t.Fatal("Apply() error = nil, want missing plan rejection")
	}

	service = NewCreditTopupService(creditTopupPlansFake{err: errors.New("catalog unavailable")}, &creditTopupWalletFake{}, nil)
	err := service.ApplyContext(context.Background(), "buyer@example.test", 1000, &PlanOption{StripePriceId: "price_123", PlanTier: "credits", AmountCents: 1000}, "evt_123", nil)
	if err == nil || err.Error() != "catalog unavailable" {
		t.Fatalf("Apply() error = %v, want catalog error", err)
	}
}

func TestCreditTopupServiceApplyRequiresCallerContext(t *testing.T) {
	wallet := &creditTopupWalletFake{}
	service := NewCreditTopupService(creditTopupPlansFake{bundle: &BundleProduct{CreditsPerUsd: 150}}, wallet, nil)
	plan := &PlanOption{StripePriceId: "price_123", PlanTier: "credits", AmountCents: 1000}
	metadata := map[string]interface{}{"business_account_id": "acct:one", "livemode": false}
	if err := service.ApplyContext(nil, "buyer@example.test", 1000, plan, "evt_123", metadata); err == nil {
		t.Fatal("ApplyContext(nil) error = nil, want missing context rejection")
	}
	if wallet.grantCount != 0 {
		t.Fatalf("nil context created %d wallet grants, want none", wallet.grantCount)
	}
	if _, exists := metadata["price_id"]; exists {
		t.Fatal("nil context should reject before mutating provider metadata")
	}
}

func TestCreditTopupServiceApplyRejectsAmountsTheCatalogDoesNotSell(t *testing.T) {
	service := NewCreditTopupService(creditTopupPlansFake{bundle: &BundleProduct{CreditsPerUsd: 1_000_000}}, &creditTopupWalletFake{}, nil)
	variable := &PlanOption{StripePriceId: "credits_custom_usd", PlanTier: "credits", IsVariableAmount: true, VariableAmount: &shared.AmountRange{MinCents: 500, MaxCents: 50000, StepCents: 100, DefaultCents: 2500}}
	metadata := func() map[string]interface{} {
		return map[string]interface{}{"business_account_id": "acct:one", "livemode": false}
	}

	for name, tc := range map[string]struct {
		plan  *PlanOption
		cents int64
	}{
		"subscription plan":            {&PlanOption{StripePriceId: "price_subscription", PlanTier: "pro", AmountCents: 1000}, 1000},
		"variable without range":       {&PlanOption{StripePriceId: "credits_unranged", PlanTier: "credits", IsVariableAmount: true}, 1000},
		"variable without amount":      {variable, 0},
		"variable below range":         {variable, 400},
		"variable above range":         {variable, 50100},
		"variable off a step":          {variable, 2550},
		"fixed pack without price":     {&PlanOption{StripePriceId: "price_zero", PlanTier: "credits"}, 0},
		"fixed pack at another amount": {&PlanOption{StripePriceId: "price_25", PlanTier: "credits", AmountCents: 2500}, 1000},
	} {
		if err := service.ApplyContext(context.Background(), "buyer@example.test", tc.cents, tc.plan, "evt_invalid", metadata()); err == nil {
			t.Fatalf("%s: Apply() error = nil", name)
		}
	}
}

func TestCreditTopupServiceCreditsAVariableTopupAtThePaidAmount(t *testing.T) {
	wallet := &creditTopupWalletFake{}
	service := NewCreditTopupService(creditTopupPlansFake{bundle: &BundleProduct{CreditsPerUsd: 1_000_000}}, wallet, nil)
	plan := &PlanOption{StripePriceId: "credits_custom_usd", PlanTier: "credits", IsVariableAmount: true, VariableAmount: &shared.AmountRange{MinCents: 500, MaxCents: 50000, StepCents: 100, DefaultCents: 2500}}
	if err := service.ApplyContext(context.Background(), "buyer@example.test", 3700, plan, "evt_variable", map[string]interface{}{"business_account_id": "acct:one", "livemode": false}); err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if wallet.credits != 37_000_000 || wallet.metadata["price_id"] != "credits_custom_usd" {
		t.Fatalf("wallet = %#v, want 37,000,000 credits for $37.00", wallet)
	}
}

func TestCreditTopupServiceApplyRejectsProviderAmountMismatch(t *testing.T) {
	service := NewCreditTopupService(creditTopupPlansFake{bundle: &BundleProduct{CreditsPerUsd: 1_000_000}}, &creditTopupWalletFake{}, nil)
	plan := &PlanOption{StripePriceId: "price_10", PlanTier: "credits", AmountCents: 1000}

	if err := service.ApplyContext(context.Background(), "buyer@example.test", 500, plan, "evt_mismatch", nil); err == nil {
		t.Fatal("Apply() error = nil, want provider/catalog amount mismatch rejection")
	}
}

func TestCreditTopupServiceRequiresAccountAndModeAttribution(t *testing.T) {
	plan := &PlanOption{StripePriceId: "price_10", PlanTier: "credits", AmountCents: 1000}
	for _, tc := range []struct {
		name     string
		metadata map[string]interface{}
		event    string
	}{
		{"missing account", map[string]interface{}{"livemode": false}, "event"},
		{"missing mode", map[string]interface{}{"business_account_id": "acct"}, "event"},
		{"unknown mode", map[string]interface{}{"business_account_id": "acct", "livemode": "unknown"}, "event"},
		{"missing event", map[string]interface{}{"business_account_id": "acct", "livemode": false}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wallet := &creditTopupWalletFake{}
			service := NewCreditTopupService(creditTopupPlansFake{bundle: &BundleProduct{CreditsPerUsd: 100}}, wallet, nil)
			if err := service.ApplyContext(context.Background(), "member@example.test", 1000, plan, tc.event, tc.metadata); err == nil {
				t.Fatal("an unattributed top-up must fail")
			}
			if wallet.credits != 0 {
				t.Fatal("invalid attribution reached the credit grant owner")
			}
		})
	}
	service := NewCreditTopupService(creditTopupPlansFake{bundle: &BundleProduct{CreditsPerUsd: math.MaxInt64}}, &creditTopupWalletFake{}, nil)
	if err := service.ApplyContext(context.Background(), "member@example.test", 1000, plan, "event", map[string]interface{}{"business_account_id": "acct", "livemode": false}); err == nil {
		t.Fatal("overflowing grant conversion must fail")
	}
}
