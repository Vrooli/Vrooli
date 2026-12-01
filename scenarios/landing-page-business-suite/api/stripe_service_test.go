package main

import (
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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	landing_page_business_suite_v1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"landing-page-business-suite-api/internal/commerce"
)

type legacyStripeWebhookServiceFixture struct{}

func (legacyStripeWebhookServiceFixture) HandleWebhook([]byte, string) error { return nil }
func (legacyStripeWebhookServiceFixture) VerifyWebhookSignature([]byte, string) bool {
	return true
}

func TestStripeWebhookServiceContextCapabilityRemainsOptional(t *testing.T) {
	var legacy StripeWebhookService = legacyStripeWebhookServiceFixture{}
	if _, ok := legacy.(ContextualStripeWebhookService); ok {
		t.Fatal("legacy StripeWebhookService unexpectedly implements contextual capability")
	}
}

// [REQ:STRIPE-CONFIG] Test Stripe credential-authority configuration
func TestNewStripeService(t *testing.T) {
	t.Setenv("STRIPE_MODE", "test")
	db := setupTestDB(t)

	payment := NewPaymentSettingsService(db)
	if _, err := payment.SaveStripeSettings(context.Background(), commerce.StripeSettingsInput{
		PublishableKey: ptrStripe("pk_test_123"),
		SecretKey:      ptrStripe("sk_test_123"),
		WebhookSecret:  ptrStripe("whsec_123"),
	}); err != nil {
		t.Fatalf("failed to seed authority-backed test credentials: %v", err)
	}

	service := NewStripeServiceWithSettings(db, NewPlanService(db), payment)
	if service == nil {
		t.Fatal("NewStripeService returned nil")
	}

	snapshot := service.ConfigSnapshot()
	if !snapshot.PublishableKeySet {
		t.Fatalf("expected publishable key to be detected")
	}
	if snapshot.PublishableKeyPreview == "" {
		t.Fatalf("expected publishable key preview to be populated")
	}
	if !snapshot.SecretKeySet {
		t.Fatalf("expected secret key to be detected")
	}
	if !snapshot.WebhookSecretSet {
		t.Fatalf("expected webhook secret to be detected")
	}
}

func TestStripeService_ConfigLoaderOverride(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	productID := upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_loader", "production", 1000000, 0.001, "credits")
	insertBundlePrice(
		t,
		db,
		productID,
		"price_loader",
		"Loader Plan",
		"pro",
		"month",
		"usd",
		4900,
		false,
		"",
		0,
		0,
		"",
		0,
		0,
		1,
		10,
		"none",
		sessionTypeSubscription,
		map[string]interface{}{},
	)

	stripeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/checkout/sessions" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"cs_loader","url":"https://stripe.test/cs_loader","status":"open","customer_email":"loader@example.com","subscription":"sub_loader","amount_total":4900,"mode":"subscription","currency":"usd"}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer stripeServer.Close()

	// Use ConfigureStripeService with custom keys
	cfg := DefaultStripeTestConfig().WithKeys("pk_loader", "rk_loader", "whsec_loader")
	service := ConfigureStripeService(t, db, cfg, stripeServer)

	session, err := service.CreateCheckoutSession(
		"price_loader",
		"/ok",
		"/cancel",
		"loader@example.com",
	)
	if err != nil {
		t.Fatalf("CreateCheckoutSession failed with custom loader: %v", err)
	}
	if session.Url != "https://stripe.test/cs_loader" {
		t.Fatalf("expected session URL from mock stripe, got %s", session.Url)
	}
	if session.PublishableKey != "pk_loader" {
		t.Fatalf("expected publishable key from custom loader, got %s", session.PublishableKey)
	}
}

// [REQ:STRIPE-ROUTES] Test checkout session creation
func TestCreateCheckoutSession(t *testing.T) {
	db := setupTestDB(t)

	// setupTestDB applies the embedded checkout_sessions schema.
	var err error

	productID := upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_business_suite", "production", 1000000, 0.001, "credits")
	insertBundlePrice(t, db, productID, "price_123", "Test Plan", "pro", "month", "usd", 5000, true, "flat_amount", 100, 1, "test_intro_lookup", 1000000, 0, 1, 10, "none", sessionTypeSubscription, map[string]interface{}{})

	stripeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/checkout/sessions" && r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"cs_test_created","url":"https://checkout.stripe.test/cs_test_created","status":"open","customer_email":"test@example.com","customer":"cus_123","subscription":"sub_123","amount_total":5000,"mode":"subscription","currency":"usd"}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer stripeServer.Close()

	service := ConfigureStripeService(t, db, DefaultStripeTestConfig(), stripeServer)

	session, err := service.CreateCheckoutSession(
		"price_123",
		"/success",
		"/cancel",
		"test@example.com",
	)
	if err != nil {
		t.Fatalf("CreateCheckoutSession failed: %v", err)
	}

	if session.CustomerEmail != "test@example.com" {
		t.Errorf("Expected customer test@example.com, got %v", session.CustomerEmail)
	}

	if session.Status != landing_page_business_suite_v1.CheckoutSessionStatus_CHECKOUT_SESSION_STATUS_OPEN {
		t.Errorf("Expected status open, got %v", session.Status)
	}

	// Verify session was stored in database
	var count int
	err = db.QueryRow("SELECT COUNT(*) FROM checkout_sessions WHERE customer_email = $1", "test@example.com").Scan(&count)
	if err != nil {
		t.Fatalf("Failed to query database: %v", err)
	}

	if count != 1 {
		t.Errorf("Expected 1 checkout session in database, got %d", count)
	}
}

func TestCreateCheckoutSessionRequiresSecret(t *testing.T) {
	db := setupTestDB(t)

	// Configure service with no secret key to test error handling
	service := requireTestStripeService(t, db)
	service.UseConfigLoader(func(ctx context.Context) (stripeRuntimeConfig, error) {
		return stripeRuntimeConfig{
			publishableKey: "pk_test_missing_secret",
			secretKey:      "", // Missing secret key
			webhookSecret:  "",
			hasPublishable: true,
			hasSecret:      false,
			hasWebhook:     false,
			source:         "test",
		}, nil
	})
	if err := service.RefreshConfig(context.Background()); err != nil {
		t.Fatalf("refresh failed: %v", err)
	}

	_, err := service.CreateCheckoutSession("price_missing_secret", "/ok", "/cancel", "no-secret@example.com")
	if err == nil {
		t.Fatalf("expected error when secret key is missing")
	}
}

// [REQ:STRIPE-SIG] Test webhook signature verification
func TestVerifyWebhookSignature(t *testing.T) {
	db := setupTestDB(t)

	cfg := DefaultStripeTestConfig().WithKeys("pk_test_valid", "sk_test_valid", "whsec_test_secret")
	service := ConfigureStripeService(t, db, cfg, nil)

	payload := []byte(`{"type":"checkout.session.completed","data":{}}`)
	timestamp := time.Now().Unix()
	timestampStr := fmt.Sprintf("%d", timestamp)

	// Generate valid signature
	signedPayload := timestampStr + "." + string(payload)
	mac := hmac.New(sha256.New, []byte("whsec_test_secret"))
	mac.Write([]byte(signedPayload))
	signature := hex.EncodeToString(mac.Sum(nil))

	signatureHeader := "t=" + timestampStr + ",v1=" + signature

	// Test valid signature
	if !service.VerifyWebhookSignature(payload, signatureHeader) {
		t.Error("Valid signature was rejected")
	}

	// Test invalid signature
	invalidHeader := "t=" + timestampStr + ",v1=invalid_signature"
	if service.VerifyWebhookSignature(payload, invalidHeader) {
		t.Error("Invalid signature was accepted")
	}

	// Test missing signature
	if service.VerifyWebhookSignature(payload, "") {
		t.Error("Missing signature was accepted")
	}
}

func TestEphemeralStripeWebhookSecretPreservesAuthorityWebhookVerification(t *testing.T) {
	db := setupTestDB(t)
	service := ConfigureStripeService(t, db, DefaultStripeTestConfig().WithKeys("pk_test_valid", "sk_test_valid", "whsec_authority"), nil)
	payload := []byte(`{"id":"evt_test","type":"customer.updated","data":{"object":{}}}`)
	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	signatureFor := func(secret string) string {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(timestamp + "." + string(payload)))
		return "t=" + timestamp + ",v1=" + hex.EncodeToString(mac.Sum(nil))
	}

	restore := service.useEphemeralWebhookSecret("whsec_cli_listener")
	if !service.VerifyWebhookSignature(payload, signatureFor("whsec_authority")) {
		t.Fatal("authority webhook signature was rejected while the test listener was active")
	}
	if !service.VerifyWebhookSignature(payload, signatureFor("whsec_cli_listener")) {
		t.Fatal("listener webhook signature was rejected")
	}
	restore()
	if !service.VerifyWebhookSignature(payload, signatureFor("whsec_authority")) {
		t.Fatal("authority webhook signature was rejected after the test listener closed")
	}
	if service.VerifyWebhookSignature(payload, signatureFor("whsec_cli_listener")) {
		t.Fatal("listener webhook signature remained valid after the test listener closed")
	}
}

// [REQ:STRIPE-ROUTES] Test webhook handling
func TestHandleWebhook_CheckoutCompleted(t *testing.T) {
	db := setupTestDB(t)

	// setupTestDB applies the embedded checkout_sessions and subscriptions schemas.
	var err error

	productID := upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_business_suite", "production", 1000000, 0.001, "credits")
	insertBundlePrice(t, db, productID, "price_123", "Test Plan", "pro", "month", "usd", 5000, true, "flat_amount", 100, 1, "test_intro_lookup", 1000000, 0, 1, 10, "none", sessionTypeSubscription, map[string]interface{}{})

	// Insert initial checkout session
	_, err = db.Exec(`
		INSERT INTO checkout_sessions (session_id, customer_email, price_id, status)
		VALUES ($1, $2, $3, $4)
	`, "cs_test_123", "test@example.com", "price_123", "open")
	if err != nil {
		t.Fatalf("Failed to insert checkout session: %v", err)
	}

	event := map[string]interface{}{
		"id":       "evt_checkout_123",
		"type":     "checkout.session.completed",
		"livemode": false,
		"data": map[string]interface{}{
			"object": map[string]interface{}{
				"id":             "cs_test_123",
				"customer_email": "test@example.com",
				"subscription":   "sub_123",
				"payment_intent": "pi_test_123",
				"payment_status": "paid",
				"amount_total":   5000,
				"currency":       "usd",
				"metadata": map[string]interface{}{
					"lpbs_py1_test_run_id":  "py1-checkout-run-123",
					"lpbs_py1_test_outcome": "checkout_success",
				},
			},
		},
	}

	service, payload, signatureHeader := newSignedStripeWebhook(t, db, event, "pk_test_valid", "sk_test_valid", "whsec_test_secret")

	err = service.HandleWebhook(payload, signatureHeader)
	if err != nil {
		t.Fatalf("HandleWebhook failed: %v", err)
	}

	// Verify checkout session was updated
	var status, subscriptionID string
	err = db.QueryRow(`
		SELECT status, subscription_id FROM checkout_sessions WHERE session_id = $1
	`, "cs_test_123").Scan(&status, &subscriptionID)
	if err != nil {
		t.Fatalf("Failed to query checkout session: %v", err)
	}

	if status != "complete" {
		t.Errorf("Expected status complete, got %s", status)
	}

	if subscriptionID != "sub_123" {
		t.Errorf("Expected subscription_id sub_123, got %s", subscriptionID)
	}
	var eventID, checkoutSessionID, paymentIntentID, retainedRunID, outcome, currency, ledgerStatus string
	var amount int64
	err = db.QueryRow(`SELECT stripe_event_id,checkout_session_id,payment_intent_id,run_id,outcome,amount_minor,currency,money_ledger_status FROM py1_test_economic_receipts`).Scan(&eventID, &checkoutSessionID, &paymentIntentID, &retainedRunID, &outcome, &amount, &currency, &ledgerStatus)
	if err != nil || eventID != "evt_checkout_123" || checkoutSessionID != "cs_test_123" || paymentIntentID != "pi_test_123" || retainedRunID != "py1-checkout-run-123" || outcome != "checkout_success" || amount != 5000 || currency != "usd" || ledgerStatus != "pending" {
		t.Fatalf("PY1 economic receipt = event %q session %q payment %q run %q outcome %q amount %d currency %q ledger %q err=%v", eventID, checkoutSessionID, paymentIntentID, retainedRunID, outcome, amount, currency, ledgerStatus, err)
	}
	if err := service.HandleWebhook(payload, signatureHeader); err != nil {
		t.Fatalf("duplicate completed checkout webhook: %v", err)
	}
	var receiptCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM py1_test_economic_receipts`).Scan(&receiptCount); err != nil || receiptCount != 1 {
		t.Fatalf("PY1 economic receipt count = %d, err=%v; want one", receiptCount, err)
	}

	// Verify subscription was created
	var subStatus string
	err = db.QueryRow(`
		SELECT status FROM subscriptions WHERE subscription_id = $1
	`, "sub_123").Scan(&subStatus)
	if err != nil {
		t.Fatalf("Failed to query subscription: %v", err)
	}

	if subStatus != "active" {
		t.Errorf("Expected subscription status active, got %s", subStatus)
	}
}

// [REQ:SUB-VERIFY] Test subscription verification
func TestVerifySubscription(t *testing.T) {
	db := setupTestDB(t)

	// setupTestDB applies the embedded subscriptions schema.
	var err error

	// Insert test subscription
	_, err = db.Exec(`
		INSERT INTO subscriptions (subscription_id, customer_email, status)
		VALUES ($1, $2, $3)
	`, "sub_test_123", "active@example.com", "active")
	if err != nil {
		t.Fatalf("Failed to insert subscription: %v", err)
	}

	stripeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/subscriptions/sub_cancel_test") {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"sub_cancel_test","status":"canceled"}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer stripeServer.Close()

	service := ConfigureStripeService(t, db, DefaultStripeTestConfig(), stripeServer)

	// Test active subscription
	result, err := service.VerifySubscription("active@example.com")
	if err != nil {
		t.Fatalf("VerifySubscription failed: %v", err)
	}

	if result.State != shared.SubscriptionState_SUBSCRIPTION_STATE_ACTIVE {
		t.Errorf("Expected status active, got %v", result.State)
	}

	// [REQ:SUB-CACHE] Verify cache metadata is present
	if result.CachedAt == nil {
		t.Error("Expected cached_at in result")
	}

	if result.CacheAgeMs < 0 {
		t.Error("Expected non-negative cache_age_ms in result")
	}

	// Test non-existent subscription
	result, err = service.VerifySubscription("nonexistent@example.com")
	if err != nil {
		t.Fatalf("VerifySubscription failed: %v", err)
	}

	if result.State != shared.SubscriptionState_SUBSCRIPTION_STATE_INACTIVE {
		t.Errorf("Expected status inactive, got %v", result.State)
	}
}

// [REQ:SUB-CANCEL] Test subscription cancellation
func TestCancelSubscription(t *testing.T) {
	db := setupTestDB(t)

	// setupTestDB applies the embedded subscriptions schema.
	var err error

	// Insert active subscription
	_, err = db.Exec(`
		INSERT INTO subscriptions (subscription_id, customer_email, status)
		VALUES ($1, $2, $3)
	`, "sub_cancel_test", "cancel@example.com", "active")
	if err != nil {
		t.Fatalf("Failed to insert subscription: %v", err)
	}

	mockStripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/subscriptions/") {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id":"%s","status":"active","cancel_at_period_end":true}`, strings.TrimPrefix(r.URL.Path, "/v1/subscriptions/"))
			return
		}
		http.NotFound(w, r)
	}))
	defer mockStripe.Close()

	service := ConfigureStripeService(t, db, DefaultStripeTestConfig(), mockStripe)

	// Cancel subscription
	result, err := service.CancelSubscription("cancel@example.com")
	if err != nil {
		t.Fatalf("CancelSubscription failed: %v", err)
	}

	if result.GetSubscriptionId() != "sub_cancel_test" {
		t.Errorf("Expected subscription_id sub_cancel_test, got %v", result.GetSubscriptionId())
	}

	if result.State != shared.SubscriptionState_SUBSCRIPTION_STATE_ACTIVE {
		t.Errorf("Expected active state until the period ends, got %v", result.State)
	}
	if result.GetCanceledAt() != nil {
		t.Error("Expected no terminal cancellation timestamp before period end")
	}
	if !strings.Contains(result.GetMessage(), "access remains active") {
		t.Errorf("Expected period-end cancellation message, got %q", result.GetMessage())
	}

	// Verify database was updated
	var status string
	var canceledAt *time.Time
	err = db.QueryRow(`
		SELECT status, canceled_at FROM subscriptions WHERE subscription_id = $1
	`, "sub_cancel_test").Scan(&status, &canceledAt)
	if err != nil {
		t.Fatalf("Failed to query subscription: %v", err)
	}

	if status != "active" {
		t.Errorf("Expected database status active until period end, got %s", status)
	}

	if canceledAt != nil {
		t.Error("Expected canceled_at to remain unset until terminal cancellation")
	}

	// Test canceling non-existent subscription
	_, err = service.CancelSubscription("nonexistent@example.com")
	if err == nil {
		t.Error("Expected error when canceling non-existent subscription")
	}
}

// [REQ:SUB-CACHE] Test subscription cache behavior
func TestVerifySubscription_CacheWarning(t *testing.T) {
	db := setupTestDB(t)

	// setupTestDB applies the embedded subscriptions schema.
	var err error

	// Insert stale subscription (updated_at > 60s ago)
	staleTime := time.Now().Add(-120 * time.Second)
	_, err = db.Exec(`
		INSERT INTO subscriptions (subscription_id, customer_email, status, updated_at)
		VALUES ($1, $2, $3, $4)
	`, "sub_stale", "stale@example.com", "active", staleTime)
	if err != nil {
		t.Fatalf("Failed to insert subscription: %v", err)
	}

	service := ConfigureStripeService(t, db, DefaultStripeTestConfig(), nil)

	result, err := service.VerifySubscription("stale@example.com")
	if err != nil {
		t.Fatalf("VerifySubscription failed: %v", err)
	}

	if result == nil || result.State == shared.SubscriptionState_SUBSCRIPTION_STATE_INACTIVE {
		t.Errorf("Expected a subscription status, got %v", result)
	}
}

func TestPersistSubscriptionFromStripe_PreservesPlanTier(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_test", "production", 1_000_000, 0.001, "credits")
	service := requireTestStripeService(t, db)

	_, err := db.Exec(`
		INSERT INTO subscriptions (subscription_id, customer_email, status, plan_tier, bundle_key, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,NOW(),NOW())
	`, "sub_keep", "keep@example.com", "active", "pro", "business_suite")
	require.NoError(t, err)

	sub := &commerce.StripeSubscription{
		ID:            "sub_keep",
		Status:        "active",
		Customer:      "cus_keep",
		CustomerEmail: "keep@example.com",
		Metadata:      map[string]interface{}{},
	}

	_, err = service.persistSubscriptionFromStripe("", sub)
	require.NoError(t, err)

	var planTier string
	err = db.QueryRow(`SELECT plan_tier FROM subscriptions WHERE subscription_id = $1`, "sub_keep").Scan(&planTier)
	require.NoError(t, err)
	assert.Equal(t, "pro", planTier)
}

func TestPersistInvoiceStatus_InfersPlanTierFromPriceID(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_test", "production", 1_000_000, 0.001, "credits")
	service := requireTestStripeService(t, db)

	err := service.persistInvoiceStatus("sub_infer", "cus_infer", "infer@example.com", "price_solo_monthly", "active")
	require.NoError(t, err)

	var planTier string
	err = db.QueryRow(`SELECT plan_tier FROM subscriptions WHERE subscription_id = $1`, "sub_infer").Scan(&planTier)
	require.NoError(t, err)
	assert.Equal(t, "solo", planTier)
	_, err = db.Exec(`UPDATE subscriptions SET business_account_id='acct_bound_invoice_fixture' WHERE subscription_id='sub_infer'`)
	require.NoError(t, err)
	err = service.persistInvoiceStatus("sub_infer", "cus_infer", "infer@example.com", "price_other_monthly", "past_due")
	require.ErrorContains(t, err, "account binding changed")
	var price, status, account string
	require.NoError(t, db.QueryRow(`SELECT price_id,status,business_account_id FROM subscriptions WHERE subscription_id='sub_infer'`).Scan(&price, &status, &account))
	require.Equal(t, []string{"price_solo_monthly", "active", "acct_bound_invoice_fixture"}, []string{price, status, account})
}

// ============================================================================
// extractBillingCycleDay Tests (GAP-005)
// ============================================================================

func TestExtractBillingCycleDay(t *testing.T) {
	tests := []struct {
		name      string
		timestamp int64
		expected  int
	}{
		{"zero", 0, 0},
		{"negative", -1, 0},
		{"day 15", time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC).Unix(), 15},
		{"day 1", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Unix(), 1},
		{"day 28", time.Date(2026, 1, 28, 23, 59, 0, 0, time.UTC).Unix(), 28},
		{"day 29 capped", time.Date(2026, 1, 29, 12, 0, 0, 0, time.UTC).Unix(), 28},
		{"day 31 capped", time.Date(2026, 1, 31, 12, 0, 0, 0, time.UTC).Unix(), 28},
		{"day 30 capped", time.Date(2026, 4, 30, 12, 0, 0, 0, time.UTC).Unix(), 28},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := commerce.ExtractBillingCycleDay(tc.timestamp); got != tc.expected {
				t.Errorf("expected %d, got %d", tc.expected, got)
			}
		})
	}
}

// ============================================================================
// chooseUserIdentity Tests (Pure Function)
// ============================================================================

func TestChooseUserIdentity_UserHintProvided(t *testing.T) {
	sub := &commerce.StripeSubscription{
		CustomerEmail: "sub@example.com",
		Customer:      "cus_123",
	}

	result := commerce.ChooseSubscriptionUserIdentity("user@example.com", sub)
	if result != "user@example.com" {
		t.Errorf("expected user hint to be returned, got %s", result)
	}
}

func TestChooseUserIdentity_NilSubscription(t *testing.T) {
	result := commerce.ChooseSubscriptionUserIdentity("", nil)
	if result != "" {
		t.Errorf("expected empty string for nil subscription, got %s", result)
	}
}

func TestChooseUserIdentity_SubscriptionWithEmail(t *testing.T) {
	sub := &commerce.StripeSubscription{
		CustomerEmail: "sub@example.com",
		Customer:      "cus_123",
	}

	result := commerce.ChooseSubscriptionUserIdentity("", sub)
	if result != "sub@example.com" {
		t.Errorf("expected subscription email, got %s", result)
	}
}

func TestChooseUserIdentity_SubscriptionWithCustomerOnly(t *testing.T) {
	sub := &commerce.StripeSubscription{
		CustomerEmail: "",
		Customer:      "cus_123",
	}

	result := commerce.ChooseSubscriptionUserIdentity("", sub)
	if result != "cus_123" {
		t.Errorf("expected customer ID, got %s", result)
	}
}

func TestChooseUserIdentity_EmptyUserHintAndEmail(t *testing.T) {
	sub := &commerce.StripeSubscription{
		CustomerEmail: "",
		Customer:      "",
	}

	result := commerce.ChooseSubscriptionUserIdentity("", sub)
	if result != "" {
		t.Errorf("expected empty string, got %s", result)
	}
}

func TestChooseUserIdentity_WhitespaceHandling(t *testing.T) {
	sub := &commerce.StripeSubscription{
		CustomerEmail: "sub@example.com",
		Customer:      "cus_123",
	}

	// Whitespace-only user hint should fall back to subscription
	result := commerce.ChooseSubscriptionUserIdentity("   ", sub)
	if result != "sub@example.com" {
		t.Errorf("expected subscription email for whitespace hint, got %s", result)
	}
}

// ============================================================================
// VerifyStripePrice Tests (HTTP Mock)
// ============================================================================

func TestVerifyStripePrice_ValidPriceID(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	stripeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/prices/price_valid") {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{
				"id": "price_valid",
				"lookup_key": "pro_monthly",
				"currency": "usd",
				"unit_amount": 4900,
				"active": true,
				"recurring": {"interval": "month"},
				"product": {"name": "Pro Plan"}
			}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer stripeServer.Close()

	service := NewStripeService(db)
	service.UseHTTPClient(stripeServer.Client())
	service.UseConfigLoader(func(ctx context.Context) (stripeRuntimeConfig, error) {
		return stripeRuntimeConfig{
			publishableKey: "pk_test",
			secretKey:      "sk_test",
			hasPublishable: true,
			hasSecret:      true,
			apiBase:        stripeServer.URL,
		}, nil
	})
	if err := service.RefreshConfig(context.Background()); err != nil {
		t.Fatalf("Failed to refresh stripe config: %v", err)
	}

	result, err := service.VerifyStripePrice("price_valid")
	if err != nil {
		t.Fatalf("VerifyStripePrice failed: %v", err)
	}

	if result["id"] != "price_valid" {
		t.Errorf("expected id 'price_valid', got %v", result["id"])
	}
	if result["currency"] != "usd" {
		t.Errorf("expected currency 'usd', got %v", result["currency"])
	}
	if result["active"] != true {
		t.Errorf("expected active true, got %v", result["active"])
	}
}

func TestVerifyStripePrice_ValidLookupKey(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	stripeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/v1/prices") {
			// First call: lookup by key
			if strings.Contains(r.URL.RawQuery, "lookup_keys") {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"data": [{"id": "price_from_lookup"}]}`)
				return
			}
			// Second call: get price by ID
			if strings.Contains(r.URL.Path, "price_from_lookup") {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{
					"id": "price_from_lookup",
					"lookup_key": "pro_monthly",
					"currency": "usd",
					"unit_amount": 4900,
					"active": true,
					"recurring": {"interval": "month"},
					"product": {"name": "Pro Plan"}
				}`)
				return
			}
		}
		http.NotFound(w, r)
	}))
	defer stripeServer.Close()

	service := NewStripeService(db)
	service.UseHTTPClient(stripeServer.Client())
	service.UseConfigLoader(func(ctx context.Context) (stripeRuntimeConfig, error) {
		return stripeRuntimeConfig{
			publishableKey: "pk_test",
			secretKey:      "sk_test",
			hasPublishable: true,
			hasSecret:      true,
			apiBase:        stripeServer.URL,
		}, nil
	})
	if err := service.RefreshConfig(context.Background()); err != nil {
		t.Fatalf("Failed to refresh stripe config: %v", err)
	}

	result, err := service.VerifyStripePrice("pro_monthly")
	if err != nil {
		t.Fatalf("VerifyStripePrice failed: %v", err)
	}

	if result["id"] != "price_from_lookup" {
		t.Errorf("expected id 'price_from_lookup', got %v", result["id"])
	}
}

func TestVerifyStripePrice_EmptyKey(t *testing.T) {
	db := setupTestDB(t)

	service := NewStripeService(db)

	_, err := service.VerifyStripePrice("")
	if err == nil {
		t.Error("expected error for empty key")
	}
}

func TestVerifyStripePrice_PriceNotFound(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	stripeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "lookup_keys") {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data": []}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error": {"message": "No such price"}}`)
	}))
	defer stripeServer.Close()

	service := NewStripeService(db)
	service.UseHTTPClient(stripeServer.Client())
	service.UseConfigLoader(func(ctx context.Context) (stripeRuntimeConfig, error) {
		return stripeRuntimeConfig{
			publishableKey: "pk_test",
			secretKey:      "sk_test",
			hasPublishable: true,
			hasSecret:      true,
			apiBase:        stripeServer.URL,
		}, nil
	})
	if err := service.RefreshConfig(context.Background()); err != nil {
		t.Fatalf("Failed to refresh stripe config: %v", err)
	}

	_, err := service.VerifyStripePrice("nonexistent_key")
	if err == nil {
		t.Error("expected error for nonexistent price")
	}
}

func TestVerifyStripePrice_NetworkError(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	service := NewStripeService(db)
	service.UseConfigLoader(func(ctx context.Context) (stripeRuntimeConfig, error) {
		return stripeRuntimeConfig{
			publishableKey: "pk_test",
			secretKey:      "sk_test",
			hasPublishable: true,
			hasSecret:      true,
			apiBase:        "http://localhost:99999", // Invalid port
		}, nil
	})
	if err := service.RefreshConfig(context.Background()); err != nil {
		t.Fatalf("Failed to refresh stripe config: %v", err)
	}

	_, err := service.VerifyStripePrice("price_test")
	if err == nil {
		t.Error("expected network error")
	}
}

func TestVerifyStripePriceTyped_Success(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	stripeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/prices/price_typed") {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{
				"id": "price_typed",
				"lookup_key": "pro_monthly",
				"currency": "usd",
				"unit_amount": 4900,
				"active": true,
				"recurring": {"interval": "month"},
				"product": {"name": "Pro Plan"}
			}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer stripeServer.Close()

	service := NewStripeService(db)
	service.UseHTTPClient(stripeServer.Client())
	service.UseConfigLoader(func(ctx context.Context) (stripeRuntimeConfig, error) {
		return stripeRuntimeConfig{
			publishableKey: "pk_test",
			secretKey:      "sk_test",
			hasPublishable: true,
			hasSecret:      true,
			apiBase:        stripeServer.URL,
		}, nil
	})
	if err := service.RefreshConfig(context.Background()); err != nil {
		t.Fatalf("Failed to refresh stripe config: %v", err)
	}

	info, err := service.VerifyStripePriceTyped("price_typed")
	if err != nil {
		t.Fatalf("VerifyStripePriceTyped failed: %v", err)
	}

	if info.ID != "price_typed" {
		t.Errorf("expected id 'price_typed', got %s", info.ID)
	}
	if info.Currency != "usd" {
		t.Errorf("expected currency 'usd', got %s", info.Currency)
	}
	if !info.Active {
		t.Error("expected active to be true")
	}
}

// ============================================================================
// Webhook Handler Tests
// ============================================================================

func newSignedStripeWebhook(t *testing.T, db StripeTestStore, event map[string]interface{}, publishableKey, secretKey, webhookSecret string) (*StripeService, []byte, string) {
	t.Helper()
	// Some handlers try to refresh provider state even when the fixture only
	// exercises the webhook. Keep those requests on loopback.
	provider := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(provider.Close)
	service := ConfigureStripeService(t, db, DefaultStripeTestConfig().WithKeys(publishableKey, secretKey, webhookSecret), provider)
	payload, err := json.Marshal(event)
	require.NoError(t, err)
	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	mac := hmac.New(sha256.New, []byte(webhookSecret))
	_, err = mac.Write([]byte(timestamp + "." + string(payload)))
	require.NoError(t, err)
	return service, payload, "t=" + timestamp + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

func TestHandleWebhook_LifecycleEvents(t *testing.T) {
	tests := []struct {
		name               string
		eventID            string
		eventType          string
		object             map[string]interface{}
		seedSubscriptionID string
		seedCustomerID     string
		wantSubscriptionID string
		wantStatus         string
		wantCanceledAt     bool
		wantNoOpReplay     bool
		wantError          bool
	}{
		{name: "SubscriptionCreated_NewSubscription", eventID: "evt_sub_created_123", eventType: "customer.subscription.created", object: map[string]interface{}{"id": "sub_new_123", "status": "active", "customer": "cus_456"}, wantSubscriptionID: "sub_new_123", wantStatus: "active"},
		{name: "SubscriptionCreated_MissingID", eventID: "evt_sub_missing_id", eventType: "customer.subscription.created", object: map[string]interface{}{"status": "active"}, wantError: true},
		{name: "InvoicePaid_RefreshesSubscription", eventID: "evt_invoice_paid_123", eventType: "invoice.paid", object: map[string]interface{}{"subscription": "sub_invoice", "customer": "cus_invoice", "customer_email": "invoice@example.com"}, seedSubscriptionID: "sub_invoice", seedCustomerID: "cus_invoice", wantSubscriptionID: "sub_invoice", wantStatus: "active"},
		{name: "SubscriptionUpdated_UpdatesStatus", eventID: "evt_sub_updated_123", eventType: "customer.subscription.updated", object: map[string]interface{}{"id": "sub_update", "status": "past_due", "customer": "cus_update"}, seedSubscriptionID: "sub_update", seedCustomerID: "cus_update", wantSubscriptionID: "sub_update", wantStatus: "past_due"},
		{name: "SubscriptionDeleted_CancelsSubscription", eventID: "evt_sub_deleted_123", eventType: "customer.subscription.deleted", object: map[string]interface{}{"id": "sub_delete", "status": "canceled", "customer": "cus_delete"}, seedSubscriptionID: "sub_delete", seedCustomerID: "cus_delete", wantSubscriptionID: "sub_delete", wantStatus: "canceled", wantCanceledAt: true},
		{name: "InvoicePaymentFailed_UpdatesStatus", eventID: "evt_invoice_failed_123", eventType: "invoice.payment_failed", object: map[string]interface{}{"subscription": "sub_failed", "customer": "cus_failed", "customer_email": "failed@example.com"}, seedSubscriptionID: "sub_failed", seedCustomerID: "cus_failed", wantSubscriptionID: "sub_failed", wantStatus: "past_due"},
		{name: "UnknownEventType_Succeeds", eventID: "evt_unknown_123", eventType: "product.updated", object: map[string]interface{}{"id": "prod_unsupported_123", "object": "product", "active": true, "name": "Unsupported product", "metadata": map[string]interface{}{}}, wantNoOpReplay: true},
		{name: "UnknownRefundRequiresRetry", eventID: "evt_refund_unknown", eventType: "charge.refunded", object: map[string]interface{}{"id": "ch_refunded", "payment_intent": "pi_unknown", "amount_refunded": 1000}, wantError: true},
	}
	// One isolated Postgres is reused; each row resets domain tables, and unique
	// event IDs keep the durable receipt assertions independent.
	db := setupTestDB(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetStripeTestData(t, db)
			if tt.seedSubscriptionID != "" {
				_, err := db.Exec(`INSERT INTO subscriptions (subscription_id, customer_id, status, created_at, updated_at) VALUES ($1, $2, 'active', NOW(), NOW())`, tt.seedSubscriptionID, tt.seedCustomerID)
				require.NoError(t, err)
			}
			event := map[string]interface{}{"id": tt.eventID, "type": tt.eventType, "data": map[string]interface{}{"object": tt.object}}
			service, payload, signature := newSignedStripeWebhook(t, db, event, "pk_test_default", "sk_test_default", "whsec_test")
			err := service.HandleWebhook(payload, signature)
			if tt.wantError {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			if tt.wantNoOpReplay {
				var status string
				var attempts int
				require.NoError(t, db.QueryRow(`SELECT status, attempts FROM stripe_webhook_events WHERE stripe_event_id = $1`, tt.eventID).Scan(&status, &attempts))
				assert.Equal(t, "processed", status)
				assert.Equal(t, 1, attempts)
				require.NoError(t, service.HandleWebhook(payload, signature))
				require.NoError(t, db.QueryRow(`SELECT status, attempts FROM stripe_webhook_events WHERE stripe_event_id = $1`, tt.eventID).Scan(&status, &attempts))
				assert.Equal(t, "processed", status)
				assert.Equal(t, 1, attempts, "duplicate unsupported events are acknowledged without reprocessing")
				objectID, ok := tt.object["id"].(string)
				require.True(t, ok, "unsupported event fixture needs an object ID")
				artifactQueries := []struct {
					table string
					query string
					id    string
				}{
					{table: "subscriptions", query: `SELECT COUNT(*) FROM subscriptions WHERE subscription_id = $1`, id: objectID},
					{table: "subscription_schedules", query: `SELECT COUNT(*) FROM subscription_schedules WHERE subscription_id = $1`, id: objectID},
					{table: "bundle_products", query: `SELECT COUNT(*) FROM bundle_products WHERE stripe_product_id = $1`, id: objectID},
					{table: "checkout_sessions", query: `SELECT COUNT(*) FROM checkout_sessions`}, // resetStripeTestData clears this table before each matrix row.
					{table: "credit_transactions", query: `SELECT COUNT(*) FROM credit_transactions WHERE stripe_event_id = $1`, id: tt.eventID},
					{table: "py1_test_economic_receipts", query: `SELECT COUNT(*) FROM py1_test_economic_receipts WHERE stripe_event_id = $1`, id: tt.eventID},
					{table: "py1_test_lifecycle_receipts", query: `SELECT COUNT(*) FROM py1_test_lifecycle_receipts WHERE stripe_event_id = $1`, id: tt.eventID},
				}
				for _, artifact := range artifactQueries {
					var count int
					var err error
					if artifact.id == "" {
						err = db.QueryRow(artifact.query).Scan(&count)
					} else {
						err = db.QueryRow(artifact.query, artifact.id).Scan(&count)
					}
					require.NoError(t, err, "count %s", artifact.table)
					assert.Zero(t, count, "unsupported event must not create %s artifacts", artifact.table)
				}
			}
			if tt.wantSubscriptionID == "" {
				return
			}
			var status string
			var canceledAt *time.Time
			query := `SELECT status, canceled_at FROM subscriptions WHERE subscription_id = $1`
			require.NoError(t, db.QueryRow(query, tt.wantSubscriptionID).Scan(&status, &canceledAt))
			assert.Equal(t, tt.wantStatus, status)
			if tt.wantCanceledAt {
				assert.NotNil(t, canceledAt)
			}
		})
	}
}

// ============================================================================
// Helper Function Tests
// ============================================================================

func TestParseStripeAmount_Float64(t *testing.T) {
	db := setupTestDB(t)

	service := NewStripeService(db)

	result := service.parseStripeAmount(float64(4900))
	if result != 4900 {
		t.Errorf("expected 4900, got %d", result)
	}
}

func TestParseStripeAmount_Int64(t *testing.T) {
	db := setupTestDB(t)

	service := NewStripeService(db)

	result := service.parseStripeAmount(int64(4900))
	if result != 4900 {
		t.Errorf("expected 4900, got %d", result)
	}
}

func TestParseStripeAmount_JSONNumber(t *testing.T) {
	db := setupTestDB(t)

	service := NewStripeService(db)

	result := service.parseStripeAmount(json.Number("4900"))
	if result != 4900 {
		t.Errorf("expected 4900, got %d", result)
	}
}

func TestParseStripeAmount_String(t *testing.T) {
	db := setupTestDB(t)

	service := NewStripeService(db)

	result := service.parseStripeAmount("4900")
	if result != 4900 {
		t.Errorf("expected 4900, got %d", result)
	}
}

func TestParseStripeAmount_InvalidType(t *testing.T) {
	db := setupTestDB(t)

	service := NewStripeService(db)

	result := service.parseStripeAmount(struct{}{})
	if result != 0 {
		t.Errorf("expected 0 for invalid type, got %d", result)
	}
}

func TestBillingIntervalDuration_Year(t *testing.T) {
	db := setupTestDB(t)

	service := NewStripeService(db)

	result := service.billingIntervalDuration(shared.BillingInterval_BILLING_INTERVAL_YEAR)
	expected := 365 * 24 * time.Hour
	if result != expected {
		t.Errorf("expected %v, got %v", expected, result)
	}
}

func TestBillingIntervalDuration_Month(t *testing.T) {
	db := setupTestDB(t)

	service := NewStripeService(db)

	result := service.billingIntervalDuration(shared.BillingInterval_BILLING_INTERVAL_MONTH)
	expected := 30 * 24 * time.Hour
	if result != expected {
		t.Errorf("expected %v, got %v", expected, result)
	}
}

func TestBillingIntervalDuration_Default(t *testing.T) {
	db := setupTestDB(t)

	service := NewStripeService(db)

	result := service.billingIntervalDuration(shared.BillingInterval_BILLING_INTERVAL_UNSPECIFIED)
	expected := 30 * 24 * time.Hour
	if result != expected {
		t.Errorf("expected default of %v, got %v", expected, result)
	}
}

func TestExtractAmount_FromAmountTotal(t *testing.T) {
	db := setupTestDB(t)

	service := NewStripeService(db)

	obj := map[string]interface{}{
		"amount_total": float64(4900),
	}

	result := service.extractAmount(obj, nil)
	if result != 4900 {
		t.Errorf("expected 4900, got %d", result)
	}
}

func TestExtractAmount_FallbackToSession(t *testing.T) {
	db := setupTestDB(t)

	service := NewStripeService(db)

	obj := map[string]interface{}{}
	session := &checkoutSessionRecord{
		AmountCents: struct {
			Int64 int64
			Valid bool
		}{Int64: 9900, Valid: true},
	}

	result := service.extractAmount(obj, session)
	if result != 9900 {
		t.Errorf("expected 9900, got %d", result)
	}
}

func TestMaskValue_ShortValue(t *testing.T) {
	result := maskValue("abc")
	if result != "abc" {
		t.Errorf("expected 'abc' for short value, got '%s'", result)
	}
}

func TestMaskValue_LongValue(t *testing.T) {
	result := maskValue("stripe-test-value-1234567890")
	if !strings.HasPrefix(result, "stri") || !strings.HasSuffix(result, "90") {
		t.Errorf("expected masked value, got '%s'", result)
	}
}

func TestMaskValue_EmptyValue(t *testing.T) {
	result := maskValue("")
	if result != "" {
		t.Errorf("expected empty string, got '%s'", result)
	}
}

// TestCreditTopup_NilBundle_ReturnsError verifies that credit topup returns an
// explicit error when the bundle product is not configured.
func TestCreditTopup_NilBundle_ReturnsError(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// Create an empty plan store (no bundle configured) - GetBundleProduct returns nil
	emptyStore := NewPlanStoreWithOptions(commerce.PlanStoreOptions{
		PlansPath:  "", // No file - empty store
		BundleKey:  "nonexistent",
		DisplayEnv: "production",
	})

	planService := NewPlanServiceWithPlanStore(emptyStore)
	service := NewStripeServiceWithSettings(db, planService, NewPaymentSettingsService(db))

	// Create a mock plan for credit topup
	plan := &commerce.PlanOption{
		StripePriceId: "price_test",
		AmountCents:   1000,
		Kind:          shared.PlanKind_PLAN_KIND_CREDITS_TOPUP,
	}

	err := service.handleCreditTopupContext(context.Background(), "test@example.com", 1000, plan, "evt_test", nil)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "bundle product not configured")
}

// TestHandleCustomerUpdated_EmailMigration verifies that customer email changes
// are properly propagated to all local tables.
func TestHandleCustomerUpdated_EmailMigration(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// setupTestDB applies the embedded operations and financial schemas. Keep
	// this migration assertion on the same production tables as the runtime.
	var err error

	oldEmail := "old@example.com"
	newEmail := "new@example.com"
	customerID := "cus_migrate_123"
	seedBusinessAccountCreditEmail(t, db, "acct-service-email", oldEmail)

	// Insert test data with old email
	_, err = db.Exec(`INSERT INTO users (email, stripe_customer_id) VALUES ($1, $2)`, oldEmail, customerID)
	require.NoError(t, err)

	_, err = db.Exec(`INSERT INTO subscriptions (subscription_id, customer_id, customer_email, status) VALUES ($1, $2, $3, $4)`,
		"sub_migrate_123", customerID, oldEmail, "active")
	require.NoError(t, err)

	_, err = db.Exec(`INSERT INTO checkout_sessions (session_id, customer_id, customer_email, status) VALUES ($1, $2, $3, $4)`,
		"cs_migrate_123", customerID, oldEmail, "complete")
	require.NoError(t, err)

	_, err = db.Exec(`INSERT INTO credit_wallets (customer_email, balance_credits) VALUES ($1, $2)`, oldEmail, 500)
	require.NoError(t, err)

	_, err = db.Exec(`INSERT INTO credit_transactions (customer_email, amount_credits, transaction_type) VALUES ($1, $2, $3)`,
		oldEmail, 500, "credit_topup")
	require.NoError(t, err)

	_, err = db.Exec(`INSERT INTO intro_coupon_usage (email, stripe_customer_id, coupon_id) VALUES ($1, $2, $3)`,
		oldEmail, customerID, "coupon_test")
	require.NoError(t, err)

	service := NewStripeService(db)

	// Simulate customer.updated webhook
	customerObj := map[string]interface{}{
		"id":    customerID,
		"email": newEmail,
		"previous_attributes": map[string]interface{}{
			"email": oldEmail,
		},
	}

	err = service.handleCustomerUpdated(customerObj)
	require.NoError(t, err)

	// Verify all tables were updated
	var email string

	// Check users table
	err = db.QueryRow(`SELECT email FROM users WHERE stripe_customer_id = $1`, customerID).Scan(&email)
	require.NoError(t, err)
	assert.Equal(t, newEmail, email, "users.email should be updated")

	// Check subscriptions table
	err = db.QueryRow(`SELECT customer_email FROM subscriptions WHERE customer_id = $1`, customerID).Scan(&email)
	require.NoError(t, err)
	assert.Equal(t, newEmail, email, "subscriptions.customer_email should be updated")

	// Check checkout_sessions table
	err = db.QueryRow(`SELECT customer_email FROM checkout_sessions WHERE customer_id = $1`, customerID).Scan(&email)
	require.NoError(t, err)
	assert.Equal(t, newEmail, email, "checkout_sessions.customer_email should be updated")

	assertBusinessAccountCreditEmail(t, db, "acct-service-email", newEmail)
	// Legacy email-keyed rows stay unchanged and do not grant authority.
	var count int
	err = db.QueryRow(`SELECT COUNT(*) FROM credit_wallets WHERE customer_email = $1 AND balance_credits = 500`, oldEmail).Scan(&count)
	require.NoError(t, err)
	assert.Equal(t, 1, count)

	// Check credit_transactions table
	err = db.QueryRow(`SELECT customer_email FROM credit_transactions WHERE amount_credits = 500`).Scan(&email)
	require.NoError(t, err)
	assert.Equal(t, oldEmail, email, "legacy transactions are not the current account ledger")

	// Check intro_coupon_usage table
	err = db.QueryRow(`SELECT email FROM intro_coupon_usage WHERE stripe_customer_id = $1`, customerID).Scan(&email)
	require.NoError(t, err)
	assert.Equal(t, newEmail, email, "intro_coupon_usage.email should be updated")
}

// TestCreditTopup_TransactionRecorded verifies that credit transactions are
// properly recorded for auditing.
func TestCreditTopup_TransactionRecorded(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// setupTestDB applies the embedded credit schema.
	var err error

	service := NewStripeService(db)

	metadata := map[string]interface{}{
		"livemode":   false,
		"price_id":   "price_test_123",
		"session_id": "cs_test_123",
	}

	err = service.creditWallet.AddCreditsForBusinessAccountContext(context.Background(), "acct-audit", "audit@example.com", 250, "credit_topup", "stripe", "evt_audit_123", metadata)
	require.NoError(t, err)

	// Verify transaction was recorded with all details
	var (
		customerEmail   string
		amountCredits   int64
		transactionType string
		stripeEventID   string
		metadataJSON    string
	)

	err = db.QueryRow(`
		SELECT customer_email, amount_credits, transaction_type, external_event_id, metadata::text
		FROM business_account_credit_transactions
		WHERE external_event_id = $1
	`, "evt_audit_123").Scan(&customerEmail, &amountCredits, &transactionType, &stripeEventID, &metadataJSON)
	require.NoError(t, err)

	assert.Equal(t, "audit@example.com", customerEmail)
	assert.Equal(t, int64(250), amountCredits)
	assert.Equal(t, "credit_topup", transactionType)
	assert.Equal(t, "evt_audit_123", stripeEventID)
	assert.Contains(t, metadataJSON, "price_test_123")
	assert.Contains(t, metadataJSON, "cs_test_123")
}

// TestHandleCustomerUpdated_NoOldEmail verifies that the handler works when
// previous_attributes doesn't include the old email.
func TestHandleCustomerUpdated_NoOldEmail(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// setupTestDB applies the embedded subscriptions schema.
	var err error

	oldEmail := "lookup@example.com"
	newEmail := "updated@example.com"
	customerID := "cus_lookup_update"

	// Insert subscription with old email
	_, err = db.Exec(`INSERT INTO subscriptions (subscription_id, customer_id, customer_email, status) VALUES ($1, $2, $3, $4)`,
		"sub_lookup_123", customerID, oldEmail, "active")
	require.NoError(t, err)

	service := NewStripeService(db)

	// Simulate customer.updated without previous_attributes
	customerObj := map[string]interface{}{
		"id":    customerID,
		"email": newEmail,
	}

	err = service.handleCustomerUpdated(customerObj)
	require.NoError(t, err)

	// Verify subscription was updated (old email was looked up from DB)
	var email string
	err = db.QueryRow(`SELECT customer_email FROM subscriptions WHERE customer_id = $1`, customerID).Scan(&email)
	require.NoError(t, err)
	assert.Equal(t, newEmail, email)
}

// TestHandleCustomerUpdated_SameEmail verifies that no-op when emails match.
func TestHandleCustomerUpdated_SameEmail(t *testing.T) {
	db := setupTestDB(t)

	// setupTestDB applies the embedded subscriptions schema.
	var err error

	email := "same@example.com"
	customerID := "cus_same_123"

	// Insert subscription
	_, err = db.Exec(`INSERT INTO subscriptions (subscription_id, customer_id, customer_email, status) VALUES ($1, $2, $3, $4)`,
		"sub_same_123", customerID, email, "active")
	require.NoError(t, err)

	service := NewStripeService(db)

	// Simulate customer.updated with same email
	customerObj := map[string]interface{}{
		"id":    customerID,
		"email": email,
		"previous_attributes": map[string]interface{}{
			"email": email,
		},
	}

	err = service.handleCustomerUpdated(customerObj)
	require.NoError(t, err) // Should be no-op, no error
}
