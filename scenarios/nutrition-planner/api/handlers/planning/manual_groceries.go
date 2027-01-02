package planning

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"nutrition-planner/internal/shopping"
	"nutrition-planner/internal/workspace"
)

func (h *connectHandler) checkShoppingWorkspace(ctx context.Context, id string) error {
	if id == "" {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	if _, err := h.workspaces.Get(ctx, id, workspace.LocalOwnerSubject); err != nil {
		return planningWorkspaceError(err)
	}
	if h.shopping == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("shopping storage is unavailable"))
	}
	return nil
}

func (h *connectHandler) AddManualShoppingItem(ctx context.Context, req *connect.Request[v1.AddManualShoppingItemRequest]) (*connect.Response[v1.AddManualShoppingItemResponse], error) {
	m := req.Msg
	if err := h.checkShoppingWorkspace(ctx, m.WorkspaceId); err != nil {
		return nil, err
	}
	if err := h.shopping.AddManualItem(ctx, m.WorkspaceId, shopping.ManualItem{Key: m.LineKey, Label: m.Label, Amount: m.Amount, Unit: m.Unit, Aisle: m.Aisle}); err != nil {
		return nil, shoppingPurchaseError(err)
	}
	return connect.NewResponse(&v1.AddManualShoppingItemResponse{}), nil
}

func (h *connectHandler) SetManualShoppingItemRemoved(ctx context.Context, req *connect.Request[v1.SetManualShoppingItemRemovedRequest]) (*connect.Response[v1.SetManualShoppingItemRemovedResponse], error) {
	m := req.Msg
	if err := h.checkShoppingWorkspace(ctx, m.WorkspaceId); err != nil {
		return nil, err
	}
	if err := h.shopping.SetManualItemRemoved(ctx, m.WorkspaceId, m.LineKey, m.Removed); err != nil {
		return nil, shoppingPurchaseError(err)
	}
	return connect.NewResponse(&v1.SetManualShoppingItemRemovedResponse{}), nil
}

func (h *connectHandler) SetShoppingAisles(ctx context.Context, req *connect.Request[v1.SetShoppingAislesRequest]) (*connect.Response[v1.SetShoppingAislesResponse], error) {
	m := req.Msg
	if err := h.checkShoppingWorkspace(ctx, m.WorkspaceId); err != nil {
		return nil, err
	}
	if err := h.shopping.SetAisles(ctx, m.WorkspaceId, m.AisleOrder, m.LineKey, m.Aisle); err != nil {
		return nil, shoppingPurchaseError(err)
	}
	return connect.NewResponse(&v1.SetShoppingAislesResponse{}), nil
}

func shoppingLineMessage(line shopping.Line) *v1.ShoppingLine {
	return &v1.ShoppingLine{
		Key: line.Key, Label: line.Label, Need: line.Need, Stock: line.Stock, AvailableStock: line.AvailableStock, Missing: line.Missing,
		PackageCount: line.PackageCount, Price: line.Price, PortionCost: line.PortionCost,
		CheckoutTotal: line.CheckoutTotal, ActualSpend: line.ActualSpend, SourceRecipeIds: line.SourceRecipes,
		Checked: line.Checked, HaveThis: line.HaveThis, ActualQuantity: line.ActualQuantity, ActualUnit: line.ActualUnit,
		ActualPrice: line.ActualPrice, PurchaseOmitted: line.PurchaseOmitted, Manual: line.Manual,
		PickupMismatch: line.PickupMismatch,
		Aisle:          line.Aisle, ManualFulfilled: line.ManualFulfilled, ManualRemoved: line.ManualRemoved,
		Pickup: pickupMessage(line.Pickup), RemainingToPickUp: line.RemainingToPickUp,
		PickupUnit: line.Unit, PickupAmount: line.PickupAmount,
	}
}
