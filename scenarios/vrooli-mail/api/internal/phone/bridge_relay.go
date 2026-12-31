package phone

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/vrooli/api-core/nodereach"
	sharedsession "github.com/vrooli/api-core/operatorsession"
)

// BridgeRelay is the production Relay: it dispatches the reader verb through
// Vrooli Bridge, which owns node selection, admission, and bounded transport.
//
// It authenticates with the enrolled local operator session when one exists, so
// no long-lived bearer credential is held in the scenario process; a deployment
// that cannot use a local enrollment may supply VROOLI_BRIDGE_API_TOKEN.
type BridgeRelay struct {
	client *nodereach.Client
}

var _ Relay = BridgeRelay{}

// NewBridgeRelay builds a relay client that discovers Bridge by slug and
// authenticates as the enrolled operator.
func NewBridgeRelay() BridgeRelay {
	return BridgeRelay{client: nodereach.New(nodereach.Config{TokenProvider: bridgeOwnerToken})}
}

// NewBridgeRelayWithClient builds a relay over an explicit client, for a caller
// that owns Bridge location and credentials (tests, or an alternate deployment).
func NewBridgeRelayWithClient(client *nodereach.Client) BridgeRelay {
	return BridgeRelay{client: client}
}

// Call dispatches one admitted command to a node and returns its stdout.
func (r BridgeRelay) Call(ctx context.Context, req RelayRequest) (RelayResult, error) {
	if r.client == nil {
		return RelayResult{}, fmt.Errorf("bridge relay is not configured")
	}
	resp, err := r.client.Call(ctx, nodereach.CallRequest{
		NodeID:   req.NodeID,
		Scenario: req.Scenario,
		Command:  req.Command,
		Args:     append([]string(nil), req.Args...),
		Timeout:  req.Timeout,
	})
	if err != nil {
		return RelayResult{}, err
	}
	return RelayResult{
		Outcome:  resp.Outcome.String(),
		ExitCode: resp.ExitCode,
		Data:     resp.Data,
		Route:    "bridge-relay",
	}, nil
}

// bridgeOwnerToken resolves the credential Bridge accepts for this control
// plane: an explicit bearer token when the deployment supplies one, otherwise a
// short-lived session minted from the enrolled local operator.
func bridgeOwnerToken(ctx context.Context) (string, error) {
	if token := strings.TrimSpace(os.Getenv("VROOLI_BRIDGE_API_TOKEN")); token != "" {
		return "Bearer " + token, nil
	}
	store, err := sharedsession.DefaultFileStore()
	if err != nil {
		return "", fmt.Errorf("resolve operator session store: %w", err)
	}
	resolution, err := (sharedsession.LocalResolver{Store: store}).Resolve()
	if err != nil {
		return "", fmt.Errorf("resolve local operator session: %w", err)
	}
	if strings.TrimSpace(resolution.Token) == "" {
		return "", fmt.Errorf("local operator session is empty")
	}
	return sharedsession.LocalSessionScheme + " " + resolution.Token, nil
}
