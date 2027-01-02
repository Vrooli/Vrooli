package execution

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/workflows"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func mustConnectClient(t *testing.T, baseURL string, httpClient *http.Client) *ConnectClient {
	t.Helper()
	client, err := NewConnectClient(baseURL, httpClient)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestNewConnectClientNormalizesSupportedBrowserBaseURL(t *testing.T) {
	got, err := normalizeConnectBaseURL("  https://device.example.test/  ")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://device.example.test" {
		t.Fatalf("normalized workflows base = %q", got)
	}
}

func TestNewConnectClientRejectsUnsupportedBrowserBaseURLs(t *testing.T) {
	for _, raw := range []string{
		"",
		"bas.example.test",
		"ftp://bas.example.test",
		"https://device.example.test/api/v1",
		"http://user:password@bas.example.test",
		"http://device.example.test?tenant=other",
		"http://device.example.test#fragment",
	} {
		t.Run(raw, func(t *testing.T) {
			if _, err := NewConnectClient(raw, http.DefaultClient); err == nil {
				t.Fatalf("NewConnectClient(%q) unexpectedly accepted unsupported endpoint", raw)
			}
		})
	}
}

func TestArtifactConfigForOptInBrowserObservability(t *testing.T) {
	baseline := artifactConfigFor(ExecuteOptions{})
	if baseline.GetProfile() != validationArtifactProfile {
		t.Fatalf("default profile = %q, want %q", baseline.GetProfile(), validationArtifactProfile)
	}

	observed := artifactConfigFor(ExecuteOptions{CollectConsole: true, CollectNetwork: true})
	if observed.GetProfile() != "custom" {
		t.Fatalf("opt-in profile = %q, want custom", observed.GetProfile())
	}
	if !observed.GetCollectConsoleLogs() || !observed.GetCollectNetworkEvents() || !observed.GetCollectAssertions() || !observed.GetCollectScreenshots() {
		t.Fatalf("opt-in profile omitted requested browser signals or case results: %+v", observed)
	}
	if observed.GetCollectDomSnapshots() || observed.GetCollectCursorTrails() {
		t.Fatalf("opt-in profile enabled unrelated heavy captures: %+v", observed)
	}
}

func TestWorkflowTimeoutHonorsLongFormSettingsWithBound(t *testing.T) {
	fallback := 5 * time.Minute
	if got := workflowTimeout(&basworkflows.WorkflowDefinitionV2{Settings: &basworkflows.WorkflowSettingsV2{TimeoutMs: proto.Int32(3900000)}}, fallback); got != 65*time.Minute {
		t.Fatalf("workflowTimeout = %s, want 65m", got)
	}
	if got := workflowTimeout(&basworkflows.WorkflowDefinitionV2{Settings: &basworkflows.WorkflowSettingsV2{TimeoutMs: proto.Int32(3 * 60 * 60 * 1000)}}, fallback); got != 2*time.Hour {
		t.Fatalf("workflowTimeout cap = %s, want 2h", got)
	}
}

func TestDefinitionToProtoPreservesNestedActionParams(t *testing.T) {
	def := map[string]any{
		"metadata": map[string]any{
			"name":           "dashboard-smoke",
			"execution_mode": "observer",
		},
		"nodes": []any{
			map[string]any{
				"id": "assert-page-loaded",
				"action": map[string]any{
					"type": "ACTION_TYPE_ASSERT",
					"assert": map[string]any{
						"selector": "@selector/dashboard.header",
						"mode":     "ASSERTION_MODE_TEXT_CONTAINS",
						"expected": map[string]any{"stringValue": "Test Genie"},
					},
				},
			},
		},
	}

	protoDef, err := workflows.DecodeDefinition(def)
	if err != nil {
		t.Fatalf("DecodeDefinition returned error: %v", err)
	}
	if len(protoDef.GetNodes()) != 1 {
		t.Fatalf("expected one node, got %d", len(protoDef.GetNodes()))
	}
	action := protoDef.GetNodes()[0].GetAction()
	if got := action.GetType(); got != basactions.ActionType_ACTION_TYPE_ASSERT {
		t.Fatalf("unexpected action type: %v", got)
	}
	assert := action.GetAssert()
	if assert == nil {
		t.Fatal("expected assert params to be preserved")
	}
	if got := assert.GetSelector(); got != "@selector/dashboard.header" {
		t.Fatalf("unexpected assert selector: %q", got)
	}
}

func TestDefinitionToProtoRejectsUnknownFields(t *testing.T) {
	def := map[string]any{
		"metadata": map[string]any{
			"name":           "dashboard-smoke",
			"execution_mode": "observer",
		},
		"unknown_future_field": "must not be discarded",
	}

	if _, err := workflows.DecodeDefinition(def); err == nil {
		t.Fatal("expected unknown workflow fields to be rejected")
	}
}

func TestExecuteAdhocStartsAsyncThenReturnsTerminalExecutionDetails(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(apiconnect.WorkflowsServiceExecuteAdhocWorkflowProcedure, connect.NewUnaryHandler(
		apiconnect.WorkflowsServiceExecuteAdhocWorkflowProcedure,
		func(_ context.Context, req *connect.Request[basexecution.ExecuteAdhocRequest]) (*connect.Response[basexecution.ExecuteAdhocResponse], error) {
			if got := req.Msg.GetParameters().GetStartUrl(); got != "" {
				t.Fatalf("legacy execution start URL = %q, want empty", got)
			}
			if req.Msg.GetWaitForCompletion() {
				t.Fatal("workflow-health must use Device Control asynchronous execution")
			}
			if got := req.Header().Get("X-Vrooli-Test-Mode"); got != "" {
				t.Fatalf("execution control-plane header = %q, want it omitted", got)
			}
			origins := req.Msg.GetParameters().GetBrowserProfile().GetHeaderOrigins()
			if len(origins) != 2 || origins[0] != "http://127.0.0.1:18457" || origins[1] != "http://localhost:28541" {
				t.Fatalf("incorrect leased browser origins: %v", origins)
			}
			if got := req.Msg.GetParameters().GetBrowserProfile().GetExtraHeaders()["X-Vrooli-Test-Mode"]; got != "1" {
				t.Fatalf("browser profile test-mode header = %q, want 1", got)
			}
			return connect.NewResponse(&basexecution.ExecuteAdhocResponse{ExecutionId: "execution-1", Status: basbase.ExecutionStatus_EXECUTION_STATUS_RUNNING}), nil
		},
	))
	mux.Handle(apiconnect.ExecutionsServiceWaitForExecutionProcedure, connect.NewUnaryHandler(
		apiconnect.ExecutionsServiceWaitForExecutionProcedure,
		func(_ context.Context, req *connect.Request[basapi.WaitForExecutionRequest]) (*connect.Response[basapi.GetExecutionResponse], error) {
			if got := req.Header().Get("X-Vrooli-Test-Mode"); got != "" {
				t.Fatalf("status control-plane header = %q, want it omitted", got)
			}
			if req.Msg.GetExecutionId() != "execution-1" {
				t.Fatalf("execution id = %q", req.Msg.GetExecutionId())
			}
			message := "selector [data-testid=save] remained disabled"
			return connect.NewResponse(&basapi.GetExecutionResponse{Execution: &basexecution.Execution{
				ExecutionId: "execution-1",
				Status:      basbase.ExecutionStatus_EXECUTION_STATUS_FAILED,
				CompletedAt: timestamppb.Now(),
				Error:       &message,
			}}), nil
		},
	))
	server := httptest.NewServer(mux)
	defer server.Close()

	client := mustConnectClient(t, server.URL, server.Client())
	client.timeout = time.Second
	client.resolveUI = func(_ context.Context, scenario string) (string, error) {
		if scenario != "sample@qa" {
			t.Fatal("UI resolution lost its variant")
		}
		return "http://localhost:28541", nil
	}
	result, err := client.ExecuteAdhoc(context.Background(), ExecuteRequest{Definition: &basworkflows.WorkflowDefinitionV2{Metadata: &basworkflows.WorkflowMetadataV2{Name: proto.String("async-test")}}, Parameters: Parameters{RoutingLeaseID: "lease-1", RoutingAPIOrigin: "http://127.0.0.1:18457", RoutingScenario: "sample@qa"}})
	if err != nil {
		t.Fatalf("ExecuteAdhoc: %v", err)
	}
	if result.ExecutionID != "execution-1" || result.Status != basbase.ExecutionStatus_EXECUTION_STATUS_FAILED {
		t.Fatalf("result = %+v", result)
	}
	if result.Error != "selector [data-testid=save] remained disabled" {
		t.Fatalf("error = %q", result.Error)
	}
}

func TestExecuteAdhocCarriesAppTargetAndValidationContext(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(apiconnect.WorkflowsServiceExecuteAdhocWorkflowProcedure, connect.NewUnaryHandler(
		apiconnect.WorkflowsServiceExecuteAdhocWorkflowProcedure,
		func(_ context.Context, req *connect.Request[basexecution.ExecuteAdhocRequest]) (*connect.Response[basexecution.ExecuteAdhocResponse], error) {
			if got := req.Msg.GetParameters().GetStartUrl(); got != "file:///app" {
				t.Fatalf("bound Electron start URL = %q, want renderer URL", got)
			}
			target := req.Msg.GetOptions().GetAppTarget()
			if target.GetTargetKind() != "electron" || target.GetTargetId() != "target-1" || target.GetRendererId() != "renderer-1" || target.GetCdpTransport() != "loopback-authenticated" {
				t.Fatalf("app target = %+v", target)
			}
			validation := req.Msg.GetOptions().GetValidationContext()
			if validation.GetIsolationLeaseId() != "lease-1" || validation.GetWorkflowId() != "workflow-1" {
				t.Fatalf("validation context = %+v", validation)
			}
			return connect.NewResponse(&basexecution.ExecuteAdhocResponse{ExecutionId: "execution-electron", Status: basbase.ExecutionStatus_EXECUTION_STATUS_RUNNING}), nil
		},
	))
	mux.Handle(apiconnect.ExecutionsServiceWaitForExecutionProcedure, connect.NewUnaryHandler(
		apiconnect.ExecutionsServiceWaitForExecutionProcedure,
		func(_ context.Context, _ *connect.Request[basapi.WaitForExecutionRequest]) (*connect.Response[basapi.GetExecutionResponse], error) {
			return connect.NewResponse(&basapi.GetExecutionResponse{Execution: &basexecution.Execution{
				ExecutionId: "execution-electron", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED, CompletedAt: timestamppb.Now(),
			}}), nil
		},
	))
	server := httptest.NewServer(mux)
	defer server.Close()
	client := mustConnectClient(t, server.URL, server.Client())
	client.timeout = time.Second
	_, err := client.ExecuteAdhoc(context.Background(), ExecuteRequest{
		Definition: &basworkflows.WorkflowDefinitionV2{Metadata: &basworkflows.WorkflowMetadataV2{Name: proto.String("electron")}},
		Options: ExecuteOptions{
			ElectronTarget:    &ElectronTarget{TargetID: "target-1", CDPEndpoint: "http://127.0.0.1:9222", RendererID: "renderer-1", RendererURL: "file:///app", ScenarioName: "sample", ArtifactDigest: "sha256:app", ContextID: "ctx-1", CDPTransport: "loopback-authenticated"},
			ValidationContext: &ValidationContext{ContextID: "ctx-1", ScenarioName: "sample", ArtifactDigest: "sha256:app", TargetID: "target-1", WorkflowID: "workflow-1", ProfileID: "normal", IsolationLeaseID: "lease-1"},
		},
	})
	if err != nil {
		t.Fatalf("ExecuteAdhoc: %v", err)
	}
}

func TestTimelineOmitsTargetIsolationHeaders(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(apiconnect.ExecutionsServiceGetExecutionTimelineProcedure, connect.NewUnaryHandler(
		apiconnect.ExecutionsServiceGetExecutionTimelineProcedure,
		func(_ context.Context, req *connect.Request[basapi.GetExecutionTimelineRequest]) (*connect.Response[bastimeline.ExecutionTimeline], error) {
			if got := req.Header().Get("X-Vrooli-Test-Mode"); got != "" {
				t.Fatalf("timeline control-plane header = %q, want it omitted", got)
			}
			return connect.NewResponse(&bastimeline.ExecutionTimeline{ExecutionId: req.Msg.GetExecutionId()}), nil
		},
	))
	server := httptest.NewServer(mux)
	defer server.Close()

	client := mustConnectClient(t, server.URL, server.Client())
	if _, err := client.Timeline(context.Background(), "execution-1"); err != nil {
		t.Fatalf("Timeline: %v", err)
	}
}

func TestRoutingLeaseProducesOnlyBrowserTestMarkers(t *testing.T) {
	profile := parametersToProto(Parameters{RoutingLeaseID: "lease-1"}).GetBrowserProfile()
	headers := profile.GetExtraHeaders()
	if len(headers) != 2 || headers["X-Vrooli-Test-Mode"] != "1" || headers["X-Vrooli-Test-Lease-ID"] != "lease-1" {
		t.Fatal("browser routing markers do not match the acquired lease")
	}
	if parametersToProto(Parameters{}).GetBrowserProfile() != nil {
		t.Fatal("unexpected default browser profile")
	}
}

func TestExecuteAdhocRetainsOneChildAcrossObservationWindowsAndTransientRead(t *testing.T) {
	var starts, reads, stops atomic.Int32
	mux := http.NewServeMux()
	mux.Handle(apiconnect.WorkflowsServiceExecuteAdhocWorkflowProcedure, connect.NewUnaryHandler(apiconnect.WorkflowsServiceExecuteAdhocWorkflowProcedure, func(context.Context, *connect.Request[basexecution.ExecuteAdhocRequest]) (*connect.Response[basexecution.ExecuteAdhocResponse], error) {
		starts.Add(1)
		return connect.NewResponse(&basexecution.ExecuteAdhocResponse{ExecutionId: "same-child"}), nil
	}))
	mux.Handle(apiconnect.ExecutionsServiceWaitForExecutionProcedure, connect.NewUnaryHandler(apiconnect.ExecutionsServiceWaitForExecutionProcedure, func(_ context.Context, req *connect.Request[basapi.WaitForExecutionRequest]) (*connect.Response[basapi.GetExecutionResponse], error) {
		if req.Msg.ExecutionId != "same-child" {
			t.Error("observation switched execution")
		}
		n := reads.Add(1)
		if req.Msg.TimeoutMs != 40 {
			t.Errorf("wait budget = %d ms", req.Msg.TimeoutMs)
		}
		if n == 1 {
			return nil, connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded)
		}
		if n == 2 {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("temporary wait outage"))
		}
		e := &basexecution.Execution{ExecutionId: "same-child", Status: basbase.ExecutionStatus_EXECUTION_STATUS_RUNNING}
		if n >= 3 {
			e.Status = basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED
			e.CompletedAt = timestamppb.Now()
		}
		return connect.NewResponse(&basapi.GetExecutionResponse{Execution: e}), nil
	}))
	mux.Handle(apiconnect.ExecutionsServiceStopExecutionProcedure, connect.NewUnaryHandler(apiconnect.ExecutionsServiceStopExecutionProcedure, func(context.Context, *connect.Request[basapi.StopExecutionRequest]) (*connect.Response[basapi.StopExecutionResponse], error) {
		stops.Add(1)
		return connect.NewResponse(&basapi.StopExecutionResponse{Status: "stopped"}), nil
	}))
	server := httptest.NewServer(mux)
	defer server.Close()
	client := mustConnectClient(t, server.URL, server.Client())
	client.timeout = 40 * time.Millisecond
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	result, err := client.ExecuteAdhoc(ctx, ExecuteRequest{Definition: &basworkflows.WorkflowDefinitionV2{Metadata: &basworkflows.WorkflowMetadataV2{Name: proto.String("long-owner")}}})
	if err != nil || result.Status != basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED || starts.Load() != 1 || stops.Load() != 0 {
		t.Fatalf("observation window ended or replaced durable work: result=%v err=%v starts=%d stops=%d", result, err, starts.Load(), stops.Load())
	}
}

func TestExecuteAdhocOwnerAbortJoinsBrowserCleanupAndPreservesChildIdentity(t *testing.T) {
	seen, stopping, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var observed sync.Once
	var terminal atomic.Bool
	mux := http.NewServeMux()
	mux.Handle(apiconnect.WorkflowsServiceExecuteAdhocWorkflowProcedure, connect.NewUnaryHandler(apiconnect.WorkflowsServiceExecuteAdhocWorkflowProcedure, func(context.Context, *connect.Request[basexecution.ExecuteAdhocRequest]) (*connect.Response[basexecution.ExecuteAdhocResponse], error) {
		return connect.NewResponse(&basexecution.ExecuteAdhocResponse{ExecutionId: "abort-child"}), nil
	}))
	mux.Handle(apiconnect.ExecutionsServiceWaitForExecutionProcedure, connect.NewUnaryHandler(apiconnect.ExecutionsServiceWaitForExecutionProcedure, func(context.Context, *connect.Request[basapi.WaitForExecutionRequest]) (*connect.Response[basapi.GetExecutionResponse], error) {
		observed.Do(func() { close(seen) })
		e := &basexecution.Execution{ExecutionId: "abort-child", Status: basbase.ExecutionStatus_EXECUTION_STATUS_RUNNING}
		if terminal.Load() {
			e.Status = basbase.ExecutionStatus_EXECUTION_STATUS_CANCELLED
			e.CompletedAt = timestamppb.Now()
		}
		return connect.NewResponse(&basapi.GetExecutionResponse{Execution: e}), nil
	}))
	mux.Handle(apiconnect.ExecutionsServiceStopExecutionProcedure, connect.NewUnaryHandler(apiconnect.ExecutionsServiceStopExecutionProcedure, func(ctx context.Context, req *connect.Request[basapi.StopExecutionRequest]) (*connect.Response[basapi.StopExecutionResponse], error) {
		if req.Msg.ExecutionId != "abort-child" {
			t.Error("aborted another execution")
		}
		close(stopping)
		select {
		case <-release:
			terminal.Store(true)
			return connect.NewResponse(&basapi.StopExecutionResponse{Status: "stopped"}), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}))
	server := httptest.NewServer(mux)
	defer server.Close()
	client := mustConnectClient(t, server.URL, server.Client())
	client.timeout = 10 * time.Second
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	type returned struct {
		result *ExecuteResult
		err    error
	}
	done := make(chan returned, 1)
	go func() {
		r, e := client.ExecuteAdhoc(ctx, ExecuteRequest{Definition: &basworkflows.WorkflowDefinitionV2{Metadata: &basworkflows.WorkflowMetadataV2{Name: proto.String("abort-owner")}}})
		done <- returned{r, e}
	}()
	<-seen
	cancel()
	<-stopping
	select {
	case r := <-done:
		t.Fatalf("returned before browser cleanup: %+v", r)
	default:
	}
	close(release)
	r := <-done
	if !errors.Is(r.err, context.Canceled) || r.result == nil || r.result.ExecutionID != "abort-child" || !terminal.Load() {
		t.Fatalf("unsettled or unidentified cancellation: %+v", r)
	}
}

// Device Control records terminal status before its cancellation owner finishes cleanup.
// A timed-out Stop must be retried and joined before waiting for the terminal receipt.
func TestOwnerAbortDoesNotMistakeTerminalStatusForCleanupAfterStopTimeout(t *testing.T) {
	var stops atomic.Int32
	secondStop, release := make(chan struct{}), make(chan struct{})
	mux := http.NewServeMux()
	mux.Handle(apiconnect.ExecutionsServiceStopExecutionProcedure, connect.NewUnaryHandler(apiconnect.ExecutionsServiceStopExecutionProcedure, func(ctx context.Context, req *connect.Request[basapi.StopExecutionRequest]) (*connect.Response[basapi.StopExecutionResponse], error) {
		if req.Msg.ExecutionId != "cleanup-owner" {
			t.Error("switched cancellation owner")
		}
		if stops.Add(1) == 1 {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		close(secondStop)
		select {
		case <-release:
			return connect.NewResponse(&basapi.StopExecutionResponse{Status: "stopped"}), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}))
	mux.Handle(apiconnect.ExecutionsServiceWaitForExecutionProcedure, connect.NewUnaryHandler(apiconnect.ExecutionsServiceWaitForExecutionProcedure, func(context.Context, *connect.Request[basapi.WaitForExecutionRequest]) (*connect.Response[basapi.GetExecutionResponse], error) {
		return connect.NewResponse(&basapi.GetExecutionResponse{Execution: &basexecution.Execution{ExecutionId: "cleanup-owner", Status: basbase.ExecutionStatus_EXECUTION_STATUS_CANCELLED, CompletedAt: timestamppb.Now()}}), nil
	}))
	server := httptest.NewServer(mux)
	defer server.Close()
	client := mustConnectClient(t, server.URL, server.Client())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	type outcome struct {
		result *ExecuteResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		r, e := client.settleCancelledExecution(ctx, "cleanup-owner", 100*time.Millisecond)
		done <- outcome{r, e}
	}()
	select {
	case got := <-done:
		t.Fatalf("released fixture on terminal stamp without cleanup acknowledgement: %+v", got)
	case <-secondStop:
	case <-time.After(5 * time.Second):
		t.Fatal("did not retry the timed-out cleanup owner")
	}
	select {
	case got := <-done:
		t.Fatalf("released fixture before owner joined: %+v", got)
	default:
	}
	close(release)
	select {
	case got := <-done:
		if !errors.Is(got.err, context.Canceled) || got.result == nil || got.result.ExecutionID != "cleanup-owner" || stops.Load() != 2 {
			t.Fatalf("incorrect cancellation disposition: %+v stops=%d", got, stops.Load())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not return after cleanup acknowledgement")
	}
}

func TestTimelineRejectsForeignExecution(t *testing.T) {
	server := httptest.NewServer(connect.NewUnaryHandler(
		apiconnect.ExecutionsServiceGetExecutionTimelineProcedure,
		func(context.Context, *connect.Request[basapi.GetExecutionTimelineRequest]) (*connect.Response[bastimeline.ExecutionTimeline], error) {
			return connect.NewResponse(&bastimeline.ExecutionTimeline{ExecutionId: "foreign"}), nil
		},
	))
	defer server.Close()
	client := mustConnectClient(t, server.URL, server.Client())
	if timeline, err := client.Timeline(t.Context(), "child"); timeline != nil || err == nil {
		t.Fatalf("accepted unrelated evidence %v, %v", timeline, err)
	}
}

func TestNewConnectClientRejectsOwnerRedirect(t *testing.T) {
	var redirected atomic.Bool
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected.Store(true)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer foreign.Close()
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, foreign.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer owner.Close()
	client := mustConnectClient(t, owner.URL, owner.Client())
	if _, err := client.Timeline(t.Context(), "child"); err == nil || redirected.Load() {
		t.Fatalf("owner redirect followed=%v, err=%v", redirected.Load(), err)
	}
}

func TestOwnerAbortDenialJoinsOneNaturalCompletion(t *testing.T) {
	var stops, joins atomic.Int32
	mux := http.NewServeMux()
	mux.Handle(apiconnect.ExecutionsServiceStopExecutionProcedure, connect.NewUnaryHandler(
		apiconnect.ExecutionsServiceStopExecutionProcedure,
		func(context.Context, *connect.Request[basapi.StopExecutionRequest]) (*connect.Response[basapi.StopExecutionResponse], error) {
			stops.Add(1)
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("read only"))
		},
	))
	mux.Handle(apiconnect.ExecutionsServiceWaitForExecutionProcedure, connect.NewUnaryHandler(
		apiconnect.ExecutionsServiceWaitForExecutionProcedure,
		func(_ context.Context, req *connect.Request[basapi.WaitForExecutionRequest]) (*connect.Response[basapi.GetExecutionResponse], error) {
			joins.Add(1)
			if req.Msg.ExecutionId != "child" || req.Msg.TimeoutMs != 75000 {
				t.Errorf("incorrect owner or wait window %+v", req.Msg)
			}
			return connect.NewResponse(&basapi.GetExecutionResponse{Execution: &basexecution.Execution{
				ExecutionId: "child", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED, CompletedAt: timestamppb.Now(),
			}}), nil
		},
	))
	server := httptest.NewServer(mux)
	defer server.Close()
	client := mustConnectClient(t, server.URL, server.Client())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	result, err := client.settleCancelledExecution(ctx, "child", 5*time.Minute)
	if !errors.Is(err, context.Canceled) || result == nil || result.Status != basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED || stops.Load() != 1 || joins.Load() != 1 {
		t.Fatalf("result=%v err=%v stops=%d waits=%d", result, err, stops.Load(), joins.Load())
	}
}

func TestRoutingOriginsRequireIsolatedUIAndBoundAPI(t *testing.T) {
	client := &ConnectClient{resolveUI: func(_ context.Context, name string) (string, error) { return name, nil }}
	req := ExecuteRequest{Parameters: Parameters{RoutingLeaseID: "lease"}}
	for _, origin := range []string{"", "http://someone@localhost:444", "https://foreign.invalid", "http://127.0.0.1:15555/admin"} {
		req.Parameters.RoutingAPIOrigin = origin
		req.Parameters.RoutingScenario = "http://localhost:2222"
		if _, err := client.routingOrigins(t.Context(), req); err == nil {
			t.Fatal("accepted unbound API")
		}
		req.Parameters.RoutingAPIOrigin = "http://localhost:4444"
		req.Parameters.RoutingScenario = origin
		if _, err := client.routingOrigins(t.Context(), req); err == nil {
			t.Fatal("accepted unbound UI")
		}
	}
	req.Options.ElectronTarget = &ElectronTarget{RendererURL: "file:///controlled/index.html"}
	origins, err := client.routingOrigins(t.Context(), req)
	if err != nil || len(origins) != 1 || origins[0] != "http://localhost:4444" {
		t.Fatalf("unexpected desktop origin: %v, %v", origins, err)
	}
}
