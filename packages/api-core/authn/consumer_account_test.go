package authn

import (
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/identity"
)

func TestConsumerAccountIsScopedAndCannotBecomeAnOwner(t *testing.T) {
	const issuer, audience = "https://issuer.invalid", "scenario:gateway"
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := consumeridentity.NewSigner("test", key, issuer, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: signer.KeyID, Key: &key.PublicKey}).JWKS()
	if err != nil {
		t.Fatal(err)
	}
	cache := consumeridentity.NewCache(issuer, 0, time.Hour, func(*http.Request) ([]byte, error) { return keys, nil })
	allows := func(r *http.Request) bool { return r.URL.Path == "/account" }
	config := ConsumerAccounts(cache, issuer, audience, allows)
	request := func(change func(*consumeridentity.Claims)) *http.Request {
		claims := consumeridentity.Claims{Subject: "user", UserID: "user", SessionID: "session", Audience: consumeridentity.Audience{"scenario:other", audience}}
		if change != nil {
			change(&claims)
		}
		token, _, err := signer.Sign(claims)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodGet, "/account", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		return req
	}
	valid := request(nil)
	p, err := config.Authenticate(t.Context(), valid)
	if err != nil || !p.IsHuman() || p.Subject != "user" || p.Audience != audience || p.CanonicalSubject != "" || p.Owner != "" || p.Grant != nil || len(p.Roles)+len(p.Scopes) > 0 {
		t.Fatal("expected a verified account without local authority")
	}
	refused := func(name string, c Config, r *http.Request) {
		t.Helper()
		if p, err := c.Authenticate(r.Context(), r); err == nil || p.IsVerified() {
			t.Errorf("accepted %s", name)
		}
	}
	refused("unbound consumer by default", Config{Providers: []Provider{consumeridentity.NewRequestProvider(cache)}}, valid)
	refused("wrong issuer", ConsumerAccounts(cache, "https://other.invalid", audience, allows), valid)
	bound := config
	bound.OwnerBindings = []OwnerBinding{{Subject: "user", CanonicalSubject: "owner", Source: p.Source, Scopes: []string{"admin"}}}
	refused("owner binding", bound, valid)
	mixed := config
	mixed.Providers = append(mixed.Providers, consumeridentity.NewRequestProvider(cache))
	refused("mixed identity providers", mixed, valid)
	refused("existing verified principal", config, valid.WithContext(identity.WithPrincipal(valid.Context(), p)))
	for name, change := range map[string]func(*consumeridentity.Claims){
		"old session without audience": func(c *consumeridentity.Claims) { c.Audience = nil },
		"wrong audience":               func(c *consumeridentity.Claims) { c.Audience = consumeridentity.Audience{"scenario:Gateway"} },
		"credit assertion":             func(c *consumeridentity.Claims) { c.Credit = &consumeridentity.CreditAssertion{Audience: audience} },
		"missing session":              func(c *consumeridentity.Claims) { c.SessionID = "" },
		"conflicting subject":          func(c *consumeridentity.Claims) { c.UserID = "other" },
	} {
		refused(name, config, request(change))
	}
	for _, header := range []string{"Authorization", ConsumerAccessTokenHeader, "Cf-Access-Jwt-Assertion", "X-Agent-Identity-Token"} {
		r := valid.Clone(t.Context())
		r.Header.Add(header, "other")
		refused("conflicting "+header, config, r)
	}
	valid.AddCookie(&http.Cookie{Name: "access_token", Value: "other"})
	refused("cookie and bearer", config, valid)
}
