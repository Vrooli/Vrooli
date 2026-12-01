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

	best, limited := searchTargetDay(fixed, options, targets)
	if limited || best[0].Meal.RecipeID != fits.Meal.RecipeID {
		t.Fatalf("candidate choices %#v, search limited %t", best, limited)
	}
	totalKnown := append(fixed, excess.facts...)
	totalKnown = append(totalKnown, evidence("Dinner", 10), noEvidence)
	day := planDayFit("2026-12-01", totalKnown, targets, false)
	if day.Status != "required_conflict" || day.Targets[0].Known != "45" || day.Targets[0].Complete {
		t.Fatalf("known excess must remain a conflict with missing evidence: %#v", day)
	}
	required.Upper = decimalx.Unknown
	day = planDayFit("2026-12-01", totalKnown, []Target{required}, false)
	if day.Status != "incomplete" || day.Targets[0].Status != Pass || day.Targets[0].Complete {
		t.Fatalf("a met minimum must preserve incomplete day evidence: %#v", day)
	}
}
