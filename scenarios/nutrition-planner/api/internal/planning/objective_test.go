package planning

import (
	"reflect"
	"testing"
)

func TestEffortReportsBreakTiesAfterObjectiveAndRotation(t *testing.T) {
	candidates := []Candidate{
		{ID: "feedback", Eligible: true, Cost: .2, PreferenceRank: ReportedEffortRank},
		{ID: "no-feedback", Eligible: true, Cost: .3},
		{ID: "rotation", Eligible: true, Cost: .3, PreferenceRank: RotationPreferenceRank},
		{ID: "required-exclusion", Cost: 0, PreferenceRank: RotationPreferenceRank},
	}
	weighted, err := RankCandidates(candidates, ObjectiveWeights{Cost: 1})
	if err != nil || len(weighted) != 3 || weighted[0].Candidate.ID != "feedback" {
		t.Fatalf("expected the configured cost score to take precedence, got %+v (%v)", weighted, err)
	}
	tied, err := RankCandidates(candidates, ObjectiveWeights{})
	if err != nil || len(tied) != 3 || tied[0].Candidate.ID != "rotation" || tied[1].Candidate.ID != "no-feedback" || tied[2].Candidate.ID != "feedback" {
		t.Fatalf("expected rotation first and reported effort last in equal scores, got %+v (%v)", tied, err)
	}
}

func TestLessOftenPreferenceIsAConservativeTieBreak(t *testing.T) {
	candidates := []Candidate{
		{ID: "less-often", Eligible: true, Cost: .2, PreferenceRank: LessOftenRank},
		{ID: "ordinary", Eligible: true, Cost: .2},
		{ID: "better-fit", Eligible: true, Cost: .1, PreferenceRank: LessOftenRank},
	}
	ranked, err := RankCandidates(candidates, ObjectiveWeights{Cost: 1})
	if err != nil || len(ranked) != 3 || ranked[0].Candidate.ID != "better-fit" || ranked[1].Candidate.ID != "ordinary" || ranked[2].Candidate.ID != "less-often" {
		t.Fatalf("less-often should break equal scores only, not override the better objective score: %+v (%v)", ranked, err)
	}
}

func TestNeutralRankingIgnoresWeightsAndFiltersIneligibleMeals(t *testing.T) {
	ranked, err := RankCandidates([]Candidate{
		{ID: "blocked", Cost: 0},
		{ID: "a", Eligible: true, Cost: 1, Effort: 1, Repetition: 1},
		{ID: "b", Eligible: true},
	}, ObjectiveWeights{})
	if err != nil || len(ranked) != 2 || ranked[0].Candidate.ID != "a" || ranked[0].Score != 0 || ranked[1].Score != 0 {
		t.Fatalf("expected eligible meals to tie without preference weights, got %+v (%v)", ranked, err)
	}
}

func TestScoreMatchesFIX10BalancedWeights(t *testing.T) {
	a, err := Score(Losses{Cost: 0.2, Effort: 0.5, Repetition: 0.9}, ObjectiveWeights{Cost: 55, Effort: 70, Variety: 35})
	if err != nil {
		t.Fatal(err)
	}
	b, err := Score(Losses{Cost: 0.5, Effort: 0.2, Repetition: 0.1}, ObjectiveWeights{Cost: 55, Effort: 70, Variety: 35})
	if err != nil {
		t.Fatal(err)
	}
	if a != 0.484375 || b != 0.28125 || b >= a {
		t.Fatalf("A=%v B=%v", a, b)
	}
	if save, _ := Score(Losses{Cost: 0.2, Effort: 0.5, Repetition: 0.9}, ObjectiveWeights{Cost: 100, Effort: 40, Variety: 20}); save != 0.3625 {
		t.Fatalf("save-more A=%v", save)
	}
	if save, _ := Score(Losses{Cost: 0.5, Effort: 0.2, Repetition: 0.1}, ObjectiveWeights{Cost: 100, Effort: 40, Variety: 20}); save != 0.375 {
		t.Fatalf("save-more B=%v", save)
	}
}

func TestFIX10PrioritiesRankCandidatesInTheWholeWeekGenerator(t *testing.T) {
	candidates := []Candidate{
		{ID: "familiar-bowl", Name: "Familiar bowl A", Eligible: true, Cost: .2, Effort: .5, Repetition: .9},
		{ID: "new-salad", Name: "New salad B", Eligible: true, Cost: .5, Effort: .2, Repetition: .1},
	}
	for _, test := range []struct {
		name    string
		weights ObjectiveWeights
		want    string
	}{
		{name: "balanced", weights: ObjectiveWeights{Cost: 55, Effort: 70, Variety: 35}, want: "new-salad"},
		{name: "save more", weights: ObjectiveWeights{Cost: 100, Effort: 40, Variety: 20}, want: "familiar-bowl"},
	} {
		t.Run(test.name, func(t *testing.T) {
			ranked, err := RankCandidates(candidates, test.weights)
			if err != nil || len(ranked) != 2 || ranked[0].Candidate.ID != test.want {
				t.Fatalf("ranked=%+v, err=%v; first candidate should be %q", ranked, err, test.want)
			}
			draft := Generate(GenerateInput{
				Seed:       17,
				Slots:      []Slot{{Date: "2026-12-08", SlotName: "dinner", Mode: "flexible", Quantity: "1"}},
				Candidates: candidates,
				CostWeight: test.weights.Cost, EffortWeight: test.weights.Effort,
				RepetitionWeight: test.weights.Variety,
			})
			if len(draft.Occurrences) != 1 || draft.Occurrences[0].RecipeID != test.want {
				t.Fatalf("generated=%+v; first candidate should be %q", draft, test.want)
			}
		})
	}
}

// [REQ:PLAN-001]
func TestGenerateTreatsRepeatedMealsAsAWeightedPreference(t *testing.T) {
	candidates := []Candidate{
		{ID: "easy-favorite", Name: "Easy favorite", Eligible: true, Cost: .1, Effort: .1, Repetition: .9},
		{ID: "varied-option", Name: "Varied option", Eligible: true, Cost: .6, Effort: .6, Repetition: .1},
	}
	slots := []Slot{
		{Date: "2026-12-08", SlotName: "lunch", Mode: "flexible", Quantity: "1"},
		{Date: "2026-12-09", SlotName: "lunch", Mode: "flexible", Quantity: "1"},
	}
	withoutVariety := Generate(GenerateInput{Slots: slots, Candidates: candidates, CostWeight: 1, EffortWeight: 1})
	if len(withoutVariety.Occurrences) != 2 || withoutVariety.Occurrences[0].RecipeID != "easy-favorite" || withoutVariety.Occurrences[1].RecipeID != "easy-favorite" {
		t.Fatalf("zero variety weight should allow the lower cost/effort recipe to repeat: %+v", withoutVariety.Occurrences)
	}
	withVariety := Generate(GenerateInput{Slots: slots, Candidates: candidates, CostWeight: 1, EffortWeight: 1, RepetitionWeight: 1})
	if len(withVariety.Occurrences) != 2 || withVariety.Occurrences[0].RecipeID != "easy-favorite" || withVariety.Occurrences[1].RecipeID != "varied-option" {
		t.Fatalf("positive variety weight should trade off the second repeat against cost and effort: %+v", withVariety.Occurrences)
	}
}

func TestGenerateDraftIsIdenticalForSameSnapshotDespiteCandidateOrder(t *testing.T) {
	input := GenerateInput{
		Seed:  42,
		Slots: []Slot{{Date: "2026-12-08", SlotName: "breakfast"}, {Date: "2026-12-08", SlotName: "lunch"}, {Date: "2026-12-09", SlotName: "dinner"}},
		Candidates: []Candidate{
			{ID: "a", Name: "Meal A", Eligible: true, Cost: .2, Effort: .3},
			{ID: "b", Name: "Meal B", Eligible: true, Cost: .2, Effort: .3},
			{ID: "excluded", Name: "Excluded", Eligible: false},
		},
		CostWeight: 1, EffortWeight: 1,
		InputReferences: []string{"profile:3", "recipe:a:2", "recipe:b:1"},
	}
	want := Generate(input)
	input.Candidates[0], input.Candidates[1] = input.Candidates[1], input.Candidates[0]
	got := Generate(input)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("candidate ordering changed the draft for the same input snapshot: got=%+v want=%+v", got, want)
	}
}

func TestEvaluatePlanKeepsUnknownMetricsIncomplete(t *testing.T) {
	evaluation, err := EvaluatePlan(Draft{Occurrences: []Occurrence{{Date: "2026-09-21", RecipeID: "known"}, {Date: "2026-09-22", RecipeID: "unknown"}}}, map[string]Losses{"known": {Cost: 0.2, Effort: 0.5, Repetition: 0.9}}, ObjectiveWeights{Cost: 55, Effort: 70, Variety: 35})
	if err != nil {
		t.Fatal(err)
	}
	if evaluation.Complete || len(evaluation.UnresolvedSlots) != 1 || evaluation.UnresolvedSlots[0] != "2026-09-22" {
		t.Fatalf("evaluation=%#v", evaluation)
	}
}

// [REQ:PLAN-001]
func TestEvaluatePlanScoreIncludesWeightedRepeatedOccurrences(t *testing.T) {
	draft := Draft{Occurrences: []Occurrence{
		{Date: "2026-12-08", SlotName: "lunch", RecipeID: "easy"},
		{Date: "2026-12-09", SlotName: "lunch", RecipeID: "easy"},
		{Date: "2026-12-10", SlotName: "lunch", RecipeID: "varied"},
	}}
	metrics := map[string]Losses{
		"easy":   {Cost: .1, Effort: .1, Repetition: .9},
		"varied": {Cost: .6, Effort: .6, Repetition: .1},
	}
	evaluation, err := EvaluatePlan(draft, metrics, ObjectiveWeights{Cost: 1, Effort: 1, Variety: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !evaluation.Complete || evaluation.ObjectiveVersion != ObjectiveVersion || evaluation.Score < .499999 || evaluation.Score > .500001 {
		t.Fatalf("reported score should include the same repeat penalty as generation: %+v", evaluation)
	}
}

func TestGeneratePublishesObjectiveVersion(t *testing.T) {
	draft := Generate(GenerateInput{Seed: 1, Slots: []Slot{{Date: "2026-09-21"}}, Candidates: []Candidate{{ID: "a", Eligible: true, Cost: 0.2}}, CostWeight: 1})
	if draft.ObjectiveVersion != ObjectiveVersion {
		t.Fatalf("draft=%#v", draft)
	}
}
