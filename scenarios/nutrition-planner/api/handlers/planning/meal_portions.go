package planning

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"

	"nutrition-planner/internal/cooking"
	"nutrition-planner/internal/decimalx"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"
)

type mealPortionPreview struct {
	Draft  internal.Draft      `json:"draft"`
	Before internal.Occurrence `json:"before"`
	After  internal.Occurrence `json:"after"`
	planTransitionImpacts
}

func (h *connectHandler) PreviewMealPortions(ctx context.Context, req *connect.Request[v1.PreviewMealPortionsRequest]) (*connect.Response[v1.PreviewMealPortionsResponse], error) {
	msg := req.Msg
	slot := internal.MealSlotKey{Date: msg.GetMeal().GetDate(), Slot: msg.GetMeal().GetSlotName()}
	amount, amountErr := decimalx.Parse(msg.Portions)
	sign, signErr := decimalx.Compare(amount, decimalx.KnownInt(0))
	if msg.WorkspaceId == "" || slot.Slot == "" || msg.RecipeId == "" || msg.RecipeRevision <= 0 || msg.MethodId == "" || amountErr != nil || signErr != nil || sign <= 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a saved meal, pinned recipe, preparation method and positive portion count are required"))
	}
	if _, err := parseLocalDate(slot.Date); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if slot.Date < h.planningLocalDate() {
		return nil, portionReviewUnavailable("Past meals keep their saved portion count.")
	}
	if _, err := h.workspaces.Get(ctx, msg.WorkspaceId, workspace.LocalOwnerSubject); err != nil {
		return nil, planningWorkspaceError(err)
	}
	revision, raw, err := h.plans.Get(ctx, msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if revision != msg.ExpectedRevision {
		return nil, connect.NewError(connect.CodeAborted, internal.ErrStaleInputs{WorkspaceID: msg.WorkspaceId, Expected: msg.ExpectedRevision, Actual: revision})
	}
	if raw == "" {
		return nil, portionReviewUnavailable("Save a meal before reviewing a portion change.")
	}
	var saved internal.Draft
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	index := slices.IndexFunc(saved.Occurrences, func(item internal.Occurrence) bool { return item.Key() == slot })
	if index < 0 || saved.Occurrences[index].RecipeID != msg.RecipeId || saved.Occurrences[index].RecipeRevision != msg.RecipeRevision {
		return nil, portionReviewUnavailable("The saved meal now uses a different recipe. Reopen it from Week.")
	}
	before := saved.Occurrences[index]
	if before.Locked {
		return nil, portionReviewUnavailable("This meal is locked. Review the meal in Week.")
	}
	if before.LeftoverSource() != (internal.MealSlotKey{}) || slices.ContainsFunc(saved.Occurrences, func(item internal.Occurrence) bool { return item.LeftoverSource() == slot }) {
		return nil, portionReviewUnavailable("This meal shares a batch. Open Time & cost in Week to review its allocations.")
	}
	if slices.ContainsFunc(saved.Unresolved, func(gap internal.Unresolved) bool { return gap.Date == slot.Date && gap.SlotName == slot.Slot }) {
		return nil, portionReviewUnavailable("This meal already needs review. Open it in Week.")
	}
	if h.planFacts == nil {
		return nil, portionReviewUnavailable("Plan review is unavailable for this workspace.")
	}
	after := before
	if after.HouseholdQuantity == "" {
		after.Quantity = amount.String()
	} else {
		after.HouseholdQuantity = amount.String()
	}
	previous, _ := decimalx.Parse(before.PrepQuantity())
	if comparison, compareErr := decimalx.Compare(previous, amount); compareErr == nil && comparison == 0 {
		return nil, portionReviewUnavailable("The saved meal already has this portion count.")
	}
	if err := internal.ValidateHouseholdQuantities([]internal.Occurrence{after}); err != nil {
		return nil, portionReviewUnavailable("Household portions must cover the saved personal portion count.")
	}
	active, err := h.activeSwapProfile(ctx, msg.WorkspaceId)
	if err != nil {
		return nil, err
	}
	items, kitchen, err := h.prepRecipes(ctx, msg.WorkspaceId, []internal.Occurrence{after}, slot.Date, slot.Date)
	if err != nil {
		return nil, scopeEvidenceError(err)
	}
	item := items[after.RecipeVersion()].Recipe
	if err := validatePortionScale(item, amount); err != nil {
		return nil, portionReviewUnavailable(err.Error())
	}
	prep := internal.BuildPrepWorkload([]internal.Occurrence{after}, items, kitchen.KitchenDevices, slot.Date, slot.Date)
	if len(prep.Days) != 1 || len(prep.Days[0].Meals) != 1 || prep.Days[0].Meals[0].MethodID != msg.MethodId {
		return nil, portionReviewUnavailable("The planner cannot prepare this amount with the displayed method. Review the current kitchen or choose a smaller scale.")
	}
	proposed := saved
	proposed.Occurrences = slices.Clone(saved.Occurrences)
	proposed.Occurrences[index] = after
	proposed.InputReferences = []string{"workspace:" + msg.WorkspaceId, fmt.Sprintf("profile:%d", active.Revision)}
	impacts, err := h.reviewPlanTransition(ctx, msg.WorkspaceId, revision, saved, &proposed, true)
	if err != nil {
		return nil, err
	}
	// The shared review captures session state. A later session invalidates
	// Apply; a session already present when the snapshot was taken blocks review.
	sessions, err := cooking.ReadSessions(ctx, h.planFacts, msg.WorkspaceId)
	if err != nil {
		return nil, scopeEvidenceError(err)
	}
	sessionPrefix := "planned." + slot.Date + "." + hex.EncodeToString([]byte(slot.Slot)) + "."
	if slices.ContainsFunc(sessions, func(session cooking.Session) bool {
		return strings.HasPrefix(session.ID, sessionPrefix)
	}) {
		return nil, portionReviewUnavailable("Cooking has already started for this meal. Its saved portion count is retained.")
	}
	encoded, err := json.Marshal(mealPortionPreview{Draft: proposed, Before: before, After: after, planTransitionImpacts: impacts})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.PreviewMealPortionsResponse{Revision: revision, PreviewJson: string(encoded)}), nil
}

func portionReviewUnavailable(message string) error {
	return connect.NewError(connect.CodeFailedPrecondition, errors.New(message))
}

func validatePortionScale(item recipe.Recipe, amount decimalx.Decimal) error {
	base, err := decimalx.Parse(item.CanonicalYield)
	if err != nil || base.IsUnknown() {
		return errors.New("Add a recipe yield before using its display scale in a plan.")
	}
	var indivisible []recipe.ScalableQuantity
	for _, ingredient := range item.Ingredients {
		if ingredient.Discrete {
			value, err := decimalx.Parse(ingredient.Amount)
			if err == nil && !value.IsUnknown() {
				indivisible = append(indivisible, recipe.ScalableQuantity{ComponentID: ingredient.ID, Amount: value, Unit: ingredient.Unit, Discrete: true})
			}
		}
	}
	_, err = recipe.ScaleQuantities(indivisible, base, amount)
	return err
}
