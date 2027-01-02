package main

// The whole path of a support payment against a stand-in for Stripe's API: the
// real checkout, the real signed webhook and the real refund, asked the question
// an app asks. Stripe delivers late, twice, or not at all.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSupportPaymentFromCheckoutToRefund(t *testing.T) {
	const buyer = "buyer@example.test"
	stripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/checkout/sessions" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "cs_support", "url": "https://checkout.stripe.test/cs_support", "status": "open", "amount_total": 1200, "currency": "usd", "mode": "payment"})
	}))
	defer stripe.Close()
	h := setupMonetizationHarness(t, stripe)
	insertBundlePrice(t, h.db, 0, "price_support", "Support", "donation", "one_time", "usd", 1200, false, "", 0, 0, "", 0, 0, 1, 10, "none", "supporter_contribution", nil)

	supports := func(who string) bool {
		t.Helper()
		answer, err := h.accountService.GetEntitlementsContext(context.Background(), who)
		require.NoError(t, err)
		return answer.Supporter != ""
	}
	// A buyer who is not signed in: the address is typed into Stripe's page.
	paid := func(event, kind, status string) {
		t.Helper()
		h.fireWebhook(t, map[string]any{"id": event, "type": kind, "livemode": false, "data": map[string]any{"object": map[string]any{
			"id": "cs_support", "object": "checkout.session", "mode": "payment", "payment_status": status, "amount_total": 1200, "currency": "usd",
			"payment_intent": "pi_support", "customer_details": map[string]any{"email": "Buyer@Example.test"},
		}}})
	}
	refunded := func(event string) {
		t.Helper()
		h.fireWebhook(t, map[string]any{"id": event, "type": "charge.refunded", "livemode": false, "data": map[string]any{"object": map[string]any{
			"id": "ch_support", "object": "charge", "payment_intent": "pi_support", "refunded": true, "amount": 1200, "amount_refunded": 1200,
		}}})
	}

	_, err := h.stripeService.CreateCheckoutSession("price_support", "/thank-you", "/checkout", "")
	require.NoError(t, err)
	require.False(t, supports(buyer), "a checkout nobody paid for, or whose webhook never came, is not support")

	paid("evt_unsettled", "checkout.session.completed", "unpaid")
	require.False(t, supports(buyer), "money that has not arrived yet is not support")

	paid("evt_settled", "checkout.session.async_payment_succeeded", "paid")
	require.True(t, supports(buyer), "late money counts when it arrives")
	require.False(t, supports("other@example.test"), "support belongs to the address that paid")

	// Stripe repeats itself: the same delivery, and the same payment told again.
	paid("evt_settled", "checkout.session.async_payment_succeeded", "paid")
	paid("evt_again", "checkout.session.completed", "paid")
	var rows int
	require.NoError(t, h.db.QueryRow(`SELECT COUNT(*) FROM checkout_sessions WHERE session_id = 'cs_support'`).Scan(&rows))
	require.Equal(t, 1, rows)
	require.True(t, supports(buyer))

	refunded("evt_refund")
	require.False(t, supports(buyer), "a full refund ends the support")
	refunded("evt_refund")
	refunded("evt_refund_told_again")
	paid("evt_paid_after_refund", "checkout.session.completed", "paid")
	require.False(t, supports(buyer), "an old payment told again does not bring refunded support back")
}

// Stripe does not promise order. A refund that overtakes its own payment notice
// must be refused, so that Stripe sends it again, and not swallowed: the late
// payment notice would otherwise open everything for money already returned.
func TestSupportRefundThatArrivesBeforeThePaymentIsAskedForAgain(t *testing.T) {
	h := setupMonetizationHarness(t, nil)
	payload := []byte(`{"id":"evt_early_refund","type":"charge.refunded","livemode":false,"data":{"object":{"id":"ch_early","object":"charge","payment_intent":"pi_early","refunded":true}}}`)
	require.Error(t, h.stripeService.HandleWebhook(payload, h.signWebhookPayload(payload)))
}
