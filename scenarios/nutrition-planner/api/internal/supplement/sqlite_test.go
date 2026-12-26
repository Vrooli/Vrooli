package supplement

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"
	"nutrition-planner/internal/decimalx"
)

func TestSchedulePersistenceAndRevisionUpdate(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	dose, _ := decimalx.Parse("2")
	r := NewSQLiteRepository(db, schedule.System())
	ctx := context.Background()
	s, err := r.Create(ctx, Schedule{WorkspaceID: "w", ProductRevisionID: "product:p:1", Dose: dose, DoseUnit: "capsule", Weekdays: []int{1, 3, 5}, StartDate: "2026-09-18", Confirmed: true})
	if err != nil {
		t.Fatal(err)
	}
	if !AppliesOn(s, time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC)) || AppliesOn(s, time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("weekday applicability incorrect: %+v", s)
	}
	nextDose, _ := decimalx.Parse("1")
	updated, err := r.Update(ctx, UpdateInput{WorkspaceID: "w", ID: s.ID, ExpectedRevision: 1, Dose: nextDose, DoseUnit: "capsule", Weekdays: []int{1, 3, 5}, StartDate: "2026-09-18", Confirmed: true})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Revision != 2 || updated.Dose.String() != "1" {
		t.Fatalf("update not revisioned: %+v", updated)
	}
	if _, err = r.Update(ctx, UpdateInput{WorkspaceID: "w", ID: s.ID, ExpectedRevision: 1, Dose: dose, DoseUnit: "capsule", Weekdays: []int{1}, StartDate: "2026-09-18", Confirmed: true}); err == nil {
		t.Fatal("stale schedule update accepted")
	}
}

func TestScheduleRequiresConfirmationAndValidWeekday(t *testing.T) {
	dose, _ := decimalx.Parse("1")
	base := Schedule{WorkspaceID: "w", ProductRevisionID: "p", Dose: dose, DoseUnit: "g", Weekdays: []int{7}, StartDate: "2026-09-18"}
	if err := Validate(base); err == nil {
		t.Fatal("invalid weekday accepted")
	}
	base.Weekdays = []int{1}
	if AppliesOn(base, time.Date(2026, 9, 21, 0, 0, 0, 0, time.UTC)) {
		t.Fatal("unconfirmed schedule applied")
	}
}

func TestScheduleWritesRollBackIfRevisionInsertFails(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.ExecContext(ctx, Schema())
	require.NoError(t, err)
	r := NewSQLiteRepository(db, schedule.System())
	dose, err := decimalx.Parse("1")
	require.NoError(t, err)
	original, err := r.Create(ctx, Schedule{WorkspaceID: "w", ProductRevisionID: "product:p:1", Dose: dose, DoseUnit: "serving", Weekdays: []int{1}, StartDate: "2026-09-18", Confirmed: true})
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `CREATE TRIGGER block_supplement_revision BEFORE INSERT ON supplement_schedule_revisions
		BEGIN SELECT RAISE(ABORT, 'revision write failed'); END`)
	require.NoError(t, err)

	_, err = r.Update(ctx, UpdateInput{WorkspaceID: "w", ID: original.ID, ExpectedRevision: 1, ProductRevisionID: "product:p:2", Dose: dose, DoseUnit: "serving", Weekdays: []int{1}, StartDate: original.StartDate, Confirmed: true})
	require.ErrorContains(t, err, "revision write failed")
	schedules, err := r.List(ctx, "w")
	require.NoError(t, err)
	require.Equal(t, []Schedule{original}, schedules)

	_, err = r.Create(ctx, Schedule{WorkspaceID: "w", ProductRevisionID: "product:q:1", Dose: dose, DoseUnit: "serving", Weekdays: []int{1}, StartDate: original.StartDate, Confirmed: true})
	require.ErrorContains(t, err, "revision write failed")
	var count int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM supplement_schedules`).Scan(&count))
	require.Equal(t, 1, count)
}

func TestScheduleRecurrenceUsesWorkspaceLocalCalendarDate(t *testing.T) {
	dose, _ := decimalx.Parse("1")
	sunday := Schedule{WorkspaceID: "w", ProductRevisionID: "p", Dose: dose, DoseUnit: "capsule", Weekdays: []int{0}, StartDate: "2026-10-04", EndDate: "2026-10-04", Confirmed: true}
	// 23:30 Sunday in Los Angeles is 06:30 Monday UTC. It remains the
	// scheduled Sunday locally and the inclusive end date still applies.
	localSunday := time.Date(2026, 10, 4, 23, 30, 0, 0, time.FixedZone("PDT", -7*60*60))
	if !AppliesOn(sunday, localSunday) {
		t.Fatal("schedule should apply on the supplied local Sunday even when the UTC date is Monday")
	}
}
