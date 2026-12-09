package planning

import (
	"testing"

	"nutrition-planner/internal/eligibility"
	"nutrition-planner/internal/recipe"
)

// [REQ:EXPL-002]
func TestExploreBatchReuseReasonRequiresEligibleMethodCapacityAndReheat(t *testing.T) {
	reheat := int32(4)
	meal := recipe.Recipe{
		ID: "chili", Name: "Bean chili", CanonicalYield: "4",
		Methods: []recipe.Method{{ID: "stove", Name: "One pot", Batchable: true, ReheatMinutes: &reheat, MaxBatchServings: "6"}},
	}
	decision := eligibility.Decision{ViableMethodIDs: []string{"stove"}}
	got := exploreBatchReuseReason(meal, decision, 2)
	if got == nil || got.Code != "batch_reuse_supported" || got.MethodId != "stove" || got.Reference != "recipe.methods.stove" {
		t.Fatalf("expected a supported two-household-meal batch fact, got %+v", got)
	}
	if got.Message != "One pot can make 4 servings in one batch and has a 4-minute reheat method, enough for two meals." {
		t.Fatalf("unexpected batch evidence: %q", got.Message)
	}
	if exploreBatchReuseReason(meal, eligibility.Decision{}, 2) != nil {
		t.Fatal("an ineligible method must not be recommended for batch reuse")
	}
	meal.Methods[0].MaxBatchServings = "3"
	if exploreBatchReuseReason(meal, decision, 2) != nil {
		t.Fatal("a method with insufficient batch capacity must not be recommended")
	}
	meal.Methods[0].MaxBatchServings = "6"
	meal.Methods[0].ReheatMinutes = nil
	if exploreBatchReuseReason(meal, decision, 2) != nil {
		t.Fatal("a method without an explicit reheat time must not be recommended")
	}
}

func TestPlannedRecipeIDsForWeekUsesOnlyTheTargetLocalWeek(t *testing.T) {
	raw := `{"occurrences":[{"date":"2026-10-05","recipeId":"monday-meal"},{"date":"2026-10-11","recipeId":"sunday-meal"},{"date":"2026-10-12","recipeId":"next-week-meal"},{"date":"2026-10-04","recipeId":"prior-week-meal"}]}`
	got := plannedRecipeIDsForWeek(raw, "2026-10-08")
	if len(got) != 2 || !got["monday-meal"] || !got["sunday-meal"] {
		t.Fatalf("expected current-week recipe identities, got %#v", got)
	}
	if got["next-week-meal"] || got["prior-week-meal"] {
		t.Fatalf("recipes outside the target week must not count as current-week repetition: %#v", got)
	}
	if invalid := plannedRecipeIDsForWeek(raw, "not-a-date"); len(invalid) != 0 {
		t.Fatalf("invalid target dates must produce no inferred history, got %#v", invalid)
	}
}
