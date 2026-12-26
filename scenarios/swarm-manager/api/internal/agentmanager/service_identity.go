package agentmanager

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

const (
	swarmServicePrincipal          = "swarm-manager"
	swarmServiceAudience           = "scenario-authenticator:agent-manager"
	swarmServiceScope              = "agent-manager:write"
	swarmServiceCredentialIdentity = "scenario-authenticator/service-principal/" + swarmServicePrincipal + "/agent-manager"
	swarmServiceCredentialField    = "credential"
	serviceTokenRefreshMargin      = 2 * time.Minute
)

// ServiceTokenSource reads an operator-issued Swarm service principal token.
// A caller proof and this credential are never written to execution records.
type ServiceTokenSource interface {
	Token(context.Context) (string, error)
}

type serviceCreateRunCallerKey struct{}

func withServiceCreateRunCaller(ctx context.Context, token string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, serviceCreateRunCallerKey{}, strings.TrimSpace(token))
}

func serviceCreateRunAuthorization(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	token, ok := ctx.Value(serviceCreateRunCallerKey{}).(string)
	token = strings.TrimSpace(token)
	if !ok || token == "" || strings.ContainsAny(token, " \t\r\n") {
		return "", false
	}
	return "Bearer " + token, true
}

func defaultServiceTokens() *servicetoken.Tokens {
	return newServiceTokens(credentialauthority.ServiceCredential(swarmServiceCredentialIdentity, swarmServiceCredentialField))
}

func newServiceTokens(credential servicetoken.CredentialSource, options ...servicetoken.Option) *servicetoken.Tokens {
	return servicetoken.New(servicetoken.Config{
		Name:          "swarm-manager agent-manager",
		Credential:    credential,
		Expect:        servicetoken.ExpectIdentity(swarmServicePrincipal, swarmServiceAudience, swarmServiceScope),
		RefreshMargin: serviceTokenRefreshMargin,
	}, options...)
}

var errServiceIdentityUnavailable = errors.New("swarm-manager service identity unavailable")
