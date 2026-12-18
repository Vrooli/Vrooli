package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/lpbsbatch"
	"landing-page-business-suite-api/internal/aidoor"
	"landing-page-business-suite-api/internal/businessaccount"
	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/intelligence"
)

const hostedSTTBatchPath = "/api/v1/features/audio-tools.stt/batch"
const hostedPresetBatchPath = "/api/v1/features/audio-tools.tts.preset/batch"

func fixtureHostedSpeechPolicy() HostedSpeechBatchPolicy {
	return HostedSpeechBatchPolicy{
		Feature: aidoor.BatchFeature{
			AppKey: lpbsbatch.SpeechApp, MeterVersion: "fixture-meter-v1", UnitsPerCredit: 1,
			InputUnits:    func(json.RawMessage) (int64, error) { return 1, nil },
			MaxInputBytes: 4096, MaxCostMicros: 1,
			ValidateOutput: func(json.RawMessage, aidoor.BatchResult) error { return nil },
		},
		WorkTimeout: time.Second, DeliveryWindow: time.Minute,
	}
}

func TestHostedSpeechBatchPolicyRejectsIncompleteDependencies(t *testing.T) {
	cases := []struct {
		name   string
		adjust func(*HostedSpeechBatchPolicy)
	}{
		{"missing meter", func(p *HostedSpeechBatchPolicy) { p.Feature.MeterVersion = "" }},
		{"invalid cost", func(p *HostedSpeechBatchPolicy) { p.Feature.MaxCostMicros = 0 }},
		{"missing input validator", func(p *HostedSpeechBatchPolicy) { p.Feature.InputUnits = nil }},
		{"missing output validator", func(p *HostedSpeechBatchPolicy) { p.Feature.ValidateOutput = nil }},
		{"oversized body policy", func(p *HostedSpeechBatchPolicy) { p.Feature.MaxInputBytes = lpbsbatch.MaxLPBSRequestBytes + 1 }},
		{"wrong app", func(p *HostedSpeechBatchPolicy) { p.Feature.AppKey = "another-app" }},
		{"invalid retention", func(p *HostedSpeechBatchPolicy) { p.DeliveryWindow = p.WorkTimeout }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := fixtureHostedSpeechPolicy()
			tc.adjust(&config)
			server, err := NewServerWithHostedSpeech(HostedSpeechBatchDependencies{Transcription: &config})
			require.Nil(t, server)
			require.ErrorContains(t, err, lpbsbatch.TranscriptionFeature)
		})
	}
	preset := fixtureHostedSpeechPolicy()
	_, err := (HostedSpeechBatchDependencies{PresetSynthesis: &preset}).validate()
	require.ErrorContains(t, err, "requires full delivery")

	transcription := fixtureHostedSpeechPolicy()
	transcription.Feature.MaxInputBytes = lpbsbatch.MaxLPBSRequestBytes
	configured, err := (HostedSpeechBatchDependencies{Transcription: &transcription}).validate()
	require.NoError(t, err)
	require.Len(t, configured, 1)
}

func TestHostedSpeechBatchMatchesUnicodeUnitsAndKeepsOwnerVeto(t *testing.T) {
	preset := fixtureHostedSpeechPolicy()
	preset.Feature.FullDelivery = true
	ownerCalls := 0
	preset.Feature.InputUnits = func(raw json.RawMessage) (int64, error) {
		ownerCalls++
		input, err := lpbsbatch.DecodePresetSynthesisInput(raw)
		require.NoError(t, err)
		if input.Voice != "fixture-voice" {
			return 0, errors.New("owner did not approve the preset")
		}
		if input.Text == "é界" {
			return int64(len(input.Text)), nil // Deliberately report bytes instead of scalars.
		}
		return 3, nil
	}
	configured, err := (HostedSpeechBatchDependencies{PresetSynthesis: &preset}).validate()
	require.NoError(t, err)
	units := configured[0].Feature.InputUnits
	_, err = units(json.RawMessage(`{"text":"invalid","voice":"fixture-voice","format":"wav","speed":1,"extra":true}`))
	require.Error(t, err)
	require.Zero(t, ownerCalls)
	counted, err := units(json.RawMessage(`{"text":"é界a","voice":"fixture-voice","format":"wav","speed":1}`))
	require.NoError(t, err)
	require.EqualValues(t, 3, counted)
	_, err = units(json.RawMessage(`{"text":"é界","voice":"fixture-voice","format":"wav","speed":1}`))
	require.ErrorContains(t, err, "owner meter")
	_, err = units(json.RawMessage(`{"text":"é界a","voice":"not-approved","format":"wav","speed":1}`))
	require.ErrorContains(t, err, "owner did not approve")
}

func TestHostedSpeechBatchRoutesDefaultToUnmounted(t *testing.T) {
	s := &Server{router: mux.NewRouter()}
	registerHostedSpeechBatchRoutes(s, nil)
	for _, path := range []string{hostedSTTBatchPath, hostedPresetBatchPath} {
		for _, endpoint := range []struct{ method, path string }{
			{http.MethodPost, path}, {http.MethodDelete, path}, {http.MethodPost, path + "/ack"},
		} {
			response := httptest.NewRecorder()
			s.router.ServeHTTP(hostedSpeechDeadlineRecorder{response}, httptest.NewRequest(endpoint.method, endpoint.path, nil))
			require.Equal(t, http.StatusNotFound, response.Code, "%s %s", endpoint.method, endpoint.path)
		}
	}
}

func TestHostedSpeechBatchRoutesMountOnlyTheSuppliedPolicy(t *testing.T) {
	transcription := fixtureHostedSpeechPolicy()
	configured, err := (HostedSpeechBatchDependencies{Transcription: &transcription}).validate()
	require.NoError(t, err)
	s := &Server{router: mux.NewRouter(), hostedSpeechBatches: configured}
	registerHostedSpeechBatchRoutes(s, nil)
	for _, endpoint := range []struct {
		path string
		want int
	}{
		{hostedSTTBatchPath, http.StatusUnauthorized},
		{hostedSTTBatchPath + "/ack", http.StatusUnauthorized},
		{hostedPresetBatchPath, http.StatusNotFound},
		{hostedPresetBatchPath + "/ack", http.StatusNotFound},
	} {
		response := httptest.NewRecorder()
		s.router.ServeHTTP(hostedSpeechDeadlineRecorder{response}, httptest.NewRequest(http.MethodPost, endpoint.path, nil))
		require.Equal(t, endpoint.want, response.Code, endpoint.path)
	}
}

func TestHostedSpeechBatchRoutesUseLPBSAuthorization(t *testing.T) {
	db := setupTestDB(t)
	const email = "hosted-speech-fixture@example.invalid"
	auth := newUserAuthServiceForTest(db, nil)
	require.NotNil(t, auth)
	user, err := auth.GetOrCreateUser(t.Context(), email)
	require.NoError(t, err)
	session, err := auth.CreateSession(t.Context(), user, "127.0.0.1", "hosted-speech-fixture")
	require.NoError(t, err)
	claims, err := auth.ValidateAccessToken(session.AccessToken)
	require.NoError(t, err)
	accounts := businessaccount.NewSQLRepository(db)
	personal, err := accounts.ResolveForUser(t.Context(), user.ID, email, "")
	require.NoError(t, err)

	plansPath := filepath.Join(t.TempDir(), "plans.json")
	require.NoError(t, os.WriteFile(plansPath, []byte(`{
		"bundle":{"bundle_key":"business_suite","name":"Speech fixture","stripe_product_id":"prod_fixture","credits_per_usd":1000000,
		          "display_credits_multiplier":0.001,"display_credits_label":"credits","environment":"test"},
		"plans":[{"stripe_price_id":"price_hosted_speech_fixture","plan_name":"Speech fixture","plan_tier":"pro","billing_interval":"month",
		          "amount_cents":0,"currency":"usd","kind":"subscription",
		          "metadata":{"app_entitlements":{"audio-tools":{"features":["audio-tools.stt"]}}}},
		         {"stripe_price_id":"price_hosted_preset_fixture","plan_name":"Speech fixture with presets","plan_tier":"pro","billing_interval":"month",
		          "amount_cents":0,"currency":"usd","kind":"subscription",
		          "metadata":{"app_entitlements":{"audio-tools":{"features":["audio-tools.stt","audio-tools.tts.preset"]}}}}]
	}`), 0o600))
	plans := commerce.NewPlanStoreWithOptions(commerce.PlanStoreOptions{PlansPath: plansPath, BundleKey: "business_suite", DisplayEnv: "test"})
	require.NoError(t, plans.LoadAll())
	subscriptions := commerce.NewPlanServiceWithOptions(commerce.PlanServiceOptions{PlanStore: plans, DefaultBundle: "business_suite", DisplayEnv: "test"})
	entitlements := commerce.NewService(db, subscriptions, commerce.Runtime{})
	entitlements.SetCacheTTL(0)

	transcription, preset := fixtureHostedSpeechPolicy(), fixtureHostedSpeechPolicy()
	preset.Feature.FullDelivery = true
	configured, err := (HostedSpeechBatchDependencies{Transcription: &transcription, PresetSynthesis: &preset}).validate()
	require.NoError(t, err)
	s := &Server{db: db, router: mux.NewRouter(), userAuthService: auth, businessAccounts: accounts,
		accountService: entitlements, hostedSpeechBatches: configured}
	var gatewayCalls atomic.Int32
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		gatewayCalls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(gateway.Close)
	live := false
	door := &aidoor.Door{GatewayURL: gateway.URL, Wallet: commerce.NewBusinessAccountUsageService(commerce.BusinessAccountUsageOptions{
		DB: db, Dialect: "postgres", LiveMode: &live, Insufficient: intelligence.ErrInsufficientCredits,
	})}
	registerHostedSpeechBatchRoutes(s, door)
	request := func(method, path, bearer string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader("{}"))
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		w := httptest.NewRecorder()
		s.router.ServeHTTP(hostedSpeechDeadlineRecorder{w}, req)
		require.Equal(t, want, w.Code, "%s %s: %s", method, path, w.Body.String())
		return w
	}
	for _, path := range []string{hostedSTTBatchPath, hostedPresetBatchPath} {
		require.Equal(t, "no-store", request(http.MethodPost, path, "", http.StatusUnauthorized).Header().Get("Cache-Control"))
		request(http.MethodDelete, path, "invalid-fixture", http.StatusUnauthorized)
		request(http.MethodPost, path+"/ack", "", http.StatusUnauthorized)
		request(http.MethodGet, path, "", http.StatusMethodNotAllowed)
		request(http.MethodDelete, path+"/ack", "", http.StatusMethodNotAllowed)
		request(http.MethodPost, path+"/other", "", http.StatusNotFound)
	}
	request(http.MethodPost, "/api/v1/features/audio-tools.summary/batch", "", http.StatusNotFound)
	request(http.MethodPost, hostedSTTBatchPath, session.AccessToken, http.StatusForbidden)

	_, err = db.ExecContext(t.Context(), `INSERT INTO subscriptions(subscription_id,customer_id,customer_email,business_account_id,status,plan_tier,price_id,bundle_key)
		VALUES('hosted-speech-fixture','hosted-speech-fixture',$1,$2,'active','pro','price_hosted_speech_fixture','business_suite')`, email, personal.ID)
	require.NoError(t, err)
	// Reaching the Idempotency-Key check proves the verified current session
	// and exact app feature passed. It creates no provider work or hold.
	authorized := request(http.MethodPost, hostedSTTBatchPath, session.AccessToken, http.StatusBadRequest)
	require.Contains(t, authorized.Body.String(), "Idempotency-Key")
	request(http.MethodPost, hostedPresetBatchPath, session.AccessToken, http.StatusForbidden)

	_, err = db.ExecContext(t.Context(), "UPDATE subscriptions SET price_id='price_hosted_preset_fixture' WHERE subscription_id='hosted-speech-fixture'")
	require.NoError(t, err)
	require.Contains(t, request(http.MethodPost, hostedPresetBatchPath, session.AccessToken, http.StatusBadRequest).Body.String(), "Idempotency-Key")
	for _, rejected := range []struct{ path, body string }{
		{hostedSTTBatchPath, `{"audio":"AA==","format":"pcm_s16le","sample_rate_hz":16000}`},
		{hostedSTTBatchPath, `{"audio":"AAAAAA==","format":"pcm_s16le","sample_rate_hz":16000}`},
		{hostedPresetBatchPath, `{"text":"a","format":"wav","voice":"fixture-voice","speed":1,"unexpected":true}`},
		{hostedPresetBatchPath, `{"text":"é界","format":"wav","voice":"fixture-voice","speed":1}`},
	} {
		req := httptest.NewRequest(http.MethodPost, rejected.path, strings.NewReader(rejected.body))
		req.Header.Set("Authorization", "Bearer "+session.AccessToken)
		req.Header.Set("Idempotency-Key", "00000000-0000-4000-8000-000000000002")
		response := httptest.NewRecorder()
		s.router.ServeHTTP(hostedSpeechDeadlineRecorder{response}, req)
		require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
		require.Contains(t, response.Body.String(), "invalid batch input")
	}
	require.Zero(t, gatewayCalls.Load())

	assertion, err := auth.SignAICreditAssertion(consumeridentity.CreditAssertionExpectation{
		BusinessAccountID: personal.ID, ActorID: user.ID, AppKey: lpbsbatch.SpeechApp, FeatureID: lpbsbatch.TranscriptionFeature,
		MaxCredits: 1, Audience: consumeridentity.CreditGatewayAudience, OperationID: "00000000-0000-4000-8000-000000000001",
		Source: consumeridentity.CreditAssertionSource,
	})
	require.NoError(t, err)
	request(http.MethodPost, hostedSTTBatchPath, assertion, http.StatusUnauthorized)
	routed := httptest.NewRequest(http.MethodPost, hostedSTTBatchPath, nil)
	routed.Header.Set("Authorization", "Bearer "+session.AccessToken)
	denied := httptest.NewRecorder()
	s.router.ServeHTTP(hostedSpeechDeadlineRecorder{denied}, routed.WithContext(database.WithTestMode(routed.Context())))
	require.Equal(t, http.StatusServiceUnavailable, denied.Code)

	_, err = db.ExecContext(t.Context(), "UPDATE user_sessions SET revoked=TRUE WHERE id=$1", claims.SessionID)
	require.NoError(t, err)
	for _, endpoint := range []struct{ method, path string }{
		{http.MethodPost, hostedSTTBatchPath}, {http.MethodDelete, hostedSTTBatchPath}, {http.MethodPost, hostedSTTBatchPath + "/ack"},
	} {
		response := request(endpoint.method, endpoint.path, session.AccessToken, http.StatusUnauthorized)
		var body ApiErrorResponse
		decodeJSONResponse(t, response.Body.Bytes(), &body)
		require.Equal(t, "session_revoked", body.Reason)
	}
	var deliveries, reservations int
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM ai_batch_deliveries").Scan(&deliveries))
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM business_account_credit_reservations").Scan(&reservations))
	require.Zero(t, deliveries)
	require.Zero(t, reservations)
}
