package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	landing_page_business_suite_v1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	billinghttp "landing-page-business-suite-api/handlers/commerce"
)

func newMockStripeServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/checkout/sessions":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"cs_mock","url":"https://stripe.test/cs_mock","status":"open","customer_email":"handler@example.com","customer":"cus_mock","subscription":"sub_mock","amount_total":5000,"mode":"subscription","currency":"usd"}`)
			return
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/subscriptions/"):
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id":"%s","status":"active","cancel_at_period_end":true}`, strings.TrimPrefix(r.URL.Path, "/v1/subscriptions/"))
			return
		case r.Method == http.MethodPost && r.URL.Path == "/v1/billing_portal/sessions":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"url":"https://stripe.test/portal"}`)
			return
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func signStripePayload(t *testing.T, payload []byte, timestamp string, secret string) string {
	t.Helper()
	// Use current timestamp if empty or zero (for timestamp validation compatibility)
	if timestamp == "" || timestamp == "0" {
		timestamp = fmt.Sprintf("%d", time.Now().Unix())
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "." + string(payload)))
	return "t=" + timestamp + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

func TestHandleCheckoutCreateValidation(t *testing.T) {
	db := setupTestDB(t)

	resetStripeTestData(t, db)
	upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_validation", "production", 1000000, 0.001, "credits")
	service := ConfigureStripeServiceSimple(t, db)
	handler := billinghttp.NewConnectHandler(billingConnectDependencies(service))
	_, err := handler.CreateCheckoutSession(context.Background(), connect.NewRequest(&landing_page_business_suite_v1.CreateCheckoutSessionRequest{}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("expected invalid argument for missing fields, got %v", connect.CodeOf(err))
	}
}

func TestHandleCheckoutCreateAndWebhookEndToEnd(t *testing.T) {
	db := setupTestDB(t)
	stripeServer := newMockStripeServer(t)

	resetStripeTestData(t, db)

	productID := upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_handlers", "production", 1000000, 0.001, "credits")
	insertBundlePrice(
		t,
		db,
		productID,
		"price_handlers_sub",
		"Handlers Plan",
		"pro",
		"month",
		"usd",
		5000,
		true,
		"flat_amount",
		100,
		1,
		"intro_lookup",
		1000000,
		0,
		1,
		10,
		"none",
		sessionTypeSubscription,
		map[string]interface{}{"features": []string{"Handlers coverage"}},
	)
	cfg := DefaultStripeTestConfig().WithKeys("pk_test_handlers", "sk_test_handlers", "whsec_handlers")
	stripeService := ConfigureStripeService(t, db, cfg, stripeServer)

	// A plan with monthly credits needs an account to put them in: a buyer who
	// has not signed in and chosen one is refused before Stripe is asked.
	if _, err := stripeService.CreateCheckoutSession("price_handlers_sub", "/ok", "/cancel", "handler@example.com"); err == nil || !strings.Contains(err.Error(), "included credits") {
		t.Fatalf("checkout without an account = %v", err)
	}
	seedBusinessAccountCreditEmail(t, db, "acct-handler-sub", "handler@example.com")
	session, err := stripeService.CreateCheckoutSessionForBusinessAccount("price_handlers_sub", "/ok", "/cancel", "handler@example.com", "acct-handler-sub")
	if err != nil {
		t.Fatalf("checkout create failed: %v", err)
	}

	sessionID := session.SessionId
	body := map[string]interface{}{
		"id":   "evt_handler_checkout_123",
		"type": "checkout.session.completed",
		"data": map[string]interface{}{
			"object": map[string]interface{}{
				"id":             sessionID,
				"customer_email": "handler@example.com",
				"subscription":   "sub_handlers_123",
				"amount_total":   5000,
			},
		},
	}
	payload, _ := json.Marshal(body)

	handler := billinghttp.Webhook(billingWebhookDependencies(stripeService))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/stripe", bytes.NewReader(payload))
	req.Header.Set("Stripe-Signature", signStripePayload(t, payload, "", "whsec_handlers"))
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("webhook handler returned %d: %s", rec.Code, rec.Body.String())
	}

	var status string
	if err := db.QueryRow(`SELECT status FROM subscriptions WHERE subscription_id = $1`, "sub_handlers_123").Scan(&status); err != nil {
		t.Fatalf("expected subscription row: %v", err)
	}
	if status != "active" {
		t.Fatalf("expected active subscription, got %s", status)
	}

	payments := billinghttp.NewConnectHandler(billingConnectDependencies(stripeService))
	_, err = payments.VerifySubscription(context.Background(), connect.NewRequest(&landing_page_business_suite_v1.VerifySubscriptionRequest{UserIdentity: "handler@example.com"}))
	if err != nil {
		t.Fatalf("verify subscription: %v", err)
	}
}

func TestSignedOutCheckoutBelongsToTheAddressTypedOnThePaymentPage(t *testing.T) {
	db := setupTestDB(t)
	stripeServer := newMockStripeServer(t)
	resetStripeTestData(t, db)
	productID := upsertTestBundleProduct(t, db, "guest_bundle", "Guest Bundle", "prod_guest", "production", 1000000, 0.001, "credits")
	insertBundlePrice(t, db, productID, "price_guest_sub", "Guest", "pro", "month", "usd", 5000, false, "", 0, 0, "", 0, 0, 1, 0, "none", sessionTypeSubscription, map[string]interface{}{})
	cfg := DefaultStripeTestConfig().WithKeys("pk_test_handlers", "sk_test_handlers", "whsec_handlers")
	stripeService := ConfigureStripeService(t, db, cfg, stripeServer)
	session, err := stripeService.CreateCheckoutSession("price_guest_sub", "/ok", "/cancel", "")
	if err != nil {
		t.Fatalf("checkout create failed: %v", err)
	}
	payload, _ := json.Marshal(map[string]interface{}{
		"id": "evt_guest_checkout", "type": "checkout.session.completed",
		"data": map[string]interface{}{"object": map[string]interface{}{
			"id": session.SessionId, "customer_email": nil, "customer_details": map[string]interface{}{"email": "Guest@Example.com"},
			"subscription": "sub_guest", "amount_total": 5000,
		}},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/stripe", bytes.NewReader(payload))
	req.Header.Set("Stripe-Signature", signStripePayload(t, payload, "", "whsec_handlers"))
	rec := httptest.NewRecorder()
	billinghttp.Webhook(billingWebhookDependencies(stripeService)).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("webhook handler returned %d: %s", rec.Code, rec.Body.String())
	}
	var email string
	if err := db.QueryRow(`SELECT customer_email FROM subscriptions WHERE subscription_id = $1`, "sub_guest").Scan(&email); err != nil || email != "guest@example.com" {
		t.Fatalf("subscription belongs to %q (%v)", email, err)
	}
}

func TestHandleStripeWebhookCreditTopup(t *testing.T) {
	db := setupTestDB(t)
	stripeServer := newMockStripeServer(t)

	resetStripeTestData(t, db)

	productID := upsertTestBundleProduct(t, db, "credits_bundle", "Credits Bundle", "prod_credits", "production", 1000, 1, "credits")
	insertBundlePrice(
		t,
		db,
		productID,
		"price_credits_topup",
		"Credits Topup",
		"credits",
		"one_time",
		"usd",
		1000,
		false,
		"",
		0,
		0,
		"",
		0,
		0,
		1,
		0,
		"",
		sessionTypeCreditsTopup,
		map[string]interface{}{},
	)
	cfg := DefaultStripeTestConfig().WithKeys("pk_test_handlers", "sk_test_handlers", "whsec_handlers")
	stripeService := ConfigureStripeService(t, db, cfg, stripeServer)
	seedBusinessAccountCreditEmail(t, db, "acct-handler-topup", "credits@example.com")
	session, err := stripeService.CreateCheckoutSessionForBusinessAccount("price_credits_topup", "/ok", "/cancel", "credits@example.com", "acct-handler-topup")
	if err != nil {
		t.Fatalf("checkout creation failed: %v", err)
	}
	sessionID := session.SessionId

	body := map[string]interface{}{
		"id":       "evt_credits_topup_123",
		"type":     "checkout.session.completed",
		"livemode": false,
		"data": map[string]interface{}{
			"object": map[string]interface{}{
				"id":             sessionID,
				"customer_email": "credits@example.com",
				"subscription":   "",
				"amount_total":   1000,
				"currency":       "usd",
				"payment_status": "paid",
			},
		},
	}
	payload, _ := json.Marshal(body)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/stripe", bytes.NewReader(payload))
	req.Header.Set("Stripe-Signature", signStripePayload(t, payload, "", "whsec_handlers"))
	rec := httptest.NewRecorder()

	billinghttp.Webhook(billingWebhookDependencies(stripeService)).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("webhook handler failed: %d %s", rec.Code, rec.Body.String())
	}

	var balance int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(granted),0) FROM credit_funding_lots WHERE business_account_id=$1 AND provider_ref=$2 AND livemode=FALSE AND settlement_state='settled'`, "acct-handler-topup", "evt_credits_topup_123").Scan(&balance); err != nil {
		t.Fatalf("expected attributed funding lot: %v", err)
	}
	if balance != 10000 {
		t.Fatalf("funding lot credits=%d, want 10000", balance)
	}
	var testMode string
	if err := db.QueryRow(`SELECT metadata->>'livemode' FROM business_account_credit_transactions WHERE source='stripe' AND external_event_id=$1`, "evt_credits_topup_123").Scan(&testMode); err != nil {
		t.Fatalf("read propagated test mode: %v", err)
	}
	if testMode != "false" {
		t.Fatalf("test event livemode=%q, want false", testMode)
	}
	seedBusinessAccountCreditEmail(t, db, "acct-handler-live", "credits-live@example.com")
	liveSession, err := stripeService.CreateCheckoutSessionForBusinessAccount("price_credits_topup", "/ok", "/cancel", "credits-live@example.com", "acct-handler-live")
	if err != nil {
		t.Fatalf("create live-mode fixture session: %v", err)
	}
	livePayload, _ := json.Marshal(map[string]interface{}{
		"id": "evt_credits_topup_live_123", "type": "checkout.session.completed", "livemode": true,
		"data": map[string]interface{}{"object": map[string]interface{}{"id": liveSession.SessionId, "customer_email": "credits-live@example.com", "subscription": "", "currency": "usd", "amount_total": 1000, "payment_status": "paid"}},
	})
	liveReq := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/stripe", bytes.NewReader(livePayload))
	liveReq.Header.Set("Stripe-Signature", signStripePayload(t, livePayload, "", "whsec_handlers"))
	liveRec := httptest.NewRecorder()
	billinghttp.Webhook(billingWebhookDependencies(stripeService)).ServeHTTP(liveRec, liveReq)
	if liveRec.Code != http.StatusOK {
		t.Fatalf("live-mode webhook failed: %d %s", liveRec.Code, liveRec.Body.String())
	}
	var liveMode string
	if err := db.QueryRow(`SELECT metadata->>'livemode' FROM business_account_credit_transactions WHERE source='stripe' AND external_event_id=$1`, "evt_credits_topup_live_123").Scan(&liveMode); err != nil {
		t.Fatalf("read propagated live mode: %v", err)
	}
	if liveMode != "true" {
		t.Fatalf("live event livemode=%q, want true", liveMode)
	}
}

func TestHandleStripeWebhookInvoiceEvents(t *testing.T) {
	db := setupTestDB(t)

	resetStripeTestData(t, db)

	// Seed subscription to be updated by invoice events.
	if _, err := db.Exec(`
		INSERT INTO subscriptions (subscription_id, customer_email, status, price_id, bundle_key, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, NOW(), NOW())
		ON CONFLICT (subscription_id) DO NOTHING
	`, "sub_invoice", "invoice@example.com", "past_due", "price_invoice_prev", "business_suite"); err != nil {
		t.Fatalf("failed to seed subscription: %v", err)
	}

	cfg := DefaultStripeTestConfig().WithKeys("pk_test_handlers", "sk_test_handlers", "whsec_handlers")
	provider := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(provider.Close)
	stripeService := ConfigureStripeService(t, db, cfg, provider)

	paidPayload := map[string]interface{}{
		"id":   "evt_invoice_paid_handler",
		"type": "invoice.paid",
		"data": map[string]interface{}{
			"object": map[string]interface{}{
				"subscription":   "sub_invoice",
				"customer_email": "invoice@example.com",
				"customer":       "cus_invoice",
				"lines": map[string]interface{}{
					"data": []interface{}{
						map[string]interface{}{
							"price": map[string]interface{}{
								"id": "price_invoice_new",
							},
						},
					},
				},
			},
		},
	}
	rawPaid, _ := json.Marshal(paidPayload)
	reqPaid := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/stripe", bytes.NewReader(rawPaid))
	reqPaid.Header.Set("Stripe-Signature", signStripePayload(t, rawPaid, "", "whsec_handlers"))
	recPaid := httptest.NewRecorder()
	billinghttp.Webhook(billingWebhookDependencies(stripeService)).ServeHTTP(recPaid, reqPaid)
	if recPaid.Code != http.StatusOK {
		t.Fatalf("invoice.paid handler returned %d: %s", recPaid.Code, recPaid.Body.String())
	}

	var status, priceID string
	if err := db.QueryRow(`SELECT status, price_id FROM subscriptions WHERE subscription_id = $1`, "sub_invoice").Scan(&status, &priceID); err != nil {
		t.Fatalf("failed to load subscription after invoice.paid: %v", err)
	}
	if status != "active" {
		t.Fatalf("expected status active after invoice.paid, got %s", status)
	}
	if priceID != "price_invoice_new" {
		t.Fatalf("expected price updated from invoice lines, got %s", priceID)
	}

	// Payment failed should flip to past_due.
	failedPayload := map[string]interface{}{
		"id":   "evt_invoice_failed_handler",
		"type": "invoice.payment_failed",
		"data": map[string]interface{}{
			"object": map[string]interface{}{
				"subscription":   "sub_invoice",
				"customer_email": "invoice@example.com",
			},
		},
	}
	rawFailed, _ := json.Marshal(failedPayload)
	reqFailed := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/stripe", bytes.NewReader(rawFailed))
	reqFailed.Header.Set("Stripe-Signature", signStripePayload(t, rawFailed, "", "whsec_handlers"))
	recFailed := httptest.NewRecorder()
	billinghttp.Webhook(billingWebhookDependencies(stripeService)).ServeHTTP(recFailed, reqFailed)
	if recFailed.Code != http.StatusOK {
		t.Fatalf("invoice.payment_failed handler returned %d: %s", recFailed.Code, recFailed.Body.String())
	}

	if err := db.QueryRow(`SELECT status FROM subscriptions WHERE subscription_id = $1`, "sub_invoice").Scan(&status); err != nil {
		t.Fatalf("failed to reload subscription after invoice.payment_failed: %v", err)
	}
	if status != "past_due" {
		t.Fatalf("expected past_due after payment_failed, got %s", status)
	}
}

func TestHandleStripeWebhookSubscriptionLifecycle(t *testing.T) {
	db := setupTestDB(t)

	resetStripeTestData(t, db)

	cfg := DefaultStripeTestConfig().WithKeys("pk_test_handlers", "sk_test_handlers", "whsec_handlers")
	stripeService := ConfigureStripeService(t, db, cfg, nil)
	// Seed subscription row to be updated by lifecycle events
	if _, err := db.Exec(`INSERT INTO subscriptions (subscription_id, status, created_at, updated_at) VALUES ($1,$2,NOW(),NOW()) ON CONFLICT (subscription_id) DO UPDATE SET status = EXCLUDED.status`, "sub_lifecycle", "active"); err != nil {
		t.Fatalf("failed to seed subscription: %v", err)
	}

	events := []struct {
		eventID   string
		eventType string
		payload   map[string]interface{}
	}{
		{
			eventID:   "evt_lifecycle_updated",
			eventType: "customer.subscription.updated",
			payload: map[string]interface{}{
				"id":     "sub_lifecycle",
				"status": "past_due",
			},
		},
		{
			eventID:   "evt_lifecycle_deleted",
			eventType: "customer.subscription.deleted",
			payload: map[string]interface{}{
				"id":     "sub_lifecycle",
				"status": "canceled",
			},
		},
	}

	for i, evt := range events {
		body := map[string]interface{}{
			"id":   evt.eventID,
			"type": evt.eventType,
			"data": map[string]interface{}{
				"object": evt.payload,
			},
		}
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/stripe", bytes.NewReader(raw))
		req.Header.Set("Stripe-Signature", signStripePayload(t, raw, "", "whsec_handlers"))
		rec := httptest.NewRecorder()

		billinghttp.Webhook(billingWebhookDependencies(stripeService)).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("event %d (%s) failed: %d %s", i, evt.eventType, rec.Code, rec.Body.String())
		}
	}

	var status string
	var canceledAt *time.Time
	if err := db.QueryRow(`SELECT status, canceled_at FROM subscriptions WHERE subscription_id = $1`, "sub_lifecycle").Scan(&status, &canceledAt); err != nil {
		t.Fatalf("query lifecycle subscription failed: %v", err)
	}
	if status != "canceled" {
		t.Fatalf("expected final status canceled, got %s", status)
	}
	if canceledAt == nil {
		t.Fatalf("expected canceled_at to be set")
	}
}

func TestStripeSettingsHandlers(t *testing.T) {
	t.Setenv("STRIPE_MODE", "test")
	db := setupTestDB(t)

	resetStripeTestData(t, db)

	paymentService := NewPaymentSettingsService(db)
	stripeService := NewStripeServiceWithSettings(db, NewPlanService(db), paymentService)

	handler := billinghttp.NewStripeSettingsConnectHandler(paymentService, stripeService, nil)
	if _, err := handler.UpdateStripeSettings(context.Background(), connect.NewRequest(&landing_page_business_suite_v1.UpdateStripeSettingsRequest{PublishableKey: protoString("pk_live_handlers"), SecretKey: protoString("sk_live_handlers"), WebhookSecret: protoString("whsec_live_handlers"), DashboardUrl: protoString("https://dashboard.stripe.com/test")})); err != nil {
		t.Fatalf("update settings: %v", err)
	}
	response, err := handler.GetStripeSettings(context.Background(), connect.NewRequest(&landing_page_business_suite_v1.GetStripeSettingsRequest{}))
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	if response.Msg.GetSnapshot().GetSource() == landing_page_business_suite_v1.ConfigSource_CONFIG_SOURCE_UNSPECIFIED {
		t.Fatal("expected source to be present in snapshot")
	}
	if !response.Msg.GetSnapshot().GetPublishableKeySet() || !response.Msg.GetSnapshot().GetSecretKeySet() || !response.Msg.GetSnapshot().GetWebhookSecretSet() {
		t.Fatalf("expected all stripe keys to be marked as set")
	}
	if response.Msg.GetSettings().GetDashboardUrl() == "" || response.Msg.GetSettings().GetSecretKey() != "" {
		t.Fatalf("expected dashboard url and redacted secret, got %+v", response.Msg.GetSettings())
	}
}

func TestSubscriptionHandlersVerifyAndCancel(t *testing.T) {
	db := setupTestDB(t)
	stripeServer := newMockStripeServer(t)

	resetStripeTestData(t, db)

	now := time.Now()
	if _, err := db.Exec(`
		INSERT INTO subscriptions (subscription_id, customer_email, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $4)
		ON CONFLICT (subscription_id) DO UPDATE SET status = EXCLUDED.status, updated_at = EXCLUDED.updated_at
	`, "sub_cancelme", "cancelme@example.com", "active", now); err != nil {
		t.Fatalf("failed to seed subscription: %v", err)
	}

	stripeService := ConfigureStripeService(t, db, DefaultStripeTestConfig(), stripeServer)

	payments := billinghttp.NewConnectHandler(billingConnectDependencies(stripeService))
	if _, err := payments.VerifySubscription(context.Background(), connect.NewRequest(&landing_page_business_suite_v1.VerifySubscriptionRequest{UserIdentity: "cancelme@example.com"})); err != nil {
		t.Fatalf("verify subscription: %v", err)
	}
	if _, err := payments.CancelSubscription(context.Background(), connect.NewRequest(&landing_page_business_suite_v1.CancelSubscriptionRequest{UserIdentity: "cancelme@example.com"})); err != nil {
		t.Fatalf("cancel subscription: %v", err)
	}

	var status string
	if err := db.QueryRow(`SELECT status FROM subscriptions WHERE subscription_id = $1`, "sub_cancelme").Scan(&status); err != nil {
		t.Fatalf("failed to reload subscription: %v", err)
	}
	if status != "active" {
		t.Fatalf("expected active status until the period ends, got %s", status)
	}
}

func TestHandleStripeWebhookRequiresSignature(t *testing.T) {
	db := setupTestDB(t)

	resetStripeTestData(t, db)

	stripeService := ConfigureStripeServiceSimple(t, db)
	handler := billinghttp.Webhook(billingWebhookDependencies(stripeService))

	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/stripe", bytes.NewBufferString(`{"type":"test.event"}`))
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing signature, got %d", rec.Code)
	}

	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM subscriptions`).Scan(&count); err != nil {
		t.Fatalf("failed to count subscriptions: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected no subscriptions created when signature missing, found %d", count)
	}
}
