package nutrition

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"
	"nutrition-planner/internal/decimalx"
)

// [REQ:SYS-002] Intake event retries are idempotent and events remain immutable.
func TestSQLiteIntakeEventsAreImmutableAndIdempotent(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteIntakeRepository(db)
	amount, _ := decimalx.Parse("41.5")
	event := IntakeEvent{ID: "eat-1", Date: "2026-09-18", RecipeID: "r1", RecipeRevision: 2, NutrientID: "protein", Amount: amount, Unit: "g", Reason: "actual portion"}
	if err = repo.Append(context.Background(), "w1", event); err != nil {
		t.Fatal(err)
	}
	if err = repo.Append(context.Background(), "w1", event); err != nil {
		t.Fatal(err)
	}
	items, err := repo.List(context.Background(), "w1")
	if err != nil || len(items) != 1 || items[0].Amount.String() != "41.5" {
		t.Fatalf("items=%#v err=%v", items, err)
	}
	changed := event
	changed.Amount, _ = decimalx.Parse("42")
	if err = repo.Append(context.Background(), "w1", changed); err == nil {
		t.Fatal("expected idempotency conflict")
	}
	correction := IntakeEvent{ID: "corr-1", Date: event.Date, NutrientID: event.NutrientID, Amount: amount, Unit: "g", CorrectionOf: event.ID, Reason: "user correction"}
	if err = repo.Append(context.Background(), "w1", correction); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.List(context.Background(), "w2"); len(got) != 0 {
		t.Fatal("events crossed workspace boundary")
	}
}

type fixedIntakeClock struct{ now time.Time }

func (c fixedIntakeClock) Now() time.Time { return c.now }

func TestSQLiteIntakeRepositoryUsesInjectedClock(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	clock := fixedIntakeClock{now: time.Date(2026, 9, 18, 12, 30, 0, 0, time.FixedZone("EDT", -4*60*60))}
	repo := NewSQLiteIntakeRepository(db, clock)
	amount, _ := decimalx.Parse("1")
	if err = repo.Append(context.Background(), "w1", IntakeEvent{ID: "eat-clock", Date: "2026-09-18", NutrientID: "protein", Amount: amount, Unit: "g"}); err != nil {
		t.Fatal(err)
	}
	items, err := repo.List(context.Background(), "w1")
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%#v err=%v", items, err)
	}
	if got := items[0].RecordedAt(); !got.Equal(clock.now.UTC()) {
		t.Fatalf("recorded at = %s, want %s", got, clock.now.UTC())
	}
}

func TestIntakeRangeKeepsCorrectionsAndReflectsChanges(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteIntakeRepository(db)
	ctx := t.Context()
	record := func(ws, id, date, prior string) {
		t.Helper()
		if err := repo.Append(ctx, ws, IntakeEvent{ID: id, Date: date, CorrectionOf: prior, NutrientID: "protein", Amount: decimalx.KnownInt(2), Unit: "g"}); err != nil {
			t.Fatal(err)
		}
	}
	record("home", "before", "2026-12-01", "")
	record("home", "first", "2026-12-02", "")
	record("home", "last", "2026-12-03", "")
	record("home", "after", "2026-12-04", "")
	record("other", "other", "2026-12-03", "")
	check := func(first string) {
		t.Helper()
		events, err := repo.ListRange(ctx, "home", "2026-12-02", "2026-12-03")
		active := currentIntakes(events)
		if err != nil || len(active) != 2 || active[0].ID != first || active[1].ID != "last" {
			t.Fatalf("active=%+v err=%v", active, err)
		}
	}
	check("first")
	record("home", "corrected", "2026-12-02", "first")
	check("corrected")
}
