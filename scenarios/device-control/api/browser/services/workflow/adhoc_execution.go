package workflow

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	apiidentity "github.com/vrooli/api-core/identity"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	autocontracts "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/enums"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/readiness"
	"google.golang.org/protobuf/proto"
)

const (
	adhocWorkflowIndexName       = "adhoc"
	adhocWorkflowIndexFolderPath = "/__adhoc"
)

func (s *WorkflowService) ensureAdhocWorkflowIndex(ctx context.Context) (uuid.UUID, error) {
	existing, err := s.repo.GetWorkflowByName(ctx, adhocWorkflowIndexName, adhocWorkflowIndexFolderPath)
	if err == nil && existing != nil && existing.ID != uuid.Nil {
		if existing.ProjectID != nil {
			return uuid.Nil, errors.New("ad hoc workflow index must be project independent")
		}
		return existing.ID, nil
	}
	if err != nil && !errors.Is(err, database.ErrNotFound) {
		return uuid.Nil, err
	}

	index := &database.WorkflowIndex{
		ID:         uuid.New(),
		ProjectID:  nil,
		Name:       adhocWorkflowIndexName,
		FolderPath: adhocWorkflowIndexFolderPath,
		FilePath:   "",
		Version:    1,
		CreatedAt:  time.Now().UTC(),
		UpdatedAt:  time.Now().UTC(),
	}
	if createErr := s.repo.CreateWorkflow(ctx, index); createErr != nil {
		// Possible concurrent creation or unique constraint; attempt to read it back.
		latest, getErr := s.repo.GetWorkflowByName(ctx, adhocWorkflowIndexName, adhocWorkflowIndexFolderPath)
		if getErr == nil && latest != nil && latest.ID != uuid.Nil && latest.ProjectID == nil {
			return latest.ID, nil
		}
		if getErr != nil {
			return uuid.Nil, getErr
		}
		return uuid.Nil, createErr
	}
	return index.ID, nil
}

// ExecuteAdhocWorkflowAPI executes a provided workflow definition without persisting it as a workflow index.
// Artifacts are still recorded to disk using the standard recorder.
func (s *WorkflowService) ExecuteAdhocWorkflowAPI(ctx context.Context, req *basexecution.ExecuteAdhocRequest) (*basexecution.ExecuteAdhocResponse, error) {
	return s.ExecuteAdhocWorkflowAPIWithOptions(ctx, req, nil)
}

// ExecuteAdhocWorkflowAPIWithOptions executes a provided workflow definition without persisting it as a workflow index.
// Artifacts are still recorded to disk using the standard recorder.
func (s *WorkflowService) ExecuteAdhocWorkflowAPIWithOptions(ctx context.Context, req *basexecution.ExecuteAdhocRequest, opts *ExecuteOptions) (*basexecution.ExecuteAdhocResponse, error) {
	return s.executeAdhocWorkflow(ctx, req, opts)
}

// ExecuteSystemCaptureAdhocWorkflowAPIWithOptions authenticates CaptureService
// before dispatching its generated workflow to the shared executor.
func (s *WorkflowService) ExecuteSystemCaptureAdhocWorkflowAPIWithOptions(ctx context.Context, req *basexecution.ExecuteAdhocRequest, opts *ExecuteOptions) (*basexecution.ExecuteAdhocResponse, error) {
	principal, ok := apiidentity.PrincipalFromContext(ctx)
	if !ok || !principal.Verified || principal.Kind != apiidentity.ActorService ||
		principal.Subject != "experience-manager-bas-capture" || principal.Issuer != "scenario-authenticator" ||
		principal.Audience != "scenario-authenticator:device-control" ||
		len(principal.Scopes) != 1 || principal.Scopes[0] != "device-control:capture" {
		return nil, errors.New("verified BAS capture service principal is required")
	}
	return s.executeAdhocWorkflow(ctx, req, opts)
}

func (s *WorkflowService) executeAdhocWorkflow(ctx context.Context, req *basexecution.ExecuteAdhocRequest, opts *ExecuteOptions) (*basexecution.ExecuteAdhocResponse, error) {
	if req == nil {
		return nil, errors.New("request is nil")
	}
	if req.FlowDefinition == nil {
		return nil, fmt.Errorf("flow_definition is required")
	}

	parameters, opts, err := recordingPlayback(req.FlowDefinition, req.Parameters, opts)
	if err != nil {
		return nil, err
	}
	var adhocProjectID *uuid.UUID
	if req.ProjectId != nil {
		id, err := uuid.Parse(req.GetProjectId())
		if err != nil || id == uuid.Nil || id.String() != req.GetProjectId() {
			return nil, errors.New("canonical project_id is required")
		}
		project, err := s.repo.GetProject(ctx, id)
		if err != nil || project == nil || project.ID != id {
			return nil, errors.New("ad hoc execution project is unavailable")
		}
		adhocProjectID = &id
	}
	executionID := uuid.New()
	if opts != nil && opts.ExecutionID != nil {
		executionID = *opts.ExecutionID
	}
	workflowID, err := s.ensureAdhocWorkflowIndex(ctx)
	if err != nil {
		return nil, fmt.Errorf("ensure adhoc workflow index: %w", err)
	}

	now := time.Now().UTC()
	wf := &basapi.WorkflowSummary{
		Id:                    workflowID.String(),
		ProjectId:             req.GetProjectId(),
		Name:                  strings.TrimSpace(req.GetMetadata().GetName()),
		FolderPath:            "/",
		Description:           strings.TrimSpace(req.GetMetadata().GetDescription()),
		Version:               1,
		CreatedAt:             autocontracts.TimeToTimestamp(now),
		UpdatedAt:             autocontracts.TimeToTimestamp(now),
		FlowDefinition:        req.FlowDefinition,
		LastChangeSource:      basbase.ChangeSource_CHANGE_SOURCE_MANUAL,
		LastChangeDescription: "Adhoc execution",
	}
	if strings.TrimSpace(wf.Name) == "" {
		wf.Name = "adhoc"
	}

	store, params, env, artifactCfg, execBrowserProfile, projectRoot, startURL, sessionProfileID, saveSessionProfileID, restoreTabs, navigationWaitUntil, continueOnError := executionParametersToMaps(parameters)
	lease := reservationFrom(ctx)
	trigger, kind := "api", basbase.TriggerType_TRIGGER_TYPE_API
	var source *basexecution.TriggerMetadata
	if opts != nil && opts.ScheduleID != uuid.Nil {
		if lease == nil || !opts.EphemeralInputs || opts.ExecutionID == nil || adhocProjectID != nil {
			return nil, errors.New("scheduled check requires a fresh, reserved browser")
		}
		trigger, kind = "scheduled", basbase.TriggerType_TRIGGER_TYPE_SCHEDULED
		source = &basexecution.TriggerMetadata{ScheduleId: proto.String(opts.ScheduleID.String())}
	}
	if lease != nil && (sessionProfileID != "" || saveSessionProfileID != "" || restoreTabs ||
		opts == nil || opts.ManagedSession != nil || opts.AppTarget != nil || opts.ResumeAfterStep != nil || opts.ResumedFromID != nil) {
		return nil, errors.New("a reserved execution requires a fresh isolated session")
	}
	if err := validateProjectRoot(projectRoot); err != nil {
		return nil, err
	}
	if err := validateSeedRequirements(req.FlowDefinition, store, params, env); err != nil {
		return nil, err
	}
	if err := s.validateAdhocSubflows(ctx, req.FlowDefinition, workflowID, projectRoot); err != nil {
		return nil, err
	}

	// Settle the opening navigation on the target scenario's declared surfaces.
	// This is the path bas/ cases actually take — Workflow Health runs every
	// case through ExecuteAdhocWorkflow — so without it the declared contract
	// would be resolved for captures and ignored for the suite it exists to fix.
	// A caller that already injected its own wait (Capture does) reports
	// explicit-wait here and is left untouched.
	settle := readiness.Settle(ctx, s.readinessResolver, req.FlowDefinition)
	if s.log != nil {
		entry := s.log.WithFields(logrus.Fields{
			"execution_id":       executionID,
			"readiness_strategy": settle.Strategy,
		})
		if settle.Strategy == readiness.StrategyDeclaredSurface {
			entry.WithFields(logrus.Fields{
				"profile_version":   settle.ProfileVersion,
				"route":             settle.Route,
				"required_surfaces": settle.RequiredSurfaceIDs,
			}).Info("Adhoc execution settles on declared readiness surfaces")
		} else if settle.FallbackReason != "" {
			// Info, not Debug: a silent fallback is indistinguishable from a
			// fast pass, which is the failure mode this whole contract exists
			// to remove. Say which rung was used and why.
			entry.WithField("fallback_reason", settle.FallbackReason).
				Info("Adhoc execution uses generic navigation readiness")
		}
	}
	wf.FlowDefinition = req.FlowDefinition

	// Saved and ad-hoc executions resolve persisted state and browser-profile
	// precedence through one owner so authenticated sessions behave identically.
	sessionProfile, err := s.resolveExecutionSessionProfile(ctx, req.FlowDefinition, sessionProfileID, saveSessionProfileID, restoreTabs, execBrowserProfile)
	if err != nil {
		return nil, fmt.Errorf("resolve execution session profile: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	releaseAdmission, releaseSlot, err := s.admitExecution(executionID, lease)
	if err != nil {
		return nil, err
	}
	defer releaseAdmission()
	slotTransferred := false
	defer func() {
		if !slotTransferred {
			releaseSlot()
		}
	}()
	execIndex := &database.ExecutionIndex{
		AdhocProjectID: adhocProjectID,
		ID:             executionID,
		WorkflowID:     workflowID,
		Status:         database.ExecutionStatusPending,
		TriggerType:    trigger,
		StartedAt:      now,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.createExecution(ctx, execIndex, &basexecution.Execution{
		WorkflowVersion: wf.Version,
		TriggerType:     kind,
		TriggerMetadata: source,
		Parameters:      admissionParameters(parameters, opts),
	}); err != nil {
		return nil, fmt.Errorf("create execution: %w", err)
	}

	// Use the standard async runner so status polling, stop requests, and result indexing work.
	completion := s.startExecutionRunnerWithOptions(ctx, wf, executionID, store, params, env, artifactCfg, sessionProfile.browserProfile, sessionProfile.storageState, sessionProfile.sessionProfileVersion, opts, projectRoot, startURL, saveSessionProfileID, restoreTabs, sessionProfile.openTabs, navigationWaitUntil, continueOnError, releaseSlot)
	slotTransferred = true
	releaseAdmission()

	if req.WaitForCompletion {
		latest, err := s.waitForExecutionCompletion(ctx, executionID, completion)
		if err != nil {
			return nil, err
		}
		resp := &basexecution.ExecuteAdhocResponse{
			ExecutionId: latest.ID.String(),
			Status:      enums.StringToExecutionStatus(latest.Status),
			CompletedAt: autocontracts.TimePtrToTimestamp(latest.CompletedAt),
		}
		if strings.TrimSpace(latest.ErrorMessage) != "" {
			msg := latest.ErrorMessage
			resp.Error = &msg
		}
		return resp, nil
	}

	// Async return — caller polls the execution ID separately.
	return &basexecution.ExecuteAdhocResponse{
		ExecutionId: executionID.String(),
		Status:      basbase.ExecutionStatus_EXECUTION_STATUS_RUNNING,
		Message:     "Execution started (adhoc). Poll executions API for status.",
	}, nil
}

// Recovery of ordinary jobs still needs its original private parameters.
// An ephemeral caller opts out of recovery before the first database write.
func admissionParameters(p *basexecution.ExecutionParameters, opts *ExecuteOptions) *basexecution.ExecutionParameters {
	if opts != nil && opts.Request != nil {
		// This private operation can only be inspected, never resumed. Its
		// digest is sufficient for correlation without retaining its inputs.
		return nil
	}
	if p == nil || opts == nil || !opts.EphemeralInputs {
		return p
	}
	snapshot := proto.CloneOf(p)
	snapshot.InitialStore = nil
	snapshot.InitialParams = nil
	return snapshot
}
