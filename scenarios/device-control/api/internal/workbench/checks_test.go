package workbench

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	execution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	browser "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	lighthouse "github.com/vrooli/vrooli/packages/proto/gen/go/performance-health/v1/lighthouse"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	workflow "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func checkedPlan() *checkPlan {
	return &checkPlan{checkPolicy: checkPolicy{Accessibility: "report", Console: "report", Network: "block", Effort: "report", Prediction: "report", Lighthouse: "off", MaxClicks: 3, MaxDistance: 500, MaxDifficulty: 4}, Checkpoints: []string{"open"}}
}

type checkedBrowser struct {
	*studioFixture
	observed *contracts.JourneyObservation
	capture  contracts.JourneyCapture
}

func (b *checkedBrowser) ExecuteAdhocWorkflowAPIWithOptions(ctx context.Context, req *execution.ExecuteAdhocRequest, opts *workflow.ExecuteOptions) (*execution.ExecuteAdhocResponse, error) {
	reply, err := b.studioFixture.ExecuteAdhocWorkflowAPIWithOptions(ctx, req, opts)
	if err == nil && opts.Journey != nil {
		b.capture = opts.Journey.Capture
		if b.observed != nil && b.observed.ExecutionID == "" {
			b.observed.ExecutionID = reply.ExecutionId
		}
		err = opts.Journey.Complete(ctx, *opts.ExecutionID, b.observed, true)
	}
	return reply, err
}

func TestBrowserChecksBindApprovalAndProtectGuest(t *testing.T) { // [REQ:DVC-P0-027]
	for _, tc := range []struct {
		mode, status string
		native       int32
	}{
		{"block", "blocked", 0}, {"missing", "blocked", 0}, {"other_execution", "blocked", 0}, {"report", "findings", 1}, {"only_reports", "not_evaluated", 1},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			f, web, request := studioSetup(t)
			observation := &contracts.JourneyObservation{Steps: []contracts.JourneyStep{{NodeID: "open", Requests: 1, HTTP: []int{503}, Warnings: 1, Axe: &contracts.AxeObservation{Version: assets.AxeVersion, Passes: 17, Violations: []contracts.AxeViolation{{ID: "button-name", Count: 1}}}}}}
			p := checkedPlan()
			switch tc.mode {
			case "missing":
				observation = nil
			case "only_reports":
				observation = nil
				p.Network = "report"
			case "other_execution":
				observation.ExecutionID = uuid.NewString()
			case "report":
				p.Network = "report"
			}
			owner := &checkedBrowser{studioFixture: f, observed: observation}
			f.browser = owner
			request.Browser.Validation = p
			c := f.approve(t, web, request)
			path := "programs/" + web.ID + "/run"
			p.MaxClicks++
			f.request(t, "POST", path, c, 428, nil)
			require.Zero(t, f.opened.Load())
			p.MaxClicks--
			f.request(t, "POST", path, c, 200, nil)
			f.request(t, "POST", path, c, 200, nil)
			require.Equal(t, int32(1), f.opened.Load())
			require.Equal(t, p.capture(), owner.capture)
			require.Equal(t, tc.native, f.native.Load())
			listing := f.request(t, "GET", "origins", nil, 200, nil)
			require.Contains(t, listing, `"quality":"`+tc.status+`"`)
			require.NotContains(t, listing, "button-name")
			require.NotContains(t, listing, "checks\":")
			detail := "origins?execution_id=" + c.Approval.ID
			actual := f.request(t, "GET", detail, nil, 200, nil)
			require.Contains(t, actual, `"max_clicks":3`)
			if tc.status == "blocked" {
				require.Contains(t, actual, "checks_blocked")
			}
			if tc.mode == "report" || tc.mode == "block" {
				require.Contains(t, actual, "button-name")
				require.Contains(t, actual, "503")
			} else {
				require.NotContains(t, actual, "button-name")
				require.Contains(t, actual, "no_receipt")
			}
			f.mode = "denied"
			require.NotContains(t, f.request(t, "GET", detail, nil, 200, nil), "max_clicks")
			f.owner = "different"
			require.NotContains(t, f.request(t, "GET", detail, nil, 200, nil), c.Approval.ID)
		})
	}
}

func TestBrowserCheckProfilesAreOwnerScopedVersionedAndPortable(t *testing.T) { // [REQ:DVC-P0-027]
	f, web, req := studioSetup(t)
	item := checkProfile{Name: "Release", Policy: checkedPlan().checkPolicy}
	path := "check-profiles"
	f.request(t, "PUT", path, item, 200, &item)
	require.NotEmpty(t, item.ID)
	require.Equal(t, 1, item.Version)
	old := item
	item.Policy.MaxClicks = 12
	f.request(t, "PUT", path, item, 200, &item)
	require.Equal(t, 2, item.Version)
	f.request(t, "PUT", path, old, 409, nil)
	require.Contains(t, f.request(t, "GET", path, nil, 200, nil), `"max_clicks":12`)
	p := checkedPlan()
	req.Browser.Validation = p
	for _, patch := range []func(){func() { p.MaxDistance = 0 }, func() { p.Network = "pretend" }, func() { p.Checkpoints = []string{"open", "open"} }, func() { p.Checkpoints = []string{"gone"} }, func() { p.Lighthouse = "report" }} {
		*p = *checkedPlan()
		patch()
		f.request(t, "POST", "programs/"+web.ID+"/review", req, 400, nil)
	}
	f.owner = "someone_else"
	f.request(t, "PUT", path, item, 409, nil)
	require.NotContains(t, f.request(t, "GET", path, nil, 200, nil), "Release")
	remove := path + "/" + item.ID
	f.request(t, "DELETE", remove, map[string]int{"version": 2}, 409, nil)
	f.owner = "mine"
	f.request(t, "DELETE", remove, map[string]int{"version": 1}, 409, nil)
	f.request(t, "DELETE", remove, map[string]int{"version": 2}, 200, nil)
	require.NotContains(t, f.request(t, "GET", path, nil, 200, nil), "Release")
	require.Zero(t, f.opened.Load())
}

type coldOwner struct {
	request *lighthouse.RunLighthouseRequest
	result  *lighthouse.RunLighthouseResponse
	calls   int
}

func (c *coldOwner) RunLighthouse(ctx context.Context, request *connect.Request[lighthouse.RunLighthouseRequest]) (*connect.Response[lighthouse.RunLighthouseResponse], error) {
	c.calls++
	c.request = request.Msg
	return connect.NewResponse(c.result), nil
}

func TestBrowserChecksColdPageEvidence(t *testing.T) {
	f, _, _ := studioSetup(t)
	scenario := localhttp.ScenarioNamespace("fixture")
	source := json.RawMessage(`{"nodes":[{"id":"open","action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"destinationType":"NAVIGATE_DESTINATION_TYPE_SCENARIO","scenario":"` + scenario + `","scenarioPath":"/start"}}}]}`)
	var def browser.WorkflowDefinitionV2
	require.NoError(t, protojson.Unmarshal(source, &def))
	p := checkedPlan()
	p.Lighthouse = "block"
	require.NoError(t, p.validate(&def))
	id := uuid.New()
	got := &contracts.JourneyObservation{ExecutionID: id.String(), Steps: []contracts.JourneyStep{{NodeID: "open", ExpectedOffline: 1, Requests: 1, Axe: &contracts.AxeObservation{Version: assets.AxeVersion, Passes: 4}}}}
	deadline := f.now().Add(time.Minute).UnixMilli()
	page := &lighthouse.PageScore{Url: "http://127.0.0.1:32004/start", Performance: 0.8, Accessibility: 0.5, BestPractices: 0.9, Seo: 1, LcpMs: proto.Int64(752), AccessibilityStatus: lighthouse.LighthouseAccessibilityStatus_LIGHTHOUSE_ACCESSIBILITY_STATUS_OBSERVED_NON_GATING}
	msg := &lighthouse.RunLighthouseResponse{Scope: lighthouse.LighthouseScope_LIGHTHOUSE_SCOPE_ANONYMOUS_LANDING, Scenario: scenario, RoutePath: "/start", ColdLoads: 3, Outcome: lighthouse.LighthouseOutcome_LIGHTHOUSE_OUTCOME_SCORED, Pages: []*lighthouse.PageScore{page}}
	owner := &coldOwner{result: msg}
	f.auditor = owner
	assess := func(completed bool) checkReport {
		return f.assess(context.Background(), *p, id, &def, got, completed, deadline)
	}
	r := assess(true)
	require.NotNil(t, r.Lighthouse)
	require.Equal(t, int64(752), *r.Lighthouse.LCP)
	require.Equal(t, "passed", r.Items[2].Status)
	require.Equal(t, "passed", r.Items[5].Status)
	require.Equal(t, scenario, owner.request.Scenario)
	require.Empty(t, owner.request.Path)
	require.Equal(t, "/start", owner.request.RoutePath)
	require.Equal(t, uint32(3), owner.request.ColdLoads)
	raw, _ := json.Marshal(r.Lighthouse)
	require.NotContains(t, string(raw), "127.0.0.1")
	page.Violations = []string{"performance 0.80 < error 0.90"}
	page.ErrorViolations = page.Violations
	require.Equal(t, "blocked", assess(true).status())
	for _, change := range []func(*lighthouse.RunLighthouseResponse){
		func(s *lighthouse.RunLighthouseResponse) { s.Scenario = "other" },
		func(s *lighthouse.RunLighthouseResponse) { s.Scope = 0 },
		func(s *lighthouse.RunLighthouseResponse) { s.ColdLoads = 2 },
		func(s *lighthouse.RunLighthouseResponse) { s.Pages[0].Performance = 12 },
		func(s *lighthouse.RunLighthouseResponse) { s.Pages[0].Url = "https://example.invalid/start" },
		func(s *lighthouse.RunLighthouseResponse) { s.Pages[0].Url += "?a=private" },
		func(s *lighthouse.RunLighthouseResponse) { s.Pages[0].ErrorViolations = nil },
	} {
		owner.result = proto.CloneOf(msg)
		change(owner.result)
		r = assess(true)
		require.Nil(t, r.Lighthouse)
		require.Equal(t, "blocked", r.status())
	}
	before := owner.calls
	owner.result = msg
	require.Nil(t, assess(false).Lighthouse)
	got.Steps[0].Axe.Version = "unverified"
	require.Nil(t, assess(true).Lighthouse)
	got.Steps[0].Axe.Version = assets.AxeVersion
	f.clock.Advance(time.Minute)
	require.Nil(t, assess(true).Lighthouse)
	require.Equal(t, before, owner.calls)
}
