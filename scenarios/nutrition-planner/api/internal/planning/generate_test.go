package planning

import (
	"encoding/json"
	"testing"
)

func TestGenerateIsDeterministicAndPreservesLocks(t *testing.T) {
	in := GenerateInput{Seed: 7, Slots: []Slot{{Date: "2026-09-21", Locked: true, RecipeID: "locked"}, {Date: "2026-09-22"}, {Date: "2026-09-23"}}, Candidates: []Candidate{{ID: "locked", Name: "Locked", Eligible: true, Cost: 3}, {ID: "a", Name: "A", Eligible: true, Cost: 1}, {ID: "b", Name: "B", Eligible: true, Cost: 2}}, CostWeight: 1, InputReferences: []string{"profile:4"}}
	one, two := Generate(in), Generate(in)
	if len(one.Occurrences) != 3 || one.Occurrences[0].RecipeID != "locked" {
		t.Fatalf("draft=%#v", one)
	}
	if one.Occurrences[1].RecipeID != two.Occurrences[1].RecipeID || one.RunID != two.RunID {
		t.Fatalf("non-deterministic %#v %#v", one, two)
	}
}

func TestSeedVariesOnlyEquivalentTopCandidates(t *testing.T) {
	in := GenerateInput{
		Slots: []Slot{{Date: "2026-09-21"}}, CostWeight: 1,
		Candidates: []Candidate{{ID: "a", Eligible: true}, {ID: "b", Eligible: true}},
	}
	for _, test := range []struct {
		seed int64
		want string
	}{{0, "a"}, {1, "b"}, {-1, "b"}, {2, "a"}} {
		in.Seed = test.seed
		first := Generate(in)
		in.Candidates[0], in.Candidates[1] = in.Candidates[1], in.Candidates[0]
		second := Generate(in)
		in.Candidates[0], in.Candidates[1] = in.Candidates[1], in.Candidates[0]
		if first.Occurrences[0].RecipeID != test.want || second.Occurrences[0] != first.Occurrences[0] {
			t.Errorf("seed %d picked %q and %q, want %q", test.seed, first.Occurrences[0].RecipeID, second.Occurrences[0].RecipeID, test.want)
		}
		if first.ObjectiveVersion != ObjectiveVersion || first.Evaluation.ObjectiveVersion != first.ObjectiveVersion {
			t.Errorf("seed %d missing updated objective provenance: %+v", test.seed, first)
		}
	}
	in.Candidates[1].PreferenceRank = ReportedEffortRank
	in.Seed = 1
	if got := Generate(in).Occurrences[0].RecipeID; got != "a" {
		t.Errorf("seed varied the learned preference tie-break, picked %q", got)
	}
}

func TestGenerateNoCandidateExplainsUnresolvedSlot(t *testing.T) {
	draft := Generate(GenerateInput{Slots: []Slot{{Date: "2026-09-21", SlotName: "lunch"}}, Candidates: []Candidate{{ID: "blocked", Eligible: false}}})
	if len(draft.Unresolved) != 1 || draft.Unresolved[0].Code != "no_eligible_meal" || draft.Unresolved[0].SlotName != "lunch" {
		t.Fatalf("draft=%#v", draft)
	}
}

func TestGenerateRetainsLockedOccurrenceWhenCurrentEligibilityNeedsReview(t *testing.T) {
	draft := Generate(GenerateInput{
		Slots:      []Slot{{Date: "2026-09-21", SlotName: "breakfast", Mode: "fixed", Quantity: "1", Locked: true, RecipeID: "oats"}},
		Candidates: []Candidate{{ID: "oats", Name: "Cinnamon pear oats", Eligible: false}},
	})
	if len(draft.Occurrences) != 1 {
		t.Fatalf("locked anchor was dropped from preview: %#v", draft)
	}
	got := draft.Occurrences[0]
	if got.Date != "2026-09-21" || got.SlotName != "breakfast" || got.RecipeID != "oats" || got.RecipeName != "Cinnamon pear oats" || !got.Locked {
		t.Fatalf("locked anchor identity was not retained: %#v", got)
	}
	if len(draft.Unresolved) != 1 || draft.Unresolved[0].Code != "locked_recipe_ineligible" || draft.Unresolved[0].SlotName != "breakfast" || draft.Unresolved[0].CandidateIDs[0] != "oats" {
		t.Fatalf("ineligible locked anchor must remain visibly unresolved: %#v", draft.Unresolved)
	}
}

func TestGenerateSerializesEmptyCollectionsAsArrays(t *testing.T) {
	draft := Generate(GenerateInput{Candidates: []Candidate{{ID: "meal", Eligible: true}}})
	raw, err := json.Marshal(draft)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"occurrences", "unresolved", "inputReferences"} {
		if got := string(fields[name]); got != "[]" {
			t.Errorf("%s = %s, want [] in generated plan JSON", name, got)
		}
	}
}

func TestGeneratePreservesConfigurableMealSlotMetadata(t *testing.T) {
	draft := Generate(GenerateInput{
		Slots:      []Slot{{Date: "2026-09-21", SlotName: "breakfast", Mode: "flexible", Quantity: "1.5"}},
		Candidates: []Candidate{{ID: "oats", Name: "Oats", Eligible: true}},
	})
	if len(draft.Occurrences) != 1 {
		t.Fatalf("draft=%#v", draft)
	}
	got := draft.Occurrences[0]
	if got.SlotName != "breakfast" || got.Mode != "flexible" || got.Quantity != "1.5" {
		t.Fatalf("occurrence metadata=%#v", got)
	}
}

func TestGenerateLeavesOpenAndSocialSlotsUserControlled(t *testing.T) {
	draft := Generate(GenerateInput{Slots: []Slot{{Date: "2026-09-21", SlotName: "lunch", Mode: "open"}, {Date: "2026-09-22", SlotName: "dinner", Mode: "social"}}, Candidates: []Candidate{{ID: "meal", Name: "Meal", Eligible: true}}})
	if len(draft.Occurrences) != 2 || draft.Occurrences[0].RecipeID != "" || draft.Occurrences[1].RecipeID != "" {
		t.Fatalf("open slots were filled: %#v", draft)
	}
	if len(draft.Unresolved) != 0 {
		t.Fatalf("open slots should not be unresolved: %#v", draft.Unresolved)
	}
}

func TestGenerateUsesSlotMismatchAsASuggestionAndPreservesExplicitLocks(t *testing.T) {
	draft := Generate(GenerateInput{
		Slots: []Slot{
			{Date: "2026-09-21", SlotName: "dinner"},
			{Date: "2026-09-22", SlotName: "dinner", Locked: true, RecipeID: "oats"},
		},
		Candidates: []Candidate{{ID: "oats", Name: "Cinnamon pear oats", Eligible: true, MealSlots: []string{"breakfast"}}},
	})
	if len(draft.Unresolved) != 0 || len(draft.Occurrences) != 2 || draft.Occurrences[0].RecipeID != "oats" {
		t.Fatalf("a breakfast suggestion should remain available for dinner: %#v", draft)
	}
	if !draft.Occurrences[1].Locked || draft.Occurrences[1].RecipeID != "oats" {
		t.Fatalf("explicit lock changed: %#v", draft.Occurrences)
	}
}

func TestGenerateAppliesDirectionalMealSlotPairPreferences(t *testing.T) {
	frequencies := map[MealSlotPair]int{
		{SuggestedSlot: "breakfast", TargetSlot: "dinner"}: 1,
		{SuggestedSlot: "dinner", TargetSlot: "breakfast"}: 3,
	}
	breakfastDinner := Generate(GenerateInput{
		Slots: []Slot{{Date: "2026-09-21", SlotName: "dinner"}},
		Candidates: []Candidate{
			{ID: "oats", Name: "Oats", Eligible: true, MealSlots: []string{"breakfast"}},
			{ID: "stew", Name: "Stew", Eligible: true, MealSlots: []string{"dinner"}},
		},
		SlotFrequencies: frequencies,
	})
	if got := breakfastDinner.Occurrences[0].RecipeID; got != "stew" {
		t.Fatalf("rarely serving breakfast recipes at dinner should affect ranking, got %q", got)
	}
	if got, want := MealSlotMismatchPenalty([]string{"breakfast"}, "dinner", frequencies), SlotMismatchPenalty(1); got != want {
		t.Fatalf("breakfast→dinner penalty = %v, want %v", got, want)
	}
	if got, want := MealSlotMismatchPenalty([]string{"dinner"}, "breakfast", frequencies), SlotMismatchPenalty(3); got != want {
		t.Fatalf("dinner→breakfast penalty = %v, want %v", got, want)
	}
}
