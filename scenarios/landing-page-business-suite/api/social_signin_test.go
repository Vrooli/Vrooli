package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/mux"

	"landing-page-business-suite-api/internal/accountsecurity"
	"landing-page-business-suite-api/internal/administration"
	"landing-page-business-suite-api/internal/businessaccount"
	"landing-page-business-suite-api/internal/emaildelivery"
)

// mockIdentityProvider is a fake authorization server. It signs ID tokens for
// an OIDC provider and serves a userinfo document for an OAuth2 provider, so
// the same flow can be proven for both subject sources without contacting a
// live provider.
type mockIdentityProvider struct {
	mu      sync.Mutex
	key     *rsa.PrivateKey
	subject string
	nonce   string
	server  *httptest.Server
}

func newMockIdentityProvider(t *testing.T, issuer, clientID string) *mockIdentityProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	mock := &mockIdentityProvider{key: key}
	mock.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/jwks"):
			exponent := big.NewInt(int64(key.PublicKey.E)).Bytes()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]any{{
				"kty": "RSA", "kid": "mock-key", "alg": "RS256", "use": "sig",
				"n": base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
				"e": base64.RawURLEncoding.EncodeToString(exponent),
			}}})
		case strings.HasSuffix(r.URL.Path, "/token"):
			mock.mu.Lock()
			subject, nonce := mock.subject, mock.nonce
			mock.mu.Unlock()
			claims := jwt.MapClaims{
				"iss": issuer, "aud": clientID, "sub": subject, "nonce": nonce,
				"iat": time.Now().Unix(), "exp": time.Now().Add(5 * time.Minute).Unix(),
			}
			token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
			token.Header["kid"] = "mock-key"
			signed, err := token.SignedString(key)
			if err != nil {
				t.Errorf("sign id token: %v", err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "mock-access", "id_token": signed})
		case strings.HasSuffix(r.URL.Path, "/userinfo"):
			mock.mu.Lock()
			subject := mock.subject
			mock.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":` + subject + `}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(mock.server.Close)
	return mock
}

func (m *mockIdentityProvider) issue(subject, nonce string) {
	m.mu.Lock()
	m.subject, m.nonce = subject, nonce
	m.mu.Unlock()
}

// socialTestApp builds a minimal server that mounts the real auth routes,
// including the social sign-in flow, against a real database.
type socialTestApp struct {
	app        *Server
	auth       *administration.UserAuthService
	server     *httptest.Server
	client     *http.Client
	mockGoogle *mockIdentityProvider
}

func newSocialTestApp(t *testing.T, configured map[string]bool) *socialTestApp {
	t.Helper()
	t.Setenv("PUBLIC_BASE_URL", "https://app.example.invalid")
	t.Setenv("EMAIL_FROM_ADDRESS", "account@example.invalid")
	db := setupTestDB(t)
	auth := administration.NewUserAuthService(administration.UserAuthServiceOptions{
		Store: db, JWTIssuer: "test", BaseURL: "https://app.example.invalid/auth/verify",
	})
	mockGoogle := newMockIdentityProvider(t, "https://accounts.google.com", "google-client")

	google := accountsecurity.Provider{
		Key: "google", DisplayName: "Google", Issuer: "https://accounts.google.com",
		AuthorizeURL: mockGoogle.server.URL + "/authorize", TokenURL: mockGoogle.server.URL + "/token",
		JWKSURL: mockGoogle.server.URL + "/jwks", Scopes: []string{"openid", "email"},
		ClientIDField: "google-client-id", ClientSecretField: "google-client-secret",
	}
	github := accountsecurity.Provider{
		Key: "github", DisplayName: "GitHub", Issuer: "https://github.com",
		AuthorizeURL: mockGoogle.server.URL + "/authorize", TokenURL: mockGoogle.server.URL + "/token",
		UserInfoURL: mockGoogle.server.URL + "/userinfo", UserInfoSubject: []string{"id"},
		Scopes: []string{"read:user"}, ClientIDField: "github-client-id", ClientSecretField: "github-client-secret",
	}

	service := accountsecurity.NewService(accountsecurity.Options{
		Store: db, Auth: auth, ReauthMaxAge: 15 * time.Minute,
		LinkNotice: providerLinkNotice(&EmailService{mailer: &emaildelivery.Mailer{DB: db}}, "https://accounts.example.invalid"),
	})
	social := accountsecurity.NewSocialSignIn(accountsecurity.SocialOptions{
		Service:       service,
		Auth:          auth,
		Store:         db,
		Providers:     []accountsecurity.Provider{google, github},
		HTTP:          mockGoogle.server.Client(),
		PublicBaseURL: "https://app.example.invalid",
		Credentials: func(_ context.Context, field string) (string, bool) {
			switch field {
			case "google-client-id":
				return "google-client", configured["google"]
			case "google-client-secret":
				return "google-secret", configured["google"]
			case "github-client-id":
				return "github-client", configured["github"]
			case "github-client-secret":
				return "github-secret", configured["github"]
			}
			return "", false
		},
	})

	app := setupMinimalAuthServer(t, auth)
	app.db = db
	app.businessAccounts = businessaccount.NewSQLRepository(db)
	app.magicLinkLimiter = NewRateLimiter(5, 15*time.Minute)
	app.authThrottle = administration.NewAuthThrottle(db)
	app.socialSignIn = social
	app.router = mux.NewRouter()
	registerAuthRoutes(app)

	server := httptest.NewServer(sameOriginGuard(app.router))
	t.Cleanup(server.Close)
	client := server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &socialTestApp{app: app, auth: auth, server: server, client: client, mockGoogle: mockGoogle}
}

func (a *socialTestApp) seedRecentCustomer(t *testing.T, email string) (userID, sessionID, token string) {
	t.Helper()
	db := a.app.db
	if err := db.QueryRow(`INSERT INTO users(email,email_verified) VALUES($1,true) RETURNING id`, email).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`INSERT INTO user_sessions(user_id,refresh_token_hash,authenticated_at,expires_at,absolute_expires_at,auth_method,verification_method)
		VALUES($1,$2,NOW(),NOW()+interval '1 hour',NOW()+interval '90 days','email_code','email_code') RETURNING id`, userID, "hash-"+userID).Scan(&sessionID); err != nil {
		t.Fatal(err)
	}
	token, _, err := a.auth.GenerateAccessToken(userID, email, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	return userID, sessionID, token
}

func (a *socialTestApp) get(t *testing.T, path string, cookies ...*http.Cookie) (*http.Response, string) {
	t.Helper()
	return a.do(t, http.MethodGet, path, cookies...)
}

func (a *socialTestApp) do(t *testing.T, method, path string, cookies ...*http.Cookie) (*http.Response, string) {
	t.Helper()
	request, err := http.NewRequest(method, a.server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response, err := a.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var body strings.Builder
	buffer := make([]byte, 4096)
	for {
		n, err := response.Body.Read(buffer)
		body.Write(buffer[:n])
		if err != nil {
			break
		}
	}
	return response, body.String()
}

func attemptCookieFrom(t *testing.T, response *http.Response) *http.Cookie {
	t.Helper()
	for _, cookie := range response.Cookies() {
		if strings.Contains(cookie.Name, "social_attempt") {
			return cookie
		}
	}
	t.Fatal("attempt cookie was not set")
	return nil
}

func stateNonceFromLocation(t *testing.T, response *http.Response) (string, string) {
	t.Helper()
	location := response.Header.Get("Location")
	parsed, err := url.Parse(location)
	if err != nil {
		t.Fatalf("parse authorize location: %v", err)
	}
	state, nonce := parsed.Query().Get("state"), parsed.Query().Get("nonce")
	if state == "" || nonce == "" {
		t.Fatalf("authorize location missing state/nonce: %s", location)
	}
	return state, nonce
}

func TestSocialSignInLinksThenSignsIn(t *testing.T) {
	app := newSocialTestApp(t, map[string]bool{"google": true})
	userID, _, token := app.seedRecentCustomer(t, "buyer@example.invalid")

	// 1. A signed-in customer starts a link.
	start, startBody := app.get(t, "/api/v1/auth/social/google/start?next=%2Faccount%2Fsecurity", &http.Cookie{Name: "access_token", Value: token})
	if start.StatusCode != http.StatusFound {
		t.Fatalf("link start status = %d body=%s", start.StatusCode, startBody)
	}
	cookie := attemptCookieFrom(t, start)
	state, nonce := stateNonceFromLocation(t, start)
	app.mockGoogle.issue("google-subject-1", nonce)

	// 2. The provider redirects back; the link is recorded.
	callback, _ := app.get(t, "/api/v1/auth/social/google/callback?state="+url.QueryEscape(state)+"&code=code-1", cookie)
	if callback.StatusCode != http.StatusFound || callback.Header.Get("Location") != "https://app.example.invalid/account/security" {
		t.Fatalf("link callback = %d %q", callback.StatusCode, callback.Header.Get("Location"))
	}
	var linked string
	if err := app.app.db.QueryRow(`SELECT user_id FROM customer_provider_subjects WHERE issuer=$1 AND subject=$2`, "https://accounts.google.com", "google-subject-1").Scan(&linked); err != nil {
		t.Fatalf("link not recorded: %v", err)
	}
	if linked != userID {
		t.Fatalf("link owner = %q, want %q", linked, userID)
	}

	// 3. A fresh browser signs in with the linked provider, no email step.
	start, _ = app.get(t, "/api/v1/auth/social/google/start")
	if start.StatusCode != http.StatusFound {
		t.Fatalf("sign-in start status = %d", start.StatusCode)
	}
	cookie = attemptCookieFrom(t, start)
	state, nonce = stateNonceFromLocation(t, start)
	app.mockGoogle.issue("google-subject-1", nonce)

	callback, _ = app.get(t, "/api/v1/auth/social/google/callback?state="+url.QueryEscape(state)+"&code=code-2", cookie)
	if callback.StatusCode != http.StatusFound || callback.Header.Get("Location") != "https://app.example.invalid/account" {
		t.Fatalf("sign-in callback = %d %q", callback.StatusCode, callback.Header.Get("Location"))
	}
	var sessionCookie *http.Cookie
	for _, c := range callback.Cookies() {
		if c.Name == "access_token" {
			sessionCookie = c
		}
	}
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Fatal("sign-in did not set a session cookie")
	}

	// 4. The issued session is a real, usable customer session.
	me, body := app.get(t, "/api/v1/auth/me", sessionCookie)
	if me.StatusCode != http.StatusOK || !strings.Contains(body, "buyer@example.invalid") {
		t.Fatalf("me = %d %s", me.StatusCode, body)
	}

	// 5. Replaying the consumed callback is refused, not silently accepted.
	replay, _ := app.get(t, "/api/v1/auth/social/google/callback?state="+url.QueryEscape(state)+"&code=code-2", cookie)
	if replay.Header.Get("Location") != "https://app.example.invalid/auth/login?social_error=expired" {
		t.Fatalf("replay redirect = %q", replay.Header.Get("Location"))
	}
}

func TestSocialSignInRefusesUnlinkedSubjectAndUnconfiguredProvider(t *testing.T) {
	app := newSocialTestApp(t, map[string]bool{"google": true, "github": false})

	// An unconfigured provider is never offered and refuses a direct start.
	providers, body := app.get(t, "/api/v1/auth/social/providers")
	if providers.StatusCode != http.StatusOK {
		t.Fatalf("providers status = %d", providers.StatusCode)
	}
	if !strings.Contains(body, `"key":"google"`) || !strings.Contains(body, `"key":"github"`) {
		t.Fatalf("providers body = %s", body)
	}
	if !strings.Contains(body, `"display_name":"GitHub","configured":false`) {
		t.Fatalf("github should report configured=false: %s", body)
	}
	blocked, _ := app.get(t, "/api/v1/auth/social/github/start")
	if blocked.StatusCode != http.StatusConflict {
		t.Fatalf("unconfigured start status = %d", blocked.StatusCode)
	}

	// A verified subject that is not linked does not create an account.
	start, _ := app.get(t, "/api/v1/auth/social/google/start")
	cookie := attemptCookieFrom(t, start)
	state, nonce := stateNonceFromLocation(t, start)
	app.mockGoogle.issue("stranger-subject", nonce)
	callback, _ := app.get(t, "/api/v1/auth/social/google/callback?state="+url.QueryEscape(state)+"&code=code", cookie)
	if callback.Header.Get("Location") != "https://app.example.invalid/auth/login?social_error=not_linked" {
		t.Fatalf("unlinked redirect = %q", callback.Header.Get("Location"))
	}
	var users int
	if err := app.app.db.QueryRow(`SELECT count(*) FROM users`).Scan(&users); err != nil || users != 0 {
		t.Fatalf("an unlinked sign-in created a user: count=%d err=%v", users, err)
	}
}

func TestSocialSignInUserInfoProviderLinks(t *testing.T) {
	app := newSocialTestApp(t, map[string]bool{"github": true})
	userID, _, token := app.seedRecentCustomer(t, "dev@example.invalid")

	start, startBody := app.get(t, "/api/v1/auth/social/github/start?next=%2Faccount%2Fsecurity", &http.Cookie{Name: "access_token", Value: token})
	if start.StatusCode != http.StatusFound {
		t.Fatalf("github link start status = %d body=%s", start.StatusCode, startBody)
	}
	cookie := attemptCookieFrom(t, start)
	state, nonce := stateNonceFromLocation(t, start)
	// GitHub has no ID token: the subject comes from the authenticated profile.
	app.mockGoogle.issue("424242", nonce)

	callback, _ := app.get(t, "/api/v1/auth/social/github/callback?state="+url.QueryEscape(state)+"&code=code", cookie)
	if callback.StatusCode != http.StatusFound {
		t.Fatalf("github callback status = %d", callback.StatusCode)
	}
	var linked string
	if err := app.app.db.QueryRow(`SELECT user_id FROM customer_provider_subjects WHERE issuer=$1 AND subject=$2`, "https://github.com", "424242").Scan(&linked); err != nil {
		t.Fatalf("github link not recorded: %v", err)
	}
	if linked != userID {
		t.Fatalf("github link owner = %q", linked)
	}
}

func TestSocialSignInCallbackRequiresMatchingBrowserBinding(t *testing.T) {
	app := newSocialTestApp(t, map[string]bool{"google": true})
	app.seedRecentCustomer(t, "buyer@example.invalid")

	start, _ := app.get(t, "/api/v1/auth/social/google/start")
	state, nonce := stateNonceFromLocation(t, start)
	app.mockGoogle.issue("google-subject-1", nonce)

	// The callback without the attempt cookie is refused (login-CSRF guard).
	callback, _ := app.get(t, "/api/v1/auth/social/google/callback?state="+url.QueryEscape(state)+"&code=code")
	if callback.Header.Get("Location") != "https://app.example.invalid/auth/login?social_error=expired" {
		t.Fatalf("missing binding redirect = %q", callback.Header.Get("Location"))
	}
}

// The account page starts a link with a POST so it can read the authorize URL
// and handle a "verify your identity first" response in place.
func TestSocialSignInStartPostReturnsAuthorizeURL(t *testing.T) {
	app := newSocialTestApp(t, map[string]bool{"google": true})
	_, _, token := app.seedRecentCustomer(t, "buyer@example.invalid")

	response, body := app.do(t, http.MethodPost, "/api/v1/auth/social/google/start?next=%2Faccount%2Fsecurity", &http.Cookie{Name: "access_token", Value: token})
	if response.StatusCode != http.StatusOK {
		t.Fatalf("post start status = %d body=%s", response.StatusCode, body)
	}
	var payload struct {
		AuthorizeURL string `json:"authorize_url"`
	}
	decodeJSONResponse(t, []byte(body), &payload)
	if !strings.Contains(payload.AuthorizeURL, "/authorize?") || !strings.Contains(payload.AuthorizeURL, "code_challenge=") {
		t.Fatalf("authorize_url = %q", payload.AuthorizeURL)
	}
	if attemptCookieFrom(t, response) == nil {
		t.Fatal("post start did not bind the attempt cookie")
	}
}
