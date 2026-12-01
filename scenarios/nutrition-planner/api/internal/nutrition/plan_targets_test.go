package nutrition

import (
	"testing"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/planning"
)

func TestTargetSearchDistinguishesConfirmedExcessFromMissingEvidence(t *testing.T) {
	required := Target{NutrientID: "protein", Lower: decimalx.KnownInt(30), Upper: decimalx.KnownInt(40), Enforcement: "required"}
	evidence := func(name string, grams int64) contributor {
		return contributor{label: name, values: map[string]measuredNutrient{
			"protein": {unit: "g", amount: decimalx.KnownInt(grams), source: CoverageSource{Kind: string(catalog.EvidenceSource)}},
		}}
	}
	targets := []Target{required}
	choice := func(fact contributor) targetChoice {
		facts := []contributor{fact}
		return targetChoice{
			PlanMealChoice: PlanMealChoice{Meal: planning.Occurrence{RecipeID: fact.label}},
			facts:          facts,
			vector:         targetVector(facts, targets),
		}
	}
	fixed := []contributor{evidence("Breakfast", 10)}
	noEvidence := contributor{label: "Unverified lunch", gap: "no pinned food evidence"}
	excess := choice(evidence("Protein-rich lunch", 25))
	fits := choice(evidence("Eligible lunch", 12))
	options := [][]targetChoice{{excess, choice(noEvidence), fits}, {choice(evidence("Dinner", 10))}}

	best, outcome := searchTargetDay(fixed, options, targets, func() bool { return false })
	if outcome != "" || best[0].Meal.RecipeID != fits.Meal.RecipeID {
		t.Fatalf("candidate choices %#v, search outcome %q", best, outcome)
	}
	totalKnown := append(fixed, excess.facts...)
	totalKnown = append(totalKnown, evidence("Dinner", 10), noEvidence)
	day := planDayFit("2026-12-01", totalKnown, targets)
	if day.Status != "required_conflict" || day.Targets[0].Known != "45" || day.Targets[0].Complete {
		t.Fatalf("known excess must remain a conflict with missing evidence: %#v", day)
	}
	required.Upper = decimalx.Unknown
	day = planDayFit("2026-12-01", totalKnown, []Target{required})
	if day.Status != "incomplete" || day.Targets[0].Status != Pass || day.Targets[0].Complete {
		t.Fatalf("a met minimum must preserve incomplete day evidence: %#v", day)
	}
	preferred := Target{NutrientID: "protein", Upper: decimalx.KnownInt(40), Enforcement: "preferred"}
	day = planDayFit("2026-12-01", totalKnown, []Target{preferred, required})
	if day.Status != "incomplete" || day.Targets[0].Status != Fail || day.Targets[1].Status != Pass {
		t.Fatalf("an unmet preferred bound must preserve incomplete day evidence: %#v", day)
	}

	// After two final combinations, a timeout should retain a verified fit
	// found before the cutoff instead of reverting to the original meal.
	checks := 0
	best, outcome = searchTargetDay([]contributor{fixed[0], evidence("Dinner", 10)}, [][]targetChoice{{excess, fits, choice(noEvidence)}}, targets, func() bool {
		checks++
		return checks > 2
	})
	if outcome != searchTimedOut || best[0].Meal.RecipeID != fits.Meal.RecipeID {
		t.Fatalf("timed-out candidate choices %#v, outcome %q", best, outcome)
	}

	low := choice(evidence("Light plate", 1))
	menu := []targetChoice{low, low, low, low, low}
	_, outcome = searchTargetDay(fixed, [][]targetChoice{menu, menu}, targets, func() bool { return false })
	if outcome != searchInfeasible {
		t.Fatalf("expected proof after evaluating every final combination, got %q", outcome)
	}
	_, outcome = searchTargetDay(fixed, [][]targetChoice{menu, menu, menu}, targets, func() bool { return false })
	if outcome != searchBounded {
		t.Fatalf("pruning early combinations must prevent a proof, got %q", outcome)
	}
}
