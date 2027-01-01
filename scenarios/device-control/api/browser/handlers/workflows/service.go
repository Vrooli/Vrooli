package workflows

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	actions "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/actions"
	agentaccess "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/agentaccess"
	contractvalues "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	autodriver "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	aihandlers "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/ai"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/executionkey"
	workflowservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	workflowvalidator "github.com/vrooli/vrooli/scenarios/device-control/api/browser/workflow/validator"
)

const defaultSeedScenario = "device-control"

// service implements apiconnect.WorkflowsServiceHandler.
type service struct {
	deps Deps
}

func (s *service) log() *logrus.Logger { return s.deps.Logger }

func (s *service) authorizeProject(ctx context.Context, projectID string, write bool) error {
	if !agentaccess.HasBrowserAgentCredentials(ctx) {
		return nil
	}
	if s.deps.ProjectScopes == nil {
		return errors.New("Agent Manager project-scope authorizer is unavailable")
	}
	if write {
		return s.deps.ProjectScopes.AuthorizeProjectWrite(ctx, projectID)
	}
	return s.deps.ProjectScopes.AuthorizeProjectRead(ctx, projectID)
}

func (s *service) authorizeWorkflowProject(ctx context.Context, workflowID string, write bool) error {
	if !agentaccess.HasBrowserAgentCredentials(ctx) {
		return nil
	}
	loaded, err := s.deps.Catalog.GetWorkflowAPI(ctx, &basapi.GetWorkflowRequest{WorkflowId: workflowID})
	if err != nil || loaded == nil || loaded.GetWorkflow() == nil || strings.TrimSpace(loaded.GetWorkflow().GetProjectId()) == "" {
		return errors.New("workflow project is unavailable")
	}
	return s.authorizeProject(ctx, loaded.GetWorkflow().GetProjectId(), write)
}

func withGatewayOperationID(ctx context.Context, header http.Header) context.Context {
	operationID := strings.TrimSpace(header.Get("X-Vrooli-Root-Operation-ID"))
	if operationID == "" {
		operationID = strings.TrimSpace(header.Get("Idempotency-Key"))
	}
	if operationID == "" {
		return ctx
	}
	return aihandlers.WithGatewayRootOperationID(ctx, operationID)
}

func workflowError(err error) *connect.Error {
	if errors.Is(err, actions.ErrRecordedInputs) {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	result := connect.NewError(connect.CodeInternal, err)
	var gatewayErr *connect.Error
	if errors.As(err, &gatewayErr) {
		result = connect.NewError(gatewayErr.Code(), err)
		if operationID := gatewayErr.Meta().Get("X-Vrooli-Root-Operation-ID"); operationID != "" {
			result.Meta().Set("X-Vrooli-Root-Operation-ID", operationID)
		}
	}
	return result
}

func parseWorkflowID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return uuid.Nil, errInvalidWorkflowID
	}
	return id, nil
}

// ---------------------------------------------------------------------------
// ListWorkflows
// ---------------------------------------------------------------------------

func (s *service) ListWorkflows(
	ctx context.Context,
	req *connect.Request[basapi.ListWorkflowsRequest],
) (*connect.Response[basapi.ListWorkflowsResponse], error) {
	if agentaccess.HasBrowserAgentCredentials(ctx) {
		projectID := strings.TrimSpace(req.Msg.GetProjectId())
		if projectID == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("agent workflow listing requires an exact project_id"))
		}
		if err := s.authorizeProject(ctx, projectID, false); err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("browser project read scope denied"))
		}
	}
	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.DefaultRequest)
	defer cancel()

	resp, err := s.deps.Catalog.ListWorkflows(ctx, req.Msg)
	if err != nil {
		s.log().WithError(err).Error("list workflows failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(resp), nil
}

// ---------------------------------------------------------------------------
// GetWorkflow
// ---------------------------------------------------------------------------

func (s *service) GetWorkflow(
	ctx context.Context,
	req *connect.Request[basapi.GetWorkflowRequest],
) (*connect.Response[basapi.GetWorkflowResponse], error) {
	if _, err := parseWorkflowID(req.Msg.GetWorkflowId()); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.DefaultRequest)
	defer cancel()

	resp, err := s.deps.Catalog.GetWorkflowAPI(ctx, req.Msg)
	if err != nil {
		if errors.Is(err, database.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, errWorkflowNotFound)
		}
		s.log().WithError(err).WithField("workflow_id", req.Msg.GetWorkflowId()).Error("get workflow failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if agentaccess.HasBrowserAgentCredentials(ctx) {
		if resp == nil || resp.GetWorkflow() == nil || strings.TrimSpace(resp.GetWorkflow().GetProjectId()) == "" {
			return nil, connect.NewError(connect.CodeNotFound, errWorkflowNotFound)
		}
		if err := s.authorizeProject(ctx, resp.GetWorkflow().GetProjectId(), false); err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("browser project read scope denied"))
		}
	}
	return connect.NewResponse(resp), nil
}

// ---------------------------------------------------------------------------
// CreateWorkflow
// ---------------------------------------------------------------------------

func (s *service) CreateWorkflow(
	ctx context.Context,
	req *connect.Request[basapi.CreateWorkflowRequest],
) (*connect.Response[basapi.CreateWorkflowResponse], error) {
	if strings.TrimSpace(req.Msg.GetProjectId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("project_id is required"))
	}
	if strings.TrimSpace(req.Msg.GetName()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("name is required"))
	}
	if agentaccess.HasBrowserAgentCredentials(ctx) && (req.Msg.GetFlowDefinition() == nil || strings.TrimSpace(req.Msg.GetAiPrompt()) != "") {
		return nil, denyDelegation("delegated creation requires a supplied workflow definition")
	}
	if err := s.authorizeProject(ctx, req.Msg.GetProjectId(), true); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("browser project write scope denied"))
	}

	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.DefaultRequest)
	defer cancel()
	ctx = withGatewayOperationID(ctx, req.Header())

	resp, err := s.deps.Catalog.CreateWorkflow(ctx, req.Msg)
	if err != nil {
		if errors.Is(err, workflowservice.ErrWorkflowNameConflict) {
			return nil, connect.NewError(connect.CodeAlreadyExists, errWorkflowNameConflict)
		}
		if errors.Is(err, workflowservice.ErrInvalidWorkflowFormat) {
			return nil, connect.NewError(connect.CodeInvalidArgument, errInvalidWorkflowFormat)
		}
		s.log().WithError(err).Error("create workflow failed")
		return nil, workflowError(err)
	}
	return connect.NewResponse(resp), nil
}

// ---------------------------------------------------------------------------
// UpdateWorkflow
// ---------------------------------------------------------------------------

func (s *service) UpdateWorkflow(
	ctx context.Context,
	req *connect.Request[basapi.UpdateWorkflowRequest],
) (*connect.Response[basapi.UpdateWorkflowResponse], error) {
	if _, err := parseWorkflowID(req.Msg.GetWorkflowId()); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if agentaccess.HasBrowserAgentCredentials(ctx) && req.Msg.GetExpectedVersion() < 1 {
		return nil, denyDelegation("delegated updates require an expected version")
	}
	if err := s.authorizeWorkflowProject(ctx, req.Msg.GetWorkflowId(), true); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("browser project write scope denied"))
	}

	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.DefaultRequest)
	defer cancel()
	ctx = withGatewayOperationID(ctx, req.Header())

	resp, err := s.deps.Catalog.UpdateWorkflow(ctx, req.Msg)
	if err != nil {
		if errors.Is(err, workflowservice.ErrWorkflowVersionConflict) {
			return nil, connect.NewError(connect.CodeAborted, errWorkflowVersionConfl)
		}
		if errors.Is(err, database.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, errWorkflowNotFound)
		}
		if errors.Is(err, workflowservice.ErrInvalidWorkflowFormat) {
			return nil, connect.NewError(connect.CodeInvalidArgument, errInvalidWorkflowFormat)
		}
		s.log().WithError(err).WithField("workflow_id", req.Msg.GetWorkflowId()).Error("update workflow failed")
		return nil, workflowError(err)
	}
	return connect.NewResponse(resp), nil
}

// ---------------------------------------------------------------------------
// DeleteWorkflow
// ---------------------------------------------------------------------------

func (s *service) DeleteWorkflow(
	ctx context.Context,
	req *connect.Request[basapi.DeleteWorkflowRequest],
) (*connect.Response[basapi.DeleteWorkflowResponse], error) {
	if _, err := parseWorkflowID(req.Msg.GetWorkflowId()); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := s.authorizeWorkflowProject(ctx, req.Msg.GetWorkflowId(), true); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("browser project write scope denied"))
	}

	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.DefaultRequest)
	defer cancel()

	resp, err := s.deps.Catalog.DeleteWorkflow(ctx, req.Msg)
	if err != nil {
		if errors.Is(err, database.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, errWorkflowNotFound)
		}
		s.log().WithError(err).WithField("workflow_id", req.Msg.GetWorkflowId()).Error("delete workflow failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(resp), nil
}

// ---------------------------------------------------------------------------
// ExecuteWorkflow
// ---------------------------------------------------------------------------

func (s *service) ExecuteWorkflow(
	ctx context.Context,
	req *connect.Request[basapi.ExecuteWorkflowRequest],
) (*connect.Response[basapi.ExecuteWorkflowResponse], error) {
	if _, err := parseWorkflowID(req.Msg.GetWorkflowId()); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.ExtendedRequest)
	defer cancel()

	opts, err := s.savedExecutionOptions(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	key, err := executionkey.Parse(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	if key != nil {
		request, err := executionRequest(*key, req.Msg)
		if err != nil {
			return nil, err
		}
		// A retry can arrive after workflow changes, retention or a restart.
		// Do not even prepare another browser when the original is known.
		if prior, err := s.priorExecution(ctx, request); err != nil || prior != nil {
			return prior, err
		}
		if opts == nil {
			opts = &workflowservice.ExecuteOptions{}
		}
		opts.Request = request
		opts.EphemeralInputs = true
	}

	seedPlan, err := s.applySeedIfNeeded(ctx, req.Msg.GetOptions(), &req.Msg.Parameters)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	resp, err := s.deps.Executor.ExecuteWorkflowAPIWithOptions(ctx, req.Msg, opts)
	if err != nil {
		if key != nil {
			// A concurrent winner or a lost commit response can surface as
			// an error. Resolve it by read, never by a second dispatch.
			if prior, readErr := s.priorExecution(ctx, opts.Request); readErr != nil || prior != nil {
				return prior, readErr
			}
			if errors.Is(err, database.ErrRequestClaimed) {
				return nil, connect.NewError(connect.CodeUnavailable, database.ErrReconciliationRequired)
			}
			// The owner may report filesystem paths or profile diagnostics.
			// Keep private details out of the consumer's durable error record.
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("keyed execution could not be confirmed, inspect the original operation in Device Control"))
		}
		if seedPlan != nil && seedPlan.cleanup != nil {
			_ = seedPlan.cleanup(context.Background())
		}
		if errors.Is(err, actions.ErrRecordedInputs) {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		var seedErr *workflowservice.SeedRequirementError
		if errors.As(err, &seedErr) {
			return nil, connect.NewError(
				connect.CodeFailedPrecondition,
				fmt.Errorf("%s (missing: %s)", seedErr.Error(), strings.Join(seedErr.MissingKeys, ", ")),
			)
		}
		if errors.Is(err, workflowservice.ErrWorkflowExecutionCapacity) {
			return nil, connect.NewError(connect.CodeResourceExhausted, err)
		}
		s.log().WithError(err).Error("execute workflow failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	if err := s.finalizeSeedPlan(ctx, seedPlan, resp.GetExecutionId(), req.Msg.GetWaitForCompletion()); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	response := connect.NewResponse(resp)
	if key != nil {
		response.Header().Set("X-Vrooli-Browser-Effect", "unverified")
	}
	return response, nil
}

// ---------------------------------------------------------------------------
// ExecuteAdhocWorkflow
// ---------------------------------------------------------------------------

func (s *service) ExecuteAdhocWorkflow(
	ctx context.Context,
	req *connect.Request[basexecution.ExecuteAdhocRequest],
) (*connect.Response[basexecution.ExecuteAdhocResponse], error) {
	if req.Msg.GetFlowDefinition() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errCurrentFlowRequired)
	}

	// Adhoc callers explicitly opt into synchronous execution with
	// wait_for_completion. Use the completion budget rather than the generic
	// extended request timeout, which is intentionally short for CRUD calls.
	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.ExecutionCompletion)
	defer cancel()

	opts := executeOptionsFromProto(req.Msg.GetOptions())
	if agentaccess.HasBrowserAgentCredentials(ctx) {
		var err error
		opts, err = s.authorizeObservation(ctx, req.Msg.GetProjectId(), req.Msg.GetFlowDefinition(), req.Msg.GetParameters(), req.Msg.GetOptions())
		if err != nil {
			return nil, err
		}
	}

	seedPlan, err := s.applySeedIfNeeded(ctx, req.Msg.GetOptions(), &req.Msg.Parameters)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	resp, err := s.deps.Executor.ExecuteAdhocWorkflowAPIWithOptions(ctx, req.Msg, opts)
	if err != nil {
		if seedPlan != nil && seedPlan.cleanup != nil {
			_ = seedPlan.cleanup(context.Background())
		}
		if errors.Is(err, actions.ErrRecordedInputs) {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		var seedErr *workflowservice.SeedRequirementError
		if errors.As(err, &seedErr) {
			return nil, connect.NewError(
				connect.CodeFailedPrecondition,
				fmt.Errorf("%s (missing: %s)", seedErr.Error(), strings.Join(seedErr.MissingKeys, ", ")),
			)
		}
		if errors.Is(err, workflowservice.ErrWorkflowExecutionCapacity) {
			return nil, connect.NewError(connect.CodeResourceExhausted, err)
		}
		s.log().WithError(err).Error("execute adhoc workflow failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	if err := s.finalizeSeedPlan(ctx, seedPlan, resp.GetExecutionId(), req.Msg.GetWaitForCompletion()); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(resp), nil
}

// ---------------------------------------------------------------------------
// ValidateWorkflow
// ---------------------------------------------------------------------------

func (s *service) ValidateWorkflow(
	ctx context.Context,
	req *connect.Request[basapi.ValidateWorkflowRequest],
) (*connect.Response[basapi.ValidateWorkflowResponse], error) {
	if req.Msg.GetWorkflow() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errWorkflowPayload)
	}
	projectID := req.Msg.GetProjectId()
	var previous *basapi.GetWorkflowResponse
	if req.Msg.BaselineWorkflowId != "" {
		var err error
		previous, err = s.deps.Catalog.GetWorkflowAPI(ctx, &basapi.GetWorkflowRequest{WorkflowId: req.Msg.BaselineWorkflowId})
		if err != nil || previous.GetWorkflow() == nil {
			return nil, connect.NewError(connect.CodeNotFound, errWorkflowNotFound)
		}
		if projectID != "" && projectID != previous.GetWorkflow().GetProjectId() {
			return nil, denyDelegation("workflow baseline is outside the selected project")
		}
		projectID = previous.GetWorkflow().GetProjectId()
	}
	if agentaccess.HasBrowserAgentCredentials(ctx) && (strings.TrimSpace(projectID) == "" || s.authorizeProject(ctx, projectID, false) != nil) {
		return nil, denyDelegation("workflow validation requires project read scope")
	}
	result := s.deps.Validator.ValidateDefinition(ctx, req.Msg.GetWorkflow())
	if req.Msg.RequireAssertion || previous != nil {
		var baseline *basworkflows.WorkflowDefinitionV2
		if previous != nil {
			if req.Msg.ExpectedVersion < 1 || previous.Workflow.Version != req.Msg.ExpectedVersion {
				return nil, connect.NewError(connect.CodeAborted, errors.New("repair baseline version changed"))
			}
			baseline = previous.Workflow.FlowDefinition
		}
		if err := workflowvalidator.ValidatePromotionChecks(baseline, req.Msg.Workflow); err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
	}
	return connect.NewResponse(&basapi.ValidateWorkflowResponse{Result: result}), nil
}

// ---------------------------------------------------------------------------
// ValidateResolvedWorkflow
// ---------------------------------------------------------------------------

func (s *service) ValidateResolvedWorkflow(
	ctx context.Context,
	req *connect.Request[basapi.ValidateWorkflowRequest],
) (*connect.Response[basapi.ValidateWorkflowResponse], error) {
	// Resolved validation runs the same semantic lint over a WorkflowDefinitionV2;
	// the additional "tokens must be substituted" check is enforced by the
	// validator's V2 lint pass already.
	if req.Msg.GetWorkflow() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errWorkflowPayload)
	}
	result := s.deps.Validator.ValidateDefinition(ctx, req.Msg.GetWorkflow())
	return connect.NewResponse(&basapi.ValidateWorkflowResponse{Result: result}), nil
}

// ---------------------------------------------------------------------------
// ModifyWorkflow
// ---------------------------------------------------------------------------

func (s *service) ModifyWorkflow(
	ctx context.Context,
	req *connect.Request[basapi.ModifyWorkflowRequest],
) (*connect.Response[basapi.UpdateWorkflowResponse], error) {
	workflowID, err := parseWorkflowID(req.Msg.GetWorkflowId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	prompt := strings.TrimSpace(req.Msg.GetModificationPrompt())
	if prompt == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errModifyPromptRequired)
	}
	if req.Msg.GetCurrentFlow() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errCurrentFlowRequired)
	}

	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.ExtendedRequest)
	defer cancel()
	ctx = withGatewayOperationID(ctx, req.Header())

	resp, err := s.deps.Catalog.ModifyWorkflowAPI(ctx, workflowID, prompt, req.Msg.GetCurrentFlow())
	if err != nil {
		var aiErr *workflowservice.AIWorkflowError
		if errors.As(err, &aiErr) {
			return nil, connect.NewError(connect.CodeInvalidArgument, aiErr)
		}
		if errors.Is(err, database.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, errWorkflowNotFound)
		}
		s.log().WithError(err).WithField("workflow_id", workflowID).Error("modify workflow failed")
		return nil, workflowError(err)
	}
	return connect.NewResponse(resp), nil
}

// ---------------------------------------------------------------------------
// ListWorkflowVersions
// ---------------------------------------------------------------------------

func (s *service) ListWorkflowVersions(
	ctx context.Context,
	req *connect.Request[basapi.ListWorkflowVersionsRequest],
) (*connect.Response[basapi.WorkflowVersionList], error) {
	workflowID, err := parseWorkflowID(req.Msg.GetWorkflowId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := s.authorizeWorkflowProject(ctx, req.Msg.GetWorkflowId(), false); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("browser project read scope denied"))
	}

	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.DefaultRequest)
	defer cancel()

	list, err := s.deps.Catalog.ListWorkflowVersionsAPI(ctx, workflowID)
	if err != nil {
		if errors.Is(err, database.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, errWorkflowNotFound)
		}
		s.log().WithError(err).WithField("workflow_id", workflowID).Error("list versions failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(list), nil
}

// ---------------------------------------------------------------------------
// GetWorkflowVersion
// ---------------------------------------------------------------------------

func (s *service) GetWorkflowVersion(
	ctx context.Context,
	req *connect.Request[basapi.GetWorkflowVersionRequest],
) (*connect.Response[basapi.WorkflowVersion], error) {
	workflowID, err := parseWorkflowID(req.Msg.GetWorkflowId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if req.Msg.GetVersion() <= 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("version must be >= 1"))
	}
	if err := s.authorizeWorkflowProject(ctx, req.Msg.GetWorkflowId(), false); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("browser project read scope denied"))
	}

	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.DefaultRequest)
	defer cancel()

	version, err := s.deps.Catalog.GetWorkflowVersionAPI(ctx, workflowID, req.Msg.GetVersion())
	if err != nil {
		if errors.Is(err, workflowservice.ErrWorkflowVersionNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, errWorkflowNotFound)
		}
		s.log().WithError(err).WithField("workflow_id", workflowID).Error("get workflow version failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(version), nil
}

// ---------------------------------------------------------------------------
// RestoreWorkflowVersion
// ---------------------------------------------------------------------------

func (s *service) RestoreWorkflowVersion(
	ctx context.Context,
	req *connect.Request[basapi.RestoreWorkflowVersionRequest],
) (*connect.Response[basapi.RestoreWorkflowVersionResponse], error) {
	workflowID, err := parseWorkflowID(req.Msg.GetWorkflowId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if req.Msg.GetVersion() <= 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("version must be >= 1"))
	}

	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.ExtendedRequest)
	defer cancel()

	resp, err := s.deps.Catalog.RestoreWorkflowVersionAPI(ctx, workflowID, req.Msg.GetVersion(), req.Msg.GetChangeDescription())
	if err != nil {
		if errors.Is(err, workflowservice.ErrWorkflowVersionNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, errWorkflowNotFound)
		}
		s.log().WithError(err).WithField("workflow_id", workflowID).Error("restore workflow version failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(resp), nil
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// executeOptionsFromProto bridges the proto ExecuteWorkflowOptions to the
// workflowservice.ExecuteOptions struct understood by the executor.
func executeOptionsFromProto(opts *basexecution.ExecuteWorkflowOptions) *workflowservice.ExecuteOptions {
	if opts == nil {
		return nil
	}
	if !opts.GetRequiresVideo() &&
		!opts.GetRequiresTrace() &&
		!opts.GetRequiresHar() &&
		!opts.GetFrameStreaming() && opts.GetAppTarget() == nil && opts.GetValidationContext() == nil {
		return nil
	}
	out := &workflowservice.ExecuteOptions{
		RequiresVideo:        opts.GetRequiresVideo(),
		RequiresTrace:        opts.GetRequiresTrace(),
		RequiresHAR:          opts.GetRequiresHar(),
		EnableFrameStreaming: opts.GetFrameStreaming(),
	}
	if opts.FrameStreamingQuality != nil {
		out.FrameStreamingQuality = int(opts.GetFrameStreamingQuality())
	}
	if opts.FrameStreamingFps != nil {
		out.FrameStreamingFPS = int(opts.GetFrameStreamingFps())
	}
	if target := opts.GetAppTarget(); target != nil {
		out.AppTarget = &autodriver.AppTarget{
			TargetID: target.GetTargetId(), CDPEndpoint: target.GetCdpEndpoint(),
			RendererID: target.GetRendererId(), RendererURL: target.GetRendererUrl(),
			RendererTitle: target.GetRendererTitle(), ScenarioName: target.GetScenarioName(),
			ArtifactDigest: target.GetArtifactDigest(), ContextID: target.GetContextId(),
			CDPTransport: target.GetCdpTransport(), TargetKind: target.GetTargetKind(),
			DownloadPath: target.GetDownloadPath(), TestDatabaseRoot: target.GetTestDatabaseRoot(),
		}
	}
	if validationContext := opts.GetValidationContext(); validationContext != nil {
		out.ValidationContext = &autodriver.ValidationContext{
			ContextID: validationContext.GetContextId(), ScenarioName: validationContext.GetScenarioName(),
			ArtifactDigest: validationContext.GetArtifactDigest(), TargetID: validationContext.GetTargetId(),
			WorkflowID: validationContext.GetWorkflowId(), ProfileID: validationContext.GetProfileId(),
			IsolationLeaseID: validationContext.GetIsolationLeaseId(),
		}
	}
	return out
}

// seedCleanupPlan tracks deferred cleanup of an applied seed.
type seedCleanupPlan struct {
	cleanup      func(context.Context) error
	cleanupToken string
	seedScenario string
}

// applySeedIfNeeded resolves the seed_mode option, applies the seed via the
// configured SeedRunner, and merges the resulting state into the execution
// parameters. Returns a cleanup plan when a seed was applied.
func (s *service) applySeedIfNeeded(
	ctx context.Context,
	opts *basexecution.ExecuteWorkflowOptions,
	params **basexecution.ExecutionParameters,
) (*seedCleanupPlan, error) {
	if opts == nil {
		return nil, nil
	}
	mode := strings.ToLower(strings.TrimSpace(opts.GetSeedMode()))
	if mode == "" {
		return nil, nil
	}
	if mode != "needs-applying" {
		return nil, fmt.Errorf("%w: %q", errUnsupportedSeedMode, mode)
	}
	if s.deps.SeedRunner == nil {
		return nil, errSeedCleanupUnavail
	}
	scenario := strings.TrimSpace(opts.GetSeedScenario())
	if scenario == "" {
		scenario = defaultSeedScenario
	}
	if strings.EqualFold(scenario, defaultSeedScenario) {
		return nil, errSeedSelfReference
	}

	cleanupToken, seedState, err := s.deps.SeedRunner.ApplySeed(ctx, scenario, false)
	if err != nil {
		return nil, err
	}
	mergeSeedState(params, seedState)

	plan := &seedCleanupPlan{
		cleanupToken: cleanupToken,
		seedScenario: scenario,
		cleanup: func(cleanupCtx context.Context) error {
			return s.deps.SeedRunner.CleanupSeed(cleanupCtx, scenario, cleanupToken)
		},
	}
	return plan, nil
}

// finalizeSeedPlan either runs cleanup synchronously (wait_for_completion=true)
// or schedules deferred cleanup. Returns an error only when no scheduler is
// configured.
func (s *service) finalizeSeedPlan(
	ctx context.Context,
	plan *seedCleanupPlan,
	executionID string,
	waitForCompletion bool,
) error {
	if plan == nil {
		return nil
	}
	if waitForCompletion {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), config.Load().Timeouts.DefaultRequest)
		defer cancel()
		if err := plan.cleanup(cleanupCtx); err != nil {
			return fmt.Errorf("seed cleanup failed: %w", err)
		}
		_ = ctx
		return nil
	}
	if s.deps.SeedScheduler == nil {
		return errSeedCleanupUnavail
	}
	if err := s.deps.SeedScheduler.Schedule(executionID, plan.seedScenario, plan.cleanupToken); err != nil {
		return fmt.Errorf("seed cleanup scheduling failed: %w", err)
	}
	return nil
}

func mergeSeedState(params **basexecution.ExecutionParameters, seedState map[string]any) {
	if params == nil {
		return
	}
	if *params == nil {
		*params = &basexecution.ExecutionParameters{}
	}
	if (*params).InitialParams == nil {
		(*params).InitialParams = map[string]*commonv1.JsonValue{}
	}
	for key, value := range seedState {
		if _, exists := (*params).InitialParams[key]; exists {
			continue
		}
		(*params).InitialParams[key] = contractvalues.AnyToJsonValue(value)
	}
	if (*params).Env == nil {
		(*params).Env = map[string]*commonv1.JsonValue{}
	}
	if _, exists := (*params).Env["seed_applied"]; !exists {
		(*params).Env["seed_applied"] = contractvalues.AnyToJsonValue(true)
	}
}
