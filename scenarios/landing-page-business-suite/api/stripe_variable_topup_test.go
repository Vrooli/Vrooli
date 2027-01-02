package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	billinghttp "landing-page-business-suite-api/handlers/commerce"
	"landing-page-business-suite-api/internal/commerce"
)

// variableTopupStripe answers checkout creation like Stripe does for a
// price_data line: the session total is the server-chosen unit amount.
type variableTopupStripe struct {
	mu       sync.Mutex
	sessions int
	forms    []url.Values
}

func (s *variableTopupStripe) serve(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/checkout/sessions" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		s.sessions++
		id := fmt.Sprintf("cs_variable_%d", s.sessions)
		s.forms = append(s.forms, r.PostForm)
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":%q,"url":"https://stripe.test/%s","status":"open","customer_email":%q,"amount_total":%s,"currency":"usd"}`,
			id, id, r.PostForm.Get("customer_email"), r.PostForm.Get("line_items[0][price_data][unit_amount]"))
	}))
	t.Cleanup(server.Close)
	return server
}

func (s *variableTopupStripe) lastForm() url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.forms[len(s.forms)-1]
}

func TestVariableCreditTopupChargesTheChosenAmountAndCreditsWhatWasPaid(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)
	stripe := &variableTopupStripe{}
	server := stripe.serve(t)

	upsertTestBundleProduct(t, db, "variable_bundle", "Variable Bundle", "prod_variable", "production", 1_000_000, 0.001, "credits")
	insertVariableCreditTopup(t, "credits_custom_usd", amountRangeFileFormat{MinCents: 500, MaxCents: 50000, StepCents: 100, DefaultCents: 2500})
	cfg := DefaultStripeTestConfig().WithKeys("pk_test_variable", "sk_test_variable", "whsec_variable")
	service := ConfigureStripeService(t, db, cfg, server)
	ctx := context.Background()
	seedBusinessAccountCreditEmail(t, db, "acct-variable", "variable@example.com")

	for name, amount := range map[string]int64{"missing": 0, "below range": 400, "above range": 50100, "off step": 3750} {
		_, err := service.CreateCheckoutSessionForBusinessAccountWithAttributionContext(ctx, commerce.CheckoutItem{PriceID: "credits_custom_usd", AmountCents: amount}, "/ok", "/cancel", "variable@example.com", "acct-variable", commerce.Attribution{})
		if !errors.Is(err, commerce.ErrInvalidPurchaseAmount) {
			t.Fatalf("%s amount %d: error = %v, want ErrInvalidPurchaseAmount", name, amount, err)
		}
	}
	if stripe.sessions != 0 {
		t.Fatalf("rejected amounts reached the provider %d times", stripe.sessions)
	}

	checkout := func(t *testing.T, amount int64) string {
		t.Helper()
		session, err := service.CreateCheckoutSessionForBusinessAccountWithAttributionContext(ctx, commerce.CheckoutItem{PriceID: "credits_custom_usd", AmountCents: amount}, "/ok", "/cancel", "variable@example.com", "acct-variable", commerce.Attribution{})
		if err != nil {
			t.Fatalf("variable checkout: %v", err)
		}
		if session.GetAmountCents() != amount || session.GetStripePriceId() != "credits_custom_usd" {
			t.Fatalf("session = %#v", session)
		}
		return session.GetSessionId()
	}
	sessionID := checkout(t, 3700)
	form := stripe.lastForm()
	for key, want := range map[string]string{
		"mode":                                   "payment",
		"line_items[0][price_data][currency]":    "usd",
		"line_items[0][price_data][product]":     "prod_variable",
		"line_items[0][price_data][unit_amount]": "3700",
		"line_items[0][quantity]":                "1",
		"metadata[requested_amount_cents]":       "3700",
		"metadata[business_account_id]":          "acct-variable",
	} {
		if got := form.Get(key); got != want {
			t.Fatalf("checkout form %s = %q, want %q", key, got, want)
		}
	}
	if form.Get("line_items[0][price]") != "" {
		t.Fatalf("variable checkout referenced a provider price: %v", form)
	}

	deliver := func(t *testing.T, eventID, sessionID string, paid int64, requested string) int {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{
			"id": eventID, "type": "checkout.session.completed", "livemode": false,
			"data": map[string]any{"object": map[string]any{
				"id": sessionID, "customer_email": "variable@example.com", "subscription": "", "amount_total": paid,
				"currency": "usd", "payment_status": "paid", "metadata": map[string]any{"requested_amount_cents": requested},
			}},
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/stripe", bytes.NewReader(payload))
		req.Header.Set("Stripe-Signature", signStripePayload(t, payload, "", "whsec_variable"))
		rec := httptest.NewRecorder()
		billinghttp.Webhook(billingWebhookDependencies(service)).ServeHTTP(rec, req)
		return rec.Code
	}
	granted := func(t *testing.T, eventID string) int64 {
		t.Helper()
		var credits int64
		if err := db.QueryRow(`SELECT COALESCE(SUM(granted),0) FROM credit_funding_lots WHERE business_account_id=$1 AND provider_ref=$2 AND settlement_state='settled'`, "acct-variable", eventID).Scan(&credits); err != nil {
			t.Fatalf("read funding lot: %v", err)
		}
		return credits
	}

	// A paid total that differs from the chosen amount, or a provider
	// session that carries a different requested amount, grants nothing.
	if code := deliver(t, "evt_variable_paid_more", sessionID, 3800, "3800"); code == http.StatusOK || granted(t, "evt_variable_paid_more") != 0 {
		t.Fatalf("mismatched paid total: status %d, credits %d", code, granted(t, "evt_variable_paid_more"))
	}
	if code := deliver(t, "evt_variable_tampered", sessionID, 3700, "3600"); code == http.StatusOK || granted(t, "evt_variable_tampered") != 0 {
		t.Fatalf("mismatched requested metadata: status %d, credits %d", code, granted(t, "evt_variable_tampered"))
	}

	if code := deliver(t, "evt_variable_paid", sessionID, 3700, "3700"); code != http.StatusOK {
		t.Fatalf("variable top-up webhook status = %d", code)
	}
	if got := granted(t, "evt_variable_paid"); got != 37_000_000 {
		t.Fatalf("credits = %d, want 37,000,000 for $37.00 at 1,000,000 credits per dollar", got)
	}
	if code := deliver(t, "evt_variable_paid", sessionID, 3700, "3700"); code != http.StatusOK || granted(t, "evt_variable_paid") != 37_000_000 {
		t.Fatalf("replayed event: status %d, credits %d", code, granted(t, "evt_variable_paid"))
	}

	// A paid total outside the plan's bounds is rejected even when the
	// session claims it was requested.
	outside := checkout(t, 50000)
	if code := deliver(t, "evt_variable_outside", outside, 50100, "50100"); code == http.StatusOK || granted(t, "evt_variable_outside") != 0 {
		t.Fatalf("out-of-range paid total: status %d, credits %d", code, granted(t, "evt_variable_outside"))
	}
}

func TestFixedCreditTopupRejectsACustomerAmount(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)
	stripe := &variableTopupStripe{}
	server := stripe.serve(t)
	productID := upsertTestBundleProduct(t, db, "fixed_bundle", "Fixed Bundle", "prod_fixed", "production", 1_000_000, 0.001, "credits")
	insertBundlePrice(t, db, productID, "price_fixed_10", "$10 credits", "credits", "one_time", "usd", 1000, false, "", 0, 0, "", 0, 0, 5, 20, "", sessionTypeCreditsTopup, map[string]interface{}{})
	service := ConfigureStripeService(t, db, DefaultStripeTestConfig().WithKeys("pk_test_fixed", "sk_test_fixed", "whsec_fixed"), server)
	_, err := service.CreateCheckoutSessionWithAttributionContext(context.Background(), commerce.CheckoutItem{PriceID: "price_fixed_10", AmountCents: 1000}, "/ok", "/cancel", "fixed@example.com", commerce.Attribution{})
	if !errors.Is(err, commerce.ErrInvalidPurchaseAmount) || stripe.sessions != 0 {
		t.Fatalf("fixed pack with amount: error = %v, provider calls = %d", err, stripe.sessions)
	}
}
