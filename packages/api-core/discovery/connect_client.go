package discovery

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// ScenarioConnectClient uses scenario discovery on each Connect request. The
// resolver caches its lookups and can recover when the service starts after
// its caller or moves to a new port.
type ScenarioConnectClient struct {
	scenario string
	resolve  func(context.Context, string) (string, error)
}

// NewScenarioConnectClient returns the HTTP adapter and the placeholder base
// URL to pass to a generated Connect client. Requests never dial the
// placeholder.
func NewScenarioConnectClient(scenario string) (ScenarioConnectClient, string) {
	return ScenarioConnectClient{scenario: scenario}, "http://scenario.invalid"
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
	directed.URL.RawQuery = req.URL.RawQuery
	directed.URL.ForceQuery = req.URL.ForceQuery
	directed.Host = ""
	return http.DefaultClient.Do(directed)
}
