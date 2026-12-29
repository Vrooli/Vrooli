package authn

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
)

func TestProvenOwnerCountsOnlyAPersonWhoRunsThisInstallation(t *testing.T) {
	later := time.Now().Add(time.Hour)
	signIn := identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "o", Source: identity.SourceScenarioAuthenticator,
		Roles: []string{"owner"}, AuthenticationMethods: []string{"pwd"}, ExpiresAt: later}
	access := identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "o", CanonicalSubject: "o", Source: identity.SourceCloudflareAccess,
		Scopes: []string{"compute-manager:write"}, ExpiresAt: later}
	change := func(p identity.Principal, edit func(*identity.Principal)) identity.Principal {
		edit(&p)
		return p
	}
	for name, c := range map[string]struct {
		p    identity.Principal
		want bool
	}{
		"the packaged app":                {identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "o", Source: identity.SourcePersonalLocal}, true},
		"the owner's sign-in":             {signIn, true},
		"the owner through Access":        {access, true},
		"a token had without a password":  {change(signIn, func(p *identity.Principal) { p.AuthenticationMethods = nil }), false},
		"another account":                 {change(signIn, func(p *identity.Principal) { p.Roles = []string{"admin"} }), false},
		"an expired sign-in":              {change(signIn, func(p *identity.Principal) { p.ExpiresAt = time.Now().Add(-time.Second) }), false},
		"an unverified person":            {change(signIn, func(p *identity.Principal) { p.Verified = false }), false},
		"an agent":                        {change(signIn, func(p *identity.Principal) { p.Kind = identity.ActorAgent }), false},
		"a service":                       {change(signIn, func(p *identity.Principal) { p.Kind = identity.ActorService }), false},
		"Access bound to nobody":          {change(access, func(p *identity.Principal) { p.CanonicalSubject = "" }), false},
		"Access without the grant":        {change(access, func(p *identity.Principal) { p.Scopes = nil }), false},
		"a UI opened with no sign-in":     {change(signIn, func(p *identity.Principal) { p.Source = identity.SourceUIFailOpen }), false},
		"a token another app was granted": {change(signIn, func(p *identity.Principal) { p.Source = identity.SourceConsumerAccessToken }), false},
		"nobody":                          {identity.Principal{}, false},
	} {
		if got := ProvenOwner(c.p, "compute-manager:write"); got != c.want {
			t.Errorf("%s: proven = %v, want %v", name, got, c.want)
		}
	}
}

func TestOneOwnerSignInIsAcceptedAndRelayedByAnotherApp(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(jwksHandler(key))
	defer server.Close()
	// An app set up for its own audience, as System Monitor is.
	app := Config{Providers: []Provider{NewScenarioAuthenticatorProvider(JWTConfig{Audience: "scenario-authenticator:system-monitor", JWKSURL: server.URL}), accessNobody{}}}.WithOwnerSignIn("system-monitor")
	token := func(roles []string, methods []string, expires time.Duration) string {
		claims := map[string]any{"sub": "o", "iss": "scenario-authenticator", "aud": "scenario-authenticator:default",
			"exp": time.Now().Add(expires).Unix(), "roles": roles}
		if methods != nil {
			claims["amr"] = methods
		}
		return signJWT(t, key, claims)
	}
	relay := func(raw string, header http.Header) (string, error) {
		r := httptest.NewRequest(http.MethodPost, "/p.S/Rent", nil)
		for name, values := range header {
			r.Header[name] = values
		}
		r.AddCookie(&http.Cookie{Name: "vrooli_access_token", Value: raw})
		client, err := app.LocalClientFor(r, "compute-manager", "/p.S/Rent", "compute-manager:write",
			func(context.Context, string) (string, error) { return "http://127.0.0.1:1", nil })
		if err != nil {
			return "", err
		}
		return client.token, nil
	}

	owner := token([]string{"owner"}, []string{"pwd"}, time.Hour)
	if got, err := relay(owner, nil); err != nil || got != "Bearer "+owner {
		t.Fatalf("owner's cookie: %q, %v", got, err)
	}
	// Behind Cloudflare Access the assertion is the proof that is passed on,
	// whatever cookie the phone still holds.
	for _, cookie := range []string{owner, token([]string{"owner"}, []string{"pwd"}, -time.Minute)} {
		if got, err := relay(cookie, http.Header{"Cf-Access-Jwt-Assertion": {"assertion"}}); err != nil || got != "assertion" {
			t.Fatalf("behind Access: %q, %v", got, err)
		}
	}
	if _, err := relay(token([]string{"owner"}, nil, time.Hour), nil); !errors.Is(err, ErrCapability) {
		t.Fatalf("a token had without a password: %v", err)
	}
	if _, err := relay(token([]string{"user"}, []string{"pwd"}, time.Hour), nil); !errors.Is(err, ErrCapability) {
		t.Fatalf("another account: %v", err)
	}
	if _, err := relay(token([]string{"owner"}, []string{"pwd"}, -time.Minute), nil); !errors.Is(err, ErrHumanRequired) {
		t.Fatalf("an expired sign-in: %v", err)
	}
	if _, err := relay(owner, http.Header{"X-Agent-Identity-Token": {"a"}}); !errors.Is(err, ErrHumanRequired) {
		t.Fatalf("an agent: %v", err)
	}
}

func TestOwnerSignInLeavesThePackagedAppAlone(t *testing.T) {
	packaged := Config{Providers: []Provider{NewPersonalLocalProvider("session", "owner")}}
	if got := packaged.WithOwnerSignIn("system-monitor"); len(got.Providers) != 1 {
		t.Fatalf("providers = %d", len(got.Providers))
	}
	if got := (Config{}).WithOwnerSignIn("system-monitor"); len(got.Providers) != 2 || got.Providers[1].Source() != identity.SourceScenarioAuthenticator {
		t.Fatalf("an app with no sign-in of its own gets none: %+v", got.Providers)
	}
}

// accessNobody stands for the tunnel's verifier on a request without it.
type accessNobody struct{}

func (accessNobody) Source() identity.AuthSource { return identity.SourceCloudflareAccess }
func (accessNobody) VerifyRequest(_ context.Context, r *http.Request) (identity.Principal, error) {
	if r.Header.Get("Cf-Access-Jwt-Assertion") == "" {
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, identity.SourceCloudflareAccess)
	}
	return identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "o", CanonicalSubject: "o", Source: identity.SourceCloudflareAccess, Scopes: []string{"*"}}, nil
}
