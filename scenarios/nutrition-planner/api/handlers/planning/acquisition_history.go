package planning

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/shopping"
	"nutrition-planner/internal/workspace"
)

func (h *connectHandler) ListShoppingAcquisitions(ctx context.Context, req *connect.Request[v1.ListShoppingAcquisitionsRequest]) (*connect.Response[v1.ListShoppingAcquisitionsResponse], error) {
	workspaceID := req.Msg.WorkspaceId
	if workspaceID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	if _, err := h.workspaces.Get(ctx, workspaceID, workspace.LocalOwnerSubject); err != nil {
		return nil, planningWorkspaceError(err)
	}
	if h.shopping == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("shopping storage is unavailable"))
	}
	reviews, next, err := h.shopping.ListPurchaseReviews(ctx, workspaceID, req.Msg.BeforeReviewId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	response := &v1.ListShoppingAcquisitionsResponse{NextBeforeReviewId: next}
	if len(reviews) == 0 {
		return connect.NewResponse(response), nil
	}
	var events []inventory.Event
	if store := h.shoppingEvidence.Inventory; store != nil {
		events, err = store.List(ctx, workspaceID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	prepared, err := h.acquisitionPreparation(ctx, workspaceID)
	if err != nil {
		// The receipt and its recorded stock stay reviewable during a plan read failure.
		h.logger.Printf("acquisition preparation unavailable: %v", err)
	}
	current := make(map[[2]string]decimalx.Decimal)
	for i := range reviews {
		review := &reviews[i]
		entry := &v1.ShoppingAcquisition{Receipt: purchaseReviewMessage(review)}
		history := shopping.AcquisitionStockHistory(*review, events)
		for _, line := range review.Lines {
			if line.Omitted || line.PurchaseOnly || shopping.IsManualKey(line.Key) {
				continue
			}
			evidence := history[line.Key]
			key := [2]string{line.ItemID, line.Unit}
			balance, ok := current[key]
			if !ok {
				balance = inventory.ExactRawStock(events, line.ItemID, line.Unit)
				current[key] = balance
			}
			row := &v1.ShoppingAcquisitionStock{LineKey: line.Key, Unit: line.Unit, StockEventId: evidence.EventID,
				BeforeAmount: exactAmount(evidence.Before), AfterAmount: exactAmount(evidence.After), CurrentAmount: exactAmount(balance)}
			if demand, ok := prepared[line.ItemID]; ok {
				row.Label = demand.line.Label
				if strings.EqualFold(demand.line.Unit, line.Unit) && !demand.line.Amount.IsUnknown() {
					row.PlannedAmount = demand.line.Amount.String()
					row.PreparationDate = demand.date
					remaining, _ := decimalx.Sub(balance, demand.line.Amount)
					if comparison, err := decimalx.Compare(remaining, decimalx.KnownInt(0)); err == nil {
						row.OutstandingAmount, row.AvailableAfterPrep = "0", "0"
						if comparison < 0 {
							short, _ := decimalx.Sub(demand.line.Amount, balance)
							row.OutstandingAmount = short.String()
						} else {
							row.AvailableAfterPrep = remaining.String()
						}
					}
				}
			}
			entry.Stock = append(entry.Stock, row)
		}
		response.Acquisitions = append(response.Acquisitions, entry)
	}
	return connect.NewResponse(response), nil
}

type acquisitionDemand struct {
	line shopping.Line
	date string
}

func (h *connectHandler) acquisitionPreparation(ctx context.Context, workspaceID string) (map[string]acquisitionDemand, error) {
	_, raw, err := h.plans.Get(ctx, workspaceID)
	if err != nil || raw == "" {
		return nil, err
	}
	var draft internal.Draft
	if err := json.Unmarshal([]byte(raw), &draft); err != nil {
		return nil, err
	}
	draft, err = shopping.PurchaseDemand(ctx, workspaceID, draft, h.shoppingEvidence.Inventory)
	if err != nil {
		return nil, err
	}
	recipes, err := shopping.LoadSelectedRecipes(ctx, h.recipes, workspaceID, draft)
	if err != nil {
		return nil, err
	}
	dates := make(map[string]string)
	for _, source := range draft.Occurrences {
		if date := dates[source.RecipeID]; date == "" || source.Date < date {
			dates[source.RecipeID] = source.Date
		}
	}
	result := make(map[string]acquisitionDemand)
	for _, line := range shopping.Derive(draft, recipes, nil) {
		var first string
		for _, recipeID := range line.SourceRecipes {
			if date := dates[recipeID]; first == "" || date < first {
				first = date
			}
		}
		result[line.ItemID] = acquisitionDemand{line: line, date: first}
	}
	return result, nil
}

func exactAmount(value decimalx.Decimal) string {
	if value.IsUnknown() {
		return ""
	}
	return value.String()
}
