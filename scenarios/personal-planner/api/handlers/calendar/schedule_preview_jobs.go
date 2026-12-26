package calendar

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"

	d "personal-planner/internal/calendar"
	"personal-planner/internal/workspaceaccess"
)

func (h *connectHandler) previewJobOwner(ctx context.Context) (string, error) {
	owner, err := workspaceaccess.OwnerKey(ctx)
	switch {
	case errors.Is(err, workspaceaccess.ErrPermissionDenied):
		return "", connect.NewError(connect.CodePermissionDenied, err)
	case err != nil:
		return "", connect.NewError(connect.CodeUnauthenticated, err)
	case h.deps.PreviewJobs == nil || database.IsTestMode(ctx):
		return "", connect.NewError(connect.CodeUnavailable, errors.New("background schedule previews are unavailable in this workspace"))
	default:
		return owner, nil
	}
}

func (h *connectHandler) StartSchedulePreview(ctx context.Context, req *connect.Request[v.StartSchedulePreviewRequest]) (*connect.Response[v.SchedulePreviewJobResponse], error) {
	owner, err := h.previewJobOwner(ctx)
	if err != nil {
		return nil, err
	}
	principal, _ := identity.PrincipalFromContext(ctx)
	msg := req.Msg
	job, err := h.deps.PreviewJobs.Start(ctx, owner, principal.OwnerSubject(), msg.RequestKey, d.SchedulePreviewInput{
		LocalDate: msg.LocalDate, StartMinutes: int(msg.StartMinutes), WorkItemIDs: msg.WorkItemIds, HorizonDays: int(msg.HorizonDays), WorkPolicies: schedulePoliciesFromProto(msg.WorkPolicies),
	})
	return previewJobResponse(job, err, false)
}

func (h *connectHandler) GetSchedulePreviewJob(ctx context.Context, req *connect.Request[v.GetSchedulePreviewJobRequest]) (*connect.Response[v.SchedulePreviewJobResponse], error) {
	owner, err := h.previewJobOwner(ctx)
	if err != nil {
		return nil, err
	}
	job, err := h.deps.PreviewJobs.Get(ctx, owner, req.Msg.JobId)
	return previewJobResponse(job, err, req.Msg.JobId == "")
}

func (h *connectHandler) CancelSchedulePreviewJob(ctx context.Context, req *connect.Request[v.CancelSchedulePreviewJobRequest]) (*connect.Response[v.SchedulePreviewJobResponse], error) {
	owner, err := h.previewJobOwner(ctx)
	if err != nil {
		return nil, err
	}
	job, err := h.deps.PreviewJobs.Cancel(ctx, owner, req.Msg.JobId)
	return previewJobResponse(job, err, false)
}

func previewJobResponse(job d.SchedulePreviewJob, err error, latest bool) (*connect.Response[v.SchedulePreviewJobResponse], error) {
	switch {
	case errors.Is(err, d.ErrSchedulePreviewJobMissing):
		if latest {
			return connect.NewResponse(&v.SchedulePreviewJobResponse{}), nil
		}
		return nil, connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, d.ErrSchedulePreviewJobsBusy):
		return nil, connect.NewError(connect.CodeResourceExhausted, err)
	case err != nil:
		var invalid d.ErrInvalidAllocation
		var stored d.ErrInvalidCalendarData
		var conflict d.ErrScheduleCommandConflict
		var applied d.ErrProposalAlreadyApplied
		if errors.As(err, &invalid) || errors.As(err, &stored) || errors.As(err, &conflict) || errors.As(err, &applied) {
			return nil, d.ToConnectError(err)
		}
		return nil, connect.NewError(connect.CodeInternal, errors.New("schedule preview status is temporarily unavailable"))
	}
	var projection wireProjection
	out := &v.SchedulePreviewJob{
		Id: job.ID, State: job.State, Completed: projection.number(job.Completed, "job.completed"), Total: projection.number(len(job.Input.WorkItemIDs), "job.total"), Failure: job.Failure,
		Input: &v.PreviewScheduleRequest{
			LocalDate: job.Input.LocalDate, StartMinutes: projection.number(job.Input.StartMinutes, "job.start_minutes"),
			WorkItemIds: job.Input.WorkItemIDs, HorizonDays: projection.number(job.Input.HorizonDays, "job.horizon_days"),
		},
	}
	for _, policy := range job.Input.WorkPolicies {
		out.Input.WorkPolicies = append(out.Input.WorkPolicies, &v.ScheduleWorkPolicy{
			WorkItemId: policy.WorkItemID, MinimumChunkMinutes: projection.number(policy.MinimumChunkMinutes, "job.policy.minimum_chunk_minutes"), SetupMinutes: projection.number(policy.SetupMinutes, "job.policy.setup_minutes"),
		})
	}
	if job.Proposal != nil {
		out.Proposal = projection.scheduleProposal(*job.Proposal)
	}
	return wireResponse(&projection, &v.SchedulePreviewJobResponse{Job: out})
}
