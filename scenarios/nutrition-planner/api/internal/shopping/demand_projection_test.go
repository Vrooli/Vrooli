package shopping

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/money"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
)

type cookingDemandStock struct {
	confirmed map[inventory.CookingSource]bool
	err       error
	calls     int
}

func (s *cookingDemandStock) Append(context.Context, string, inventory.Event) error { return nil }
func (s *cookingDemandStock) List(context.Context, string) ([]inventory.Event, error) {
	return nil, nil
}
func (s *cookingDemandStock) ConfirmedCookingSources(context.Context, string) (map[inventory.CookingSource]bool, error) {
	s.calls++
	return s.confirmed, s.err
}

func TestPurchaseDemandsUsesExactPinsOnceAcrossPlanComparisons(t *testing.T) {
	meal := planning.Occurrence{Date: "2026-12-01", SlotName: "dinner", RecipeID: "soup", RecipeRevision: 1, Quantity: "2"}
	leftover := planning.Occurrence{Date: "2026-12-02", SlotName: "lunch", RecipeID: "soup", RecipeRevision: 1, Quantity: "1", LeftoverSourceDate: meal.Date, LeftoverSourceSlot: meal.SlotName}
	revised := planning.Occurrence{Date: "2026-12-01", SlotName: "breakfast", RecipeID: "soup", RecipeRevision: 2, Quantity: "1"}
	draft := planning.Draft{Occurrences: []planning.Occurrence{meal, leftover, revised}}
	stock := &cookingDemandStock{confirmed: map[inventory.CookingSource]bool{{Meal: meal.Key(), Recipe: meal.RecipeVersion()}: true}}
	plans, err := PurchaseDemands(context.Background(), "home", stock, draft, planning.Draft{Occurrences: []planning.Occurrence{meal}})
	if err != nil || len(plans) != 2 || len(plans[0].Occurrences) != 1 || plans[0].Occurrences[0].RecipeRevision != 2 || len(plans[1].Occurrences) != 0 || stock.calls != 1 {
		t.Fatalf("cooking-aware plan comparison=%+v calls=%d err=%v", plans, stock.calls, err)
	}
	if _, err := PurchaseDemands(context.Background(), "home", &cookingDemandStock{err: errors.New("read failed")}, draft); err == nil {
		t.Fatal("confirmed-cooking read error was ignored")
	}
	plain := testInventory(nil)
	plans, err = PurchaseDemands(context.Background(), "home", plain, planning.Draft{Occurrences: []planning.Occurrence{meal, leftover}})
	if err != nil || len(plans[0].Occurrences) != 1 || plans[0].Occurrences[0].RecipeID != meal.RecipeID {
		t.Fatalf("stock without cooking evidence should keep fresh demand: %+v err=%v", plans, err)
	}
}

func TestProjectDemandScopesPinnedRecipesAndKeepsChecklistState(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(recipe.Schema()); err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, schedule.System()))
	item, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: "home", Name: "Bean bowl", CanonicalYield: "2", Ingredients: []recipe.Ingredient{{ID: "beans", Name: "Beans", Amount: "200", Unit: "g"}},
		Methods: []recipe.Method{{ID: "cook", Steps: []recipe.MethodStep{{ID: "step", Inputs: []string{"beans"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	draft := planning.Draft{Occurrences: []planning.Occurrence{
		{Date: "2026-12-02", SlotName: "dinner", RecipeID: item.ID, RecipeRevision: item.Revision, RecipeName: item.Name, Quantity: "1"},
		{Date: "2026-12-03", SlotName: "dinner", RecipeID: item.ID, RecipeRevision: item.Revision, RecipeName: item.Name, Quantity: "2"},
		{Date: "2026-12-02", SlotName: "lunch", Mode: "open", RecipeName: "Open lunch"},
	}}
	lines, scoped, loaded, err := ProjectDemand(ctx, recipes, "home", draft, map[string]bool{"ingredient:beans": true}, "2026-12-02", "2026-12-02", Evidence{})
	if err != nil {
		t.Fatal(err)
	}
	if len(scoped.Occurrences) != 2 || len(loaded) != 1 || len(lines) != 1 || lines[0].Need != "100 g" || !lines[0].Checked {
		t.Fatalf("scoped grocery projection lines=%+v plan=%+v recipes=%+v", lines, scoped, loaded)
	}
	if len(draft.Occurrences) != 3 {
		t.Fatal("scoping mutated the caller's plan")
	}
	empty, emptyScope, emptyLoaded, err := ProjectDemand(ctx, recipes, "home", draft, nil, "2026-12-06", "2026-12-07", Evidence{})
	if err != nil || len(empty) != 0 || len(emptyScope.Occurrences) != 0 || len(emptyLoaded) != 0 {
		t.Fatalf("empty date scope returned demand: lines=%+v plan=%+v recipes=%+v err=%v", empty, emptyScope, emptyLoaded, err)
	}
}

func TestScopeDemandFiltersInclusivelyWithoutMutatingThePlan(t *testing.T) {
	draft := planning.Draft{Occurrences: []planning.Occurrence{
		{Date: "2026-12-01", SlotName: "dinner"},
		{Date: "2026-12-02", SlotName: "dinner"},
		{Date: "2026-12-03", SlotName: "dinner"},
	}}
	got := ScopeDemand(draft, "2026-12-02", "2026-12-02")
	if len(got.Occurrences) != 1 || got.Occurrences[0].Date != "2026-12-02" || len(draft.Occurrences) != 3 {
		t.Fatalf("date-scoped demand=%+v original=%+v", got, draft)
	}
	if got := ScopeDemand(draft, "", ""); len(got.Occurrences) != 3 {
		t.Fatalf("unbounded demand changed unexpectedly: %+v", got)
	}
}

func TestProjectDemandReservesOtherUpcomingMealsBeforePricingTheSelectedScope(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(recipe.Schema()); err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, schedule.System()))
	item, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: "home", Name: "Rice bowl", CanonicalYield: "1", Ingredients: []recipe.Ingredient{{ID: "rice", Name: "Rice", Amount: "100", Unit: "g"}}, Methods: []recipe.Method{{ID: "cook", Steps: []recipe.MethodStep{{ID: "step", Inputs: []string{"rice"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	draft := planning.Draft{Occurrences: []planning.Occurrence{
		{Date: "2026-12-02", SlotName: "lunch", RecipeID: item.ID, RecipeRevision: item.Revision, RecipeName: item.Name, Quantity: "1"},
		{Date: "2026-12-03", SlotName: "dinner", RecipeID: item.ID, RecipeRevision: item.Revision, RecipeName: item.Name, Quantity: "1"},
		{Date: "2026-12-04", SlotName: "dinner", RecipeID: item.ID, RecipeRevision: item.Revision, RecipeName: item.Name, Quantity: "1"},
		{Date: "2026-12-01", SlotName: "dinner", RecipeID: item.ID, RecipeRevision: item.Revision, RecipeName: item.Name, Quantity: "1"},
	}}
	price, err := money.New(250, "USD", 2)
	if err != nil {
		t.Fatal(err)
	}
	lines, scoped, loaded, err := ProjectDemand(ctx, recipes, "home", draft, nil, "2026-12-02", "2026-12-02", Evidence{
		Inventory: testInventory{{ID: "rice-stock", Kind: inventory.Purchase, ItemID: "rice", Amount: decimalx.KnownInt(150), Unit: "g"}},
		Costs:     testCosts{{ID: "rice-offer", ItemID: "rice", PackageAmount: decimalx.KnownInt(100), PackageUnit: "g", Price: price, ObservedAt: now.Add(-time.Hour), Available: true}},
		Now:       func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(scoped.Occurrences) != 1 || len(loaded) != 1 || len(lines) != 1 {
		t.Fatalf("selected projection scope=%+v recipes=%+v lines=%+v", scoped, loaded, lines)
	}
	line := lines[0]
	if line.Stock != "150 g" || line.AvailableStock != "0 g" || line.Missing != "100 g" || line.PackageCount != "1" || line.Price != "2.50 USD / 100 g" {
		t.Fatalf("projection did not reserve the other upcoming meal before pricing: %+v", line)
	}
	for _, tc := range []struct {
		name      string
		plan      planning.Draft
		available string
		missing   string
	}{
		{name: "one canceled", plan: planning.Draft{Occurrences: []planning.Occurrence{draft.Occurrences[0], draft.Occurrences[1], draft.Occurrences[3]}}, available: "50 g", missing: "50 g"},
		{name: "both canceled", plan: planning.Draft{Occurrences: []planning.Occurrence{draft.Occurrences[0], draft.Occurrences[3]}}, available: "", missing: "0 g"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines, _, _, err := ProjectDemand(ctx, recipes, "home", tc.plan, nil, "2026-12-02", "2026-12-02", Evidence{
				Inventory: testInventory{{ID: "rice-stock", Kind: inventory.Purchase, ItemID: "rice", Amount: decimalx.KnownInt(150), Unit: "g"}},
				Costs:     testCosts{{ID: "rice-offer", ItemID: "rice", PackageAmount: decimalx.KnownInt(100), PackageUnit: "g", Price: price, ObservedAt: now.Add(-time.Hour), Available: true}},
				Now:       func() time.Time { return now },
			})
			if err != nil || len(lines) != 1 || lines[0].Stock != "150 g" || lines[0].AvailableStock != tc.available || lines[0].Missing != tc.missing {
				t.Fatalf("canceled-plan projection=%+v err=%v", lines, err)
			}
		})
	}
	if len(draft.Occurrences) != 4 {
		t.Fatalf("projection mutated the source plan: %+v", draft)
	}
}
