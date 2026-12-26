package authn

import (
	"context"
	"net/http"
	"strings"

	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/identity"
)

// ConsumerAccessTokenHeader carries an LPBS consumer token on a channel that
// cannot be confused with scenario-authenticator or service bearer tokens.
const ConsumerAccessTokenHeader = "X-Vrooli-Consumer-Access-Token"

// NewConsumerAccessTokenProvider verifies LPBS human access tokens using the
// issuer's published signing keys. It grants no scopes; callers must add any
// scenario authority through an exact OwnerBinding.
func NewConsumerAccessTokenProvider(issuer string) Provider {
	issuer = strings.TrimSpace(issuer)
	if issuer == "" {
		issuer = "https://vrooli.com"
	}
	cache := consumeridentity.NewScenarioCache(issuer, "landing-page-business-suite")
	return consumerAccessTokenProvider{delegate: consumeridentity.NewRequestProvider(cache)}
}

type consumerAccessTokenProvider struct {
	delegate *consumeridentity.RequestProvider
}

func (p consumerAccessTokenProvider) Source() identity.AuthSource {
	return identity.SourceConsumerAccessToken
}

func (p consumerAccessTokenProvider) VerifyRequest(ctx context.Context, req *http.Request) (identity.Principal, error) {
	if p.delegate == nil || req == nil {
		return identity.Principal{}, identity.NewFailure(identity.FailureUnavailable, identity.SourceConsumerAccessToken)
	}
	values := req.Header.Values(ConsumerAccessTokenHeader)
	if len(values) == 0 {
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, identity.SourceConsumerAccessToken)
	}
	if len(values) != 1 || strings.TrimSpace(values[0]) == "" || strings.ContainsAny(values[0], " \t\r\n") {
		return identity.Principal{}, identity.NewFailure(identity.FailureInvalid, identity.SourceConsumerAccessToken)
	}
	adapted := req.Clone(ctx)
	adapted.Header = req.Header.Clone()
	adapted.Header.Del(ConsumerAccessTokenHeader)
	adapted.Header.Set("Authorization", "Bearer "+strings.TrimSpace(values[0]))
	return p.delegate.VerifyRequest(ctx, adapted)
}
