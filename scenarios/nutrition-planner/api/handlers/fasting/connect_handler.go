package fasting

import (
	"context"
	"errors"
	"log"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/fasting"
	internal "nutrition-planner/internal/fasting"
	workspace "nutrition-planner/internal/workspace"
)

type connectHandler struct {
	repo   internal.Repository
	ws     workspace.Service
	logger *log.Logger
}

func NewConnectHandler(repo internal.Repository, ws workspace.Service, logger *log.Logger) *connectHandler {
	if logger == nil {
		logger = log.Default()
	}
	return &connectHandler{repo: repo, ws: ws, logger: logger}
}

func (h *connectHandler) scope(ctx context.Context, workspaceID string) error {
	if workspaceID == "" {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	if _, err := h.ws.Get(ctx, workspaceID, workspace.LocalOwnerSubject); err != nil {
		var missing workspace.ErrNotFound
		if errors.As(err, &missing) {
			return connect.NewError(connect.CodeNotFound, err)
		}
		var forbidden workspace.ErrForbidden
		if errors.As(err, &forbidden) {
			return connect.NewError(connect.CodePermissionDenied, err)
		}
		return connect.NewError(connect.CodeInternal, err)
	}
	return nil
}

func (h *connectHandler) ListSchedules(ctx context.Context, req *connect.Request[v1.ListSchedulesRequest]) (*connect.Response[v1.ListSchedulesResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	items, err := h.repo.List(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := &v1.ListSchedulesResponse{Schedules: make([]*v1.Schedule, 0, len(items))}
	for _, item := range items {
		out.Schedules = append(out.Schedules, toProto(item))
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) CreateSchedule(ctx context.Context, req *connect.Request[v1.CreateScheduleRequest]) (*connect.Response[v1.CreateScheduleResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	created, err := h.repo.Create(ctx, internal.Schedule{WorkspaceID: req.Msg.WorkspaceId, StartDate: req.Msg.StartDate, StartTime: req.Msg.StartTime, Timezone: req.Msg.Timezone, DurationMinutes: int(req.Msg.DurationMinutes), Weekdays: ints(req.Msg.Weekdays), EndDate: req.Msg.EndDate, Active: true, IdempotencyKey: req.Msg.IdempotencyKey})
	if err != nil {
		var conflict internal.ErrIdempotencyConflict
		if errors.As(err, &conflict) {
			return nil, connect.NewError(connect.CodeAborted, err)
		}
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(&v1.CreateScheduleResponse{Schedule: toProto(created)}), nil
}

func (h *connectHandler) UpdateSchedule(ctx context.Context, req *connect.Request[v1.UpdateScheduleRequest]) (*connect.Response[v1.UpdateScheduleResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	updated, err := h.repo.Update(ctx, internal.UpdateInput{WorkspaceID: req.Msg.WorkspaceId, ID: req.Msg.Id, ExpectedRevision: req.Msg.ExpectedRevision, StartDate: req.Msg.StartDate, StartTime: req.Msg.StartTime, Timezone: req.Msg.Timezone, DurationMinutes: int(req.Msg.DurationMinutes), Weekdays: ints(req.Msg.Weekdays), EndDate: req.Msg.EndDate, Active: req.Msg.Active})
	if err != nil {
		var conflict internal.ErrConflict
		var missing internal.ErrNotFound
		if errors.As(err, &conflict) {
			return nil, connect.NewError(connect.CodeAborted, err)
		}
		if errors.As(err, &missing) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(&v1.UpdateScheduleResponse{Schedule: toProto(updated)}), nil
}

func (h *connectHandler) ListOccurrences(ctx context.Context, req *connect.Request[v1.ListOccurrencesRequest]) (*connect.Response[v1.ListOccurrencesResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	schedules, err := h.repo.List(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	items, err := internal.Generate(schedules, req.Msg.FromDate, req.Msg.ToDate)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	out := &v1.ListOccurrencesResponse{Occurrences: make([]*v1.Occurrence, 0, len(items))}
	for _, item := range items {
		out.Occurrences = append(out.Occurrences, &v1.Occurrence{ScheduleId: item.ScheduleID, ScheduleRevision: item.ScheduleRevision, StartAt: item.StartAt.Format("2006-01-02T15:04:05-07:00"), EndAt: item.EndAt.Format("2006-01-02T15:04:05-07:00"), Timezone: item.Timezone})
	}
	return connect.NewResponse(out), nil
}

func toProto(item internal.Schedule) *v1.Schedule {
	return &v1.Schedule{Id: item.ID, Revision: item.Revision, StartDate: item.StartDate, StartTime: item.StartTime, Timezone: item.Timezone, DurationMinutes: int32(item.DurationMinutes), Weekdays: ints32(item.Weekdays), EndDate: item.EndDate, Active: item.Active}
}

func ints(values []int32) []int {
	out := make([]int, 0, len(values))
	for _, value := range values {
		out = append(out, int(value))
	}
	return out
}

func ints32(values []int) []int32 {
	out := make([]int32, 0, len(values))
	for _, value := range values {
		out = append(out, int32(value)) // #nosec G115 -- fast schedule duration and weekdays are validated before persistence.
	}
	return out
}
