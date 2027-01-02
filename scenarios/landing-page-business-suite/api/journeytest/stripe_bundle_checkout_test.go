//go:build lpbs_qualification

package journeytest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"testing"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/content"
	"landing-page-business-suite-api/internal/delivery"
	"landing-page-business-suite-api/internal/metrics"
)

type checkoutProviderFunc func(string, string, io.Reader) ([]byte, error)

func (f checkoutProviderFunc) Request(_ context.Context, method, path string, body io.Reader, _ string) ([]byte, error) {
	return f(method, path, body)
}

func TestPY1BundleCheckoutActivatesSubscriptionAndReconcilesOnce(t *testing.T) {
	exerciseBundleCheckout(t, newCheckout(t), startFundingLedger(t))
}

func exerciseBundleCheckout(t *testing.T, c *checkoutFixture, ledger map[string]string) {
	t.Helper()
	ctx := t.Context()
	before, err := listJourneyLedgerPostings(ctx, ledger, 20)
	if err != nil {
		t.Fatal(err)
	}
	const runID, outcome = "py1-local-bundle-first-order", "checkout_success"
	const sessionID, subscriptionID, eventID = "cs_test_local_bundle", "sub_test_local_bundle", "evt_test_local_bundle"
	const email = "bundle-buyer@example.invalid"
	plan := bundleSoloPlan(t, c.plans)
	requests := 0
	provider := checkoutProviderFunc(func(method, path string, body io.Reader) ([]byte, error) {
		requests++
		if method != http.MethodPost || path != "/v1/checkout/sessions" {
			return nil, fmt.Errorf("unexpected fixture provider request %s %s", method, path)
		}
		raw, err := io.ReadAll(body)
		if err != nil {
			return nil, err
		}
		form, err := url.ParseQuery(string(raw))
		if err != nil || form.Get("customer_email") != email || form.Get("mode") != "subscription" ||
			form.Get("line_items[0][price]") != plan.StripePriceId || form.Get("metadata[lpbs_py1_test_run_id]") != runID ||
			form.Get("subscription_data[metadata][lpbs_py1_test_outcome]") != outcome ||
			form.Get("metadata[business_account_id]") != "account" || form.Get("subscription_data[metadata][business_account_id]") != "account" {
			return nil, fmt.Errorf("bundle checkout lost price, test-run attribution, or buyer identity")
		}
		return json.Marshal(map[string]any{"id": sessionID, "status": "open", "url": "https://checkout.example.invalid/bundle", "amount_total": plan.AmountCents, "customer_email": email})
	})
	checkout := commerce.NewCheckoutService(commerce.CheckoutServiceOptions{Store: c.s.db, Plans: c.plans, Requester: provider})
	started, err := checkout.CreateForBusinessAccountWithAttribution(ctx, commerce.CheckoutItem{PriceID: plan.StripePriceId}, "/success", "/cancel", email, "account", commerce.Attribution{StripeTestRunID: runID, StripeTestOutcome: outcome})
	if err != nil || started.GetSessionId() != sessionID || started.GetAmountCents() != plan.AmountCents || requests != 1 {
		t.Fatalf("start bundle checkout: %+v, provider requests=%d, err=%v", started, requests, err)
	}
	object := map[string]any{
		"id": sessionID, "customer_email": email, "customer": "cus_test_local_bundle", "subscription": subscriptionID,
		"payment_status": "unpaid", "amount_total": plan.AmountCents, "currency": "usd",
		"metadata": map[string]string{"lpbs_py1_test_run_id": runID, "lpbs_py1_test_outcome": outcome, "business_account_id": "account"},
	}
	if err := handleSignedPY1LifecycleWebhook(t, c.webhook, "whsec_journey", eventID+"_unpaid", "checkout.session.completed", object); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := c.s.db.QueryRowContext(ctx, "SELECT status FROM checkout_sessions WHERE session_id=$1", sessionID).Scan(&status); err != nil || status != "open" {
		t.Fatalf("unpaid checkout must remain retryable, status=%s err=%v", status, err)
	}
	var entitlementsBeforePayment int
	if err := c.s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM subscriptions WHERE subscription_id=$1", subscriptionID).Scan(&entitlementsBeforePayment); err != nil || entitlementsBeforePayment != 0 {
		t.Fatalf("unpaid checkout provisioned access or could not be inspected: count=%d err=%v", entitlementsBeforePayment, err)
	}
	object["payment_status"] = "paid"
	for range 2 {
		if err := handleSignedPY1LifecycleWebhook(t, c.webhook, "whsec_journey", eventID, "checkout.session.async_payment_succeeded", object); err != nil {
			t.Fatal(err)
		}
	}
	customer := commerce.NewService(c.s.db, c.plans.GetPlanStore(), commerce.Runtime{})
	subscription, err := customer.GetSubscriptionContext(ctx, email)
	if err != nil || subscription.GetState() != shared.SubscriptionState_SUBSCRIPTION_STATE_ACTIVE {
		t.Fatalf("bundle access was not delivered: %+v, err=%v", subscription, err)
	}
	writer, err := commerce.NewMoneyLedgerPY1TestServiceWriter(ledger["url"], py1JourneyLedgerToken(ledger["landing_page_token"]), nil)
	if err != nil {
		t.Fatal(err)
	}
	target := commerce.PY1TestLedgerTarget{AdapterID: ledger["adapter"], BookID: ledger["book"], RevenueAccountID: ledger["service_order_revenue"]}
	posted, err := c.webhook.DispatchTestEconomicReceipt(ctx, writer, target, runID, outcome)
	if err != nil || posted == nil || posted.SubscriptionID != subscriptionID || posted.AmountMinor != plan.AmountCents ||
		posted.MoneyLedgerStatus != "posted" || posted.MoneyLedgerReceiptID == "" || posted.MoneyLedgerPostingID == "" {
		t.Fatalf("reconcile bundle payment: %+v, err=%v", posted, err)
	}
	replayed, err := c.webhook.DispatchTestEconomicReceipt(ctx, writer, target, runID, outcome)
	if err != nil || replayed == nil || replayed.MoneyLedgerPostingID != posted.MoneyLedgerPostingID || replayed.MoneyLedgerReceiptID != posted.MoneyLedgerReceiptID {
		t.Fatalf("bundle ledger retry changed the receipt: %+v, err=%v", replayed, err)
	}
	postings, err := listJourneyLedgerPostings(ctx, ledger, 10)
	if err != nil || len(postings.Msg.GetPostings()) != len(before.Msg.GetPostings())+1 {
		t.Fatalf("expected one seller-side test posting for bundle checkout: %v", err)
	}
	for _, entry := range postings.Msg.GetPostings() {
		if entry.GetId() == posted.MoneyLedgerPostingID {
			t.Logf("synthetic Stripe provider checkout=%s amount_minor=%d currency=%s delivered_subscription=%s posted_once=%s receipt=%s", sessionID, posted.AmountMinor, posted.Currency, subscriptionID, posted.MoneyLedgerPostingID, posted.MoneyLedgerReceiptID)
			return
		}
	}
	t.Fatal("reconciled bundle posting was not found in Money Ledger")
}

func bundleSoloPlan(t *testing.T, plans *commerce.PlanService) *commerce.PlanOption {
	t.Helper()
	for _, p := range plans.GetPlanStore().GetPlans() {
		if p.Kind == shared.PlanKind_PLAN_KIND_SUBSCRIPTION && p.BillingInterval == shared.BillingInterval_BILLING_INTERVAL_MONTH && p.PlanTier == "solo" {
			return p
		}
	}
	t.Fatal("fixture catalog lacks the Business Suite Solo monthly plan")
	return nil
}

func TestLiveRevenueRequiresSignedPositivePaymentAndKnownMode(t *testing.T) {
	c := newCheckout(t)
	plan := bundleSoloPlan(t, c.plans)
	if _, err := c.s.db.Exec(`INSERT INTO bundle_prices(stripe_price_id,plan_name,plan_tier,billing_interval,amount_cents,currency)
		VALUES($1,'fixture','solo','month',$2,'usd')`, plan.StripePriceId, plan.AmountCents); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		tag              string
		live             bool
		paid             string
		observed, stored int
	}{
		{"synthetic_live", true, "paid", 1234, 7654},
		{"synthetic_test", false, "paid", 9900, 9900},
		{"free_trial", true, "no_payment_required", 0, 4600},
		{"legacy", true, "", 0, 8500},
	} {
		// Use deliberately opaque Checkout IDs. The signed provider mode, not
		// a buyer-supplied metadata field or prefix, decides monetary inclusion.
		session, subscription := "cs_"+tc.tag, "sub_"+tc.tag
		status := "open"
		if tc.paid == "" {
			status = "complete"
			if _, err := c.s.db.Exec(`INSERT INTO subscriptions(subscription_id,status,price_id) VALUES($1,'active',$2)`, subscription, plan.StripePriceId); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := c.s.db.Exec(`INSERT INTO checkout_sessions(session_id,status,price_id,amount_cents,session_type)
			VALUES($1,$2,$3,$4,'subscription')`, session, status, plan.StripePriceId, tc.stored); err != nil {
			t.Fatal(err)
		}
		if tc.paid == "" {
			continue
		}
		object := map[string]any{"id": session, "subscription": subscription, "currency": "usd", "payment_status": tc.paid, "amount_total": tc.observed}
		if err := handleSignedFixtureStripeWebhook(c.webhook, "whsec_journey", "evt_"+tc.tag, "checkout.session.completed", tc.live, object); err != nil {
			t.Fatal(err)
		}
		if tc.paid == "paid" {
			if err := handleSignedFixtureStripeWebhook(c.webhook, "whsec_journey", "evt_replay_"+tc.tag, "checkout.session.async_payment_succeeded", tc.live, object); err != nil {
				t.Fatal(err)
			}
		}
	}
	summary, err := metrics.NewService(c.s.db).GetRevenueSummary()
	if err != nil {
		t.Fatal(err)
	}
	if summary.RevenueTodayMinor != 1234 || summary.RevenueWindowMinor != 1234 ||
		summary.MRRMinor != plan.AmountCents || summary.ActiveSubscriptions != 1 ||
		summary.UnclassifiedCheckoutsWindow != 1 || summary.UnclassifiedSubscriptions != 1 || summary.UnverifiedLiveCheckoutsWindow != 1 ||
		len(summary.RevenueByLine) != 1 || summary.RevenueByLine[0].AmountMinor != 1234 || summary.RevenueByLine[0].Transactions != 1 {
		t.Fatalf("live rollups accepted test, zero-cost, duplicate, or unclassified activity: %+v", summary)
	}
	payload, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("disposable signed live-shaped and test events: %s", payload)
	if path := os.Getenv("LPBS_REVENUE_EVIDENCE"); path != "" {
		if err := os.WriteFile(path, payload, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBundleDigestRefusesContradictorySignedCheckoutFacts(t *testing.T) {
	c := newCheckout(t)
	for _, schema := range []string{content.Schema(), delivery.Schema()} {
		if _, err := c.s.db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	plan := bundleSoloPlan(t, c.plans)
	for _, session := range []string{"cs_test_conflicting_mode", "cs_test_conflicting_amount", "cs_live_unpaid_prefix"} {
		_, err := c.s.db.Exec(`INSERT INTO checkout_sessions(session_id,status,price_id,amount_cents,session_type,metadata)
			VALUES($1,'open',$2,$3,'subscription','{"bundle_key":"business_suite"}')`, session, plan.StripePriceId, plan.AmountCents)
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, event := range []struct {
		name, session string
		mode          bool
		amount        int64
	}{
		{"mode-one", "cs_test_conflicting_mode", false, 2900},
		{"mode-two", "cs_test_conflicting_mode", true, 2900},
		{"amount-one", "cs_test_conflicting_amount", false, 2900},
		{"amount-two", "cs_test_conflicting_amount", false, 1900},
	} {
		object := map[string]any{"id": event.session, "subscription": "sub_" + event.session,
			"currency": "usd", "payment_status": "paid", "amount_total": event.amount}
		if err := handleSignedFixtureStripeWebhook(c.webhook, "whsec_journey", "evt_"+event.name, "checkout.session.completed", event.mode, object); err != nil {
			t.Fatal(err)
		}
	}
	report, err := metrics.NewService(c.s.db).GetBusinessDigest(t.Context(), 30)
	if err != nil {
		t.Fatal(err)
	}
	assertJourneyCohort(t, report, "business-suite", map[string]int64{"started": 1, "completed": 1, "paid": 0, "reconciled": 0, "delivered": 0})
	for _, cohort := range report.GetCommerceFunnels() {
		if cohort.GetKey() == "business-suite" && cohort.GetMode() == "live" {
			if len(cohort.Steps) != 2 || cohort.Steps[0].GetValue() != 1 || cohort.Steps[1].GetValue() != 0 {
				t.Fatalf("normal pre-callback live prefix and conflicting signature were not distinguished: %+v", cohort)
			}
		}
	}
	if report.GetFunnel().GetPaidRevenueMinor() != 0 {
		t.Fatal("mode conflict must stay out of gross live cash")
	}
	if path := os.Getenv("LPBS_CONFLICTING_CHECKOUT_EVIDENCE"); path != "" {
		data, err := protojson.MarshalOptions{Indent: "  "}.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
