package ai

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/middleware"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/entitlement"
)

func TestAccountSignInRotationConsentAndDisconnect(t *testing.T) {
	t.Setenv("APP_DATA_DIR", t.TempDir())
	const email = "operator@example.test"
	const principal = "Bearer access-fixture"
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	keys, err := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: "issuer", Key: &key.PublicKey}).JWKS()
	require.NoError(t, err)
	expires := time.Now().UTC().Add(time.Hour)
	lease, err := entitlementclient.Sign(entitlementclient.Payload{UserIdentity: email, PlanTier: "pro", Status: "active", Features: []string{monetization.FeatureAI}, Credits: map[string]any{"balance_credits": 0}, NotAfter: expires}, "issuer", key)
	require.NoError(t, err)
	// LPBS and AI Gateway are the only simulated services. Exercise the real
	// credential authority, refresh, subject lookup and signed lease verifier.
	var state struct {
		sync.Mutex
		binding string
		revoked bool
	}
	authority := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state.Lock()
		defer state.Unlock()
		for _, name := range []string{"Cookie", "Origin", "X-Test", "X-Agent-Identity-Token"} {
			if r.Header.Get(name) != "" {
				t.Errorf("caller header %s leaked", name)
			}
		}
		if r.URL.RawQuery != "" && r.URL.Path != "/api/v1/entitlements" {
			t.Error("caller query relayed")
		}
		w.Header().Set("Set-Cookie", "access=hidden-fixture")
		out := func(data any) { _ = json.NewEncoder(w).Encode(data) }
		switch r.URL.Path {
		case "/api/v1/auth/magic-link":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			state.binding = body["browser_binding"]
			if len(body) != 2 || body["email"] != email || len(state.binding) < 16 {
				t.Error("missing device binding")
			}
			out(map[string]any{"expires_at": expires, "request_id": "hidden-fixture"})
		case "/api/v1/auth/verify-code":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["email"] != email || body["browser_binding"] != state.binding || body["code"] != "002733" {
				w.WriteHeader(401)
				out(map[string]string{"reason": "code_invalid", "error": "hidden-fixture"})
				return
			}
			out(map[string]any{"access_token": "access-fixture", "refresh_token": "refresh-fixture", "same_browser": true, "user": map[string]string{"email": email}})
		case "/api/v1/auth/refresh":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["refresh_token"] != "refresh-fixture" {
				t.Error("wrong refresh credential")
			}
			out(map[string]any{"access_token": "access-fixture", "refresh_token": "rotated-fixture", "expires_at": expires})
		case "/.well-known/jwks.json":
			w.Write(keys)
		case "/api/v1/auth/me":
			if r.Header.Get("Authorization") != principal {
				t.Error("subject missing bearer")
			}
			out(map[string]any{"user": map[string]string{"email": email}})
		case "/api/v1/entitlements":
			if r.Header.Get("Authorization") != principal || r.URL.Query().Get("user") != email {
				t.Error("lease binding mismatch")
			}
			out(map[string]string{"lease": lease})
		case "/api/v1/business-accounts":
			if r.Header.Get("Authorization") != principal {
				t.Error("payer check missing verified principal")
			}
			out(map[string]any{"default_business_account_id": "payer", "accounts": []map[string]string{{"id": "payer", "role": "owner"}}})
		case consentPath, consentPath + "/C1":
			if r.Header.Get("Authorization") != principal {
				t.Error("grant missing verified principal")
			}
			grant := map[string]any{"id": "C1", "source": "vrooli-credits", "expires_at": expires, "access_token": "hidden-fixture"}
			switch r.Method {
			case http.MethodGet:
				if state.revoked {
					grant["revoked_at"] = time.Now()
				}
				out(map[string]any{"grants": []any{grant, map[string]any{"source": "own-key", "expires_at": time.Now().Add(-time.Hour), "id": "expired"}}, "receipt": "hidden-fixture"})
			case http.MethodPost:
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				if len(body) != 2 || body["lifetime_days"] != float64(1) || body["source"] != "vrooli-credits" {
					t.Error("consent request not bounded")
				}
				w.WriteHeader(201)
				out(map[string]any{"grant": grant, "receipt": "just-once"})
			case http.MethodDelete:
				state.revoked = true
				w.WriteHeader(204)
			}
		default:
			t.Errorf("unexpected account request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer authority.Close()
	store, err := (&testutil.CredentialStore{}).Authority()
	require.NoError(t, err)
	client, err := credentialclient.NewInProcess(credentialclient.InProcessOptions{Authority: store})
	require.NoError(t, err)
	session := monetization.NewSessionModule(client, credentialclient.SubscriptionIdentity, credentialclient.SubscriptionField)
	session.Resolver = &credentialclient.ConsumerSessionResolver{LPBSBaseURL: authority.URL, Credentials: client}
	service := entitlement.NewService(config.EntitlementConfig{ServiceURL: authority.URL, RequestTimeout: 2 * time.Second}, session.Resolver, logrus.New())
	session.OnDelete = service.ClearSession
	mux := http.NewServeMux()
	Account{Session: session, gateway: func(context.Context) (string, error) { return authority.URL, nil }}.Mount(mux, func(h http.Handler) http.Handler { return h }, middleware.Account(service))
	call := func(method, path, data string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, path+"?forbidden=1", strings.NewReader(data))
		r.Header.Set("Cookie", "access_token=hidden-fixture")
		r.Header.Set("X-Test", "hidden-fixture")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		require.Equal(t, status, w.Code, "%s %s %s", method, path, w.Body.String())
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		require.Empty(t, w.Header().Get("Set-Cookie"))
		for _, secret := range []string{"hidden-fixture", "access-fixture", "refresh-fixture", "rotated-fixture", "002733"} {
			require.NotContains(t, w.Body.String(), secret)
		}
		return w.Body.String()
	}
	status := func() accountView {
		var view accountView
		body := call("GET", studioAccount, "", 200)
		require.NotContains(t, body, "receipt")
		require.NoError(t, json.Unmarshal([]byte(body), &view))
		require.NotNil(t, view.Grants)
		return view
	}
	initial := status()
	require.Equal(t, "signed_out", initial.Status)
	require.True(t, initial.SignIn)
	require.Empty(t, initial.Grants)
	call("POST", consentPath, `{"source":"vrooli-credits","lifetime_days":1}`, 403)
	start := func(code int) string {
		return call("POST", studioAccount+"/sign-in", `{"email":" Operator@Example.test "}`, code)
	}
	var challenge struct {
		ID string `json:"request_id"`
	}
	require.NoError(t, json.Unmarshal([]byte(start(200)), &challenge))
	require.Regexp(t, signInBinding, challenge.ID)
	confirm := func(code string, want int) string {
		return call("POST", studioAccount+"/confirm", `{"request_id":"`+challenge.ID+`","code":"`+code+`","email":"`+email+`"}`, want)
	}
	require.Contains(t, confirm("123456", 401), "code_invalid")
	require.JSONEq(t, `{"configured":true}`, confirm("002733", 200))
	require.Contains(t, start(409), "already_connected")
	view := status()
	require.Equal(t, "connected", view.Status)
	require.Equal(t, email, view.Identity)
	require.Equal(t, "pro", view.Plan)
	require.NotNil(t, view.Credits)
	require.Zero(t, *view.Credits)
	require.True(t, view.CreditAccess)
	require.True(t, view.Consent)
	require.Len(t, view.Grants, 1)
	rotated, err := client.Resolve(context.Background(), session.Identity, session.Field)
	require.NoError(t, err)
	require.Equal(t, "rotated-fixture", rotated)
	call("POST", consentPath, `{"source":"own-key","lifetime_days":1}`, 403)
	call("POST", consentPath, `{"source":"vrooli-credits","lifetime_days":30}`, 400)
	call("POST", consentPath, `{"source":"vrooli-credits","lifetime_days":1,"subject":"fake"}`, 400)
	call("POST", consentPath, `{"source":"vrooli-credits","lifetime_days":1,"expected_payer":"other","expected_issuer":"`+authority.URL+`"}`, 403)
	require.Contains(t, call("POST", consentPath, `{"source":"vrooli-credits","lifetime_days":1,"expected_payer":"payer","expected_issuer":"`+authority.URL+`"}`, 201), "just-once")
	require.Contains(t, call("POST", consentPath, `{"source":"vrooli-credits","lifetime_days":1}`, 201), "just-once")
	call("DELETE", consentPath+"/C1", "", 204)
	require.Empty(t, status().Grants)
	call("DELETE", "/api/v1/auth/subscription/session", "", 204)
	require.Equal(t, "signed_out", status().Status)
}

func TestAccountDoesNotRelayAnIssuerRedirect(t *testing.T) {
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("received a redirected account request") }))
	defer sink.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, sink.URL, 307) }))
	defer redirect.Close()
	code, _, _ := accountCall(context.Background(), redirect.URL, "/redirection", "POST", "test", map[string]string{"email": "test@example.test"}, nil)
	require.Equal(t, 503, code)
}

func TestLocalActionsDoNotConsultOnlineAccount(t *testing.T) {
	var calls int
	account := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; h.ServeHTTP(w, r) })
	}
	h := PrivacyConsentContextMiddleware(OnlineOnly(account)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})))
	for _, s := range []string{"", "local", "own-key", "vrooli-credits"} {
		r := httptest.NewRequest("POST", "/", nil)
		r.Header.Set("X-Vrooli-AI-Consent-Source", s)
		r.Header.Set("X-Vrooli-AI-Consent-Grant", "receipt")
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	require.Equal(t, 2, calls)
}
