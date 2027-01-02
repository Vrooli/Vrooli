package supplement

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
)

func intakeFixture(t *testing.T) (context.Context, *sql.DB, schedule.Clock, string, Schedule) {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	for _, schema := range []string{catalog.Schema(), Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	clock := schedule.System()
	product, err := catalog.NewSQLiteRepository(db, clock).Create(ctx, catalog.Revision{WorkspaceID: "home", ConceptID: "vitamin-d", Name: "Vitamin D", ProductName: "Vitamin D capsule",
		ServingQuantity: decimalx.KnownInt(1), ServingUnit: "capsule"})
	if err != nil {
		t.Fatal(err)
	}
	pin := "catalog:" + product.ID + ":" + decimalx.KnownInt(product.Revision).String()
	plan := Schedule{ID: "daily-dose", WorkspaceID: "home", ProductRevisionID: pin, Dose: decimalx.KnownInt(1), DoseUnit: "capsule",
		Weekdays: []int{1}, LocalTimes: []string{"08:00"}, StartDate: "2026-11-01", Confirmed: true}
	created, err := NewSQLiteRepository(db, clock).Create(ctx, plan)
	if err != nil {
		t.Fatal(err)
	}
	return ctx, db, clock, pin, created
}

func TestRecordIntakePinsOccurrenceSupportsReplayAndCorrection(t *testing.T) {
	ctx, db, clock, pin, plan := intakeFixture(t)
	item := Intake{ID: "morning-dose", WorkspaceID: "home", Date: "2026-11-30", ProductRevisionID: pin, Quantity: decimalx.KnownInt(1), Unit: "capsule",
		ScheduleID: plan.ID, ScheduleRevision: plan.Revision, ScheduledLocalTime: "08:00"}
	first, err := RecordIntake(ctx, db, clock, item)
	if err != nil || first.RecordedAt.IsZero() || first.ID != item.ID {
		t.Fatalf("recorded intake=%+v err=%v", first, err)
	}
	replayed, err := RecordIntake(ctx, db, clock, item)
	if err != nil || !replayed.RecordedAt.Equal(first.RecordedAt) {
		t.Fatalf("same intake retry did not return its saved receipt: %+v err=%v", replayed, err)
	}
	changed := item
	changed.Quantity = decimalx.KnownInt(2)
	if _, err := RecordIntake(ctx, db, clock, changed); !errors.Is(err, ErrIntakeConflict) {
		t.Fatalf("reused intake ID with changed quantity error=%v", err)
	}
	correction := item
	correction.ID, correction.CorrectionOf, correction.Quantity = "morning-dose-correction", first.ID, decimalx.KnownInt(2)
	corrected, err := RecordIntake(ctx, db, clock, correction)
	if err != nil || corrected.CorrectionOf != first.ID || corrected.Quantity.String() != "2" {
		t.Fatalf("correction receipt=%+v err=%v", corrected, err)
	}
	wrongOrigin := correction
	wrongOrigin.ID, wrongOrigin.Date = "wrong-date-correction", "2026-12-01"
	if _, err := RecordIntake(ctx, db, clock, wrongOrigin); err == nil {
		t.Fatal("correction that changed the original occurrence date was accepted")
	}
	wrongSchedule := item
	wrongSchedule.ID, wrongSchedule.ScheduledLocalTime = "wrong-time", "09:00"
	if _, err := RecordIntake(ctx, db, clock, wrongSchedule); err == nil {
		t.Fatal("intake with a time outside the pinned schedule was accepted")
	}
	unscheduled := Intake{ID: "manual-dose", WorkspaceID: "home", Date: "2026-11-30", ProductRevisionID: pin, Quantity: decimalx.KnownInt(1), Unit: "capsule"}
	if _, err := RecordIntake(ctx, db, clock, unscheduled); err != nil {
		t.Fatalf("unscheduled actual intake should remain recordable: %v", err)
	}
	listed, err := NewIntakeRepository(db).List(ctx, "home", "2026-11-30", "2026-11-30")
	if err != nil || len(listed) != 3 {
		t.Fatalf("date-scoped intake history=%+v err=%v", listed, err)
	}
	foreign, err := NewIntakeRepository(db).List(ctx, "other", "", "")
	if err != nil || len(foreign) != 0 {
		t.Fatalf("intake history escaped workspace scope: %+v err=%v", foreign, err)
	}
}

func TestSupplementIntakeValidationAndRestorePreserveExplicitWorkspace(t *testing.T) {
	ctx, db, _, pin, plan := intakeFixture(t)
	valid := Intake{ID: "intake-1", WorkspaceID: "home", Date: "2026-11-30", ProductRevisionID: pin, Quantity: decimalx.KnownInt(1), Unit: "capsule",
		ScheduleID: plan.ID, ScheduleRevision: plan.Revision, ScheduledLocalTime: "08:00"}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid intake rejected: %v", err)
	}
	for _, item := range []Intake{
		{ID: "", WorkspaceID: "home", Date: valid.Date, ProductRevisionID: pin, Quantity: decimalx.KnownInt(1), Unit: "capsule"},
		{ID: "bad-pin", WorkspaceID: "home", Date: valid.Date, ProductRevisionID: "catalog:food:01", Quantity: decimalx.KnownInt(1), Unit: "capsule"},
		{ID: "zero", WorkspaceID: "home", Date: valid.Date, ProductRevisionID: pin, Quantity: decimalx.KnownInt(0), Unit: "capsule"},
		{ID: "bad-time", WorkspaceID: "home", Date: valid.Date, ProductRevisionID: pin, Quantity: decimalx.KnownInt(1), Unit: "capsule", ScheduleID: plan.ID, ScheduleRevision: plan.Revision, ScheduledLocalTime: "8:00"},
	} {
		if err := item.Validate(); err == nil {
			t.Errorf("invalid intake accepted: %+v", item)
		}
	}
	for _, ref := range []string{"", "food:1", "catalog::1", "catalog:food:0", "catalog:food:01", "catalog:food:1:extra"} {
		if _, _, ok := CatalogPin(ref); ok {
			t.Errorf("invalid catalog pin %q accepted", ref)
		}
	}
	for ref, id := range map[string]string{"catalog:food:1": "food", "catalog:food:27": "food"} {
		gotID, revision, ok := CatalogPin(ref)
		if !ok || gotID != id || revision < 1 {
			t.Errorf("CatalogPin(%q) = %q %d %v", ref, gotID, revision, ok)
		}
	}
	valid.RecordedAt = time.Date(2026, 11, 30, 8, 1, 0, 0, time.UTC)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := RestoreIntakes(ctx, tx, "restored", []Intake{valid}); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	items, err := NewIntakeRepository(db).List(ctx, "restored", "", "")
	if err != nil || len(items) != 1 || items[0].WorkspaceID != "restored" || items[0].ID != valid.ID || !items[0].RecordedAt.Equal(valid.RecordedAt) {
		t.Fatalf("restored intakes=%+v err=%v", items, err)
	}
}
