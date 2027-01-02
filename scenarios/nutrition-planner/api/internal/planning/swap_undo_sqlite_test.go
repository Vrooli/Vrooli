package planning

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

func TestSwapUndoRestoresOnlyAffectedSlotsAndSurvivesRepositoryReload(t *testing.T) {
	ctx := context.Background()
	db := planningDB(t)
	repo := NewSQLiteRepository(db, schedule.System())
	swaps := repo.(SwapUndoRepository)
	day := "2026-12-01"
	before := Draft{
		RunID: "original",
		Occurrences: []Occurrence{
			{Date: day, SlotName: "breakfast", RecipeID: "tea"},
			{Date: day, SlotName: "dinner", RecipeID: "a", RecipeRevision: 4, Quantity: "1", HouseholdQuantity: "2", Locked: true},
		},
		Unresolved: []Unresolved{{Date: day, SlotName: "dinner", Code: "locked_recipe_ineligible"}},
	}
	if _, err := repo.Apply(ctx, "house", 0, encodePlanTestDraft(t, before)); err != nil {
		t.Fatal(err)
	}
	after := Draft{RunID: "swap", Occurrences: slices.Clone(before.Occurrences)}
	after.Occurrences[1].RecipeID = "b"
	after.Occurrences[1].RecipeRevision = 2
	after.Occurrences[1].Locked = false
	raw := encodePlanTestDraft(t, after)
	if _, undoID, err := swaps.ApplyWithUndo(ctx, "house", 1, raw, "reviewed", nil); err != nil || undoID == "" {
		t.Fatalf("swap receipt: id=%q err=%v", undoID, err)
	}
	repo = NewSQLiteRepository(db, schedule.System())
	swaps = repo.(SwapUndoRepository)
	latest, err := swaps.LatestUndo(ctx, "house", day, day)
	scope := []MealSlotKey{{day, "dinner"}}
	if err != nil || latest.ID == "" || latest.AppliedRevision != 2 || !slices.Equal(latest.Scope, scope) {
		t.Fatalf("latest undo: %+v err=%v", latest, err)
	}
	if other, err := swaps.LatestUndo(ctx, "house", "2026-12-02", "2026-12-08"); err != nil || other.ID != "" {
		t.Fatalf("out-of-range undo: %+v err=%v", other, err)
	}
	after.RunID = "later breakfast"
	after.Occurrences[0].RecipeID = "coffee"
	if _, err := repo.Apply(ctx, "house", 2, encodePlanTestDraft(t, after)); err != nil {
		t.Fatal(err)
	}
	if rev, id, err := swaps.ApplyWithUndo(ctx, "house", 1, raw, "ignored on retry", nil); err != nil || rev != 2 || id != latest.ID {
		t.Fatalf("late apply retry: rev=%d id=%q err=%v", rev, id, err)
	}
	if _, err := swaps.ReviewUndo(ctx, "other", latest.ID); !errors.Is(err, ErrUndoNotFound) {
		t.Fatalf("cross-workspace receipt: %v", err)
	}
	review, err := swaps.ReviewUndo(ctx, "house", latest.ID)
	if err != nil || review.CurrentRevision != 3 || review.Evidence != "reviewed" || !slices.Equal(review.Scope, scope) {
		t.Fatalf("undo review: %+v err=%v", review, err)
	}
	if review.Restored.RunID != after.RunID || review.Restored.Occurrences[0].RecipeID != "coffee" ||
		review.Restored.Occurrences[1] != before.Occurrences[1] ||
		!slices.EqualFunc(review.Restored.Unresolved, before.Unresolved, equalPlanGap) {
		t.Fatalf("scoped restoration: %+v", review.Restored)
	}
	guardCalls := 0
	guard := func(_ context.Context, _ database.SQLExecutor, change UndoTransition) error {
		guardCalls++
		if change.Evidence != review.Evidence || !slices.Equal(change.Scope, review.Scope) {
			t.Fatalf("guard saw wrong transition: %+v", change)
		}
		return nil
	}
	for range 2 {
		if rev, err := swaps.Undo(ctx, "house", latest.ID, guard); err != nil || rev != 4 {
			t.Fatalf("undo result: rev=%d err=%v", rev, err)
		}
	}
	if guardCalls != 1 {
		t.Fatalf("guard called %d times for one undo", guardCalls)
	}
	rev, restoredRaw, err := repo.Get(ctx, "house")
	if err != nil || rev != 4 || restoredRaw != encodePlanTestDraft(t, review.Restored) {
		t.Fatalf("persisted inverse: rev=%d draft=%s err=%v", rev, restoredRaw, err)
	}
	if next, err := swaps.LatestUndo(ctx, "house", "", ""); err != nil || next.ID != "" {
		t.Fatalf("consumed undo remained active: %+v err=%v", next, err)
	}
}

func TestSwapUndoFencesDependenciesAndRestoresPriorDerivedMetadata(t *testing.T) {
	ctx := context.Background()
	for _, editDependent := range []bool{false, true} {
		t.Run(map[bool]string{false: "unchanged dependency", true: "new dependency"}[editDependent], func(t *testing.T) {
			db := planningDB(t)
			repo := NewSQLiteRepository(db, schedule.System())
			swaps := repo.(SwapUndoRepository)
			source := Occurrence{Date: "2026-12-01", SlotName: "dinner", RecipeID: "a", RecipeRevision: 1, Quantity: "2"}
			dependent := Occurrence{Date: "2026-12-02", SlotName: "dinner", RecipeID: "a", RecipeRevision: 1, Quantity: "1", LeftoverSourceDate: source.Date, LeftoverSourceSlot: source.SlotName}
			before := Draft{
				RunID: "prior", InputReferences: []string{"recipe:a:1"},
				Evaluation:  PlanEvaluation{Complete: true, Score: .8},
				Occurrences: []Occurrence{source, dependent},
			}
			if _, err := repo.Apply(ctx, "house", 0, encodePlanTestDraft(t, before)); err != nil {
				t.Fatal(err)
			}
			replacement := Occurrence{Date: dependent.Date, SlotName: dependent.SlotName, RecipeID: "b", RecipeRevision: 1, Quantity: "1"}
			after := Draft{RunID: "swap", Occurrences: []Occurrence{replacement}}
			expectedScope := []MealSlotKey{source.Key(), dependent.Key()}
			scope, err := ChangedUndoScope(before, after)
			if err != nil || !slices.Equal(scope, expectedScope) {
				t.Fatalf("scope=%+v err=%v", scope, err)
			}
			_, id, err := swaps.ApplyWithUndo(ctx, "house", 1, encodePlanTestDraft(t, after), "", nil)
			if err != nil {
				t.Fatal(err)
			}
			if editDependent {
				dependent.Date = "2026-12-03"
				next := Draft{Occurrences: []Occurrence{dependent}}
				if _, err := repo.Apply(ctx, "house", 2, encodePlanTestDraft(t, next)); err != nil {
					t.Fatal(err)
				}
				if _, err := swaps.Undo(ctx, "house", id, nil); !errors.Is(err, ErrUndoConflict) {
					t.Fatalf("new leftover demand did not fence the inverse: %v", err)
				}
				return
			}
			if _, err := swaps.Undo(ctx, "house", id, nil); err != nil {
				t.Fatal(err)
			}
			_, restored, err := repo.Get(ctx, "house")
			before.Unresolved = []Unresolved{}
			if err != nil || restored != encodePlanTestDraft(t, before) {
				t.Fatalf("original metadata and linked meals: restored=%s err=%v", restored, err)
			}
		})
	}
}

func TestSwapUndoRollsBackFailedGuardsAndFencesABA(t *testing.T) {
	ctx := context.Background()
	db := planningDB(t)
	repo := NewSQLiteRepository(db, schedule.System())
	swaps := repo.(SwapUndoRepository)
	meal := Occurrence{Date: "2026-12-01", SlotName: "dinner", RecipeID: "a"}
	plan := Draft{Occurrences: []Occurrence{meal}}
	if _, err := repo.Apply(ctx, "house", 0, encodePlanTestDraft(t, plan)); err != nil {
		t.Fatal(err)
	}
	plan.Occurrences[0].RecipeID = "b"
	raw := encodePlanTestDraft(t, plan)
	guardFailure := errors.New("review evidence changed")
	if _, _, err := swaps.ApplyWithUndo(ctx, "house", 1, raw, "", func(context.Context, database.SQLExecutor) error {
		return guardFailure
	}); !errors.Is(err, guardFailure) {
		t.Fatalf("apply guard: %v", err)
	}
	if latest, err := swaps.LatestUndo(ctx, "house", "", ""); err != nil || latest.ID != "" {
		t.Fatalf("failed swap saved undo: %+v err=%v", latest, err)
	}
	_, id, err := swaps.ApplyWithUndo(ctx, "house", 1, raw, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := swaps.Undo(ctx, "house", id, func(context.Context, database.SQLExecutor, UndoTransition) error {
		return guardFailure
	}); !errors.Is(err, guardFailure) {
		t.Fatalf("undo guard: %v", err)
	}
	if latest, err := swaps.LatestUndo(ctx, "house", "", ""); err != nil || latest.ID != id {
		t.Fatalf("failed undo consumed receipt: %+v err=%v", latest, err)
	}
	plan.Occurrences[0].RecipeID = "c"
	if _, err := repo.Apply(ctx, "house", 2, encodePlanTestDraft(t, plan)); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Apply(ctx, "house", 3, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := swaps.ReviewUndo(ctx, "house", id); !errors.Is(err, ErrUndoConflict) {
		t.Fatalf("undo review missed edits that were later reverted: %v", err)
	}
	if _, err := swaps.Undo(ctx, "house", id, nil); !errors.Is(err, ErrUndoConflict) {
		t.Fatalf("undo missed edits that were later reverted: %v", err)
	}
}

func TestWorkspaceRestoreInvalidatesSwapUndo(t *testing.T) {
	ctx := context.Background()
	db := planningDB(t)
	repo := NewSQLiteRepository(db, schedule.System())
	swaps := repo.(SwapUndoRepository)
	plan := Draft{Occurrences: []Occurrence{{Date: "2026-12-01", SlotName: "dinner", RecipeID: "a"}}}
	if _, err := repo.Apply(ctx, "house", 0, encodePlanTestDraft(t, plan)); err != nil {
		t.Fatal(err)
	}
	plan.Occurrences[0].RecipeID = "b"
	raw := encodePlanTestDraft(t, plan)
	_, id, err := swaps.ApplyWithUndo(ctx, "house", 1, raw, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := ReplacePlanTx(ctx, tx, "house", 2, raw, "2026-12-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := swaps.Undo(ctx, "house", id, nil); !errors.Is(err, ErrUndoNotFound) {
		t.Fatalf("undo receipt survived workspace restore: %v", err)
	}
}

func encodePlanTestDraft(t *testing.T, draft Draft) string {
	t.Helper()
	raw, err := json.Marshal(draft)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
