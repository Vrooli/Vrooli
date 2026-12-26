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
	"nutrition-planner/internal/eligibility"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/workspace"
)

const mealMoveImpact = "meal-move-impact:"

type mealMoveSlot struct {
	Date     string `json:"date"`
	SlotName string `json:"slotName"`
}

type mealMovePreview struct {
	Draft   internal.Draft `json:"draft"`
	Changed []mealMoveSlot `json:"changed"`
	planTransitionImpacts
}

func (h *connectHandler) PreviewMealMove(ctx context.Context, req *connect.Request[v1.PreviewMealMoveRequest]) (*connect.Response[v1.PreviewMealMoveResponse], error) {
	msg := req.Msg
	move := internal.MealMove{
		Source:      internal.MealSlotKey{Date: msg.GetSource().GetDate(), Slot: msg.GetSource().GetSlotName()},
		Destination: internal.MealSlotKey{Date: msg.GetDestination().GetDate(), Slot: msg.GetDestination().GetSlotName()},
	}
	switch msg.Action {
	case v1.MealMoveAction_MEAL_MOVE_ACTION_MOVE:
		move.Action = internal.MoveToOpenSlot
	case v1.MealMoveAction_MEAL_MOVE_ACTION_SWAP:
		move.Action = internal.SwapMeals
	case v1.MealMoveAction_MEAL_MOVE_ACTION_REPLACE:
		move.Action = internal.ReplaceMeal
	}
	if msg.WorkspaceId == "" || move.Source.Slot == "" || move.Destination.Slot == "" || move.Action == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace, source, destination and move action are required"))
	}
	for _, slot := range []internal.MealSlotKey{move.Source, move.Destination} {
		if _, err := parseLocalDate(slot.Date); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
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
	if raw == "" || h.planFacts == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("a saved plan is required to review a move"))
	}
	var saved internal.Draft
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	proposed, changed, err := internal.PreviewMealMove(saved, move)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	for _, slot := range changed {
		if slot.Date < h.planningLocalDate() {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("past meals keep their saved slots"))
		}
	}
	if err := h.validateNewBatches(ctx, msg.WorkspaceId, saved, proposed); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if err := validateArchivedAssignments(ctx, h.recipes, msg.WorkspaceId, saved, proposed); err != nil {
		return nil, err
	}
	active, err := h.activeSwapProfile(ctx, msg.WorkspaceId)
	if err != nil {
		return nil, err
	}
	for _, meal := range proposed.Occurrences {
		if meal.RecipeID == "" || (meal.Key() != move.Source && meal.Key() != move.Destination) {
			continue
		}
		pinned, err := h.recipes.GetRevision(ctx, meal.RecipeID, msg.WorkspaceId, meal.RecipeRevision)
		if err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("a meal's saved recipe revision is unavailable"))
		}
		decision := eligibility.Evaluate(active, eligibility.Candidate{Revision: pinned.Revision, Groups: pinned.Groups, AllergenEvidence: mapEvidence(pinned.AllergenEvidence), Methods: eligibilityMethods(pinned.Methods)})
		if active.Revision != 0 && decision.Status != eligibility.Eligible {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("a moved recipe does not satisfy active food rules"))
		}
	}
	preferences, err := h.preferenceState(ctx, msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err := validateNewMealPreferences(saved, proposed, preferences); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	request, err := json.Marshal(move)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	proposed.InputReferences = []string{"workspace:" + msg.WorkspaceId, fmt.Sprintf("profile:%d", active.Revision), mealMoveImpact + string(request)}
	impacts, err := h.reviewPlanTransition(ctx, msg.WorkspaceId, revision, saved, &proposed, true)
	if err != nil {
		return nil, err
	}
	// Review already captured work in these slots. Reject even an existing
	// session because its identity belongs to the original slot and meal.
	sessions, err := cooking.ReadSessions(ctx, h.planFacts, msg.WorkspaceId)
	if err != nil {
		return nil, scopeEvidenceError(err)
	}
	changedSlots := make([]mealMoveSlot, 0, len(changed))
	for _, slot := range changed {
		changedSlots = append(changedSlots, mealMoveSlot{slot.Date, slot.Slot})
		prefix := "planned." + slot.Date + "." + hex.EncodeToString([]byte(slot.Slot)) + "."
		if slices.ContainsFunc(sessions, func(session cooking.Session) bool { return strings.HasPrefix(session.ID, prefix) }) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("cooking has already started for a meal this move would change"))
		}
	}
	encoded, err := json.Marshal(mealMovePreview{Draft: proposed, Changed: changedSlots, planTransitionImpacts: impacts})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.PreviewMealMoveResponse{Revision: revision, PreviewJson: string(encoded)}), nil
}

// An exact relocation keeps its saved recipe pins even when the recipe has
// since been revised. Only the reconstructed and reviewed move may do this.
func mealMoveRecipePins(before, proposed internal.Draft) ([]internal.Occurrence, error) {
	var move *internal.MealMove
	var reviewed bool
	for _, reference := range proposed.InputReferences {
		if payload, ok := strings.CutPrefix(reference, mealMoveImpact); ok {
			if move != nil || json.Unmarshal([]byte(payload), &move) != nil || move == nil {
				return nil, swapScopeError()
			}
		}
		reviewed = reviewed || strings.HasPrefix(reference, swapOperationImpact+":")
	}
	if move == nil {
		return before.Occurrences, nil
	}
	expected, _, err := internal.PreviewMealMove(before, *move)
	if !reviewed || err != nil || !slices.Equal(expected.Occurrences, proposed.Occurrences) ||
		!slices.EqualFunc(expected.Unresolved, proposed.Unresolved, samePlanGap) {
		return nil, swapScopeError()
	}
	return expected.Occurrences, nil
}
