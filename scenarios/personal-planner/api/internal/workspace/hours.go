package workspace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/vrooli/api-core/database"
)

// Weekly hours have two states. Until the owner saves hours, the workspace
// uses the default week below. Once they save (even every day off), the
// stored rules are the whole truth and a weekday without rules is a day off.
// actor_weekly_hours_state records that choice, so "never set" and "cleared
// every day" stay distinct.

// defaultWorkingDays and the default day are the v4 starting week: Monday to
// Friday 09:00-18:00, weekends off.
var defaultWorkingDays = []int{1, 2, 3, 4, 5}

const (
	defaultDayStartMinute = 9 * 60
	defaultDayEndMinute   = 18 * 60
)

// DefaultWeeklyHours is the week a workspace uses before its owner sets
// hours, in the workspace's own timezone.
func DefaultWeeklyHours(timezone string) []AvailabilityWindow {
	windows := make([]AvailabilityWindow, 0, len(defaultWorkingDays))
	for _, weekday := range defaultWorkingDays {
		windows = append(windows, AvailabilityWindow{
			ID: fmt.Sprintf("default-%d", weekday), Weekday: weekday, Timezone: timezone,
			StartMinute: defaultDayStartMinute, EndMinute: defaultDayEndMinute,
		})
	}
	return windows
}

// WeeklyHours is the owner's effective week.
type WeeklyHours struct {
	Windows []AvailabilityWindow
	// Default is true while the owner has never saved hours.
	Default bool
}

// ReadWeeklyHours returns the owner's stored hours, or the default week when
// they have never set any. It reads through any executor, including a
// caller's transaction.
func ReadWeeklyHours(ctx context.Context, db database.SQLExecutor, owner string) (WeeklyHours, error) {
	windows, err := readAvailabilityWindows(ctx, db, owner)
	if err != nil || len(windows) > 0 {
		return WeeklyHours{Windows: windows}, err
	}
	var set bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM actor_weekly_hours_state WHERE owner_subject=?)`, owner).Scan(&set); err != nil || set {
		return WeeklyHours{}, err
	}
	timezone := "UTC"
	err = db.QueryRowContext(ctx, `SELECT timezone FROM actor_planning_profiles WHERE owner_subject=? AND id=?`, owner, profileID).Scan(&timezone)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return WeeklyHours{}, err
	}
	return WeeklyHours{Windows: DefaultWeeklyHours(timezone), Default: true}, nil
}
