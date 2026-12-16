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

// InAgentRun reports whether the process runs inside an identified agent run.
func InAgentRun() bool { return strings.TrimSpace(os.Getenv(EnvAgentIdentity)) != "" }

// Resolve returns the explicit administrator token, or else the local owner's:
// the explicit local-owner exchange over the authenticator's socket. The exchange
// is refused inside an identified agent run, so an agent cannot act as the
// operator; it can only be handed an administrator token.
func Resolve(ctx context.Context, explicit string) (string, error) {
	if token := strings.TrimSpace(explicit); token != "" {
		return token, nil
	}
	if InAgentRun() {
		return "", errors.New("local owner exchange is unavailable inside an identified agent run; pass an administrator --access-token")
	}
	login, err := authn.ExchangeLocalMachinePrincipal(ctx)
	if err != nil {
		return "", fmt.Errorf("local owner exchange unavailable: %w", err)
	}
	return login.GetTokens().GetAccessToken(), nil
}
