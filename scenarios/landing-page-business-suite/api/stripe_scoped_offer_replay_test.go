package main

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	billinghttp "landing-page-business-suite-api/handlers/commerce"
	"landing-page-business-suite-api/internal/commerce"
)

type scopedReplayOffer struct {
	priceID, app, feature string
	amount                int
}

// This existing private offer is shared with the routed second-app test.
var webConsoleReplayOffer = scopedReplayOffer{"price_at7_web", "web-console", "agents", 1200}

func TestScopedOfferCheckoutCallbackReplay(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)
	productID := upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_scoped_replay", "production", 1000000, 0.001, "credits")

	audio := scopedReplayOffer{"price_at7_audio", "audio-tools", "transcribe", 1000}
	web := webConsoleReplayOffer
	vega := scopedReplayOffer{"price_at7_vega", "system-monitor", "observe", 900}
	offers := map[string]scopedReplayOffer{audio.priceID: audio, web.priceID: web, vega.priceID: vega}
	for _, plan := range offers {
		insertBundlePrice(t, db, productID, plan.priceID, plan.app, "pro", "month", "usd", plan.amount, false, "", 0, 0, "", 0, 0, 1, plan.amount/100, "none", sessionTypeSubscription, map[string]interface{}{
			"app_entitlements": map[string]interface{}{plan.app: map[string]interface{}{"features": []interface{}{plan.feature}, "limits": map[string]interface{}{"ai_credits": int64(100)}}},
		})
	}

	// This fixture counts committed checkout effects independently of the
	// event-ID receipt. A duplicate event may be acknowledged without a write.
	_, err := db.Exec(`
		CREATE TABLE fixture_checkout_completions (session_id text NOT NULL);
		CREATE FUNCTION fixture_count_checkout_completion() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			INSERT INTO fixture_checkout_completions (session_id) VALUES (NEW.session_id);
			RETURN NEW;
		END;
		$$;
		CREATE TRIGGER fixture_count_checkout_completion
			AFTER UPDATE ON checkout_sessions FOR EACH ROW
			WHEN (NEW.status = 'complete') EXECUTE FUNCTION fixture_count_checkout_completion();
	`)
	require.NoError(t, err)

	const secret = "whsec_at7_fixture"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/checkout/sessions" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		plan, ok := offers[r.Form.Get("line_items[0][price]")]
		account := r.Form.Get("subscription_data[metadata][business_account_id]")
		if !ok || account == "" || account != r.Form.Get("metadata[business_account_id]") || r.Form.Get("mode") != "subscription" {
			http.Error(w, "checkout lost its fixture price or account", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "cs_" + account, "status": "open", "url": "https://checkout.example.invalid/fixture",
			"customer": "cus_" + account, "customer_email": r.Form.Get("customer_email"),
			"subscription": "sub_" + account, "amount_total": plan.amount,
		})
	}))
	t.Cleanup(provider.Close)
	service := ConfigureStripeService(t, db, DefaultStripeTestConfig().WithKeys("pk_test_at7", "sk_test_at7", secret).WithMockServer(provider), provider)
	webhook := billinghttp.Webhook(billingWebhookDependencies(service))
	fixtureSigner := monetizationTestHarness{webhookSecret: secret}
	accounts := commerce.NewService(db, globalTestPlanStore, commerce.Runtime{})
	accounts.SetCacheTTL(0)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	keys := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: "at7-fixture", Key: &key.PublicKey})

	for _, cohort := range []struct {
		name string
		plan scopedReplayOffer
	}{
		{"audio_checkout_replay", audio},
		{"audio_retry_after_rollback", audio},
		{"audio_concurrent_callbacks", audio},
		{"second_app_replay", web},
		{"vega_checkout_replay", vega},
	} {
		for attempt := 1; attempt <= 5; attempt++ {
			t.Run(fmt.Sprintf("%s/%d", cohort.name, attempt), func(t *testing.T) {
				account := fmt.Sprintf("at7_%s_%d", cohort.name, attempt)
				otherAccount := account + "_other"
				email := account + "@example.invalid"
				sessionID, subscriptionID := "cs_"+account, "sub_"+account
				seedBusinessAccountCreditEmail(t, db, account, email)
				seedBusinessAccountCreditEmail(t, db, otherAccount, email)
				start := time.Now()
				created, err := service.CreateCheckoutSessionForBusinessAccount(cohort.plan.priceID, "/success", "/cancel", email, account)
				require.NoError(t, err)
				require.Equal(t, sessionID, created.GetSessionId())
				require.EqualValues(t, cohort.plan.amount, created.GetAmountCents())

				callback := func(eventID, eventType string) func() int {
					payload, err := json.Marshal(map[string]any{"id": eventID, "type": eventType, "livemode": false, "data": map[string]any{"object": map[string]any{
						"id": sessionID, "subscription": subscriptionID, "customer": "cus_" + account,
						"customer_email": email, "payment_status": "paid", "amount_total": cohort.plan.amount,
					}}})
					require.NoError(t, err)
					return func() int {
						request := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/stripe", bytes.NewReader(payload)).WithContext(t.Context())
						request.Header.Set("Stripe-Signature", fixtureSigner.signWebhookPayload(payload))
						response := httptest.NewRecorder()
						webhook(response, request)
						return response.Code
					}
				}
				eventID := "evt_" + account
				completed := callback(eventID, "checkout.session.completed")
				settled := callback(eventID+"_settled", "checkout.session.async_payment_succeeded")
				wantAttempts := 1
				switch cohort.name {
				case "audio_retry_after_rollback":
					_, err := db.Exec(`ALTER TABLE subscriptions ADD CONSTRAINT fixture_block_active CHECK (status <> 'active') NOT VALID`)
					require.NoError(t, err)
					t.Cleanup(func() {
						_, err := db.Exec(`ALTER TABLE subscriptions DROP CONSTRAINT IF EXISTS fixture_block_active`)
						require.NoError(t, err)
					})
					require.Equal(t, http.StatusBadRequest, completed())
					_, err = db.Exec(`ALTER TABLE subscriptions DROP CONSTRAINT fixture_block_active`)
					require.NoError(t, err)
					var status string
					require.NoError(t, db.QueryRow(`SELECT status FROM stripe_webhook_events WHERE stripe_event_id=$1`, eventID).Scan(&status))
					require.Equal(t, "retryable_failed", status)
					require.NoError(t, db.QueryRow(`SELECT status FROM checkout_sessions WHERE session_id=$1`, sessionID).Scan(&status))
					require.Equal(t, "open", status)
					before, err := accounts.GetEntitlementsForBusinessAccountContext(t.Context(), email, account)
					require.NoError(t, err)
					require.Empty(t, before.AppEntitlements)
					require.Equal(t, http.StatusOK, completed())
					wantAttempts = 2
				case "audio_concurrent_callbacks":
					lock, err := db.BeginTx(t.Context(), nil)
					require.NoError(t, err)
					defer lock.Rollback()
					var locked string
					require.NoError(t, lock.QueryRow(`SELECT session_id FROM checkout_sessions WHERE session_id=$1 FOR UPDATE`, sessionID).Scan(&locked))
					results := make(chan int, 2)
					go func() { results <- completed() }()
					go func() { results <- settled() }()
					// Both callbacks must see the pending checkout and reach its
					// row lock before either can perform a completion.
					require.Eventually(t, func() bool {
						var blocked int
						err := db.QueryRow(`SELECT count(*) FROM pg_stat_activity
							WHERE datname=current_database() AND wait_event_type='Lock'
							AND pid<>pg_backend_pid() AND query LIKE '%UPDATE checkout_sessions%'`).Scan(&blocked)
						return err == nil && blocked == 2
					}, 5*time.Second, 20*time.Millisecond, "both distinct callbacks must compete for the checkout transition")
					require.NoError(t, lock.Commit())
					require.Equal(t, http.StatusOK, <-results)
					require.Equal(t, http.StatusOK, <-results)
				default:
					require.Equal(t, http.StatusOK, completed())
				}
				require.Equal(t, http.StatusOK, completed())
				require.Equal(t, http.StatusOK, settled())

				var status string
				var attempts, writes, conversions int
				require.NoError(t, db.QueryRow(`SELECT status,attempts FROM stripe_webhook_events WHERE stripe_event_id=$1`, eventID).Scan(&status, &attempts))
				require.Equal(t, "processed", status)
				require.Equal(t, wantAttempts, attempts, "identical redelivery must not rerun the effect")
				require.NoError(t, db.QueryRow(`SELECT status,attempts FROM stripe_webhook_events WHERE stripe_event_id=$1`, eventID+"_settled").Scan(&status, &attempts))
				require.Equal(t, "processed", status)
				require.Equal(t, 1, attempts)
				require.NoError(t, db.QueryRow(`SELECT count(*) FROM fixture_checkout_completions WHERE session_id=$1`, sessionID).Scan(&writes))
				require.Equal(t, 1, writes, "different Stripe events for the same Checkout Session must complete it once")
				require.NoError(t, db.QueryRow(`SELECT count(*) FROM metrics_events WHERE event_id=$1`, "conversion:"+sessionID).Scan(&conversions))
				require.Equal(t, 1, conversions)

				entitlement, err := accounts.GetEntitlementsForBusinessAccountContext(t.Context(), email, account)
				require.NoError(t, err)
				require.Len(t, entitlement.AppEntitlements, 1)
				require.Equal(t, cohort.plan.app, entitlement.AppEntitlements[0].AppKey)
				require.Equal(t, "active", entitlement.AppEntitlements[0].Status)
				require.Equal(t, cohort.plan.priceID, entitlement.PriceID)
				claims := entitlement.LeaseClaims(email)
				claims.BusinessAccountID = account
				token, err := entitlementclient.Sign(claims, "at7-fixture", key)
				require.NoError(t, err)
				lease, err := entitlementclient.VerifyFor(token, keys, time.Now(), entitlementclient.LeaseBinding{BusinessAccountID: account})
				require.NoError(t, err)
				decision := monetization.StatusDecision(lease, "/pricing")
				require.True(t, monetization.FeatureDecisionForApp(lease, cohort.plan.app, cohort.plan.feature, 0, decision).Allowed)
				for _, app := range []string{audio.app, web.app, vega.app} {
					if app != cohort.plan.app {
						require.False(t, monetization.StatusDecisionForApp(lease, app, "/pricing").Allowed)
					}
				}
				_, err = entitlementclient.VerifyFor(token, keys, time.Now(), entitlementclient.LeaseBinding{BusinessAccountID: otherAccount})
				require.Error(t, err, "a signed lease from the original account must fail account switching")
				other, err := accounts.GetEntitlementsForBusinessAccountContext(t.Context(), email, otherAccount)
				require.NoError(t, err)
				require.Empty(t, other.AppEntitlements)
				t.Logf("app=%s amount_minor=%d callbacks=%d checkout_writes=%d conversions=%d cross_account_denied=true duration_ms=%d",
					cohort.plan.app, cohort.plan.amount, wantAttempts, writes, conversions, time.Since(start).Milliseconds())
			})
		}
	}
}
