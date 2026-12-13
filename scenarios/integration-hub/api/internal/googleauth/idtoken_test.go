package googleauth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func signedToken(t *testing.T, key *rsa.PrivateKey, claims any) string {
	t.Helper()
	h := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"key"}`))
	b, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	input := h + "." + base64.RawURLEncoding.EncodeToString(b)
	hash := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hash[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestGoogleIdentityVerifierChecksSignatureAudienceNonceAndIdentity(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	attacker, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1900000000, 0)
	nonce := strings.Repeat("n", 43)
	digest := sha256.Sum256([]byte(nonce))
	calls := 0
	transport := exchangeTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != googleJWKS || r.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected key request %s", r.URL)
		}
		jwks := fmt.Sprintf(`{"keys":[{"kid":"key","kty":"RSA","alg":"RS256","n":%q,"e":%q}]}`, base64.RawURLEncoding.EncodeToString(key.N.Bytes()), base64.RawURLEncoding.EncodeToString([]byte{1, 0, 1}))
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(jwks))}, nil
	})
	verifier, err := NewGoogleIDVerifier("client", transport, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	base := map[string]any{"iss": "https://accounts.google.com", "sub": "google-subject", "email": "person@example.test", "email_verified": true, "aud": "client", "iat": now.Unix() - 10, "exp": now.Unix() + 600, "nonce": nonce}
	raw := signedToken(t, key, base)
	got, err := verifier.Verify(context.Background(), raw, digest)
	if err != nil || got.Subject != "google-subject" || got.Email != "person@example.test" || calls != 1 {
		t.Fatalf("verified %+v calls=%d err=%v", got, calls, err)
	}
	cases := map[string]func(map[string]any){"wrong audience": func(c map[string]any) { c["aud"] = "other" }, "multiple audiences": func(c map[string]any) { c["aud"] = []string{"client", "other"} }, "wrong issuer": func(c map[string]any) { c["iss"] = "https://evil.example" }, "wrong nonce": func(c map[string]any) { c["nonce"] = strings.Repeat("x", 43) }, "expired": func(c map[string]any) { c["exp"] = now.Unix() }, "future issued": func(c map[string]any) { c["iat"] = now.Unix() + 1 }, "unverified email": func(c map[string]any) { c["email_verified"] = false }, "wrong presenter": func(c map[string]any) { c["azp"] = "other" }, "subject spoof": func(c map[string]any) { c["user_id"] = "other" }}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			c := make(map[string]any, len(base))
			for k, v := range base {
				c[k] = v
			}
			mutate(c)
			if _, err := verifier.Verify(context.Background(), signedToken(t, key, c), digest); err == nil {
				t.Fatal("invalid token accepted")
			}
		})
	}
	if _, err = verifier.Verify(context.Background(), signedToken(t, attacker, base), digest); err == nil {
		t.Fatal("forged signature accepted")
	}
	badNonce := sha256.Sum256([]byte("different"))
	if _, err = verifier.Verify(context.Background(), raw, badNonce); err == nil {
		t.Fatal("different attempt accepted")
	}
}

func TestClaimsRejectAmbiguousNames(t *testing.T) {
	for _, claims := range []string{`{"nonce":"one","nonce":"two"}`, `{"nonce":"one","Nonce":"two"}`, `{"NONCE":"one"}`, `{"iſſ":"one"}`} {
		if _, err := strictClaims([]byte(claims)); err == nil {
			t.Fatalf("accepted %s", claims)
		}
	}
}
