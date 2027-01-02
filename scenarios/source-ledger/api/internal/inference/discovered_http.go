package inference

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
)

// GatewayPlaceholder supplies the fixed procedure paths to generated Connect
// clients. DiscoveredHTTP replaces its authority before sending requests.
const GatewayPlaceholder = "http://ai-gateway.invalid"

type DiscoveredHTTP struct {
	Client  connect.HTTPClient
	Resolve func(context.Context) (string, error)
}

func (c DiscoveredHTTP) Do(req *http.Request) (*http.Response, error) {
	if database.IsTestMode(req.Context()) {
		return nil, fmt.Errorf("live inference is unavailable in a leased ledger; use an isolated fixture")
	}
	client := discovery.NewScenarioConnectClientWithResolver("ai-gateway", func(ctx context.Context, scenario string) (string, error) {
		resolve := c.Resolve
		if resolve == nil {
			return discovery.ResolveScenarioURLDefault(ctx, scenario)
		}
		resolveCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		return resolve(resolveCtx)
	}, c.Client)
	return client.Do(req)
}
