package planning

import (
	"context"
	"encoding/json"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"nutrition-planner/internal/decimalx"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/shopping"
)

func (h *connectHandler) SetShoppingPickup(ctx context.Context, req *connect.Request[v1.SetShoppingPickupRequest]) (*connect.Response[v1.SetShoppingPickupResponse], error) {
	m := req.Msg
	if err := h.checkShoppingWorkspace(ctx, m.WorkspaceId); err != nil {
		return nil, err
	}
	var evidence shopping.Line
	if !shopping.IsManualKey(m.LineKey) {
		// Resolve quantity units from the saved plan, not the client's guess.
		_, raw, err := h.plans.Get(ctx, m.WorkspaceId)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		var draft internal.Draft
		if raw != "" {
			if err := json.Unmarshal([]byte(raw), &draft); err != nil {
				return nil, connect.NewError(connect.CodeInternal, err)
			}
		}
		recipes, err := shopping.LoadSelectedRecipes(ctx, h.recipes, m.WorkspaceId, draft)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		for _, line := range shopping.Derive(draft, recipes, nil) {
			if line.Key == m.LineKey {
				evidence = line
				if line.Amount.IsUnknown() {
					evidence.Unit = ""
				}
				break
			}
		}
	}
	input := shopping.Pickup{
		ID: m.PickupId, Key: m.LineKey, Amount: m.Amount, Unit: m.Unit,
	}
	var pickup *shopping.Pickup
	var err error
	if m.ExpectedPlanRevision != nil {
		pickup, err = h.shopping.SetPickupAtRevision(ctx, m.WorkspaceId, m.ExpectedPickupId, input, evidence, *m.ExpectedPlanRevision)
	} else {
		pickup, err = h.shopping.SetPickup(ctx, m.WorkspaceId, m.ExpectedPickupId, input, evidence)
	}
	if err != nil {
		return nil, shoppingPurchaseError(err)
	}
	return connect.NewResponse(&v1.SetShoppingPickupResponse{Pickup: pickupMessage(pickup)}), nil
}

func pickupMessage(pickup *shopping.Pickup) *v1.ShoppingPickup {
	if pickup == nil {
		return nil
	}
	return &v1.ShoppingPickup{
		Id: pickup.ID, Amount: pickup.Amount, Unit: pickup.Unit, StockCompatible: pickup.StockCompatible,
		PlannedNeed: pickup.PlannedNeed, PlannedUnit: pickup.PlannedUnit,
	}
}

func applyPendingPickups(lines []shopping.Line, pending []shopping.Pickup) []shopping.Line {
	byKey := make(map[string]*shopping.Pickup, len(pending))
	for i := range pending {
		byKey[pending[i].Key] = &pending[i]
	}
	for i := range lines {
		lines[i].ApplyPickup(byKey[lines[i].Key])
		delete(byKey, lines[i].Key)
	}
	for i := range pending {
		p := &pending[i]
		if byKey[p.Key] == nil {
			continue
		}
		// A changed plan can remove the requirement while the item is already
		// in the cart. Preserve the pending row and its original identity.
		line := shopping.Line{
			Key: p.Key, Label: p.Label, ItemID: p.ItemID, Unit: p.Unit,
			Need: "unknown", Stock: "unknown", Missing: "unknown", Amount: decimalx.Unknown,
			PackageCount: "unknown", Price: "unknown", ActualSpend: "unknown",
			Manual: shopping.IsManualKey(p.Key),
		}
		if p.PlannedNeed != "" && p.PlannedUnit != "" {
			line.Unit = p.PlannedUnit
			line.Need, line.Missing, line.PickupAmount = "0 "+p.PlannedUnit, "0 "+p.PlannedUnit, "0"
			line.Amount = decimalx.KnownInt(0)
		}
		line.ApplyPickup(p)
		lines = append(lines, line)
	}
	return lines
}
