package planning

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"nutrition-planner/internal/workspace"
)

func (h *connectHandler) PreviewShoppingPurchaseCorrection(ctx context.Context, req *connect.Request[v1.PreviewShoppingPurchaseCorrectionRequest]) (*connect.Response[v1.PreviewShoppingPurchaseCorrectionResponse], error) {
	m := req.Msg
	if err := h.validatePurchaseRecovery(ctx, m.WorkspaceId, m.ReviewId); err != nil {
		return nil, err
	}
	lines, err := parsePurchaseActuals(m.Lines)
	if err != nil {
		return nil, err
	}
	preview, err := h.shopping.PreviewPurchaseCorrection(ctx, m.WorkspaceId, m.ReviewId, lines)
	if err != nil {
		return nil, shoppingPurchaseError(err)
	}
	response := &v1.PreviewShoppingPurchaseCorrectionResponse{Revision: preview.Revision}
	for _, impact := range preview.Impacts {
		response.StockImpacts = append(response.StockImpacts, &v1.ShoppingPurchaseStockImpact{
			ItemId: impact.ItemID, Label: impact.Label, Unit: impact.Unit, StockBefore: impact.StockBefore,
			StockAfter: impact.StockAfter, RecordedUse: impact.RecordedUse, Shortfall: impact.Shortfall,
		})
	}
	return connect.NewResponse(response), nil
}

func (h *connectHandler) RecoverShoppingPurchase(ctx context.Context, req *connect.Request[v1.RecoverShoppingPurchaseRequest]) (*connect.Response[v1.RecoverShoppingPurchaseResponse], error) {
	m := req.Msg
	if err := h.validatePurchaseRecovery(ctx, m.WorkspaceId, m.ReviewId); err != nil {
		return nil, err
	}
	lines, err := parsePurchaseActuals(m.Lines)
	if err != nil {
		return nil, err
	}
	if err := h.shopping.RecoverPurchase(ctx, m.WorkspaceId, m.ReviewId, m.ReplacementReviewId, lines, m.ExpectedPreviewRevision); err != nil {
		return nil, shoppingPurchaseError(err)
	}
	return connect.NewResponse(&v1.RecoverShoppingPurchaseResponse{Recovered: true}), nil
}

func (h *connectHandler) validatePurchaseRecovery(ctx context.Context, workspaceID, reviewID string) error {
	if workspaceID == "" || reviewID == "" {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id and review_id are required"))
	}
	if _, err := h.workspaces.Get(ctx, workspaceID, workspace.LocalOwnerSubject); err != nil {
		return planningWorkspaceError(err)
	}
	if h.shopping == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("shopping storage is unavailable"))
	}
	return nil
}
