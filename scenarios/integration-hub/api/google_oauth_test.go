package main

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

type oauthFixture struct {
	starts, completes, cancels int
	owner, state, code         string
	result                     googleauth.CallbackResult
	err                        error
}

func (f *oauthFixture) Start(_ context.Context, owner, profile string) (googleauth.StartResult, error) {
	f.starts++
	f.owner = owner
	return googleauth.StartResult{AttemptID: "attempt", AuthorizationURL: "https://accounts.google.com/test", ExpiresAt: time.Unix(1900000000, 0)}, f.err
}
func (f *oauthFixture) Complete(_ context.Context, owner, state, code string) (googleauth.CallbackResult, error) {
	f.completes++
	f.owner = owner
	f.state = state
	f.code = code
	return f.result, f.err
}
func (f *oauthFixture) Cancel(_ context.Context, owner, state string) error {
	f.cancels++
	f.owner = owner
	f.state = state
	return f.err
}
func TestOAuthRoutesRequireOwnerAndRejectAmbiguousCallbacks(t *testing.T) {
	fixture := &oauthFixture{result: googleauth.CallbackResult{CandidateID: "candidate"}}
	start := googleStartHandler(fixture)
	callback := googleCallbackHandler(fixture)
	req := httptest.NewRequest(http.MethodPost, "/google/oauth/start", strings.NewReader(`{"profile_id":"work"}`))
	w := httptest.NewRecorder()
	start.ServeHTTP(w, req)
	if w.Code != 403 || fixture.starts != 0 {
		t.Fatalf("anonymous %d", w.Code)
	}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Issuer: "issuer", Verified: true, ExpiresAt: time.Now().Add(time.Hour)}
	send := func(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r = r.WithContext(identity.WithPrincipal(r.Context(), p))
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		return out
	}
	w = send(start, http.MethodPost, "/google/oauth/start", `{"profile_id":"work","owner":"attacker"}`)
	if w.Code != 400 || fixture.starts != 0 {
		t.Fatalf("untrusted owner %d", w.Code)
	}
	w = send(start, http.MethodPost, "/google/oauth/start", `{"profile_id":"work"}`)
	if w.Code != 200 || fixture.owner != "owner" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("start %d %s", w.Code, w.Body.String())
	}
	for _, path := range []string{"/google/oauth/callback?state=x&state=y&code=z", "/google/oauth/callback?state=x&code=z&error=denied", "/google/oauth/callback?state=x"} {
		if out := send(callback, http.MethodGet, path, ""); out.Code != 400 {
			t.Fatalf("ambiguous callback %s: %d", path, out.Code)
		}
	}
	w = send(callback, http.MethodGet, "/google/oauth/callback?state=state-value&code=code-value", "")
	if w.Code != 200 || fixture.completes != 1 || fixture.owner != "owner" || fixture.state != "state-value" || fixture.code != "code-value" || !strings.Contains(w.Body.String(), `"selection_required":true`) || strings.Contains(w.Body.String(), "code-value") || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("callback %d %s", w.Code, w.Body.String())
	}
	w = send(callback, http.MethodGet, "/google/oauth/callback?state=state-value&error=access_denied", "")
	if w.Code != 400 || fixture.cancels != 1 {
		t.Fatalf("cancel %d", w.Code)
	}
	fixture.result = googleauth.CallbackResult{CandidateID: "candidate", CleanupPending: true}
	fixture.err = googleauth.ErrVerifierCleanup
	w = send(callback, http.MethodGet, "/google/oauth/callback?state=state-value&code=code-value", "")
	if w.Code != 202 || !strings.Contains(w.Body.String(), `"cleanup_pending":true`) {
		t.Fatalf("cleanup status %d %s", w.Code, w.Body.String())
	}
	fixture.err = errors.New("provider detail secret")
	w = send(callback, http.MethodGet, "/google/oauth/callback?state=state-value&code=code-value", "")
	if w.Code != 400 || strings.Contains(w.Body.String(), "secret") {
		t.Fatalf("leaked error %d %s", w.Code, w.Body.String())
	}
}

func TestOAuthRoutesStageSyntheticCandidateWithoutConnectingMailbox(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: filepath.Join(t.TempDir(), "attempts.db"), MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = database.EnsureSchemas(ctx, db.Primary(), database.SchemaProviderFunc(googleauth.Schema)); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(filepath.Join(t.TempDir(), "connections.json"))
	if err != nil {
		t.Fatal(err)
	}
	credentials := &candidateCredentials{}
	profiles := googleProfiles{store: store, credentials: credentials}
	if err = profiles.Put("owner", "desktop", googleauth.DesktopClient, "client", "http://127.0.0.1:4444/callback"); err != nil {
		t.Fatal(err)
	}
	authority, err := credentialauthority.OpenEncryptedFile(filepath.Join(t.TempDir(), "test.keyring"), "synthetic long enough passphrase")
	if err != nil {
		t.Fatal(err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var token string
	transport := oauthRoundTrip(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.String() {
		case "https://oauth2.googleapis.com/token":
			body = fmt.Sprintf(`{"access_token":"test-access","refresh_token":"test-refresh","token_type":"Bearer","expires_in":3600,"id_token":%q,"scope":"openid https://www.googleapis.com/auth/gmail.readonly"}`, token)
		case "https://www.googleapis.com/oauth2/v3/certs":
			body = fmt.Sprintf(`{"keys":[{"kid":"key","kty":"RSA","alg":"RS256","n":%q,"e":%q}]}`, base64.RawURLEncoding.EncodeToString(key.N.Bytes()), base64.RawURLEncoding.EncodeToString([]byte{1, 0, 1}))
		default:
			t.Fatalf("unexpected destination %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	oauth := &googleOAuth{db: db, store: store, credentials: credentials, authority: func() (*credentialauthority.Authority, error) { return authority, nil }, transport: transport, now: func() time.Time { return now }, verifiers: &googleauth.GoogleVerifierFactory{Transport: transport, Now: func() time.Time { return now }}}
	principal := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Issuer: "issuer", Verified: true, ExpiresAt: time.Now().Add(time.Hour)}
	invoke := func(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		return out
	}
	started := invoke(googleStartHandler(oauth), http.MethodPost, "/google/oauth/start", `{"profile_id":"desktop"}`)
	if started.Code != 200 {
		t.Fatalf("start %d %s", started.Code, started.Body.String())
	}
	var start struct {
		AuthorizationURL string `json:"authorization_url"`
		AttemptID        string `json:"attempt_id"`
	}
	if err = json.Unmarshal(started.Body.Bytes(), &start); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(start.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{"iss": "https://accounts.google.com", "sub": "google-sub", "email": "fixture@example.test", "email_verified": true, "aud": "client", "iat": now.Unix() - 1, "exp": now.Unix() + 600, "nonce": u.Query().Get("nonce")})
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"key"}`))
	encoded := header + "." + base64.RawURLEncoding.EncodeToString(payload)
	hash := sha256.Sum256([]byte(encoded))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hash[:])
	if err != nil {
		t.Fatal(err)
	}
	token = encoded + "." + base64.RawURLEncoding.EncodeToString(signature)
	callbackURL := "/google/oauth/callback?state=" + url.QueryEscape(u.Query().Get("state")) + "&code=synthetic-code"
	result := invoke(googleCallbackHandler(oauth), http.MethodGet, callbackURL, "")
	if result.Code != 200 || !strings.Contains(result.Body.String(), start.AttemptID) {
		t.Fatalf("callback %d %s", result.Code, result.Body.String())
	}
	if len(store.data.Connections) != 0 || store.data.GoogleCandidates[googleCandidateKey("owner", start.AttemptID)].Status != "pending_selection" {
		t.Fatal("candidate did not remain pending")
	}
	replay := invoke(googleCallbackHandler(oauth), http.MethodGet, callbackURL, "")
	if replay.Code != 400 {
		t.Fatalf("replay %d", replay.Code)
	}
}

type oauthRoundTrip func(*http.Request) (*http.Response, error)

func (f oauthRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type sendOAuthFixture struct {
	oauthFixture
	sendStarts   int
	reauthStarts int
	reauthSend   bool
}

func (f *sendOAuthFixture) Reauthorize(_ context.Context, owner, profile string, allowSend bool) (googleauth.StartResult, error) {
	f.reauthStarts++
	f.reauthSend = allowSend
	f.owner = owner
	return googleauth.StartResult{AttemptID: "reauth", AuthorizationURL: "https://accounts.google.com/test", ExpiresAt: time.Now().Add(time.Minute)}, nil
}

func (f *sendOAuthFixture) StartWithSend(_ context.Context, owner, profile string) (googleauth.StartResult, error) {
	f.sendStarts++
	f.owner = owner
	return googleauth.StartResult{AttemptID: "send-attempt", AuthorizationURL: "https://accounts.google.com/test", ExpiresAt: time.Now().Add(time.Minute)}, nil
}
func TestGoogleStartSendScopeRequiresExplicitIndependentOwner(t *testing.T) {
	f := &sendOAuthFixture{}
	h := googleStartHandler(f)
	human := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true, ExpiresAt: time.Now().Add(time.Hour)}
	invoke := func(p identity.Principal, body string) int {
		req := httptest.NewRequest("POST", "/google/oauth/start", strings.NewReader(body))
		req = req.WithContext(identity.WithPrincipal(req.Context(), p))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code
	}
	if code := invoke(human, `{"profile_id":"work"}`); code != 200 || f.starts != 1 || f.sendStarts != 0 {
		t.Fatalf("default %d read=%d send=%d", code, f.starts, f.sendStarts)
	}
	plain := httptest.NewRequest("POST", "/google/oauth/start", strings.NewReader(`{"profile_id":"work","request_send_access":true}`))
	plain = plain.WithContext(identity.WithPrincipal(plain.Context(), human))
	plain.Header.Set("Content-Type", "text/plain")
	refused := httptest.NewRecorder()
	h.ServeHTTP(refused, plain)
	if refused.Code != http.StatusUnsupportedMediaType || f.sendStarts != 0 {
		t.Fatalf("non-JSON send request: %d", refused.Code)
	}
	plain = httptest.NewRequest("POST", "/google/oauth/start", strings.NewReader(`{"profile_id":"work","reauthorize":true}`))
	plain = plain.WithContext(identity.WithPrincipal(plain.Context(), human))
	plain.Header.Set("Content-Type", "text/plain")
	refused = httptest.NewRecorder()
	h.ServeHTTP(refused, plain)
	if refused.Code != http.StatusUnsupportedMediaType || f.reauthStarts != 0 {
		t.Fatalf("non-JSON reauthorization: %d", refused.Code)
	}
	if code := invoke(human, `{"profile_id":"work","request_send_access":true}`); code != 200 || f.sendStarts != 1 {
		t.Fatalf("explicit %d send=%d", code, f.sendStarts)
	}
	if code := invoke(human, `{"profile_id":"work","reauthorize":true}`); code != 200 || f.reauthStarts != 1 || f.reauthSend {
		t.Fatalf("read-only reauthorization: %d %+v", code, f)
	}
	if code := invoke(human, `{"profile_id":"work","reauthorize":true,"request_send_access":true}`); code != 200 || f.reauthStarts != 2 || !f.reauthSend {
		t.Fatalf("send reauthorization: %d %+v", code, f)
	}
	agent := human
	agent.Kind = identity.ActorAgent
	if code := invoke(agent, `{"profile_id":"work","request_send_access":true}`); code != 403 || f.sendStarts != 1 {
		t.Fatalf("agent %d send=%d", code, f.sendStarts)
	}
	if code := invoke(agent, `{"profile_id":"work","reauthorize":true}`); code != 403 || f.reauthStarts != 2 {
		t.Fatalf("agent reauthorization: %d", code)
	}
}

type modifyOAuthFixture struct {
	oauthFixture
	calls                     int
	send, modify, reauthorize bool
}

func (f *modifyOAuthFixture) StartWithPermissions(_ context.Context, owner, profile string, send, modify, reauthorize bool) (googleauth.StartResult, error) {
	f.calls++
	f.owner = owner
	f.send, f.modify, f.reauthorize = send, modify, reauthorize
	return googleauth.StartResult{AttemptID: "attempt", AuthorizationURL: "https://accounts.google.com/test", ExpiresAt: time.Now().Add(time.Minute)}, nil
}
func TestGoogleStartModifyRequiresExplicitOwner(t *testing.T) {
	f := &modifyOAuthFixture{}
	handler := googleStartHandler(f)
	human := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true, ExpiresAt: time.Now().Add(time.Hour)}
	invoke := func(p identity.Principal, contentType, body string) int {
		req := httptest.NewRequest("POST", "/google/oauth/start", strings.NewReader(body))
		req = req.WithContext(identity.WithPrincipal(req.Context(), p))
		req.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w.Code
	}
	body := `{"profile_id":"work","request_modify_access":true,"request_send_access":true,"reauthorize":true}`
	agent := human
	agent.Kind = identity.ActorAgent
	if code := invoke(agent, "application/json", body); code != 403 || f.calls != 0 {
		t.Fatalf("agent %d calls=%d", code, f.calls)
	}
	if code := invoke(human, "text/plain", body); code != 415 || f.calls != 0 {
		t.Fatalf("content-type %d calls=%d", code, f.calls)
	}
	if code := invoke(human, "application/json", body); code != 200 || f.calls != 1 || !f.send || !f.modify || !f.reauthorize || f.owner != "owner" {
		t.Fatalf("request %d %+v", code, f)
	}
}
