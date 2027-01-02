package nutrition

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/planning"
)

func TestMealIntakeKeepsItsEatenTimeThroughCorrections(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{Schema(), planning.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	draft := planning.Draft{Occurrences: []planning.Occurrence{{Date: "2026-12-18", SlotName: "dinner", RecipeID: "r", RecipeName: "Soup", RecipeRevision: 1, Quantity: "1"}}}
	encoded, _ := json.Marshal(draft)
	revision, err := planning.NewSQLiteRepository(db, schedule.System()).Apply(ctx, "w", 0, string(encoded))
	if err != nil {
		t.Fatal(err)
	}
	repo := NewMealIntakeRepository(db)
	eaten := 18*60 + 40
	logged := MealIntake{Date: "2026-12-18", SlotName: "dinner", RecipeID: "r", RecipeRevision: 1, Quantity: decimalx.KnownInt(1), RemainingQuantity: decimalx.KnownInt(0), EatenMinute: &eaten}
	if err := repo.Set(ctx, "w", revision, logged); err != nil {
		t.Fatal(err)
	}
	// A next-day correction of the portion does not know when it was eaten.
	corrected := logged
	corrected.EatenMinute = nil
	corrected.Quantity, _ = decimalx.Parse("0.5")
	if err := repo.Set(ctx, "w", revision, corrected); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.List(ctx, "w", "2026-12-18", "2026-12-18")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].EatenMinute == nil || *rows[0].EatenMinute != eaten || rows[0].Quantity.String() != "0.5" {
		t.Fatalf("rows = %+v", rows)
	}
}
