package main

import (
	"context"
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	entitlement "github.com/vrooli/vrooli/packages/entitlementclient-go"
	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	lpbsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	accounthttp "landing-page-business-suite-api/handlers/account"
	billinghttp "landing-page-business-suite-api/handlers/commerce"
)

// Optional bridge to disposable desktop browser tests. Never write signing
// keys, use existing directories or export anything from a real account.
var householdTestExport = flag.String("household-test-export", "", "new directory for the synthetic desktop purchase fixture")

// Checkout, callback, buyer export, restart with the network off and refund.
// The provider and signing key belong only to this isolated test.
func TestHouseholdPurchasePortableLicenseAndRefund(t *testing.T) {
	const buyer = "house@example.test"
	const origin = "https://shop.example.test"
	const success = origin + "/thank-you?type=household&app=image-tools&session_id={CHECKOUT_SESSION_ID}"
	const cancel = origin + "/checkout?price_id=price_family&household_app=image-tools&feature=batch&cancelled=1"
	ctx := t.Context()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/checkout/sessions" || r.FormValue("mode") != "payment" ||
			r.FormValue("success_url") != success || r.FormValue("cancel_url") != cancel ||
			r.FormValue("metadata[app_key]") != "image-tools" || r.FormValue("line_items[0][price]") != "price_family" {
			http.Error(w, "unexpected checkout", 400)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "cs_house", "url": "https://checkout.stripe.test/cs_house", "status": "open", "amount_total": 7900, "currency": "usd", "mode": "payment"})
	}))
	defer provider.Close()
	h := setupMonetizationHarness(t, provider)
	features := []string{"album-tools", "batch", "other-computers", "teach"}
	insertBundlePrice(t, h.db, 0, "price_family", "Household", "household", "one_time", "usd", 7900, false, "", 0, 0, "", 0, 0, 0, 10, "none", "household_license",
		map[string]any{"app_entitlements": map[string]any{"image-tools": map[string]any{"features": features}}})
	appendTestPlan(t, planFileFormat{
		StripePriceID: "price_archived", PlanName: "Retired", PlanTier: "household", BillingInterval: "one_time", Currency: "usd", AmountCents: 7900, Kind: "household_license",
		Metadata: map[string]any{"app_entitlements": map[string]any{"image-tools": map[string]any{"features": features}}},
	})
	_, err := h.stripeService.CreateCheckoutSession("price_archived", "/success", "/cancel", "")
	require.ErrorContains(t, err, "no longer offered")
	catalog, err := h.stripeService.planService.GetPricingOverview()
	require.NoError(t, err)
	require.Len(t, catalog.HouseholdLicenses, 1)
	require.Empty(t, catalog.SupporterContributions)
	require.Empty(t, catalog.CreditTopups)
	signer, err := consumeridentity.GenerateSigner("local-license", "https://issuer.test", time.Hour)
	require.NoError(t, err)
	keys := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: signer.KeyID, Key: &signer.Private.PublicKey})
	reader := accounthttp.NewCommerceReader(h.accountService,
		func(context.Context, string) (string, error) { return "home-account", nil },
		func(p entitlement.Payload) (string, error) { return entitlement.Sign(p, signer.KeyID, signer.Private) })
	router := mux.NewRouter()
	accounthttp.RegisterRoutes(router, reader, func(context.Context) string { return buyer }, func(next http.HandlerFunc) http.HandlerFunc { return next })
	billinghttp.RegisterConnectRoutes(router, billinghttp.ConnectDependencies{
		Payments: h.stripeService, PublicBaseURL: origin, ValidateEmail: ValidateEmail,
	}, nil, nil)
	website := httptest.NewServer(router)
	defer website.Close()
	client := lpbsconnect.NewAccountServiceClient(website.Client(), website.URL)
	request := connect.NewRequest(&lpbsv1.GetHouseholdLicenseRequest{AppKey: "image-tools"})
	export := func() *lpbsv1.GetHouseholdLicenseResponse {
		t.Helper()
		receipt, err := client.GetHouseholdLicense(ctx, request)
		require.NoError(t, err)
		require.Contains(t, receipt.Header().Get("Cache-Control"), "no-store")
		return receipt.Msg
	}
	payments := lpbsconnect.NewLandingPagePaymentsServiceClient(website.Client(), website.URL)
	start := func(destination string) (*connect.Response[lpbsv1.CreateCheckoutSessionResponse], error) {
		return payments.CreateCheckoutSession(ctx, connect.NewRequest(&lpbsv1.CreateCheckoutSessionRequest{
			PriceId: "price_family", SessionKind: lpbsv1.SessionKind_SESSION_KIND_HOUSEHOLD_LICENSE,
			SuccessUrl: destination, CancelUrl: cancel,
		}))
	}
	_, err = start("https://elsewhere.example.test/finish")
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	session, err := start(success)
	require.NoError(t, err)
	checkout := session.Msg.GetSession()
	require.Equal(t, success, checkout.GetSuccessUrl())
	require.Equal(t, cancel, checkout.GetCancelUrl())
	require.Equal(t, lpbsv1.SessionKind_SESSION_KIND_HOUSEHOLD_LICENSE, checkout.SessionKind)
	pay := func(event, status string, amount int, currency string) error {
		t.Helper()
		body, err := json.Marshal(map[string]any{"id": event, "type": "checkout.session.completed", "livemode": false, "data": map[string]any{"object": map[string]any{
			"id": "cs_house", "object": "checkout.session", "mode": "payment", "payment_status": status,
			"payment_intent": "pi_house", "amount_total": amount, "currency": currency, "customer_details": map[string]any{"email": "House@Example.test"},
		}}})
		require.NoError(t, err)
		return h.stripeService.HandleWebhook(body, h.signWebhookPayload(body))
	}
	require.NoError(t, pay("evt_unpaid", "unpaid", 7900, "usd"))
	require.Error(t, pay("evt_short", "paid", 700, "usd"))
	require.Error(t, pay("evt_currency", "paid", 7900, "gbp"))
	_, err = client.GetHouseholdLicense(ctx, request)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	require.NoError(t, pay("evt_paid", "paid", 7900, "usd"))
	require.NoError(t, pay("evt_paid", "paid", 7900, "usd"))
	require.NoError(t, pay("evt_repeated", "paid", 7900, "usd"))
	_, err = reader.GetHouseholdLicenseContext(ctx, "other@example.test", "image-tools")
	require.Error(t, err)
	_, err = reader.GetHouseholdLicenseContext(ctx, buyer, "web-console")
	require.Error(t, err)
	summary, err := client.GetEntitlements(ctx, connect.NewRequest(&lpbsv1.GetEntitlementsRequest{}))
	require.NoError(t, err)
	require.Len(t, summary.Msg.HouseholdLicenses, 1)
	require.Equal(t, "image-tools", summary.Msg.HouseholdLicenses[0].AppKey)
	require.Empty(t, summary.Msg.AppAccess)
	active := export()
	require.Equal(t, "active", active.Status)
	require.WithinDuration(t, time.Now().AddDate(1, 0, 0), active.UpdatesThrough.AsTime(), time.Minute)
	binding := entitlement.LeaseBinding{Resource: "image-tools", Audience: "vrooli.desktop.household", Scopes: []string{"household-license"}}
	// The copied token is sufficient. No account credential travels with it.
	otherComputer := t.TempDir()
	store, err := entitlement.NewFileLeaseStore(otherComputer)
	require.NoError(t, err)
	require.NoError(t, store.Save("household", entitlement.LeaseRecord{Lease: active.SignedLease}))
	reopened, err := entitlement.NewFileLeaseStore(otherComputer)
	require.NoError(t, err)
	saved, err := reopened.Load("household")
	require.NoError(t, err)
	claims, err := entitlement.VerifyFor(saved.Lease, keys, time.Now().AddDate(3, 0, 0), binding)
	require.NoError(t, err)
	require.Len(t, claims.AppEntitlements, 1)
	require.Equal(t, features, claims.AppEntitlements[0].Features)
	require.Equal(t, active.UpdatesThrough.Seconds, claims.AppEntitlements[0].Limits[0].Value)
	require.NotContains(t, claims.UserIdentity, buyer)
	require.Empty(t, claims.Supporter)
	require.Nil(t, claims.Subscription)
	require.Nil(t, claims.Credits)

	refund := func(id string, full bool) {
		t.Helper()
		amount := 500
		if full {
			amount = 7900
		}
		h.fireWebhook(t, map[string]any{"id": id, "type": "charge.refunded", "livemode": false, "data": map[string]any{"object": map[string]any{
			"id": "ch_house", "object": "charge", "payment_intent": "pi_house", "refunded": full, "amount": 7900, "amount_refunded": amount,
		}}})
	}
	refund("evt_partial", false)
	require.Equal(t, "active", export().Status)
	refund("evt_refund", true)
	refund("evt_refund", true)
	require.NoError(t, pay("evt_late", "paid", 7900, "usd"))
	// Even a provider retry returning the original session cannot replace a refund.
	_, err = start(success)
	require.NoError(t, err)
	refunded := export()
	require.Equal(t, "refunded", refunded.Status)
	blocked, err := entitlement.VerifyFor(refunded.SignedLease, keys, time.Now(), binding)
	require.NoError(t, err)
	require.Equal(t, claims.UserIdentity, blocked.UserIdentity)
	require.Equal(t, "refunded", blocked.Status)
	require.Empty(t, blocked.AppEntitlements[0].Features)
	var subscriptions, credits int
	require.NoError(t, h.db.QueryRow("SELECT COUNT(*) FROM subscriptions WHERE customer_email=$1", buyer).Scan(&subscriptions))
	require.NoError(t, h.db.QueryRow("SELECT COUNT(*) FROM business_account_credit_transactions WHERE customer_email=$1", buyer).Scan(&credits))
	require.Zero(t, subscriptions)
	require.Zero(t, credits)
	if dir := *householdTestExport; dir != "" {
		public, err := keys.JWKS()
		require.NoError(t, err)
		require.NoError(t, os.Mkdir(dir, 0700))
		catalog.Bundle.Environment = "test"
		catalogReply, err := proto.Marshal(&lpbsv1.GetPricingResponse{Pricing: catalog})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "catalog"), catalogReply, 0600))
		for name, response := range map[string]proto.Message{
			"pricing":  &lpbsv1.GetPricingResponse{Pricing: catalog},
			"checkout": session.Msg,
			"license":  active,
			"account":  summary.Msg,
		} {
			body, err := protojson.Marshal(response)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(dir, name), body, 0600))
		}
		require.NoError(t, os.WriteFile(filepath.Join(dir, "jwks"), public, 0600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "purchase"), []byte(active.SignedLease), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "refund"), []byte(refunded.SignedLease), 0600))
	}
}
