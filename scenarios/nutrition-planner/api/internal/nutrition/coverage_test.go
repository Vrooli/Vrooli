package nutrition

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"
	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/routine"
	"nutrition-planner/internal/supplement"
)

func TestPopulationMeanEstimateDoesNotCountAsKnownNutrient(t *testing.T) {
	facts := []contributor{{
		label: "Iodized table salt",
		values: map[string]measuredNutrient{
			"iodine": {
				unit: "ug", amount: decimalx.KnownInt(52),
				source: CoverageSource{Kind: string(catalog.EvidenceEstimate), Reference: "USDA iodine population mean"},
			},
		},
	}}
	info := &CoverageNutrient{}
	result, measured, gaps := measureNutrient(facts, "iodine", "ug", info)
	if measured != 0 || gaps != 1 || result.Known.String() != "0" || result.Complete {
		t.Fatalf("population average should remain unresolved, result=%+v measured=%d gaps=%d", result, measured, gaps)
	}
	if len(info.Unresolved) != 1 || info.Unresolved[0] != "Iodized table salt: only an estimate or an unspecified source is available" {
		t.Fatalf("population mean should explain why it is not counted: %+v", info.Unresolved)
	}
}

// [REQ:SYS-006]
func TestDailyCoverageUsesPinnedQuantitiesAndReplacesOnlyTheLoggedSlot(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{Schema(), planning.Schema(), catalog.Schema(), recipe.Schema(), routine.Schema(), supplement.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	const date = "2026-11-30"
	day, _ := time.Parse(LocalDateLayout, date)
	clock := schedule.System()
	s := CoverageService{
		Recipes: recipe.NewService(recipe.NewSQLiteRepository(db, clock)),
		Catalog: catalog.NewSQLiteRepository(db, clock), Targets: NewSQLiteTargetRepository(db, clock),
		Intakes: NewSQLiteIntakeRepository(db, clock), MealIntakes: NewMealIntakeRepository(db),
		Routines: routine.NewSQLiteRepository(db, clock), Supplements: supplement.NewSQLiteRepository(db, clock),
	}
	cat, err := s.Catalog.Create(ctx, catalog.Revision{WorkspaceID: "w", ConceptID: "beans", Name: "Beans", ServingQuantity: decimalx.KnownInt(100), ServingUnit: "g", Nutrients: []catalog.NutrientValue{
		{NutrientID: "protein", Amount: decimalx.KnownInt(10), Unit: "g", Basis: decimalx.KnownInt(100), BasisUnit: "g", Evidence: catalog.EvidenceSource, SourceRef: "beans source"},
		{NutrientID: "iron", Amount: decimalx.KnownInt(9000), Unit: "ug", Basis: decimalx.KnownInt(100), BasisUnit: "g", Evidence: catalog.EvidenceSource},
		{NutrientID: "vitamin_b12", Amount: decimalx.KnownInt(0), Unit: "ug", Basis: decimalx.KnownInt(100), BasisUnit: "g", Evidence: catalog.EvidenceSource},
	}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Recipes.Create(ctx, recipe.CreateInput{WorkspaceID: "w", Name: "Three-serving beans", CanonicalYield: "3", Ingredients: []recipe.Ingredient{{ID: "b", Name: "Beans", Amount: "0.1", Unit: "kg", CatalogRevisionID: cat.ID, CatalogRevision: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Recipes.Update(ctx, recipe.UpdateInput{WorkspaceID: "w", ID: r.ID, ExpectedRevision: 1, Name: "Edited beans", CanonicalYield: "1", Ingredients: r.Ingredients}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Targets.Create(ctx, Target{WorkspaceID: "w", NutrientID: "protein", Lower: decimalx.Unknown, Upper: decimalx.KnownInt(9), Scope: "planned_day", Period: "local_day", Enforcement: "preferred", EffectiveFrom: day}); err != nil {
		t.Fatal(err)
	}
	slot := func(name string) planning.Occurrence {
		return planning.Occurrence{Date: date, SlotName: name, RecipeID: r.ID, RecipeName: r.Name, RecipeRevision: 1, Quantity: "1"}
	}
	draft := planning.Draft{Occurrences: []planning.Occurrence{slot("breakfast"), slot("lunch"), slot("dinner")}}
	encoded, _ := json.Marshal(draft)
	planRepo := planning.NewSQLiteRepository(db, clock)
	revision, err := planRepo.Apply(ctx, "w", 0, string(encoded))
	if err != nil {
		t.Fatal(err)
	}
	logged := MealIntake{Date: date, SlotName: "breakfast", RecipeID: r.ID, RecipeRevision: 1, Quantity: decimalx.KnownInt(1), RemainingQuantity: decimalx.KnownInt(0)}
	if err := s.MealIntakes.Set(ctx, "w", revision-1, logged); !errors.Is(err, ErrMealIntakeStale) {
		t.Fatalf("stale save got %v", err)
	}
	logged.Quantity, _ = decimalx.Parse("0.5")
	logged.RemainingQuantity, _ = decimalx.Parse("0.25")
	if err := s.MealIntakes.Set(ctx, "w", revision, logged); err != nil {
		t.Fatal(err)
	}
	days, err := s.Analyze(ctx, "w", draft, day, day, day)
	if err != nil {
		t.Fatal(err)
	}
	planned := findCoverage(t, days[0].Planned, "protein")
	if planned.Known != "10" || !planned.Complete || planned.Targets[0].Status != Fail {
		t.Fatalf("planned protein = %#v", planned)
	}
	actual := findCoverage(t, days[0].Recorded, "protein")
	if actual.Known != "1.666667" || actual.Complete {
		t.Fatalf("recorded protein = %#v", actual)
	}
	expected := findCoverage(t, days[0].Expected, "protein")
	if expected.Known != "9.166667" || !expected.Complete {
		t.Fatalf("expected protein = %#v", expected)
	}
	if row := findCoverage(t, days[0].Planned, "iron"); row.Known != "9" || row.Unit != "mg" {
		t.Fatalf("iron = %#v", row)
	}
	if row := findCoverage(t, days[0].Planned, "vitamin_b12"); row.Known != "0" || !row.Complete {
		t.Fatalf("known zero = %#v", row)
	}
	if row := findCoverage(t, days[0].Planned, "calcium"); row.Known != "unknown" || row.Complete {
		t.Fatalf("missing value = %#v", row)
	}
	for _, tc := range []struct {
		name, personal string
		complete       bool
	}{
		{name: "personal portion remains unresolved", personal: "1"},
		{name: "only a household portion remains unresolved", personal: "0", complete: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			adjusted := draft
			adjusted.Unresolved = []planning.Unresolved{{
				Date: date, SlotName: "lunch", Code: planning.PreparedShortfallGap,
				Quantity: tc.personal, HouseholdQuantity: "1",
			}}
			adjustedDays, err := s.Analyze(ctx, "w", adjusted, day, day, day)
			if err != nil {
				t.Fatal(err)
			}
			for _, slice := range []struct {
				coverage, baseline CoverageSlice
				complete           bool
			}{
				{adjustedDays[0].Planned, days[0].Planned, tc.complete},
				{adjustedDays[0].Expected, days[0].Expected, tc.complete},
				{adjustedDays[0].Recorded, days[0].Recorded, false},
			} {
				row := findCoverage(t, slice.coverage, "protein")
				if row.Known != findCoverage(t, slice.baseline, "protein").Known || row.Complete != slice.complete {
					t.Fatalf("protein coverage = %#v", row)
				}
			}
		})
	}

	past, err := s.Analyze(ctx, "w", draft, day, day, day.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if row := findCoverage(t, past[0].Expected, "protein"); row.Known != "1.666667" || row.Complete {
		t.Fatalf("past expected protein = %#v", row)
	}
	correction := logged
	correction.Quantity = decimalx.KnownInt(2)
	if err := s.MealIntakes.SetReviewed(ctx, "w", revision, correction, &MealIntake{}); !errors.Is(err, ErrMealIntakeStale) {
		t.Fatalf("a review of an empty slot must not replace existing intake: %v", err)
	}
	if err := s.MealIntakes.SetReviewed(ctx, "w", revision, correction, &logged); err != nil {
		t.Fatalf("matching intake review could not record its correction: %v", err)
	}
	if err := s.MealIntakes.SetReviewed(ctx, "w", revision, correction, &logged); !errors.Is(err, ErrMealIntakeStale) {
		t.Fatalf("a retry with superseded intake evidence must not overwrite: %v", err)
	}
	if err := s.MealIntakes.UndoReviewed(ctx, "w", revision+1, correction); !errors.Is(err, ErrMealIntakeStale) {
		t.Fatalf("reviewed undo accepted a different plan revision: %v", err)
	}
	if err := s.MealIntakes.Set(ctx, "w", revision, logged); err != nil {
		t.Fatal(err)
	}
	staleUndo := logged
	staleUndo.Quantity = decimalx.KnownInt(1)
	if err := s.MealIntakes.Undo(ctx, "w", staleUndo); !errors.Is(err, ErrMealIntakeStale) {
		t.Fatalf("outdated undo got %v", err)
	}
	if err := s.MealIntakes.Undo(ctx, "w", logged); err != nil {
		t.Fatal(err)
	}
	reloaded, err := s.MealIntakes.List(ctx, "w", date, date)
	if err != nil || len(reloaded) != 0 {
		t.Fatalf("meal records after undo = %v, %v", reloaded, err)
	}
}

func findCoverage(t *testing.T, c CoverageSlice, id string) CoverageNutrient {
	t.Helper()
	for _, item := range c.Nutrients {
		if item.NutrientID == id {
			return item
		}
	}
	t.Fatalf("nutrient %s missing from coverage", id)
	return CoverageNutrient{}
}

// BenchmarkCoverageWeekWithHistory includes a year of intake history, ten entries per day.
func BenchmarkCoverageWeekWithHistory(b *testing.B) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{Schema(), planning.Schema(), catalog.Schema(), recipe.Schema(), routine.Schema(), supplement.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			b.Fatal(err)
		}
	}
	if _, err := db.Exec(`WITH RECURSIVE seq(n) AS (VALUES(0) UNION ALL SELECT n+1 FROM seq WHERE n<3649)
 INSERT INTO nutrition_intake_events(workspace_id,event_id,event_date,nutrient_id,amount,unit,recorded_at)
 SELECT 'w',n,date('2026-12-31','-'||(n/10)||' days'),'protein','1','g','2026-12-31T00:00:00Z' FROM seq`); err != nil {
		b.Fatal(err)
	}
	clock := schedule.System()
	s := CoverageService{Targets: NewSQLiteTargetRepository(db, clock), Intakes: NewSQLiteIntakeRepository(db, clock), MealIntakes: NewMealIntakeRepository(db), Routines: routine.NewSQLiteRepository(db, clock), Supplements: supplement.NewSQLiteRepository(db, clock)}
	end := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	b.ReportAllocs()
	for b.Loop() {
		days, err := s.Analyze(b.Context(), "w", planning.Draft{}, end.AddDate(0, 0, -6), end, end)
		if err != nil || len(days) != 7 {
			b.Fatalf("week: %v", err)
		}
	}
}
