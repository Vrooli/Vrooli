package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/browserworkflow"
	"github.com/vrooli/api-core/discovery"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
)

type ConnectClient struct {
	resolveUI  func(context.Context, string) (string, error)
	workflows  apiconnect.WorkflowsServiceClient
	executions apiconnect.ExecutionsServiceClient
	timeout    time.Duration
}

func NewConnectClient(baseURL string, httpClient *http.Client) (*ConnectClient, error) {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	base, err := normalizeConnectBaseURL(baseURL)
	if err != nil {
		return nil, err
	}
	// Only the selected local owner may receive validation credentials or definitions.
	client := *httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &ConnectClient{
		resolveUI: func(ctx context.Context, scenario string) (string, error) {
			return discovery.ResolveScenarioURL(ctx, scenario, discovery.UIPortKey)
		},
		workflows:  apiconnect.NewWorkflowsServiceClient(&client, base),
		executions: apiconnect.NewExecutionsServiceClient(&client, base),
		timeout:    5 * time.Minute,
	}, nil
}

func normalizeConnectBaseURL(raw string) (string, error) {
	origin, err := discovery.ParseHTTPOrigin(raw)
	if err != nil {
		return "", fmt.Errorf("Device Control API origin: %w", err)
	}
	return origin.String(), nil
}

func (c *ConnectClient) ValidateResolved(ctx context.Context, def *basworkflows.WorkflowDefinitionV2) (*ValidationResult, error) {
	resp, err := c.workflows.ValidateResolvedWorkflow(ctx, connect.NewRequest(&basapi.ValidateWorkflowRequest{Workflow: def}))
	if err != nil {
		return nil, err
	}
	result := resp.Msg.GetResult()
	if result == nil {
		return nil, fmt.Errorf("Device Control returned no validation verdict")
	}
	out := &ValidationResult{Valid: result.GetValid()}
	for _, issue := range result.GetErrors() {
		out.Errors = append(out.Errors, ValidationIssue{Code: issue.GetCode(), Message: issue.GetMessage()})
	}
	for _, issue := range result.GetWarnings() {
		out.Warnings = append(out.Warnings, ValidationIssue{Code: issue.GetCode(), Message: issue.GetMessage()})
	}
	return out, nil
}

func leasedOrigin(raw string) (*url.URL, error) {
	u, err := discovery.ParseHTTPOrigin(raw)
	if err != nil {
		return nil, fmt.Errorf("routed browser requires a valid application origin")
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return u, nil
	default:
		return nil, fmt.Errorf("routed browser requires a loopback application origin")
	}
}

// Browser headers belong to the target that installed the lease and the UI of
// that same instance. Device Control and third-party sites are separate hops.
func (c *ConnectClient) routingOrigins(ctx context.Context, req ExecuteRequest) ([]string, error) {
	origins := make([]string, 0, 2)
	add := func(raw string) error {
		u, err := leasedOrigin(raw)
		if err != nil {
			return err
		}
		for _, origin := range origins {
			if origin == u.String() {
				return nil
			}
		}
		origins = append(origins, u.String())
		return nil
	}
	if err := add(req.Parameters.RoutingAPIOrigin); err != nil {
		return nil, err
	}
	if target := req.Options.ElectronTarget; target != nil {
		renderer, err := url.Parse(target.RendererURL)
		if err != nil || renderer.User != nil {
			return nil, fmt.Errorf("invalid isolated renderer")
		}
		if renderer.Scheme == "file" && renderer.Host == "" {
			return origins, nil
		}
		if err := add(renderer.Scheme + "://" + renderer.Host); err != nil {
			return nil, err
		}
		return origins, nil
	}
	if c.resolveUI == nil || req.Parameters.RoutingScenario == "" {
		return nil, fmt.Errorf("routed browser requires a bound UI")
	}
	ui, err := c.resolveUI(ctx, req.Parameters.RoutingScenario)
	if err != nil {
		return nil, fmt.Errorf("resolve leased application UI: %w", err)
	}
	if err := add(ui); err != nil {
		return nil, err
	}
	return origins, nil
}

func (c *ConnectClient) ExecuteAdhoc(ctx context.Context, req ExecuteRequest) (*ExecuteResult, error) {
	browserReq := &basexecution.ExecuteAdhocRequest{
		FlowDefinition: req.Definition,
		// Device Control's synchronous endpoint is intentionally protected by its regular
		// request timeout. A workflow suite can legitimately run longer than
		// that, so start asynchronously and make the durable provider own the
		// completion wait through the execution-status contract instead.
		WaitForCompletion: false,
		Metadata: &basexecution.ExecutionMetadata{
			Name:        strings.TrimSpace(req.Name),
			Description: strings.TrimSpace(req.Description),
		},
		Parameters: parametersToProto(req.Parameters),
		Options: &basexecution.ExecuteWorkflowOptions{
			RequiresVideo: req.Options.RequiresVideo,
			RequiresTrace: req.Options.RequiresTrace,
			RequiresHar:   req.Options.RequiresHAR,
		},
	}
	browserReq.Parameters.ArtifactConfig = artifactConfigFor(req.Options)
	if profile := browserReq.Parameters.GetBrowserProfile(); profile != nil {
		origins, err := c.routingOrigins(ctx, req)
		if err != nil {
			return nil, err
		}
		profile.HeaderOrigins = origins
	}
	if req.Options.ElectronTarget != nil {
		target := req.Options.ElectronTarget
		if rendererURL := strings.TrimSpace(target.RendererURL); rendererURL != "" {
			// The Electron renderer is the trusted start URL for this bound
			// execution. This lets Device Control navigate the attached renderer without
			// asking the desktop provider to rediscover a Tier 1 scenario port.
			browserReq.Parameters.StartUrl = proto.String(rendererURL)
		}
		// The public Device Control contract generalized the legacy electron_target field
		// to app_target so Android WebView and future target adapters can share
		// the same validation seam. Keep workflow-health's internal name for
		// compatibility with its desktop validation API, but emit the current
		// typed contract at the provider boundary.
		browserReq.Options.AppTarget = &basexecution.AppTarget{
			TargetKind: "electron",
			TargetId:   target.TargetID, CdpEndpoint: target.CDPEndpoint,
			RendererId: target.RendererID, RendererUrl: target.RendererURL,
			RendererTitle: target.RendererTitle, ScenarioName: target.ScenarioName,
			ArtifactDigest: target.ArtifactDigest, ContextId: target.ContextID,
			CdpTransport:     target.CDPTransport,
			DownloadPath:     target.DownloadRoot,
			TestDatabaseRoot: target.TestDatabaseRoot,
		}
	}
	if req.Options.ValidationContext != nil {
		context := req.Options.ValidationContext
		browserReq.Options.ValidationContext = &basexecution.ValidationContext{
			ContextId: context.ContextID, ScenarioName: context.ScenarioName,
			ArtifactDigest: context.ArtifactDigest, TargetId: context.TargetID,
			WorkflowId: context.WorkflowID, ProfileId: context.ProfileID,
			IsolationLeaseId: context.IsolationLeaseID,
		}
	}
	request := connect.NewRequest(browserReq)
	resp, err := c.workflows.ExecuteAdhocWorkflow(ctx, request)
	if err != nil {
		return nil, err
	}
	executionID := strings.TrimSpace(resp.Msg.GetExecutionId())
	if executionID == "" {
		return nil, fmt.Errorf("Device Control started an adhoc workflow without an execution id")
	}
	return c.waitForExecution(ctx, executionID, workflowTimeout(req.Definition, c.timeout))
}

func artifactConfigFor(options ExecuteOptions) *basexecution.ArtifactCollectionConfig {
	if !options.CollectConsole && !options.CollectNetwork && !options.CollectDOM {
		return &basexecution.ArtifactCollectionConfig{Profile: proto.String(validationArtifactProfile)}
	}
	// Explicit observability cases retain assertions and screenshots while also
	// recording the requested browser signals. Keep this opt-in: routine suite
	// runs use the lean validation profile unless a case declares the need.
	return &basexecution.ArtifactCollectionConfig{
		Profile:              proto.String("custom"),
		CollectScreenshots:   proto.Bool(true),
		CollectDomSnapshots:  proto.Bool(options.CollectDOM),
		CollectConsoleLogs:   proto.Bool(options.CollectConsole),
		CollectNetworkEvents: proto.Bool(options.CollectNetwork),
		CollectExtractedData: proto.Bool(true),
		CollectAssertions:    proto.Bool(true),
		CollectCursorTrails:  proto.Bool(false),
		CollectTelemetry:     proto.Bool(true),
	}
}

func (c *ConnectClient) waitForExecution(ctx context.Context, id string, timeout time.Duration) (*ExecuteResult, error) {
	result := c.joinExecution(ctx, id, timeout)
	if ctx.Err() != nil {
		return c.settleCancelledExecution(ctx, id, timeout)
	}
	return result, nil
}

// joinExecution waits on the runner's completion signal. A transport deadline
// only detaches this wait. The next wait retains the same execution and fixture.
func (c *ConnectClient) joinExecution(ctx context.Context, id string, timeout time.Duration) *ExecuteResult {
	retry := 250 * time.Millisecond
	warned := false
	for ctx.Err() == nil {
		receipt, err := browserworkflow.WaitForTerminal(ctx, c.executions, id, timeout, "")
		if err == nil {
			return &ExecuteResult{ExecutionID: id, Status: receipt.GetStatus(), Error: strings.TrimSpace(receipt.GetError()), Execution: receipt}
		}
		if !warned && ctx.Err() == nil && connect.CodeOf(err) != connect.CodeDeadlineExceeded {
			slog.Warn("Device Control wait unavailable, retaining the same execution", "execution_id", id, "error", err)
			warned = true
		}
		select {
		case <-ctx.Done():
		case <-time.After(retry):
		}
		retry = min(2*retry, 5*time.Second)
	}
	return nil
}

// An explicit abort must join cleanup before releasing a routed fixture. A
// failed Stop transport may have reached the owner, so retry that same ID.
func (c *ConnectClient) settleCancelledExecution(parent context.Context, id string, timeout time.Duration) (*ExecuteResult, error) {
	cleanup := context.WithoutCancel(parent)
	retry := 250 * time.Millisecond
	for {
		stopCtx, cancel := context.WithTimeout(cleanup, timeout)
		req := connect.NewRequest(&basapi.StopExecutionRequest{ExecutionId: id})
		resp, err := c.executions.StopExecution(stopCtx, req)
		cancel()
		if err == nil && resp != nil && resp.Msg.GetStatus() == "stopped" {
			break
		}
		slog.Warn("Device Control cancellation not yet settled, retaining fixture ownership", "execution_id", id, "error", err)
		if code := connect.CodeOf(err); code == connect.CodePermissionDenied || code == connect.CodeUnauthenticated {
			// Never repeat an authority denial. Wait for the actual owner to
			// finish naturally before releasing its fixture.
			result := c.joinExecution(cleanup, id, timeout)
			return result, fmt.Errorf("browser execution %s finished after cancellation was denied (%v): %w", id, err, parent.Err())
		}
		<-time.After(retry)
		retry = min(2*retry, 5*time.Second)
	}
	result := c.joinExecution(cleanup, id, timeout)
	return result, fmt.Errorf("browser execution %s settled after owner cancellation: %w", id, parent.Err())
}

// workflowTimeout bounds an individual status/cleanup attachment. The Device Control
// execution owner enforces authored workflow deadlines; an observation timeout
// does not end its operation or permit another case to start.
func workflowTimeout(definition *basworkflows.WorkflowDefinitionV2, fallback time.Duration) time.Duration {
	millis := definition.GetSettings().GetTimeoutMs()
	if millis <= 0 {
		return fallback
	}
	timeout := time.Duration(millis) * time.Millisecond
	if timeout > 2*time.Hour {
		return 2 * time.Hour
	}
	if timeout > fallback {
		return timeout
	}
	return fallback
}

func (c *ConnectClient) Timeline(ctx context.Context, executionID string) (*bastimeline.ExecutionTimeline, error) {
	request := connect.NewRequest(&basapi.GetExecutionTimelineRequest{ExecutionId: executionID})
	resp, err := c.executions.GetExecutionTimeline(ctx, request)
	if err != nil {
		return nil, err
	}
	if executionID == "" || resp == nil || resp.Msg.GetExecutionId() != executionID {
		return nil, fmt.Errorf("Device Control returned an unrelated execution timeline")
	}
	return resp.Msg, nil
}

// validationArtifactProfile asks Device Control to collect what proves a case passed or
// failed and skip the rest. A validation run needs assertions, extracted data,
// and a frame at the point of failure; it does not need a full-viewport PNG of
// every variable assignment, which is where most of a suite's wall-clock goes.
//
// Product and replay executions do not set this, so they keep every frame.
const validationArtifactProfile = "validation"

func parametersToProto(params Parameters) *basexecution.ExecutionParameters {
	out := &basexecution.ExecutionParameters{
		ArtifactConfig: &basexecution.ArtifactCollectionConfig{
			Profile: proto.String(validationArtifactProfile),
		},
	}
	// The artifact profile above always populates the message, so the previous
	// "return nil when nothing was set" branch can no longer be reached.
	if strings.TrimSpace(params.ProjectRoot) != "" {
		v := strings.TrimSpace(params.ProjectRoot)
		out.ProjectRoot = &v
	}
	if len(params.InitialParams) > 0 {
		out.InitialParams = anyMapToJSONValueMap(params.InitialParams)
	}
	if len(params.InitialStore) > 0 {
		out.InitialStore = anyMapToJSONValueMap(params.InitialStore)
	}
	if len(params.Env) > 0 {
		out.Env = anyMapToJSONValueMap(params.Env)
	}
	// Only the verified lease produces routing markers. Arbitrary headers
	// (especially credentials) must never be installed on a browser context.
	if id := strings.TrimSpace(params.RoutingLeaseID); id != "" {
		out.BrowserProfile = &basbase.BrowserProfile{ExtraHeaders: map[string]string{
			"X-Vrooli-Test-Mode":     "1",
			"X-Vrooli-Test-Lease-ID": id,
		}}
	}
	return out
}

func anyMapToJSONValueMap(input map[string]any) map[string]*commonv1.JsonValue {
	out := make(map[string]*commonv1.JsonValue, len(input))
	for k, v := range input {
		out[k] = anyToJSONValue(v)
	}
	return out
}

func anyToJSONValue(v any) *commonv1.JsonValue {
	switch x := v.(type) {
	case nil:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_NullValue{NullValue: structpb.NullValue_NULL_VALUE}}
	case bool:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_BoolValue{BoolValue: x}}
	case int:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_IntValue{IntValue: int64(x)}}
	case int64:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_IntValue{IntValue: x}}
	case float64:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_DoubleValue{DoubleValue: x}}
	case string:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_StringValue{StringValue: x}}
	default:
		data, _ := json.Marshal(x)
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_StringValue{StringValue: string(data)}}
	}
}
