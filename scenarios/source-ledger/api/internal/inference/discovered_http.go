package inference

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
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
	ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
	endpoint, err := c.Resolve(ctx)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("resolve ai-gateway: %w", err)
	}
	base, err := url.Parse(endpoint)
	if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, fmt.Errorf("invalid ai-gateway address")
	}
	forwarded := req.Clone(req.Context())
	destination := base.JoinPath(req.URL.EscapedPath())
	destination.RawQuery = req.URL.RawQuery
	forwarded.URL = destination
	forwarded.Host = destination.Host
	return c.Client.Do(forwarded)
}
