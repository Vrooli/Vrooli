package workbench

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	browser "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	workflowservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// A private browser, guest and frozen clock behind the real handlers, SQLite
// store and canonical completion verifier. No live browser or device required.
type studioFixture struct {
	*jobFixture
	mode                 string
	opened, waits, stops atomic.Int32
	requestData          *basexecution.ExecuteAdhocRequest
	id                   uuid.UUID
}

func (s *studioFixture) PrivateStudio(*http.Request) bool { return s.mode != "denied" }
func (s *studioFixture) ReserveAdhocExecution(ctx context.Context, id uuid.UUID) (context.Context, context.CancelFunc, error) {
	if s.mode == "capacity" {
		return nil, nil, workflowservice.ErrWorkflowExecutionCapacity
	}
	return new(workflowservice.WorkflowService).ReserveAdhocExecution(ctx, id)
}
func (s *studioFixture) ValidateDefinition(_ context.Context, def *browser.WorkflowDefinitionV2) *basapi.WorkflowValidationResult {
	return &basapi.WorkflowValidationResult{Valid: s.mode != "invalid" && len(def.Nodes) > 0}
}
func (s *studioFixture) ExecuteAdhocWorkflowAPIWithOptions(_ context.Context, req *basexecution.ExecuteAdhocRequest, opts *workflowservice.ExecuteOptions) (*basexecution.ExecuteAdhocResponse, error) {
	s.opened.Add(1)
	s.id = *opts.ExecutionID
	s.requestData = req
	if s.mode == "capacity" {
		return nil, workflowservice.ErrWorkflowExecutionCapacity
	}
	return &basexecution.ExecuteAdhocResponse{ExecutionId: s.id.String()}, nil
}
func (s *studioFixture) GetExecution(_ context.Context, id uuid.UUID) (*database.ExecutionIndex, error) {
	if s.mode == "capacity" {
		return nil, database.ErrNotFound
	}
	return &database.ExecutionIndex{ID: id, Status: database.ExecutionStatusCompleted}, nil
}
func (s *studioFixture) WaitForExecution(_ context.Context, id uuid.UUID) (*database.ExecutionIndex, error) {
	s.waits.Add(1)
	result := &database.ExecutionIndex{ID: id, Status: database.ExecutionStatusCompleted}
	switch s.mode {
	case "browser_failed":
		result.Status = database.ExecutionStatusFailed
	case "unrelated":
		result.ID = uuid.New()
	case "expired":
		s.clock.Advance(6 * time.Minute)
	case "busy_after":
		s.busy = true
	case "retired":
		s.guest = nil
	}
	return result, nil
}
func (s *studioFixture) StopExecution(context.Context, uuid.UUID) error { s.stops.Add(1); return nil }
func (s *studioFixture) GetExecutionTimelineProto(_ context.Context, id uuid.UUID) (*timeline.ExecutionTimeline, error) {
	result := &timeline.ExecutionTimeline{ExecutionId: id.String(), Status: base.ExecutionStatus_EXECUTION_STATUS_COMPLETED}
	if s.mode == "no_proof" {
		return result, nil
	}
	for _, node := range s.requestData.FlowDefinition.Nodes {
		entry := &timeline.TimelineEntry{NodeId: proto.String(node.Id), Action: &actions.ActionDefinition{Type: node.GetAction().GetType()},
			Context: &base.EventContext{Origin: &base.EventContext_ExecutionId{ExecutionId: id.String()}, Success: proto.Bool(true)}}
		result.Entries = append(result.Entries, entry)
	}
	if s.mode == "wrong_proof" {
		result.ExecutionId = uuid.NewString()
	}
	return result, nil
}

func studioSetup(t *testing.T) (*studioFixture, program, launch) {
	f := &studioFixture{jobFixture: jobSetup(t)}
	f.browser = f
	f.guest = func(owner, id string) (guestRunner, bool) { return f, owner == "mine" && id == "phone" }
	f.device = func(owner, id string) (DeviceRunner, bool) {
		t.Fatal("must never consult physical device registry")
		return nil, false
	}
	web := program{Name: "Check", Kind: "browser", Definition: json.RawMessage(`{"nodes":[{"id":"open","action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"url":"http://127.0.0.1:8080/fixture"}}}]}`)}
	f.request(t, "POST", "programs", web, 200, &web)
	guest := program{Name: "Home", Kind: "device", Definition: json.RawMessage(`{"max_duration_ms":15000,"steps":[{"kind":"key","id":"home","target":"KEYCODE_HOME"}]}`)}
	f.request(t, "POST", "programs", guest, 200, &guest)
	return f, web, launch{Version: 1, Browser: &browserOptions{Profile: "minimal", After: &guestCheck{ProgramID: guest.ID, Version: 1, DeviceID: "phone"}}}
}

func (f *studioFixture) approve(t *testing.T, web program, request launch) confirmation {
	var reviewed struct {
		Approval approval            `json:"approval"`
		Report   execution.GapReport `json:"report"`
		Steps    []execution.Step    `json:"after_steps"`
	}
	f.request(t, "POST", "programs/"+web.ID+"/review", request, 200, &reviewed)
	require.True(t, reviewed.Report.Runnable)
	require.NotEmpty(t, reviewed.Approval.ID)
	if request.Browser.After != nil {
		require.Len(t, reviewed.Steps, 1)
		require.Equal(t, "KEYCODE_HOME", reviewed.Steps[0].Target)
	}
	return confirmation{launch: request, Approval: reviewed.Approval, Confirmed: true}
}

func TestBrowserAndGuestUseExactRevisionAndOneReceipt(t *testing.T) { // [REQ:DVC-P0-026]
	f, web, request := studioSetup(t)
	confirmation := f.approve(t, web, request)
	path := "programs/" + web.ID + "/run"
	var link origin
	f.request(t, "POST", path, confirmation, 200, &link)
	require.Equal(t, confirmation.Approval.ID, link.ExecutionID)
	require.Equal(t, f.id.String(), link.ExecutionID)
	require.Equal(t, web.ID, link.ProgramID)
	f.request(t, "POST", path, confirmation, 200, nil)
	require.Equal(t, int32(1), f.opened.Load())
	require.Equal(t, int32(1), f.native.Load())
	require.Equal(t, int32(1), f.waits.Load())
	require.Nil(t, f.requestData.ProjectId)
	require.Empty(t, f.requestData.GetParameters().GetSessionProfileId())
	require.Equal(t, "minimal", f.requestData.GetParameters().GetArtifactConfig().GetProfile())
	web.Name = "Changed after execution"
	f.request(t, "POST", "programs", web, 200, nil)
	links := f.request(t, "GET", "origins", nil, 200, nil)
	require.Contains(t, links, `"status":"passed"`)
	require.Contains(t, links, `"run_id":"`)
	require.Contains(t, links, `"latest_version":2`)
	require.NotContains(t, links, "Changed after execution")
	require.NotContains(t, links, confirmation.Approval.Signature)
	f.owner = "other"
	require.JSONEq(t, `{"origins":[]}`, f.request(t, "GET", "origins", nil, 200, nil))
	f.request(t, "POST", path, confirmation, 428, nil)
}

func TestBrowserCannotAuthorizePhysicalOrUnreviewedActions(t *testing.T) { // [REQ:DVC-P0-026]
	f, web, request := studioSetup(t)
	review := "programs/" + web.ID + "/review"
	f.mode = "denied"
	f.request(t, "POST", review, request, 403, nil)
	f.mode = "invalid"
	body := f.request(t, "POST", review, request, 200, nil)
	require.NotContains(t, body, "approval")
	f.mode = ""
	request.Browser.After.DeviceID = "actual"
	f.request(t, "POST", review, request, 409, nil)
	request.Browser.After.DeviceID = "phone"
	request.Browser.Profile = "none"
	f.request(t, "POST", review, request, 400, nil)
	request.Browser.Profile = "minimal"
	f.busy = true
	f.request(t, "POST", review, request, 409, nil)
	f.busy = false
	approved := f.approve(t, web, request)
	path := "programs/" + web.ID + "/run"
	approved.Version++
	f.request(t, "POST", path, approved, 428, nil)
	approved.Version--
	approved.Inputs = map[string]string{"test": "unreviewed"}
	f.request(t, "POST", path, approved, 428, nil)
	approved.Inputs = nil
	approved.Browser.After.Version++
	f.request(t, "POST", path, approved, 428, nil)
	approved.Browser.After.Version--
	approved.Browser.After.DeviceID = "different"
	f.request(t, "POST", path, approved, 428, nil)
	approved.Browser.After.DeviceID = "phone"
	approved.Browser.Profile = "standard"
	f.request(t, "POST", path, approved, 428, nil)
	approved.Browser.Profile = "minimal"
	f.mode = "denied"
	f.request(t, "POST", path, approved, 403, nil)
	f.mode = ""
	f.clock.Advance(6 * time.Minute)
	f.request(t, "POST", path, approved, 428, nil)
	require.Zero(t, f.opened.Load())
	require.Zero(t, f.native.Load())
}

func TestBrowserGuestFailsClosedWithoutCompletionOrAuthority(t *testing.T) {
	for mode, want := range map[string]string{"browser_failed": "browser_failed", "wrong_proof": "browser_incomplete", "no_proof": "browser_incomplete",
		"unrelated": "browser_unconfirmed", "capacity": "browser_unconfirmed", "expired": "interrupted", "retired": "guest_unavailable", "busy_after": "guest_unavailable"} {
		t.Run(mode, func(t *testing.T) {
			f, web, request := studioSetup(t)
			f.mode = mode
			approved := f.approve(t, web, request)
			status := 200
			if mode == "capacity" {
				status = 429
			}
			f.request(t, "POST", "programs/"+web.ID+"/run", approved, status, nil)
			if mode == "capacity" {
				f.request(t, "POST", "programs/"+web.ID+"/run", approved, 409, nil)
			}
			require.Equal(t, int32(1), f.opened.Load())
			require.Zero(t, f.native.Load())
			require.Contains(t, f.request(t, "GET", "origins", nil, 200, nil), `"status":"`+want+`"`)
			require.JSONEq(t, `{"runs":[]}`, f.request(t, "GET", "runs", nil, 200, nil))
		})
	}
}

func TestBrowserCustomEvidenceAndInputs(t *testing.T) {
	f, web, request := studioSetup(t)
	web.Definition = json.RawMessage(`{"nodes":[{"id":"enter","action":{"type":"ACTION_TYPE_INPUT","input":{"value":"{{example}}","selector":"#field"}}}]}`)
	f.request(t, "POST", "programs", web, 200, &web)
	request.Version = web.Version
	request.Browser = &browserOptions{Profile: "custom", Screenshots: true}
	path := "programs/" + web.ID
	f.request(t, "POST", path+"/review", request, 400, nil)
	request.Inputs = map[string]string{"example": "example test text"}
	approved := f.approve(t, web, request)
	f.request(t, "POST", path+"/run", approved, 200, nil)
	require.Zero(t, f.waits.Load())
	require.Zero(t, f.native.Load())
	params := f.requestData.GetParameters()
	require.Equal(t, "example test text", params.InitialStore["example"].GetStringValue())
	cfg := params.GetArtifactConfig()
	require.True(t, cfg.GetCollectScreenshots())
	require.True(t, cfg.GetCollectAssertions())
	for _, v := range []*bool{cfg.CollectConsoleLogs, cfg.CollectCursorTrails, cfg.CollectDomSnapshots, cfg.CollectNetworkEvents, cfg.CollectExtractedData, cfg.CollectTelemetry} {
		require.NotNil(t, v)
		require.False(t, *v)
	}
	require.NotContains(t, f.request(t, "GET", "origins", nil, 200, nil), "example test text")
}

func TestBrowserControllerGuestReviewAndNoUnsafeInputs(t *testing.T) {
	f, web, req := studioSetup(t)
	path := "programs/" + web.ID + "/review"
	draft := program{Name: "Controller", Kind: "device", Definition: json.RawMessage(`{"steps":[{"id":"hold","kind":"controller","timeout_ms":12000,"arguments":{"buttons":["BACK"],"duration_ms":250}}]}`)}
	f.request(t, "POST", "programs", draft, 200, &draft)
	req.Browser.After.ProgramID = draft.ID
	body := f.request(t, "POST", path, req, 200, nil)
	require.Contains(t, body, `"buttons":["BACK"]`)
	require.Contains(t, body, `"duration_ms":250`)
	require.Contains(t, body, `"approval"`)
	for _, unsafe := range []string{
		`{"steps":[{"id":"key","kind":"key","target":"KEYCODE_POWER"}]}`,
		`{"steps":[{"id":"tap","kind":"tap","arguments":{"x":0.5,"y":0.5}}]}`,
		`{"steps":[{"id":"read","kind":"text","target":"{{data}}"}]}`,
		`{"steps":[{"id":"retry","kind":"key","target":"KEYCODE_HOME","retry_budget":2}]}`,
		`{"auth_profile_id":"private","steps":[{"id":"key","kind":"key","target":"KEYCODE_HOME"}]}`,
		`{"max_duration_ms":31000,"steps":[{"id":"key","kind":"key","target":"KEYCODE_HOME"}]}`,
	} {
		draft.Definition = json.RawMessage(unsafe)
		f.request(t, "POST", "programs", draft, 200, &draft)
		req.Browser.After.Version = draft.Version
		f.request(t, "POST", path, req, 400, nil)
	}
	require.Zero(t, f.opened.Load())
	require.Zero(t, f.native.Load())
}

func TestBrowserEnvironmentReviewsTouchBeforeDispatch(t *testing.T) {
	f, _, request := studioSetup(t)
	request.Browser.After = nil
	for _, kind := range []string{"LONG_PRESS", "DOUBLE_TAP"} {
		web := program{Name: "Touch", Kind: "browser", Definition: json.RawMessage(`{"settings":{"viewportWidth":1440,"viewportHeight":900},"nodes":[{"id":"contact","action":{"type":"ACTION_TYPE_GESTURE","gesture":{"gestureType":"GESTURE_TYPE_` + kind + `","selector":"#show"}}}]}`)}
		f.request(t, "POST", "programs", web, 200, &web)
		request.Browser.Environment = nil
		f.request(t, "POST", "programs/"+web.ID+"/review", request, 400, nil)
		request.Browser.Environment = &browserEnvironment{
			Fingerprint: &base.FingerprintSettings{ViewportWidth: proto.Int32(844), ViewportHeight: proto.Int32(480)},
			Simulation:  &base.BrowserSimulation{Network: base.BrowserNetworkMode_BROWSER_NETWORK_MODE_ONLINE},
		}
		f.approve(t, web, request)
		request.Browser.Environment.Fingerprint.ViewportHeight = proto.Int32(481)
		f.request(t, "POST", "programs/"+web.ID+"/review", request, 400, nil)
	}
	require.Zero(t, f.opened.Load())
}

func TestBrowserEnvironmentBindsOnlyReviewedRevision(t *testing.T) { // [REQ:DVC-P0-025]
	f, web, request := studioSetup(t)
	request.Browser.After = nil
	cfg := &browserEnvironment{
		Fingerprint: &base.FingerprintSettings{
			ViewportWidth: proto.Int32(390), ViewportHeight: proto.Int32(844), Locale: proto.String("ja-JP"),
			TimezoneId: proto.String("Asia/Tokyo"), ColorScheme: proto.String("dark"),
		},
		MotionPreference: proto.String("reduce"),
		Simulation:       &base.BrowserSimulation{Network: base.BrowserNetworkMode_BROWSER_NETWORK_MODE_SLOW_3G, CpuSlowdown: 4},
	}
	request.Browser.Environment = cfg
	approval := f.approve(t, web, request)
	run := "programs/" + web.ID + "/run"
	// Even a valid setting can't replace the reviewed one.
	cfg.Simulation.CpuSlowdown = 6
	f.request(t, "POST", run, approval, 428, nil)
	require.Zero(t, f.opened.Load())
	cfg.Simulation.CpuSlowdown = 4
	f.request(t, "POST", run, approval, 200, nil)
	require.True(t, proto.Equal((*base.BrowserProfile)(cfg), f.requestData.GetParameters().GetBrowserProfile()))
	require.Equal(t, int32(390), f.requestData.GetFlowDefinition().GetSettings().GetViewportWidth())
	require.Empty(t, f.requestData.GetParameters().GetSessionProfileId())
	stored, err := f.revision(context.Background(), "mine", web.ID, 1)
	require.NoError(t, err)
	require.NotContains(t, string(stored.Definition), "390")
	require.NotContains(t, string(stored.Definition), "simulation")
}

func TestBrowserEnvironmentRejectsUnreviewableSettings(t *testing.T) {
	f, web, req := studioSetup(t)
	embedded := program{Name: "Embedded outage", Kind: "browser", Definition: json.RawMessage(`{"settings":{"browserProfile":{"simulation":{"network":4}}}}`)}
	f.request(t, "POST", "programs", embedded, 400, nil)
	req.Browser.After = nil
	for _, extra := range []string{
		`"fingerprint":{"viewportWidth":1921,"viewportHeight":1080}`,
		`"fingerprint":{"viewportWidth":320}`,
		`"fingerprint":{"locale":"not-a-locale"}`,
		`"fingerprint":{"timezoneId":"Local"}`,
		`"fingerprint":{"timezoneId":"Etc/Missing"}`,
		`"fingerprint":{"colorScheme":"other"}`,
		`"fingerprint":{"userAgent":"arbitrary"}`,
		`"motionPreference":"other"`,
		`"extraHeaders":{"X-Other":"test"}`,
		`"proxy":{"enabled":true}`,
	} {
		var e browserEnvironment
		require.NoError(t, json.Unmarshal([]byte(`{"simulation":{"network":1},`+extra+`}`), &e))
		req.Browser.Environment = &e
		f.request(t, "POST", "programs/"+web.ID+"/review", req, 400, nil)
	}
	bad := &base.BrowserSimulation{Network: base.BrowserNetworkMode_BROWSER_NETWORK_MODE_INTERRUPT, OfflineNodeId: "open", OnlineNodeId: "missing"}
	req.Browser.Environment = &browserEnvironment{Simulation: bad}
	f.request(t, "POST", "programs/"+web.ID+"/review", req, 400, nil)
	require.Zero(t, f.opened.Load())
	require.Zero(t, f.native.Load())
}

func TestSimulatorNavigationRequiresReviewedPublicAddress(t *testing.T) {
	step := execution.Step{Kind: "navigate"}
	require.NoError(t, checkDeviceStep(step, 0, true))
	require.Error(t, checkDeviceStep(step, 0, false))
	for _, address := range []string{"file:///private", "https://private@example.org/", "https://fixture.test/#token", "https://fixture.test/?q=private", "https://fixture.test/reset/private"} {
		step.Target = address
		require.Error(t, checkDeviceStep(step, 0, true))
		require.Error(t, checkDeviceStep(step, 0, false))
	}
	step.Target = "https://fixture.test/home"
	require.NoError(t, checkDeviceStep(step, 0, false))
	require.Error(t, checkDeviceStep(step, 1, true))
	step.Arguments = map[string]any{"override": true}
	require.Error(t, checkDeviceStep(step, 0, true))
	require.Error(t, checkDeviceStep(step, 0, false))
}

func TestBrowserReportUsesOnlyReviewedLabels(t *testing.T) {
	f, web, req := studioSetup(t)
	req.Browser.After = nil
	update := func(label string) {
		t.Helper()
		var def browser.WorkflowDefinitionV2
		require.NoError(t, protojson.Unmarshal(web.Definition, &def))
		def.Nodes[0].Action.Metadata = &actions.ActionMetadata{Label: proto.String(label)}
		raw, err := protojson.Marshal(&def)
		require.NoError(t, err)
		web.Definition = raw
		f.request(t, "POST", "programs", web, 200, &web)
		req.Version = web.Version
	}
	update("Open field notes")
	confirmation := f.approve(t, web, req)
	var link origin
	f.request(t, "POST", "programs/"+web.ID+"/run", confirmation, 200, &link)
	update("Later revision")
	path := "origins?execution_id=" + link.ExecutionID
	body := f.request(t, "GET", path, nil, 200, nil)
	require.Contains(t, body, `"labels":{"open":"Open field notes"}`)
	require.NotContains(t, body, "Later revision")
	require.NotContains(t, body, "127.0.0.1")
	require.NotContains(t, f.request(t, "GET", "origins", nil, 200, nil), "Open field notes")
	f.request(t, "GET", path+"&execution_id="+link.ExecutionID, nil, 400, nil)
	f.owner = "another"
	require.JSONEq(t, `{"origins":[]}`, f.request(t, "GET", path, nil, 200, nil))
}

func TestErasedBrowserReviewDoesNotReplay(t *testing.T) {
	f, web, request := studioSetup(t)
	ctx := t.Context()
	_, err := f.db.ExecContext(ctx, "CREATE TABLE executions(id TEXT PRIMARY KEY);"+BrowserRetentionSchema())
	require.NoError(t, err)
	confirmed := f.approve(t, web, request)
	path := "programs/" + web.ID + "/run"
	f.request(t, "POST", path, confirmed, 200, nil)
	require.Equal(t, int32(1), f.native.Load())
	_, err = f.db.ExecContext(ctx, "INSERT INTO executions VALUES(?)", confirmed.Approval.ID)
	require.NoError(t, err)
	_, err = f.db.ExecContext(ctx, "DELETE FROM executions WHERE id=?", confirmed.Approval.ID)
	require.NoError(t, err)
	require.JSONEq(t, `{"origins":[]}`, f.request(t, "GET", "origins", nil, 200, nil))
	var count int
	require.NoError(t, f.db.QueryRowContext(ctx, "SELECT count(*) FROM workbench_runs").Scan(&count))
	require.Equal(t, 1, count)
	// A repeated approval cannot redispatch either side, even when the
	// execution no longer exists and the signature has not expired.
	f.mode = "capacity"
	f.request(t, "POST", path, confirmed, 409, nil)
	f.clock.Advance(6 * time.Minute)
	f.request(t, "POST", path, confirmed, 428, nil)
	require.Equal(t, int32(1), f.opened.Load())
	require.Equal(t, int32(1), f.native.Load())
	f.mode = ""
	f.request(t, "POST", path, f.approve(t, web, request), 200, nil)
	require.Equal(t, int32(2), f.opened.Load())
	var size int
	require.NoError(t, f.db.QueryRowContext(ctx, "SELECT count(*),max(length(fingerprint)) FROM workbench_claimed_reviews").Scan(&count, &size))
	require.Equal(t, 1, count)
	require.Equal(t, 32, size)
}
