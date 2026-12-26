package authn

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

// ConsumerAccounts authenticates an LPBS customer for selected account-owned
// operations. It cannot establish a local owner, accept delegation, assign
// roles or scopes, or link two providers. Scenario access still requires an
// explicit OwnerBinding through the ordinary provider chain.
func ConsumerAccounts(cache *consumeridentity.Cache, issuer, audience string, accepts func(*http.Request) bool) Config {
	return Config{Providers: []Provider{consumerAccountProvider{cache, issuer, audience, accepts}}}
}

type consumerAccountProvider struct {
	cache            *consumeridentity.Cache
	issuer, audience string
	accepts          func(*http.Request) bool
}

func (p consumerAccountProvider) Source() identity.AuthSource {
	return identity.SourceConsumerAccessToken
}

func (p consumerAccountProvider) VerifyRequest(ctx context.Context, req *http.Request) (identity.Principal, error) {
	deny := func(class identity.FailureClass) (identity.Principal, error) {
		return identity.Principal{}, identity.NewFailure(class, p.Source())
	}
	if p.cache == nil || p.accepts == nil || p.issuer == "" || p.audience == "" {
		return deny(identity.FailureUnavailable)
	}
	if req == nil || req.URL == nil || !p.accepts(req) {
		return deny(identity.FailureMissing)
	}
	if _, ok := identity.PrincipalFromContext(ctx); ok || provenance.FromContext(ctx).IsVerifiedAgent() {
		return deny(identity.FailureConflict)
	}
	for _, key := range []string{"X-Agent-Identity-Token", ConsumerAccessTokenHeader, "Cf-Access-Jwt-Assertion"} {
		if len(req.Header.Values(key)) != 0 {
			return deny(identity.FailureConflict)
		}
	}
	authorization := req.Header.Values("Authorization")
	if len(authorization)+len(req.CookiesNamed("access_token"))+len(req.CookiesNamed("__Host-access_token")) > 1 {
		return deny(identity.FailureConflict)
	}
	if len(authorization) > 0 {
		scheme, token, _ := strings.Cut(authorization[0], " ")
		if !strings.EqualFold(scheme, "Bearer") || token == "" || strings.ContainsAny(token, " \t\r\n") {
			return deny(identity.FailureInvalid)
		}
	}
	raw := consumeridentity.RequestAccessToken(req)
	if raw == "" {
		return deny(identity.FailureMissing)
	}
	claims, err := p.cache.Verify(req, raw)
	if err != nil {
		return deny(consumeridentity.ClassifyRequestError(err))
	}
	if claims.Credit != nil || claims.Issuer != p.issuer || !slices.Contains(claims.Audience, p.audience) ||
		strings.TrimSpace(claims.SessionID) == "" || claims.UserID != claims.Subject || claims.Subject == "" || strings.TrimSpace(claims.Subject) != claims.Subject {
		return deny(identity.FailureInvalid)
	}
	return identity.Principal{
		Kind: identity.ActorHuman, Verified: true, Subject: claims.Subject, ProviderSubject: claims.Subject,
		Source: p.Source(), Sources: []identity.AuthSource{p.Source()}, Issuer: claims.Issuer, Audience: p.audience, ExpiresAt: time.Unix(claims.ExpiresAt, 0),
	}, nil
}
