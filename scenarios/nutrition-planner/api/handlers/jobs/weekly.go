package jobs

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/jobs"
	"nutrition-planner/internal/jobs"
)

func (h *connectHandler) GetWeeklyDraftStatus(ctx context.Context, req *connect.Request[v1.GetWeeklyDraftStatusRequest]) (*connect.Response[v1.GetWeeklyDraftStatusResponse], error) {
	if err := h.authorizeWeekly(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	return h.weeklyStatus(ctx, req.Msg.WorkspaceId)
}

func (h *connectHandler) UpdateWeeklyDraftSchedule(ctx context.Context, req *connect.Request[v1.UpdateWeeklyDraftScheduleRequest]) (*connect.Response[v1.GetWeeklyDraftStatusResponse], error) {
	if err := h.authorizeWeekly(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	in := req.Msg.Schedule
	if in == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("schedule is required"))
	}
	cfg := jobs.WeeklySchedule{WorkspaceID: req.Msg.WorkspaceId, Enabled: in.Enabled, Weekday: time.Weekday(in.Weekday), LocalTime: in.LocalTime, Timezone: in.Timezone}
	if err := jobs.ValidateWeeklySchedule(cfg); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := h.weekly.SaveSchedule(ctx, cfg, h.clock.Now()); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return h.weeklyStatus(ctx, req.Msg.WorkspaceId)
}

func (h *connectHandler) DismissWeeklyDraft(ctx context.Context, req *connect.Request[v1.DismissWeeklyDraftRequest]) (*connect.Response[v1.GetWeeklyDraftStatusResponse], error) {
	if err := h.authorizeWeekly(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	if _, err := time.Parse(time.DateOnly, req.Msg.Period); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("period must be a local calendar date"))
	}
	if err := h.weekly.Dismiss(ctx, req.Msg.WorkspaceId, req.Msg.Period); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return h.weeklyStatus(ctx, req.Msg.WorkspaceId)
}

func (h *connectHandler) authorizeWeekly(ctx context.Context, workspaceID string) error {
	if _, err := h.authorize(ctx, workspaceID); err != nil {
		return err
	}
	if h.weekly == nil {
		return connect.NewError(connect.CodeUnavailable, errors.New("weekly draft scheduler unavailable"))
	}
	return nil
}

func (h *connectHandler) weeklyStatus(ctx context.Context, workspaceID string) (*connect.Response[v1.GetWeeklyDraftStatusResponse], error) {
	cfg, err := h.weekly.GetSchedule(ctx, workspaceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	draft, err := h.weekly.LatestDraft(ctx, workspaceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if cfg.Weekday < time.Sunday || cfg.Weekday > time.Saturday {
		return nil, connect.NewError(connect.CodeInternal, errors.New("stored weekly schedule has an invalid weekday"))
	}
	msg := &v1.GetWeeklyDraftStatusResponse{Schedule: &v1.WeeklyDraftSchedule{Enabled: cfg.Enabled, Weekday: int32(cfg.Weekday), // #nosec G115 -- ValidateWeeklySchedule restricts weekdays to 0..6.
		LocalTime: cfg.LocalTime, Timezone: cfg.Timezone}}
	if draft != nil {
		msg.LatestDraft = &v1.WeeklyDraftProposal{Period: draft.Period, FromDate: draft.FromDate, ToDate: draft.ToDate, BaseRevision: draft.BaseRevision, DraftJson: draft.DraftJSON}
	}
	return connect.NewResponse(msg), nil
}
