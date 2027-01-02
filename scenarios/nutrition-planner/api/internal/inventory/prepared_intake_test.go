package inventory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/planning"
)

func preparedIntakeFixture(t *testing.T) (context.Context, *sql.DB, PreparedIntakes, PreparedIntakeInput) {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	for _, schema := range []string{Schema(), planning.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	meal := planning.Occurrence{Date: "2026-12-01", SlotName: "dinner", RecipeID: "soup", RecipeRevision: 2, Quantity: "2"}
	raw, err := json.Marshal(planning.Draft{Occurrences: []planning.Occurrence{meal}})
	if err != nil {
		t.Fatal(err)
	}
	plans := planning.NewSQLiteRepository(db, schedule.System())
	revision, err := plans.Apply(ctx, "home", 0, string(raw))
	if err != nil {
		t.Fatal(err)
	}
	batchID := "cook-session:planned.2026-12-01.64696e6e6572.active"
	stock := NewSQLiteRepository(db).(BatchRepository)
	if _, err := stock.PrepareBatch(ctx, "home", "prep", batchID, "soup", 2, decimalx.KnownInt(3), "serving", nil); err != nil {
		t.Fatal(err)
	}
	input := PreparedIntakeInput{OperationID: "serve-1", Meal: planning.MealSlotKey{Date: meal.Date, Slot: meal.SlotName},
		Recipe: planning.RecipeVersion{ID: meal.RecipeID, Revision: meal.RecipeRevision}, PlanRevision: revision,
		BatchID: batchID, Quantity: decimalx.KnownInt(1)}
	return ctx, db, NewPreparedIntakes(db), input
}

func TestPreparedIntakeRecordsReplaysAndUndoRestoresMeasuredStock(t *testing.T) {
	ctx, db, intakes, input := preparedIntakeFixture(t)
	if !intakes.Available() || NewPreparedIntakes(nil).Available() {
		t.Fatal("prepared-intake availability did not reflect its configured database")
	}
	first, err := intakes.Record(ctx, "home", input, func(*sql.Tx) error { return nil })
	if err != nil || first.Kind != PreparedEaten || first.Intake == nil || first.Intake.MeasuredYield.String() != "3" {
		t.Fatalf("recorded intake=%+v err=%v", first, err)
	}
	replayed, err := intakes.Record(ctx, "home", input, func(*sql.Tx) error { return errors.New("must not rerun on replay") })
	if err != nil || replayed.ID != first.ID {
		t.Fatalf("idempotent replay=%+v err=%v", replayed, err)
	}
	changed := input
	changed.Quantity = decimalx.KnownInt(2)
	if _, err := intakes.Record(ctx, "home", changed, func(*sql.Tx) error { return nil }); !errors.Is(err, ErrPreparedIntakeConflict) {
		t.Fatalf("changed operation payload error=%v", err)
	}
	undo, err := intakes.Undo(ctx, "home", "undo-1", input.OperationID)
	if err != nil || undo.Kind != PreparedUndo || undo.Intake.CorrectionOf != first.ID {
		t.Fatalf("undo receipt=%+v err=%v", undo, err)
	}
	undoReplay, err := intakes.Undo(ctx, "home", "undo-1", input.OperationID)
	if err != nil || undoReplay.ID != undo.ID {
		t.Fatalf("undo replay=%+v err=%v", undoReplay, err)
	}
	if _, err := intakes.Undo(ctx, "home", "undo-2", input.OperationID); !errors.Is(err, ErrPreparedIntakeReversed) {
		t.Fatalf("second undo error=%v", err)
	}
	stock := NewSQLiteRepository(db).(BatchRepository)
	batches, err := stock.ListBatches(ctx, "home")
	if err != nil || len(batches) != 1 || batches[0].Available.String() != "3" {
		t.Fatalf("undo did not restore stock: batches=%+v err=%v", batches, err)
	}
	listed, err := intakes.List(ctx, "home", "2026-12-01", "2026-12-01")
	if err != nil || len(listed) != 2 {
		t.Fatalf("intake history=%+v err=%v", listed, err)
	}
}

func TestPreparedIntakeRejectsInvalidStaleAndUnavailableOperations(t *testing.T) {
	ctx, db, intakes, input := preparedIntakeFixture(t)
	invalid := input
	invalid.OperationID = "bad operation"
	if _, err := intakes.Record(ctx, "home", invalid, func(*sql.Tx) error { return nil }); !errors.Is(err, ErrPreparedIntakeInvalid) {
		t.Fatalf("invalid operation error=%v", err)
	}
	stale := input
	stale.PlanRevision++
	if _, err := intakes.Record(ctx, "home", stale, func(*sql.Tx) error { return nil }); !errors.Is(err, ErrPreparedIntakeStale) {
		t.Fatalf("stale plan error=%v", err)
	}
	missing := input
	missing.BatchID = "missing-batch"
	if _, err := intakes.Record(ctx, "home", missing, func(*sql.Tx) error { return nil }); !errors.Is(err, ErrPreparedIntakeUnavailable) {
		t.Fatalf("unavailable batch error=%v", err)
	}
	if _, err := intakes.Undo(ctx, "home", "undo-1", input.OperationID); !errors.Is(err, ErrPreparedIntakeNotFound) {
		t.Fatalf("missing intake undo error=%v", err)
	}
	callbackErr := errors.New("reject write")
	if err := NewPreparedIntakes(db).WithWrite(ctx, "home", func(*sql.Tx) error { return callbackErr }); !errors.Is(err, callbackErr) {
		t.Fatalf("write callback error=%v, want original error", err)
	}
}
