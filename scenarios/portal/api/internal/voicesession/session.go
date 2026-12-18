// Package voicesession binds Portal's browser voice ingress to an active
// Portal-scoped account session issued by scenario-authenticator.
package voicesession

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
	accounts "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts/accounts_v1connect"
)

const (
	Resource   = "portal"
	Audience   = "scenario-authenticator:portal"
	Path       = "/api/v1/portal/voice"
	cookieName = "portal_voice_session"
)

func RequiresAccount(mode string) bool {
	return mode != "" && mode != "personal_local"
}

func Cookie(tokens *accounts.TokenPair) *http.Cookie {
	if tokens.GetAudience() != Audience || tokens.GetAccessToken() == "" ||
		!tokens.GetAccessTokenExpiresAt().IsValid() || !tokens.GetAccessTokenExpiresAt().AsTime().After(time.Now()) {
		return nil
	}
	cookie := sessionCookie()
	cookie.Value = tokens.GetAccessToken()
	return cookie
}

func ClearCookie() *http.Cookie {
	cookie := sessionCookie()
	cookie.MaxAge = -1
	return cookie
}

func sessionCookie() *http.Cookie {
	return &http.Cookie{
		Name: cookieName, Path: Path, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	}
}

type Validator interface {
	Validate(context.Context, *connect.Request[accounts.ValidateRequest]) (*connect.Response[accounts.ValidateResponse], error)
}

func Authenticator() Validator {
	client, base := discovery.NewScenarioConnectClient("scenario-authenticator")
	return accounts_v1connect.NewAccountsServiceClient(client, base, connect.WithReadMaxBytes(64<<10))
}

// WithCookie adds the voice cookie as a credential source for the configured
// native provider while preserving normal bearer and edge authentication.
func WithCookie(config authn.Config, owner Validator) authn.Config {
	config.Providers = slices.Clone(config.Providers)
	for i, provider := range config.Providers {
		if provider != nil && provider.Source() == identity.SourceScenarioAuthenticator {
			config.Providers[i] = sessionProvider{Provider: provider, owner: owner}
		}
	}
	return config
}

type sessionProvider struct {
	authn.Provider
	owner Validator
}

func (p sessionProvider) VerifyRequest(ctx context.Context, r *http.Request) (identity.Principal, error) {
	if r == nil {
		return p.Provider.VerifyRequest(ctx, r)
	}
	cookie, err := r.Cookie(cookieName)
	if err != nil || len(r.Header.Values("Authorization")) != 0 {
		return p.Provider.VerifyRequest(ctx, r)
	}
	denied := identity.NewFailure(identity.FailureInvalid, p.Source())
	if cookie.Value == "" || strings.ContainsAny(cookie.Value, " \t\r\n") {
		return identity.Principal{}, denied
	}
	credential := r.Clone(ctx)
	credential.Header.Set("Authorization", "Bearer "+cookie.Value)
	principal, err := p.Provider.VerifyRequest(ctx, credential)
	if err != nil {
		return identity.Principal{}, err
	}
	// Check the issuing session on every cookie admission. A late refresh
	// response may reach a browser after logout revoked its access family.
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	response, err := p.owner.Validate(ctx, connect.NewRequest(&accounts.ValidateRequest{AccessToken: cookie.Value}))
	if err != nil {
		return identity.Principal{}, identity.NewFailure(identity.FailureUnavailable, p.Source())
	}
	if !response.Msg.GetValid() || response.Msg.GetAudience() != Audience || response.Msg.GetUserId() != principal.Subject {
		return identity.Principal{}, denied
	}
	return principal, nil
}
