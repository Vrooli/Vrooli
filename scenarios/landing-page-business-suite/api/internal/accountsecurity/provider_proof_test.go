package accountsecurity

import (
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestProviderProof(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	svc := NewService(Options{Now: func() time.Time { return now }})
	generate := func() *rsa.PrivateKey {
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	old, next := generate(), generate()
	trust := ProviderTrust{Issuer: "https://issuer.invalid", ClientID: "website", Keys: map[string]*rsa.PublicKey{"one": &old.PublicKey}}
	nonce := rand.Text()
	issue := func(key *rsa.PrivateKey, kid string, method jwt.SigningMethod, overrides jwt.MapClaims) string {
		claims := jwt.MapClaims{"iss": trust.Issuer, "sub": "stable", "aud": trust.ClientID, "iat": now.Unix(), "exp": now.Add(time.Minute).Unix(), "nonce": nonce}
		for k, v := range overrides {
			if v == nil {
				delete(claims, k)
			} else {
				claims[k] = v
			}
		}
		token := jwt.NewWithClaims(method, claims)
		token.Header["kid"] = kid
		raw, err := token.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	check := func(raw string, ok bool) {
		t.Helper()
		verified, err := svc.VerifyProviderSubject(trust, raw, nonce)
		if ok {
			if err != nil || verified.subject != "stable" {
				t.Fatal("valid proof refused")
			}
		} else if !errors.Is(err, ErrSubjectUnavailable) || verified != (VerifiedSubject{}) {
			t.Fatal("unexpected proof accepted")
		}
	}
	first := issue(old, "one", jwt.SigningMethodRS256, nil)
	second := issue(next, "two", jwt.SigningMethodRS256, nil)
	check(first, true)
	check(second, false)
	check(issue(next, "one", jwt.SigningMethodRS256, nil), false)
	check(issue(old, "one", jwt.SigningMethodRS512, nil), false)
	for name, claims := range map[string]jwt.MapClaims{
		"issuer": {"iss": "https://wrong.invalid"}, "audience": {"aud": "other"}, "extra audience": {"aud": []string{"website", "untrusted"}},
		"authorized party": {"azp": "other"}, "nonce": {"nonce": rand.Text()}, "missing nonce": {"nonce": nil},
		"expired": {"exp": now.Unix()}, "missing expiry": {"exp": nil}, "missing issue": {"iat": nil}, "future": {"iat": now.Add(time.Hour).Unix()},
		"not active": {"nbf": now.Add(time.Minute).Unix()}, "email only": {"sub": nil, "email": "a@example.invalid"},
	} {
		t.Run(name, func(t *testing.T) {
			raw := issue(old, "one", jwt.SigningMethodRS256, claims)
			if _, err := svc.VerifyProviderSubject(trust, raw, nonce); !errors.Is(err, ErrSubjectUnavailable) {
				t.Fatal("invalid proof accepted")
			}
		})
	}
	trust.Keys = map[string]*rsa.PublicKey{"two": &next.PublicKey}
	check(first, false)
	check(second, true)
}
