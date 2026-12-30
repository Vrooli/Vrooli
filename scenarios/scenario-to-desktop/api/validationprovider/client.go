// Package validationprovider adapts the shared durable scenario-validation
// contract to a target-owned desktop execution. It deliberately knows only
// the provider contract and normalized workflow path; workflow formats and
// browser automation remain owned by the provider.
package validationprovider

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	scenariovalidationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/structpb"
)

type URLResolver interface {
	ResolveScenarioURLDefault(context.Context, string) (string, error)
}

type discoveryResolver struct{}

func (discoveryResolver) ResolveScenarioURLDefault(ctx context.Context, scenario string) (string, error) {
	return discovery.ResolveScenarioURLDefault(ctx, scenario)
}

type Request struct {
	MatrixRunID                    string
	CellID                         string
	ScenarioName                   string
	ScenarioPath                   string
	WorkflowPath                   string
	WorkflowID                     string
	Target                         *domainv1.AppTarget
	ProfileID                      string
	ContextID                      string
	ArtifactDigest                 string
	BundledRuntime                 bool
	BrowserAutomationStudioVariant string
	IsolationLeaseID               string
	PrepareIsolationRestart        bool
	ResumeIsolationRestart         bool
	Timeout                        time.Duration
}

type Result struct {
	ProviderRunID string
	Passed        bool
	Reason        string
	Evidence      []*domainv1.LayeredEvidence
}

const (
	// Preserve the existing ten-minute workflow wait. Allow one additional
	// minute of bounded transport headroom. Prompt operations (discovery,
	// start, and readback) stay bounded without shortening a legitimate wait.
	defaultValidationWaitTimeout = 10 * time.Minute
	validationResponseGrace      = time.Minute
	validationPromptTimeout      = time.Minute
)

type Client struct {
	resolver      URLResolver
	http          *http.Client
	promptTimeout time.Duration
	responseGrace time.Duration
}

func NewWorkflowHealthClient() *Client {
	return NewClient(discoveryResolver{}, nil)
}

func NewClient(resolver URLResolver, httpClient *http.Client) *Client {
	return &Client{
		resolver:      resolver,
		http:          httpClient,
		promptTimeout: validationPromptTimeout,
		responseGrace: validationResponseGrace,
	}
}

// clientForOperation returns the caller-injected client unchanged. Without an
// injected client, a fresh bounded client is created for the operation so
// concurrent Execute calls never share mutable timeout state.
func (c *Client) clientForOperation(timeout time.Duration) *http.Client {
	if c.http != nil {
		return c.http
	}
	return &http.Client{Timeout: timeout}
}

func (c *Client) promptOperationTimeout() time.Duration {
	if c.promptTimeout > 0 {
		return c.promptTimeout
	}
	return validationPromptTimeout
}

func (c *Client) waitResponseGrace() time.Duration {
	if c.responseGrace > 0 {
		return c.responseGrace
	}
	return validationResponseGrace
}

func (c *Client) Execute(ctx context.Context, request Request) Result {
	if c == nil || c.resolver == nil {
		return Result{Reason: "validation provider client is unavailable"}
	}
	if request.Target == nil {
		return Result{Reason: "Electron target identity is missing"}
	}
	if strings.TrimSpace(request.WorkflowPath) == "" {
		return Result{Reason: "provider workflow path is missing"}
	}
	if request.PrepareIsolationRestart && request.ResumeIsolationRestart {
		return Result{Reason: "provider restart handoff cannot prepare and resume in one phase"}
	}
	if (request.PrepareIsolationRestart || request.ResumeIsolationRestart) && strings.TrimSpace(request.IsolationLeaseID) == "" {
		return Result{Reason: "provider restart handoff requires a stable isolation lease identity"}
	}
	resolveCtx, cancelResolve := context.WithTimeout(ctx, c.promptOperationTimeout())
	baseURL, err := c.resolver.ResolveScenarioURLDefault(resolveCtx, "workflow-health")
	cancelResolve()
	if err != nil {
		return Result{Reason: fmt.Sprintf("resolve validation provider: %v", err)}
	}
	baseURL = strings.TrimRight(baseURL, "/")
	promptClient := scenariovalidationconnect.NewDurableValidationRunServiceClient(c.clientForOperation(c.promptOperationTimeout()), baseURL)
	key := fmt.Sprintf("scenario-to-desktop:%s:%s", request.MatrixRunID, request.CellID)
	workflowPath := catalogWorkflowPath(request.ScenarioPath, request.WorkflowPath)
	startCtx, cancelStart := context.WithTimeout(ctx, c.promptOperationTimeout())
	start, err := promptClient.StartValidationRun(startCtx, connect.NewRequest(&scenariovalidationv1.StartValidationRunRequest{
		Scenario:       request.ScenarioName,
		Path:           request.ScenarioPath,
		IdempotencyKey: key,
		ParentRunId:    request.MatrixRunID,
		DesktopBinding: &scenariovalidationv1.DesktopValidationBinding{
			TargetId:         request.Target.GetTargetId(),
			CdpEndpoint:      request.Target.GetCdpEndpoint(),
			RendererId:       request.Target.GetRendererId(),
			RendererUrl:      request.Target.GetRendererUrl(),
			RendererTitle:    request.Target.GetRendererTitle(),
			ApiUrl:           request.Target.GetApiUrl(),
			TestDatabaseRoot: request.Target.GetTestDatabaseRoot(),
			ScenarioName:     request.ScenarioName,
			ArtifactDigest:   request.ArtifactDigest,
			ContextId:        request.ContextID,
			ProfileId:        request.ProfileID,
			CdpTransport:     request.Target.GetCdpTransport(),
			WorkflowPath:     workflowPath,
			// Workflow Health resolves the selected catalog asset's UUID from
			// the path. The desktop journey identifier is a path-based
			// capability, not the asset UUID, so forwarding it would make the
			// provider reject its own selected asset as an identity mismatch.
			WorkflowId:                     "",
			BundledRuntime:                 request.BundledRuntime,
			BrowserAutomationStudioVariant: request.BrowserAutomationStudioVariant,
			IsolationLeaseId:               request.IsolationLeaseID,
			PrepareIsolationRestart:        request.PrepareIsolationRestart,
			ResumeIsolationRestart:         request.ResumeIsolationRestart,
		},
	}))
	cancelStart()
	if err != nil {
		return Result{Reason: fmt.Sprintf("start provider validation: %v", err)}
	}
	if start == nil || start.Msg == nil || start.Msg.GetRun() == nil || strings.TrimSpace(start.Msg.GetRun().GetRunId()) == "" {
		return Result{Reason: "validation provider returned no durable run identity"}
	}
	providerRunID := start.Msg.GetRun().GetRunId()
	timeout := request.Timeout
	if timeout <= 0 {
		timeout = defaultValidationWaitTimeout
	}
	waitBudget := timeout + c.waitResponseGrace()
	if waitBudget < timeout {
		waitBudget = timeout
	}
	waitCtx, cancelWait := context.WithTimeout(ctx, waitBudget)
	waitClient := scenariovalidationconnect.NewDurableValidationRunServiceClient(c.clientForOperation(waitBudget), baseURL)
	wait, err := waitClient.WaitValidationRun(waitCtx, connect.NewRequest(&scenariovalidationv1.WaitValidationRunRequest{
		RunId:   providerRunID,
		Timeout: durationpb.New(timeout),
	}))
	cancelWait()
	if err != nil {
		return Result{ProviderRunID: providerRunID, Reason: fmt.Sprintf("wait provider validation: %v", err)}
	}
	if wait == nil || wait.Msg == nil || wait.Msg.GetRun() == nil {
		return Result{ProviderRunID: providerRunID, Reason: "validation provider returned no terminal run"}
	}
	if wait.Msg.GetRun().GetRunId() != providerRunID || wait.Msg.GetRun().GetCancellationRequested() {
		return Result{ProviderRunID: providerRunID, Reason: "validation provider returned a different or cancelled run"}
	}
	// An interrupted readback is not durable evidence. Never substitute the
	// transient wait response or discover a different run after a failed read.
	getCtx, cancelGet := context.WithTimeout(ctx, c.promptOperationTimeout())
	latest, getErr := promptClient.GetValidationRun(getCtx, connect.NewRequest(&scenariovalidationv1.GetValidationRunRequest{RunId: providerRunID}))
	cancelGet()
	if getErr != nil || latest == nil || latest.Msg.GetRun().GetRunId() != providerRunID {
		return Result{ProviderRunID: providerRunID, Reason: "could not read back the same durable provider run"}
	}
	run := latest.Msg.GetRun()
	result := Result{ProviderRunID: providerRunID}
	if run.GetCancellationRequested() || run.GetError() != nil || run.GetState() != scenariovalidationv1.ValidationRunState_VALIDATION_RUN_STATE_SUCCEEDED ||
		run.GetTerminalResult().GetStatus() != scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_PASSED {
		result.Reason = providerVerdictReason(run)
		if run.GetCancellationRequested() {
			result.Reason = "provider workflow was cancelled"
		}
		return result
	}
	if run.GetScenario() != request.ScenarioName || run.GetTerminalResult().GetScenario() != request.ScenarioName ||
		run.GetParentRunId() != request.MatrixRunID || run.GetIdempotencyKey() != key || filepath.Clean(run.GetPath()) != filepath.Clean(request.ScenarioPath) {
		result.Reason = "provider workflow does not match its scenario and matrix cell"
		return result
	}
	if err := validateIsolationEvidence(run.GetTerminalResult().GetNativeDetail()); err != nil {
		result.Reason = err.Error()
		return result
	}
	evidence, err := artifactEvidence(run, request)
	if err != nil {
		result.Reason = err.Error()
		return result
	}
	result.Evidence = evidence
	result.Passed = true
	return result
}

func catalogWorkflowPath(scenarioPath, workflowPath string) string {
	pathValue := filepath.Clean(strings.TrimSpace(workflowPath))
	root := filepath.Clean(strings.TrimSpace(scenarioPath))
	if pathValue == "." || root == "." || filepath.IsAbs(pathValue) == false {
		return filepath.ToSlash(pathValue)
	}
	relative, err := filepath.Rel(root, pathValue)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(pathValue)
	}
	return filepath.ToSlash(relative)
}

func validateIsolationEvidence(native *anypb.Any) error {
	if native == nil {
		return fmt.Errorf("provider validation omitted routed isolation evidence")
	}
	detail := &structpb.Struct{}
	if err := native.UnmarshalTo(detail); err != nil {
		return fmt.Errorf("provider returned invalid native validation evidence: %w", err)
	}
	execution := structValue(detail, "execution")
	isolation := structValue(execution, "isolation")
	if isolation == nil {
		return fmt.Errorf("provider validation omitted routed isolation evidence")
	}
	if !boolValue(isolation, "installed") {
		return fmt.Errorf("provider validation did not prove routed test isolation")
	}
	if strings.TrimSpace(stringValue(isolation, "lease_id")) == "" {
		return fmt.Errorf("provider validation omitted routed isolation lease identity")
	}
	for _, field := range []string{"install_error", "heartbeat_error", "clear_error"} {
		if strings.TrimSpace(stringValue(isolation, field)) != "" {
			return fmt.Errorf("provider validation reported routed isolation %s", field)
		}
	}
	for _, field := range []string{"primary_during_test_mode_requests", "primary_root_writes_during_test_mode"} {
		if _, ok := isolation.GetFields()[field].GetKind().(*structpb.Value_NumberValue); !ok {
			return fmt.Errorf("provider validation omitted isolation counter %s", field)
		}
	}
	if numberValue(isolation, "primary_during_test_mode_requests") != 0 || numberValue(isolation, "primary_root_writes_during_test_mode") != 0 {
		return fmt.Errorf("provider validation reported primary-storage activity during test mode")
	}
	return nil
}

func structValue(parent *structpb.Struct, field string) *structpb.Struct {
	if parent == nil {
		return nil
	}
	value := parent.GetFields()[field]
	if value == nil {
		return nil
	}
	return value.GetStructValue()
}

func stringValue(parent *structpb.Struct, field string) string {
	if parent == nil || parent.GetFields()[field] == nil {
		return ""
	}
	return parent.GetFields()[field].GetStringValue()
}

func boolValue(parent *structpb.Struct, field string) bool {
	if parent == nil || parent.GetFields()[field] == nil {
		return false
	}
	return parent.GetFields()[field].GetBoolValue()
}

func numberValue(parent *structpb.Struct, field string) float64 {
	if parent == nil || parent.GetFields()[field] == nil {
		return 0
	}
	return parent.GetFields()[field].GetNumberValue()
}

func providerVerdictReason(run *scenariovalidationv1.ValidationRun) string {
	if run == nil {
		return "validation provider returned no run"
	}
	if terminal := run.GetTerminalResult(); terminal != nil && terminal.GetStatus() != scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_UNSPECIFIED {
		return "validation provider verdict: " + terminal.GetStatus().String()
	}
	return "validation provider did not pass the selected workflow"
}
