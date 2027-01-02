package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"landing-page-business-suite-api/internal/commerce"
)

// ============================================================================
// Account Linking Tests
// ============================================================================

func accountLinks(service *StripeService) *commerce.AccountLinkService {
	return commerce.NewAccountLinkService(service.db)
}

type accountLinkTestTable string

const (
	accountLinkUsers              accountLinkTestTable = "users"
	accountLinkSubscriptions      accountLinkTestTable = "subscriptions"
	accountLinkCreditWallets      accountLinkTestTable = "credit_wallets"
	accountLinkCreditTransactions accountLinkTestTable = "credit_transactions"
	accountLinkIntroCouponUsage   accountLinkTestTable = "intro_coupon_usage"
)

// These minimal schema shapes are shared across the identity tests below. Keep
// each table optional so a test only grants its handler the persistence surface
// that the claim needs.
var accountLinkTestDDL = map[accountLinkTestTable]string{
	accountLinkUsers: `DROP TABLE IF EXISTS users CASCADE;
CREATE TABLE users (
	id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
	email VARCHAR(255) UNIQUE NOT NULL,
	stripe_customer_id VARCHAR(255),
	has_used_intro BOOLEAN DEFAULT FALSE,
	email_verified BOOLEAN DEFAULT FALSE,
	created_at TIMESTAMP DEFAULT NOW(),
	updated_at TIMESTAMP DEFAULT NOW(),
	last_login_at TIMESTAMP
)`,
	accountLinkSubscriptions: `DROP TABLE IF EXISTS subscriptions CASCADE;
CREATE TABLE subscriptions (
			source VARCHAR(100) NOT NULL DEFAULT 'stripe',
	id SERIAL PRIMARY KEY,
	subscription_id VARCHAR(255) UNIQUE NOT NULL,
	customer_id VARCHAR(255),
	customer_email VARCHAR(255),
	status VARCHAR(50) NOT NULL,
	plan_tier VARCHAR(50),
	price_id VARCHAR(255),
	bundle_key VARCHAR(100),
	canceled_at TIMESTAMP,
	billing_cycle_start INTEGER,
	created_at TIMESTAMP DEFAULT NOW(),
	updated_at TIMESTAMP DEFAULT NOW()
)`,
	accountLinkCreditWallets: `DROP TABLE IF EXISTS credit_wallets CASCADE;
CREATE TABLE credit_wallets (
	id SERIAL PRIMARY KEY,
	customer_email VARCHAR(255) UNIQUE NOT NULL,
	balance_credits BIGINT DEFAULT 0,
	updated_at TIMESTAMP DEFAULT NOW()
)`,
	accountLinkCreditTransactions: `DROP TABLE IF EXISTS credit_transactions CASCADE;
CREATE TABLE credit_transactions (
	id SERIAL PRIMARY KEY,
	customer_email VARCHAR(255) NOT NULL,
	amount_credits BIGINT NOT NULL,
	transaction_type VARCHAR(50) NOT NULL,
	stripe_event_id VARCHAR(255) UNIQUE,
	metadata JSONB DEFAULT '{}'::jsonb,
	created_at TIMESTAMP DEFAULT NOW()
)`,
	accountLinkIntroCouponUsage: `DROP TABLE IF EXISTS intro_coupon_usage CASCADE;
CREATE TABLE intro_coupon_usage (
	id SERIAL PRIMARY KEY,
	email VARCHAR(255) NOT NULL,
	stripe_customer_id VARCHAR(255),
	coupon_id VARCHAR(255),
	plan_tier VARCHAR(50),
	subscription_id VARCHAR(255),
	used_at TIMESTAMP DEFAULT NOW()
)`,
}

func setupAccountLinkTestTables(t *testing.T, db *sql.DB, tables ...accountLinkTestTable) error {
	t.Helper()
	for _, table := range tables {
		ddl, ok := accountLinkTestDDL[table]
		if !ok {
			return fmt.Errorf("unknown identity fixture table %q", table)
		}
		if _, err := db.Exec(ddl); err != nil {
			return fmt.Errorf("create identity fixture table %q: %w", table, err)
		}
	}
	return nil
}

// TestLinkUserToStripeCustomer preserves creation, replacement, normalization, and
// required-input behavior through the account-link owner.
func TestLinkUserToStripeCustomer(t *testing.T) {
	for _, tc := range []struct {
		name, email, customerID, priorCustomerID, wantEmail, wantCustomerID string
		wantError                                                           bool
	}{
		{name: "new user", email: "newuser@example.com", customerID: "cus_new_123", wantEmail: "newuser@example.com", wantCustomerID: "cus_new_123"},
		{name: "replace customer ID", email: "existing@example.com", customerID: "cus_new_456", priorCustomerID: "cus_old_123", wantEmail: "existing@example.com", wantCustomerID: "cus_new_456"},
		{name: "normalize email", email: "UPPERCASE@EXAMPLE.COM", customerID: "cus_upper_123", wantEmail: "uppercase@example.com", wantCustomerID: "cus_upper_123"},
		{name: "empty email", email: "", customerID: "cus_123", wantError: true},
		{name: "empty customer", email: "test@example.com", wantError: true},
		{name: "both empty", wantError: true},
		{name: "whitespace", email: "  ", customerID: "   ", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var db *sql.DB
			if !tc.wantError {
				db = setupTestDB(t)
				resetStripeTestData(t, db)
				require.NoError(t, setupAccountLinkTestTables(t, db, accountLinkUsers))
				if tc.priorCustomerID != "" {
					_, err := db.Exec(`INSERT INTO users (email, stripe_customer_id) VALUES ($1, $2)`, tc.email, tc.priorCustomerID)
					require.NoError(t, err)
				}
			} else {
				db = setupTestDB(t)
			}
			err := accountLinks(NewStripeService(db)).LinkUserToStripeCustomer(tc.email, tc.customerID)
			if tc.wantError {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "email and customer ID are required")
				return
			}
			require.NoError(t, err)
			var email, customerID string
			err = db.QueryRow(`SELECT email, stripe_customer_id FROM users WHERE stripe_customer_id = $1`, tc.wantCustomerID).Scan(&email, &customerID)
			require.NoError(t, err)
			assert.Equal(t, tc.wantEmail, email)
			assert.Equal(t, tc.wantCustomerID, customerID)
		})
	}
}

// TestAccountLink_CheckoutCompleted_LinksAccount verifies that checkout completion
// links the user account.
func TestAccountLink_CheckoutCompleted_LinksAccount(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// Create required tables
	err := setupAccountLinkTestTables(t, db, accountLinkUsers, accountLinkSubscriptions, accountLinkIntroCouponUsage)
	require.NoError(t, err)
	_, err = db.Exec(`
DROP TABLE IF EXISTS checkout_sessions CASCADE;

		CREATE TABLE checkout_sessions (
            business_account_id VARCHAR(255),
			id SERIAL PRIMARY KEY,
			session_id VARCHAR(255) UNIQUE NOT NULL,
			customer_email VARCHAR(255),
			customer_id VARCHAR(255),
			price_id VARCHAR(255),
			subscription_id VARCHAR(255),
			status VARCHAR(50) NOT NULL,
			session_type VARCHAR(50) DEFAULT 'subscription',
			amount_cents INTEGER,
			schedule_id VARCHAR(255),
			metadata JSONB DEFAULT '{}'::jsonb,
			visitor_id VARCHAR(255),
			attribution_session_id VARCHAR(255),
			variant_slug VARCHAR(100),
			landing_path VARCHAR(512),
			device_class VARCHAR(16),
			utm_source VARCHAR(128),
			utm_medium VARCHAR(128),
			utm_campaign VARCHAR(128),
            utm_content VARCHAR(67),
			referrer_kind VARCHAR(16),
			country_code CHAR(2),
			completed_at TIMESTAMP,
			created_at TIMESTAMP DEFAULT NOW(),
			updated_at TIMESTAMP DEFAULT NOW()
		);
	`)
	require.NoError(t, err)

	productID := upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_link", "production", 1000000, 0.001, "credits")
	insertBundlePrice(t, db, productID, "price_link_test", "Link Plan", "pro", "month", "usd", 4900, false, "", 0, 0, "", 1000000, 0, 1, 10, "none", sessionTypeSubscription, map[string]interface{}{})

	// Pre-create checkout session
	_, err = db.Exec(`
		INSERT INTO checkout_sessions (session_id, customer_email, price_id, status, session_type)
		VALUES ($1, $2, $3, $4, $5)
	`, "cs_link_test", "checkout@example.com", "price_link_test", "open", sessionTypeSubscription)
	require.NoError(t, err)

	cfg := DefaultStripeTestConfig()
	service := ConfigureStripeService(t, db, cfg, nil)

	// Simulate checkout.session.completed webhook
	event := map[string]interface{}{
		"id":   "evt_checkout_link_123",
		"type": "checkout.session.completed",
		"data": map[string]interface{}{
			"object": map[string]interface{}{
				"id":             "cs_link_test",
				"customer_email": "checkout@example.com",
				"customer":       "cus_checkout_123",
				"subscription":   "sub_link_123",
				"amount_total":   4900,
			},
		},
	}

	payload, _ := json.Marshal(event)
	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	signedPayload := timestamp + "." + string(payload)
	mac := hmac.New(sha256.New, []byte(cfg.WebhookSecret))
	mac.Write([]byte(signedPayload))
	signature := hex.EncodeToString(mac.Sum(nil))
	signatureHeader := "t=" + timestamp + ",v1=" + signature

	err = service.HandleWebhook(payload, signatureHeader)
	require.NoError(t, err)

	// Verify user was linked
	var customerID sql.NullString
	err = db.QueryRow(`SELECT stripe_customer_id FROM users WHERE email = $1`, "checkout@example.com").Scan(&customerID)
	require.NoError(t, err)
	assert.True(t, customerID.Valid)
	assert.Equal(t, "cus_checkout_123", customerID.String)
}

// TestAccountLink_CreditsTopup_LinksAccount verifies that credit topup links
// the user account.
func TestAccountLink_CreditsTopup_LinksAccount(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// Create required tables
	err := setupAccountLinkTestTables(t, db, accountLinkUsers, accountLinkCreditWallets, accountLinkCreditTransactions)
	require.NoError(t, err)
	_, err = db.Exec(`
DROP TABLE IF EXISTS checkout_sessions CASCADE;

		CREATE TABLE checkout_sessions (
			id SERIAL PRIMARY KEY,
			session_id VARCHAR(255) UNIQUE NOT NULL,
			customer_email VARCHAR(255),
			customer_id VARCHAR(255),
			price_id VARCHAR(255),
			subscription_id VARCHAR(255),
			status VARCHAR(50) NOT NULL,
			session_type VARCHAR(50) DEFAULT 'subscription',
			amount_cents INTEGER,
			schedule_id VARCHAR(255),
			metadata JSONB DEFAULT '{}'::jsonb,
			visitor_id VARCHAR(255),
			attribution_session_id VARCHAR(255),
			variant_slug VARCHAR(100),
			landing_path VARCHAR(512),
			device_class VARCHAR(16),
			utm_source VARCHAR(128),
			utm_medium VARCHAR(128),
			utm_campaign VARCHAR(128),
            utm_content VARCHAR(67),
			referrer_kind VARCHAR(16),
			country_code CHAR(2),
			business_account_id VARCHAR(255),
			completed_at TIMESTAMP,
			created_at TIMESTAMP DEFAULT NOW(),
			updated_at TIMESTAMP DEFAULT NOW()
		);
		CREATE UNIQUE INDEX IF NOT EXISTS idx_credit_transactions_stripe_event_id
		ON credit_transactions(stripe_event_id) WHERE stripe_event_id IS NOT NULL
	`)
	require.NoError(t, err)

	productID := upsertTestBundleProduct(t, db, "credits_bundle", "Credits", "prod_credits_link", "production", 100, 1, "credits")
	insertBundlePrice(t, db, productID, "price_credits_link", "Credits Pack", "credits", "one_time", "usd", 1000, false, "", 0, 0, "", 0, 100, 1, 0, "none", sessionTypeCreditsTopup, map[string]interface{}{})

	// Pre-create checkout session
	_, err = db.Exec(`
		INSERT INTO checkout_sessions (session_id, customer_email, price_id, status, session_type, amount_cents, business_account_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, "cs_credits_link", "credits@example.com", "price_credits_link", "open", sessionTypeCreditsTopup, 1000, "acct-credits-link")
	require.NoError(t, err)
	seedBusinessAccountCreditEmail(t, db, "acct-credits-link", "credits@example.com")

	cfg := DefaultStripeTestConfig()
	service := ConfigureStripeService(t, db, cfg, nil)

	// Simulate checkout.session.completed webhook for credits
	event := map[string]interface{}{
		"id":       "evt_credits_link_123",
		"type":     "checkout.session.completed",
		"livemode": false,
		"data": map[string]interface{}{
			"object": map[string]interface{}{
				"id":             "cs_credits_link",
				"customer_email": "credits@example.com",
				"customer":       "cus_credits_link",
				"amount_total":   1000,
				"currency":       "usd",
				"payment_status": "paid",
			},
		},
	}

	payload, _ := json.Marshal(event)
	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	signedPayload := timestamp + "." + string(payload)
	mac := hmac.New(sha256.New, []byte(cfg.WebhookSecret))
	mac.Write([]byte(signedPayload))
	signature := hex.EncodeToString(mac.Sum(nil))
	signatureHeader := "t=" + timestamp + ",v1=" + signature

	err = service.HandleWebhook(payload, signatureHeader)
	require.NoError(t, err)

	// Verify user was linked
	var customerID sql.NullString
	err = db.QueryRow(`SELECT stripe_customer_id FROM users WHERE email = $1`, "credits@example.com").Scan(&customerID)
	require.NoError(t, err)
	assert.True(t, customerID.Valid)
	assert.Equal(t, "cus_credits_link", customerID.String)

	// Verify one test-mode funding lot was attributed to the selected account.
	var balance int64
	err = db.QueryRow(`SELECT COALESCE(SUM(granted), 0) FROM credit_funding_lots WHERE business_account_id = $1 AND provider_ref = $2 AND livemode = FALSE AND settlement_state = 'settled'`, "acct-credits-link", "evt_credits_link_123").Scan(&balance)
	require.NoError(t, err)
	assert.Equal(t, int64(1000), balance)
	var legacyCount int
	err = db.QueryRow(`SELECT COUNT(*) FROM credit_wallets WHERE customer_email = $1`, "credits@example.com").Scan(&legacyCount)
	require.NoError(t, err)
	assert.Zero(t, legacyCount, "top-up must not create an email-keyed legacy wallet")
}

// ============================================================================
// Customer Lookup Tests
// ============================================================================

// TestLookupCustomerID retains normalized-email, direct-ID, missing, and latest
// eligible-subscription lookup claims through one seeded owner fixture.
func TestLookupCustomerID(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)
	require.NoError(t, setupAccountLinkTestTables(t, db, accountLinkSubscriptions))

	for _, row := range []struct{ subscription, customer, email, status string }{
		{"sub_lookup_email", "cus_lookup_email", "lookup@example.com", "active"},
		{"sub_lookup_cus", "cus_direct_lookup", "direct@example.com", "active"},
		{"sub_old", "cus_old", "multisubscription@example.com", "canceled"},
		{"sub_new", "cus_new", "multisubscription@example.com", "active"},
	} {
		_, err := db.Exec(`INSERT INTO subscriptions (subscription_id, customer_id, customer_email, status, updated_at) VALUES ($1, $2, $3, $4, $5)`, row.subscription, row.customer, row.email, row.status, time.Now().Add(map[bool]time.Duration{true: -24 * time.Hour, false: 0}[row.subscription == "sub_old"]))
		require.NoError(t, err)
	}

	lookup := accountLinks(NewStripeService(db))
	for _, tc := range []struct{ query, want string }{
		{"lookup@example.com", "cus_lookup_email"},
		{"LOOKUP@EXAMPLE.COM", "cus_lookup_email"},
		{"cus_direct_lookup", "cus_direct_lookup"},
		{"multisubscription@example.com", "cus_new"},
		{"notfound@example.com", ""},
		{"cus_nonexistent", ""},
		{"", ""},
	} {
		t.Run(tc.query, func(t *testing.T) { assert.Equal(t, tc.want, lookup.LookupCustomerID(tc.query)) })
	}
}

// ============================================================================
// Email Migration Tests
// ============================================================================

// TestCustomerUpdated_EmailMigration_AllTables verifies that email changes are
// propagated to all relevant tables.
func TestCustomerUpdated_EmailMigration_AllTables(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// Create all required tables
	err := setupAccountLinkTestTables(t, db, accountLinkUsers, accountLinkSubscriptions, accountLinkCreditWallets, accountLinkCreditTransactions, accountLinkIntroCouponUsage)
	require.NoError(t, err)

	oldEmail := "oldemail@example.com"
	newEmail := "newemail@example.com"
	customerID := "cus_migrate_all"
	staleSubscriptionEmail := "older_subscription_email@example.com"
	seedBusinessAccountCreditEmail(t, db, "acct-migrate-all", oldEmail)

	// Insert data in all tables with old email
	_, err = db.Exec(`INSERT INTO users (email, stripe_customer_id) VALUES ($1, $2)`, oldEmail, customerID)
	require.NoError(t, err)

	_, err = db.Exec(`INSERT INTO subscriptions (subscription_id, customer_id, customer_email, status) VALUES ($1, $2, $3, $4)`,
		"sub_migrate_all", customerID, staleSubscriptionEmail, "active")
	require.NoError(t, err)

	_, err = db.Exec(`INSERT INTO credit_wallets (customer_email, balance_credits) VALUES ($1, $2)`, oldEmail, 1000)
	require.NoError(t, err)

	_, err = db.Exec(`INSERT INTO credit_transactions (customer_email, amount_credits, transaction_type) VALUES ($1, $2, $3)`,
		oldEmail, 1000, "credit_topup")
	require.NoError(t, err)

	_, err = db.Exec(`INSERT INTO intro_coupon_usage (email, stripe_customer_id, coupon_id) VALUES ($1, $2, $3)`,
		oldEmail, customerID, "coupon_migrate")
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
	assert.Equal(t, newEmail, email)

	// Check subscriptions table
	err = db.QueryRow(`SELECT customer_email FROM subscriptions WHERE customer_id = $1`, customerID).Scan(&email)
	require.NoError(t, err)
	assert.Equal(t, newEmail, email)

	// Current business-account wallet and transaction projections follow the
	// identity change; the retired email-keyed wallet remains untouched.
	assertBusinessAccountCreditEmail(t, db, "acct-migrate-all", newEmail)
	var count int
	err = db.QueryRow(`SELECT COUNT(*) FROM credit_wallets WHERE customer_email = $1 AND balance_credits = 1000`, oldEmail).Scan(&count)
	require.NoError(t, err)
	assert.Equal(t, 1, count, "legacy wallet rows are not migrated or treated as authority")

	// Check credit_transactions table
	err = db.QueryRow(`SELECT customer_email FROM credit_transactions WHERE amount_credits = 1000`).Scan(&email)
	require.NoError(t, err)
	assert.Equal(t, oldEmail, email, "legacy transactions are not the current account ledger")

	// Check intro_coupon_usage table
	err = db.QueryRow(`SELECT email FROM intro_coupon_usage WHERE stripe_customer_id = $1`, customerID).Scan(&email)
	require.NoError(t, err)
	assert.Equal(t, newEmail, email)
}

// TestCustomerUpdated_EmailMigration_NoPreviousAttributes verifies behavior
// when previous_attributes is not provided in the webhook.
func TestCustomerUpdated_EmailMigration_NoPreviousAttributes(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// Create subscriptions table
	err := setupAccountLinkTestTables(t, db, accountLinkSubscriptions)
	require.NoError(t, err)

	oldEmail := "lookup_old@example.com"
	newEmail := "lookup_new@example.com"
	customerID := "cus_lookup_migrate"

	// Insert subscription with old email
	_, err = db.Exec(`INSERT INTO subscriptions (subscription_id, customer_id, customer_email, status) VALUES ($1, $2, $3, $4)`,
		"sub_lookup_migrate", customerID, oldEmail, "active")
	require.NoError(t, err)

	service := NewStripeService(db)

	// Simulate customer.updated webhook without previous_attributes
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

// TestCustomerUpdated_SameEmail_NoOp verifies that no changes are made when
// old and new emails are the same.
func TestCustomerUpdated_SameEmail_NoOp(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// Create subscriptions table
	err := setupAccountLinkTestTables(t, db, accountLinkSubscriptions)
	require.NoError(t, err)

	email := "same@example.com"
	customerID := "cus_same_email"

	// Insert subscription
	originalTime := time.Now().UTC().Add(-1 * time.Hour)
	_, err = db.Exec(`INSERT INTO subscriptions (subscription_id, customer_id, customer_email, status, updated_at) VALUES ($1, $2, $3, $4, $5)`,
		"sub_same_email", customerID, email, "active", originalTime)
	require.NoError(t, err)

	service := NewStripeService(db)

	// Simulate customer.updated webhook with same email
	customerObj := map[string]interface{}{
		"id":    customerID,
		"email": email,
		"previous_attributes": map[string]interface{}{
			"email": email,
		},
	}

	err = service.handleCustomerUpdated(customerObj)
	require.NoError(t, err)

	// Verify no changes were made (updated_at should be unchanged)
	var updatedAt time.Time
	err = db.QueryRow(`SELECT updated_at FROM subscriptions WHERE customer_id = $1`, customerID).Scan(&updatedAt)
	require.NoError(t, err)
	// The timestamps should be within a second of each other (no update happened)
	// Compare in UTC to avoid timezone issues
	assert.WithinDuration(t, originalTime, updatedAt.UTC(), 2*time.Second)
}

// TestCustomerUpdated_MissingEmail_NoOp verifies no crash when email is missing.
func TestCustomerUpdated_MissingEmail_NoOp(t *testing.T) {
	db := setupTestDB(t)

	service := NewStripeService(db)

	// Simulate customer.updated webhook without email
	customerObj := map[string]interface{}{
		"id": "cus_no_email",
	}

	err := service.handleCustomerUpdated(customerObj)
	require.NoError(t, err) // Should be a no-op, not an error
}

// ============================================================================
// Repository Layer Tests
// ============================================================================

// TestStripeRepository_LinkUserToStripeCustomer verifies the repository method.
func TestStripeRepository_LinkUserToStripeCustomer(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// Create users table
	err := setupAccountLinkTestTables(t, db, accountLinkUsers)
	require.NoError(t, err)

	repo := commerce.NewStripeRepository(db)

	// Test new user
	err = repo.LinkUserToStripeCustomer("repo@example.com", "cus_repo_123")
	require.NoError(t, err)

	var customerID string
	err = db.QueryRow(`SELECT stripe_customer_id FROM users WHERE email = $1`, "repo@example.com").Scan(&customerID)
	require.NoError(t, err)
	assert.Equal(t, "cus_repo_123", customerID)

	// Test update existing user
	err = repo.LinkUserToStripeCustomer("repo@example.com", "cus_repo_456")
	require.NoError(t, err)

	err = db.QueryRow(`SELECT stripe_customer_id FROM users WHERE email = $1`, "repo@example.com").Scan(&customerID)
	require.NoError(t, err)
	assert.Equal(t, "cus_repo_456", customerID)
}

// TestStripeRepository_MigrateCustomerEmail verifies the repository migration method.
func TestStripeRepository_MigrateCustomerEmail(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// Create all required tables
	err := setupAccountLinkTestTables(t, db, accountLinkUsers, accountLinkSubscriptions, accountLinkCreditWallets, accountLinkCreditTransactions, accountLinkIntroCouponUsage)
	require.NoError(t, err)

	oldEmail := "repo_old@example.com"
	newEmail := "repo_new@example.com"
	customerID := "cus_repo_migrate"
	staleSubscriptionEmail := "repo_stale_subscription@example.com"
	seedBusinessAccountCreditEmail(t, db, "acct-repo-migrate", oldEmail)

	// Insert test data
	_, err = db.Exec(`INSERT INTO users (email, stripe_customer_id) VALUES ($1, $2)`, oldEmail, customerID)
	require.NoError(t, err)

	_, err = db.Exec(`INSERT INTO subscriptions (subscription_id, customer_id, customer_email, status) VALUES ($1, $2, $3, $4)`,
		"sub_repo", customerID, staleSubscriptionEmail, "active")
	require.NoError(t, err)

	_, err = db.Exec(`INSERT INTO credit_wallets (customer_email, balance_credits) VALUES ($1, $2)`, oldEmail, 500)
	require.NoError(t, err)

	repo := commerce.NewStripeRepository(db)

	err = repo.MigrateCustomerEmail(context.Background(), oldEmail, newEmail, customerID)
	require.NoError(t, err)

	// Verify all tables were updated
	var email string
	err = db.QueryRow(`SELECT email FROM users WHERE stripe_customer_id = $1`, customerID).Scan(&email)
	require.NoError(t, err)
	assert.Equal(t, newEmail, email)

	err = db.QueryRow(`SELECT customer_email FROM subscriptions WHERE customer_id = $1`, customerID).Scan(&email)
	require.NoError(t, err)
	assert.Equal(t, newEmail, email)
	assert.Equal(t, customerID, repo.LookupCustomerID(newEmail), "the migrated email remains a supported subscription lookup identity")

	assertBusinessAccountCreditEmail(t, db, "acct-repo-migrate", newEmail)
	var count int
	err = db.QueryRow(`SELECT COUNT(*) FROM credit_wallets WHERE customer_email = $1`, oldEmail).Scan(&count)
	require.NoError(t, err)
	assert.Equal(t, 1, count, "legacy wallet remains outside the account-scoped ledger")
}

// TestStripeRepository_LookupCustomerID verifies the repository lookup method.
func TestStripeRepository_LookupCustomerID(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)

	// Create subscriptions table
	err := setupAccountLinkTestTables(t, db, accountLinkSubscriptions)
	require.NoError(t, err)

	// Insert subscription
	_, err = db.Exec(`INSERT INTO subscriptions (subscription_id, customer_id, customer_email, status) VALUES ($1, $2, $3, $4)`,
		"sub_repo_lookup", "cus_repo_lookup", "repo_lookup@example.com", "active")
	require.NoError(t, err)

	repo := commerce.NewStripeRepository(db)

	// Lookup by email
	customerID := repo.LookupCustomerID("repo_lookup@example.com")
	assert.Equal(t, "cus_repo_lookup", customerID)

	// Lookup by customer ID
	customerID = repo.LookupCustomerID("cus_repo_lookup")
	assert.Equal(t, "cus_repo_lookup", customerID)

	// Case insensitive lookup
	customerID = repo.LookupCustomerID("REPO_LOOKUP@EXAMPLE.COM")
	assert.Equal(t, "cus_repo_lookup", customerID)

	// Not found
	customerID = repo.LookupCustomerID("notfound@example.com")
	assert.Equal(t, "", customerID)

	// Empty input
	customerID = repo.LookupCustomerID("")
	assert.Equal(t, "", customerID)
}
