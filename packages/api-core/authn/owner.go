package authn

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/scopecatalog"
)

const (
	// ownerRole is what scenario-authenticator puts on the token of an
	// administrator, or of the account this computer is linked to, who typed
	// their password. It decides who that is; apps look nothing up.
	ownerRole = "owner"
	// typedPassword is attested only for a person who typed their password. A
	// token exchanged for this computer's own identity, which any program here
	// can ask for, does not carry it.
	typedPassword = "pwd"
	// ownerSignInAudience is the realm's own audience, so that one sign-in
	// serves every app of the installation.
	ownerSignInAudience = "scenario-authenticator:default"
)

// ProvenOwner reports whether this is a verified person who runs this
// installation: the packaged app's local session, a password sign-in by an
// owner, or a Cloudflare Access identity an owner binding grants capability.
// Where a request comes from never counts, and neither does an agent.
func ProvenOwner(p identity.Principal, capability string) bool {
	if !p.IsHuman() || !p.Verified || !p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt) {
		return false
	}
	switch p.Source {
	case identity.SourcePersonalLocal:
		return true
	case identity.SourceScenarioAuthenticator:
		return slices.Contains(p.Roles, ownerRole) && slices.Contains(p.AuthenticationMethods, typedPassword)
	case identity.SourceCloudflareAccess:
		return p.CanonicalSubject != "" && p.CanonicalSubject == p.Subject && scopecatalog.Resolve(p.Scopes, capability)
	}
	return false
}

// WithOwnerSignIn also accepts the installation's one owner sign-in, from a
// bearer or from the shared session cookie, and the owner's Cloudflare Access
// identity on the tunnel address of page, the scenario whose pages people open.
// The packaged desktop app is left alone: its local session is its proof.
func (c Config) WithOwnerSignIn(page string) Config {
	for _, provider := range c.Providers {
		if provider != nil && provider.Source() == identity.SourcePersonalLocal {
			return c
		}
	}
	c = c.WithManagedCloudflare(page)
	providers := append([]Provider(nil), c.Providers...)
	for i, provider := range providers {
		if provider == nil {
			continue
		}
		switch provider.Source() {
		case identity.SourceScenarioAuthenticator:
			if native, ok := provider.(*JWTVerifier); ok {
				cfg := native.cfg
				if cfg.Audience != ownerSignInAudience {
					cfg.AcceptedAudiences = append(append([]string(nil), cfg.AcceptedAudiences...), ownerSignInAudience)
				}
				// Behind Access every request carries its assertion, which is
				// the proof; an older cookie beside it is not weighed against it.
				cfg.CookieYieldsToAccess = true
				if cfg.CookieName == "" {
					cfg.CookieName = scenarioAuthenticatorAccessCookie
				}
				providers[i] = NewJWTVerifier(cfg)
			}
			c.Providers = providers
			return c
		}
	}
	c.Providers = append(providers, NewScenarioAuthenticatorProvider(JWTConfig{Audience: ownerSignInAudience, CookieName: scenarioAuthenticatorAccessCookie, CookieYieldsToAccess: true}))
	return c
}

// SignedInBearer is the Authorization header that carries this request's proof
// to another local app: the one presented, or the session cookie's token.
func SignedInBearer(header http.Header) string {
	if value := strings.TrimSpace(header.Get("Authorization")); value != "" {
		return value
	}
	cookie, err := (&http.Request{Header: header}).Cookie(scenarioAuthenticatorAccessCookie)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return ""
	}
	return "Bearer " + strings.TrimSpace(cookie.Value)
}
