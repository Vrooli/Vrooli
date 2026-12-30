// Package landing verifies anonymous cold-load evidence from Performance Health.
// Only the first reviewed scenario route or the exact page bound to a fresh
// agent session can be selected. No browser state or caller headers are sent.
package landing

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliutil"
	lighthouse "github.com/vrooli/vrooli/packages/proto/gen/go/performance-health/v1/lighthouse"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/performance-health/v1/lighthouse/lighthouse_v1connect"
)

type Auditor = rpc.LighthouseServiceClient

const (
	anonymousLoadBudget = 90 * time.Second
	reviewedPageBudget  = 35 * time.Second
)

func localAuditorClient() *http.Client {
	return &http.Client{
		Transport:     localhttp.NewTransport(localhttp.ScenarioNamespace("performance-health"), false),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       anonymousLoadBudget,
	}
}

func LocalAuditor() Auditor {
	return rpc.NewLighthouseServiceClient(localAuditorClient(), localhttp.BaseURL, connect.WithReadMaxBytes(64<<10))
}

var (
	scenarioName = regexp.MustCompile("^[a-z0-9]+(-[a-z0-9]+)*(@[a-z0-9]+(-[a-z0-9]+)*)?$")
	routePath    = regexp.MustCompile("^/[a-zA-Z0-9_.~/-]*$")
)

type Route struct {
	Scenario    string `json:"scenario"`
	Path        string `json:"path"`
	reviewedURL string
}

func OpeningRoute(scenario, route string) (Route, bool) {
	if len(scenario) > 160 || !scenarioName.MatchString(scenario) || len(route) > 1024 || !routePath.MatchString(route) || path.Clean(route) != route {
		return Route{}, false
	}
	slug := cliutil.BareScenarioName(scenario)
	target := localhttp.ScenarioNamespace(slug)
	// No shadow fallback to another variant, including a live scenario.
	if len(target) > 160 || !scenarioName.MatchString(target) || (scenario != slug && scenario != target) || cliutil.ResolveShadowTarget(scenario) != target {
		return Route{}, false
	}
	return Route{Scenario: target, Path: route}, true
}

func localPath(raw string) string {
	if len(raw) > 1060 {
		return ""
	}
	host, suffix, slash := strings.Cut(strings.TrimPrefix(raw, "http://"), "/")
	if !slash {
		return ""
	}
	origin, err := discovery.ParseHTTPOrigin("http://" + host)
	if err != nil || origin.Port() == "" || origin.Port()[0] == '0' || origin.Host != net.JoinHostPort(origin.Hostname(), origin.Port()) || !slices.Contains([]string{"127.0.0.1", "localhost", "::1"}, origin.Hostname()) || origin.String()+"/"+suffix != raw {
		return ""
	}
	return "/" + suffix
}

// CurrentPage requires the driver-reported page, never caller-supplied input.
// Performance Health independently binds it to the discovered UI before launch.
func CurrentPage(scenario, currentURL string) (Route, bool) {
	r, ok := OpeningRoute(scenario, localPath(currentURL))
	if !ok {
		return Route{}, false
	}
	r.reviewedURL = currentURL
	return r, true
}

type Scores struct {
	Scenario      string  `json:"scenario"`
	Path          string  `json:"path"`
	Performance   float64 `json:"performance"`
	Accessibility float64 `json:"accessibility"`
	BestPractices float64 `json:"best_practices"`
	SEO           float64 `json:"seo"`
	LCP           *int64  `json:"lcp_ms,omitempty"`
	DurationMS    int64   `json:"duration_ms,omitempty"`
	Limits        []Limit `json:"limits,omitempty"`
}
type Limit struct {
	Category  string  `json:"category"`
	Severity  string  `json:"severity"`
	Threshold float64 `json:"threshold"`
}

var threshold = regexp.MustCompile(`^(performance|best-practices|seo) ([01]\.[0-9]{2}) < (warn|error) ([01]\.[0-9]{2})$`)

func scoreOK(score float64) bool { return score >= 0 && score <= 1 }

func verifiedLoads(target Route, loads uint32, msg *lighthouse.RunLighthouseResponse) *Scores {
	if msg.GetScope() != lighthouse.LighthouseScope_LIGHTHOUSE_SCOPE_ANONYMOUS_LANDING || msg.GetScenario() != target.Scenario || msg.GetRoutePath() != target.Path || msg.GetColdLoads() != loads || len(msg.GetPages()) != 1 ||
		msg.GetOutcome() != lighthouse.LighthouseOutcome_LIGHTHOUSE_OUTCOME_SCORED {
		return nil
	}
	page := msg.Pages[0]
	if localPath(page.GetUrl()) != target.Path || (target.reviewedURL != "" && page.GetUrl() != target.reviewedURL) || page.GetAccessibilityStatus() != lighthouse.LighthouseAccessibilityStatus_LIGHTHOUSE_ACCESSIBILITY_STATUS_OBSERVED_NON_GATING {
		return nil
	}
	scores := map[string]float64{"performance": page.Performance, "best-practices": page.BestPractices, "seo": page.Seo}
	if !scoreOK(page.Performance) || !scoreOK(page.Accessibility) || !scoreOK(page.BestPractices) || !scoreOK(page.Seo) || page.GetLcpMs() < 0 || len(page.Violations) > len(scores) || len(page.ErrorViolations) > len(page.Violations) {
		return nil
	}
	out := &Scores{Scenario: target.Scenario, Path: target.Path, Performance: page.Performance, Accessibility: page.Accessibility, BestPractices: page.BestPractices, SEO: page.Seo, LCP: page.LcpMs}
	errors := 0
	for _, value := range page.Violations {
		parts := threshold.FindStringSubmatch(value)
		if parts == nil || slices.Contains(page.ErrorViolations, value) != (parts[3] == "error") {
			return nil
		}
		score, unique := scores[parts[1]]
		minScore, err := strconv.ParseFloat(parts[4], 64)
		// The owner rounds both numbers to hundredths in its violation field.
		if !unique || err != nil || !scoreOK(minScore) || fmt.Sprintf("%.2f", score) != parts[2] || score > minScore+0.005 {
			return nil
		}
		if parts[3] == "error" {
			errors++
		}
		out.Limits = append(out.Limits, Limit{parts[1], parts[3], minScore})
		delete(scores, parts[1])
	}
	if errors != len(page.ErrorViolations) {
		return nil
	}
	return out
}

// Measure returns only verified scores or a stable public reason. Raw owner
// diagnostics may contain private details and must never reach a receipt.
func (target Route) Measure(ctx context.Context, auditor Auditor) (*Scores, string) {
	if ctx.Err() != nil {
		return nil, endReason(ctx)
	}
	if reviewed, ok := OpeningRoute(target.Scenario, target.Path); !ok || reviewed.Scenario != target.Scenario || target.reviewedURL != "" && localPath(target.reviewedURL) != target.Path {
		return nil, "route_unavailable"
	}
	if auditor == nil {
		return nil, "owner_unavailable"
	}
	request := &lighthouse.RunLighthouseRequest{Scenario: target.Scenario, RoutePath: target.Path, ColdLoads: 3}
	budget := anonymousLoadBudget
	if target.reviewedURL != "" {
		// Omit RoutePath so a pre-origin-binding owner fails closed.
		request.RoutePath, request.ReviewedUrl, request.ColdLoads = "", target.reviewedURL, 1
		budget = reviewedPageBudget
	}
	started := time.Now()
	bounded, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	resp, err := auditor.RunLighthouse(bounded, connect.NewRequest(request))
	if err != nil || resp == nil || bounded.Err() != nil {
		if ctx.Err() != nil {
			return nil, endReason(ctx)
		}
		if connect.CodeOf(err) == connect.CodeInvalidArgument || connect.CodeOf(err) == connect.CodeFailedPrecondition {
			return nil, "route_unavailable"
		}
		return nil, "owner_unavailable"
	}
	if resp.Msg.GetOutcome() != lighthouse.LighthouseOutcome_LIGHTHOUSE_OUTCOME_SCORED {
		switch resp.Msg.GetReason() {
		case "reviewed route requires one matching page in a valid Lighthouse configuration", "reviewed URL does not match the scenario UI origin", "reviewed route requires a local HTTP UI port":
			return nil, "route_unavailable"
		case "lighthouse CLI not available", "reviewed scenario UI unavailable", "no resolvable UI URL for scenario", "explicit scenario instance required":
			return nil, "owner_unavailable"
		case "Lighthouse could not verify the reviewed page and its final URL":
			return nil, "page_unverified"
		}
		if resp.Msg.GetOutcome() == lighthouse.LighthouseOutcome_LIGHTHOUSE_OUTCOME_SKIPPED {
			return nil, "route_unavailable"
		}
	}
	scores := verifiedLoads(target, request.ColdLoads, resp.Msg)
	if scores == nil {
		return nil, "incomplete_loads"
	}
	scores.DurationMS = time.Since(started).Milliseconds()
	return scores, ""
}

func endReason(ctx context.Context) string {
	if ctx.Err() == context.Canceled {
		return "interrupted"
	}
	return "expired"
}
