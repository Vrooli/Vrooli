package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	"landing-page-business-suite-api/internal/administration"
	"landing-page-business-suite-api/internal/businessaccount"
	"landing-page-business-suite-api/internal/commerce"
)

type offlineFixtureIssuerKeys struct {
	mu     sync.Mutex
	origin string
	keys   []byte
}

func (s *offlineFixtureIssuerKeys) Load(_ context.Context, origin string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if origin != s.origin {
		return nil, entitlementclient.ErrLeaseTrustUnavailable
	}
	return append([]byte(nil), s.keys...), nil
}

func (s *offlineFixtureIssuerKeys) Save(_ context.Context, origin string, keys []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if origin != s.origin {
		return entitlementclient.ErrLeaseTrustUnavailable
	}
	s.keys = append([]byte(nil), keys...)
	return nil
}

type offlineNoNetwork struct{ attempts atomic.Int64 }

func (n *offlineNoNetwork) RoundTrip(*http.Request) (*http.Response, error) {
	n.attempts.Add(1)
	return nil, errors.New("offline fixture disabled network")
}

func TestLinkedCancellationOfflineLeaseDeadline(t *testing.T) {
	const email, price, session, subscription = "offline-lease-buyer@example.invalid", "price_offline_lease_fixture", "cs_offline_lease_fixture", "sub_offline_lease_fixture"
	const secret = "whsec_offline_lease_fixture"
	db := setupTestDB(t)
	resetStripeTestData(t, db)
	product := upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_offline_lease_fixture", "production", 1000000, 0.001, "credits")
	insertBundlePrice(t, db, product, price, "Audio Tools", "pro", "month", "usd", 1000, false, "", 0, 0, "", 0, 0, 1, 10, "none", sessionTypeSubscription, map[string]any{
		"app_entitlements": map[string]any{"audio-tools": map[string]any{"features": []string{"enhanced_export"}}},
	})
	auth := administration.NewUserAuthService(administration.UserAuthServiceOptions{Store: db, JWTIssuer: "offline-lease-fixture"})
	user, err := auth.GetOrCreateUser(t.Context(), email)
	require.NoError(t, err)
	accountRepo := businessaccount.NewSQLRepository(db)
	account, err := accountRepo.ResolveForUser(t.Context(), user.ID, user.Email, "")
	require.NoError(t, err)
	pair, err := auth.CreateSession(t.Context(), user, "127.0.0.1", "offline-lease-fixture")
	require.NoError(t, err)
	insertPendingSubscriptionCheckout(t, db, session, email, price, 1000)
	_, err = db.Exec(`UPDATE checkout_sessions SET business_account_id=$1 WHERE session_id=$2`, account.ID, session)
	require.NoError(t, err)
	provider := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(provider.Close)
	stripe := ConfigureStripeService(t, db, DefaultStripeTestConfig().WithKeys("pk_test_offline", "sk_test_offline", secret), provider)
	checkout, signature := buildCheckoutCompletedWebhook(t, secret, "evt_offline_lease_checkout", session, subscription, email, 1000)
	require.NoError(t, stripe.HandleWebhook(checkout, signature))

	router := mux.NewRouter()
	owner := &Server{router: router, userAuthService: auth, businessAccounts: accountRepo, accountService: commerce.NewService(db, globalTestPlanStore, commerce.Runtime{})}
	registerEntitlementRoute(owner)
	publicKeys, err := auth.PublicKeySet()
	require.NoError(t, err)
	verifyKeys, err := consumeridentity.ParseJWKS(publicKeys)
	require.NoError(t, err)
	router.HandleFunc("/.well-known/jwks.json", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(publicKeys) }).Methods(http.MethodGet)
	staged := make(chan string, 1)
	allow := make(chan struct{})
	release := sync.OnceFunc(func() { close(allow) })
	defer release()
	var delayNext atomic.Bool
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/entitlements" || !delayNext.CompareAndSwap(true, false) {
			router.ServeHTTP(w, r)
			return
		}
		record := httptest.NewRecorder()
		router.ServeHTTP(record, r)
		var response struct{ Lease string }
		_ = json.Unmarshal(record.Body.Bytes(), &response)
		staged <- response.Lease
		select {
		case <-allow:
		case <-r.Context().Done():
			return
		}
		for name, values := range record.Header() {
			w.Header()[name] = values
		}
		w.WriteHeader(record.Code)
		_, _ = io.Copy(w, record.Body)
	}))
	t.Cleanup(origin.Close)
	store, err := entitlementclient.NewFileLeaseStore(t.TempDir())
	require.NoError(t, err)
	keys := &offlineFixtureIssuerKeys{origin: origin.URL}
	live := entitlementclient.NewClient(origin.URL, nil, origin.Client())
	live.SetStore(store)
	live.SetIssuerKeyStore(keys)
	var current atomic.Int64
	start := time.Now().UTC()
	current.Store(start.UnixNano())
	live.Now = func() time.Time { return time.Unix(0, current.Load()).UTC() }
	binding := entitlementclient.LeaseBinding{BusinessAccountID: account.ID}
	issued, err := live.GetWithAccessFor(t.Context(), email, pair.AccessToken, binding)
	require.NoError(t, err)
	require.Equal(t, "active", issued.Status)
	require.WithinDuration(t, start.Add(7*24*time.Hour), issued.NotAfter, 2*time.Second)
	originalRecord, err := store.Load(email)
	require.NoError(t, err)
	delayNext.Store(true)
	type refreshResult struct {
		lease entitlementclient.Payload
		err   error
	}
	refresh := make(chan refreshResult, 1)
	go func() {
		got, err := live.GetWithAccessFor(t.Context(), email, pair.AccessToken, binding)
		refresh <- refreshResult{lease: got, err: err}
	}()
	var held string
	select {
	case held = <-staged:
	case <-time.After(5 * time.Second):
		t.Fatal("the authenticated entitlement response did not reach the delay point")
	}
	beforeCancellation, err := entitlementclient.VerifyFor(held, verifyKeys, start, binding)
	require.NoError(t, err)
	require.Equal(t, "active", beforeCancellation.Status)
	cancel, err := json.Marshal(map[string]any{"id": "evt_offline_lease_cancel", "type": "customer.subscription.deleted", "data": map[string]any{"object": map[string]any{
		"id": subscription, "customer": "cus_atomicity", "customer_email": email, "status": "canceled",
	}}})
	require.NoError(t, err)
	require.NoError(t, handleLocalLifecycleEvent(stripe, secret, cancel))
	fresh := entitlementclient.NewClient(origin.URL, nil, origin.Client())
	freshLease, err := fresh.GetWithAccessFor(t.Context(), email, pair.AccessToken, binding)
	require.NoError(t, err)
	require.Equal(t, "canceled", freshLease.Status)
	require.False(t, monetization.StatusDecisionForApp(freshLease, "audio-tools", "/pricing").Allowed)

	blocked := &offlineNoNetwork{}
	restartOffline := func() *entitlementclient.Client {
		client := entitlementclient.NewClient(origin.URL, nil, &http.Client{Transport: blocked})
		client.SetStore(store)
		client.SetIssuerKeyStore(keys)
		return client
	}
	restarted := restartOffline()
	beforeExpiry := issued.NotAfter.Add(-time.Nanosecond)
	_, err = restarted.CachedForAt(email, binding, beforeExpiry)
	require.NoError(t, err)
	_, err = restarted.CachedForAt(email, entitlementclient.LeaseBinding{BusinessAccountID: "other-fixture-account"}, beforeExpiry)
	require.ErrorIs(t, err, entitlementclient.ErrLeaseBinding)
	gate := monetization.NewGateForApp(restarted, nil, "business_suite", "audio-tools")
	require.True(t, gate.CachedFeatureAt(email, "enhanced_export", 0, beforeExpiry).Allowed)
	expired := gate.CachedFeatureAt(email, "enhanced_export", 0, issued.NotAfter)
	require.False(t, expired.Allowed)
	require.Equal(t, monetization.ReasonLeaseExpired, expired.Reason)
	_, err = restartOffline().CachedForAt(email, binding, issued.NotAfter.Add(time.Nanosecond))
	require.ErrorIs(t, err, entitlementclient.ErrLeaseExpired)
	_, err = restartOffline().CachedForAt(email, binding, start.Add(8*24*time.Hour))
	require.ErrorIs(t, err, entitlementclient.ErrLeaseExpired)
	require.Zero(t, blocked.attempts.Load())

	current.Store(beforeCancellation.NotAfter.UnixNano())
	release()
	select {
	case got := <-refresh:
		require.ErrorIs(t, got.err, entitlementclient.ErrLeaseExpired, "the held response completed at its deadline with status %q", got.lease.Status)
	case <-time.After(5 * time.Second):
		t.Fatal("the released response did not finish")
	}
	unchanged, err := store.Load(email)
	require.NoError(t, err)
	require.True(t, originalRecord.Lease == unchanged.Lease, "the expired response must not replace the persisted lease")
}
