//go:build lpbs_qualification

package journeytest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/monetization-go"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/intelligence"
)

type subscriptionProvider struct {
	price  string
	status string
	reads  atomic.Int32
}

func (p *subscriptionProvider) Request(_ context.Context, method, path string, _ io.Reader, _ string) ([]byte, error) {
	if method != "GET" || path != "/v1/subscriptions/sub_fixture" {
		return nil, errors.New("unexpected subscription lookup")
	}
	p.reads.Add(1)
	return json.Marshal(map[string]any{"id": "sub_fixture", "customer": "cus_fixture", "status": p.status, "items": map[string]any{"data": []any{map[string]any{"price": map[string]string{"id": p.price}}}}})
}

const (
	monthly = shared.BillingInterval_BILLING_INTERVAL_MONTH
	annual  = shared.BillingInterval_BILLING_INTERVAL_YEAR
)

func suitePrices(t *testing.T, run func(*testing.T, string, int64, shared.BillingInterval)) {
	t.Helper()
	for _, offer := range []struct {
		name        string
		month, year int64
	}{
		{"Solo", 2900, 23900}, {"Pro", 7900, 64800}, {"Studio", 19900, 166800}, {"Business", 49900, 418800},
	} {
		t.Run(offer.name+"/monthly", func(t *testing.T) { run(t, offer.name, offer.month, monthly) })
		t.Run(offer.name+"/annual", func(t *testing.T) { run(t, offer.name, offer.year, annual) })
	}
}

func invoicePeriod(interval shared.BillingInterval, cycle int) map[string]any {
	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	months := 1
	if interval == annual {
		months = 12
	}
	return map[string]any{"start": start.AddDate(0, months*cycle, 0).Unix(), "end": start.AddDate(0, months*(cycle+1), 0).Unix()}
}

func subscriptionCheckout(t *testing.T, name string, cents, credits int64, interval shared.BillingInterval) (*checkoutFixture, *commerce.PlanOption, *subscriptionProvider) {
	t.Helper()
	s := newSpineDB(t)
	c := checkoutOnSpine(t, s)
	var offer *commerce.PlanOption
	for _, plan := range c.plans.GetPlanStore().GetPlans() {
		if plan.PlanName == name && plan.BillingInterval == interval {
			if offer != nil {
				t.Fatal("ambiguous subscription")
			}
			offer = plan
		}
	}
	if offer == nil || offer.AmountCents != cents || offer.MonthlyIncludedCredits != credits {
		t.Fatal("subscription catalog changed")
	}
	checkout := commerce.NewCheckoutService(commerce.CheckoutServiceOptions{Store: s.db, Plans: c.plans, Requester: paymentSpecStripe{session: "cs_offer", amount: offer.AmountCents, subscriptionPrice: offer.StripePriceId}})
	result, err := checkout.CreateForBusinessAccount(t.Context(), offer.StripePriceId, "/success", "/cancel", "actor@example.invalid", "account")
	if err != nil {
		t.Fatal(err)
	}
	if result.SessionId != "cs_offer" {
		t.Fatal("missing subscription checkout")
	}
	if err := commerce.SeedTierLimitsDefaults(s.db); err != nil {
		t.Fatal(err)
	}
	stripe := &subscriptionProvider{price: offer.StripePriceId, status: "active"}
	c.webhook = commerce.NewStripeWebhookService(commerce.StripeWebhookOptions{DB: s.db, Provider: journeyStripeCharge{}, PlanService: c.plans, Config: func() commerce.StripeWebhookConfig {
		return commerce.StripeWebhookConfig{WebhookSecret: "whsec_journey", HasWebhook: true}
	}, HandleCreditTopupTx: commerce.NewCreditTopupService(c.plans, commerce.NewCreditWalletService(s.db), nil).ApplyTx, PersistSubscriptionContext: commerce.NewSubscriptionPersistenceService(s.db, c.plans, nil).PersistContext, RefreshSubscriptionContext: commerce.NewSubscriptionRefresher(s.db, c.plans, stripe, nil).Refresh})
	completed := map[string]any{"id": result.SessionId, "customer": "cus_fixture", "customer_details": map[string]any{"email": "actor@example.invalid"}, "subscription": "sub_fixture", "mode": "subscription", "status": "complete", "payment_status": "paid", "amount_total": offer.AmountCents, "currency": "usd"}
	for range 2 {
		if err := c.reversal(t, "completed", "checkout.session.completed", completed); err != nil {
			t.Fatal(err)
		}
	}
	var linked int
	if err := s.db.QueryRow(`SELECT count(*) FROM subscriptions WHERE subscription_id='sub_fixture' AND business_account_id='account' AND customer_email='actor@example.invalid' AND price_id=$1 AND status='active' AND plan_tier=$2`, offer.StripePriceId, offer.PlanTier).Scan(&linked); err != nil || linked != 1 || c.lots(t) != 0 {
		t.Fatalf("checkout binding count=%d err=%v; expected no funds before invoice", linked, err)
	}
	invoice := map[string]any{"id": "in_fixture", "customer": "cus_fixture", "payment_intent": "pi_fixture", "subscription": "sub_fixture", "currency": "usd", "amount_paid": offer.AmountCents, "status": "paid", "billing_reason": "subscription_create",
		"lines": map[string]any{"data": []any{map[string]any{"amount": offer.AmountCents, "pricing": map[string]any{"price_details": map[string]any{"price": offer.StripePriceId}}, "period": invoicePeriod(interval, 0)}}}}
	for range 2 {
		if err := c.reversal(t, "paid", "invoice.paid", invoice); err != nil {
			t.Fatal(err)
		}
	}
	if stripe.reads.Load() != 1 {
		t.Fatalf("subscription refreshes=%d", stripe.reads.Load())
	}
	return c, offer, stripe
}

func TestSuiteCheckoutRenewalAndCancellation(t *testing.T) {
	suitePrices(t, func(t *testing.T, name string, cents int64, interval shared.BillingInterval) {
		c, plan, stripe := subscriptionCheckout(t, name, cents, 0, interval)
		service := commerce.NewService(c.s.db, c.plans, commerce.Runtime{})
		expected := plan.Metadata["app_entitlements"].GetObjectValue().GetFields()
		if len(expected) < 2 || expected["web-console"] == nil || expected["app-library"] == nil {
			t.Fatal("missing suite catalog")
		}
		check := func(stage string, active bool) {
			t.Helper()
			got, err := service.GetEntitlementsForBusinessAccountContext(t.Context(), "actor@example.invalid", "account")
			if err != nil {
				t.Fatal(err)
			}
			granted := map[string]bool{}
			for _, a := range got.AppEntitlements {
				if a.Status == "active" {
					granted[a.AppKey] = true
				}
			}
			if c.lots(t) != 0 {
				t.Fatal("bundle granted unadvertised credits")
			}
			if !active {
				if len(granted) > 0 || got.Status == "active" {
					t.Fatalf("%s: inactive plan still grants access: %d", stage, len(granted))
				}
				return
			}
			if got.Status != "active" || got.PlanTier != strings.ToLower(name) || got.PriceID != plan.StripePriceId || len(granted) != len(expected) {
				t.Fatalf("%s status=%s tier=%s apps=%d want=%d", stage, got.Status, got.PlanTier, len(granted), len(expected))
			}
			for key := range expected {
				if !granted[key] {
					t.Fatalf("%s missing %s", stage, key)
				}
			}
			t.Logf("%s: %d active app grants", stage, len(granted))
		}
		check("first payment", true)
		renewal := map[string]any{"id": "in_renewal", "customer": "cus_fixture", "subscription": "sub_fixture", "currency": "usd", "amount_paid": cents, "status": "paid", "billing_reason": "subscription_cycle", "lines": map[string]any{"data": []any{map[string]any{"amount": cents, "pricing": map[string]any{"price_details": map[string]any{"price": plan.StripePriceId}}, "period": invoicePeriod(interval, 1)}}}}
		renewal["status_transitions"] = map[string]any{"paid_at": time.Now().Unix()}
		failed := maps.Clone(renewal)
		failed["amount_paid"] = 0
		failed["amount_due"] = cents
		failed["status"] = "open"
		stripe.status = "past_due"
		for range 2 {
			if err := c.reversal(t, "failed", "invoice.payment_failed", failed); err != nil {
				t.Fatal(err)
			}
		}
		check("failed renewal", false)
		stripe.status = "active"
		for range 2 {
			if err := c.reversal(t, "renewal", "invoice.paid", renewal); err != nil {
				t.Fatal(err)
			}
		}
		if stripe.reads.Load() != 3 {
			t.Fatalf("unexpected subscription reads %d", stripe.reads.Load())
		}
		check("renewal", true)
		var receipts int
		if err := c.s.db.QueryRow(`SELECT COUNT(*) FROM stripe_cycle_payment_evidence p JOIN stripe_webhook_events e USING(stripe_event_id)
         WHERE e.status='processed' AND NOT e.livemode AND p.subscription_id='sub_fixture' AND p.amount_minor=$1 AND p.currency='usd'`, cents).Scan(&receipts); err != nil || receipts != 1 {
			t.Fatalf("paid cycle evidence count=%d err=%v", receipts, err)
		}
		if err := c.reversal(t, "late_failure", "invoice.payment_failed", failed); err != nil {
			t.Fatal(err)
		}
		check("late failure after recovery", true)
		stripe.status = "canceled"
		for range 2 {
			if err := c.reversal(t, "deleted", "customer.subscription.deleted", map[string]any{"id": "sub_fixture", "customer": "cus_fixture", "status": "canceled"}); err != nil {
				t.Fatal(err)
			}
		}
		check("cancellation", false)
		if err := c.reversal(t, "late_payment", "invoice.paid", renewal); err != nil {
			t.Fatal(err)
		}
		check("late payment after cancellation", false)
	})
}

// Exercise the consumer command route, which uses a different reservation
// path from the hosted coding door. The supplier and payment events
// are synthetic. All use the same isolated PostgreSQL account.
func TestAquilaPaidCommandThroughRefund(t *testing.T) {
	c, aquila, _ := subscriptionCheckout(t, "Aquila Plus", 1000, 7000000, monthly)
	assertCommandThroughRefund(t, c, aquila.MonthlyIncludedCredits, aquila.AmountCents, "pi_fixture")
}

func TestSuitePurchasedCreditsThroughRefund(t *testing.T) {
	suitePrices(t, func(t *testing.T, name string, cents int64, interval shared.BillingInterval) {
		c, _, _ := subscriptionCheckout(t, name, cents, 0, interval)
		if c.lots(t) != 0 {
			t.Fatal("subscription unexpectedly funded wallet")
		}
		c.createSpecCheckout(t, "cs_topup")
		paid := map[string]any{"id": "cs_topup", "customer": "cus_fixture", "customer_email": "actor@example.invalid", "payment_intent": "pi_topup", "payment_status": "paid", "amount_total": c.plan.AmountCents, "currency": "usd"}
		for range 2 {
			if err := c.reversal(t, "topup", "checkout.session.completed", paid); err != nil {
				t.Fatal(err)
			}
		}
		assertCommandThroughRefund(t, c, 10000000, c.plan.AmountCents, "pi_topup")
	})
}

func assertCommandThroughRefund(t *testing.T, c *checkoutFixture, expectedGrant, amount int64, intent string) {
	t.Helper()
	s := c.s
	if c.lots(t) != 1 {
		t.Fatal("replayed checkout changed funding count")
	}
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/api/v1/chat/completions" {
			t.Errorf("unexpected supplier endpoint %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"aquila-test","model":"openai/gpt-4o-mini","choices":[{"message":{"content":"printf hello"}}],"usage":{"prompt_tokens":20,"completion_tokens":4,"cost":0.000006}}`))
	}))
	defer provider.Close()
	owners, err := monetization.EmbeddedCreditFeatureRegistry()
	if err != nil {
		t.Fatal(err)
	}
	live := false
	usage := commerce.NewUsageServiceWithOptions(commerce.UsageServiceOptions{DB: s.db, Dialect: "postgres", LimitsService: commerce.NewLimitsService(s.db, "postgres", nil), LiveMode: &live})
	service := intelligence.NewMeteredInferenceService(intelligence.MeteredInferenceServiceOptions{
		UsageService: usage, AccountService: commerce.NewService(s.db, c.plans, commerce.Runtime{}), CreditFeatureOwners: owners,
		OpenRouterClient: intelligence.NewOpenRouterClient(intelligence.OpenRouterClientOptions{APIKey: "test-only", BaseURL: provider.URL, HTTPClient: provider.Client()}),
	})
	command := func(root string) (*intelligence.AIResponse, error) {
		return service.ExecuteInferenceForCaller(t.Context(), "actor@example.invalid", "web-console", intelligence.InferenceRequest{
			Role: "author.generator", BusinessAccountID: "account", MaxTokens: 192, Messages: []intelligence.AIMessage{{Role: "user", Content: "print hello"}}, Metadata: intelligence.AIMetadata{GatewayRootOperationID: root},
		})
	}
	root := strings.Repeat("a", 64)
	// Repeated startup must not create duplicate account meters.
	if err := commerce.SeedTierLimitsDefaults(s.db); err != nil {
		t.Fatal(err)
	}
	response, err := command(root)
	if err != nil {
		t.Fatal(err)
	}
	if response.Content != "printf hello" || response.RootOperationID != root || response.AccountingStatus != "settled" || response.CreditsCharged <= 0 {
		t.Fatal("missing command or settlement")
	}
	if _, err := command(root); !errors.Is(err, intelligence.ErrInferenceOperationReplay) {
		t.Fatalf("replay: %v", err)
	}
	var granted, remaining, allocated, debited int64
	err = s.db.QueryRow(`SELECT l.granted,l.remaining,a.credits,e.credits FROM credit_funding_lots l JOIN credit_lot_allocations a ON a.lot_id=l.id JOIN business_account_usage_events e ON e.operation_id=a.operation_id WHERE e.business_account_id='account' AND e.app_bundle_key='web-console'`).Scan(&granted, &remaining, &allocated, &debited)
	if err != nil {
		t.Fatal(err)
	}
	if granted != expectedGrant || allocated != response.CreditsCharged || debited != allocated || granted-remaining != debited || calls.Load() != 1 {
		t.Fatalf("grant=%d remaining=%d allocation=%d debit=%d reported=%d requests=%d", granted, remaining, allocated, debited, response.CreditsCharged, calls.Load())
	}
	refund := map[string]any{"id": "ch_fixture", "payment_intent": intent, "amount_refunded": amount}
	for range 2 {
		if err := c.reversal(t, "refund", "charge.refunded", refund); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.db.QueryRow("SELECT remaining FROM credit_funding_lots").Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("remaining after refund=%d err=%v", remaining, err)
	}
	if _, err := command(strings.Repeat("b", 64)); !errors.Is(err, intelligence.ErrInsufficientCredits) || calls.Load() != 1 {
		t.Fatalf("refunded credits still spendable: %v calls=%d", err, calls.Load())
	}
	assertCharged(t, s, debited)
	t.Logf("test payment cents=%d granted=%d command debit=%d provider calls=%d post-refund spendable=%d", amount, granted, debited, calls.Load(), remaining)
}

// A restart must never recreate a removed meter or override a custom cap.
func TestAquilaExistingMeterPolicySurvivesStartup(t *testing.T) {
	s := newSpineDB(t)
	for _, tier := range []string{"solo", "pro", "studio", "business"} {
		for _, tc := range []struct {
			name, scope string
			want        int
		}{{"custom", "global", 1}, {"scoped only", "business_suite", 0}} {
			t.Run(tier+"/"+tc.name, func(t *testing.T) {
				tx, err := s.db.Begin()
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback()
				if _, err := tx.Exec(`INSERT INTO subscription_tier_limits(tier_id,limit_type,limit_key,limit_value,app_bundle_key) VALUES($2,'cost_based','ai_credits',123,NULLIF($1,'global'))`, tc.scope, tier); err != nil {
					t.Fatal(err)
				}
				if err := commerce.SeedTierLimitsDefaults(tx); err != nil {
					t.Fatal(err)
				}
				var global, original int
				if err := tx.QueryRow(`SELECT count(*) FILTER(WHERE app_bundle_key IS NULL),count(*) FILTER(WHERE limit_value=123 AND app_bundle_key IS NOT DISTINCT FROM NULLIF($1,'global')) FROM subscription_tier_limits WHERE tier_id=$2 AND limit_key='ai_credits'`, tc.scope, tier).Scan(&global, &original); err != nil {
					t.Fatal(err)
				}
				if global != tc.want || original != 1 {
					t.Fatalf("global meters=%d original rows=%d", global, original)
				}
			})
		}
	}
}
