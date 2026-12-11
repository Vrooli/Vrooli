package planning

import (
	"reflect"
	"testing"
)

func TestPreviewSwapScopesOneOccurrence(t *testing.T) {
	draft := Draft{Occurrences: []Occurrence{{Date: "2026-09-20", SlotName: "breakfast", RecipeID: "a", RecipeName: "A"}, {Date: "2026-09-20", SlotName: "dinner", RecipeID: "d", RecipeName: "Dinner"}, {Date: "2026-09-21", SlotName: "breakfast", RecipeID: "a", RecipeName: "A"}}}
	preview, err := PreviewSwap(draft, SwapRequest{Date: "2026-09-20", SlotName: "breakfast", ReplacementID: "b", ReplacementName: "B"})
	if err != nil || len(preview.Changes) != 1 || preview.Draft.Occurrences[1].RecipeID != "d" || preview.Draft.Occurrences[2].RecipeID != "a" {
		t.Fatalf("preview=%+v err=%v", preview, err)
	}
}

func TestPreviewSwapCanReplaceMatchingFutureOccurrences(t *testing.T) {
	draft := Draft{Occurrences: []Occurrence{{Date: "2026-09-20", SlotName: "dinner", RecipeID: "a", RecipeName: "A"}, {Date: "2026-09-21", SlotName: "dinner", RecipeID: "a", RecipeName: "A"}, {Date: "2026-09-22", SlotName: "dinner", RecipeID: "b", RecipeName: "B"}, {Date: "2026-09-21", SlotName: "lunch", RecipeID: "a", RecipeName: "A"}}}
	preview, err := PreviewSwap(draft, SwapRequest{Date: "2026-09-20", SlotName: "dinner", ReplacementID: "c", ReplacementName: "C", ReplaceMatchingFuture: true})
	if err != nil || len(preview.Changes) != 2 || preview.Draft.Occurrences[2].RecipeID != "b" || preview.Draft.Occurrences[3].RecipeID != "a" {
		t.Fatalf("preview=%+v err=%v", preview, err)
	}
}

func TestPreviewSwapIgnoresLockedSiblingSlot(t *testing.T) {
	draft := Draft{Occurrences: []Occurrence{{Date: "2026-09-20", SlotName: "breakfast", RecipeID: "a", RecipeName: "A"}, {Date: "2026-09-20", SlotName: "dinner", RecipeID: "d", RecipeName: "Dinner", Locked: true}}}
	preview, err := PreviewSwap(draft, SwapRequest{Date: "2026-09-20", SlotName: "breakfast", ReplacementID: "b", ReplacementName: "B"})
	if err != nil || len(preview.Changes) != 1 || preview.Draft.Occurrences[0].RecipeID != "b" || preview.Draft.Occurrences[1].RecipeID != "d" || !preview.Draft.Occurrences[1].Locked {
		t.Fatalf("preview=%+v err=%v", preview, err)
	}
}

func TestPreviewSwapFlagsLaterSameRecipeOccurrenceForExplicitReview(t *testing.T) {
	draft := Draft{Occurrences: []Occurrence{
		{Date: "2026-09-20", SlotName: "dinner", RecipeID: "tofu", RecipeRevision: 7, RecipeName: "Tofu bowls"},
		{Date: "2026-09-21", SlotName: "lunch", RecipeID: "tofu", RecipeRevision: 7, RecipeName: "Tofu bowls", Locked: true},
	}}
	preview, err := PreviewSwap(draft, SwapRequest{Date: "2026-09-20", SlotName: "dinner", ReplacementID: "soup", ReplacementName: "Soup"})
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.RelatedOccurrences) != 1 || preview.RelatedOccurrences[0].Date != "2026-09-21" || preview.RelatedOccurrences[0].SlotName != "lunch" || preview.RelatedOccurrences[0].RecipeRevision != 7 || !preview.RelatedOccurrences[0].Locked {
		t.Fatalf("later same-recipe use must remain intact and require explicit review: %+v", preview.RelatedOccurrences)
	}
	if len(preview.Changes) != 1 || preview.Changes[0].BeforeRevision != 7 {
		t.Fatalf("swap change must retain the exact source recipe revision: %+v", preview.Changes)
	}
	if preview.Draft.Occurrences[1].RecipeID != "tofu" {
		t.Fatalf("review context must not silently change the later occurrence: %+v", preview.Draft.Occurrences)
	}
}

func TestPreviewSwapMatchingFutureReplacementsAreChangesNotRelatedUses(t *testing.T) {
	draft := Draft{Occurrences: []Occurrence{
		{Date: "2026-09-20", SlotName: "dinner", RecipeID: "tofu", RecipeName: "Tofu bowls"},
		{Date: "2026-09-21", SlotName: "dinner", RecipeID: "tofu", RecipeName: "Tofu bowls"},
	}}
	preview, err := PreviewSwap(draft, SwapRequest{Date: "2026-09-20", SlotName: "dinner", ReplacementID: "soup", ReplacementName: "Soup", ReplaceMatchingFuture: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Changes) != 2 || len(preview.RelatedOccurrences) != 0 {
		t.Fatalf("explicit future replacements are direct changes, not leftover assumptions: %+v", preview)
	}
}

func TestPreviewSwapRejectsLockedOccurrence(t *testing.T) {
	_, err := PreviewSwap(Draft{Occurrences: []Occurrence{{Date: "2026-09-20", SlotName: "dinner", RecipeID: "a", Locked: true}}}, SwapRequest{Date: "2026-09-20", SlotName: "dinner", ReplacementID: "b", ReplacementName: "B"})
	if err == nil {
		t.Fatal("locked occurrence accepted")
	}
}

func TestPreviewSwapUnlocksOnlyExplicitlySelectedMeal(t *testing.T) {
	draft := Draft{Occurrences: []Occurrence{
		{Date: "2026-12-01", SlotName: "dinner", RecipeID: "soy", RecipeRevision: 1, Locked: true},
		{Date: "2026-12-02", SlotName: "dinner", RecipeID: "soy", RecipeRevision: 1, Locked: true},
	}, Unresolved: []Unresolved{
		{Date: "2026-12-01", SlotName: "dinner", Code: "locked_recipe_ineligible"},
		{Date: "2026-12-02", SlotName: "dinner", Code: "locked_recipe_ineligible"},
	}}
	request := SwapRequest{
		Date: "2026-12-01", SlotName: "dinner", UnlockSelected: true,
		ReplacementID: "rice", ReplacementRevision: 2, ReplacementName: "Rice",
	}
	preview, err := PreviewSwap(draft, request)
	if err != nil {
		t.Fatal(err)
	}
	if !draft.Occurrences[0].Locked || preview.Draft.Occurrences[0].Locked || preview.Draft.Occurrences[0].RecipeID != "rice" ||
		preview.Draft.Occurrences[1] != draft.Occurrences[1] {
		t.Fatalf("wrong scoped change: %+v", preview.Changes)
	}
	if len(preview.Draft.Unresolved) != 1 || preview.Draft.Unresolved[0].Date != "2026-12-02" {
		t.Fatalf("wrong unresolved rows: %+v", preview.Draft.Unresolved)
	}

	request.ReplaceMatchingFuture = true
	if _, err := PreviewSwap(draft, request); err == nil {
		t.Fatal("bulk replacing with unlock consent for one slot was allowed")
	}
	request.ReplaceMatchingFuture = false
	draft.Occurrences[1].LeftoverSourceDate, draft.Occurrences[1].LeftoverSourceSlot = request.Date, request.SlotName
	if _, err := PreviewSwap(draft, request); err == nil {
		t.Fatal("unlocking would silently alter a sibling leftover link")
	}
}

func TestPreviewSwapAppliesDependentChoicesToOneCombinedDraft(t *testing.T) {
	draft := dependentSwapDraft()
	unchanged := dependentSwapDraft()
	request := dependentSwapRequest(
		DependentChoice{Date: "2026-12-03", SlotName: "lunch", LeaveUnresolved: true},
		DependentChoice{Date: "2026-12-02", SlotName: "lunch", ReplacementID: "rice", ReplacementName: "Rice", ReplacementRevision: 6},
	)
	preview, err := PreviewSwap(draft, request)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(draft, unchanged) {
		t.Fatalf("base draft was modified: %+v", draft)
	}
	if len(preview.Changes) != 3 || preview.Changes[1].AfterID != "rice" ||
		preview.Changes[2].Date != "2026-12-03" || preview.Changes[2].AfterID != "" || preview.Changes[2].BeforeRevision != 1 {
		t.Fatalf("unexpected explicit replacements: %+v", preview.Changes)
	}
	meals := preview.Draft.Occurrences
	if len(meals) != 4 || meals[0].RecipeID != "soup" || meals[1].RecipeID != "rice" || meals[1].RecipeRevision != 6 || !meals[1].WasSelected() ||
		meals[1].Quantity != "2" || meals[1].HouseholdQuantity != "4" || meals[1].SlotName != "lunch" || meals[1].Mode != "fixed" || meals[1].LeftoverSource() != (MealSlotKey{}) ||
		meals[2] != draft.Occurrences[3] || meals[3] != draft.Occurrences[4] {
		t.Fatalf("unexpected planned meals: %+v", meals)
	}
	if gaps := preview.Draft.Unresolved; len(gaps) != 2 || !reflect.DeepEqual(gaps[0], draft.Unresolved[1]) || gaps[1].Code != DependentLeftoverUnresolved ||
		gaps[1].Date != "2026-12-03" || gaps[1].SlotName != "lunch" || gaps[1].Quantity != "2" || gaps[1].HouseholdQuantity != "4" {
		t.Fatalf("unresolved slot or quantities were lost: %+v", gaps)
	}
	if links := preview.LeftoverChanges; len(links) != 2 || links[0].FreshCooking || links[1].FreshCooking {
		t.Fatalf("unexpected leftover changes: %+v", links)
	}
	if _, err := BatchYields(meals); err != nil {
		t.Fatal(err)
	}
	if err := ValidateHouseholdQuantities(meals); err != nil {
		t.Fatal(err)
	}
}

func TestPreviewSwapPreservesFreshCookingForUnchosenDependent(t *testing.T) {
	draft := dependentSwapDraft()
	request := dependentSwapRequest(DependentChoice{Date: "2026-12-02", SlotName: "lunch", LeaveUnresolved: true})
	preview, err := PreviewSwap(draft, request)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Changes) != 2 || len(preview.LeftoverChanges) != 2 || preview.LeftoverChanges[0].FreshCooking || !preview.LeftoverChanges[1].FreshCooking ||
		preview.Draft.Occurrences[1].RecipeID != "chili" {
		t.Fatalf("missing fresh prep for the unchosen dependent: %+v", preview)
	}
}

func TestPreviewSwapTraversesInvalidatedLegacyLinksInAnyOccurrenceOrder(t *testing.T) {
	draft := dependentSwapDraft()
	draft.Occurrences[2].LeftoverSourceDate, draft.Occurrences[2].LeftoverSourceSlot = "2026-12-02", "lunch"
	draft.Occurrences[0], draft.Occurrences[2] = draft.Occurrences[2], draft.Occurrences[0]
	preview, err := PreviewSwap(draft, dependentSwapRequest(
		DependentChoice{Date: "2026-12-03", SlotName: "lunch", LeaveUnresolved: true},
		DependentChoice{Date: "2026-12-02", SlotName: "lunch", ReplacementID: "rice", ReplacementName: "Rice", ReplacementRevision: 6},
	))
	if err != nil || len(preview.LeftoverChanges) != 2 || preview.LeftoverChanges[0].FormerSource.Date != "2026-12-02" {
		t.Fatalf("indirect dependency did not release: %+v, %v", preview.LeftoverChanges, err)
	}
}

func TestPreviewSwapRejectsInvalidDependentChoices(t *testing.T) {
	valid := DependentChoice{Date: "2026-12-02", SlotName: "lunch", ReplacementID: "rice", ReplacementName: "Rice", ReplacementRevision: 6}
	for _, test := range []struct {
		name        string
		editDraft   func(*Draft)
		editRequest func(*SwapRequest)
	}{
		{name: "duplicate", editRequest: func(r *SwapRequest) { r.DependentChoices = append(r.DependentChoices, valid) }},
		{name: "missing choice", editRequest: func(r *SwapRequest) {
			r.DependentChoices[0] = DependentChoice{Date: valid.Date, SlotName: valid.SlotName}
		}},
		{name: "unversioned", editRequest: func(r *SwapRequest) { r.DependentChoices[0].ReplacementRevision = 0 }},
		{name: "contradictory", editRequest: func(r *SwapRequest) { r.DependentChoices[0].LeaveUnresolved = true }},
		{name: "invalid date", editRequest: func(r *SwapRequest) { r.DependentChoices[0].Date = "2026-12-40" }},
		{name: "primary target", editRequest: func(r *SwapRequest) { r.DependentChoices[0].Date, r.DependentChoices[0].SlotName = r.Date, r.SlotName }},
		{name: "unrelated same recipe", editDraft: func(d *Draft) { d.Occurrences[1].LeftoverSourceDate, d.Occurrences[1].LeftoverSourceSlot = "", "" }},
		{name: "unrelated invalid link", editDraft: func(d *Draft) { d.Occurrences[1].LeftoverSourceDate = "2026-10-01" }},
		{name: "already mismatched link", editDraft: func(d *Draft) { d.Occurrences[1].RecipeRevision++ }},
		{name: "locked choice", editDraft: func(d *Draft) { d.Occurrences[1].Locked = true }},
		{name: "locked fallback", editDraft: func(d *Draft) { d.Occurrences[2].Locked = true }},
		{name: "existing unlock flow", editRequest: func(r *SwapRequest) { r.UnlockSelected = true }},
	} {
		t.Run(test.name, func(t *testing.T) {
			draft := dependentSwapDraft()
			request := dependentSwapRequest(valid)
			if test.editDraft != nil {
				test.editDraft(&draft)
			}
			if test.editRequest != nil {
				test.editRequest(&request)
			}
			if _, err := PreviewSwap(draft, request); err == nil {
				t.Fatal("invalid dependent choice was accepted")
			}
		})
	}
}

func dependentSwapDraft() Draft {
	return Draft{Occurrences: []Occurrence{
		{Date: "2026-12-01", SlotName: "dinner", Quantity: "2", RecipeID: "chili", RecipeRevision: 1, RecipeName: "Chili"},
		{Date: "2026-12-02", SlotName: "lunch", Mode: "fixed", Quantity: "2", HouseholdQuantity: "4", RecipeID: "chili", RecipeRevision: 1, RecipeName: "Chili", LeftoverSourceDate: "2026-12-01", LeftoverSourceSlot: "dinner"},
		{Date: "2026-12-03", SlotName: "lunch", Quantity: "2", HouseholdQuantity: "4", RecipeID: "chili", RecipeRevision: 1, RecipeName: "Chili", LeftoverSourceDate: "2026-12-01", LeftoverSourceSlot: "dinner"},
		{Date: "2026-12-02", SlotName: "dinner", RecipeID: "stew", RecipeRevision: 1, Locked: true},
		{Date: "2026-12-04", SlotName: "lunch", RecipeID: "chili", RecipeRevision: 1, Locked: true},
	}, Unresolved: []Unresolved{
		{Date: "2026-12-02", SlotName: "lunch", Code: "selected_recipe_ineligible"},
		{Date: "2026-12-04", SlotName: "lunch", Code: "locked_recipe_ineligible"},
	}}
}

func dependentSwapRequest(choices ...DependentChoice) SwapRequest {
	return SwapRequest{Date: "2026-12-01", SlotName: "dinner", ReplacementID: "soup", ReplacementName: "Soup", ReplacementRevision: 3, DependentChoices: choices}
}
