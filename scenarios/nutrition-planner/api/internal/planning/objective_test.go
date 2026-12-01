package planning

import "testing"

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

func TestEvaluatePlanKeepsUnknownMetricsIncomplete(t *testing.T) {
	evaluation, err := EvaluatePlan(Draft{Occurrences: []Occurrence{{Date: "2026-09-21", RecipeID: "known"}, {Date: "2026-09-22", RecipeID: "unknown"}}}, map[string]Losses{"known": {Cost: 0.2, Effort: 0.5, Repetition: 0.9}}, ObjectiveWeights{Cost: 55, Effort: 70, Variety: 35})
	if err != nil {
		t.Fatal(err)
	}
	if evaluation.Complete || len(evaluation.UnresolvedSlots) != 1 || evaluation.UnresolvedSlots[0] != "2026-09-22" {
		t.Fatalf("evaluation=%#v", evaluation)
	}
}

func TestGeneratePublishesObjectiveVersion(t *testing.T) {
	draft := Generate(GenerateInput{Seed: 1, Slots: []Slot{{Date: "2026-09-21"}}, Candidates: []Candidate{{ID: "a", Eligible: true, Cost: 0.2}}, CostWeight: 1})
	if draft.ObjectiveVersion != ObjectiveVersion {
		t.Fatalf("draft=%#v", draft)
	}
}
