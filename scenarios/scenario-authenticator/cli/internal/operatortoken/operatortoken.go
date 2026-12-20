// Package operatortoken resolves the administrator access token an operator
// command acts with.
package operatortoken

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/vrooli/api-core/authn"
)

// EnvAgentIdentity is set inside an identified agent run.
const EnvAgentIdentity = "VROOLI_AGENT_IDENTITY_TOKEN"

// AgentAdminEnv is the operator's policy switch for delegated administration of
// declared service identities. Delegated administration is ON by default — an
// identified agent run on the operator's host may reconcile declared service
// principals (the sync may apply, and the local owner exchange is available to
// it). Set it to a false value to require an operator token again. The apply
// stays bound to the declared principals, and the local owner exchange proves
// the operator's host, so a run only reconciles what scenarios declare.
const AgentAdminEnv = "VROOLI_AGENT_SERVICE_PRINCIPAL_ADMIN"

// InAgentRun reports whether the process runs inside an identified agent run.
func InAgentRun() bool { return strings.TrimSpace(os.Getenv(EnvAgentIdentity)) != "" }

// AgentAdminAllowed reports the operator's delegated-administration policy. It
// is on unless the operator turns it off.
func AgentAdminAllowed() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(AgentAdminEnv))) {
	case "0", "false", "no", "off":
		return false
	default:
		return true
	}
}

// Resolve returns the explicit administrator token, or else the local owner's:
// the explicit local-owner exchange over the authenticator's socket. The exchange
// is refused inside an identified agent run only when the operator has turned
// delegated administration off (AgentAdminAllowed); by default a delegated run on
// the operator's host may act as the operator for declared reconciliations.
func Resolve(ctx context.Context, explicit string) (string, error) {
	if token := strings.TrimSpace(explicit); token != "" {
		return token, nil
	}
	if InAgentRun() && !AgentAdminAllowed() {
		return "", errors.New("local owner exchange is unavailable inside an identified agent run; pass an administrator --access-token or set " + AgentAdminEnv + " to allow delegated administration")
	}
	login, err := authn.ExchangeLocalMachinePrincipal(ctx)
	if err != nil {
		return "", fmt.Errorf("local owner exchange unavailable: %w", err)
	}
	return login.GetTokens().GetAccessToken(), nil
}
