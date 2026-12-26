package main

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/api-core/cloudflareaccess"
)

func personalBrowserRequest(t *testing.T) *http.Request {
	t.Helper()
	t.Setenv("API_PORT", "18843")
	t.Setenv("UI_PORT", "24834")
	r := httptest.NewRequest("POST", "http://127.0.0.1:18843/", nil)
	r.RemoteAddr = "127.0.0.1:21234"
	r.Header.Set("Origin", "http://localhost:24834")
	r.Header.Set("X-Forwarded-Host", "localhost:24834")
	r.Header.Set("X-Forwarded-For", "::1")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	return r
}

func TestPersonalBrowserChecksEveryHop(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*http.Request)
		want   bool
	}{
		{"local UI", func(*http.Request) {}, true},
		{"direct API", func(r *http.Request) {
			r.Header.Del("X-Forwarded-Host")
			r.Header.Del("X-Forwarded-For")
			r.Header.Set("Origin", "http://"+r.Host)
		}, true},
		{"browser read", func(r *http.Request) { r.Method = "GET"; r.Header.Del("Origin") }, true},
		{"outside peer", func(r *http.Request) { r.RemoteAddr = "192.0.2.1:3333" }, false},
		{"outside via UI", func(r *http.Request) { r.Header.Set("X-Forwarded-For", "192.0.2.1") }, false},
		{"ambiguous relay", func(r *http.Request) { r.Header.Set("X-Forwarded-For", "127.0.0.1, 127.0.0.1") }, false},
		{"missing client", func(r *http.Request) { r.Header.Del("X-Forwarded-For") }, false},
		{"missing origin", func(r *http.Request) { r.Header.Del("Origin") }, false},
		{"different port", func(r *http.Request) { r.Header.Set("Origin", "http://localhost:3333") }, false},
		{"cross site", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, false},
		{"form", func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, false},
		{"rebound host", func(r *http.Request) { r.Host = "outside.test:18843" }, false},
		{"duplicate origin", func(r *http.Request) { r.Header.Add("Origin", "https://outside.test") }, false},
		{"tunnel as local", func(r *http.Request) { r.Header.Set("Cf-Connecting-Ip", "192.0.2.1") }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := personalBrowserRequest(t)
			tc.change(r)
			if personalOriginAllowed(r) != tc.want {
				t.Fatalf("want allowed=%t", tc.want)
			}
		})
	}
}

func TestPersonalTunnelRequiresVerifiedBoundOwner(t *testing.T) {
	r := personalBrowserRequest(t)
	r.Header.Set("X-Forwarded-Host", "vault.example.test")
	r.Header.Set("X-Forwarded-For", "192.0.2.1")
	r.Header.Set("Origin", "https://vault.example.test")
	t.Setenv("VROOLI_AUTH_OWNER_BINDINGS", `[{"source":"cloudflare_access","subject":"owner-1","canonical_subject":"operator","scopes":["secrets-manager:write"]}]`)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	keys := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]string{"kid": "k1", "kty": "RSA", "alg": "RS256", "n": encode(key.N.Bytes()), "e": "AQAB"}}})
	}))
	defer keys.Close()
	const team = "https://team.example.test"
	v, err := cloudflareaccess.NewVerifier(cloudflareaccess.Config{TeamDomain: team, Audience: "vault", JWKSURL: keys.URL})
	if err != nil {
		t.Fatal(err)
	}
	personalAccess.Lock()
	personalAccess.host, personalAccess.verifier, personalAccess.until = "vault.example.test", v, time.Now().Add(time.Minute)
	personalAccess.Unlock()
	t.Cleanup(func() {
		personalAccess.Lock()
		defer personalAccess.Unlock()
		personalAccess.host, personalAccess.verifier, personalAccess.until = "", nil, time.Time{}
	})
	token := func(subject, aud string) string {
		b, err := json.Marshal(map[string]any{"iss": team, "aud": aud, "sub": subject, "email": "test@example.test", "type": "app", "exp": time.Now().Add(time.Minute).Unix(), "iat": time.Now().Unix()})
		if err != nil {
			t.Fatal(err)
		}
		raw := encode([]byte(`{"kid":"k1","alg":"RS256"}`)) + "." + encode(b)
		digest := sha256.Sum256([]byte(raw))
		sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		return raw + "." + encode(sig)
	}
	for _, test := range []struct {
		code string
		want bool
	}{{"", false}, {"fake", false}, {token("visitor", "vault"), false}, {token("owner-1", "other"), false}, {token("owner-1", "vault"), true}} {
		r.Header.Set("Cf-Access-Jwt-Assertion", test.code)
		for _, existing := range []string{"", "Bearer pv-existing-session"} {
			r.Header.Del("Authorization")
			if existing != "" {
				r.Header.Set("Authorization", existing)
			}
			if personalOriginAllowed(r) != test.want || r.Header.Get("Authorization") != existing {
				t.Fatalf("want owner=%v, session present=%v", test.want, existing != "")
			}
		}
	}
	r.Header.Set("Origin", "https://different.example.test")
	if personalOriginAllowed(r) {
		t.Fatal("accepted different site with valid owner proof")
	}
}
