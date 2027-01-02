package planning

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/shopping"
)

type planTransitionImpacts struct {
	PrepChanges      []prepDayImpact      `json:"prepChanges,omitempty"`
	ShoppingChanges  []shopping.Change    `json:"shoppingChanges"`
	NutritionChanges []dayNutritionImpact `json:"nutritionChanges,omitempty"`
}

// Record the inputs shared by scoped swap and measured-reservation review.
// Apply validates the same references inside its write transaction.
func (h *connectHandler) reviewPlanTransition(ctx context.Context, workspace string, revision int64, before internal.Draft, after *internal.Draft, enforceTargets bool) (planTransitionImpacts, error) {
	beforeLines, err := h.shoppingLines(ctx, workspace, before)
	if err != nil {
		return planTransitionImpacts{}, scopeEvidenceError(err)
	}
	afterLines, err := h.shoppingLines(ctx, workspace, *after)
	if err != nil {
		return planTransitionImpacts{}, scopeEvidenceError(err)
	}
	if h.shoppingEvidence.Inventory != nil && h.shoppingEvidence.Costs != nil && h.shoppingEvidence.Now != nil {
		reference, err := shoppingImpactReference(afterLines)
		if err != nil {
			return planTransitionImpacts{}, scopeEvidenceError(err)
		}
		appendPlanInputReference(after, reference)
	}
	if reference, err := batchImpactReference(ctx, h.shoppingEvidence.Inventory, workspace, before, *after); err != nil {
		return planTransitionImpacts{}, scopeEvidenceError(err)
	} else if reference != "" {
		appendPlanInputReference(after, reference)
	}
	nutritionChanges, err := h.nutritionImpact(ctx, workspace, before, *after)
	if err != nil {
		return planTransitionImpacts{}, scopeEvidenceError(err)
	}
	if enforceTargets && newRequiredSwapConflict(nutritionChanges) {
		return planTransitionImpacts{}, connect.NewError(connect.CodeFailedPrecondition, errors.New("this meal change would miss a required nutrition target"))
	}
	if nutritionChanges != nil {
		reference, err := jsonImpactReference("nutrition-impact", nutritionChanges)
		if err != nil {
			return planTransitionImpacts{}, scopeEvidenceError(err)
		}
		appendPlanInputReference(after, reference)
	}
	prepChanges, err := h.prepImpact(ctx, workspace, before, *after)
	if err != nil {
		return planTransitionImpacts{}, scopeEvidenceError(err)
	}
	if len(prepChanges) > 0 {
		reference, err := jsonImpactReference("prep-impact", prepChanges)
		if err != nil {
			return planTransitionImpacts{}, scopeEvidenceError(err)
		}
		appendPlanInputReference(after, reference)
	}
	if err := h.addSwapOperationReview(ctx, workspace, revision, before, after); err != nil {
		return planTransitionImpacts{}, err
	}
	return planTransitionImpacts{PrepChanges: prepChanges, ShoppingChanges: shopping.Diff(beforeLines, afterLines), NutritionChanges: nutritionChanges}, nil
}
