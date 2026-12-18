package capture

import (
	"context"
	"errors"
	"fmt"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apiidentity "github.com/vrooli/api-core/identity"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	"google.golang.org/protobuf/proto"

	actionsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basebase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	capturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture"
	captureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture/captureconnect"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	workflowsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
)

type captureServiceAdmissionFixture struct {
	principal apiidentity.Principal
	err       error
	calls     int
	limit     bool
}

type retryableCaptureLimit struct{}

func (retryableCaptureLimit) Error() string             { return "capture rate limited" }
func (retryableCaptureLimit) RetryAfter() time.Duration { return 2200 * time.Millisecond }

func (a *captureServiceAdmissionFixture) Admit(context.Context, http.Header) (apiidentity.Principal, func(), error) {
	a.calls++
	return a.principal, func() {}, a.err
}

func (a *captureServiceAdmissionFixture) Authenticate(context.Context, http.Header) (apiidentity.Principal, error) {
	return a.principal, a.err
}

func (a *captureServiceAdmissionFixture) IsLimitError(error) bool { return a.limit }

type captureHistoryStoreFixture struct{ record CaptureRequestRecord }

func (s captureHistoryStoreFixture) Create(context.Context, CaptureRequestRecord) (CaptureRequestRecord, bool, error) {
	return CaptureRequestRecord{}, false, errors.New("unused")
}
func (s captureHistoryStoreFixture) Get(context.Context, string) (CaptureRequestRecord, error) {
	return s.record, nil
}
func (s captureHistoryStoreFixture) Complete(context.Context, string, string) error { return nil }
func (s captureHistoryStoreFixture) Fail(context.Context, string, string) error     { return nil }

func TestCaptureServiceRejectsMissingAndWrongServiceTokensBeforeExecution(t *testing.T) {
	for _, tc := range []struct {
		name      string
		token     string
		wantCalls int
	}{
		{name: "missing token", wantCalls: 0},
		{name: "wrong token", token: "Bearer bad", wantCalls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exec := &fakeExecutor{}
			admission := &captureServiceAdmissionFixture{err: errors.New("service token rejected")}
			_, srv := newTestServer(t, Deps{Executor: exec, ServiceAdmission: admission})
			client := captureconnect.NewCaptureServiceClient(srv.Client(), srv.URL)
			req := connect.NewRequest(&capturev1.CaptureRequest{Url: "https://example.com"})
			if tc.token != "" {
				req.Header().Set("Authorization", tc.token)
			}
			_, err := client.Capture(context.Background(), req)
			require.Error(t, err)
			require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
			require.Equal(t, tc.wantCalls, admission.calls)
			require.Zero(t, exec.Calls, "authorization failure must happen before workflow execution")
		})
	}
}

func TestCaptureServiceRejectsOversizedRequestBeforeExecution(t *testing.T) {
	exec := &fakeExecutor{}
	client, _ := newTestServer(t, Deps{Executor: exec})
	_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{Url: "https://example.com/" + strings.Repeat("a", 70<<10)}))
	require.Error(t, err)
	require.Zero(t, exec.Calls, "oversized requests must be rejected before execution")
}

func TestCaptureServiceMapsBoundedLaneExhaustionToResourceExhausted(t *testing.T) {
	exec := &fakeExecutor{}
	admission := &captureServiceAdmissionFixture{err: errors.New("bounded service lane limit"), limit: true}
	client, _ := newTestServer(t, Deps{Executor: exec, ServiceAdmission: admission})
	req := connect.NewRequest(&capturev1.CaptureRequest{Url: "https://example.com"})
	req.Header().Set("Authorization", "Bearer service-token")
	_, err := client.Capture(context.Background(), req)
	require.Error(t, err)
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
	require.Zero(t, exec.Calls)
}

func TestCaptureServiceReturnsRetryAfterForBoundedLane(t *testing.T) {
	admission := &captureServiceAdmissionFixture{err: retryableCaptureLimit{}, limit: true}
	client, _ := newTestServer(t, Deps{Executor: &fakeExecutor{}, ServiceAdmission: admission})
	req := connect.NewRequest(&capturev1.CaptureRequest{Url: "https://example.com"})
	req.Header().Set("Authorization", "Bearer service-token")
	_, err := client.Capture(context.Background(), req)
	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	require.Equal(t, connect.CodeResourceExhausted, connectErr.Code())
	require.Equal(t, "3", connectErr.Meta().Get("Retry-After"))
}

func TestCaptureServiceAdmitsVerifiedServiceAndRunsCapture(t *testing.T) {
	exec := &fakeExecutor{}
	principal := apiidentity.Principal{Kind: apiidentity.ActorService, Subject: "experience-manager-bas-capture", Verified: true, Issuer: "scenario-authenticator", Audience: "scenario-authenticator:device-control", Scopes: []string{"device-control:capture"}}
	admission := &captureServiceAdmissionFixture{principal: principal}
	mount := Module(Deps{Executor: exec, ServiceAdmission: admission, Logger: logrus.New(), CapturesRoot: t.TempDir()})
	mux := http.NewServeMux()
	mux.Handle(mount.Path, mount.Handler)
	srv := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := monetization.WithUserIdentity(r.Context(), "stale-user@example.com")
		ctx = monetization.WithSnapshot(ctx, &monetization.Snapshot{UserIdentity: "stale-user@example.com"})
		mux.ServeHTTP(w, r.WithContext(ctx))
	}))
	t.Cleanup(srv.Close)
	client := captureconnect.NewCaptureServiceClient(srv.Client(), srv.URL)
	req := connect.NewRequest(&capturev1.CaptureRequest{Url: "https://example.com"})
	req.Header().Set("Authorization", "Bearer service-token")
	_, err := client.Capture(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, 1, admission.calls)
	require.Equal(t, 1, exec.Calls)
	require.Equal(t, 1, exec.SystemCaptureCalls, "verified service capture must use the isolated workflow admission path")
	require.Empty(t, exec.LastUserIdentity, "service capture must not inherit a customer quota identity")
	require.False(t, exec.HadEntitlement, "service capture must not inherit a customer entitlement snapshot")
}

func TestCaptureServiceKeepsOrdinaryAuthenticatedAccountPath(t *testing.T) {
	exec := &fakeExecutor{}
	admission := &captureServiceAdmissionFixture{err: errors.New("service lane must not be used for ordinary account")}
	mount := Module(Deps{Executor: exec, ServiceAdmission: admission, Logger: logrus.New(), CapturesRoot: t.TempDir()})
	mux := http.NewServeMux()
	mux.Handle(mount.Path, mount.Handler)
	srv := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := monetization.WithUserIdentity(r.Context(), "alice@example.com")
		mux.ServeHTTP(w, r.WithContext(ctx))
	}))
	t.Cleanup(srv.Close)
	client := captureconnect.NewCaptureServiceClient(srv.Client(), srv.URL)
	_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{Url: "https://example.com"}))
	require.NoError(t, err)
	require.Zero(t, admission.calls, "ordinary authenticated users must stay on normal workflow quota admission")
	require.Equal(t, 1, exec.Calls)
	require.Zero(t, exec.SystemCaptureCalls)
}

func TestCaptureHistoryRejectsCaptureOnlyPrincipalAndKeepsAuthenticatedLookup(t *testing.T) {
	principal := apiidentity.Principal{Kind: apiidentity.ActorService, Subject: "experience-manager-bas-capture", Verified: true, Issuer: "scenario-authenticator", Audience: "scenario-authenticator:device-control", Scopes: []string{"device-control:capture"}}
	admission := &captureServiceAdmissionFixture{principal: principal}
	store := captureHistoryStoreFixture{record: CaptureRequestRecord{RequestToken: "known", ExecutionID: "execution-id", State: "completed", ResponseJSON: `{"executionId":"execution-id"}`}}
	svc := &service{deps: Deps{ServiceAdmission: admission, RequestStore: store}}

	serviceRequest := connect.NewRequest(&capturev1.GetCaptureByRequestTokenRequest{RequestToken: "known"})
	serviceRequest.Header().Set("Authorization", "Bearer service-token")
	_, err := svc.GetCaptureByRequestToken(context.Background(), serviceRequest)
	require.Error(t, err)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "capture-only service identity cannot read capture history")

	userCtx := monetization.WithUserIdentity(context.Background(), "alice@example.com")
	userRequest := connect.NewRequest(&capturev1.GetCaptureByRequestTokenRequest{RequestToken: "known"})
	response, err := svc.GetCaptureByRequestToken(userCtx, userRequest)
	require.NoError(t, err)
	require.Equal(t, capturev1.GetCaptureByRequestTokenResponse_STATE_COMPLETED, response.Msg.GetState())
	_, err = svc.GetCaptureByRequestToken(context.Background(), connect.NewRequest(&capturev1.GetCaptureByRequestTokenRequest{RequestToken: "known"}))
	require.Error(t, err)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "history lookup requires an ordinary authenticated account")
}

// newTestServer wires the service through the generated Connect HTTP
// handler so tests exercise codec + header propagation in addition to
// the in-process Capture method.
func newTestServer(t *testing.T, deps Deps) (captureconnect.CaptureServiceClient, *httptest.Server) {
	t.Helper()
	if deps.Logger == nil {
		deps.Logger = logrus.New()
	}
	if deps.Now == nil {
		deps.Now = func() time.Time { return time.Unix(0, 0) }
	}
	if deps.CapturesRoot == "" {
		deps.CapturesRoot = t.TempDir()
	}
	mount := Module(deps)
	mux := http.NewServeMux()
	mux.Handle(mount.Path, mount.Handler)
	srv := testutil.StartHTTPServer(t, mux)
	t.Cleanup(srv.Close)
	client := captureconnect.NewCaptureServiceClient(srv.Client(), srv.URL)
	return client, srv
}

func TestCapture_HappyPath_Screenshot(t *testing.T) {
	exec := &fakeExecutor{}
	client, _ := newTestServer(t, Deps{Executor: exec})

	resp, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url: "https://example.com",
	}))
	require.NoError(t, err)
	require.False(t, resp.Msg.DryRun)
	require.Len(t, resp.Msg.Artifacts, 1)
	require.Equal(t, capturev1.CaptureType_CAPTURE_TYPE_SCREENSHOT, resp.Msg.Artifacts[0].Type)
	require.Regexp(t, `^bas-capture://[0-9a-f-]+/screenshot$`, resp.Msg.Artifacts[0].Reference)

	require.Equal(t, 1, exec.Calls)
	require.NotNil(t, exec.LastReq)
	require.NotNil(t, exec.LastReq.FlowDefinition)
	require.Len(t, exec.LastReq.FlowDefinition.Nodes, 2)
	nav := exec.LastReq.FlowDefinition.Nodes[0].GetAction().GetNavigate()
	require.NotNil(t, nav)
	require.Equal(t, "https://example.com", nav.Url)
	require.Equal(t, "generic-navigation", resp.Msg.GetReadiness().GetSelectedStrategy())
	require.Equal(t, "ready", resp.Msg.GetReadiness().GetOutcome())
}

func TestCapture_RequestedImageFollowsReadiness(t *testing.T) {
	for _, selector := range []string{"", "#panel"} {
		t.Run(selector, func(t *testing.T) {
			exec := &fakeExecutor{}
			client, _ := newTestServer(t, Deps{Executor: exec})
			_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
				Url: "https://example.com", Captures: []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_SCREENSHOT}, ScreenshotSelector: selector,
				WaitFor: &capturev1.WaitFor{Spec: &capturev1.WaitFor_Selector{Selector: "#ready"}},
			}))
			require.NoError(t, err)
			flow := exec.LastReq.GetFlowDefinition()
			require.Len(t, flow.Nodes, 3)
			for i, kind := range []actionsv1.ActionType{actionsv1.ActionType_ACTION_TYPE_NAVIGATE, actionsv1.ActionType_ACTION_TYPE_WAIT, actionsv1.ActionType_ACTION_TYPE_SCREENSHOT} {
				require.Equal(t, kind, flow.Nodes[i].GetAction().GetType())
				if i > 0 {
					require.Equal(t, flow.Nodes[i-1].Id, flow.Edges[i-1].Source)
					require.Equal(t, flow.Nodes[i].Id, flow.Edges[i-1].Target)
				}
			}
			require.Equal(t, selector, flow.Nodes[2].GetAction().GetScreenshot().GetSelector())
			require.NotNil(t, flow.Nodes[2].GetAction().GetScreenshot().FullPage)
			require.False(t, flow.Nodes[2].GetAction().GetScreenshot().GetFullPage())
			require.Equal(t, "capture", exec.LastReq.GetParameters().GetArtifactConfig().GetProfile())
		})
	}
}

func TestCapture_FailedExecutionExportsResultThenReturnsConnectErrorWithoutArtifacts(t *testing.T) {
	executionID := "745c1553-890d-4b1b-b2a4-d6bf538e5d4f"
	failure := "driver session capacity reached"
	exec := &fakeExecutor{Resp: &basexecution.ExecuteAdhocResponse{
		ExecutionId: executionID,
		Status:      basebase.ExecutionStatus_EXECUTION_STATUS_FAILED,
		Error:       &failure,
	}, ExportLayout: map[string]string{"result.json": `{"status":"failed","error":"driver session capacity reached"}`}}
	client, _ := newTestServer(t, Deps{Executor: exec})

	resp, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{Url: "https://example.com"}))
	require.Nil(t, resp)
	require.Error(t, err)
	require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	require.Contains(t, err.Error(), executionID)
	require.Contains(t, err.Error(), "driver session capacity reached")
	require.Equal(t, 1, exec.ExportCalls, "failed executions must persist their authoritative result")
	result, readErr := os.ReadFile(filepath.Join(exec.LastExportDir, "result.json"))
	require.NoError(t, readErr)
	require.Contains(t, string(result), `"status":"failed"`)
	require.Contains(t, string(result), failure)
}

func TestCaptureReadinessDiagnosticsCarriesDeclaredProfileProvenance(t *testing.T) {
	diagnostics := captureReadinessDiagnosticsWithResolution(nil, "declared-surface", "ready", 42, "", ReadinessResolution{
		ProfileVersion:     "experience-readiness-profile/v1",
		Route:              "/results",
		RequiredSurfaceIDs: []string{"summary", "results"},
	})
	require.Equal(t, "experience-readiness-profile/v1", diagnostics.GetProfileVersion())
	require.Equal(t, "/results", diagnostics.GetRoute())
	require.Equal(t, []string{"summary", "results"}, diagnostics.GetRequiredSurfaceIds())
}

func TestCaptureReadinessDiagnosticsCarriesNavigationAndWaitTiming(t *testing.T) {
	diagnostics := captureReadinessDiagnosticsWithTiming(nil, "declared-surface", "ready", 190, "", ReadinessResolution{}, readinessTimelineTiming{navigationMS: 120, readinessWaitMS: 70})
	require.EqualValues(t, 120, diagnostics.GetNavigationDurationMs())
	require.EqualValues(t, 70, diagnostics.GetReadinessWaitDurationMs())
}

func TestBuildAdhocRequest_AppliesDirectionAfterReadiness(t *testing.T) {
	direction := "rtl"
	req, err := buildAdhocRequest("https://example.com", &capturev1.CaptureRequest{Direction: direction}, 1440, 900, nil)
	require.NoError(t, err)
	require.Len(t, req.FlowDefinition.Nodes, 3)
	require.Equal(t, actionsv1.ActionType_ACTION_TYPE_EVALUATE, req.FlowDefinition.Nodes[1].GetAction().GetType())
	require.Contains(t, req.FlowDefinition.Nodes[1].GetAction().GetEvaluate().GetExpression(), "document.documentElement.dir")
}

func TestBuildAdhocRequest_CaptureDeviceScale(t *testing.T) {
	profile := &basebase.BrowserProfile{
		Preset: proto.String("balanced"),
		Fingerprint: &basebase.FingerprintSettings{
			DeviceScaleFactor: proto.Float64(3),
			Locale:            proto.String("en-GB"),
		},
		HeaderOrigins: []string{"https://example.com"}, ExtraHeaders: map[string]string{"X-Fixture": "preserved"},
	}
	for _, tc := range []struct {
		name    string
		scale   *float64
		profile *basebase.BrowserProfile
	}{
		{"one", proto.Float64(1), nil},
		{"fractional", proto.Float64(0.5), nil},
		{"two", proto.Float64(2), nil},
		{"override-profile", proto.Float64(1), profile},
		{"profile-without-fingerprint", proto.Float64(2), &basebase.BrowserProfile{Preset: proto.String("balanced")}},
		{"omitted-preserves-profile", nil, profile},
		{"omitted-preserves-default", nil, nil},
	} {
		for _, preset := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/preset=%t", tc.name, preset), func(t *testing.T) {
				dimensions := &capturev1.Dimensions{DeviceScaleFactor: tc.scale}
				if preset {
					dimensions.Preset = capturev1.DimensionsPreset_DIMENSIONS_PRESET_DESKTOP
				} else {
					dimensions.Width, dimensions.Height = proto.Int32(1280), proto.Int32(720)
				}
				msg := &capturev1.CaptureRequest{Dimensions: dimensions, BrowserProfile: tc.profile}
				original := proto.Clone(msg)
				width, height, err := resolveDimensions(dimensions)
				require.NoError(t, err)
				req, err := buildAdhocRequest("https://fixture.test", msg, width, height, nil)
				require.NoError(t, err)
				require.True(t, proto.Equal(original, msg), "capture translation must not mutate the caller's profile")
				got := req.GetParameters().GetBrowserProfile()
				if tc.scale == nil {
					require.True(t, proto.Equal(tc.profile, got), "an omitted scale must retain profile/default policy")
					return
				}
				require.NotNil(t, got.GetFingerprint())
				require.NotNil(t, got.GetFingerprint().DeviceScaleFactor)
				require.Equal(t, *tc.scale, got.GetFingerprint().GetDeviceScaleFactor())
				if tc.profile != nil {
					expected := proto.Clone(tc.profile).(*basebase.BrowserProfile)
					if expected.Fingerprint == nil {
						expected.Fingerprint = &basebase.FingerprintSettings{}
					}
					expected.Fingerprint.DeviceScaleFactor = tc.scale
					require.True(t, proto.Equal(expected, got), "unrelated profile fields must survive the override")
					require.NotSame(t, tc.profile, got)
				}
			})
		}
	}
}

func TestCapture_ReadinessWaitsFollowNavigation(t *testing.T) {
	tests := []struct {
		name   string
		wait   *capturev1.WaitFor
		assert func(t *testing.T, nodes []*workflowsv1.WorkflowNodeV2)
	}{
		{
			name: "duration",
			wait: &capturev1.WaitFor{Spec: &capturev1.WaitFor_TimeoutMs{TimeoutMs: 3000}},
			assert: func(t *testing.T, nodes []*workflowsv1.WorkflowNodeV2) {
				require.EqualValues(t, 3000, nodes[1].GetAction().GetWait().GetDurationMs())
			},
		},
		{
			name: "selector",
			wait: &capturev1.WaitFor{Spec: &capturev1.WaitFor_Selector{Selector: "[data-testid=ready]"}},
			assert: func(t *testing.T, nodes []*workflowsv1.WorkflowNodeV2) {
				require.Equal(t, "[data-testid=ready]", nodes[1].GetAction().GetWait().GetSelector())
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := buildAdhocRequest("https://example.com", &capturev1.CaptureRequest{WaitFor: tt.wait}, 1440, 900, nil)
			require.NoError(t, err)
			nodes := req.GetFlowDefinition().GetNodes()
			require.Len(t, nodes, 3)
			require.NotNil(t, nodes[0].GetAction().GetNavigate())
			require.NotNil(t, nodes[1].GetAction().GetWait())
			require.Len(t, req.GetFlowDefinition().GetEdges(), 2)
			require.Equal(t, nodes[0].GetId(), req.GetFlowDefinition().GetEdges()[0].GetSource())
			require.Equal(t, nodes[1].GetId(), req.GetFlowDefinition().GetEdges()[0].GetTarget())
			tt.assert(t, nodes)
		})
	}
}

func TestCapture_NetworkIdleIsADeclaredPostNavigationWait(t *testing.T) {
	req, err := buildAdhocRequest("https://example.com", &capturev1.CaptureRequest{WaitFor: &capturev1.WaitFor{Spec: &capturev1.WaitFor_Networkidle{Networkidle: true}}}, 1440, 900, nil)
	require.NoError(t, err)
	nodes := req.GetFlowDefinition().GetNodes()
	require.Len(t, nodes, 2)
	require.Equal(t, actionsv1.NavigateWaitEvent_NAVIGATE_WAIT_EVENT_NETWORKIDLE, nodes[0].GetAction().GetNavigate().GetWaitUntil())
}

func TestAppendPostNavigationWaitInsertsProfileReadinessBeforeFollowers(t *testing.T) {
	req, err := buildAdhocRequest("https://example.com", &capturev1.CaptureRequest{Captures: []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_CONSOLE_LOGS}}, 1440, 900, nil)
	require.NoError(t, err)
	appendPostNavigationWait(req, &actionsv1.WaitParams{WaitFor: &actionsv1.WaitParams_Selector{Selector: "[data-testid=results]"}})
	flow := req.GetFlowDefinition()
	require.Len(t, flow.GetNodes(), 2)
	var waitID string
	for _, node := range flow.GetNodes() {
		if node.GetAction().GetWait() != nil {
			waitID = node.GetId()
			require.Equal(t, "[data-testid=results]", node.GetAction().GetWait().GetSelector())
		}
	}
	require.NotEmpty(t, waitID)
	for _, edge := range flow.GetEdges() {
		if edge.GetTarget() == waitID {
			require.Equal(t, flow.GetNodes()[0].GetId(), edge.GetSource())
		}
		if edge.GetSource() == waitID {
			require.NotEqual(t, waitID, edge.GetTarget())
		}
	}
}

func TestAppendPostNavigationWaitsChainsEveryDeclaredSurface(t *testing.T) {
	req, err := buildAdhocRequest("https://example.com", &capturev1.CaptureRequest{Captures: []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_CONSOLE_LOGS}}, 1440, 900, nil)
	require.NoError(t, err)
	appendPostNavigationWaits(req, []*actionsv1.WaitParams{
		{WaitFor: &actionsv1.WaitParams_Selector{Selector: "[data-testid=summary]"}},
		{WaitFor: &actionsv1.WaitParams_Selector{Selector: "[data-testid=results]"}},
	})
	flow := req.GetFlowDefinition()
	require.Len(t, flow.GetNodes(), 3)
	var waits []*workflowsv1.WorkflowNodeV2
	for _, node := range flow.GetNodes() {
		if node.GetAction().GetWait() != nil {
			waits = append(waits, node)
		}
	}
	require.Len(t, waits, 2)
	require.Equal(t, "[data-testid=summary]", waits[0].GetAction().GetWait().GetSelector())
	require.Equal(t, "[data-testid=results]", waits[1].GetAction().GetWait().GetSelector())
	var chained bool
	for _, edge := range flow.GetEdges() {
		if edge.GetSource() == waits[0].GetId() && edge.GetTarget() == waits[1].GetId() {
			chained = true
		}
	}
	require.True(t, chained)
}

func TestPostReadinessDelayFollowsDeclaredReadiness(t *testing.T) {
	request, err := buildAdhocRequest("https://example.com", &capturev1.CaptureRequest{PostReadinessDelayMs: 1200}, 1440, 900, nil)
	require.NoError(t, err)
	appendPostNavigationWaits(request, []*actionsv1.WaitParams{{WaitFor: &actionsv1.WaitParams_Selector{Selector: "[data-testid=ready]"}}})
	flow := request.GetFlowDefinition()
	var navigation, ready, delay string
	for _, node := range flow.GetNodes() {
		if node.GetAction().GetNavigate() != nil {
			navigation = node.GetId()
		}
		if wait := node.GetAction().GetWait(); wait != nil {
			if wait.GetSelector() == "[data-testid=ready]" {
				ready = node.GetId()
			}
			if wait.GetDurationMs() == 1200 {
				delay = node.GetId()
			}
		}
	}
	require.NotEmpty(t, navigation)
	require.NotEmpty(t, ready)
	require.NotEmpty(t, delay)
	links := map[string]string{}
	for _, edge := range flow.GetEdges() {
		links[edge.GetSource()] = edge.GetTarget()
	}
	require.Equal(t, ready, links[navigation])
	require.Equal(t, delay, links[ready])
}

func TestPostReadinessDelayFollowsExplicitWait(t *testing.T) {
	req, err := buildAdhocRequest("https://example.com", &capturev1.CaptureRequest{
		WaitFor: &capturev1.WaitFor{Spec: &capturev1.WaitFor_Selector{Selector: "#ready"}}, PostReadinessDelayMs: 800,
	}, 1440, 900, nil)
	require.NoError(t, err)
	nodes := req.GetFlowDefinition().GetNodes()
	require.Equal(t, "#ready", nodes[1].GetAction().GetWait().GetSelector())
	require.EqualValues(t, 800, nodes[2].GetAction().GetWait().GetDurationMs())
	require.Equal(t, nodes[1].GetId(), req.GetFlowDefinition().GetEdges()[1].GetSource())
	require.Equal(t, nodes[2].GetId(), req.GetFlowDefinition().GetEdges()[1].GetTarget())
}

func TestCapture_MultiCapture_ScreenshotConsoleNetwork(t *testing.T) {
	exec := &fakeExecutor{}
	client, _ := newTestServer(t, Deps{Executor: exec})

	resp, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url: "https://example.com",
		Captures: []capturev1.CaptureType{
			capturev1.CaptureType_CAPTURE_TYPE_SCREENSHOT,
			capturev1.CaptureType_CAPTURE_TYPE_CONSOLE_LOGS,
			capturev1.CaptureType_CAPTURE_TYPE_NETWORK,
		},
	}))
	require.NoError(t, err)
	require.Len(t, resp.Msg.Artifacts, 3)
	types := []capturev1.CaptureType{
		resp.Msg.Artifacts[0].Type, resp.Msg.Artifacts[1].Type, resp.Msg.Artifacts[2].Type,
	}
	require.ElementsMatch(t, []capturev1.CaptureType{
		capturev1.CaptureType_CAPTURE_TYPE_SCREENSHOT,
		capturev1.CaptureType_CAPTURE_TYPE_CONSOLE_LOGS,
		capturev1.CaptureType_CAPTURE_TYPE_NETWORK,
	}, types)
}

func TestCapture_DimensionsPreset_Mobile(t *testing.T) {
	exec := &fakeExecutor{}
	client, _ := newTestServer(t, Deps{Executor: exec})

	_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url: "https://example.com",
		Dimensions: &capturev1.Dimensions{
			Preset: capturev1.DimensionsPreset_DIMENSIONS_PRESET_MOBILE,
		},
	}))
	require.NoError(t, err)
	params := exec.LastReq.Parameters
	require.NotNil(t, params.ViewportWidth)
	require.NotNil(t, params.ViewportHeight)
	require.EqualValues(t, 390, *params.ViewportWidth)
	require.EqualValues(t, 844, *params.ViewportHeight)
	settings := exec.LastReq.GetFlowDefinition().GetSettings()
	require.NotNil(t, settings)
	require.EqualValues(t, 390, settings.GetViewportWidth())
	require.EqualValues(t, 844, settings.GetViewportHeight())
}

func TestCapture_RejectsInvalidGeometryBeforeEffects(t *testing.T) {
	cases := []struct {
		name       string
		dimensions *capturev1.Dimensions
	}{
		{"width below minimum", &capturev1.Dimensions{Width: proto.Int32(99), Height: proto.Int32(720)}},
		{"width above maximum", &capturev1.Dimensions{Width: proto.Int32(4001), Height: proto.Int32(720)}},
		{"height below minimum", &capturev1.Dimensions{Width: proto.Int32(1280), Height: proto.Int32(99)}},
		{"height above maximum", &capturev1.Dimensions{Width: proto.Int32(1280), Height: proto.Int32(4001)}},
		{"explicit zero", &capturev1.Dimensions{Width: proto.Int32(0), Height: proto.Int32(720)}},
		{"scale below minimum", &capturev1.Dimensions{DeviceScaleFactor: proto.Float64(0.25)}},
		{"scale above maximum", &capturev1.Dimensions{DeviceScaleFactor: proto.Float64(4.01)}},
		{"scale zero", &capturev1.Dimensions{DeviceScaleFactor: proto.Float64(0)}},
		{"scale NaN", &capturev1.Dimensions{DeviceScaleFactor: proto.Float64(math.NaN())}},
		{"scale positive infinity", &capturev1.Dimensions{DeviceScaleFactor: proto.Float64(math.Inf(1))}},
		{"scale negative infinity", &capturev1.Dimensions{DeviceScaleFactor: proto.Float64(math.Inf(-1))}},
		{"width without height", &capturev1.Dimensions{Width: proto.Int32(1280)}},
	}
	for _, tc := range cases {
		for _, dryRun := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/dry=%t", tc.name, dryRun), func(t *testing.T) {
				exec := &fakeExecutor{}
				readiness := &fakeReadinessResolver{}
				client, _ := newTestServer(t, Deps{Executor: exec, ReadinessResolver: readiness})
				req := connect.NewRequest(&capturev1.CaptureRequest{Url: "http://127.0.0.1:1/never-navigate", Dimensions: tc.dimensions})
				if dryRun {
					req.Header().Set("X-Dry-Run", "true")
				}
				_, err := client.Capture(context.Background(), req)
				assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "error: %v", err)
				assert.Zero(t, exec.Calls, "invalid input must not execute")
				assert.Zero(t, exec.ExportCalls, "invalid input must not export")
				assert.Zero(t, readiness.Calls, "invalid input must not resolve readiness")
			})
		}
	}
}

func TestCapture_RejectsUnknownCaptureBeforeEffects(t *testing.T) {
	for _, captureType := range []capturev1.CaptureType{0, -1, 99} {
		t.Run(fmt.Sprint(captureType), func(t *testing.T) {
			exec := &fakeExecutor{}
			client, _ := newTestServer(t, Deps{Executor: exec})
			_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
				Url: "http://127.0.0.1:1/never-navigate", Captures: []capturev1.CaptureType{captureType},
			}))
			assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "error: %v", err)
			assert.Zero(t, exec.Calls)
			assert.Zero(t, exec.ExportCalls)
		})
	}
}

func TestCapture_AcceptsGeometryBoundsAndOmission(t *testing.T) {
	for name, dimensions := range map[string]*capturev1.Dimensions{
		"omitted":           nil,
		"empty":             {},
		"lower bounds":      {Width: proto.Int32(100), Height: proto.Int32(100), DeviceScaleFactor: proto.Float64(0.5)},
		"upper bounds":      {Width: proto.Int32(4000), Height: proto.Int32(4000), DeviceScaleFactor: proto.Float64(4)},
		"scale with preset": {Preset: capturev1.DimensionsPreset_DIMENSIONS_PRESET_MOBILE, DeviceScaleFactor: proto.Float64(1)},
	} {
		t.Run(name, func(t *testing.T) {
			exec := &fakeExecutor{}
			client, _ := newTestServer(t, Deps{Executor: exec})
			_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
				Url: "http://127.0.0.1:1/fake-executor", Dimensions: dimensions,
			}))
			require.NoError(t, err)
			require.Equal(t, 1, exec.Calls)
			require.Equal(t, 1, exec.ExportCalls)
		})
	}
}

func TestCapture_DimensionsExplicit_OverridesPreset(t *testing.T) {
	exec := &fakeExecutor{}
	client, _ := newTestServer(t, Deps{Executor: exec})

	w, h := int32(1200), int32(800)
	_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url: "https://example.com",
		Dimensions: &capturev1.Dimensions{
			Preset: capturev1.DimensionsPreset_DIMENSIONS_PRESET_MOBILE,
			Width:  &w,
			Height: &h,
		},
	}))
	require.NoError(t, err)
	require.EqualValues(t, 1200, *exec.LastReq.Parameters.ViewportWidth)
	require.EqualValues(t, 800, *exec.LastReq.Parameters.ViewportHeight)
	settings := exec.LastReq.GetFlowDefinition().GetSettings()
	require.EqualValues(t, 1200, settings.GetViewportWidth())
	require.EqualValues(t, 800, settings.GetViewportHeight())
}

func TestCapture_URLShorthand_ResolvesScenarioSlug(t *testing.T) {
	exec := &fakeExecutor{}
	resolver := &fakeResolver{URL: "http://127.0.0.1:9101"}
	client, _ := newTestServer(t, Deps{Executor: exec, Resolver: resolver})

	_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url: "scenario=app-monitor,path=/dashboard",
	}))
	require.NoError(t, err)
	require.NotNil(t, exec.LastReq.Parameters.StartUrl)
	require.Equal(t, "http://127.0.0.1:9101/dashboard", *exec.LastReq.Parameters.StartUrl)
	nav := exec.LastReq.FlowDefinition.Nodes[0].GetAction().GetNavigate()
	require.Equal(t, "http://127.0.0.1:9101/dashboard", nav.Url)
}

func TestCapture_URLShorthand_PrefersScenarioUIPort(t *testing.T) {
	exec := &fakeExecutor{}
	resolver := &fakeResolver{URL: "http://127.0.0.1:9101", UIURL: "http://127.0.0.1:9201"}
	client, _ := newTestServer(t, Deps{Executor: exec, Resolver: resolver})

	_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url: "scenario=react-component-library,path=/assets/Button?tab=preview",
	}))
	require.NoError(t, err)
	require.Equal(t, "http://127.0.0.1:9201/assets/Button?tab=preview", *exec.LastReq.Parameters.StartUrl)
}

func TestCapture_DeclaredReadinessReportsObservedTerminalState(t *testing.T) {
	exec := &fakeExecutor{ExportFunc: func(_ *fakeExecutor, outputDir string) error {
		return os.WriteFile(filepath.Join(outputDir, "timeline.json"), []byte(`{"frames":[{"step_type":"navigate"},{"step_type":"wait","extracted_data_preview":{"experience_surface_state":"partial"}}]}`), 0o644)
	}}
	client, _ := newTestServer(t, Deps{
		Executor:          exec,
		Resolver:          &fakeResolver{URL: "http://127.0.0.1:9101"},
		ReadinessResolver: &fakeReadinessResolver{Resolution: ReadinessResolution{Waits: []*actionsv1.WaitParams{{WaitFor: &actionsv1.WaitParams_Selector{Selector: `[data-testid="results"]`}}}, ProfileVersion: "experience-readiness-profile/v1", Route: "/dashboard", RequiredSurfaceIDs: []string{"results"}}},
	})

	resp, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{Url: "scenario=app-monitor,path=/dashboard"}))
	require.NoError(t, err)
	require.Equal(t, "declared-surface", resp.Msg.GetReadiness().GetSelectedStrategy())
	require.Equal(t, "partial", resp.Msg.GetReadiness().GetOutcome())
	require.Equal(t, "experience-readiness-profile/v1", resp.Msg.GetReadiness().GetProfileVersion())
}

func TestCapture_AcknowledgesDelayWithoutReplacingReadiness(t *testing.T) {
	exec := &fakeExecutor{}
	readiness := &fakeReadinessResolver{Resolution: ReadinessResolution{Waits: []*actionsv1.WaitParams{{WaitFor: &actionsv1.WaitParams_Selector{Selector: "[data-testid=ready]"}}}}}
	client, _ := newTestServer(t, Deps{Executor: exec, Resolver: &fakeResolver{URL: "http://127.0.0.1:9101"}, ReadinessResolver: readiness})
	resp, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{Url: "scenario=app-monitor,path=/dashboard", PostReadinessDelayMs: 1200}))
	require.NoError(t, err)
	require.Equal(t, 1, readiness.Calls)
	require.Equal(t, "declared-surface", resp.Msg.GetReadiness().GetSelectedStrategy())
	require.EqualValues(t, 1200, resp.Msg.GetReadiness().GetPostReadinessDelayMs())
	_, err = client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{Url: "https://example.com", PostReadinessDelayMs: 30001}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestCapture_ExternalURLRetainsGenericReadinessWithoutProfileLookup(t *testing.T) {
	exec := &fakeExecutor{}
	readiness := &fakeReadinessResolver{Resolution: ReadinessResolution{Waits: []*actionsv1.WaitParams{{WaitFor: &actionsv1.WaitParams_Selector{Selector: `[data-testid="results"]`}}}}}
	client, _ := newTestServer(t, Deps{Executor: exec, ReadinessResolver: readiness})

	resp, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{Url: "https://example.com/results"}))
	require.NoError(t, err)
	require.Equal(t, 0, readiness.Calls)
	require.Equal(t, "generic-navigation", resp.Msg.GetReadiness().GetSelectedStrategy())
	require.Len(t, exec.LastReq.GetFlowDefinition().GetNodes(), 2)
}

func TestCapture_DeclaredRouteWithoutSurfacesExplainsGenericFallback(t *testing.T) {
	exec := &fakeExecutor{}
	client, _ := newTestServer(t, Deps{
		Executor:          exec,
		Resolver:          &fakeResolver{URL: "http://127.0.0.1:9101"},
		ReadinessResolver: &fakeReadinessResolver{Resolution: ReadinessResolution{ProfileVersion: "experience-readiness-profile/v1", Route: "/", RouteMatched: true}},
	})

	resp, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{Url: "scenario=app-monitor,path=/"}))
	require.NoError(t, err)
	require.Equal(t, "generic-navigation", resp.Msg.GetReadiness().GetSelectedStrategy())
	require.Equal(t, "declared readiness route has no bound required surfaces", resp.Msg.GetReadiness().GetFallbackReason())
}

func TestCapture_ExplicitWaitOverridesDeclaredReadiness(t *testing.T) {
	exec := &fakeExecutor{}
	readiness := &fakeReadinessResolver{Resolution: ReadinessResolution{Waits: []*actionsv1.WaitParams{{WaitFor: &actionsv1.WaitParams_Selector{Selector: `[data-testid="declared-ready"]`}}}}}
	client, _ := newTestServer(t, Deps{
		Executor:          exec,
		Resolver:          &fakeResolver{URL: "http://127.0.0.1:9101"},
		ReadinessResolver: readiness,
	})

	resp, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url:     "scenario=app-monitor,path=/dashboard",
		WaitFor: &capturev1.WaitFor{Spec: &capturev1.WaitFor_Selector{Selector: `[data-testid="caller-ready"]`}},
	}))
	require.NoError(t, err)
	require.Equal(t, 0, readiness.Calls)
	require.Equal(t, "explicit-selector", resp.Msg.GetReadiness().GetSelectedStrategy())
	nodes := exec.LastReq.GetFlowDefinition().GetNodes()
	require.Len(t, nodes, 3)
	require.Equal(t, `[data-testid="caller-ready"]`, nodes[1].GetAction().GetWait().GetSelector())
}

func TestCapture_DryRun_ShortCircuits(t *testing.T) {
	exec := &fakeExecutor{}
	client, _ := newTestServer(t, Deps{Executor: exec})

	req := connect.NewRequest(&capturev1.CaptureRequest{
		Url: "https://example.com",
		Captures: []capturev1.CaptureType{
			capturev1.CaptureType_CAPTURE_TYPE_SCREENSHOT,
			capturev1.CaptureType_CAPTURE_TYPE_NETWORK,
		},
		OutDir: "/tmp/dry",
	})
	req.Header().Set("X-Dry-Run", "true")
	resp, err := client.Capture(context.Background(), req)
	require.NoError(t, err)
	require.True(t, resp.Msg.DryRun)
	require.Equal(t, 0, exec.Calls, "executor must not be called for dry-run")
	require.Len(t, resp.Msg.Artifacts, 2)
	for _, a := range resp.Msg.Artifacts {
		require.Contains(t, a.Path, "/tmp/dry/")
	}
}

func TestCapture_HarvestArtifacts_ReadsExporterOutput(t *testing.T) {
	exec := &fakeExecutor{
		ExportLayout: map[string]string{
			"screenshots/step-01-nav.png": "fake-png-bytes",
			"console-logs.md":             "# console\n",
			"network-activity.md":         "# network\n",
		},
	}
	client, _ := newTestServer(t, Deps{Executor: exec})

	resp, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url:    "https://example.com",
		OutDir: t.TempDir(),
		Captures: []capturev1.CaptureType{
			capturev1.CaptureType_CAPTURE_TYPE_SCREENSHOT,
			capturev1.CaptureType_CAPTURE_TYPE_CONSOLE_LOGS,
			capturev1.CaptureType_CAPTURE_TYPE_NETWORK,
		},
	}))
	require.NoError(t, err)
	require.Equal(t, 1, exec.ExportCalls, "export seam reached exactly once")
	require.Len(t, resp.Msg.Artifacts, 3)

	byType := map[capturev1.CaptureType]*capturev1.CaptureArtifact{}
	for _, a := range resp.Msg.Artifacts {
		byType[a.Type] = a
	}
	shot := byType[capturev1.CaptureType_CAPTURE_TYPE_SCREENSHOT]
	require.NotNil(t, shot)
	require.Contains(t, shot.Path, "step-01-nav.png")
	require.EqualValues(t, len("fake-png-bytes"), shot.SizeBytes)
	require.NotEqual(t, "true", shot.Metadata["unavailable"], "real screenshot must not be marked unavailable")

	console := byType[capturev1.CaptureType_CAPTURE_TYPE_CONSOLE_LOGS]
	require.NotNil(t, console)
	require.EqualValues(t, len("# console\n"), console.SizeBytes)

	network := byType[capturev1.CaptureType_CAPTURE_TYPE_NETWORK]
	require.NotNil(t, network)
	require.EqualValues(t, len("# network\n"), network.SizeBytes)
}

func TestCapture_HarvestsVideoRecordingFromExporter(t *testing.T) {
	exec := &fakeExecutor{ExportLayout: map[string]string{
		"videos/page-1.webm": "finalized webm bytes",
	}}
	client, _ := newTestServer(t, Deps{Executor: exec})

	resp, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url:      "https://example.com",
		OutDir:   t.TempDir(),
		Captures: []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_VIDEO},
	}))
	require.NoError(t, err)
	require.True(t, exec.LastOpts.RequiresVideo, "video capture must enable browser recording")
	require.Len(t, resp.Msg.Artifacts, 1)
	video := resp.Msg.Artifacts[0]
	require.Equal(t, capturev1.CaptureType_CAPTURE_TYPE_VIDEO, video.Type)
	require.Equal(t, "page-1.webm", video.Metadata["filename"])
	require.NotEqual(t, "true", video.Metadata["unavailable"])
	require.EqualValues(t, len("finalized webm bytes"), video.SizeBytes)
}

func TestCapture_HarvestArtifacts_MarksUnsupportedTypesUnavailable(t *testing.T) {
	exec := &fakeExecutor{} // no export layout — every file is missing
	client, _ := newTestServer(t, Deps{Executor: exec})

	resp, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url:    "https://example.com",
		OutDir: t.TempDir(),
		Captures: []capturev1.CaptureType{
			capturev1.CaptureType_CAPTURE_TYPE_VIDEO,
			capturev1.CaptureType_CAPTURE_TYPE_NETWORK,
			capturev1.CaptureType_CAPTURE_TYPE_PERFORMANCE,
		},
	}))
	require.NoError(t, err)
	require.Len(t, resp.Msg.Artifacts, 3)
	for _, a := range resp.Msg.Artifacts {
		require.Equal(t, "true", a.Metadata["unavailable"], "type %v must be flagged unavailable", a.Type)
	}
}

func TestCapture_ValidationErrors_InvalidArgument(t *testing.T) {
	type tc struct {
		name string
		req  *capturev1.CaptureRequest
		deps Deps
	}
	exec := &fakeExecutor{}
	width := int32(1200)

	cases := []tc{
		{
			name: "empty url",
			req:  &capturev1.CaptureRequest{Url: ""},
			deps: Deps{Executor: exec},
		},
		{
			name: "width without height",
			req: &capturev1.CaptureRequest{
				Url:        "https://example.com",
				Dimensions: &capturev1.Dimensions{Width: &width},
			},
			deps: Deps{Executor: exec},
		},
		{
			name: "unspecified capture type",
			req: &capturev1.CaptureRequest{
				Url:      "https://example.com",
				Captures: []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_UNSPECIFIED},
			},
			deps: Deps{Executor: exec},
		},
		{
			name: "malformed shorthand slug",
			req: &capturev1.CaptureRequest{
				Url: "scenario=BadSlug!,path=/",
			},
			deps: Deps{Executor: exec, Resolver: &fakeResolver{URL: "http://x"}},
		},
		{
			name: "shorthand without resolver",
			req:  &capturev1.CaptureRequest{Url: "scenario=app-monitor,path=/"},
			deps: Deps{Executor: exec},
		},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			client, _ := newTestServer(t, c.deps)
			_, err := client.Capture(context.Background(), connect.NewRequest(c.req))
			require.Error(t, err)
			var ce *connect.Error
			require.True(t, errors.As(err, &ce), "expected connect.Error, got %T", err)
			require.Equal(t, connect.CodeInvalidArgument, ce.Code(), "got code %s", ce.Code())
		})
	}
}

// --- Phase 1: interaction-aware perf capture --------------------------------

// scrollFlowJSON is a 2-node bas/flows-shape interaction: navigate (the flow's
// own entry) + a scroll-by-selector. The capture path prepends its own
// navigate-to-URL node and splices this flow after it.
const scrollFlowJSON = `{
  "metadata": {"name": "scroll-list", "version": "1"},
  "nodes": [
    {"id": "flow-scroll", "action": {"type": "ACTION_TYPE_SCROLL",
      "scroll": {"selector": "[data-testid='virtualized-list']", "delta_y": 2000}}}
  ]
}`

func TestCapture_InteractionFlow_SplicedAfterNavigate(t *testing.T) {
	exec := &fakeExecutor{}
	client, _ := newTestServer(t, Deps{Executor: exec})

	resp, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url:                 "https://example.com/list",
		Captures:            []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_PERFORMANCE},
		InteractionFlowJson: scrollFlowJSON,
	}))
	require.NoError(t, err)
	require.False(t, resp.Msg.DryRun)

	require.NotNil(t, exec.LastReq)
	def := exec.LastReq.FlowDefinition
	require.NotNil(t, def)
	// navigate node + spliced scroll node.
	require.Len(t, def.Nodes, 2)
	nav := def.Nodes[0].GetAction().GetNavigate()
	require.NotNil(t, nav)
	require.Equal(t, "https://example.com/list", nav.Url)
	scroll := def.Nodes[1].GetAction().GetScroll()
	require.NotNil(t, scroll, "spliced node must be the scroll interaction")
	require.Equal(t, "[data-testid='virtualized-list']", scroll.GetSelector())
	// An edge wires navigate → the interaction's first node so the scroll runs
	// inside the same perf-trace window, after the navigate.
	require.Len(t, def.Edges, 1)
	require.Equal(t, def.Nodes[0].GetId(), def.Edges[0].GetSource())
	require.Equal(t, def.Nodes[1].GetId(), def.Edges[0].GetTarget())

	// Perf trace was requested.
	require.Equal(t, 1, exec.Calls)
}

// A bas/flows body with short-form metadata (execution_mode:"observer",
// viewport settings) must splice identically to one fed through
// `execute-adhoc --flow-file` — i.e. the capture path applies the same compat
// normalization, not raw protojson.
func TestCapture_InteractionFlow_ShortFormMetadataNormalized(t *testing.T) {
	exec := &fakeExecutor{}
	client, _ := newTestServer(t, Deps{Executor: exec})

	flow := `{
	  "metadata": {"name": "scroll-list", "execution_mode": "observer", "reset": "none"},
	  "settings": {"viewport_width": 1440, "viewport_height": 900},
	  "nodes": [
	    {"id": "s", "action": {"type": "ACTION_TYPE_SCROLL", "scroll": {"selector": "[data-testid='list']", "delta_y": 1000}}}
	  ]
	}`
	resp, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url:                 "https://example.com/list",
		Captures:            []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_PERFORMANCE},
		InteractionFlowJson: flow,
	}))
	require.NoError(t, err)
	require.False(t, resp.Msg.DryRun)
	require.NotNil(t, exec.LastReq)
	require.Len(t, exec.LastReq.FlowDefinition.Nodes, 2)
	require.NotNil(t, exec.LastReq.FlowDefinition.Nodes[1].GetAction().GetScroll())
	require.EqualValues(t, 1440, exec.LastReq.FlowDefinition.GetSettings().GetViewportWidth())
	require.EqualValues(t, 900, exec.LastReq.FlowDefinition.GetSettings().GetViewportHeight())
}

func TestCapture_InteractionFlowViewportInheritanceAndOverride(t *testing.T) {
	flow := `{
	  "metadata": {"name": "mobile-interaction"},
	  "settings": {"viewport_width": 390, "viewport_height": 844},
	  "nodes": [{"id": "scroll", "action": {"type": "ACTION_TYPE_SCROLL", "scroll": {"delta_y": 120}}}]
	}`
	assertViewport := func(t *testing.T, exec *fakeExecutor, width, height int32) {
		t.Helper()
		require.NotNil(t, exec.LastReq)
		require.Equal(t, width, exec.LastReq.GetParameters().GetViewportWidth())
		require.Equal(t, height, exec.LastReq.GetParameters().GetViewportHeight())
		require.Equal(t, width, exec.LastReq.GetFlowDefinition().GetSettings().GetViewportWidth())
		require.Equal(t, height, exec.LastReq.GetFlowDefinition().GetSettings().GetViewportHeight())
	}

	t.Run("inherits mobile viewport from workflow", func(t *testing.T) {
		exec := &fakeExecutor{}
		client, _ := newTestServer(t, Deps{Executor: exec})
		_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
			Url: "https://example.com", InteractionFlowJson: flow,
		}))
		require.NoError(t, err)
		assertViewport(t, exec, 390, 844)
	})

	t.Run("workflow without viewport keeps capture default", func(t *testing.T) {
		exec := &fakeExecutor{}
		client, _ := newTestServer(t, Deps{Executor: exec})
		flowWithoutViewport := `{"metadata":{"name":"default-viewport"},"nodes":[{"id":"scroll","action":{"type":"ACTION_TYPE_SCROLL","scroll":{"delta_y":120}}}]}`
		_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
			Url: "https://example.com", InteractionFlowJson: flowWithoutViewport,
		}))
		require.NoError(t, err)
		assertViewport(t, exec, 1440, 900)
	})

	t.Run("explicit request viewport overrides workflow", func(t *testing.T) {
		exec := &fakeExecutor{}
		client, _ := newTestServer(t, Deps{Executor: exec})
		width, height := int32(1280), int32(800)
		_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
			Url: "https://example.com", InteractionFlowJson: flow,
			Dimensions: &capturev1.Dimensions{Width: &width, Height: &height},
		}))
		require.NoError(t, err)
		assertViewport(t, exec, 1280, 800)
	})

	t.Run("explicit preset overrides workflow viewport", func(t *testing.T) {
		exec := &fakeExecutor{}
		client, _ := newTestServer(t, Deps{Executor: exec})
		_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
			Url: "https://example.com", InteractionFlowJson: flow,
			Dimensions: &capturev1.Dimensions{Preset: capturev1.DimensionsPreset_DIMENSIONS_PRESET_DESKTOP},
		}))
		require.NoError(t, err)
		assertViewport(t, exec, 1440, 900)
	})

	t.Run("scale-only request inherits workflow viewport", func(t *testing.T) {
		exec := &fakeExecutor{}
		client, _ := newTestServer(t, Deps{Executor: exec})
		scale := 2.0
		_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
			Url: "https://example.com", InteractionFlowJson: flow,
			Dimensions: &capturev1.Dimensions{DeviceScaleFactor: &scale},
		}))
		require.NoError(t, err)
		assertViewport(t, exec, 390, 844)
		profile := exec.LastReq.GetParameters().GetBrowserProfile()
		require.NotNil(t, profile.GetFingerprint())
		require.Equal(t, scale, profile.GetFingerprint().GetDeviceScaleFactor())
	})

	t.Run("executionViewport alias is inherited", func(t *testing.T) {
		exec := &fakeExecutor{}
		client, _ := newTestServer(t, Deps{Executor: exec})
		aliasFlow := strings.Replace(flow, `"viewport_width": 390, "viewport_height": 844`, `"executionViewport": {"width": 390, "height": 844}`, 1)
		_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
			Url: "https://example.com", InteractionFlowJson: aliasFlow,
		}))
		require.NoError(t, err)
		assertViewport(t, exec, 390, 844)
	})
}

func TestCapture_InteractionFlowViewportInvalidBeforeExecutor(t *testing.T) {
	for name, settings := range map[string]string{
		"partial pair":    `{"viewport_width": 390}`,
		"invalid range":   `{"viewport_width": 99, "viewport_height": 844}`,
		"malformed width": `{"viewport_width":"wide", "viewport_height":844}`,
	} {
		t.Run(name, func(t *testing.T) {
			exec := &fakeExecutor{}
			readiness := &fakeReadinessResolver{}
			client, _ := newTestServer(t, Deps{Executor: exec, ReadinessResolver: readiness})
			flow := fmt.Sprintf(`{"settings":%s,"nodes":[{"id":"scroll","action":{"type":"ACTION_TYPE_SCROLL","scroll":{"delta_y":120}}}]}`, settings)
			_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
				Url: "https://example.com", InteractionFlowJson: flow,
			}))
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "error: %v", err)
			require.Zero(t, exec.Calls)
			require.Zero(t, exec.ExportCalls)
			require.Zero(t, readiness.Calls)
		})
	}
}

func TestCapture_EmptyInteractionFlow_PreservesNavigateOnly(t *testing.T) {
	exec := &fakeExecutor{}
	client, _ := newTestServer(t, Deps{Executor: exec})

	resp, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url:                 "https://example.com",
		Captures:            []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_PERFORMANCE},
		InteractionFlowJson: "",
	}))
	require.NoError(t, err)
	require.False(t, resp.Msg.DryRun)
	require.NotNil(t, exec.LastReq)
	require.Len(t, exec.LastReq.FlowDefinition.Nodes, 1)
	require.Empty(t, exec.LastReq.FlowDefinition.Edges)
}

func TestCapture_MalformedInteractionFlow_InvalidArgument(t *testing.T) {
	exec := &fakeExecutor{}
	client, _ := newTestServer(t, Deps{Executor: exec})

	_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url:                 "https://example.com",
		InteractionFlowJson: "{ not valid json",
	}))
	require.Error(t, err)
	var ce *connect.Error
	require.True(t, errors.As(err, &ce))
	require.Equal(t, connect.CodeInvalidArgument, ce.Code())
	require.Equal(t, 0, exec.Calls, "executor must not run on a malformed flow")
}

func TestCapture_RelativeOutDirResolvesUnderCapturesRoot(t *testing.T) {
	root := t.TempDir()
	exec := &fakeExecutor{ExportLayout: map[string]string{"screenshots/step-01.png": "png"}}
	client, _ := newTestServer(t, Deps{Executor: exec, CapturesRoot: root})

	resp, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url:      "https://example.com",
		OutDir:   "nested/bundle",
		Captures: []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_SCREENSHOT},
	}))
	require.NoError(t, err)
	wantPrefix := filepath.Join(root, "nested", "bundle") + string(filepath.Separator)
	require.Truef(t, strings.HasPrefix(resp.Msg.OutDir, wantPrefix), "out dir %q must resolve under captures root %q", resp.Msg.OutDir, wantPrefix)
	require.Truef(t, strings.HasPrefix(exec.LastExportDir, wantPrefix), "export dir %q must resolve under captures root", exec.LastExportDir)
	for _, a := range resp.Msg.Artifacts {
		require.Truef(t, filepath.IsAbs(a.Path), "artifact path %q must be absolute so callers can locate it", a.Path)
		require.Truef(t, strings.HasPrefix(a.Path, wantPrefix), "artifact path %q must live under the captures root", a.Path)
	}
}

func TestCapture_RelativeOutDirTraversalRejected(t *testing.T) {
	exec := &fakeExecutor{}
	client, _ := newTestServer(t, Deps{Executor: exec, CapturesRoot: t.TempDir()})

	_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url:      "https://example.com",
		OutDir:   "../escape",
		Captures: []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_SCREENSHOT},
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.Zero(t, exec.Calls, "traversal must be rejected before the executor runs")
}

func TestCapture_EmptyOutDirDefaultsUnderCapturesRoot(t *testing.T) {
	root := t.TempDir()
	exec := &fakeExecutor{}
	client, _ := newTestServer(t, Deps{Executor: exec, CapturesRoot: root})

	resp, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url:      "https://example.com",
		Captures: []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_SCREENSHOT},
	}))
	require.NoError(t, err)
	require.Truef(t, strings.HasPrefix(resp.Msg.OutDir, root+string(filepath.Separator)), "default out dir %q must live under captures root %q", resp.Msg.OutDir, root)
}

// [REQ:BAS-RH-J20] Capture follows the executed interaction's terminal path.
func TestCapture_InteractionBoundariesFollowEdges(t *testing.T) {
	cases := []struct {
		name, flow, entry string
		terminals         []string
	}{
		{"reversed linear", `{"nodes":[{"id":"last","action":{"type":"ACTION_TYPE_EVALUATE","evaluate":{"expression":"true"}}},{"id":"first","action":{"type":"ACTION_TYPE_EVALUATE","evaluate":{"expression":"true"}}}],"edges":[{"id":"first-last","source":"first","target":"last"}]}`, "first", []string{"last"}},
		{"branch terminals", `{"nodes":[{"id":"choose","action":{"type":"ACTION_TYPE_CONDITIONAL","conditional":{"condition_type":"CONDITIONAL_TYPE_EXPRESSION","expression":"true"}}},{"id":"right","action":{"type":"ACTION_TYPE_EVALUATE","evaluate":{"expression":"true"}}},{"id":"left","action":{"type":"ACTION_TYPE_EVALUATE","evaluate":{"expression":"true"}}}],"edges":[{"id":"true","source":"choose","target":"left","source_handle":"true","label":"true"},{"id":"false","source":"choose","target":"right","source_handle":"false","label":"false"}]}`, "choose", []string{"right", "left"}},
		{"loop body is not outer terminal", `{"nodes":[{"id":"loop","action":{"type":"ACTION_TYPE_LOOP","loop":{"loop_type":"LOOP_TYPE_REPEAT","count":2}}},{"id":"last","action":{"type":"ACTION_TYPE_EVALUATE","evaluate":{"expression":"true"}}},{"id":"body","action":{"type":"ACTION_TYPE_EVALUATE","evaluate":{"expression":"true"}}}],"edges":[{"id":"body","source":"loop","target":"body","source_handle":"loopbody"},{"id":"return","source":"body","target":"loop","target_handle":"loopcontinue"},{"id":"after","source":"loop","target":"last"}]}`, "loop", []string{"last"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			interaction, err := parseInteractionFlow(tc.flow)
			require.NoError(t, err)
			req, err := buildAdhocRequest("https://example.com", &capturev1.CaptureRequest{Captures: []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_SCREENSHOT}}, 640, 480, interaction)
			require.NoError(t, err)
			flow := req.GetFlowDefinition()
			var entries, terminals []string
			for _, edge := range flow.Edges {
				if edge.Source == flow.Nodes[0].Id {
					entries = append(entries, edge.Target)
				}
				if edge.Target == flow.Nodes[len(flow.Nodes)-1].Id {
					terminals = append(terminals, edge.Source)
				}
			}
			require.Equal(t, []string{tc.entry}, entries)
			require.ElementsMatch(t, tc.terminals, terminals)
		})
	}
}

func TestCapture_RejectsAmbiguousInteractionBeforeEffects(t *testing.T) {
	for i, raw := range []string{
		`{"nodes":[{"id":"a","action":{"type":"ACTION_TYPE_EVALUATE","evaluate":{"expression":"true"}}},{"id":"b","action":{"type":"ACTION_TYPE_EVALUATE","evaluate":{"expression":"true"}}}]}`,
		`{"nodes":[{"id":"a","action":{"type":"ACTION_TYPE_EVALUATE","evaluate":{"expression":"true"}}}],"edges":[{"id":"cycle","source":"a","target":"a"}]}`,
		`{"nodes":[{"id":"a","action":{"type":"ACTION_TYPE_EVALUATE","evaluate":{"expression":"true"}}}],"edges":[{"id":"dangling","source":"a","target":"missing"}]}`,
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			exec := &fakeExecutor{}
			client, _ := newTestServer(t, Deps{Executor: exec})
			_, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{Url: "https://example.com", InteractionFlowJson: raw}))
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
			require.Zero(t, exec.Calls)
		})
	}
}

// Exercise the HTTP response after real media harvesting and publication. A
// requested DPR must not become invented geometry or host-dependent MIME data.
func TestCaptureVideoPublishesMeasuredMediaThroughHTTP(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " unavailable")
		}
	}
	executor := &fakeExecutor{ExportFunc: func(_ *fakeExecutor, outputDir string) error {
		dir := filepath.Join(outputDir, "videos")
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=black:s=64x48:r=10:d=0.5", "-c:v", "libvpx-vp9", "-threads", "1", filepath.Join(dir, "page.webm")).CombinedOutput()
		if err != nil {
			return fmt.Errorf("encode fixture: %w: %s", err, out)
		}
		return nil
	}}
	store, err := storage.NewFileStorage(t.TempDir(), logrus.New())
	require.NoError(t, err)
	client, _ := newTestServer(t, Deps{Executor: executor, Storage: store})
	response, err := client.Capture(context.Background(), connect.NewRequest(&capturev1.CaptureRequest{
		Url: "https://example.com", Captures: []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_VIDEO},
		Dimensions: &capturev1.Dimensions{Width: proto.Int32(1280), Height: proto.Int32(720), DeviceScaleFactor: proto.Float64(2)},
	}))
	require.NoError(t, err)
	require.Len(t, response.Msg.Artifacts, 1)
	video := response.Msg.Artifacts[0]
	require.Equal(t, "video/webm", video.Metadata["content_type"])
	require.Equal(t, "measured", video.Metadata["measurement_status"])
	require.Equal(t, "64", video.Metadata["measured_width"])
	require.Equal(t, "48", video.Metadata["measured_height"])
	require.Equal(t, "1280", video.Metadata["requested_css_width"])
	require.Equal(t, "2", video.Metadata["requested_device_scale_factor"])
}
