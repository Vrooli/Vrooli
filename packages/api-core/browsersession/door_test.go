package browsersession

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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
)

// signer stands in for scenario-authenticator: it signs what a sign-in or a
// renewal issues and publishes the key.
type signer struct {
	key  *rsa.PrivateKey
	jwks *httptest.Server
	role string
	// made is whether there is an account; reset is the proof a new password
	// arrived with.
	made  bool
	reset string
}

func (s *signer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		_, _ = fmt.Fprintf(w, `{"has_account":%v}`, s.made)
		return
	}
	s.reset = r.Header.Get("X-Vrooli-Local-Session")
	_, _ = fmt.Fprint(w, `{"email":"o@example.test"}`)
}

func (s *signer) Register(context.Context, *connect.Request[accountsv1.RegisterRequest]) (*connect.Response[accountsv1.RegisterResponse], error) {
	s.made = true
	return connect.NewResponse(&accountsv1.RegisterResponse{}), nil
}

func (s *signer) token(lifetime time.Duration) string {
	encode := func(v any) string {
		raw, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	input := encode(map[string]string{"alg": "RS256", "kid": "k", "typ": "JWT"}) + "." + encode(map[string]any{
		"sub": "o", "iss": "scenario-authenticator", "aud": "scenario-authenticator:default",
		"exp": time.Now().Add(lifetime).Unix(), "roles": []string{s.role}, "amr": []string{"pwd"},
	})
	sum := sha256.Sum256([]byte(input))
	signature, _ := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, sum[:])
	return input + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func (s *signer) pair() *accountsv1.TokenPair {
	return &accountsv1.TokenPair{AccessToken: s.token(time.Hour), RefreshToken: "refresh"}
}

func (s *signer) Login(_ context.Context, r *connect.Request[accountsv1.LoginRequest]) (*connect.Response[accountsv1.LoginResponse], error) {
	switch {
	case r.Msg.GetResource() != "":
		return nil, errors.New("the owner signs in to the installation, not to one app")
	case r.Msg.GetPassword() != "right":
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("no"))
	case r.Msg.GetEmail() == "mfa@example.test" && r.Msg.GetTotpCode() == "":
		return connect.NewResponse(&accountsv1.LoginResponse{MfaRequired: true, MfaChallenge: "c"}), nil
	}
	return connect.NewResponse(&accountsv1.LoginResponse{Tokens: s.pair()}), nil
}

func (s *signer) Refresh(context.Context, *connect.Request[accountsv1.RefreshRequest]) (*connect.Response[accountsv1.RefreshResponse], error) {
	return connect.NewResponse(&accountsv1.RefreshResponse{Tokens: s.pair()}), nil
}

func (s *signer) Logout(context.Context, *connect.Request[accountsv1.LogoutRequest]) (*connect.Response[accountsv1.LogoutResponse], error) {
	return connect.NewResponse(&accountsv1.LogoutResponse{}), nil
}

func door(t *testing.T) (*Door, *signer) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	s := &signer{key: key, role: "owner"}
	s.jwks = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"keys":[{"kid":"k","kty":"RSA","alg":"RS256","n":%q,"e":"AQAB"}]}`, base64.RawURLEncoding.EncodeToString(key.N.Bytes()))
	}))
	t.Cleanup(s.jwks.Close)
	d := NewDoor(authn.Config{Providers: []authn.Provider{authn.NewScenarioAuthenticatorProvider(authn.JWTConfig{JWKSURL: s.jwks.URL})}}.WithOwnerSignIn("system-monitor"), "compute-manager:write")
	s.made = true
	authenticator := httptest.NewServer(s)
	t.Cleanup(authenticator.Close)
	d.Authenticator = func(context.Context) (string, error) { return authenticator.URL, nil }
	d.Edge.Accounts = func(context.Context) (Accounts, error) { return s, nil }
	return d, s
}

// knock is one request from a browser that holds jar.
func knock(t *testing.T, d *Door, method, action, body string, jar map[string]string) (State, int) {
	t.Helper()
	r := httptest.NewRequest(method, DoorPath+action, strings.NewReader(body))
	if method == http.MethodPost {
		r.Header.Set("Content-Type", "application/json")
	}
	for name, value := range jar {
		r.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	w := httptest.NewRecorder()
	d.ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(jar, c.Name)
		} else {
			jar[c.Name] = c.Value
		}
	}
	var state State
	_ = json.Unmarshal(w.Body.Bytes(), &state)
	if strings.Contains(w.Body.String(), "eyJ") {
		t.Fatal("a token reached the page")
	}
	return state, w.Code
}

func TestDoorProvesTheOwnerOnceAndRenewsAnExpiredSignIn(t *testing.T) {
	d, s := door(t)
	jar := map[string]string{}
	if got, _ := knock(t, d, "GET", "session", "", jar); got.State != SignedOut {
		t.Fatalf("before signing in: %+v", got)
	}
	if got, code := knock(t, d, "POST", "sign-in", `{"email":"o@example.test","password":"wrong"}`, jar); got.State != SignedOut || code != http.StatusUnauthorized || len(jar) != 0 {
		t.Fatalf("wrong password: %d %+v", code, got)
	}
	if got, _ := knock(t, d, "POST", "sign-in", `{"email":"o@example.test","password":"right"}`, jar); got.State != Proven || got.By != "sign_in" || got.ExpiresAt == nil {
		t.Fatalf("sign-in: %+v", got)
	}
	// The access token runs out while a review is on screen.
	jar[AccessCookie] = s.token(-time.Minute)
	if got, _ := knock(t, d, "GET", "session", "", jar); got.State != SignedOut {
		t.Fatalf("an expired sign-in proves nothing: %+v", got)
	}
	if got, _ := knock(t, d, "POST", "session", "{}", jar); got.State != Proven {
		t.Fatalf("renewal: %+v", got)
	}
	knock(t, d, "POST", "sign-out", "{}", jar)
	if got, _ := knock(t, d, "POST", "session", "{}", jar); got.State != SignedOut || len(jar) != 0 {
		t.Fatalf("after signing out: %+v", got)
	}
}

func TestDoorSaysWhyThereIsNoProof(t *testing.T) {
	d, s := door(t)
	jar := map[string]string{}
	if got, _ := knock(t, d, "POST", "sign-in", `{"email":"mfa@example.test","password":"right"}`, jar); got.State != CodeNeeded || got.Challenge != "c" || len(jar) != 0 {
		t.Fatalf("second factor: %+v", got)
	}
	s.role = "user"
	if got, _ := knock(t, d, "POST", "sign-in", `{"email":"u@example.test","password":"right"}`, jar); got.State != NotOwner {
		t.Fatalf("another account: %+v", got)
	}
	d.Edge.Accounts = func(context.Context) (Accounts, error) { return nil, errors.New("stopped") }
	if got, code := knock(t, d, "POST", "sign-in", `{"email":"o@example.test","password":"right"}`, map[string]string{}); got.State != Unavailable || code != http.StatusServiceUnavailable {
		t.Fatalf("sign-in app stopped: %d %+v", code, got)
	}
	d.Authenticator = func(context.Context) (string, error) { return "", errors.New("stopped") }
	if got, _ := knock(t, d, "GET", "session", "", map[string]string{}); got.State != Unavailable {
		t.Fatalf("nothing answers: %+v", got)
	}
}

func TestDoorLeavesNobodyStuck(t *testing.T) {
	d, s := door(t)
	s.made = false
	jar := map[string]string{}
	if got, _ := knock(t, d, "GET", "session", "", jar); got.State != NoAccount {
		t.Fatalf("a new installation: %+v", got)
	}
	if got, _ := knock(t, d, "POST", "account", `{"email":"o@example.test","password":"right"}`, jar); got.State != Proven {
		t.Fatalf("making the first account: %+v", got)
	}
	if got, code := knock(t, d, "POST", "account", `{"email":"p@example.test","password":"right"}`, map[string]string{}); code != http.StatusConflict || got.Forgot == "" {
		t.Fatalf("a second first account: %d %+v", code, got)
	}
	// Being on this computer, or holding the old sign-in, sets no new password.
	for _, holds := range []map[string]string{{}, jar} {
		if _, code := knock(t, d, "POST", "password", `{"password":"N3wPassword"}`, holds); code != http.StatusForbidden {
			t.Fatalf("a new password without another proof: %d", code)
		}
	}
	d.Auth = authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken("desktop")}}
	r := httptest.NewRequest(http.MethodPost, DoorPath+"password", strings.NewReader(`{"password":"N3wPassword"}`))
	r.Host, r.RemoteAddr = "127.0.0.1", "127.0.0.1:5000"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Vrooli-Local-Session", "desktop")
	w := httptest.NewRecorder()
	d.ServeHTTP(w, r)
	if w.Code != http.StatusOK || s.reset != "desktop" || !strings.Contains(w.Body.String(), "o@example.test") {
		t.Fatalf("from the desktop app: %d %s", w.Code, w.Body)
	}
}

func TestDoorRefusesAgentsAndFormsFromOtherSites(t *testing.T) {
	d, _ := door(t)
	for name, header := range map[string][2]string{"agent": {"X-Agent-Identity-Token", "a"}, "form": {"Content-Type", "text/plain"}} {
		r := httptest.NewRequest(http.MethodPost, DoorPath+"sign-in", strings.NewReader(`{"email":"o@example.test","password":"right"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(header[0], header[1])
		w := httptest.NewRecorder()
		d.ServeHTTP(w, r)
		if w.Code < 400 || len(w.Result().Cookies()) != 0 {
			t.Errorf("%s signed in: %d", name, w.Code)
		}
	}
}
