package validationprovider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	scenariovalidationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestValidateIsolationEvidence(t *testing.T) {
	valid := nativeDetailForTest(t, map[string]any{
		"installed":                            true,
		"lease_id":                             "lease-1",
		"install_error":                        "",
		"heartbeat_error":                      "",
		"clear_error":                          "",
		"test_pool_requests":                   2,
		"primary_during_test_mode_requests":    0,
		"test_root_writes":                     1,
		"primary_root_writes_during_test_mode": 0,
	})
	if err := validateIsolationEvidence(valid); err != nil {
		t.Fatalf("valid isolation evidence rejected: %v", err)
	}

	for _, test := range []struct {
		name   string
		mutate func(map[string]any)
	}{
		{name: "missing lease", mutate: func(fields map[string]any) { fields["lease_id"] = "" }},
		{name: "install failure", mutate: func(fields map[string]any) { fields["install_error"] = "storage unavailable" }},
		{name: "primary request", mutate: func(fields map[string]any) { fields["primary_during_test_mode_requests"] = 1 }},
		{name: "primary write", mutate: func(fields map[string]any) { fields["primary_root_writes_during_test_mode"] = 1 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			fields := map[string]any{
				"installed":                            true,
				"lease_id":                             "lease-1",
				"install_error":                        "",
				"heartbeat_error":                      "",
				"clear_error":                          "",
				"primary_during_test_mode_requests":    0,
				"primary_root_writes_during_test_mode": 0,
			}
			test.mutate(fields)
			if err := validateIsolationEvidence(nativeDetailForTest(t, fields)); err == nil {
				t.Fatal("invalid isolation evidence was accepted")
			}
		})
	}
}

type fixedURLResolver string

func (r fixedURLResolver) ResolveScenarioURLDefault(context.Context, string) (string, error) {
	return string(r), nil
}

type bindingCaptureProvider struct {
	binding *scenariovalidationv1.DesktopValidationBinding
}

func (p *bindingCaptureProvider) StartValidationRun(_ context.Context, request *connect.Request[scenariovalidationv1.StartValidationRunRequest]) (*connect.Response[scenariovalidationv1.StartValidationRunResponse], error) {
	p.binding = request.Msg.GetDesktopBinding()
	return connect.NewResponse(&scenariovalidationv1.StartValidationRunResponse{Run: &scenariovalidationv1.ValidationRun{RunId: "provider-run"}}), nil
}

func (p *bindingCaptureProvider) GetValidationRun(context.Context, *connect.Request[scenariovalidationv1.GetValidationRunRequest]) (*connect.Response[scenariovalidationv1.GetValidationRunResponse], error) {
	return connect.NewResponse(&scenariovalidationv1.GetValidationRunResponse{Run: &scenariovalidationv1.ValidationRun{RunId: "provider-run"}}), nil
}

func (p *bindingCaptureProvider) WaitValidationRun(context.Context, *connect.Request[scenariovalidationv1.WaitValidationRunRequest]) (*connect.Response[scenariovalidationv1.WaitValidationRunResponse], error) {
	return connect.NewResponse(&scenariovalidationv1.WaitValidationRunResponse{Run: &scenariovalidationv1.ValidationRun{RunId: "provider-run"}}), nil
}

func (p *bindingCaptureProvider) AbortValidationRun(context.Context, *connect.Request[scenariovalidationv1.AbortValidationRunRequest]) (*connect.Response[scenariovalidationv1.AbortValidationRunResponse], error) {
	return connect.NewResponse(&scenariovalidationv1.AbortValidationRunResponse{}), nil
}

func TestExecuteCarriesBundledRuntimeInConnectBinding(t *testing.T) {
	provider := &bindingCaptureProvider{}
	path, handler := scenariovalidationconnect.NewDurableValidationRunServiceHandler(provider)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()
	client := NewClient(fixedURLResolver(server.URL), server.Client())
	client.Execute(context.Background(), Request{
		MatrixRunID: "matrix", CellID: "cell", ScenarioName: "demo", ScenarioPath: "/scenario",
		WorkflowPath: "bas/cases/journey.json", Target: &domainv1.AppTarget{TargetId: "target", CdpEndpoint: "http://127.0.0.1:9222", RendererId: "renderer", RendererUrl: "http://127.0.0.1:41235", ApiUrl: "http://127.0.0.1:41236", TestDatabaseRoot: "/private/session/test-database"},
		ProfileID: "normal", ContextID: "context", ArtifactDigest: "sha256:artifact", BundledRuntime: true,
		IsolationLeaseID: "matrix:cell", PrepareIsolationRestart: true,
	})
	if provider.binding == nil || !provider.binding.GetBundledRuntime() {
		t.Fatalf("provider binding = %+v, want bundled_runtime=true", provider.binding)
	}
	if provider.binding.GetApiUrl() != "http://127.0.0.1:41236" {
		t.Fatalf("provider API binding = %q, want owner-discovered target API endpoint", provider.binding.GetApiUrl())
	}
	if provider.binding.GetTestDatabaseRoot() != "/private/session/test-database" {
		t.Fatalf("provider test database root = %q, want target-owned private root", provider.binding.GetTestDatabaseRoot())
	}
	if provider.binding.GetIsolationLeaseId() != "matrix:cell" || !provider.binding.GetPrepareIsolationRestart() || provider.binding.GetResumeIsolationRestart() {
		t.Fatalf("provider restart binding = %+v, want prepare phase for stable lease", provider.binding)
	}
}

func TestExecutePersistsSelectedBrowserVariantInDurableBinding(t *testing.T) {
	provider := &bindingCaptureProvider{}
	path, handler := scenariovalidationconnect.NewDurableValidationRunServiceHandler(provider)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()
	client := NewClient(fixedURLResolver(server.URL), server.Client())
	client.Execute(context.Background(), Request{
		MatrixRunID: "matrix", CellID: "cell", ScenarioName: "demo", ScenarioPath: "/scenario",
		WorkflowPath: "bas/cases/journey.json", Target: &domainv1.AppTarget{TargetId: "target", CdpEndpoint: "http://127.0.0.1:9222", RendererId: "renderer", RendererUrl: "http://127.0.0.1:41235"},
		ProfileID: "normal", ContextID: "context", ArtifactDigest: "sha256:artifact", BrowserAutomationStudioVariant: "preview-2",
	})
	if provider.binding == nil || provider.binding.GetBrowserAutomationStudioVariant() != "preview-2" {
		t.Fatalf("durable binding = %+v, want selected browser variant preview-2", provider.binding)
	}
}

func nativeDetailForTest(t *testing.T, isolation map[string]any) *anypb.Any {
	t.Helper()
	detail, err := structpb.NewStruct(map[string]any{
		"execution": map[string]any{"isolation": isolation},
	})
	if err != nil {
		t.Fatal(err)
	}
	native, err := anypb.New(detail)
	if err != nil {
		t.Fatal(err)
	}
	return native
}

func TestArtifactEvidenceRejectsUnclassifiedProviderFiles(t *testing.T) {
	ref, err := anypb.New(mustStruct(t, map[string]any{"reference": "workflow.json"}))
	if err != nil {
		t.Fatal(err)
	}
	run := &scenariovalidationv1.ValidationRun{RunId: "run-1", ArtifactReferences: []*anypb.Any{ref}}
	if evidence, err := artifactEvidence(run, Request{}); err == nil || len(evidence) > 0 {
		t.Fatal("a raw workflow was treated as redacted execution proof")
	}
}

func mustStruct(t *testing.T, fields map[string]any) *structpb.Struct {
	t.Helper()
	value, err := structpb.NewStruct(fields)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func timeoutTestRequest() Request {
	return Request{
		MatrixRunID: "matrix", CellID: "cell", ScenarioName: "demo", ScenarioPath: "/scenario",
		WorkflowPath: "bas/cases/journey.json", Target: &domainv1.AppTarget{TargetId: "target"},
		ProfileID: "normal", ContextID: "context", ArtifactDigest: "sha256:artifact", IsolationLeaseID: "matrix:cell",
	}
}

func stallUntilDone(ctx context.Context, delay time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(delay):
		return true
	}
}

type stallingProvider struct {
	bindingCaptureProvider
	delay                           time.Duration
	stallStart, stallWait, stallGet bool
}

func (p *stallingProvider) StartValidationRun(ctx context.Context, request *connect.Request[scenariovalidationv1.StartValidationRunRequest]) (*connect.Response[scenariovalidationv1.StartValidationRunResponse], error) {
	if p.stallStart && !stallUntilDone(ctx, p.delay) {
		return nil, ctx.Err()
	}
	return p.bindingCaptureProvider.StartValidationRun(ctx, request)
}

func (p *stallingProvider) WaitValidationRun(ctx context.Context, request *connect.Request[scenariovalidationv1.WaitValidationRunRequest]) (*connect.Response[scenariovalidationv1.WaitValidationRunResponse], error) {
	if p.stallWait && !stallUntilDone(ctx, p.delay) {
		return nil, ctx.Err()
	}
	return p.bindingCaptureProvider.WaitValidationRun(ctx, request)
}

func (p *stallingProvider) GetValidationRun(ctx context.Context, request *connect.Request[scenariovalidationv1.GetValidationRunRequest]) (*connect.Response[scenariovalidationv1.GetValidationRunResponse], error) {
	if p.stallGet && !stallUntilDone(ctx, p.delay) {
		return nil, ctx.Err()
	}
	return p.bindingCaptureProvider.GetValidationRun(ctx, request)
}

type slowTerminalProvider struct {
	bindingCaptureProvider
	delay time.Duration
}

func (p *slowTerminalProvider) run() *scenariovalidationv1.ValidationRun {
	return &scenariovalidationv1.ValidationRun{
		RunId: "provider-run",
		State: scenariovalidationv1.ValidationRunState_VALIDATION_RUN_STATE_FAILED,
		TerminalResult: &scenariovalidationv1.ValidateScenarioResponse{
			Status: scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_FAILED,
		},
	}
}

func (p *slowTerminalProvider) StartValidationRun(ctx context.Context, _ *connect.Request[scenariovalidationv1.StartValidationRunRequest]) (*connect.Response[scenariovalidationv1.StartValidationRunResponse], error) {
	if !stallUntilDone(ctx, p.delay) {
		return nil, ctx.Err()
	}
	return connect.NewResponse(&scenariovalidationv1.StartValidationRunResponse{Run: &scenariovalidationv1.ValidationRun{RunId: "provider-run"}}), nil
}

func (p *slowTerminalProvider) WaitValidationRun(ctx context.Context, _ *connect.Request[scenariovalidationv1.WaitValidationRunRequest]) (*connect.Response[scenariovalidationv1.WaitValidationRunResponse], error) {
	if !stallUntilDone(ctx, p.delay) {
		return nil, ctx.Err()
	}
	return connect.NewResponse(&scenariovalidationv1.WaitValidationRunResponse{Run: p.run()}), nil
}

func (p *slowTerminalProvider) GetValidationRun(ctx context.Context, _ *connect.Request[scenariovalidationv1.GetValidationRunRequest]) (*connect.Response[scenariovalidationv1.GetValidationRunResponse], error) {
	if !stallUntilDone(ctx, p.delay) {
		return nil, ctx.Err()
	}
	return connect.NewResponse(&scenariovalidationv1.GetValidationRunResponse{Run: p.run()}), nil
}

type deadlineRecord struct {
	deadline time.Time
	ok       bool
}

type deadlineTransport struct {
	base      http.RoundTripper
	mu        sync.Mutex
	deadlines map[string]deadlineRecord
}

func (t *deadlineTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	deadline, ok := request.Context().Deadline()
	t.mu.Lock()
	if t.deadlines == nil {
		t.deadlines = map[string]deadlineRecord{}
	}
	t.deadlines[request.URL.Path] = deadlineRecord{deadline: deadline, ok: ok}
	t.mu.Unlock()
	return t.base.RoundTrip(request)
}

func providerServer(t *testing.T, provider scenariovalidationconnect.DurableValidationRunServiceHandler) (*httptest.Server, *deadlineTransport) {
	t.Helper()
	path, handler := scenariovalidationconnect.NewDurableValidationRunServiceHandler(provider)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	base := server.Client().Transport
	if base == nil {
		base = http.DefaultTransport
	}
	transport := &deadlineTransport{base: base}
	return server, transport
}

func TestExecuteBoundsEveryProviderRPCDefaultUnderBackground(t *testing.T) {
	server, transport := providerServer(t, &bindingCaptureProvider{})
	client := NewClient(fixedURLResolver(server.URL), &http.Client{Transport: transport, Timeout: 12 * time.Minute})
	started := time.Now()
	client.Execute(context.Background(), timeoutTestRequest())
	startDeadline := transport.deadlines[scenariovalidationconnect.DurableValidationRunServiceStartValidationRunProcedure]
	waitDeadline := transport.deadlines[scenariovalidationconnect.DurableValidationRunServiceWaitValidationRunProcedure]
	getDeadline := transport.deadlines[scenariovalidationconnect.DurableValidationRunServiceGetValidationRunProcedure]
	if !startDeadline.ok || !waitDeadline.ok || !getDeadline.ok {
		t.Fatalf("provider RPCs lacked context deadlines: start=%+v wait=%+v get=%+v", startDeadline, waitDeadline, getDeadline)
	}
	if got := waitDeadline.deadline.Sub(started); got < 10*time.Minute+59*time.Second || got > 11*time.Minute+time.Second {
		t.Fatalf("default wait deadline = %s, want 10m request budget plus 1m response grace", got)
	}
	if got := startDeadline.deadline.Sub(started); got < 59*time.Second || got > time.Minute+time.Second {
		t.Fatalf("start deadline = %s, want bounded prompt budget", got)
	}
	if got := getDeadline.deadline.Sub(started); got < 59*time.Second || got > time.Minute+time.Second {
		t.Fatalf("get deadline = %s, want bounded prompt budget", got)
	}
}

func TestExecuteBoundsStalledStartUnderBackground(t *testing.T) {
	server, _ := providerServer(t, &stallingProvider{delay: 500 * time.Millisecond, stallStart: true})
	client := NewClient(fixedURLResolver(server.URL), server.Client())
	client.promptTimeout = 30 * time.Millisecond
	started := time.Now()
	result := client.Execute(context.Background(), timeoutTestRequest())
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("stalled start blocked for %s, want bounded prompt timeout", elapsed)
	}
	if !strings.Contains(result.Reason, "start provider validation") {
		t.Fatalf("reason = %q, want start failure", result.Reason)
	}
}

func TestExecuteBoundsStalledWaitUnderBackground(t *testing.T) {
	server, _ := providerServer(t, &stallingProvider{delay: 500 * time.Millisecond, stallWait: true})
	client := NewClient(fixedURLResolver(server.URL), server.Client())
	client.responseGrace = 30 * time.Millisecond
	request := timeoutTestRequest()
	request.Timeout = 30 * time.Millisecond
	started := time.Now()
	result := client.Execute(context.Background(), request)
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("stalled wait blocked for %s, want bounded request timeout plus grace", elapsed)
	}
	if !strings.Contains(result.Reason, "wait provider validation") {
		t.Fatalf("reason = %q, want wait failure", result.Reason)
	}
}

func TestExecuteHonorsCallerCancellationDuringStalledWait(t *testing.T) {
	server, _ := providerServer(t, &stallingProvider{delay: 500 * time.Millisecond, stallWait: true})
	client := NewClient(fixedURLResolver(server.URL), server.Client())
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	started := time.Now()
	result := client.Execute(ctx, timeoutTestRequest())
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("caller cancellation took %s, want prompt return", elapsed)
	}
	if !strings.Contains(result.Reason, "wait provider validation") {
		t.Fatalf("reason = %q, want wait failure", result.Reason)
	}
}

func TestExecuteAcceptsSlowLegitimateProviderResponses(t *testing.T) {
	server, _ := providerServer(t, &slowTerminalProvider{delay: 60 * time.Millisecond})
	client := NewClient(fixedURLResolver(server.URL), server.Client())
	client.promptTimeout = time.Second
	client.responseGrace = 200 * time.Millisecond
	request := timeoutTestRequest()
	request.Timeout = 200 * time.Millisecond
	result := client.Execute(context.Background(), request)
	if result.ProviderRunID != "provider-run" {
		t.Fatalf("provider run = %q, reason=%q", result.ProviderRunID, result.Reason)
	}
	if !strings.HasPrefix(result.Reason, "validation provider verdict:") {
		t.Fatalf("reason = %q, want provider verdict after slow legitimate responses", result.Reason)
	}
}

func TestExecuteHonorsInjectedClientTimeout(t *testing.T) {
	server, _ := providerServer(t, &stallingProvider{delay: 500 * time.Millisecond, stallStart: true})
	injected := server.Client()
	injected.Timeout = 30 * time.Millisecond
	client := NewClient(fixedURLResolver(server.URL), injected)
	started := time.Now()
	result := client.Execute(context.Background(), timeoutTestRequest())
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("injected client timeout took %s, want prompt return", elapsed)
	}
	if !strings.Contains(result.Reason, "start provider validation") {
		t.Fatalf("reason = %q, want start failure", result.Reason)
	}
}

func TestExecuteOwnedTransportBoundsStalledWaitUnderBackground(t *testing.T) {
	server, _ := providerServer(t, &stallingProvider{delay: 500 * time.Millisecond, stallWait: true})
	client := NewClient(fixedURLResolver(server.URL), nil)
	client.responseGrace = 30 * time.Millisecond
	request := timeoutTestRequest()
	request.Timeout = 30 * time.Millisecond
	started := time.Now()
	result := client.Execute(context.Background(), request)
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("owned stalled wait blocked for %s, want bounded request timeout plus grace", elapsed)
	}
	if !strings.Contains(result.Reason, "wait provider validation") {
		t.Fatalf("reason = %q, want wait failure", result.Reason)
	}
}

type stallingWaitProvider struct{}

func (stallingWaitProvider) StartValidationRun(context.Context, *connect.Request[scenariovalidationv1.StartValidationRunRequest]) (*connect.Response[scenariovalidationv1.StartValidationRunResponse], error) {
	return connect.NewResponse(&scenariovalidationv1.StartValidationRunResponse{Run: &scenariovalidationv1.ValidationRun{RunId: "provider-run"}}), nil
}

func (stallingWaitProvider) WaitValidationRun(ctx context.Context, _ *connect.Request[scenariovalidationv1.WaitValidationRunRequest]) (*connect.Response[scenariovalidationv1.WaitValidationRunResponse], error) {
	if !stallUntilDone(ctx, 500*time.Millisecond) {
		return nil, ctx.Err()
	}
	return connect.NewResponse(&scenariovalidationv1.WaitValidationRunResponse{Run: &scenariovalidationv1.ValidationRun{RunId: "provider-run"}}), nil
}

func (stallingWaitProvider) GetValidationRun(context.Context, *connect.Request[scenariovalidationv1.GetValidationRunRequest]) (*connect.Response[scenariovalidationv1.GetValidationRunResponse], error) {
	return connect.NewResponse(&scenariovalidationv1.GetValidationRunResponse{Run: &scenariovalidationv1.ValidationRun{RunId: "provider-run"}}), nil
}

func (stallingWaitProvider) AbortValidationRun(context.Context, *connect.Request[scenariovalidationv1.AbortValidationRunRequest]) (*connect.Response[scenariovalidationv1.AbortValidationRunResponse], error) {
	return connect.NewResponse(&scenariovalidationv1.AbortValidationRunResponse{}), nil
}

func TestExecuteOwnedTransportSupportsConcurrentVariableWaitBudgets(t *testing.T) {
	server, _ := providerServer(t, stallingWaitProvider{})
	client := NewClient(fixedURLResolver(server.URL), nil)
	client.responseGrace = 30 * time.Millisecond
	started := time.Now()
	results := make(chan time.Duration, 2)
	for _, budget := range []time.Duration{40 * time.Millisecond, 160 * time.Millisecond} {
		request := timeoutTestRequest()
		request.Timeout = budget
		go func() {
			client.Execute(context.Background(), request)
			results <- time.Since(started)
		}()
	}
	first, second := <-results, <-results
	if first > second {
		first, second = second, first
	}
	if first > 200*time.Millisecond || second < 140*time.Millisecond || second > 400*time.Millisecond {
		t.Fatalf("concurrent waits completed at %s and %s, want independent budgets preserved", first, second)
	}
}
