package main

// Stripe's webhook never comes, comes late, or comes after we asked ourselves.
// The stand-in answers the reads the real API answers and counts them.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/metrics"

	"github.com/stretchr/testify/require"
)

type askedStripe struct {
	mu          sync.Mutex
	next        string
	sessions    map[string]map[string]any
	disputes    []map[string]any
	reads       int
	down        bool
	refusing    bool
	denyBalance bool
}

func (a *askedStripe) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.Method == http.MethodPost && r.URL.Path == "/v1/checkout/sessions" {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": a.next, "url": "https://checkout.stripe.test/" + a.next, "status": "open", "currency": "usd"})
		return
	}
	a.reads++
	for _, field := range r.URL.Query()["expand[]"] {
		if field == "payment_intent.latest_charge.balance_transaction" {

			if a.denyBalance {
				http.Error(w, `{"error":{"message":"Balance read denied"}}`, http.StatusForbidden)
				return
			}
		}
	}
	switch {
	case a.refusing:
		http.Error(w, `{"error":{"message":"The provided key 'rk_test_*********abcd' does not have the required permissions for this endpoint. Having the 'rak_charge_read' permission would allow this request to continue."}}`, http.StatusForbidden)
	case a.down:
		http.Error(w, `{"error":{"message":"stand-in is down"}}`, http.StatusInternalServerError)
	case r.URL.Path == "/v1/disputes":
		_ = json.NewEncoder(w).Encode(map[string]any{"data": a.disputes})
	default:
		session, ok := a.sessions[strings.TrimPrefix(r.URL.Path, "/v1/checkout/sessions/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(session)
	}
}

func (a *askedStripe) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.reads
}

func (a *askedStripe) set(change func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	change()
}

// paidSession is a finished checkout as Stripe returns it with the charge expanded.
func paidSession(id, payment string, amount int, charge map[string]any) map[string]any {
	full := map[string]any{"id": "ch_" + payment, "object": "charge", "payment_intent": payment, "amount": amount, "amount_refunded": 0, "refunded": false, "disputed": false}
	for key, value := range charge {
		full[key] = value
	}
	return map[string]any{
		"id": id, "object": "checkout.session", "mode": "payment", "status": "complete", "payment_status": "paid", "livemode": false,
		"amount_total": amount, "currency": "usd", "customer_details": map[string]any{"email": "Buyer@Example.test"},
		"payment_intent": map[string]any{"id": payment, "latest_charge": full},
	}
}

type askedHarness struct {
	*monetizationTestHarness
	stripe *askedStripe
	clock  time.Time
}

func setupAskedHarness(t *testing.T) *askedHarness {
	stripe := &askedStripe{sessions: map[string]map[string]any{}}
	server := httptest.NewServer(stripe)
	t.Cleanup(server.Close)
	h := &askedHarness{monetizationTestHarness: setupMonetizationHarness(t, server), stripe: stripe, clock: time.Now()}
	h.stripeService.checkouts.Now = func() time.Time { return h.clock }
	insertBundlePrice(t, h.db, 0, "price_support", "Support", "donation", "one_time", "usd", 1200, false, "", 0, 0, "", 0, 0, 1, 10, "none", "supporter_contribution", nil)
	return h
}

func (h *askedHarness) buy(t *testing.T, session string) {
	t.Helper()
	h.stripe.set(func() { h.stripe.next = session })
	_, err := h.stripeService.CreateCheckoutSession("price_support", "/thank-you", "/checkout", "")
	require.NoError(t, err)
}

func (h *askedHarness) later(d time.Duration) { h.clock = h.clock.Add(d) }

func (h *askedHarness) supports(t *testing.T) bool {
	t.Helper()
	answer, err := h.accountService.GetEntitlementsContext(context.Background(), "buyer@example.test")
	require.NoError(t, err)
	return answer.Supporter != ""
}

func (h *askedHarness) due(t *testing.T) {
	t.Helper()
	require.NoError(t, h.stripeService.ConfirmDueCheckouts(context.Background()))
}

func (h *askedHarness) status(t *testing.T, session string) (status string) {
	t.Helper()
	require.NoError(t, h.db.QueryRow(`SELECT status FROM checkout_sessions WHERE session_id = $1`, session).Scan(&status))
	return status
}

func TestPaymentWithoutAWebhookIsFoundByAsking(t *testing.T) {
	h := setupAskedHarness(t)
	ctx := context.Background()

	h.due(t)
	require.Zero(t, h.stripe.count(), "nothing open, nothing asked")

	h.buy(t, "cs_silent")
	h.stripe.set(func() {
		h.stripe.sessions["cs_silent"] = map[string]any{"id": "cs_silent", "status": "open", "payment_status": "unpaid", "livemode": false}
	})
	h.due(t)
	require.False(t, h.supports(t))
	for range 20 {
		require.NoError(t, h.stripeService.ConfirmCheckout(ctx, "cs_silent"))
		require.NoError(t, h.stripeService.ConfirmCheckout(ctx, "cs_not_ours"))
		h.due(t)
	}
	require.Equal(t, 1, h.stripe.count(), "asking again and again is one request, and an unknown ID none")

	h.later(time.Hour)
	h.stripe.set(func() { h.stripe.down = true })
	require.Error(t, h.stripeService.ConfirmDueCheckouts(ctx))
	require.False(t, h.supports(t))
	require.Equal(t, "open", h.status(t, "cs_silent"))

	h.later(time.Hour)
	h.stripe.set(func() {
		h.stripe.down = false
		h.stripe.sessions["cs_silent"] = paidSession("cs_silent", "pi_silent", 1200, nil)
	})
	var group sync.WaitGroup
	for range 2 {
		group.Add(1)
		go func() {
			defer group.Done()
			require.NoError(t, h.stripeService.ConfirmCheckout(ctx, "cs_silent"))
		}()
	}
	group.Wait()
	require.True(t, h.supports(t))
	require.Equal(t, 3, h.stripe.count())

	// Stripe's notice turns up after all: the same payment, counted once.
	h.fireWebhook(t, map[string]any{"id": "evt_late", "type": "checkout.session.completed", "livemode": false, "data": map[string]any{"object": map[string]any{
		"id": "cs_silent", "object": "checkout.session", "payment_status": "paid", "amount_total": 1200, "currency": "usd", "payment_intent": "pi_silent",
		"customer_details": map[string]any{"email": "buyer@example.test"},
	}}})
	h.later(24 * time.Hour)
	h.due(t)
	require.Equal(t, 3, h.stripe.count(), "a settled checkout is not asked about")
	var conversions int
	require.NoError(t, h.db.QueryRow(`SELECT COUNT(*) FROM metrics_events WHERE event_id = 'conversion:cs_silent'`).Scan(&conversions))
	require.Equal(t, 1, conversions)
	require.True(t, h.supports(t))
}

func TestTwoServersAskingAtOnceApplyOnePayment(t *testing.T) {
	h := setupAskedHarness(t)
	h.buy(t, "cs_twice")
	h.stripe.set(func() { h.stripe.sessions["cs_twice"] = paidSession("cs_twice", "pi_twice", 1200, nil) })
	other := commerce.NewCheckoutConfirmer(h.db, h.stripeService.webhookService)

	var group sync.WaitGroup
	for _, ask := range []func(context.Context) error{h.stripeService.checkouts.ConfirmDue, other.ConfirmDue} {
		group.Add(1)
		go func() {
			defer group.Done()
			require.NoError(t, ask(context.Background()))
		}()
	}
	group.Wait()
	require.True(t, h.supports(t))
	var conversions int
	require.NoError(t, h.db.QueryRow(`SELECT COUNT(*) FROM metrics_events WHERE event_id = 'conversion:cs_twice'`).Scan(&conversions))
	require.Equal(t, 1, conversions)
}

func TestMoneyReturnedBeforeWeAskedWins(t *testing.T) {
	h := setupAskedHarness(t)

	h.buy(t, "cs_refunded")
	refund := []byte(`{"id":"evt_early","type":"charge.refunded","livemode":false,"data":{"object":{"id":"ch_pi_refunded","object":"charge","payment_intent":"pi_refunded","refunded":true,"amount_refunded":1200}}}`)
	require.Error(t, h.stripeService.HandleWebhook(refund, h.signWebhookPayload(refund)))
	h.stripe.set(func() {
		h.stripe.sessions["cs_refunded"] = paidSession("cs_refunded", "pi_refunded", 1200, map[string]any{"refunded": true, "amount_refunded": 1200})
	})
	h.due(t)
	require.Equal(t, "complete", h.status(t, "cs_refunded"))
	require.False(t, h.supports(t), "returned money buys nothing")
	require.NoError(t, h.stripeService.HandleWebhook(refund, h.signWebhookPayload(refund)), "Stripe's resent refund is accepted")

	h.buy(t, "cs_disputed")
	h.stripe.set(func() {
		h.stripe.disputes = []map[string]any{{"id": "dp_1", "object": "dispute", "status": "lost", "payment_intent": "pi_disputed", "charge": "ch_pi_disputed", "amount": 1200}}
		h.stripe.sessions["cs_disputed"] = paidSession("cs_disputed", "pi_disputed", 1200, map[string]any{"disputed": true})
	})
	h.due(t)
	require.Equal(t, "complete", h.status(t, "cs_disputed"))
	require.False(t, h.supports(t), "a lost dispute returns the money too")
}

func TestLapsedCheckoutIsNotAskedAboutAgain(t *testing.T) {
	h := setupAskedHarness(t)
	h.buy(t, "cs_lapsed")
	h.stripe.set(func() {
		h.stripe.sessions["cs_lapsed"] = map[string]any{"id": "cs_lapsed", "status": "expired", "payment_status": "unpaid", "livemode": false}
	})
	h.due(t)
	require.Equal(t, "expired", h.status(t, "cs_lapsed"))
	h.later(48 * time.Hour)
	h.due(t)
	require.NoError(t, h.stripeService.ConfirmCheckout(context.Background(), "cs_lapsed"))
	require.Equal(t, 1, h.stripe.count())

	// Nor is one that has been open longer than any payment takes to settle.
	h.buy(t, "cs_ancient")
	_, err := h.db.Exec(`UPDATE checkout_sessions SET created_at = created_at - INTERVAL '15 days' WHERE session_id = 'cs_ancient'`)
	require.NoError(t, err)
	h.due(t)
	require.Equal(t, 1, h.stripe.count())
}

func TestTopUpAndSubscriptionWithoutAWebhookArePaidOut(t *testing.T) {
	h := setupAskedHarness(t)
	insertBundlePrice(t, h.db, 0, "price_topup", "Credits", "credits", "one_time", "usd", 500, false, "", 0, 0, "", 0, 0, 1, 10, "none", "credits_topup", nil)
	insertBundlePrice(t, h.db, 0, "price_plain", "Plain", "pro", "month", "usd", 900, false, "", 0, 0, "", 0, 0, 1, 10, "none", sessionTypeSubscription, nil)
	seedBusinessAccountCreditEmail(t, h.db, "acct-asked", "buyer@example.test")

	h.stripe.set(func() { h.stripe.next = "cs_topup" })
	_, err := h.stripeService.CreateCheckoutSessionForBusinessAccount("price_topup", "/ok", "/cancel", "buyer@example.test", "acct-asked")
	require.NoError(t, err)
	h.stripe.set(func() { h.stripe.sessions["cs_topup"] = paidSession("cs_topup", "pi_topup", 500, nil) })
	// The buyer asks what they have: only their own checkouts are looked up.
	require.NoError(t, h.stripeService.ConfirmBuyerCheckouts(context.Background(), "stranger@example.test", "acct-other"))
	require.Zero(t, h.stripe.count())
	require.NoError(t, h.stripeService.ConfirmBuyerCheckouts(context.Background(), "Buyer@example.test", "acct-asked"))
	lots := func() (granted, remaining int64) {
		require.NoError(t, h.db.QueryRow(`SELECT COALESCE(SUM(granted),0), COALESCE(SUM(remaining),0) FROM credit_funding_lots WHERE business_account_id = 'acct-asked'`).Scan(&granted, &remaining))
		return granted, remaining
	}
	granted, remaining := lots()
	require.Positive(t, granted)
	require.Equal(t, granted, remaining)

	h.stripe.set(func() { h.stripe.next = "cs_topup_back" })
	_, err = h.stripeService.CreateCheckoutSessionForBusinessAccount("price_topup", "/ok", "/cancel", "buyer@example.test", "acct-asked")
	require.NoError(t, err)
	h.stripe.set(func() {
		h.stripe.sessions["cs_topup_back"] = paidSession("cs_topup_back", "pi_topup_back", 500, map[string]any{"refunded": true, "amount_refunded": 500})
	})
	h.due(t)
	require.Equal(t, "complete", h.status(t, "cs_topup_back"))
	grantedWithReturned, remainingWithReturned := lots()
	require.Equal(t, 2*granted, grantedWithReturned)
	require.Equal(t, remaining, remainingWithReturned, "refunded credits cannot be spent")

	h.stripe.set(func() { h.stripe.next = "cs_plan" })
	_, err = h.stripeService.CreateCheckoutSession("price_plain", "/ok", "/cancel", "")
	require.NoError(t, err)
	h.stripe.set(func() {
		h.stripe.sessions["cs_plan"] = map[string]any{
			"id": "cs_plan", "object": "checkout.session", "mode": "subscription", "status": "complete", "payment_status": "paid", "livemode": false,
			"amount_total": 900, "currency": "usd", "customer": "cus_plan", "subscription": "sub_plan", "customer_details": map[string]any{"email": "plan@example.test"},
			"invoice": map[string]any{"id": "in_plan", "object": "invoice", "status": "paid", "billing_reason": "subscription_create", "customer": "cus_plan", "subscription": "sub_plan", "customer_email": "plan@example.test", "amount_paid": 900, "currency": "usd"},
		}
	})
	h.due(t)
	answer, err := h.accountService.GetEntitlementsContext(context.Background(), "plan@example.test")
	require.NoError(t, err)
	require.Equal(t, "active", answer.Status, fmt.Sprintf("%+v", answer))
	var confirming int
	require.NoError(t, h.db.QueryRow(`SELECT COUNT(*) FROM checkout_sessions WHERE metadata ? 'confirming'`).Scan(&confirming))
	require.Zero(t, confirming)
}

func TestCheckoutReturnPageMakesUsAsk(t *testing.T) {
	h := setupAskedHarness(t)
	server := &Server{stripeService: h.stripeService}
	h.buy(t, "cs_back")
	h.stripe.set(func() { h.stripe.sessions["cs_back"] = paidSession("cs_back", "pi_back", 1200, nil) })
	post := func(body string) int {
		recorder := httptest.NewRecorder()
		server.confirmCheckoutReturn(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/checkout/confirm", strings.NewReader(body)))
		return recorder.Code
	}
	require.Equal(t, http.StatusBadRequest, post(`{"session_id":"{CHECKOUT_SESSION_ID}"}`))
	require.Equal(t, http.StatusNoContent, post(`{"session_id":"cs_back"}`))
	require.True(t, h.supports(t))
}

func TestKeyThatMayNotAskIsShownToTheOwner(t *testing.T) {
	h := setupAskedHarness(t)
	server := &Server{stripeService: h.stripeService}
	h.buy(t, "cs_refused")
	h.stripe.set(func() { h.stripe.refusing = true })

	err := h.stripeService.ConfirmDueCheckouts(context.Background())
	require.Error(t, err)
	const words = "Stripe refuses to answer about payments: the key lacks the right to read Charges"
	require.Contains(t, err.Error(), words)
	require.NotContains(t, err.Error(), "rk_", "no part of the key is written")

	asked := h.stripe.count()
	require.EqualError(t, server.stripePaymentsConfigured(context.Background()), words)
	recorder := httptest.NewRecorder()
	server.providerVerificationReport(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/admin/provider-credentials", nil))
	require.Contains(t, recorder.Body.String(), words)
	require.NotContains(t, recorder.Body.String(), "rk_")
	require.Equal(t, asked, h.stripe.count(), "showing it asks Stripe nothing")

	// The key is given the right: the next paid answer clears the line.
	h.later(time.Hour)
	h.stripe.set(func() {
		h.stripe.refusing = false
		h.stripe.sessions["cs_refused"] = paidSession("cs_refused", "pi_refused", 1200, nil)
	})
	h.due(t)
	require.True(t, h.supports(t))
	require.Empty(t, h.stripeService.PaymentQuestionRefusal())
}

func (h *askedHarness) feeSale(t *testing.T, id string) {
	t.Helper()
	// The general harness uses a deliberately opaque key. Reconciliation
	// requires a recognizable test-mode prefix before it may select a sale.
	h.stripeService.mu.Lock()
	h.stripeService.runtimeConfig.secretKey = "sk_test_local_fixture"
	h.stripeService.mu.Unlock()
	_, err := h.db.Exec(`INSERT INTO checkout_sessions(session_id,status,metadata,amount_cents)
 VALUES($1,'complete',jsonb_build_object('bundle_key',$2::text,'app_key','demo','shop','website','currency','usd'),1200)`, id, h.stripeService.planService.BundleKey())
	require.NoError(t, err)
	_, err = h.db.Exec(`INSERT INTO stripe_webhook_events(stripe_event_id,stripe_object_id,livemode,status,event_type,payload_sha256,processed_at)
 VALUES('evt_'||$1,$1,false,'processed','checkout.session.completed',repeat('a',64),now())`, id)
	require.NoError(t, err)
	_, err = h.db.Exec(`INSERT INTO stripe_checkout_payment_evidence(stripe_event_id,amount_minor,currency,payment_intent_id)
 VALUES('evt_'||$1,1200,'usd','pi_'||$1)`, id)
	require.NoError(t, err)
	h.stripe.set(func() {
		h.stripe.sessions[id] = paidSession(id, "pi_"+id, 1200, map[string]any{
			"livemode": false, "status": "succeeded", "paid": true, "captured": true, "amount_captured": 1200, "currency": "usd",
			"balance_transaction": map[string]any{"object": "balance_transaction", "id": "txn_" + id, "source": "ch_pi_" + id, "type": "charge", "currency": "usd", "amount": 1200, "fee": 65, "net": 1135},
		})
	})
}

func TestWebhookFirstFeeAppearsAfterRetry(t *testing.T) {
	h := setupAskedHarness(t)
	h.feeSale(t, "cs_fee")
	ctx := t.Context()
	check := h.stripeService.ReconcileCheckoutFees
	report := func() *int64 {
		var period time.Time
		require.NoError(t, h.db.QueryRow("SELECT date_trunc('month',processed_at) FROM stripe_webhook_events WHERE stripe_event_id='evt_cs_fee'").Scan(&period))
		data, err := metrics.ShopSales(ctx, h.db, h.stripeService.planService.BundleKey(), period)
		require.NoError(t, err)
		require.Len(t, data.Sales, 1)
		require.False(t, data.Sales[0].Live)
		require.Equal(t, int64(1200), data.Sales[0].Gross)
		require.Equal(t, int64(1), data.Sales[0].Orders)
		return data.Sales[0].Fees
	}
	require.Nil(t, report())
	var tx any
	h.stripe.set(func() {
		charge := h.stripe.sessions["cs_fee"]["payment_intent"].(map[string]any)["latest_charge"].(map[string]any)
		tx, charge["balance_transaction"] = charge["balance_transaction"], nil
	})
	require.NoError(t, check(ctx))
	require.Equal(t, 1, h.stripe.count())
	require.NoError(t, check(ctx))
	require.Equal(t, 1, h.stripe.count(), "retry is not due")
	require.Nil(t, report())
	h.stripe.set(func() {
		h.stripe.sessions["cs_fee"]["payment_intent"].(map[string]any)["latest_charge"].(map[string]any)["balance_transaction"] = tx
	})
	_, err := h.db.Exec("UPDATE stripe_checkout_fee_checks SET next_check=now() WHERE session_id='cs_fee'")
	require.NoError(t, err)
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- check(ctx) }()
	}
	for range 2 {
		require.NoError(t, <-results)
	}
	require.Equal(t, 2, h.stripe.count(), "only one worker owns the retry")
	var amount, fee int64
	require.NoError(t, h.db.QueryRow("SELECT amount_minor,fee_minor FROM stripe_checkout_fees WHERE session_id='cs_fee' AND NOT livemode AND transaction_id='txn_cs_fee' AND payment_intent_id='pi_cs_fee'").Scan(&amount, &fee))
	require.Equal(t, int64(1200), amount)
	require.Equal(t, int64(65), fee)
	require.Equal(t, &fee, report())
	_, err = h.db.Exec("UPDATE stripe_checkout_fee_checks SET next_check=now() WHERE session_id='cs_fee'")
	require.NoError(t, err)
	require.NoError(t, check(ctx))
	require.Equal(t, 2, h.stripe.count(), "verified fees need no more reads")
}

func TestFeeChecksRespectBundleAndMode(t *testing.T) {
	h := setupAskedHarness(t)
	h.feeSale(t, "cs_private")
	worker := h.stripeService.webhookService()
	require.NoError(t, worker.ReconcileCheckoutFees(t.Context(), "unrelated", false))
	require.NoError(t, worker.ReconcileCheckoutFees(t.Context(), h.stripeService.planService.BundleKey(), true))
	require.Zero(t, h.stripe.count())
}

func TestBalancePermissionDoesNotBlockCheckout(t *testing.T) {
	h := setupAskedHarness(t)
	h.buy(t, "cs_limited")
	h.stripe.set(func() {
		h.stripe.denyBalance = true
		h.stripe.sessions["cs_limited"] = paidSession("cs_limited", "pi_limited", 1200, nil)
	})
	h.due(t)
	require.True(t, h.supports(t))
	require.Equal(t, 1, h.stripe.count())
	h.feeSale(t, "cs_unavailable")
	require.EqualError(t, h.stripeService.ReconcileCheckoutFees(t.Context()), "checkout fee read unavailable")
	require.Empty(t, h.stripeService.PaymentQuestionRefusal())
	require.True(t, h.supports(t))
	var rows int
	require.NoError(t, h.db.QueryRow("SELECT COUNT(*) FROM stripe_checkout_fees WHERE session_id='cs_unavailable'").Scan(&rows))
	require.Zero(t, rows)
}

func TestFeeChecksRejectReassignedSessionAndConflictingPayment(t *testing.T) {
	h := setupAskedHarness(t)
	h.feeSale(t, "cs_conflict")
	h.feeSale(t, "cs_replaced")
	_, err := h.db.Exec(`INSERT INTO stripe_webhook_events(stripe_event_id,stripe_object_id,livemode,status,event_type,payload_sha256,processed_at)
 VALUES('evt_other','cs_conflict',false,'processed','checkout.session.async_payment_succeeded',repeat('a',64),now());
 INSERT INTO stripe_checkout_payment_evidence(stripe_event_id,amount_minor,currency,payment_intent_id)
 VALUES('evt_other',1200,'usd','pi_other')`)
	require.NoError(t, err)
	h.stripe.set(func() { h.stripe.sessions["cs_replaced"]["id"] = "cs_foreign" })
	require.NoError(t, h.stripeService.ReconcileCheckoutFees(t.Context()))
	require.Equal(t, 1, h.stripe.count(), "a conflicting receipt cannot authorize a provider read")
	var rows int
	require.NoError(t, h.db.QueryRow("SELECT count(*) FROM stripe_checkout_fees WHERE session_id IN ('cs_replaced','cs_conflict')").Scan(&rows))
	require.Zero(t, rows)
}
