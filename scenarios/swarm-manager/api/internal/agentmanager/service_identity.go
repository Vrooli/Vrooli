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
	swarmServiceCredentialIdentity = "scenario-authenticator/service-principal/swarm-manager/agent-manager"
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
	return servicetoken.New(servicetoken.Config{
		Name:          "swarm-manager agent-manager",
		Credential:    credentialauthority.ServiceCredential(swarmServiceCredentialIdentity, swarmServiceCredentialField),
		RefreshMargin: serviceTokenRefreshMargin,
	})
}

var errServiceIdentityUnavailable = errors.New("swarm-manager service identity unavailable")
