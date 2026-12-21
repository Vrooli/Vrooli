package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"landing-page-business-suite-api/internal/businessaccount"
	"landing-page-business-suite-api/internal/commerce"
)

// TestCoupon_PaymentTimeEligibilityRecheck verifies that an intro coupon is
// rechecked when Stripe reports the first subscription invoice as paid.
func TestCoupon_PaymentTimeEligibilityRecheck(t *testing.T) {
	testIntroCouponPayment(t, "ineligible@example.com", true, "ineligible_at_payment")
}

func TestCoupon_EligibleUser_NoAnomalyLogged(t *testing.T) {
	testIntroCouponPayment(t, "eligible@example.com", false, "")
}

func testIntroCouponPayment(t *testing.T, email string, usedIntro bool, wantAnomaly string) {
	t.Helper()
	db := setupTestDB(t)
	resetStripeTestData(t, db)
	productID := upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_test", "production", 100, 0.001, "credits")
	insertBundlePrice(t, db, productID, "price_intro_invoice", "Pro Plan", "pro", "month", "usd", 2900, false, "", 0, 0, "", 100, 0, 1, 10, "none", sessionTypeSubscription, map[string]interface{}{})
	accountID := introCheckoutPersonalAccount(t, db, email)
	const (
		customer     = "cus_intro_invoice"
		subscription = "sub_intro_invoice"
		coupon       = "coupon_intro_pro"
		secret       = "whsec_test"
	)
	_, err := db.ExecContext(t.Context(), `
		UPDATE users SET has_used_intro=$2 WHERE email=$1
	`, email, usedIntro)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `
		INSERT INTO subscriptions (subscription_id,customer_id,customer_email,business_account_id,status,plan_tier,price_id,bundle_key)
		VALUES ($1,$2,$3,$4,'past_due','pro','price_intro_invoice','business_suite')
	`, subscription, customer, email, accountID)
	require.NoError(t, err)

	var reads atomic.Int32
	metadataSynced := make(chan struct{}, 1)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case http.MethodGet + " /v1/subscriptions/" + subscription:
			reads.Add(1)
			_, _ = fmt.Fprintf(w, `{"id":%q,"customer":%q,"customer_email":%q,"status":"active","metadata":{"business_account_id":%q,"bundle_key":"business_suite"},"items":{"data":[{"price":{"id":"price_intro_invoice"}}]}}`, subscription, customer, email, accountID)
		case http.MethodPost + " /v1/customers/" + customer:
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse customer metadata: %v", err)
				http.Error(w, "invalid fixture form", http.StatusBadRequest)
				return
			}
			assert.Equal(t, "true", r.Form.Get("metadata[has_used_intro]"))
			assert.Equal(t, coupon, r.Form.Get("metadata[intro_coupon_id]"))
			_, _ = fmt.Fprintf(w, `{"id":%q}`, customer)
			select {
			case metadataSynced <- struct{}{}:
			default:
				t.Error("duplicate customer metadata request")
			}
		default:
			t.Errorf("unexpected provider request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(provider.Close)

	cfg := DefaultStripeTestConfig().WithKeys("pk_test", "sk_test", secret).WithIntroCoupon(true, map[string]string{"pro": coupon})
	service := ConfigureStripeService(t, db, cfg, provider)
	eligible, err := service.checkIntroEligibility(t.Context(), email)
	require.NoError(t, err)
	require.Equal(t, !usedIntro, eligible)

	event := map[string]interface{}{
		"id": "evt_invoice_intro_check", "type": "invoice.paid",
		"data": map[string]interface{}{"object": map[string]interface{}{
			"subscription": subscription, "customer": customer, "customer_email": email,
			"billing_reason": "subscription_create",
			"discount":       map[string]interface{}{"coupon": map[string]string{"id": coupon}},
			"lines": map[string]interface{}{"data": []interface{}{
				map[string]interface{}{"price": map[string]string{"id": "price_intro_invoice"}},
			}},
		}},
	}
	payload, err := json.Marshal(event)
	require.NoError(t, err)
	require.NoError(t, service.HandleWebhook(payload, createTestSignature(string(payload), secret)))
	require.EqualValues(t, 1, reads.Load(), "account-bound invoice must refresh the provider subscription")
	select {
	case <-metadataSynced:
	case <-time.After(3 * time.Second):
		t.Fatal("intro coupon redemption did not reach the synthetic Stripe customer")
	}

	var status, boundAccount string
	require.NoError(t, db.QueryRowContext(t.Context(), `
		SELECT status,business_account_id FROM subscriptions WHERE subscription_id=$1
	`, subscription).Scan(&status, &boundAccount))
	require.Equal(t, "active", status)
	require.Equal(t, accountID, boundAccount)

	var uses int
	require.NoError(t, db.QueryRowContext(t.Context(), `
		SELECT COUNT(*) FROM intro_coupon_usage
		WHERE email=$1 AND stripe_customer_id=$2 AND coupon_id=$3 AND subscription_id=$4 AND plan_tier='pro'
	`, email, customer, coupon, subscription).Scan(&uses))
	require.Equal(t, 1, uses, "both payments record coupon usage")
	eligible, err = service.checkIntroEligibility(t.Context(), email)
	require.NoError(t, err)
	require.False(t, eligible)

	var anomalyCount int
	var anomalyType string
	require.NoError(t, db.QueryRowContext(t.Context(), `
		SELECT COUNT(*), COALESCE(MAX(anomaly_type),'') FROM payment_anomaly_log
		WHERE email=$1 AND subject_kind='intro_coupon'
	`, email).Scan(&anomalyCount, &anomalyType))
	if wantAnomaly == "" {
		require.Zero(t, anomalyCount, "eligible users should have no payment anomaly")
		return
	}
	require.Equal(t, 1, anomalyCount, "ineligible users should have one payment anomaly")
	require.Equal(t, wantAnomaly, anomalyType)
}

func introCheckoutPersonalAccount(t *testing.T, db *sql.DB, email string) string {
	t.Helper()
	auth := newUserAuthServiceForTest(db, nil)
	require.NotNil(t, auth)
	user, err := auth.GetOrCreateUser(t.Context(), email)
	require.NoError(t, err)
	account, err := businessaccount.NewSQLRepository(db).ResolveForUser(t.Context(), user.ID, email, "")
	require.NoError(t, err)
	return account.ID
}

// TestCoupon_EmailMigration_IntroFlagCarriesOver verifies that the has_used_intro
// flag is properly carried over when a customer changes their email.
func TestCoupon_EmailMigration_IntroFlagCarriesOver(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// Create tables
	_, err := db.Exec(`
		DROP TABLE IF EXISTS intro_coupon_usage CASCADE;
		DROP TABLE IF EXISTS credit_transactions CASCADE;
		DROP TABLE IF EXISTS credit_wallets CASCADE;
		DROP TABLE IF EXISTS subscriptions CASCADE;
		DROP TABLE IF EXISTS users CASCADE;
 
		CREATE TABLE users (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			email VARCHAR(255) UNIQUE NOT NULL,
			stripe_customer_id VARCHAR(255),
			has_used_intro BOOLEAN DEFAULT FALSE,
			created_at TIMESTAMP DEFAULT NOW(),
			updated_at TIMESTAMP DEFAULT NOW()
		);
		CREATE TABLE subscriptions (
			source VARCHAR(100) NOT NULL DEFAULT 'stripe',
			id SERIAL PRIMARY KEY,
			subscription_id VARCHAR(255) UNIQUE NOT NULL,
			customer_id VARCHAR(255),
			customer_email VARCHAR(255),
			status VARCHAR(50) NOT NULL,
			created_at TIMESTAMP DEFAULT NOW(),
			updated_at TIMESTAMP DEFAULT NOW()
		);
		CREATE TABLE credit_wallets (
			id SERIAL PRIMARY KEY,
			customer_email VARCHAR(255) UNIQUE NOT NULL,
			balance_credits BIGINT DEFAULT 0,
			updated_at TIMESTAMP DEFAULT NOW()
		);
		CREATE TABLE credit_transactions (
			id SERIAL PRIMARY KEY,
			customer_email VARCHAR(255) NOT NULL,
			amount_credits BIGINT NOT NULL,
			transaction_type VARCHAR(50) NOT NULL,
			stripe_event_id VARCHAR(255) UNIQUE,
			metadata JSONB DEFAULT '{}'::jsonb,
			created_at TIMESTAMP DEFAULT NOW()
		);
		CREATE TABLE intro_coupon_usage (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			email VARCHAR(255) NOT NULL,
			stripe_customer_id VARCHAR(255),
			coupon_id VARCHAR(255) NOT NULL,
			created_at TIMESTAMP DEFAULT NOW()
		);
	`)
	require.NoError(t, err)

	oldEmail := "old-intro@example.com"
	newEmail := "new-intro@example.com"
	customerID := "cus_migrate_intro"

	// Create user with old email who has used intro
	_, err = db.Exec(`INSERT INTO users (email, stripe_customer_id, has_used_intro) VALUES ($1, $2, TRUE)`, oldEmail, customerID)
	require.NoError(t, err)

	// Create user with new email who has NOT used intro
	_, err = db.Exec(`INSERT INTO users (email, has_used_intro) VALUES ($1, FALSE)`, newEmail)
	require.NoError(t, err)

	service := NewStripeService(db)

	// Migrate email
	err = commerce.NewAccountLinkService(service.db).MigrateCustomerEmail(context.Background(), oldEmail, newEmail, customerID)
	require.NoError(t, err)

	// Verify the new email now has has_used_intro = TRUE (carried over from old)
	var hasUsedIntro bool
	err = db.QueryRow(`SELECT has_used_intro FROM users WHERE email = $1`, newEmail).Scan(&hasUsedIntro)
	require.NoError(t, err)
	assert.True(t, hasUsedIntro, "has_used_intro should be TRUE after migration (OR'd with old email's value)")
}

// TestCoupon_EmailMigration_BothUsedIntro verifies that the flag stays true
// when both emails have used intro.
func TestCoupon_EmailMigration_BothUsedIntro(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// Create tables
	_, err := db.Exec(`
		DROP TABLE IF EXISTS intro_coupon_usage CASCADE;
		DROP TABLE IF EXISTS credit_transactions CASCADE;
		DROP TABLE IF EXISTS credit_wallets CASCADE;
		DROP TABLE IF EXISTS subscriptions CASCADE;
		DROP TABLE IF EXISTS users CASCADE;
 
		CREATE TABLE users (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			email VARCHAR(255) UNIQUE NOT NULL,
			stripe_customer_id VARCHAR(255),
			has_used_intro BOOLEAN DEFAULT FALSE,
			created_at TIMESTAMP DEFAULT NOW(),
			updated_at TIMESTAMP DEFAULT NOW()
		);
		CREATE TABLE subscriptions (
			source VARCHAR(100) NOT NULL DEFAULT 'stripe',
			id SERIAL PRIMARY KEY,
			subscription_id VARCHAR(255) UNIQUE NOT NULL,
			customer_id VARCHAR(255),
			customer_email VARCHAR(255),
			status VARCHAR(50) NOT NULL,
			created_at TIMESTAMP DEFAULT NOW(),
			updated_at TIMESTAMP DEFAULT NOW()
		);
		CREATE TABLE credit_wallets (
			id SERIAL PRIMARY KEY,
			customer_email VARCHAR(255) UNIQUE NOT NULL,
			balance_credits BIGINT DEFAULT 0,
			updated_at TIMESTAMP DEFAULT NOW()
		);
		CREATE TABLE credit_transactions (
			id SERIAL PRIMARY KEY,
			customer_email VARCHAR(255) NOT NULL,
			amount_credits BIGINT NOT NULL,
			transaction_type VARCHAR(50) NOT NULL,
			stripe_event_id VARCHAR(255) UNIQUE,
			metadata JSONB DEFAULT '{}'::jsonb,
			created_at TIMESTAMP DEFAULT NOW()
		);
		CREATE TABLE intro_coupon_usage (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			email VARCHAR(255) NOT NULL,
			stripe_customer_id VARCHAR(255),
			coupon_id VARCHAR(255) NOT NULL,
			created_at TIMESTAMP DEFAULT NOW()
		);
	`)
	require.NoError(t, err)

	oldEmail := "old-both@example.com"
	newEmail := "new-both@example.com"
	customerID := "cus_both_intro"

	// Both users have used intro
	_, err = db.Exec(`INSERT INTO users (email, stripe_customer_id, has_used_intro) VALUES ($1, $2, TRUE)`, oldEmail, customerID)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO users (email, has_used_intro) VALUES ($1, TRUE)`, newEmail)
	require.NoError(t, err)

	service := NewStripeService(db)

	err = commerce.NewAccountLinkService(service.db).MigrateCustomerEmail(context.Background(), oldEmail, newEmail, customerID)
	require.NoError(t, err)

	var hasUsedIntro bool
	err = db.QueryRow(`SELECT has_used_intro FROM users WHERE email = $1`, newEmail).Scan(&hasUsedIntro)
	require.NoError(t, err)
	assert.True(t, hasUsedIntro, "has_used_intro should remain TRUE")
}

func TestCancelSubscription_StripeFailure_NoLocalUpdate(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// Set up bundle product for ConfigureStripeService
	upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_test", "production", 100, 0.001, "credits")

	// Create tables
	_, err := db.Exec(`
		DROP TABLE IF EXISTS subscriptions CASCADE;
		CREATE TABLE subscriptions (
			source VARCHAR(100) NOT NULL DEFAULT 'stripe',
			id SERIAL PRIMARY KEY,
			subscription_id VARCHAR(255) UNIQUE NOT NULL,
			customer_id VARCHAR(255),
			customer_email VARCHAR(255),
			status VARCHAR(50) NOT NULL,
			canceled_at TIMESTAMP,
			created_at TIMESTAMP DEFAULT NOW(),
			updated_at TIMESTAMP DEFAULT NOW()
		);
	`)
	require.NoError(t, err)

	// Insert an active subscription
	_, err = db.Exec(`INSERT INTO subscriptions (subscription_id, customer_email, status) VALUES ($1, $2, $3)`,
		"sub_fail_cancel", "fail@example.com", "active")
	require.NoError(t, err)

	// Create a mock Stripe server that returns an error
	mockStripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, `{"error": {"message": "Stripe service unavailable"}}`)
	}))
	defer mockStripe.Close()

	service := ConfigureStripeService(t, db, DefaultStripeTestConfig(), mockStripe)

	// Attempt to cancel - should fail
	_, err = service.CancelSubscription("fail@example.com")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to cancel subscription with Stripe")

	// Verify DB was NOT updated (status should still be active)
	var status string
	var canceledAt *time.Time
	err = db.QueryRow(`SELECT status, canceled_at FROM subscriptions WHERE subscription_id = $1`, "sub_fail_cancel").Scan(&status, &canceledAt)
	require.NoError(t, err)
	assert.Equal(t, "active", status, "status should still be active after Stripe failure")
	assert.Nil(t, canceledAt, "canceled_at should still be NULL after Stripe failure")
}

func TestCancelSubscriptionRequiresSingleStripePlan(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// Set up bundle product for ConfigureStripeService
	upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_test", "production", 100, 0.001, "credits")

	// Create tables
	_, err := db.Exec(`
		DROP TABLE IF EXISTS subscriptions CASCADE;
		CREATE TABLE subscriptions (
			source VARCHAR(100) NOT NULL DEFAULT 'stripe',
			id SERIAL PRIMARY KEY,
			subscription_id VARCHAR(255) UNIQUE NOT NULL,
			customer_id VARCHAR(255),
			customer_email VARCHAR(255),
			status VARCHAR(50) NOT NULL,
			canceled_at TIMESTAMP,
			created_at TIMESTAMP DEFAULT NOW(),
			updated_at TIMESTAMP DEFAULT NOW()
		);
	`)
	require.NoError(t, err)

	// Insert an active subscription
	_, err = db.Exec(`INSERT INTO subscriptions (subscription_id, customer_email, status) VALUES ($1, $2, $3)`,
		"sub_success_cancel", "success@example.com", "active")
	require.NoError(t, err)

	_, err = db.Exec(`INSERT INTO subscriptions(subscription_id,customer_email,status,source,created_at)
 VALUES ('store','success@example.com','active','apple',NOW()+INTERVAL '1 hour'),
 ('only-store','store@example.com','active','google',NOW()),
 ('first','mixed@example.com','active','stripe',NOW()),
 ('second','mixed@example.com','trialing','stripe',NOW())`)
	require.NoError(t, err)
	var calls atomic.Int32
	mockStripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "/v1/subscriptions/sub_success_cancel", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"sub_success_cancel","status":"active","cancel_at_period_end":true}`)
	}))
	defer mockStripe.Close()

	service := ConfigureStripeService(t, db, DefaultStripeTestConfig(), mockStripe)

	for _, email := range []string{"store@example.com", "mixed@example.com"} {
		_, err := service.CancelSubscription(email)
		require.Error(t, err)
	}
	require.Zero(t, calls.Load())
	// Cancel subscription
	result, err := service.CancelSubscription("success@example.com")
	require.NoError(t, err)
	assert.NotNil(t, result)

	require.Equal(t, int32(1), calls.Load())
	// Scheduling cancellation must preserve access through the paid period.

	var status string
	var canceledAt *time.Time
	err = db.QueryRow(`SELECT status, canceled_at FROM subscriptions WHERE subscription_id = $1`, "sub_success_cancel").Scan(&status, &canceledAt)
	require.NoError(t, err)
	assert.Equal(t, "active", status, "status should remain active until the period ends")
	assert.Nil(t, canceledAt, "canceled_at should remain unset until terminal cancellation")
}

// TestWebhookTimestampValidation_OldTimestamp verifies that old timestamps are rejected.
func TestWebhookTimestampValidation_OldTimestamp(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// Set up bundle product for ConfigureStripeService
	upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_test", "production", 100, 0.001, "credits")

	cfg := DefaultStripeTestConfig().WithKeys("pk_test", "sk_test", "whsec_test")
	service := ConfigureStripeService(t, db, cfg, nil)

	payload := []byte(`{"type":"test.event","data":{}}`)

	// Create signature with old timestamp (10 minutes ago)
	oldTimestamp := fmt.Sprintf("%d", time.Now().Add(-10*time.Minute).Unix())
	signedPayload := oldTimestamp + "." + string(payload)
	mac := hmac.New(sha256.New, []byte("whsec_test"))
	mac.Write([]byte(signedPayload))
	signature := hex.EncodeToString(mac.Sum(nil))
	signatureHeader := "t=" + oldTimestamp + ",v1=" + signature

	// Should fail timestamp validation
	valid := service.VerifyWebhookSignature(payload, signatureHeader)
	assert.False(t, valid, "old timestamp should be rejected")
}

// TestWebhookTimestampValidation_CurrentTimestamp verifies that current timestamps pass.
func TestWebhookTimestampValidation_CurrentTimestamp(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// Set up bundle product for ConfigureStripeService
	upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_test", "production", 100, 0.001, "credits")

	cfg := DefaultStripeTestConfig().WithKeys("pk_test", "sk_test", "whsec_test")
	service := ConfigureStripeService(t, db, cfg, nil)

	payload := []byte(`{"type":"test.event","data":{}}`)

	// Create signature with current timestamp
	currentTimestamp := fmt.Sprintf("%d", time.Now().Unix())
	signedPayload := currentTimestamp + "." + string(payload)
	mac := hmac.New(sha256.New, []byte("whsec_test"))
	mac.Write([]byte(signedPayload))
	signature := hex.EncodeToString(mac.Sum(nil))
	signatureHeader := "t=" + currentTimestamp + ",v1=" + signature

	// Should pass timestamp validation
	valid := service.VerifyWebhookSignature(payload, signatureHeader)
	assert.True(t, valid, "current timestamp should be accepted")
}

// TestWebhookTimestampValidation_FutureTimestamp verifies that future timestamps are rejected.
func TestWebhookTimestampValidation_FutureTimestamp(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// Set up bundle product for ConfigureStripeService
	upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_test", "production", 100, 0.001, "credits")

	cfg := DefaultStripeTestConfig().WithKeys("pk_test", "sk_test", "whsec_test")
	service := ConfigureStripeService(t, db, cfg, nil)

	payload := []byte(`{"type":"test.event","data":{}}`)

	// Create signature with future timestamp (10 minutes from now)
	futureTimestamp := fmt.Sprintf("%d", time.Now().Add(10*time.Minute).Unix())
	signedPayload := futureTimestamp + "." + string(payload)
	mac := hmac.New(sha256.New, []byte("whsec_test"))
	mac.Write([]byte(signedPayload))
	signature := hex.EncodeToString(mac.Sum(nil))
	signatureHeader := "t=" + futureTimestamp + ",v1=" + signature

	// Should fail timestamp validation
	valid := service.VerifyWebhookSignature(payload, signatureHeader)
	assert.False(t, valid, "future timestamp should be rejected")
}

// TestLogIntroAnomaly_RecordsCorrectly verifies that anomalies are forwarded
// through PaymentAnomalyService into payment_anomaly_log.
func TestLogIntroAnomaly_RecordsCorrectly(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	if _, err := db.Exec(`DELETE FROM payment_anomaly_log`); err != nil {
		t.Fatalf("reset payment_anomaly_log: %v", err)
	}

	service := NewStripeService(db)
	service.SetPaymentAnomaly(newPaymentAnomalyServiceForTest(context.Background(), db, context.Background()))

	// Log an anomaly
	details := map[string]interface{}{
		"subscription_id": "sub_test_123",
		"reason":          "test_reason",
	}
	service.logIntroAnomaly("anomaly@example.com", "cus_anomaly_123", "coupon_test", "test_anomaly_type", details)

	// Verify it was recorded under the unified pipeline.
	var email, customerID, subjectID, anomalyType, detailsJSON string
	err := db.QueryRow(`
		SELECT email, customer_id, subject_id, anomaly_type, details::text
		FROM payment_anomaly_log
		WHERE email = $1 AND subject_kind = 'intro_coupon'
	`, "anomaly@example.com").Scan(&email, &customerID, &subjectID, &anomalyType, &detailsJSON)
	require.NoError(t, err)
	assert.Equal(t, "anomaly@example.com", email)
	assert.Equal(t, "cus_anomaly_123", customerID)
	assert.Equal(t, "coupon_test", subjectID)
	assert.Equal(t, "test_anomaly_type", anomalyType)
	assert.Contains(t, detailsJSON, "sub_test_123")
}
