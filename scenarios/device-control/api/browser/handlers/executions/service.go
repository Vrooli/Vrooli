package executions

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basevidence "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/evidence"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	contractvalues "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/executionkey"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/enums"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/protoconv"
	workflowservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
)

const defaultSeedScenario = "device-control"

// service implements apiconnect.ExecutionsServiceHandler.
type service struct {
	deps Deps
}

func (s *service) log() *logrus.Logger { return s.deps.Logger }

func parseExecutionID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return uuid.Nil, errInvalidExecutionID
	}
	return id, nil
}

// ---------------------------------------------------------------------------
// ListExecutions
// ---------------------------------------------------------------------------

func (s *service) ListExecutions(
	ctx context.Context,
	req *connect.Request[basapi.ListExecutionsRequest],
) (*connect.Response[basapi.ListExecutionsResponse], error) {
	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.DefaultRequest)
	defer cancel()

	var workflowID *uuid.UUID
	if raw := strings.TrimSpace(req.Msg.GetWorkflowId()); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid workflow_id"))
		}
		workflowID = &id
	}
	var projectID *uuid.UUID
	if raw := strings.TrimSpace(req.Msg.GetProjectId()); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid project_id"))
		}
		projectID = &id
	}

	projectID, scopeErr := s.authorizeList(ctx, projectID, workflowID)
	if scopeErr != nil {
		return nil, scopeErr
	}

	limit := 50
	if req.Msg.Limit != nil {
		limit = int(req.Msg.GetLimit())
	}
	offset := int(req.Msg.GetOffset())
	if limit < 1 || limit > 100 || offset < 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("limit must be 1–100 and offset must be nonnegative"))
	}
	status := ""
	if req.Msg.Status != nil {
		status = enums.ExecutionStatusToString(req.Msg.GetStatus())
		if status == "unknown" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid execution status"))
		}
	}
	executions, total, err := s.deps.Executor.ListExecutions(ctx, database.ExecutionQuery{
		WorkflowID: workflowID, ProjectID: projectID, Status: status, Limit: limit, Offset: offset,
	})
	if err != nil {
		s.log().WithError(err).Error("list executions failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	out := &basapi.ListExecutionsResponse{
		Executions: make([]*basexecution.Execution, 0, len(executions)),
	}
	for idx := range executions {
		execIdx := executions[idx]
		if execIdx == nil {
			continue
		}
		pbExec, err := s.executionDetails(ctx, execIdx)
		if err != nil {
			return nil, err
		}
		out.Executions = append(out.Executions, pbExec)
	}
	out.Total = int32(total)
	out.HasMore = offset+len(out.Executions) < total
	return connect.NewResponse(out), nil
}

// ---------------------------------------------------------------------------
// GetExecution
// ---------------------------------------------------------------------------

func (s *service) GetExecution(
	ctx context.Context,
	req *connect.Request[basapi.GetExecutionRequest],
) (*connect.Response[basapi.GetExecutionResponse], error) {
	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.DefaultRequest)
	defer cancel()
	key, err := executionkey.Parse(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	if key == nil {
		id, err = parseExecutionID(req.Msg.GetExecutionId())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	} else {
		if req.Msg.GetExecutionId() != "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("supply either execution ID or idempotency key"))
		}
		if s.deps.Requests == nil {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("workflow execution request index unavailable"))
		}
		binding, err := s.deps.Requests.LookupExecutionRequest(ctx, *key)
		if errors.Is(err, database.ErrNotFound) {
			// Signal support for the key without promising non-delivery.
			missing := connect.NewError(connect.CodeNotFound, errExecutionNotFound)
			missing.Meta().Set("X-Vrooli-Browser-Effect", "unverified")
			return nil, missing
		}
		if err != nil || binding.Status == "" {
			return nil, connect.NewError(connect.CodeUnavailable, database.ErrReconciliationRequired)
		}
		id = binding.ExecutionID
	}

	execIdx, err := s.deps.Executor.GetExecution(ctx, id)
	if key != nil && (err != nil || execIdx == nil || execIdx.ID != id) {
		return nil, connect.NewError(connect.CodeUnavailable, database.ErrReconciliationRequired)
	}
	if err != nil {
		if errors.Is(err, database.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, errExecutionNotFound)
		}
		s.log().WithError(err).WithField("execution_id", id).Error("get execution failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if execIdx == nil || execIdx.ID != id {
		return nil, connect.NewError(connect.CodeNotFound, errExecutionNotFound)
	}
	if err := s.authorizeExecution(ctx, id, execIdx, false); err != nil {
		return nil, err
	}
	pbExec, err := s.executionDetails(ctx, execIdx)
	if err != nil {
		return nil, err
	}
	response := connect.NewResponse(&basapi.GetExecutionResponse{Execution: pbExec})
	if key != nil {
		// Even a completed browser workflow cannot attest to a downstream effect.
		response.Header().Set("X-Vrooli-Browser-Effect", "unverified")
	}
	return response, nil
}

// Keep private receipt contents and filesystem diagnostics off every public
// read, even when the owner cannot decode an older record.
func (s *service) executionDetails(ctx context.Context, row *database.ExecutionIndex) (*basexecution.Execution, error) {
	record, err := s.deps.Executor.HydrateExecutionProto(ctx, row)
	switch {
	case errors.Is(err, context.Canceled):
		return nil, connect.NewError(connect.CodeCanceled, context.Canceled)
	case errors.Is(err, context.DeadlineExceeded):
		return nil, connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded)
	case err != nil || record.GetExecutionId() != row.ID.String():
		s.log().WithField("execution_id", row.ID).Error("execution details unavailable")
		return nil, connect.NewError(connect.CodeInternal, errors.New("execution details unavailable"))
	}
	return record, nil
}

// WaitForExecution returns the durable terminal receipt after one bounded join
// of the local execution owner. Request cancellation ends observation only;
// stopping the exact execution remains a separate lifecycle operation.
func (s *service) WaitForExecution(
	ctx context.Context,
	req *connect.Request[basapi.WaitForExecutionRequest],
) (*connect.Response[basapi.GetExecutionResponse], error) {
	id, err := parseExecutionID(req.Msg.GetExecutionId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	waitMS := req.Msg.GetTimeoutMs()
	if waitMS < 1 || waitMS > 75000 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("timeout_ms must be between 1 and 75000"))
	}
	if err := s.authorizeExecution(ctx, id, nil, false); err != nil {
		return nil, err
	}
	waitCtx, cancel := context.WithTimeout(ctx, time.Duration(waitMS)*time.Millisecond)
	defer cancel()
	execIndex, err := s.deps.Executor.WaitForExecution(waitCtx, id)
	if err != nil {
		code := connect.CodeInternal
		if errors.Is(err, context.DeadlineExceeded) {
			code = connect.CodeDeadlineExceeded
		} else if errors.Is(err, context.Canceled) {
			code = connect.CodeCanceled
		} else if errors.Is(err, database.ErrNotFound) {
			code = connect.CodeNotFound
		}
		return nil, connect.NewError(code, err)
	}
	if execIndex == nil || execIndex.ID != id || execIndex.CompletedAt == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("execution owner returned no matching terminal receipt"))
	}
	pbExec, err := s.executionDetails(ctx, execIndex)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&basapi.GetExecutionResponse{Execution: pbExec}), nil
}

// ---------------------------------------------------------------------------
// GetExecutionTimeline
// ---------------------------------------------------------------------------

func (s *service) GetExecutionTimeline(
	ctx context.Context,
	req *connect.Request[basapi.GetExecutionTimelineRequest],
) (*connect.Response[bastimeline.ExecutionTimeline], error) {
	id, err := parseExecutionID(req.Msg.GetExecutionId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.ExtendedRequest)
	defer cancel()

	if err := s.authorizeExecution(ctx, id, nil, false); err != nil {
		return nil, err
	}
	// TimelineEntry is the canonical persisted and transport contract. Keep the
	// protobuf timeline intact from storage through the API response.
	pbTimeline, err := s.deps.Executor.GetExecutionTimelineProto(ctx, id)
	if err != nil {
		s.log().WithError(err).WithField("execution_id", id).Error("get execution timeline failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if pbTimeline == nil {
		err := errors.New("execution timeline is nil")
		s.log().WithError(err).WithField("execution_id", id).Error("get execution timeline failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(pbTimeline), nil
}

// GetExecutionReplayPackage returns the renderer-neutral evidence package for
// API and CLI inspection. Artifact bytes remain behind the storage boundary.
func (s *service) GetExecutionReplayPackage(ctx context.Context, req *connect.Request[basapi.GetExecutionArtifactsRequest]) (*connect.Response[basevidence.ReplayPackage], error) {
	id, err := parseExecutionID(req.Msg.GetExecutionId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	pack, err := s.deps.Executor.GetExecutionReplayPackage(ctx, id)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		s.log().WithError(err).WithField("execution_id", id).Error("get execution replay package failed")
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(pack), nil
}

// ---------------------------------------------------------------------------
// StopExecution
// ---------------------------------------------------------------------------

func (s *service) StopExecution(
	ctx context.Context,
	req *connect.Request[basapi.StopExecutionRequest],
) (*connect.Response[basapi.StopExecutionResponse], error) {
	id, err := parseExecutionID(req.Msg.GetExecutionId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.DefaultRequest)
	defer cancel()

	if err := s.authorizeExecution(ctx, id, nil, true); err != nil {
		return nil, err
	}
	if err := s.deps.Executor.StopExecution(ctx, id); err != nil {
		s.log().WithError(err).WithField("execution_id", id).Error("stop execution failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&basapi.StopExecutionResponse{Status: "stopped"}), nil
}

// ---------------------------------------------------------------------------
// ResumeExecution
// ---------------------------------------------------------------------------

func (s *service) ResumeExecution(
	ctx context.Context,
	req *connect.Request[basapi.ResumeExecutionRequest],
) (*connect.Response[basapi.ResumeExecutionResponse], error) {
	id, err := parseExecutionID(req.Msg.GetExecutionId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.ExtendedRequest)
	defer cancel()

	params := jsonObjectToMap(req.Msg.GetParameters())
	if resumeURL := strings.TrimSpace(req.Msg.GetResumeUrl()); resumeURL != "" {
		if params == nil {
			params = map[string]any{}
		}
		params["resume_url"] = resumeURL
	}

	newExec, err := s.deps.Executor.ResumeExecution(ctx, id, params)
	if err != nil {
		// Match the owner's error identity. A wrapped diagnostic can contain
		// private checkpoint data or a filesystem path.
		for _, reason := range [...]struct {
			cause error
			code  connect.Code
		}{
			{context.Canceled, connect.CodeCanceled},
			{context.DeadlineExceeded, connect.CodeDeadlineExceeded},
			{workflowservice.ErrExecutionNotFound, connect.CodeNotFound},
			{workflowservice.ErrWorkflowNotFound, connect.CodeNotFound},
			{database.ErrNotFound, connect.CodeNotFound},
			{workflowservice.ErrWorkflowExecutionCapacity, connect.CodeResourceExhausted},
			{workflowservice.ErrWorkflowServiceShuttingDown, connect.CodeUnavailable},
			{database.ErrResumeAlreadyActive, connect.CodeFailedPrecondition},
			{workflowservice.ErrExecutionPending, connect.CodeFailedPrecondition},
			{workflowservice.ErrExecutionStillRunning, connect.CodeFailedPrecondition},
			{workflowservice.ErrNoCheckpointAvailable, connect.CodeFailedPrecondition},
			{workflowservice.ErrWorkflowChanged, connect.CodeFailedPrecondition},
			{workflowservice.ErrWorkflowVersionConflict, connect.CodeFailedPrecondition},
			{workflowservice.ErrResumeNeedsPrivateInputs, connect.CodeFailedPrecondition},
			{workflowservice.ErrResumeUncertainOutcome, connect.CodeFailedPrecondition},
			{workflowservice.ErrExecutionNotResumable, connect.CodeFailedPrecondition},
		} {
			if errors.Is(err, reason.cause) {
				return nil, connect.NewError(reason.code, reason.cause)
			}
		}
		s.log().WithField("execution_id", id).Error("resume execution failed")
		return nil, connect.NewError(connect.CodeInternal, errors.New("resume execution failed"))
	}
	pbExec, err := protoconv.ExecutionToProto(newExec)
	if err != nil || pbExec.GetResumedFrom() != id.String() || newExec.ID == id {
		return nil, connect.NewError(connect.CodeInternal, errors.New("missing matching resume receipt"))
	}
	return connect.NewResponse(&basapi.ResumeExecutionResponse{Execution: pbExec}), nil
}

func jsonObjectToMap(o *commonv1.JsonObject) map[string]any {
	if o == nil {
		return nil
	}
	return contractvalues.JsonValueMapToAny(o.GetFields())
}

// ---------------------------------------------------------------------------
// Screenshots / artifact listings
// ---------------------------------------------------------------------------

func (s *service) GetExecutionScreenshots(
	ctx context.Context,
	req *connect.Request[basapi.GetExecutionScreenshotsRequest],
) (*connect.Response[basexecution.GetScreenshotsResponse], error) {
	id, err := parseExecutionID(req.Msg.GetExecutionId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.DefaultRequest)
	defer cancel()
	if err := s.authorizeExecution(ctx, id, nil, false); err != nil {
		return nil, err
	}

	shots, err := s.deps.Executor.GetExecutionScreenshots(ctx, id)
	if err != nil {
		s.log().WithError(err).WithField("execution_id", id).Error("get execution screenshots failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&basexecution.GetScreenshotsResponse{
		ExecutionId: id.String(),
		Screenshots: shots,
		Total:       int32(len(shots)),
	}), nil
}

func (s *service) GetExecutionRecordedVideos(
	ctx context.Context,
	req *connect.Request[basapi.GetExecutionArtifactsRequest],
) (*connect.Response[basapi.GetExecutionVideosResponse], error) {
	id, err := parseExecutionID(req.Msg.GetExecutionId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.DefaultRequest)
	defer cancel()

	videos, err := s.deps.Executor.GetExecutionVideoArtifacts(ctx, id)
	if err != nil {
		if errors.Is(err, database.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, errExecutionNotFound)
		}
		s.log().WithError(err).WithField("execution_id", id).Error("get recorded videos failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := &basapi.GetExecutionVideosResponse{
		ExecutionId: id.String(),
		Videos:      make([]*basapi.ExecutionFileArtifact, 0, len(videos)),
	}
	for _, v := range videos {
		out.Videos = append(out.Videos, videoArtifactToProto(v))
	}
	return connect.NewResponse(out), nil
}

func (s *service) GetExecutionRecordedTraces(
	ctx context.Context,
	req *connect.Request[basapi.GetExecutionArtifactsRequest],
) (*connect.Response[basapi.GetExecutionTracesResponse], error) {
	id, err := parseExecutionID(req.Msg.GetExecutionId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.DefaultRequest)
	defer cancel()

	files, err := s.deps.Executor.GetExecutionTraceArtifacts(ctx, id)
	if err != nil {
		s.log().WithError(err).WithField("execution_id", id).Error("get recorded traces failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := &basapi.GetExecutionTracesResponse{
		ExecutionId: id.String(),
		Traces:      make([]*basapi.ExecutionFileArtifact, 0, len(files)),
	}
	for _, f := range files {
		out.Traces = append(out.Traces, fileArtifactToProto(f))
	}
	return connect.NewResponse(out), nil
}

func (s *service) GetExecutionRecordedHar(
	ctx context.Context,
	req *connect.Request[basapi.GetExecutionArtifactsRequest],
) (*connect.Response[basapi.GetExecutionHarResponse], error) {
	id, err := parseExecutionID(req.Msg.GetExecutionId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	ctx, cancel := context.WithTimeout(ctx, config.Load().Timeouts.DefaultRequest)
	defer cancel()

	files, err := s.deps.Executor.GetExecutionHarArtifacts(ctx, id)
	if err != nil {
		s.log().WithError(err).WithField("execution_id", id).Error("get recorded har failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := &basapi.GetExecutionHarResponse{
		ExecutionId: id.String(),
		HarFiles:    make([]*basapi.ExecutionFileArtifact, 0, len(files)),
	}
	for _, f := range files {
		out.HarFiles = append(out.HarFiles, fileArtifactToProto(f))
	}
	return connect.NewResponse(out), nil
}

func fileArtifactToProto(f workflowservice.ExecutionFileArtifact) *basapi.ExecutionFileArtifact {
	out := &basapi.ExecutionFileArtifact{
		ArtifactId:  f.ArtifactID,
		StorageUrl:  f.StorageURL,
		ContentType: f.ContentType,
		Label:       f.Label,
	}
	if f.SizeBytes != nil {
		v := *f.SizeBytes
		out.SizeBytes = &v
	}
	if len(f.Payload) > 0 {
		out.Payload = contractvalues.ToJsonObject(f.Payload)
	}
	return out
}

func videoArtifactToProto(v workflowservice.ExecutionVideoArtifact) *basapi.ExecutionFileArtifact {
	return fileArtifactToProto(workflowservice.ExecutionFileArtifact(v))
}

// ---------------------------------------------------------------------------
// ScheduleExecutionSeedCleanup
// ---------------------------------------------------------------------------

func (s *service) ScheduleExecutionSeedCleanup(
	_ context.Context,
	req *connect.Request[basapi.ScheduleSeedCleanupRequest],
) (*connect.Response[basapi.ScheduleSeedCleanupResponse], error) {
	id, err := parseExecutionID(req.Msg.GetExecutionId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	token := strings.TrimSpace(req.Msg.GetCleanupToken())
	if token == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errMissingCleanupToken)
	}
	scenario := strings.TrimSpace(req.Msg.GetSeedScenario())
	if scenario == "" {
		scenario = defaultSeedScenario
	}
	if s.deps.SeedScheduler == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errSeedSchedulerMissing)
	}
	if err := s.deps.SeedScheduler.Schedule(id.String(), scenario, token); err != nil {
		s.log().WithError(err).WithField("execution_id", id).Error("schedule seed cleanup failed")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&basapi.ScheduleSeedCleanupResponse{Status: "scheduled"}), nil
}
