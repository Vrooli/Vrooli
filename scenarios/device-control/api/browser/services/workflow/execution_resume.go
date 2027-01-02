package workflow

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/apihttp"
	coredb "github.com/vrooli/api-core/database"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"google.golang.org/protobuf/proto"
)

// Resume validation errors
var (
	// ErrExecutionNotFound indicates the execution ID doesn't exist.
	ErrExecutionNotFound = errors.New("execution not found")

	// ErrExecutionNotResumable indicates the execution is in a state that cannot be resumed.
	ErrExecutionNotResumable = errors.New("execution is not resumable")

	// Distinguish an uncertain browser effect from missing private inputs.
	// Both are unsafe to replay, for different reasons.
	ErrResumeUncertainOutcome   = fmt.Errorf("%w: browser outcome is uncertain, verify the last action before retrying", ErrExecutionNotResumable)
	ErrResumeNeedsPrivateInputs = fmt.Errorf("%w: start a fresh run with the required browser headers or proxy", ErrExecutionNotResumable)

	// ErrExecutionStillRunning indicates the execution is still in progress.
	ErrExecutionStillRunning = errors.New("execution is still running")

	// ErrExecutionPending indicates the execution hasn't started yet.
	ErrExecutionPending = errors.New("execution has not started")

	// ErrNoCheckpointAvailable indicates no successful steps were completed.
	ErrNoCheckpointAvailable = errors.New("no checkpoint available - no steps completed successfully")

	// ErrWorkflowChanged indicates the workflow was modified after execution started.
	ErrWorkflowChanged = errors.New("workflow has been modified since execution - step indices may not match")

	// ErrWorkflowNotFound indicates the workflow no longer exists.
	ErrWorkflowNotFound = errors.New("workflow not found")
)

// ResumeExecution starts a new run from the same evidence that passed the
// identity, version and outcome checks. The original receipt stays on disk.
func (s *WorkflowService) ResumeExecution(ctx context.Context, executionID uuid.UUID, parameters map[string]any) (*database.ExecutionIndex, error) {
	if s == nil {
		return nil, errors.New("workflow service not configured")
	}
	execution, err := s.repo.GetExecution(ctx, executionID)
	if errors.Is(err, database.ErrNotFound) {
		return nil, ErrExecutionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get execution: %w", err)
	}
	if execution == nil || execution.ID != executionID {
		return nil, ErrExecutionNotFound
	}
	switch execution.Status {
	case database.ExecutionStatusRunning:
		return nil, ErrExecutionStillRunning
	case database.ExecutionStatusPending:
		return nil, ErrExecutionPending
	case database.ExecutionStatusFailed, database.ExecutionStatusCancelled:
	default:
		return nil, ErrExecutionNotResumable
	}
	cursor, err := s.committedCursor(ctx, execution)
	if err != nil {
		return nil, err
	}
	receipt, err := s.readExecutionSnapshot(ctx, execution)
	if errors.Is(err, database.ErrNotFound) {
		return nil, fmt.Errorf("%w: missing admission receipt", ErrExecutionNotResumable)
	}
	if err != nil {
		return nil, err
	}
	revision := receipt.GetWorkflowVersion()
	if revision <= 0 {
		return nil, fmt.Errorf("%w: admission metadata has no workflow revision", ErrExecutionNotResumable)
	}
	workflow, err := s.repo.GetWorkflow(ctx, execution.WorkflowID)
	if errors.Is(err, database.ErrNotFound) {
		return nil, ErrWorkflowNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get workflow: %w", err)
	}
	if workflow == nil || workflow.ID != execution.WorkflowID {
		return nil, ErrWorkflowNotFound
	}
	if workflow.Version != int(revision) {
		return nil, fmt.Errorf("%w: execution used version %d, current version is %d", ErrWorkflowChanged, revision, workflow.Version)
	}

	// readExecutionSnapshot returns a freshly decoded proto. Keep its typed
	// environment and browser settings, overlay only caller-provided values.
	admission := receipt.GetParameters()
	if admission == nil {
		admission = &basexecution.ExecutionParameters{}
	}
	profile := admission.GetBrowserProfile()
	if profile.GetProxy() != nil {
		return nil, ErrResumeNeedsPrivateInputs
	}
	if headers := profile.GetExtraHeaders(); len(headers) > 0 {
		lease := coredb.TestLeaseID(ctx)
		previous, hasLease := headers[apihttp.TestLeaseHeader]
		if len(headers) != 2 || !hasLease || headers[apihttp.TestModeHeader] != apihttp.TestModeValue ||
			lease == "" || !coredb.TestRouteMatches(ctx, lease) || (previous != "" && previous != lease) {
			return nil, ErrResumeNeedsPrivateInputs
		}
		headers[apihttp.TestLeaseHeader] = lease
	}
	// Both inputs contain raw JSON objects. A field named "boolValue"
	// or "string_value" is user data, never a wrapped protobuf scalar.
	saved, err := contracts.EncodeJsonValue(cursor.Store)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid checkpoint state: %w", ErrExecutionNotResumable, err)
	}
	admission.InitialStore = saved.GetObjectValue().GetFields()
	extra, err := contracts.EncodeJsonValue(parameters)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid resume parameters: %w", ErrExecutionNotResumable, err)
	}
	overrides := extra.GetObjectValue().GetFields()
	if raw, ok := parameters["resume_url"].(string); ok {
		delete(overrides, "resume_url")
		delete(admission.InitialParams, "resume_url")
		if url := strings.TrimSpace(raw); url != "" {
			admission.StartUrl = &url
		}
	}
	if admission.InitialParams == nil {
		admission.InitialParams = overrides
	} else {
		maps.Copy(admission.InitialParams, overrides)
	}
	response, err := s.ExecuteWorkflowAPIWithOptions(ctx, &basapi.ExecuteWorkflowRequest{
		WorkflowId:      execution.WorkflowID.String(),
		WorkflowVersion: proto.Int32(revision),
		Parameters:      admission,
	}, &ExecuteOptions{ResumeAfterStep: &cursor.LastStepIndex, ResumedFromID: &executionID})
	if errors.Is(err, database.ErrReconciliationRequired) {
		return nil, ErrResumeUncertainOutcome
	}
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(response.ExecutionId)
	if err != nil {
		return nil, fmt.Errorf("invalid resumed execution identity: %w", err)
	}
	return s.repo.GetExecution(ctx, id)
}
