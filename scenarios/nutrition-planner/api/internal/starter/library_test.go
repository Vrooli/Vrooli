package starter_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/starter"
	"nutrition-planner/internal/workspace"
)

func TestStarterAndDemoRemainIsolatedAndRepeatSafe(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "nutrition.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	clock := schedule.NewFake(time.Date(2026, time.November, 30, 12, 0, 0, 0, time.Local))
	for _, schema := range []string{
		workspace.Schema(), catalog.Schema(), recipe.Schema(), planning.Schema(),
		profile.Schema(), nutrition.Schema(), inventory.Schema(),
	} {
		if _, err := db.ExecContext(ctx, schema); err != nil {
			t.Fatal(err)
		}
	}
	if err := starter.EnsureDefault(ctx, db, clock); err != nil {
		t.Fatal(err)
	}
	items, err := workspace.NewSQLiteRepository(db, clock).List(ctx, workspace.LocalOwnerSubject)
	if err != nil || len(items) != 1 {
		t.Fatalf("first-run workspaces: %#v, %v", items, err)
	}
	personalID := items[0].ID
	recipes := recipe.NewSQLiteRepository(db, clock)
	meals, err := recipes.List(ctx, personalID)
	if err != nil || len(meals) != 6 {
		t.Fatalf("first-run recipes: got %d, %v", len(meals), err)
	}
	foods := catalog.NewSQLiteRepository(db, clock)
	for _, meal := range meals {
		for _, ingredient := range meal.Ingredients {
			food, err := foods.Get(ctx, ingredient.CatalogRevisionID, personalID, ingredient.CatalogRevision)
			if err != nil || food.SourceType != "usda_fdc" || food.SourceRef == "" {
				t.Fatalf("recipe %q ingredient %q needs pinned source evidence: %v", meal.Name, ingredient.ID, err)
			}
		}
	}
	chia, err := foods.Get(ctx, "nooch-food-"+personalID+"-chia", personalID, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range chia.Nutrients {
		if value.NutrientID == "vitamin_d" {
			t.Fatal("missing USDA vitamin D value for chia must remain unreported")
		}
	}

	// An interrupted install rolls back starter recipes, targets, and the plan together.
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER fail_demo_intake BEFORE INSERT ON nutrition_meal_intakes BEGIN SELECT RAISE(ABORT, 'fixture failure'); END`); err != nil {
		t.Fatal(err)
	}
	if created, err := starter.EnsureDemo(ctx, db, clock); err == nil || created {
		t.Fatalf("injected failure should abort the install: created=%t, %v", created, err)
	}
	items, err = workspace.NewSQLiteRepository(db, clock).List(ctx, workspace.LocalOwnerSubject)
	if err != nil || len(items) != 1 {
		t.Fatalf("failed demo left a partial workspace: %#v, %v", items, err)
	}
	if _, err := db.ExecContext(ctx, `DROP TRIGGER fail_demo_intake`); err != nil {
		t.Fatal(err)
	}

	created, err := starter.EnsureDemo(ctx, db, clock)
	if err != nil || !created {
		t.Fatalf("seed demo: created=%t, %v", created, err)
	}
	plans := planning.NewSQLiteRepository(db, clock)
	revision, raw, err := plans.Get(ctx, starter.DemoWorkspaceID)
	if err != nil || revision != 1 {
		t.Fatalf("initial demo plan revision=%d: %v", revision, err)
	}
	var week planning.Draft
	if err := json.Unmarshal([]byte(raw), &week); err != nil {
		t.Fatal(err)
	}
	yields, err := planning.BatchYields(week.Occurrences)
	if err != nil || len(week.Occurrences) != 21 || len(yields) != 2 {
		t.Fatalf("demo meal counts=%d, batches=%d: %v", len(week.Occurrences), len(yields), err)
	}
	for _, meal := range week.Occurrences {
		if _, err := recipes.GetRevision(ctx, meal.RecipeID, starter.DemoWorkspaceID, meal.RecipeRevision); err != nil {
			t.Fatalf("demo plan has unavailable pinned recipe: %v", err)
		}
	}

	week.Occurrences[0].Reason = "User edited breakfast"
	payload, err := json.Marshal(week)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plans.Apply(ctx, starter.DemoWorkspaceID, 1, string(payload)); err != nil {
		t.Fatal(err)
	}
	clock.Advance(24 * time.Hour)
	if created, err := starter.EnsureDemo(ctx, db, clock); err != nil || created {
		t.Fatalf("repeat demo: created=%t, %v", created, err)
	}
	revision, persisted, err := plans.Get(ctx, starter.DemoWorkspaceID)
	if err != nil || revision != 2 {
		t.Fatalf("edited demo plan revision=%d: %v", revision, err)
	}
	if err := json.Unmarshal([]byte(persisted), &week); err != nil || week.Occurrences[0].Reason != "User edited breakfast" {
		t.Fatalf("repeat seed lost a demo edit: %v", err)
	}
	stock := inventory.NewSQLiteRepository(db)
	for id, want := range map[string]int{starter.DemoWorkspaceID: 7, personalID: 0} {
		events, err := stock.List(ctx, id)
		if err != nil || len(events) != want {
			t.Fatalf("workspace %s has %d inventory events, want %d: %v", id, len(events), want, err)
		}
	}
	intake := nutrition.NewMealIntakeRepository(db)
	events, err := intake.List(ctx, starter.DemoWorkspaceID, week.Occurrences[0].Date, week.Occurrences[0].Date)
	if err != nil || len(events) != 1 || events[0].SlotName != "breakfast" || events[0].RecipeID != week.Occurrences[0].RecipeID {
		t.Fatalf("demo intake is missing: %v", err)
	}
	events, err = intake.List(ctx, personalID, week.Occurrences[0].Date, week.Occurrences[0].Date)
	if err != nil || len(events) != 0 {
		t.Fatalf("first-run workspace contains demo intake: %v", err)
	}
}
