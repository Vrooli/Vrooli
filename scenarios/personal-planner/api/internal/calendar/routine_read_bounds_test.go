package calendar

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/vrooli/api-core/schedule"
)

func TestSQLiteRoutineNumericBounds(t *testing.T) {
	const monday = "2026-09-21"
	for _, tc := range []struct {
		name       string
		statement  string
		value      any
		field      string
		occurrence bool
	}{
		{"overflowing weekday", `UPDATE routines SET weekdays=?`, "1,18446744073709551617", "routine weekdays", false},
		{"weekday past Sunday", `UPDATE routines SET weekdays=?`, "1,8", "routine weekdays", false},
		{"duplicate weekday", `UPDATE routines SET weekdays=?`, "1,1", "routine weekdays", false},
		{"missing weekday", `UPDATE routines SET weekdays=?`, "", "routine weekdays", false},
		{"start at following midnight", `UPDATE routines SET start_minute=?`, 1440, "routine start minute", false},
		{"overflowing duration", `UPDATE routines SET duration_minutes=?`, int64(math.MaxInt64), "routine duration", false},
		{"past midnight", `UPDATE routines SET duration_minutes=?`, 2, "routine duration", false},
		{"frequency above eligible days", `UPDATE routines SET frequency_per_week=?`, 3, "routine frequency", false},
		{"zero revision", `UPDATE routines SET revision=?`, 0, "routine revision", false},
		{"reschedule before midnight", `UPDATE routine_occurrence_reschedules SET start_minute=?`, -1, "rescheduled routine start minute", true},
		{"reschedule at following midnight", `UPDATE routine_occurrence_reschedules SET start_minute=?`, 1440, "rescheduled routine start minute", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			db := seedLegacyRoutine(t)
			if _, err := db.ExecContext(ctx, tc.statement, tc.value); err != nil {
				t.Fatal(err)
			}
			repo := NewSQLiteRepository(db, schedule.System())
			var invalid ErrInvalidCalendarData
			if !tc.occurrence {
				if routines, err := repo.ListRoutines(ctx); !errors.As(err, &invalid) || invalid.Field != tc.field || routines != nil {
					t.Errorf("ListRoutines = %+v, %v, want stored-data error for %q", routines, err, tc.field)
				}
			}
			if occurrences, err := repo.ListRoutineOccurrences(ctx, monday, monday); !errors.As(err, &invalid) || invalid.Field != tc.field || occurrences != nil {
				t.Errorf("ListRoutineOccurrences = %+v, %v, want stored-data error for %q", occurrences, err, tc.field)
			}
		})
	}
}

func TestSQLiteRoutineLegacyDayBoundaries(t *testing.T) {
	const monday = "2026-09-21"
	const sunday = "2026-09-27"
	ctx := context.Background()
	db := seedLegacyRoutine(t)
	repo := NewSQLiteRepository(db, schedule.System())
	routines, err := repo.ListRoutines(ctx)
	if err != nil || len(routines) != 1 {
		t.Fatalf("ListRoutines = %+v, %v", routines, err)
	}
	routine := routines[0]
	if routine.StartMinute != 1439 || routine.DurationMinutes != 1 || routine.FrequencyPerWeek != 1 || !slices.Equal(routine.Weekdays, []int{1, 7}) {
		t.Fatalf("unexpected legacy routine: %+v", routine)
	}
	occurrences, err := repo.ListRoutineOccurrences(ctx, monday, sunday)
	if err != nil || len(occurrences) != 2 {
		t.Fatalf("ListRoutineOccurrences = %+v, %v", occurrences, err)
	}
	if first := occurrences[0]; first.StartMinute != 0 || first.StartAt.Format("2006-01-02T15:04") != monday+"T00:00" {
		t.Errorf("unexpected midnight occurrence: %+v", first)
	}
	if last := occurrences[1]; last.StartMinute != 1439 || last.StartAt.Format("2006-01-02T15:04") != sunday+"T23:59" {
		t.Errorf("unexpected 23:59 occurrence: %+v", last)
	}
}

func TestCreateRoutineRejectsOverflowingDuration(t *testing.T) {
	service := NewService(&fakeRepository{})
	_, err := service.CreateRoutine(context.Background(), CreateRoutineInput{
		Title: "Review", Kind: "fixed", Timezone: "UTC", StartDate: "2026-09-21",
		Weekdays: []int{1}, StartMinute: 1, DurationMinutes: math.MaxInt,
	})
	var invalid ErrInvalidAllocation
	if !errors.As(err, &invalid) || invalid.Field != "duration_minutes" {
		t.Fatalf("CreateRoutine error = %v, want duration validation", err)
	}
}

func seedLegacyRoutine(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO routines (id,title,kind,timezone,start_date,weekdays,start_minute,duration_minutes,created_at)
		VALUES ('routine','Review','fixed','UTC','2026-09-21','1,7',1439,1,'2026-09-20T00:00:00Z');
		INSERT INTO routine_occurrence_reschedules (routine_id,local_date,start_minute,revision,updated_at)
		VALUES ('routine','2026-09-21',0,1,'2026-09-20T00:00:00Z');`); err != nil {
		t.Fatal(err)
	}
	return db
}
