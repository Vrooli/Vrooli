package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	"landing-page-business-suite-api/internal/commerce"
)

// This test drives LPBS checkout, subscription persistence, webhook, and
// entitlement code through a loopback provider. It exercises a simulated $10
// monthly Audio-only offer and a fixed fake-provider proration amount without
// contacting Stripe or changing a configured/live billing account.
func TestAudioOnlyOfferLocalProviderLifecycle(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)
	setupCheckoutAtomicitySchema(t, db)
	productID := upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_local_lifecycle", "production", 1000000, 0.001, "credits")
	insertBundlePrice(t, db, productID, "price_AudioMonthly", "Audio Tools", "pro", "month", "usd", 1000, false, "", 0, 0, "", 0, 0, 1, 10, "none", sessionTypeSubscription, map[string]interface{}{
		"app_entitlements": map[string]interface{}{"audio-tools": map[string]interface{}{"features": []interface{}{"transcribe"}, "limits": map[string]interface{}{"ai_credits": int64(100)}}},
	})
	insertBundlePrice(t, db, productID, "price_BundleMonthly", "Business Suite", "pro", "month", "usd", 2900, false, "", 0, 0, "", 0, 0, 2, 20, "none", sessionTypeSubscription, map[string]interface{}{
		"app_entitlements": map[string]interface{}{
			"audio-tools": map[string]interface{}{"features": []interface{}{"transcribe", "enhanced_export"}, "limits": map[string]interface{}{"ai_credits": int64(200)}},
			"web-console": map[string]interface{}{"features": []interface{}{"agents"}},
		},
	})
	const accountID, email, secret = "acct_audio_lifecycle", "audio-lifecycle@example.invalid", "whsec_audio_lifecycle"
	seedBusinessAccountCreditEmail(t, db, accountID, email)

	var checkoutCount, updateCount, cancelCount int
	var prorationAmount int64
	currentPrice := "price_AudioMonthly"
	var providerStatus atomic.Value
	providerStatus.Store("active")
	var providerUnavailable atomic.Bool
	var subscriptionReads atomic.Int64
	var providerCanceledAt atomic.Int64
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/checkout/sessions":
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse checkout form: %v", err)
				http.Error(w, "bad form", 400)
				return
			}
			checkoutCount++
			if r.Form.Get("line_items[0][price]") != "price_AudioMonthly" || r.Form.Get("mode") != "subscription" || r.Form.Get("subscription_data[metadata][business_account_id]") != accountID {
				t.Errorf("checkout did not use the configured Audio-only account-scoped subscription: %v", r.Form)
				http.Error(w, "unexpected checkout", 400)
				return
			}
			_, _ = fmt.Fprint(w, `{"id":"cs_audio_local","url":"http://checkout.invalid/session","status":"open","subscription":"sub_audio_local","customer":"cus_audio_local","customer_email":"audio-lifecycle@example.invalid","amount_total":1000}`)
		case "POST /v1/subscriptions/sub_audio_local":
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse subscription form: %v", err)
				http.Error(w, "bad form", 400)
				return
			}
			if r.Form.Get("items[0][price]") != "" {
				updateCount++
				if r.Form.Get("items[0][id]") != "si_audio_local" || r.Form.Get("items[0][price]") != "price_BundleMonthly" || r.Form.Get("proration_behavior") != "always_invoice" {
					t.Errorf("upgrade omitted provider proration behavior: %v", r.Form)
					http.Error(w, "unexpected upgrade", 400)
					return
				}
				// Fixed simulated invoice amount reported by the loopback provider.
				prorationAmount = 1700
				currentPrice = "price_BundleMonthly"
				_, _ = fmt.Fprintf(w, `{"id":"sub_audio_local","status":"active","latest_invoice":{"id":"in_proration_local","amount_due":%d,"currency":"usd"}}`, prorationAmount)
				return
			}
			if r.Form.Get("cancel_at_period_end") == "true" {
				cancelCount++
			}
			_, _ = fmt.Fprint(w, `{"id":"sub_audio_local","status":"active","cancel_at_period_end":true}`)
		case "GET /v1/subscriptions/sub_audio_local":
			subscriptionReads.Add(1)
			if providerUnavailable.Load() {
				http.Error(w, "isolated subscription authority unavailable", http.StatusServiceUnavailable)
				return
			}
			_, _ = fmt.Fprintf(w, `{"id":"sub_audio_local","customer":"cus_atomicity","customer_email":"audio-lifecycle@example.invalid","status":%q,"canceled_at":%d,"metadata":{"business_account_id":"acct_audio_lifecycle","bundle_key":"business_suite","plan_tier":"pro"},"items":{"data":[{"id":"si_audio_local","price":{"id":%q}}]}}`, providerStatus.Load().(string), providerCanceledAt.Load(), currentPrice)
		case "GET /v1/customers/search":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"cus_atomicity","email":"audio-lifecycle@example.invalid"}]}`)
		default:
			t.Errorf("unexpected local provider request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	service := ConfigureStripeService(t, db, DefaultStripeTestConfig().WithKeys("pk_test_local", "sk_test_local", secret).WithMockServer(provider), provider)

	created, err := service.CreateCheckoutSessionForBusinessAccount("price_AudioMonthly", "/success", "/cancel", email, accountID)
	require.NoError(t, err)
	require.Equal(t, "cs_audio_local", created.SessionId)
	payload, signature := buildCheckoutCompletedWebhook(t, secret, "evt_audio_checkout_local", "cs_audio_local", "sub_audio_local", email, 1000)
	require.NoError(t, service.HandleWebhook(payload, signature))
	accounts := commerce.NewService(db, globalTestPlanStore, commerce.Runtime{})
	accounts.SetCacheTTL(0)
	leaseKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	const leaseKeyID = "at7-renewal-fixture"
	leaseKeys := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: leaseKeyID, Key: &leaseKey.PublicKey})
	assertBundleLease := func(allowed bool) {
		t.Helper()
		got, err := accounts.GetEntitlementsForBusinessAccountContext(t.Context(), email, accountID)
		require.NoError(t, err)
		claims := got.LeaseClaims(email)
		claims.BusinessAccountID = accountID
		token, err := entitlementclient.Sign(claims, leaseKeyID, leaseKey)
		require.NoError(t, err)
		lease, err := entitlementclient.VerifyFor(token, leaseKeys, time.Now(), entitlementclient.LeaseBinding{BusinessAccountID: accountID})
		require.NoError(t, err)
		decision := monetization.StatusDecision(lease, "/pricing")
		require.Equal(t, allowed, monetization.FeatureDecisionForApp(lease, "audio-tools", "enhanced_export", 0, decision).Allowed)
		require.Equal(t, allowed, monetization.FeatureDecisionForApp(lease, "web-console", "agents", 0, decision).Allowed)
	}
	assertAudioGrant := func(wantStatus string, allowBundle bool, wantFeatures ...string) {
		t.Helper()
		got, getErr := accounts.GetEntitlementsForBusinessAccountContext(context.Background(), email, accountID)
		require.NoError(t, getErr)
		var audio []string
		var audioStatus string
		audioPresent := false
		var web []string
		for _, grant := range got.AppEntitlements {
			if grant.AppKey == "audio-tools" {
				audioPresent = true
				audio = grant.Features
				audioStatus = grant.Status
			}
			if grant.AppKey == "web-console" {
				web = grant.Features
			}
			if !allowBundle {
				require.NotEqual(t, "web-console", grant.AppKey, "Audio-only lifecycle must not grant Web Console")
			}
		}
		if len(wantFeatures) == 0 {
			require.False(t, audioPresent, "cancellation must remove the Audio Tools entitlement")
			require.Equal(t, wantStatus, got.Status)
		} else {
			require.True(t, audioPresent, "expected Audio Tools entitlement")
			require.ElementsMatch(t, wantFeatures, audio)
			require.Equal(t, wantStatus, audioStatus)
		}
		if allowBundle {
			require.ElementsMatch(t, []string{"agents"}, web, "bundle upgrade should add the separately declared Web Console grant")
		} else {
			require.Empty(t, web)
		}
	}
	assertAudioGrant("active", false, "transcribe")

	// Use the owner operation with the loopback HTTP client. The response comes
	// from the fake provider and exposes its proration invoice amount; the signed
	// invoice webhook below remains the durable billing projection.
	t.Setenv("LPBS_ENVIRONMENT", "development")
	t.Setenv("VROOLI_ENVIRONMENT", "")
	t.Setenv("STRIPE_MODE", "test")
	_, err = service.changePY1TestClockSubscriptionPrice(context.Background(), "py1-audio-bundle-run", "sub_audio_local", "si_audio_local", "price_BundleMonthly", "upgrade")
	require.NoError(t, err)
	require.EqualValues(t, 1700, prorationAmount, "loopback provider must report the configured simulated upgrade invoice amount")
	upgrade, err := json.Marshal(map[string]interface{}{"id": "evt_audio_upgrade_local", "type": "customer.subscription.updated", "data": map[string]interface{}{"object": map[string]interface{}{
		"id": "sub_audio_local", "customer": "cus_audio_local", "customer_email": email, "status": "active",
		"metadata": map[string]interface{}{"business_account_id": accountID, "plan_tier": "pro", "bundle_key": "business_suite"},
		"items":    map[string]interface{}{"data": []interface{}{map[string]interface{}{"id": "si_audio_local", "price": map[string]interface{}{"id": "price_BundleMonthly"}}}},
	}}})
	require.NoError(t, err)
	require.NoError(t, handleLocalLifecycleEvent(service, secret, upgrade))
	proration, err := json.Marshal(map[string]interface{}{"id": "evt_audio_proration_local", "type": "invoice.paid", "data": map[string]interface{}{"object": map[string]interface{}{
		"id": "in_proration_local", "subscription": "sub_audio_local", "customer": "cus_audio_local", "customer_email": email,
		"amount_paid": prorationAmount, "currency": "usd", "billing_reason": "subscription_update",
	}}})
	require.NoError(t, err)
	require.NoError(t, handleLocalLifecycleEvent(service, secret, proration))
	assertAudioGrant("active", true, "enhanced_export", "transcribe")

	// A failed renewal moves the grant to the shared past_due state; the paid
	// recovery event restores active access. No entitlement is inferred from
	// provider transport success alone.
	providerStatus.Store("past_due")
	failed, _ := json.Marshal(map[string]interface{}{"id": "evt_audio_failed_local", "type": "invoice.payment_failed", "data": map[string]interface{}{"object": map[string]interface{}{
		"id": "in_failed_local", "subscription": "sub_audio_local", "customer": "cus_audio_local", "customer_email": email, "currency": "usd",
	}}})
	require.NoError(t, handleLocalLifecycleEvent(service, secret, failed))
	assertAudioGrant("past_due", true, "enhanced_export", "transcribe")
	providerStatus.Store("active")
	recovered, _ := json.Marshal(map[string]interface{}{"id": "evt_audio_recovered_local", "type": "invoice.paid", "data": map[string]interface{}{"object": map[string]interface{}{
		"id": "in_recovered_local", "subscription": "sub_audio_local", "customer": "cus_audio_local", "customer_email": email, "amount_paid": 2900, "currency": "usd", "billing_reason": "subscription_cycle",
	}}})
	require.NoError(t, handleLocalLifecycleEvent(service, secret, recovered))
	assertAudioGrant("active", true, "enhanced_export", "transcribe")
	assertBundleLease(true)
	delayedFailure := []byte(strings.Replace(string(failed), "evt_audio_failed_local", "evt_audio_late_failed_local", 1))
	require.NoError(t, handleLocalLifecycleEvent(service, secret, delayedFailure))
	assertAudioGrant("active", true, "enhanced_export", "transcribe")

	cancelResult, err := service.subscriptionManagementService().Cancel(context.Background(), email)
	require.NoError(t, err)
	require.Equal(t, "active", commerce.SubscriptionStateLabel(cancelResult.GetState()), "scheduled cancellation must retain access until Stripe terminates the subscription")
	require.Nil(t, cancelResult.GetCanceledAt(), "scheduled cancellation is not a terminal cancellation timestamp")
	require.Contains(t, cancelResult.GetMessage(), "access remains active")
	assertAudioGrant("active", true, "enhanced_export", "transcribe")

	// Access ends only when the provider delivers authoritative termination.
	providerCanceledAt.Store(time.Now().Add(-time.Minute).Unix())
	providerStatus.Store("canceled")
	deleted, err := json.Marshal(map[string]interface{}{"id": "evt_audio_deleted_local", "type": "customer.subscription.deleted", "data": map[string]interface{}{"object": map[string]interface{}{
		"id": "sub_audio_local", "customer": "cus_audio_local", "customer_email": email, "status": "canceled",
		"metadata": map[string]interface{}{"business_account_id": accountID, "plan_tier": "pro", "bundle_key": "business_suite"},
	}}})
	require.NoError(t, err)
	require.NoError(t, handleLocalLifecycleEvent(service, secret, deleted))
	assertAudioGrant("canceled", false)
	// A different signed invoice can arrive after termination. If the current
	// provider subscription is unavailable, it must not resurrect access.
	const lateEvent = "evt_audio_late_renewal_local"
	const billingRun = "at7-late-renewal-cancel"
	late, err := json.Marshal(map[string]interface{}{"id": lateEvent, "type": "invoice.paid", "created": providerCanceledAt.Load() - 30, "data": map[string]interface{}{"object": map[string]interface{}{
		"id": "in_late_renewal_local", "subscription": "sub_audio_local", "customer": "cus_audio_local", "customer_email": email,
		"metadata":    map[string]string{"lpbs_py1_test_run_id": billingRun, "lpbs_py1_test_outcome": "renewal"},
		"amount_paid": 1000, "currency": "usd", "billing_reason": "subscription_cycle",
		"lines": map[string]interface{}{"data": []interface{}{map[string]interface{}{"price": map[string]interface{}{"id": "price_AudioMonthly"}}}},
	}}})
	require.NoError(t, err)
	providerUnavailable.Store(true)
	lateErr := handleLocalLifecycleEvent(service, secret, late)
	providerUnavailable.Store(false)
	var localStatus, localPrice, receiptStatus string
	var attempts int
	require.NoError(t, db.QueryRow(`SELECT status,price_id FROM subscriptions WHERE subscription_id='sub_audio_local'`).Scan(&localStatus, &localPrice))
	require.NoError(t, db.QueryRow(`SELECT status,attempts FROM stripe_webhook_events WHERE stripe_event_id=$1`, lateEvent).Scan(&receiptStatus, &attempts))
	require.Error(t, lateErr, "provider outage must preserve cancellation. Subscription %s/%s, receipt %s", localStatus, localPrice, receiptStatus)
	require.Equal(t, []string{"canceled", "price_BundleMonthly", "retryable_failed"}, []string{localStatus, localPrice, receiptStatus})
	require.Equal(t, 1, attempts)
	assertAudioGrant("canceled", false)
	assertBundleLease(false)
	require.NoError(t, handleLocalLifecycleEvent(service, secret, late))
	assertAudioGrant("canceled", false)
	assertBundleLease(false)
	var canceledAt time.Time
	require.NoError(t, db.QueryRow(`SELECT canceled_at FROM subscriptions WHERE subscription_id='sub_audio_local'`).Scan(&canceledAt))
	require.False(t, canceledAt.IsZero())
	reads := subscriptionReads.Load()
	require.NoError(t, handleLocalLifecycleEvent(service, secret, late))
	require.Equal(t, reads, subscriptionReads.Load())
	require.NoError(t, db.QueryRow(`SELECT status,attempts FROM stripe_webhook_events WHERE stripe_event_id=$1`, lateEvent).Scan(&receiptStatus, &attempts))
	require.Equal(t, "processed", receiptStatus)
	require.Equal(t, 2, attempts)
	var invoiceReceipts, paidMinor int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*),COALESCE(SUM(amount_minor),0) FROM py1_test_lifecycle_receipts
		WHERE run_id=$1 AND stripe_object_id='in_late_renewal_local' AND subscription_id='sub_audio_local' AND payment_status='paid'`, billingRun).
		Scan(&invoiceReceipts, &paidMinor))
	require.Equal(t, []int{1, 1000}, []int{invoiceReceipts, paidMinor})
	var conversions int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM metrics_events WHERE event_id='conversion:cs_audio_local'`).Scan(&conversions))
	require.Equal(t, 1, conversions)
	require.Equal(t, 1, checkoutCount)
	require.Equal(t, 1, updateCount)
	require.Equal(t, 1, cancelCount)
}

func handleLocalLifecycleEvent(service *StripeService, secret string, payload []byte) error {
	timestamp := fmt.Sprint(time.Now().Unix())
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(timestamp + "."))
	_, _ = mac.Write(payload)
	signature := "t=" + timestamp + ",v1=" + hex.EncodeToString(mac.Sum(nil))
	return service.HandleWebhook(payload, signature)
}
