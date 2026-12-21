package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"landing-page-business-suite-api/internal/commerce"
)

func TestDelayedStandaloneSubscriptionUpdatePreservesPaidBundle(t *testing.T) {
	db := setupTestDB(t)
	resetStripeTestData(t, db)
	const (
		accountID    = "acct_at7_history"
		email        = "at7-history@example.invalid"
		secret       = "whsec_at7_history_fixture"
		standalone   = "price_at7_history_audio"
		bundle       = "price_at7_history_bundle"
		checkoutID   = "cs_at7_history"
		subscription = "sub_at7_history"
		customer     = "cus_atomicity"
		delayedEvent = "evt_at7_history_delayed_update"
		invoiceID    = "in_at7_history_proration"
		billingRun   = "at7-history-fixture"
	)
	productID := upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_at7_history", "production", 1000000, 0.001, "credits")
	insertBundlePrice(t, db, productID, standalone, "Audio Tools", "pro", "month", "usd", 1000, false, "", 0, 0, "", 0, 0, 1, 10, "none", sessionTypeSubscription, map[string]any{
		"app_entitlements": map[string]any{"audio-tools": map[string]any{"features": []string{"transcribe"}}},
	})
	insertBundlePrice(t, db, productID, bundle, "Business Suite", "pro", "month", "usd", 2900, false, "", 0, 0, "", 0, 0, 2, 20, "none", sessionTypeSubscription, map[string]any{
		"app_entitlements": map[string]any{
			"audio-tools": map[string]any{"features": []string{"transcribe", "enhanced_export"}},
			"web-console": map[string]any{"features": []string{"agents"}},
		},
	})
	seedBusinessAccountCreditEmail(t, db, accountID, email)
	insertPendingSubscriptionCheckout(t, db, checkoutID, email, standalone, 1000)
	_, err := db.Exec(`UPDATE checkout_sessions SET business_account_id = $1 WHERE session_id = $2`, accountID, checkoutID)
	require.NoError(t, err)

	snapshot := func(price, status string) map[string]any {
		return map[string]any{
			"id": subscription, "customer": customer, "customer_email": email, "status": status,
			"metadata": map[string]any{"business_account_id": accountID, "plan_tier": "pro", "bundle_key": "business_suite"},
			"items":    map[string]any{"data": []any{map[string]any{"price": map[string]any{"id": price}}}},
		}
	}
	paidBundle := snapshot(bundle, "active")
	currentStandalone := snapshot(standalone, "active")
	var providerUnavailable, providerOnBundle atomic.Bool
	var providerReads atomic.Int64
	type blockedRead struct{ captured, release chan struct{} }
	var holdNextRead atomic.Pointer[blockedRead]
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/subscriptions/"+subscription {
			t.Errorf("unexpected loopback provider request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		providerReads.Add(1)
		if providerUnavailable.Load() {
			http.Error(w, "fixture provider unavailable", http.StatusServiceUnavailable)
			return
		}
		current := currentStandalone
		if providerOnBundle.Load() {
			current = paidBundle
		}
		if hold := holdNextRead.Swap(nil); hold != nil {
			close(hold.captured)
			select {
			case <-hold.release:
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(current); err != nil {
			t.Errorf("write current provider subscription: %v", err)
		}
	}))
	t.Cleanup(provider.Close)
	service := ConfigureStripeService(t, db, DefaultStripeTestConfig().WithKeys("pk_test_history", "sk_test_history", secret).WithMockServer(provider), provider)
	accounts := commerce.NewService(db, globalTestPlanStore, commerce.Runtime{})
	checkout, signature := buildCheckoutCompletedWebhook(t, secret, "evt_at7_history_checkout", checkoutID, subscription, email, 1000)
	require.NoError(t, service.HandleWebhook(checkout, signature))
	var purchaseDate time.Time
	require.NoError(t, db.QueryRow(`UPDATE subscriptions SET created_at=created_at-INTERVAL '60 days'
		WHERE subscription_id=$1 RETURNING created_at`, subscription).Scan(&purchaseDate))
	initial, err := accounts.GetEntitlementsForBusinessAccountContext(t.Context(), email, accountID)
	require.NoError(t, err)
	require.Equal(t, standalone, initial.PriceID)
	require.Len(t, initial.AppEntitlements, 1)
	require.Equal(t, "audio-tools", initial.AppEntitlements[0].AppKey)
	require.Equal(t, []string{"transcribe"}, initial.AppEntitlements[0].Features)

	created := time.Now().Add(-time.Minute).Unix()
	event := func(id, kind string, createdAt int64, object map[string]any) []byte {
		t.Helper()
		payload, err := json.Marshal(map[string]any{"id": id, "type": kind, "created": createdAt, "data": map[string]any{"object": object}})
		require.NoError(t, err)
		return payload
	}
	paid := event("evt_at7_history_proration", "invoice.paid", created+15, map[string]any{
		"id": invoiceID, "subscription": subscription, "customer": customer, "amount_paid": 760, "currency": "usd", "billing_reason": "subscription_update",
		"metadata": map[string]string{"lpbs_py1_test_run_id": billingRun, "lpbs_py1_test_outcome": "upgrade"},
	})
	for range 2 {
		require.NoError(t, handleLocalLifecycleEvent(service, secret, paid))
	}
	whilePending, err := accounts.GetEntitlementsForBusinessAccountContext(t.Context(), email, accountID)
	require.NoError(t, err)
	require.Equal(t, standalone, whilePending.PriceID)
	require.Equal(t, initial.AppEntitlements, whilePending.AppEntitlements)
	providerOnBundle.Store(true)
	applied := event("evt_at7_history_applied", "customer.subscription.pending_update_applied", created+30, paidBundle)
	require.NoError(t, handleLocalLifecycleEvent(service, secret, applied))
	upgraded, err := accounts.GetEntitlementsForBusinessAccountContext(t.Context(), email, accountID)
	require.NoError(t, err)
	require.Equal(t, bundle, upgraded.PriceID)
	features := make(map[string][]string)
	for _, grant := range upgraded.AppEntitlements {
		require.Equal(t, "active", grant.Status)
		features[grant.AppKey] = grant.Features
	}
	require.Len(t, upgraded.AppEntitlements, 2)
	require.ElementsMatch(t, []string{"transcribe", "enhanced_export"}, features["audio-tools"])
	require.Equal(t, []string{"agents"}, features["web-console"])

	assertOriginalConversion := func(t *testing.T) {
		t.Helper()
		var conversions, originalConversions int
		require.NoError(t, db.QueryRow(`SELECT count(*), count(*) FILTER (WHERE event_id = $1) FROM metrics_events WHERE event_type = 'conversion'`, "conversion:"+checkoutID).Scan(&conversions, &originalConversions))
		assert.Equal(t, 1, conversions)
		assert.Equal(t, 1, originalConversions)
		var invoices, paidMinor int
		var currency string
		require.NoError(t, db.QueryRow(`SELECT count(*),coalesce(sum(amount_minor),0),coalesce(min(currency),'') FROM py1_test_lifecycle_receipts
			WHERE run_id=$1 AND stripe_object_id=$2 AND subscription_id=$3 AND payment_status='paid'`, billingRun, invoiceID, subscription).
			Scan(&invoices, &paidMinor, &currency))
		assert.Equal(t, 1, invoices)
		assert.Equal(t, 760, paidMinor)
		assert.Equal(t, "usd", currency)
	}
	assertPersistedSubscription := func(t *testing.T, wantPrice, wantStatus string) {
		t.Helper()
		var price, status, owner string
		var createdAt time.Time
		require.NoError(t, db.QueryRow(`SELECT price_id, status, business_account_id, created_at FROM subscriptions WHERE subscription_id = $1`, subscription).Scan(&price, &status, &owner, &createdAt))
		assert.Equal(t, wantPrice, price)
		assert.Equal(t, wantStatus, status)
		assert.Equal(t, accountID, owner)
		assert.True(t, purchaseDate.Equal(createdAt), "the original subscription record must be retained")
	}
	assertBundleAccess := func(t *testing.T) {
		t.Helper()
		got, err := accounts.GetEntitlementsForBusinessAccountContext(t.Context(), email, accountID)
		require.NoError(t, err)
		assert.Equal(t, bundle, got.PriceID)
		assert.Equal(t, "active", got.Status)
		assert.Equal(t, upgraded.AppEntitlements, got.AppEntitlements)
		assertPersistedSubscription(t, bundle, "active")
		assertOriginalConversion(t)
	}
	assertReceipt := func(t *testing.T, eventID, wantStatus string, wantAttempts int) {
		t.Helper()
		var status string
		var attempts int
		require.NoError(t, db.QueryRow(`SELECT status, attempts FROM stripe_webhook_events WHERE stripe_event_id = $1`, eventID).Scan(&status, &attempts))
		assert.Equal(t, wantStatus, status)
		assert.Equal(t, wantAttempts, attempts)
	}

	delayed := event(delayedEvent, "customer.subscription.updated", created, snapshot(standalone, "past_due"))
	readsBeforeDelay := providerReads.Load()
	for _, delivery := range []string{"first delivery of historical event", "duplicate delivery of historical event"} {
		t.Run(delivery, func(t *testing.T) {
			require.NoError(t, handleLocalLifecycleEvent(service, secret, delayed))
			assertBundleAccess(t)
			assertReceipt(t, delayedEvent, "processed", 1)
			assert.Equal(t, readsBeforeDelay+1, providerReads.Load(), "the duplicate must not refresh provider state again")
		})
	}
	t.Run("provider failure and exact retry", func(t *testing.T) {
		const retryEvent = "evt_at7_history_retry_update"
		confirmed := event("evt_at7_history_confirmed_bundle", "customer.subscription.pending_update_applied", created+35, paidBundle)
		require.NoError(t, handleLocalLifecycleEvent(service, secret, confirmed))
		assertBundleAccess(t)

		payload := event(retryEvent, "customer.subscription.updated", created+40, snapshot(standalone, "past_due"))
		providerUnavailable.Store(true)
		err := handleLocalLifecycleEvent(service, secret, payload)
		providerUnavailable.Store(false)
		assert.Error(t, err)
		assertReceipt(t, retryEvent, "retryable_failed", 1)
		assertBundleAccess(t)
		require.NoError(t, handleLocalLifecycleEvent(service, secret, payload))
		assertReceipt(t, retryEvent, "processed", 2)
		assertBundleAccess(t)
	})
	t.Run("current provider downgrade", func(t *testing.T) {
		const downgradeEvent = "evt_at7_history_current_downgrade"
		providerOnBundle.Store(false)
		payload := event(downgradeEvent, "customer.subscription.updated", created+50, currentStandalone)
		require.NoError(t, handleLocalLifecycleEvent(service, secret, payload))
		got, err := accounts.GetEntitlementsForBusinessAccountContext(t.Context(), email, accountID)
		require.NoError(t, err)
		assert.Equal(t, standalone, got.PriceID)
		assert.Equal(t, "active", got.Status)
		assert.Equal(t, initial.AppEntitlements, got.AppEntitlements)
		assertPersistedSubscription(t, standalone, "active")
		assertOriginalConversion(t)
		assertReceipt(t, downgradeEvent, "processed", 1)
	})
	t.Run("concurrent canonical reads", func(t *testing.T) {
		competingService := ConfigureStripeService(t, db, DefaultStripeTestConfig().WithKeys("pk_test_history", "sk_test_history", secret), provider)
		for _, stage := range []struct {
			name, resetID, earlierID, laterID string
			sequence                          int64
			outage                            bool
		}{
			{"fresh recheck", "evt_at7_history_overlap_reset", "evt_at7_history_earlier_read", "evt_at7_history_later_read", 53, false},
			{"recheck outage", "evt_at7_history_outage_reset", "evt_at7_history_outage_earlier", "evt_at7_history_outage_later", 56, true},
		} {
			t.Run(stage.name, func(t *testing.T) {
				providerOnBundle.Store(false)
				reset := event(stage.resetID, "customer.subscription.updated", created+stage.sequence-2, currentStandalone)
				require.NoError(t, handleLocalLifecycleEvent(service, secret, reset))
				assertPersistedSubscription(t, standalone, "active")
				earlier := event(stage.earlierID, "customer.subscription.updated", created+stage.sequence-1, currentStandalone)
				later := event(stage.laterID, "customer.subscription.updated", created+stage.sequence, paidBundle)
				read := &blockedRead{captured: make(chan struct{}), release: make(chan struct{})}
				release := sync.OnceFunc(func() { close(read.release) })
				defer release()
				holdNextRead.Store(read)
				readsBefore := providerReads.Load()
				first := make(chan error, 1)
				go func() { first <- handleLocalLifecycleEvent(service, secret, earlier) }()
				select {
				case <-read.captured:
				case err := <-first:
					t.Fatalf("earlier update completed before reading provider state: %v", err)
				case <-time.After(5 * time.Second):
					t.Fatal("earlier provider read did not capture the standalone snapshot")
				}
				assertReceipt(t, stage.earlierID, "processing", 1)
				require.ErrorIs(t, handleLocalLifecycleEvent(service, secret, earlier), commerce.ErrStripeWebhookReceiptBusy)
				require.Equal(t, readsBefore+1, providerReads.Load(), "an in-flight duplicate must not start another read")
				providerOnBundle.Store(true)
				require.NoError(t, handleLocalLifecycleEvent(competingService, secret, later))
				assertReceipt(t, stage.laterID, "processed", 1)
				assertReceipt(t, stage.earlierID, "processing", 1)
				assertBundleAccess(t)
				providerUnavailable.Store(stage.outage)
				defer providerUnavailable.Store(false)
				release()
				var earlierErr error
				select {
				case earlierErr = <-first:
				case <-time.After(5 * time.Second):
					t.Fatal("earlier update did not finish after release")
				}
				assertBundleAccess(t)
				assert.Equal(t, readsBefore+3, providerReads.Load(), "the earlier response must be discarded and read again")
				if stage.outage {
					require.Error(t, earlierErr)
					assertReceipt(t, stage.earlierID, "retryable_failed", 1)
					providerUnavailable.Store(false)
					require.NoError(t, handleLocalLifecycleEvent(service, secret, earlier))
					assertReceipt(t, stage.earlierID, "processed", 2)
				} else {
					require.NoError(t, earlierErr)
					assertReceipt(t, stage.earlierID, "processed", 1)
				}
				readsAfter := providerReads.Load()
				require.NoError(t, handleLocalLifecycleEvent(service, secret, earlier))
				require.NoError(t, handleLocalLifecycleEvent(service, secret, later))
				require.Equal(t, readsAfter, providerReads.Load(), "exact duplicates must not repeat provider work")
				assertBundleAccess(t)
			})
		}
	})
}
