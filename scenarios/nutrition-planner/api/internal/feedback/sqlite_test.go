package feedback

import (
	"context"
	"database/sql"
	"testing"

	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"
)

func TestSchemaMigratesLegacyGlobalMealSlotFrequencyIntoDirectionalPairs(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE meal_slot_settings (workspace_id TEXT PRIMARY KEY, frequency INTEGER NOT NULL);
		INSERT INTO meal_slot_settings VALUES ('home', 1);`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	var count, breakfastDinner, dinnerBreakfast int
	if err = db.QueryRow(`SELECT COUNT(*) FROM meal_slot_pair_settings WHERE workspace_id='home'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT frequency FROM meal_slot_pair_settings WHERE workspace_id='home' AND suggested_slot='breakfast' AND target_slot='dinner'`).Scan(&breakfastDinner); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT frequency FROM meal_slot_pair_settings WHERE workspace_id='home' AND suggested_slot='dinner' AND target_slot='breakfast'`).Scan(&dinnerBreakfast); err != nil {
		t.Fatal(err)
	}
	if count != 12 || breakfastDinner != 1 || dinnerBreakfast != 1 {
		t.Fatalf("migration produced %d pairs, breakfast→dinner=%d and dinner→breakfast=%d", count, breakfastDinner, dinnerBreakfast)
	}
}

// [REQ:FDB-001]
func TestFeedbackRecordAndUndoAreExplicit(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	r := NewSQLiteRepository(db, schedule.System())
	ctx := context.Background()
	if _, err = r.Record(ctx, Feedback{WorkspaceID: "w", Date: "2026-09-20", RecipeID: "r"}); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Get(ctx, "w", "2026-09-20"); err != nil {
		t.Fatal(err)
	}
	if err = r.Undo(ctx, "w", "2026-09-20"); err != nil {
		t.Fatal(err)
	}
	if err = r.Undo(ctx, "w", "2026-09-20"); err == nil {
		t.Fatal("missing feedback undo accepted")
	}
}
