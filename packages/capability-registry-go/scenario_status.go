package capabilityregistry

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ScenarioStatusChecker probes a resolved scenario health endpoint. It never
// invokes a host control-plane command and bounds URL resolution plus HTTP
// readiness with the caller context and a short default timeout.
type ScenarioStatusChecker struct {
	Scenario string
	Resolve  func(context.Context, string) (string, error)
	Client   *http.Client
	Timeout  time.Duration
}

// ScenarioSlug returns the normalized target observed by this checker.
func (c ScenarioStatusChecker) ScenarioSlug() string { return strings.TrimSpace(c.Scenario) }

func (c ScenarioStatusChecker) Check(ctx context.Context) (Status, string) {
	scenario := strings.TrimSpace(c.Scenario)
	if scenario == "" {
		return StatusUnknown, "scenario URL is not configured"
	}
	if c.Resolve == nil {
		return StatusUnknown, scenario + " URL resolver is not configured"
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = livenessCheckerBudget
	}
	checkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	base, err := c.Resolve(checkCtx, scenario)
	if err != nil {
		return StatusUnknown, fmt.Sprintf("%s URL could not be resolved: %v", scenario, err)
	}
	parsed, err := url.Parse(strings.TrimSpace(base))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return StatusUnknown, scenario + " URL is invalid"
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/health"
	parsed.RawQuery = ""
	parsed.Fragment = ""
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: timeout, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	}
	req, err := http.NewRequestWithContext(checkCtx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return StatusUnknown, scenario + " health URL is invalid"
	}
	resp, err := client.Do(req)
	if err != nil {
		return StatusUnavailable, scenario + " health endpoint is unreachable"
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		return StatusAvailable, scenario + " health endpoint is responding"
	}
	return StatusUnavailable, fmt.Sprintf("%s health endpoint returned HTTP %d", scenario, resp.StatusCode)
}
