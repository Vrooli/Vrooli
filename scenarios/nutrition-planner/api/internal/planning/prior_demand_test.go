package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"
)

func TestShoppingPlanRetainsTheLastDemandChangeAsItsComparisonBaseline(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db, schedule.System())
	if revision, current, prior, err := repo.ShoppingPlan(ctx, "home"); err != nil || revision != 0 || len(current.Occurrences) != 0 || prior != nil {
		t.Fatalf("empty shopping plan=%d %+v %+v err=%v", revision, current, prior, err)
	}
	meal := func(recipeID, name, quantity string) Occurrence {
		return Occurrence{Date: "2026-12-02", SlotName: "dinner", RecipeID: recipeID, RecipeRevision: 1, RecipeName: name, Quantity: quantity}
	}
	apply := func(expected int64, occurrence Occurrence) int64 {
		t.Helper()
		raw, err := json.Marshal(Draft{Occurrences: []Occurrence{occurrence}})
		if err != nil {
			t.Fatal(err)
		}
		revision, err := repo.Apply(ctx, "home", expected, string(raw))
		if err != nil {
			t.Fatal(err)
		}
		return revision
	}
	first := meal("soup", "Lentil soup", "1")
	revision := apply(0, first)
	if got, current, prior, err := repo.ShoppingPlan(ctx, "home"); err != nil || got != revision || len(current.Occurrences) != 1 || prior != nil {
		t.Fatalf("initial plan=%d current=%+v prior=%+v err=%v", got, current, prior, err)
	}
	second := meal("curry", "Chickpea curry", "1")
	revision = apply(revision, second)
	gotRevision, current, prior, err := repo.ShoppingPlan(ctx, "home")
	if err != nil || gotRevision != revision || current.Occurrences[0].RecipeID != "curry" || prior == nil || prior.Occurrences[0].RecipeID != "soup" {
		t.Fatalf("changed plan did not preserve its source demand: revision=%d current=%+v prior=%+v err=%v", gotRevision, current, prior, err)
	}
	// A recipe title edit does not change ingredient demand and must retain the
	// same baseline, rather than creating a false grocery-plan transition.
	second.RecipeName = "Curry for Wednesday"
	revision = apply(revision, second)
	_, current, prior, err = repo.ShoppingPlan(ctx, "home")
	if err != nil || current.Occurrences[0].RecipeName != second.RecipeName || prior == nil || prior.Occurrences[0].RecipeID != "soup" {
		t.Fatalf("non-demand edit replaced the shopping baseline: current=%+v prior=%+v err=%v", current, prior, err)
	}
	third := meal("curry", "Chickpea curry", "2")
	apply(revision, third)
	_, current, prior, err = repo.ShoppingPlan(ctx, "home")
	if err != nil || current.Occurrences[0].Quantity != "2" || prior == nil || prior.Occurrences[0].RecipeID != "curry" || prior.Occurrences[0].Quantity != "1" {
		t.Fatalf("quantity change did not advance the comparison baseline: current=%+v prior=%+v err=%v", current, prior, err)
	}
}
