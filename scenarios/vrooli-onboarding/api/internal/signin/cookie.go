package signin

import (
	"context"
	"net/http"
	"strings"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

// cookieProvider preserves api-core's provider verification
// while adding the same-origin cookie issued by the onboarding AuthService.
// Browser cookies are only used when the request has no explicit header.
type cookieProvider struct {
	provider authn.Provider
}

func (p cookieProvider) Source() identity.AuthSource {
	return p.provider.Source()
}

func (p cookieProvider) VerifyRequest(ctx context.Context, req *http.Request) (identity.Principal, error) {
	if p.provider == nil || req == nil {
		return identity.Principal{}, identity.NewFailure(identity.FailureUnavailable, identity.SourceScenarioAuthenticator)
	}
	if strings.TrimSpace(req.Header.Get("Authorization")) != "" {
		return p.provider.VerifyRequest(ctx, req)
	}
	for _, cookieName := range []string{accessTokenCookie, "vrooli_access_token", "gct_access_token"} {
		cookie, err := req.Cookie(cookieName)
		if err != nil || strings.TrimSpace(cookie.Value) == "" {
			continue
		}
		cloned := req.Clone(ctx)
		cloned.Header = req.Header.Clone()
		cloned.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cookie.Value))
		return p.provider.VerifyRequest(ctx, cloned)
	}
	return p.provider.VerifyRequest(ctx, req)
}

func withCookies(providers []authn.Provider) []authn.Provider {
	result := make([]authn.Provider, 0, len(providers))
	for _, provider := range providers {
		if provider != nil && provider.Source() == identity.SourceScenarioAuthenticator {
			provider = cookieProvider{provider: provider}
		}
		result = append(result, provider)
	}
	return result
}
