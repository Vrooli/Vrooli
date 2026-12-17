package agentaccess

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	lh "github.com/vrooli/vrooli/packages/proto/gen/go/performance-health/v1/lighthouse"
	"google.golang.org/protobuf/proto"
)

type pageAuditor func(context.Context, *lh.RunLighthouseRequest) *lh.RunLighthouseResponse

func (a pageAuditor) RunLighthouse(ctx context.Context, r *connect.Request[lh.RunLighthouseRequest]) (*connect.Response[lh.RunLighthouseResponse], error) {
	return connect.NewResponse(a(ctx, r.Msg)), nil
}

func TestLighthouseCurrentPageAdmissionAndDisclosure(t *testing.T) {
	const (
		origin = "http://localhost:18863"
		body   = `{"scenario":"bikes"}`
	)
	b, _, sessions, states, callers := newCrossRunHarnessAt(t, "managed", origin)
	t.Cleanup(func() {
		for _, k := range []string{"A", "B"} {
			_ = b.Close(crossRunContext(callers[k], "profile:"+k), sessions[k].SessionID)
		}
	})
	handler := HTTPHandler{Broker: b}
	router := chi.NewRouter()
	handler.RegisterRoutes(router)
	post := func(who, grant, data string, want int) string {
		t.Helper()
		r := httptest.NewRequestWithContext(crossRunContext(callers[who], "profile:"+who), http.MethodPost, "/sessions/"+sessions["A"].SessionID+"/lighthouse", strings.NewReader(data))
		r.Header.Set("X-Agent-Identity-Token", "signed:"+callers[who])
		if grant != "" {
			r.Header.Set(browserGrantHeader, "grant:"+callers[grant])
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		require.Equal(t, want, w.Code, w.Body.String())
		if want != 200 {
			require.NotContains(t, w.Body.String(), "scores")
		}
		return w.Body.String()
	}
	requests := 0
	var race func()
	b.auditor = pageAuditor(func(ctx context.Context, r *lh.RunLighthouseRequest) *lh.RunLighthouseResponse {
		requests++
		_, bounded := ctx.Deadline()
		require.True(t, bounded)
		require.Equal(t, localhttp.ScenarioNamespace("bikes"), r.Scenario)
		require.Empty(t, r.Path)
		require.Empty(t, r.RoutePath)
		require.Equal(t, origin+"/start", r.ReviewedUrl)
		require.Equal(t, uint32(1), r.ColdLoads)
		if race != nil {
			race()
		}
		return &lh.RunLighthouseResponse{
			Scenario: r.Scenario, RoutePath: "/start", ColdLoads: 1, Scope: lh.LighthouseScope_LIGHTHOUSE_SCOPE_ANONYMOUS_LANDING,
			Outcome: lh.LighthouseOutcome_LIGHTHOUSE_OUTCOME_SCORED, Reason: "private diagnostic",
			Pages: []*lh.PageScore{{
				Url: r.ReviewedUrl, Performance: .92, Accessibility: .4, BestPractices: .98, Seo: .65, LcpMs: proto.Int64(920),
				AccessibilityStatus: lh.LighthouseAccessibilityStatus_LIGHTHOUSE_ACCESSIBILITY_STATUS_OBSERVED_NON_GATING,
				Violations:          []string{"seo 0.65 < warn 0.80"},
			}},
		}
	})
	setURL := func(suffix string) {
		state := states["A"]
		state.mu.Lock()
		state.url = origin + suffix
		state.mu.Unlock()
	}
	post("A", "", body, 401)
	require.Contains(t, post("B", "A", body, 403), "LIGHTHOUSE_SCOPE")
	post("A", "B", body, 403)
	post("A", "A", `{"scenario":"bikes","reviewed_url":"http://localhost:18863/start"}`, 400)
	require.Contains(t, post("A", "A", `{"scenario":"bikes@wrong"}`, 400), "LIGHTHOUSE_ROUTE")
	setURL("/start?secret")
	post("A", "A", body, 400)
	setURL("/start#credentials")
	post("A", "A", body, 400)
	setURL("/start")
	e, err := b.get(sessions["A"].SessionID)
	require.NoError(t, err)
	e.handedOff = true
	post("A", "A", body, 403)
	e.handedOff = false
	require.Zero(t, requests)
	result := post("A", "A", body, 200)
	require.NotContains(t, result, "localhost")
	require.NotContains(t, result, "private")
	var report LandingReport
	require.NoError(t, json.Unmarshal([]byte(result), &report))
	require.Equal(t, "anonymous_landing", report.Scope)
	require.Equal(t, "observed_non_gating", report.Accessibility)
	require.Equal(t, 1, report.ColdLoads)
	require.Equal(t, "findings", report.Status)
	require.Equal(t, "seo", report.Scores.Limits[0].Category)
	race = func() { require.Contains(t, post("A", "A", body, 409), "SESSION_BUSY"); setURL("/moved") }
	post("A", "A", body, 403)
	setURL("/start")
	race = func() { e.revoking.Store(true) }
	post("A", "A", body, 403)
	e.revoking.Store(false)
	require.Equal(t, 3, requests)
}
