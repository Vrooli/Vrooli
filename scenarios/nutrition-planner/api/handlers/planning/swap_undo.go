package planning

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"

	"nutrition-planner/internal/eligibility"
	"nutrition-planner/internal/planeligibility"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/shopping"
	"nutrition-planner/internal/workspace"
)

const swapOperationImpact = "swap-operation-impact"
const swapEvidenceImpact = "swap-evidence-impact"

func swapReference(workspaceID string, revision int64, draft internal.Draft) (string, error) {
	draft.Occurrences = append([]internal.Occurrence{}, draft.Occurrences...)
	draft.Unresolved = append([]internal.Unresolved{}, draft.Unresolved...)
	draft.InputReferences = slices.DeleteFunc(slices.Clone(draft.InputReferences), func(ref string) bool {
		return strings.HasPrefix(ref, swapOperationImpact+":")
	})
	return jsonImpactReference(swapOperationImpact, struct {
		Workspace string
		Revision  int64
		Draft     internal.Draft
	}{workspaceID, revision, draft})
}

func (h *connectHandler) addSwapOperationReview(ctx context.Context, workspaceID string, revision int64, before internal.Draft, proposed *internal.Draft) error {
	if h.planFacts == nil {
		return nil
	}
	scope, err := internal.ChangedUndoScope(before, *proposed)
	if err != nil {
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	facts, err := h.swapEvidence(ctx, h.planFacts, workspaceID, scope, before, *proposed)
	if err != nil {
		return scopeEvidenceError(err)
	}
	appendPlanInputReference(proposed, facts)
	reference, err := swapReference(workspaceID, revision, *proposed)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}
	appendPlanInputReference(proposed, reference)
	return nil
}

func scopeEvidenceError(err error) error {
	var response *connect.Error
	if errors.As(err, &response) {
		return err
	}
	return connect.NewError(connect.CodeInternal, err)
}

func (h *connectHandler) applyReviewedSwap(ctx context.Context, workspaceID string, revision int64, raw string, before, proposed internal.Draft, locked *lockedSwapReview) (int64, string, error) {
	var operation, evidence string
	for _, ref := range proposed.InputReferences {
		if strings.HasPrefix(ref, swapOperationImpact+":") {
			if operation != "" {
				return 0, "", swapScopeError()
			}
			operation = ref
		}
		if strings.HasPrefix(ref, swapEvidenceImpact+":") {
			if evidence != "" {
				return 0, "", swapScopeError()
			}
			evidence = ref
		}
	}
	if operation == "" && evidence == "" {
		next, err := h.applyWithPlanHistoryFence(ctx, workspaceID, revision, raw, before, proposed, locked)
		return next, "", err
	}
	validation, err := swapReference(workspaceID, revision, proposed)
	if err != nil {
		return 0, "", err
	}
	if validation != operation || evidence == "" {
		return 0, "", swapScopeError()
	}
	repo, ok := h.plans.(internal.SwapUndoRepository)
	if !ok || h.planFacts == nil {
		return 0, "", connect.NewError(connect.CodeFailedPrecondition, errors.New("reviewed swap storage is unavailable"))
	}
	scope, err := internal.ChangedUndoScope(before, proposed)
	if err != nil {
		return 0, "", err
	}
	return repo.ApplyWithUndo(ctx, workspaceID, revision, raw, evidence, func(ctx context.Context, tx database.SQLExecutor) error {
		reader := h.swapReader(tx)
		if err := validateArchivedAssignments(ctx, reader.recipes, workspaceID, before, proposed); err != nil {
			return err
		}
		if err := reader.validateCheckoutBudget(ctx, workspaceID, before, proposed); err != nil {
			return err
		}
		current, err := h.swapEvidence(ctx, tx, workspaceID, scope, before, proposed)
		if err != nil {
			return scopeEvidenceError(err)
		}
		if current != evidence {
			return swapScopeError()
		}
		if err := reader.validateReviewedImpactInputs(ctx, workspaceID, before, proposed); err != nil {
			var stale staleReviewInputError
			if errors.As(err, &stale) {
				return connect.NewError(connect.CodeAborted, err)
			}
			return err
		}
		return nil
	})
}

type undoReview struct {
	Changes         []undoMealChange  `json:"changes"`
	ShoppingChanges []shopping.Change `json:"shoppingChanges"`
}

type undoMealChange struct {
	internal.SwapChange
	BeforePortions string `json:"beforePortions,omitempty"`
	AfterPortions  string `json:"afterPortions,omitempty"`
	BeforeResidual string `json:"beforeResidual,omitempty"`
	AfterResidual  string `json:"afterResidual,omitempty"`
}

func (h *connectHandler) makeUndoReview(ctx context.Context, db database.SQLExecutor, workspaceID string, transition internal.UndoTransition) (undoReview, string, error) {
	current, err := h.swapEvidence(ctx, db, workspaceID, transition.Scope, transition.Current, transition.Restored)
	if err != nil {
		return undoReview{}, "", scopeEvidenceError(err)
	}
	if current != transition.Evidence {
		return undoReview{}, "", swapScopeError()
	}
	reader := h.swapReader(db)
	if err := reader.validateRestoredMeals(ctx, workspaceID, transition); err != nil {
		return undoReview{}, "", err
	}
	nutritionChanges, err := reader.nutritionImpact(ctx, workspaceID, transition.Current, transition.Restored)
	if err != nil {
		return undoReview{}, "", err
	}
	if newRequiredSwapConflict(nutritionChanges) {
		return undoReview{}, "", swapScopeError()
	}
	before, err := reader.shoppingLines(ctx, workspaceID, transition.Current)
	if err != nil {
		return undoReview{}, "", err
	}
	after, err := reader.shoppingLines(ctx, workspaceID, transition.Restored)
	if err != nil {
		return undoReview{}, "", err
	}
	old := make(map[internal.MealSlotKey]internal.Occurrence)
	next := make(map[internal.MealSlotKey]internal.Occurrence)
	for _, item := range transition.Current.Occurrences {
		old[item.Key()] = item
	}
	for _, item := range transition.Restored.Occurrences {
		next[item.Key()] = item
	}
	gaps := func(draft internal.Draft) map[internal.MealSlotKey]string {
		out := make(map[internal.MealSlotKey]string)
		for _, gap := range draft.Unresolved {
			key := (internal.Occurrence{Date: gap.Date, SlotName: gap.SlotName}).Key()
			if gap.Code == internal.PreparedShortfallGap {
				out[key] = gap.HouseholdQuantity
			} else if _, exists := out[key]; !exists {
				out[key] = ""
			}
		}
		return out
	}
	oldGaps, nextGaps := gaps(transition.Current), gaps(transition.Restored)
	result := undoReview{Changes: []undoMealChange{}, ShoppingChanges: shopping.Diff(before, after)}
	for _, key := range transition.Scope {
		a, b := old[key], next[key]
		oldResidual, priorGap := oldGaps[key]
		nextResidual, restoredGap := nextGaps[key]
		if a != b || priorGap != restoredGap || oldResidual != nextResidual {
			change := undoMealChange{SwapChange: internal.SwapChange{Date: key.Date, SlotName: key.Slot,
				BeforeID: a.RecipeID, BeforeRevision: a.RecipeRevision, BeforeName: a.RecipeName, AfterID: b.RecipeID, AfterName: b.RecipeName,
				BeforeUnresolved: priorGap, AfterUnresolved: restoredGap},
				BeforeResidual: oldResidual, AfterResidual: nextResidual}
			if oldResidual != "" || nextResidual != "" {
				if a.RecipeID != "" {
					change.BeforePortions = a.PrepQuantity()
				}
				if b.RecipeID != "" {
					change.AfterPortions = b.PrepQuantity()
				}
			}
			result.Changes = append(result.Changes, change)
		}
	}
	token, err := jsonImpactReference("undo-review", struct {
		Workspace string
		ID        string
		Evidence  string
		Review    undoReview
	}{workspaceID, transition.ID, current, result})
	return result, token, err
}

func (h *connectHandler) validateRestoredMeals(ctx context.Context, workspaceID string, transition internal.UndoTransition) error {
	active, err := h.activeSwapProfile(ctx, workspaceID)
	if err != nil {
		return err
	}
	preferences, err := h.preferenceState(ctx, workspaceID)
	if err != nil {
		return err
	}
	before := make(map[internal.MealSlotKey]internal.Occurrence)
	for _, meal := range transition.Current.Occurrences {
		before[meal.Key()] = meal
	}
	for _, meal := range transition.Restored.Occurrences {
		previous := before[meal.Key()]
		if meal.RecipeID == "" || meal.RecipeID == previous.RecipeID && meal.RecipeRevision == previous.RecipeRevision {
			continue
		}
		item, err := h.recipes.Get(ctx, meal.RecipeID, workspaceID)
		if err == nil && meal.RecipeRevision > 0 && item.Revision != meal.RecipeRevision {
			item, err = h.recipes.GetRevision(ctx, meal.RecipeID, workspaceID, meal.RecipeRevision)
		}
		if err != nil {
			return err
		}
		if preferences.Recipes[item.ID].Excluded || active.Revision != 0 &&
			eligibility.Evaluate(active, planeligibility.CandidateEvidence(item)).Status != eligibility.Eligible {
			return swapScopeError()
		}
	}
	return nil
}

func (h *connectHandler) undoRepository(ctx context.Context, workspaceID, id string) (internal.SwapUndoRepository, error) {
	if workspaceID == "" || id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace and swap receipt are required"))
	}
	if _, err := h.workspaces.Get(ctx, workspaceID, workspace.LocalOwnerSubject); err != nil {
		return nil, planningWorkspaceError(err)
	}
	repo, ok := h.plans.(internal.SwapUndoRepository)
	if !ok || h.planFacts == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("plan undo is unavailable"))
	}
	return repo, nil
}

func undoError(err error) error {
	switch {
	case errors.Is(err, internal.ErrUndoNotFound):
		return connect.NewError(connect.CodeNotFound, errors.New("this swap receipt is unavailable"))
	case errors.Is(err, internal.ErrUndoConflict):
		return swapScopeError()
	default:
		return scopeEvidenceError(err)
	}
}

func (h *connectHandler) PreviewPlanUndo(ctx context.Context, request *connect.Request[v1.PreviewPlanUndoRequest]) (*connect.Response[v1.PreviewPlanUndoResponse], error) {
	req := request.Msg
	repo, err := h.undoRepository(ctx, req.WorkspaceId, req.UndoId)
	if err != nil {
		return nil, err
	}
	transition, err := repo.ReviewUndo(ctx, req.WorkspaceId, req.UndoId)
	if err != nil {
		return nil, undoError(err)
	}
	review, token, err := h.makeUndoReview(ctx, h.planFacts, req.WorkspaceId, transition)
	if err != nil {
		return nil, undoError(err)
	}
	raw, err := json.Marshal(review)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.PreviewPlanUndoResponse{ReviewToken: token, PreviewJson: string(raw)}), nil
}

func (h *connectHandler) UndoPlanSwap(ctx context.Context, request *connect.Request[v1.UndoPlanSwapRequest]) (*connect.Response[v1.UndoPlanSwapResponse], error) {
	req := request.Msg
	repo, err := h.undoRepository(ctx, req.WorkspaceId, req.UndoId)
	if err != nil {
		return nil, err
	}
	if req.ReviewToken == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("review the effect of undo before restoring this swap"))
	}
	revision, err := repo.Undo(ctx, req.WorkspaceId, req.UndoId, func(ctx context.Context, tx database.SQLExecutor, transition internal.UndoTransition) error {
		_, token, err := h.makeUndoReview(ctx, tx, req.WorkspaceId, transition)
		if err != nil {
			return err
		}
		if token != req.ReviewToken {
			return swapScopeError()
		}
		return nil
	})
	if err != nil {
		return nil, undoError(err)
	}
	return connect.NewResponse(&v1.UndoPlanSwapResponse{Revision: revision}), nil
}
