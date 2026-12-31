package accountsecurity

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
	"testing"
	"time"
)

func TestAuthorizationURLIncludesPKCEStateAndNonce(t *testing.T) {
	client := &OAuthClient{}
	provider, _ := providerByKey(DefaultProviders(), "google")
	raw, err := client.AuthorizationURL(provider, "client-123", "https://app.example.invalid/api/v1/auth/social/google/callback", "state-value", "nonce-value", "challenge-value")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Host != "accounts.google.com" {
		t.Fatalf("authorize host = %q", parsed.Host)
	}
	query := parsed.Query()
	for key, want := range map[string]string{
		"response_type":         "code",
		"client_id":             "client-123",
		"redirect_uri":          "https://app.example.invalid/api/v1/auth/social/google/callback",
		"state":                 "state-value",
		"nonce":                 "nonce-value",
		"code_challenge":        "challenge-value",
		"code_challenge_method": "S256",
	} {
		if got := query.Get(key); got != want {
			t.Fatalf("authorize %s = %q, want %q", key, got, want)
		}
	}
	if query.Get("scope") != "openid email profile" {
		t.Fatalf("authorize scope = %q", query.Get("scope"))
	}
}

func TestExchangeParsesJSONAndFormAndSendsPKCE(t *testing.T) {
	var sawForm url.Values
	var sawBasic bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawBasic = r.Header.Get("Authorization") != ""
		_ = r.ParseForm()
		sawForm = r.PostForm
		if strings.HasSuffix(r.URL.Path, "/form") {
			w.Header().Set("Content-Type", "application/x-www-form-urlencoded")
			_, _ = w.Write([]byte("access_token=form-access&id_token=form-id"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "json-access", "id_token": "json-id"})
	}))
	defer server.Close()

	client := &OAuthClient{HTTP: server.Client()}
	for name, path := range map[string]string{"json": "/token", "form": "/form"} {
		t.Run(name, func(t *testing.T) {
			provider := Provider{Key: "p", Issuer: "https://issuer.invalid", TokenURL: server.URL + path}
			token, err := client.Exchange(context.Background(), provider, "cid", "secret", "the-code", "https://app.invalid/cb", "the-verifier")
			if err != nil {
				t.Fatal(err)
			}
			if token.AccessToken != name+"-access" || token.IDToken != name+"-id" {
				t.Fatalf("token = %+v", token)
			}
			if sawForm.Get("code_verifier") != "the-verifier" || sawForm.Get("code") != "the-code" || sawForm.Get("client_id") != "cid" || sawForm.Get("client_secret") != "secret" {
				t.Fatalf("token request form = %v", sawForm)
			}
			if sawBasic {
				t.Fatal("secret-post provider used HTTP basic")
			}
		})
	}
}

func TestExchangeUsesBasicAuthWhenConfigured(t *testing.T) {
	var user, pass string
	var ok bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok = r.BasicAuth()
		_ = r.ParseForm()
		if r.PostForm.Get("client_secret") != "" {
			t.Error("basic-auth provider also posted its secret")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"a"}`))
	}))
	defer server.Close()

	client := &OAuthClient{HTTP: server.Client()}
	provider := Provider{Key: "x", Issuer: "https://x.com", TokenURL: server.URL, TokenAuthBasic: true}
	if _, err := client.Exchange(context.Background(), provider, "cid", "secret", "code", "https://app.invalid/cb", "verifier"); err != nil {
		t.Fatal(err)
	}
	if !ok || user != "cid" || pass != "secret" {
		t.Fatalf("basic auth = %q/%q ok=%t", user, pass, ok)
	}
}

func TestUserInfoSubjectWalksPathAndNormalizesNumbers(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-token" {
			t.Errorf("authorization header = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":123456789,"data":{"id":"987654321"}}`))
	}))
	defer server.Close()

	client := &OAuthClient{HTTP: server.Client()}
	for name, provider := range map[string]Provider{
		"github": {Key: "github", UserInfoURL: server.URL, UserInfoSubject: []string{"id"}},
		"x":      {Key: "x", UserInfoURL: server.URL, UserInfoSubject: []string{"data", "id"}},
	} {
		t.Run(name, func(t *testing.T) {
			subject, err := client.UserInfoSubject(context.Background(), provider, "access-token")
			if err != nil {
				t.Fatal(err)
			}
			if name == "github" && subject != "123456789" {
				t.Fatalf("github subject = %q", subject)
			}
			if name == "x" && subject != "987654321" {
				t.Fatalf("x subject = %q", subject)
			}
		})
	}
}

func TestParseJWKSRejectsWeakAndNonRSAKeys(t *testing.T) {
	weak, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	strong, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	document := map[string]any{"keys": []map[string]any{
		{"kty": "RSA", "kid": "weak", "alg": "RS256", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(weak.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(weak.E)).Bytes())},
		{"kty": "RSA", "kid": "strong", "alg": "RS256", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(strong.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(strong.E)).Bytes())},
		{"kty": "EC", "kid": "ec", "alg": "ES256", "use": "sig", "n": "AA", "e": "AQAB"},
	}}
	body, _ := json.Marshal(document)
	keys, err := parseJWKS(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 {
		t.Fatalf("accepted %d keys, want 1", len(keys))
	}
	if keys["strong"] == nil || keys["weak"] != nil || keys["ec"] != nil {
		t.Fatalf("key selection = %v", keys)
	}
}

func TestVerifiedSubjectFromUserInfoRejectsBadInput(t *testing.T) {
	now := time.Now().UTC()
	nonce := "0123456789abcdef0123456789abcdef"
	if _, err := verifiedSubjectFromUserInfo("https://issuer.invalid", "aud", "good-subject", nonce, now.Add(time.Minute)); err != nil {
		t.Fatalf("valid subject refused: %v", err)
	}
	for name, subject := range map[string]string{"empty": "", "space": "has space", "control": "bad\x01subject", "long": strings.Repeat("a", 256)} {
		t.Run(name, func(t *testing.T) {
			if _, err := verifiedSubjectFromUserInfo("https://issuer.invalid", "aud", subject, nonce, now.Add(time.Minute)); err == nil {
				t.Fatal("invalid subject accepted")
			}
		})
	}
	if _, err := verifiedSubjectFromUserInfo("https://issuer.invalid", "aud", "subject", "short", now.Add(time.Minute)); err == nil {
		t.Fatal("short nonce accepted")
	}
}
