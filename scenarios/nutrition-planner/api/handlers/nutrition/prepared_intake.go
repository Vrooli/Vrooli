package nutrition

import (
	"context"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect"
	inventoryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/inventory"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/nutrition"
	"nutrition-planner/internal/inventory"
	internal "nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/planning"
)

func (h *connectHandler) RecordPreparedIntake(ctx context.Context, req *connect.Request[v1.RecordPreparedIntakeRequest]) (*connect.Response[v1.PreparedIntakeResponse], error) {
	m := req.Msg
	if err := h.scope(ctx, m.WorkspaceId); err != nil {
		return nil, err
	}
	if h.coverage == nil || !h.coverage.PreparedIntakes.Available() {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("prepared intake storage is unavailable"))
	}
	quantity, err := parseMealQuantity(m.Quantity, false)
	if err != nil || strings.TrimSpace(m.SlotName) == "" {
		return nil, preparedIntakeError(inventory.ErrPreparedIntakeInvalid)
	}
	input := inventory.PreparedIntakeInput{
		OperationID: m.OperationId, PlanRevision: m.ExpectedPlanRevision, BatchID: m.BatchId, Quantity: quantity,
		Meal:   (planning.Occurrence{Date: m.Date, SlotName: m.SlotName}).Key(),
		Recipe: planning.RecipeVersion{ID: m.RecipeId, Revision: m.RecipeRevision},
	}
	receipt, err := h.coverage.RecordPreparedIntake(ctx, m.WorkspaceId, input)
	if err != nil {
		return nil, preparedIntakeError(err)
	}
	return connect.NewResponse(&v1.PreparedIntakeResponse{Receipt: preparedIntakeToProto(receipt)}), nil
}

func (h *connectHandler) UndoPreparedIntake(ctx context.Context, req *connect.Request[v1.UndoPreparedIntakeRequest]) (*connect.Response[v1.PreparedIntakeResponse], error) {
	m := req.Msg
	if err := h.scope(ctx, m.WorkspaceId); err != nil {
		return nil, err
	}
	if h.coverage == nil || !h.coverage.PreparedIntakes.Available() {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("prepared intake storage is unavailable"))
	}
	receipt, err := h.coverage.PreparedIntakes.Undo(ctx, m.WorkspaceId, m.OperationId, m.IntakeId)
	if err != nil {
		return nil, preparedIntakeError(err)
	}
	return connect.NewResponse(&v1.PreparedIntakeResponse{Receipt: preparedIntakeToProto(receipt)}), nil
}

func preparedIntakeToProto(event inventory.Event) *v1.PreparedIntakeReceipt {
	m := event.Intake
	receipt := &v1.PreparedIntakeReceipt{
		Id: inventory.PreparedOperationID(event.ID), BatchId: event.BatchID, Date: m.Date, SlotName: m.SlotName,
		RecipeId: event.RecipeID, RecipeRevision: m.RecipeRevision, Quantity: event.Amount.String(),
		CorrectionOf: inventory.PreparedOperationID(m.CorrectionOf), RecordedAt: event.CreatedAt.Format(time.RFC3339Nano),
	}
	if summary := m.Cost; summary != nil {
		receipt.PreparationCost = &inventoryv1.PreparationCost{KnownAmount: summary.KnownAmount, PricedIngredients: summary.Priced,
			TotalIngredients: summary.Total, MixedCurrencies: summary.Mixed}
	}
	return receipt
}

func preparedIntakeError(err error) error {
	switch {
	case errors.Is(err, inventory.ErrPreparedIntakeInvalid):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, inventory.ErrPreparedIntakeNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, inventory.ErrPreparedIntakeConflict):
		return connect.NewError(connect.CodeAlreadyExists, err)
	case errors.Is(err, inventory.ErrPreparedIntakeStale):
		return connect.NewError(connect.CodeAborted, err)
	case errors.Is(err, inventory.ErrPreparedIntakeUnavailable),
		errors.Is(err, inventory.ErrPreparedIntakeReversed),
		errors.Is(err, internal.ErrGenericIntakeOwnsMeal):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}
