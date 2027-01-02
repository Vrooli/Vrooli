package landing

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	lh "github.com/vrooli/vrooli/packages/proto/gen/go/performance-health/v1/lighthouse"
	"google.golang.org/protobuf/proto"
)

func TestCurrentPageRequiresCanonicalURLAndInstance(t *testing.T) {
	t.Setenv("VROOLI_VARIANT", "proof")
	t.Setenv("VROOLI_VARIANT_DEPENDENCIES", "bikes")
	for _, origin := range []string{"http://localhost:1", "http://127.0.0.1:18355", "http://[::1]:65535"} {
		r, ok := CurrentPage("bikes", origin+"/~fleet/ready")
		require.True(t, ok)
		require.Equal(t, "bikes@proof", r.Scenario)
		require.Equal(t, "/~fleet/ready", r.Path)
		require.Equal(t, origin+r.Path, r.reviewedURL)
	}
	for _, url := range []string{"http://localhost", "https://localhost:90/", "http://localhost:00090/", "http://localhost:0/", "http://localhost:65536/", "http://LOCALHOST:90/", "HTTP://localhost:90/", "http://127.0.0.2:90/", "http://[localhost]:90/", "http://[127.0.0.1]:90/", "http://localhost.:90/", "http://a@localhost:90/", "http://localhost:90", "http://localhost:90/?", "http://localhost:90/#", "http://localhost:90/%61", "http://localhost:90/./a", "http://localhost:90/a/../z", "http://localhost:90/checkout//a", "http://localhost:90/refresh/", "http://localhost:90/" + strings.Repeat("x", 1024)} {
		_, ok := CurrentPage("bikes", url)
		require.False(t, ok, url)
	}
	for _, slug := range []string{"not-a-dependency", "bikes@other", "Bikes", "bikes-", "a--b", "bikes/foo", "bikes@proof@other"} {
		_, ok := CurrentPage(slug, "http://localhost:90/")
		require.False(t, ok, slug)
	}
}

type result struct {
	reply *lh.RunLighthouseResponse
	calls int
}

func (r *result) RunLighthouse(ctx context.Context, req *connect.Request[lh.RunLighthouseRequest]) (*connect.Response[lh.RunLighthouseResponse], error) {
	r.calls++
	if r.reply == nil {
		return nil, errors.New("private owner error")
	}
	return connect.NewResponse(r.reply), nil
}

func TestMeasureVerifiesBoundPageAndScoreEvidence(t *testing.T) {
	const page = "http://localhost:9045/start"
	route, ok := CurrentPage(localhttp.ScenarioNamespace("bikes"), page)
	require.True(t, ok)
	good := &lh.RunLighthouseResponse{Scenario: route.Scenario, RoutePath: "/start", ColdLoads: 1, Scope: lh.LighthouseScope_LIGHTHOUSE_SCOPE_ANONYMOUS_LANDING, Outcome: lh.LighthouseOutcome_LIGHTHOUSE_OUTCOME_SCORED, Pages: []*lh.PageScore{{
		Url: page, Performance: .8, Accessibility: .7, BestPractices: 1, Seo: .88, LcpMs: proto.Int64(800),
		AccessibilityStatus: lh.LighthouseAccessibilityStatus_LIGHTHOUSE_ACCESSIBILITY_STATUS_OBSERVED_NON_GATING,
		Violations:          []string{"performance 0.80 < error 0.90", "seo 0.88 < warn 0.95"}, ErrorViolations: []string{"performance 0.80 < error 0.90"},
	}}}
	a := &result{reply: good}
	valid, reason := route.Measure(t.Context(), a)
	require.Empty(t, reason)
	require.Len(t, valid.Limits, 2)
	for _, change := range []func(*lh.PageScore){
		func(p *lh.PageScore) { p.Url = "http://127.0.0.1:9045/start" },
		func(p *lh.PageScore) { p.Url = "http://localhost:9046/start" },
		func(p *lh.PageScore) { p.LcpMs = proto.Int64(-1) },
		func(p *lh.PageScore) { p.AccessibilityStatus = 0 },
		func(p *lh.PageScore) { p.Violations[1] = "seo 0.79 < warn 0.95" },
		func(p *lh.PageScore) { p.Violations[1] = "seo 0.88 < warn 0.60" },
		func(p *lh.PageScore) { p.Violations[1] = "accessibility 0.70 < warn 0.90" },
		func(p *lh.PageScore) { p.Violations[1] = p.Violations[0] },
		func(p *lh.PageScore) { p.ErrorViolations = append(p.ErrorViolations, p.ErrorViolations[0]) },
		func(p *lh.PageScore) { p.ErrorViolations = append(p.ErrorViolations, "other") },
	} {
		a.reply = proto.CloneOf(good)
		change(a.reply.Pages[0])
		actual, reason := route.Measure(t.Context(), a)
		require.Nil(t, actual)
		require.Equal(t, "incomplete_loads", reason)
	}
	for message, code := range map[string]string{
		"reviewed route requires one matching page in a valid Lighthouse configuration": "route_unavailable",
		"reviewed URL does not match the scenario UI origin":                            "route_unavailable",
		"Lighthouse could not verify the reviewed page and its final URL":               "page_unverified",
		"arbitrary private reason":                                                      "incomplete_loads",
	} {
		a.reply = &lh.RunLighthouseResponse{Outcome: lh.LighthouseOutcome_LIGHTHOUSE_OUTCOME_FAILED, Reason: message}
		actual, reason := route.Measure(t.Context(), a)
		require.Nil(t, actual)
		require.Equal(t, code, reason)
	}
	a.reply = nil
	_, reason = route.Measure(t.Context(), a)
	require.Equal(t, "owner_unavailable", reason)
	before := a.calls
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, reason = route.Measure(ctx, a)
	require.Equal(t, "interrupted", reason)
	route.Path = "/another"
	_, reason = route.Measure(t.Context(), a)
	require.Equal(t, "route_unavailable", reason)
	require.Equal(t, before, a.calls)
}
