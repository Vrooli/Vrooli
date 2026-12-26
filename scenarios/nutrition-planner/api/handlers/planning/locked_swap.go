package planning

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"

	"nutrition-planner/internal/eligibility"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/planeligibility"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
)

const lockedSwapImpact = "locked-swap-impact"

var errRecordedLockedMeal = errors.New("this meal has recorded intake and cannot be unlocked and replaced")

type lockedSwapReview struct {
	slot            internal.MealSlotKey
	profileRevision int64
}

func lockedSwapReference(workspaceID string, planRevision, profileRevision int64, from, to internal.Occurrence) (string, error) {
	return jsonImpactReference(lockedSwapImpact, struct {
		WorkspaceID     string
		PlanRevision    int64
		ProfileRevision int64
		Before          internal.Occurrence
		After           internal.Occurrence
	}{workspaceID, planRevision, profileRevision, from, to})
}

func (h *connectHandler) checkLockedSwapDate(slot internal.MealSlotKey) error {
	if _, err := parseLocalDate(slot.Date); err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	if slot.Date < h.planningLocalDate() {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("a past meal cannot be unlocked and replaced"))
	}
	return nil
}

func ensureLockedSwapUnrecorded(ctx context.Context, intakes nutrition.MealIntakeRepository, prepared inventory.PreparedIntakes, workspaceID string, slot internal.MealSlotKey) error {
	if prepared.Available() {
		active, err := prepared.HasActive(ctx, workspaceID, slot)
		if err != nil {
			return err
		}
		if active {
			return errRecordedLockedMeal
		}
	}
	items, err := intakes.List(ctx, workspaceID, slot.Date, slot.Date)
	if err != nil {
		return err
	}
	for _, item := range items {
		if (internal.Occurrence{Date: item.Date, SlotName: item.SlotName}).Key() == slot {
			return errRecordedLockedMeal
		}
	}
	return nil
}

func (h *connectHandler) checkLockedSwapHistory(ctx context.Context, workspaceID string, slot internal.MealSlotKey) error {
	if err := h.checkLockedSwapDate(slot); err != nil {
		return err
	}
	if h.coverage == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("recorded intake is unavailable for this meal"))
	}
	if _, ok := h.plans.(internal.GuardedApplyRepository); !ok {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("reviewed locked swaps are unavailable in this workspace"))
	}
	if err := ensureLockedSwapUnrecorded(ctx, h.coverage.MealIntakes, h.coverage.PreparedIntakes, workspaceID, slot); err != nil {
		if errors.Is(err, errRecordedLockedMeal) {
			return connect.NewError(connect.CodeFailedPrecondition, err)
		}
		return connect.NewError(connect.CodeInternal, err)
	}
	return nil
}

func (h *connectHandler) checkLockedSwapReplacement(ctx context.Context, workspaceID string, item recipe.Recipe) (int64, error) {
	active := eligibility.Profile{}
	if h.profiles != nil {
		saved, err := h.profiles.Get(ctx, workspaceID)
		var notFound profile.ErrNotFound
		switch {
		case err == nil:
			active = planeligibility.ProfileEvidence(saved)
		case !errors.As(err, &notFound):
			return 0, connect.NewError(connect.CodeInternal, err)
		}
	}
	if eligibility.Evaluate(active, planeligibility.CandidateEvidence(item)).Status != eligibility.Eligible {
		return 0, connect.NewError(connect.CodeFailedPrecondition, errors.New("replacement recipe does not satisfy active rules"))
	}
	return active.Revision, nil
}

// validateLockedSwapReview recognizes only the exact previewed transition.
// Ordinary plan submissions keep their existing lock and history semantics.
func (h *connectHandler) validateLockedSwapReview(ctx context.Context, workspaceID string, revision int64, before, proposed internal.Draft) (*lockedSwapReview, error) {
	var reference string
	invalidReview := func() error {
		return connect.NewError(connect.CodeAborted, errors.New("the locked meal review changed; review the replacement again"))
	}
	for _, input := range proposed.InputReferences {
		if strings.HasPrefix(input, lockedSwapImpact+":") {
			if reference != "" {
				return nil, invalidReview()
			}
			reference = input
		}
	}
	if reference == "" {
		return nil, nil
	}
	currentlyLocked := make(map[internal.MealSlotKey]internal.Occurrence)
	for _, meal := range before.Occurrences {
		if meal.Locked {
			currentlyLocked[meal.Key()] = meal
		}
	}
	for _, replacement := range proposed.Occurrences {
		slot := replacement.Key()
		original, wasLocked := currentlyLocked[slot]
		if !wasLocked || replacement.Locked {
			continue
		}
		expected, err := internal.PreviewSwap(before, internal.SwapRequest{
			Date: slot.Date, SlotName: slot.Slot, UnlockSelected: true,
			ReplacementID: replacement.RecipeID, ReplacementRevision: replacement.RecipeRevision, ReplacementName: replacement.RecipeName,
		})
		if err != nil || !slices.Equal(expected.Draft.Occurrences, proposed.Occurrences) ||
			!slices.EqualFunc(expected.Draft.Unresolved, proposed.Unresolved, samePlanGap) {
			return nil, invalidReview()
		}
		if err := h.checkLockedSwapDate(slot); err != nil {
			return nil, err
		}
		item, err := h.recipes.GetRevision(ctx, replacement.RecipeID, workspaceID, replacement.RecipeRevision)
		if err != nil {
			return nil, invalidReview()
		}
		profileRevision, err := h.checkLockedSwapReplacement(ctx, workspaceID, item)
		if err != nil {
			return nil, err
		}
		reviewed, err := lockedSwapReference(workspaceID, revision, profileRevision, original, replacement)
		if err != nil || reviewed != reference {
			return nil, invalidReview()
		}
		return &lockedSwapReview{slot: slot, profileRevision: profileRevision}, nil
	}
	return nil, invalidReview()
}

func samePlanGap(a, b internal.Unresolved) bool {
	return a.Date == b.Date && a.SlotName == b.SlotName && a.Code == b.Code && a.Message == b.Message &&
		a.Quantity == b.Quantity && a.HouseholdQuantity == b.HouseholdQuantity &&
		slices.Equal(a.CandidateIDs, b.CandidateIDs)
}

// The profile repository's constructor checks compatibility columns. Fence
// reads may use its decoder and queries, but must never perform a migration.
type readOnlyGuardExecutor struct{ database.SQLExecutor }

func (readOnlyGuardExecutor) ExecContext(context.Context, string, ...any) (sql.Result, error) {
	return nil, errors.New("plan preconditions are read only")
}

func (h *connectHandler) applyWithPlanHistoryFence(ctx context.Context, workspaceID string, expected int64, raw string, before, proposed internal.Draft, lockedSwap *lockedSwapReview) (int64, error) {
	prepared := h.coverage != nil && h.coverage.PreparedIntakes.Available()
	if lockedSwap == nil && !prepared && proposed.CheckoutBudget == nil && h.planFacts == nil {
		return h.plans.Apply(ctx, workspaceID, expected, raw)
	}
	repo, ok := h.plans.(internal.GuardedApplyRepository)
	if !ok {
		return 0, connect.NewError(connect.CodeFailedPrecondition, errors.New("guarded plan changes are unavailable in this workspace"))
	}
	return repo.ApplyWithGuard(ctx, workspaceID, expected, raw, func(ctx context.Context, tx database.SQLExecutor) error {
		if h.planFacts != nil {
			if err := validateArchivedAssignments(ctx, h.swapReader(tx).recipes, workspaceID, before, proposed); err != nil {
				return err
			}
		}
		if proposed.CheckoutBudget != nil {
			if err := h.swapReader(tx).validateCheckoutBudget(ctx, workspaceID, before, proposed); err != nil {
				return err
			}
		}
		var preparedIntakes inventory.PreparedIntakes
		if prepared {
			preparedIntakes = inventory.NewPreparedIntakes(tx)
			if err := ensurePreparedHistoryUnchanged(ctx, preparedIntakes, workspaceID, before, proposed); err != nil {
				return err
			}
		}
		if lockedSwap == nil {
			return nil
		}
		if err := h.checkLockedSwapDate(lockedSwap.slot); err != nil {
			return err
		}
		if err := ensureLockedSwapUnrecorded(ctx, nutrition.NewMealIntakeRepository(tx), preparedIntakes, workspaceID, lockedSwap.slot); err != nil {
			if errors.Is(err, errRecordedLockedMeal) {
				return connect.NewError(connect.CodeAborted, err)
			}
			return err
		}
		if h.profiles != nil {
			current, err := profile.NewSQLiteRepository(readOnlyGuardExecutor{tx}, nil).Get(ctx, workspaceID)
			var missing profile.ErrNotFound
			if err != nil && !errors.As(err, &missing) {
				return err
			}
			if current.Revision != lockedSwap.profileRevision {
				return connect.NewError(connect.CodeAborted, errors.New("food rules changed; review the replacement again"))
			}
		}
		return nil
	})
}

func validateArchivedAssignments(ctx context.Context, recipes recipe.Service, workspaceID string, before, proposed internal.Draft) error {
	saved := make(map[internal.MealSlotKey]internal.Occurrence, len(before.Occurrences))
	for _, item := range before.Occurrences {
		saved[item.Key()] = item
	}
	checked := make(map[string]bool)
	for _, item := range proposed.Occurrences {
		prior := saved[item.Key()]
		if item.RecipeID == "" || checked[item.RecipeID] || (item.RecipeID == prior.RecipeID && item.RecipeRevision == prior.RecipeRevision) {
			continue
		}
		current, err := recipes.Get(ctx, item.RecipeID, workspaceID)
		if err != nil {
			return err
		}
		if current.Archived {
			return connect.NewError(connect.CodeAborted, errArchivedRecipeAssignment)
		}
		checked[item.RecipeID] = true
	}
	return nil
}

func ensurePreparedHistoryUnchanged(ctx context.Context, intakes inventory.PreparedIntakes, workspaceID string, before, proposed internal.Draft) error {
	after := make(map[internal.MealSlotKey]internal.Occurrence)
	for _, meal := range internal.MergeOccurrences(before, proposed) {
		after[meal.Key()] = meal
	}
	for _, meal := range before.Occurrences {
		key := meal.Key()
		if after[key] == meal {
			continue
		}
		active, err := intakes.HasActive(ctx, workspaceID, key)
		if err != nil {
			return err
		}
		if active {
			return connect.NewError(connect.CodeAborted, errors.New("this meal has recorded prepared intake; refresh the plan before changing it"))
		}
	}
	return nil
}
