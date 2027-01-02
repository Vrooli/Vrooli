package discovery

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// ScenarioConnectClient uses scenario discovery on each Connect request. The
// resolver caches its lookups and can recover when the service starts after
// its caller or moves to a new port.
type ScenarioConnectClient struct {
	scenario string
	resolve  func(context.Context, string) (string, error)
	client   HTTPDoer
}

// HTTPDoer is the request delivery contract used by ScenarioConnectClient.
type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// NewScenarioConnectClient returns the HTTP adapter and the placeholder base
// URL to pass to a generated Connect client. Requests never dial the
// placeholder.
func NewScenarioConnectClient(scenario string) (ScenarioConnectClient, string) {
	return NewScenarioConnectClientWithResolver(scenario, nil, nil), "http://scenario.invalid"
}

// NewScenarioConnectClientWithResolver constructs the same canonical scenario
// transport with injectable discovery and HTTP delivery for owner tests and
// specialized clients. A nil resolver or client uses the production defaults.
func NewScenarioConnectClientWithResolver(
	scenario string,
	resolve func(context.Context, string) (string, error),
	client HTTPDoer,
) ScenarioConnectClient {
	return ScenarioConnectClient{scenario: scenario, resolve: resolve, client: client}
}

func (c ScenarioConnectClient) Do(req *http.Request) (*http.Response, error) {
	resolve := c.resolve
	if resolve == nil {
		resolve = ResolveScenarioURLDefault
	}
	base, err := resolve(req.Context(), c.scenario)
	if err != nil {
		return nil, fmt.Errorf("discover %s: %w", c.scenario, err)
	}
	origin, err := url.Parse(base)
	if err != nil || origin.Host == "" || (origin.Scheme != "http" && origin.Scheme != "https") ||
		origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" {
		return nil, fmt.Errorf("invalid network address for %s", c.scenario)
	}
	directed := req.Clone(req.Context())
	directed.URL = origin.JoinPath(req.URL.EscapedPath())
	// URL.JoinPath cleans the joined path but, when the origin has no path,
	// leaves Path relative. net/http then sends an invalid origin-form request
	// target ("service/Method" instead of "/service/Method").
	if !strings.HasPrefix(directed.URL.Path, "/") {
		directed.URL.Path = "/" + directed.URL.Path
		if directed.URL.RawPath != "" {
			directed.URL.RawPath = "/" + directed.URL.RawPath
		}
	}
	directed.URL.RawQuery = req.URL.RawQuery
	directed.URL.ForceQuery = req.URL.ForceQuery
	// Connect's request carries its placeholder host explicitly; keep the
	// resolved URL and HTTP Host aligned for the local service hop.
	directed.Host = origin.Host
	client := c.client
	if client == nil {
		client = http.DefaultClient
	}
	return client.Do(directed)
}
