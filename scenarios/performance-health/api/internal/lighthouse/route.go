package lighthouse

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/cli-core/cliutil"
)

const maxRouteBytes = 1024

var (
	localScenario = regexp.MustCompile("^[a-z0-9]+(-[a-z0-9]+)*(@[a-z0-9]+(-[a-z0-9]+)*)?$")
	plainRoute    = regexp.MustCompile("^/[a-zA-Z0-9_.~/-]*$")
)

// Selection holds one declared UI route. An origin binds an already approved
// page to one cold load. It never supplies an address for the browser to dial.
type Selection struct {
	Path      string
	ColdLoads uint32
	origin    string
}

func SelectRoute(scenario, route, reviewedURL string, loads uint32) (Selection, bool) {
	s := Selection{Path: route, ColdLoads: loads}
	if reviewedURL != "" {
		if route != "" || loads != 1 || len(reviewedURL) > len("http://localhost:65535")+maxRouteBytes {
			return Selection{}, false
		}
		authority, ok := strings.CutPrefix(reviewedURL, "http://")
		host, suffix, slash := strings.Cut(authority, "/")
		if !ok || !slash {
			return Selection{}, false
		}
		s.origin, ok = localUIOrigin("http://" + host)
		s.Path = "/" + suffix
		if !ok || s.origin+s.Path != reviewedURL {
			return Selection{}, false
		}
	}
	return s, s.valid(scenario)
}

func (s Selection) valid(scenario string) bool {
	return len(scenario) <= 160 && localScenario.MatchString(scenario) &&
		len(s.Path) <= maxRouteBytes && plainRoute.MatchString(s.Path) && path.Clean(s.Path) == s.Path &&
		(s.ColdLoads == 1 || (s.ColdLoads == 3 && s.origin == ""))
}

func localUIOrigin(raw string) (string, bool) {
	origin, err := discovery.ParseHTTPOrigin(raw)
	if err != nil || origin.Scheme != "http" || origin.Port() == "" || origin.Port()[0] == '0' ||
		!slices.Contains([]string{"127.0.0.1", "localhost", "::1"}, origin.Hostname()) ||
		origin.Host != net.JoinHostPort(origin.Hostname(), origin.Port()) ||
		strings.TrimSuffix(raw, "/") != origin.String() {
		return "", false
	}
	return origin.String(), true
}

func (r *CLIRunner) RunRoute(ctx context.Context, scenario string, s Selection) (Result, error) {
	if !s.valid(scenario) {
		return Result{}, errors.New("invalid Lighthouse selection")
	}
	if cliutil.ResolveShadowTarget(scenario) != scenario {
		return Result{Scenario: scenario, RoutePath: s.Path, Outcome: OutcomeUnavailable, Reason: "explicit scenario instance required"}, nil
	}
	res, err := r.run(ctx, scenario, "", s)
	res.RoutePath = s.Path
	// The configured-page runner can include local paths and config values in
	// its diagnostics. Keep the reviewed response suitable for retained evidence.
	switch res.Outcome {
	case OutcomeSkipped:
		res.Reason = "reviewed scenario UI unavailable"
	case OutcomeConfigurationInvalid:
		res.Reason = "reviewed route requires one matching page in a valid Lighthouse configuration"
	}
	return res, err
}

func (r *CLIRunner) measureRoute(ctx context.Context, lh, scenario, origin string, page pageConfig, options AuditOptions, loads uint32) Result {
	res := Result{Scenario: scenario, Outcome: OutcomeFailed}
	if options.Timeout <= 0 || options.Timeout > 90*time.Second {
		options.Timeout = 90 * time.Second
	}
	target := origin + page.Path
	samples := make(map[string][]float64, 4)
	var lcp []float64
	for range loads {
		if ctx.Err() != nil {
			res.Reason = "reviewed measurement canceled"
			return res
		}
		report, err := r.loadRoute(ctx, lh, target, options)
		if err != nil {
			res.Reason = err.Error()
			return res
		}
		for _, key := range (config{}).categories() {
			value := report.Categories[key].Score
			if value == nil || *value < 0 || *value > 1 {
				res.Reason = "reviewed measurement requires all four Lighthouse category scores"
				return res
			}
			samples[key] = append(samples[key], *value)
		}
		if value := report.Audits["largest-contentful-paint"].NumericValue; value != nil && *value > 0 && *value < float64(math.MaxInt64) {
			lcp = append(lcp, *value)
		}
		res.ColdLoads++
	}
	scores := make(map[string]float64, len(samples))
	for key, values := range samples {
		scores[key] = median(values)
	}
	result := scorePage(target, scores, page.Thresholds)
	if len(lcp) == int(loads) {
		ms := int64(math.Round(median(lcp)))
		result.LCPMs = &ms
	}
	res.Pages = []PageScore{result}
	res.Outcome = OutcomeScored
	return res
}

func median(values []float64) float64 {
	slices.Sort(values)
	return values[len(values)/2]
}

type auditReport struct {
	RequestedURL      string
	FinalDisplayedURL string
	FinalURL          string
	MainDocumentURL   string
	RuntimeError      *struct{}
	Categories        map[string]struct{ Score *float64 }
	Audits            map[string]struct{ NumericValue *float64 }
}

func (r *CLIRunner) loadRoute(ctx context.Context, lh, target string, options AuditOptions) (*auditReport, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	gate, err := openPageGate(target, cancel)
	if err != nil {
		return nil, errors.New("could not isolate the reviewed Lighthouse load")
	}
	defer gate.close()
	options.proxyURL = gate.address
	run := r.runReport
	if run == nil {
		run = runAuditReport
	}
	raw, err := run(ctx, lh, target, options)
	switch cause := context.Cause(ctx); cause {
	case errReviewedDocument, errColdLoadLimit:
		return nil, cause
	}
	if err != nil || ctx.Err() != nil {
		return nil, errors.New("isolated Lighthouse load failed")
	}
	var report auditReport
	if json.Unmarshal(raw, &report) != nil || report.RuntimeError != nil || !gate.served.Load() ||
		report.RequestedURL != target || report.FinalDisplayedURL != target ||
		(report.MainDocumentURL != "" && report.MainDocumentURL != target) ||
		(report.FinalURL != "" && report.FinalURL != target) {
		return nil, errReviewedDocument
	}
	return &report, nil
}
