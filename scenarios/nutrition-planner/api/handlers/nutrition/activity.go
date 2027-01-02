package nutrition

import (
	"context"
	"database/sql"
	"errors"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/nutrition"
	internal "nutrition-planner/internal/nutrition"
)

func (h *connectHandler) activityStore(ctx context.Context, ws string) (*internal.ActivityStore, error) {
	if err := h.scope(ctx, ws); err != nil {
		return nil, err
	}
	if h.coverage == nil || h.coverage.Activities == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("activity log unavailable"))
	}
	return h.coverage.Activities, nil
}

func activityError(err error) error {
	switch {
	case errors.Is(err, internal.ErrInvalidActivity):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, sql.ErrNoRows):
		return connect.NewError(connect.CodeNotFound, errors.New("activity not found"))
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}

func activityProto(a internal.Activity) *v1.Activity {
	return &v1.Activity{Id: a.ID, Date: a.Date, Description: a.Description, EnergyKcal: a.EnergyKcal}
}

func (h *connectHandler) ListActivities(ctx context.Context, req *connect.Request[v1.ListActivitiesRequest]) (*connect.Response[v1.ListActivitiesResponse], error) {
	m := req.Msg
	s, err := h.activityStore(ctx, m.WorkspaceId)
	if err != nil {
		return nil, err
	}
	items, err := s.List(ctx, m.WorkspaceId, m.Date)
	if err != nil {
		return nil, activityError(err)
	}
	out := &v1.ListActivitiesResponse{}
	for _, a := range items {
		out.Activities = append(out.Activities, activityProto(a))
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) RecordActivity(ctx context.Context, req *connect.Request[v1.RecordActivityRequest]) (*connect.Response[v1.RecordActivityResponse], error) {
	m := req.Msg
	s, err := h.activityStore(ctx, m.WorkspaceId)
	if err != nil {
		return nil, err
	}
	a, err := s.Record(ctx, m.WorkspaceId, internal.Activity{ID: m.Id, Date: m.Date, Description: m.Description, EnergyKcal: m.EnergyKcal})
	if err != nil {
		return nil, activityError(err)
	}
	return connect.NewResponse(&v1.RecordActivityResponse{Activity: activityProto(a)}), nil
}

func (h *connectHandler) DeleteActivity(ctx context.Context, req *connect.Request[v1.DeleteActivityRequest]) (*connect.Response[v1.DeleteActivityResponse], error) {
	m := req.Msg
	s, err := h.activityStore(ctx, m.WorkspaceId)
	if err != nil {
		return nil, err
	}
	a, err := s.Delete(ctx, m.WorkspaceId, m.Id)
	if err != nil {
		return nil, activityError(err)
	}
	return connect.NewResponse(&v1.DeleteActivityResponse{Activity: activityProto(a)}), nil
}
