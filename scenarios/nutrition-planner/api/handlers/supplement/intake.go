package supplement

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/supplement"
	"nutrition-planner/internal/decimalx"
	internal "nutrition-planner/internal/supplement"
)

func (h *connectHandler) ListIntakes(ctx context.Context, req *connect.Request[v1.ListIntakesRequest]) (*connect.Response[v1.ListIntakesResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	if h.intakes == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("supplement intake storage is unavailable"))
	}
	items, err := h.intakes.List(ctx, req.Msg.WorkspaceId, "", "")
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := &v1.ListIntakesResponse{}
	for _, item := range items {
		out.Intakes = append(out.Intakes, intakeToProto(item))
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) RecordIntake(ctx context.Context, req *connect.Request[v1.RecordIntakeRequest]) (*connect.Response[v1.RecordIntakeResponse], error) {
	m := req.Msg
	if err := h.scope(ctx, m.WorkspaceId); err != nil {
		return nil, err
	}
	if h.recordIntake == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("supplement intake storage is unavailable"))
	}
	quantity, err := decimalx.Parse(m.Quantity)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("quantity: invalid decimal"))
	}
	item := internal.Intake{ID: m.Id, WorkspaceID: m.WorkspaceId, Date: m.Date, ProductRevisionID: m.ProductRevisionId,
		Quantity: quantity, Unit: m.Unit, ScheduleID: m.ScheduleId, ScheduleRevision: m.ScheduleRevision,
		ScheduledLocalTime: m.ScheduledLocalTime, CorrectionOf: m.CorrectionOf}
	saved, err := h.recordIntake(ctx, item)
	var invalid internal.ErrInvalid
	switch {
	case errors.As(err, &invalid):
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, internal.ErrIntakeConflict):
		return nil, connect.NewError(connect.CodeAborted, err)
	case err != nil:
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.RecordIntakeResponse{Intake: intakeToProto(saved)}), nil
}

func intakeToProto(item internal.Intake) *v1.Intake {
	return &v1.Intake{Id: item.ID, Date: item.Date, ProductRevisionId: item.ProductRevisionID,
		Quantity: item.Quantity.String(), Unit: item.Unit, ScheduleId: item.ScheduleID, ScheduleRevision: item.ScheduleRevision,
		ScheduledLocalTime: item.ScheduledLocalTime, CorrectionOf: item.CorrectionOf, RecordedAt: item.RecordedAt.UTC().Format(time.RFC3339Nano)}
}
