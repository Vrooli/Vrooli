package nutrition

import (
	"context"
	"testing"
	"time"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/nutrients"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/routine"
)

func TestPlanTargetFitsKeepUnknownAndPartialEvidenceDistinct(t *testing.T) {
	bound := func(value string) decimalx.Decimal {
		t.Helper()
		got, err := decimalx.Parse(value)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	target := Target{NutrientID: "protein", Lower: bound("10"), Upper: bound("20"), Enforcement: "required"}
	fact := func(amount string) contributor {
		return contributor{label: "Measured meal", values: map[string]measuredNutrient{
			"protein": {unit: "g", amount: bound(amount), source: CoverageSource{Kind: string(catalog.EvidenceSource)}},
		}}
	}

	for _, tc := range []struct {
		name      string
		facts     []contributor
		known     string
		complete  bool
		status    EvaluationStatus
		dayStatus string
	}{
		{name: "no evidence", facts: nil, known: "unknown", status: Unknown, dayStatus: "incomplete"},
		{name: "partial and under minimum", facts: []contributor{fact("5"), {label: "Unresolved ingredient", gap: "quantity unknown"}}, known: "5", status: Unknown, dayStatus: "incomplete"},
		{name: "partial within bounds", facts: []contributor{fact("15"), {label: "Unresolved ingredient", gap: "quantity unknown"}}, known: "15", status: Unknown, dayStatus: "incomplete"},
		{name: "partial but confirmed over maximum", facts: []contributor{fact("21"), {label: "Unresolved ingredient", gap: "quantity unknown"}}, known: "21", status: Fail, dayStatus: "required_conflict"},
		{name: "complete below minimum", facts: []contributor{fact("9")}, known: "9", complete: true, status: Fail, dayStatus: "required_conflict"},
		{name: "complete within bounds", facts: []contributor{fact("15")}, known: "15", complete: true, status: Pass, dayStatus: "within_bounds"},
		{name: "complete above maximum", facts: []contributor{fact("21")}, known: "21", complete: true, status: Fail, dayStatus: "required_conflict"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fit := planDayFit("2026-12-01", tc.facts, []Target{target})
			got := fit.Targets[0]
			if fit.Status != tc.dayStatus || got.Status != tc.status || got.Known != tc.known || got.Complete != tc.complete {
				t.Fatalf("day fit = %#v, want day=%q target status=%q known=%q complete=%v", fit, tc.dayStatus, tc.status, tc.known, tc.complete)
			}
		})
	}
}

func TestPlanTargetHelpersKeepUnregisteredNutrientsInspectable(t *testing.T) {
	facts := []contributor{{label: "Imported nutrient", values: map[string]measuredNutrient{
		"custom_marker": {unit: "mg", amount: decimalx.KnownInt(3)},
	}}}
	if got := targetUnit(facts, "custom_marker"); got != "mg" {
		t.Fatalf("custom nutrient unit = %q", got)
	}
	if _, ok := nutrients.Lookup("custom_marker"); ok {
		t.Fatal("custom nutrient unexpectedly registered")
	}
	parts := targetVector(facts, []Target{{NutrientID: "custom_marker"}})
	if len(parts) != 1 || parts[0].known.String() != "0" || parts[0].measured != 0 {
		t.Fatalf("unregistered nutrient must not enter optimization arithmetic: %#v", parts)
	}
	if hasScoredTarget([]Target{{Enforcement: "informational"}}) || !hasScoredTarget([]Target{{Enforcement: "preferred"}}) {
		t.Fatal("target scoring must skip informational targets and include preferred targets")
	}
}

type planTargetRepoStub []Target

func (r planTargetRepoStub) Create(context.Context, Target) (Target, error) {
	panic("unexpected Create")
}
func (r planTargetRepoStub) EnsurePlannedTargets(context.Context, string, []Target) (int64, error) {
	panic("unexpected EnsurePlannedTargets")
}
func (r planTargetRepoStub) List(context.Context, string) ([]Target, error) { return []Target(r), nil }
func (r planTargetRepoStub) Get(context.Context, string, string, int64) (Target, error) {
	panic("unexpected Get")
}

type planRoutineRepoStub []routine.Template

func (r planRoutineRepoStub) Create(context.Context, routine.Template) (routine.Template, error) {
	panic("unexpected Create")
}
func (r planRoutineRepoStub) List(context.Context, string) ([]routine.Template, error) {
	return []routine.Template(r), nil
}
func (r planRoutineRepoStub) Get(context.Context, string, string, int64) (routine.Template, error) {
	panic("unexpected Get")
}
func (r planRoutineRepoStub) Update(context.Context, routine.UpdateInput) (routine.Template, error) {
	panic("unexpected Update")
}

func TestFitPlanReportsUnknownOpenSlotWithPinnedTargetScope(t *testing.T) {
	date, err := time.Parse(LocalDateLayout, "2026-12-01")
	if err != nil {
		t.Fatal(err)
	}
	target := Target{ID: "protein-day", Revision: 1, NutrientID: "protein", Lower: decimalx.KnownInt(10), Upper: decimalx.KnownInt(20),
		Period: "local_day", Scope: "planned_day", Enforcement: "required", Active: true, EffectiveFrom: date}
	service := CoverageService{Targets: planTargetRepoStub{target}, Routines: planRoutineRepoStub{}}
	draft := &planning.Draft{Occurrences: []planning.Occurrence{{Date: "2026-12-01", SlotName: "breakfast", Reason: "Choose a meal"}}}
	days, reference, err := service.FitPlan(context.Background(), "workspace", draft, nil, "2026-12-01")
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 1 || days[0].Status != "incomplete" || days[0].Targets[0].Status != Unknown || days[0].Targets[0].Known != "unknown" || days[0].Targets[0].Complete {
		t.Fatalf("open slot fit = %#v", days)
	}
	if reference == "" || days[0].Date != "2026-12-01" {
		t.Fatalf("fit reference/date missing: reference=%q days=%#v", reference, days)
	}
}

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
	wideMenu := make([]targetChoice, 17)
	for i := range wideMenu {
		wideMenu[i] = low
	}
	_, outcome = searchTargetDay(fixed, [][]targetChoice{wideMenu, wideMenu, wideMenu}, targets, func() bool { return false })
	if outcome != searchBounded {
		t.Fatalf("beam pruning early combinations must prevent an infeasibility proof, got %q", outcome)
	}
}

// [REQ:PLAN-001]
func TestTargetSearchDoesNotAddVarietyWhenNoPenaltyIsConfigured(t *testing.T) {
	target := Target{NutrientID: "protein", Lower: decimalx.KnownInt(30), Upper: decimalx.KnownInt(40), Enforcement: "required"}
	makeChoice := func(id string, grams int64) targetChoice {
		facts := []contributor{{label: id, values: map[string]measuredNutrient{
			"protein": {unit: "g", amount: decimalx.KnownInt(grams), source: CoverageSource{Kind: string(catalog.EvidenceSource)}},
		}}}
		return targetChoice{
			PlanMealChoice: PlanMealChoice{Meal: planning.Occurrence{RecipeID: id}, Rank: 0},
			facts:          facts, vector: targetVector(facts, []Target{target}),
		}
	}
	shared, alternate := makeChoice("tofu-main", 20), makeChoice("lentil-main", 15)
	best, outcome := searchTargetDay(nil, [][]targetChoice{{shared, alternate}, {shared, alternate}}, []Target{target}, func() bool { return false })
	if outcome != "" || len(best) != 2 || best[0].Meal.RecipeID != best[1].Meal.RecipeID {
		t.Fatalf("zero variety weight should leave equal-quality recipe repetition unpenalized: choices=%+v outcome=%q", best, outcome)
	}
}

func TestTargetSearchAppliesConfiguredVarietyPenaltyToRepeatedMeals(t *testing.T) {
	target := Target{NutrientID: "protein", Lower: decimalx.KnownInt(30), Upper: decimalx.KnownInt(40), Enforcement: "required"}
	makeChoice := func(id string, grams int64, rank float64) targetChoice {
		facts := []contributor{{label: id, values: map[string]measuredNutrient{
			"protein": {unit: "g", amount: decimalx.KnownInt(grams), source: CoverageSource{Kind: string(catalog.EvidenceSource)}},
		}}}
		return targetChoice{
			PlanMealChoice: PlanMealChoice{Meal: planning.Occurrence{RecipeID: id}, Rank: rank, RepeatPenalty: 0.5},
			facts:          facts, vector: targetVector(facts, []Target{target}),
		}
	}
	quick, alternate := makeChoice("quick-main", 20, 0), makeChoice("alternate-main", 15, 0.2)
	best, outcome := searchTargetDay(nil, [][]targetChoice{{quick, alternate}, {quick, alternate}}, []Target{target}, func() bool { return false })
	if outcome != "" || len(best) != 2 || best[0].Meal.RecipeID == best[1].Meal.RecipeID {
		t.Fatalf("configured variety penalty should outweigh this small objective gap while keeping the target: choices=%+v outcome=%q", best, outcome)
	}
}

// [REQ:PLAN-001] Energy and protein bounds are simultaneous hard targets.
// A candidate that repairs only one must not outrank a feasible pair.
func TestTargetSearchFitsCaloriesAndProteinTogether(t *testing.T) {
	targets := []Target{
		{NutrientID: "energy_kcal", Lower: decimalx.KnownInt(500), Upper: decimalx.KnownInt(700), Enforcement: "required"},
		{NutrientID: "protein", Lower: decimalx.KnownInt(30), Upper: decimalx.KnownInt(45), Enforcement: "required"},
	}
	choice := func(id string, kcal, protein int64) targetChoice {
		facts := []contributor{{label: id, values: map[string]measuredNutrient{
			"energy_kcal": {unit: "kcal", amount: decimalx.KnownInt(kcal), source: CoverageSource{Kind: string(catalog.EvidenceSource)}},
			"protein":     {unit: "g", amount: decimalx.KnownInt(protein), source: CoverageSource{Kind: string(catalog.EvidenceSource)}},
		}}}
		return targetChoice{PlanMealChoice: PlanMealChoice{Meal: planning.Occurrence{RecipeID: id}}, facts: facts, vector: targetVector(facts, targets)}
	}
	// The first slot's tempting option reaches the calorie lower bound, while
	// the second reaches protein. The balanced pair is the only feasible one.
	menus := [][]targetChoice{{choice("calorie-heavy", 450, 5), choice("balanced-a", 250, 18)}, {choice("protein-only", 50, 35), choice("balanced-b", 250, 18)}}
	best, outcome := searchTargetDay(nil, menus, targets, func() bool { return false })
	if outcome != "" || len(best) != 2 || best[0].Meal.RecipeID != "balanced-a" || best[1].Meal.RecipeID != "balanced-b" {
		t.Fatalf("joint fit = %#v, outcome %q", best, outcome)
	}
	fit := planDayFit("2026-12-01", append(best[0].facts, best[1].facts...), targets)
	if fit.Status != "within_bounds" || fit.Targets[0].Known != "500" || fit.Targets[1].Known != "36" {
		t.Fatalf("independent totals should satisfy both goals: %#v", fit)
	}
}

// [REQ:PLAN-001]
func TestTargetSearchAccumulatesPenaltyForEveryPriorOccurrence(t *testing.T) {
	state := targetSearchState{
		choices: []targetChoice{
			{PlanMealChoice: PlanMealChoice{Meal: planning.Occurrence{RecipeID: "same"}}},
			{PlanMealChoice: PlanMealChoice{Meal: planning.Occurrence{RecipeID: "same"}}},
		},
		rank: targetSearchRank{},
	}
	choice := targetChoice{PlanMealChoice: PlanMealChoice{
		Meal: planning.Occurrence{RecipeID: "same"}, Rank: 0.1, RepeatPenalty: 0.5,
	}}
	got := extendTargetState(state, choice, nil, false)
	if got.rank.objective < 1.099999 || got.rank.objective > 1.100001 {
		t.Fatalf("third use should include the penalty for both previous occurrences: rank=%+v", got.rank)
	}
}
