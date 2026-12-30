package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setupAccountlessHarness mirrors setupMonetizationHarness but catalogs a
// zero-credit suite plan ("Solo"-class): exactly the shape a stranger buys with
// no account.
func setupAccountlessHarness(t *testing.T, stripeServer *httptest.Server) *monetizationTestHarness {
	t.Helper()
	db := setupTestDB(t)
	t.Cleanup(func() { db.Close() })
	resetStripeTestData(t, db)

	productID := upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_acctless", "production", 1000000, 0.001, "credits")
	insertBundlePrice(t, db, productID, "price_solo_acctless", "Solo Plan", "solo", "month", "usd", 2900,
		false, "", 0, 0, "", 0, 0, 1, 10, "none", sessionTypeSubscription, map[string]interface{}{})

	webhookSecret := "whsec_e2e_test"
	cfg := DefaultStripeTestConfig().WithKeys("pk_test", "sk_test", webhookSecret)
	service := ConfigureStripeService(t, db, cfg, stripeServer)
	accountSvc := NewAccountService(db, service.planService)
	downloadSvc := NewDownloadService(db)
	authorizer := NewDownloadAuthorizer(downloadSvc, accountSvc, "business_suite")

	return &monetizationTestHarness{db: db, stripeService: service, accountService: accountSvc, authorizer: authorizer, webhookSecret: webhookSecret}
}

// A bundle ("Solo"-class) subscription grants no included credits, so a
// stranger buys it with no account at all: Stripe collects the email during
// checkout, and the storefront records the subscription against that email.
// This test proves the "first dollar" claim path in one deterministic run:
//
//	account-less bundle checkout (email only)
//	  → checkout.session.completed webhook (no business_account_id)
//	  → the buyer later signs in with the same email and the entitlement appears.
//
// Nothing here is signed in during purchase, and no business account is seeded;
// the only identity is the email the buyer will use to sign in.
func TestE2E_AccountlessBundleCheckout_ClaimedOnSignInByEmail(t *testing.T) {
	const buyerEmail = "stranger@example.com"

	stripeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/checkout/sessions":
			fmt.Fprint(w, `{
				"id":"cs_acctless_claim",
				"url":"https://checkout.stripe.test/cs_acctless_claim",
				"status":"open",
				"customer_email":"stranger@example.com",
				"customer":"cus_acctless_claim",
				"subscription":"sub_acctless_claim",
				"amount_total":2900,
				"mode":"subscription",
				"currency":"usd"
			}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/customers/cus_acctless_claim":
			fmt.Fprint(w, `{"id":"cus_acctless_claim"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer stripeServer.Close()

	h := setupAccountlessHarness(t, stripeServer)
	h.seedGatedAsset(t, "web-console", "windows")

	// Step 1: account-less checkout — no business account, email only.
	session, err := h.stripeService.CreateCheckoutSession("price_solo_acctless", "/success", "/cancel", buyerEmail)
	require.NoError(t, err, "a zero-credit bundle plan must be purchaseable with no account")
	require.NotNil(t, session)
	require.Equal(t, "cs_acctless_claim", session.GetSessionId())

	// Step 2: before Stripe confirms, the paid feature is denied.
	_, err = h.authorizer.Authorize(testRequestContext, "web-console", "windows", buyerEmail)
	require.Error(t, err, "entitlement must not exist before payment")

	// Step 3: Stripe reports the completed subscription (no account on the event).
	h.fireWebhook(t, map[string]interface{}{
		"id":   "evt_acctless_claim",
		"type": "checkout.session.completed",
		"data": map[string]interface{}{
			"object": map[string]interface{}{
				"id":             "cs_acctless_claim",
				"customer_email": buyerEmail,
				"customer":       "cus_acctless_claim",
				"subscription":   "sub_acctless_claim",
				"amount_total":   2900,
			},
		},
	})

	// Step 4: the subscription is recorded and active against the email.
	var status string
	require.NoError(t, h.db.QueryRow(`SELECT status FROM subscriptions WHERE subscription_id = $1`, "sub_acctless_claim").Scan(&status))
	assert.Equal(t, "active", status)

	// Step 5: the buyer signs in with that email and the entitlement is present —
	// the paid feature is now authorized for them.
	asset, err := h.authorizer.Authorize(testRequestContext, "web-console", "windows", buyerEmail)
	require.NoError(t, err, "the account-less buyer must be entitled once they sign in with the checkout email")
	assert.Equal(t, "windows", asset.Platform)
}
