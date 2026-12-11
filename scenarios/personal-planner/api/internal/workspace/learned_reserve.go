package workspace

import (
	"context"
	"database/sql"
	"time"

	"github.com/vrooli/api-core/schedule"
)

// ApplyLearnedReserve uses the owning settings command and records its future
// effective date in the caller's transaction.
func ApplyLearnedReserve(ctx context.Context, tx *sql.Tx, clock schedule.Clock, expected int64, reserve int) (Profile, error) {
	service := NewService(NewSQLiteRepository(tx, clock))
	profile, err := service.Get(ctx)
	if err != nil {
		return Profile{}, err
	}
	if profile.Revision != expected {
		return Profile{}, ErrRevisionConflict{}
	}
	zone, err := time.LoadLocation(profile.Timezone)
	if err != nil {
		return Profile{}, err
	}
	owner, err := workspaceOwner(ctx)
	if err != nil {
		return Profile{}, err
	}
	updated, err := service.Update(ctx, UpdateInput{Timezone: profile.Timezone, WeekStart: profile.WeekStart, DailyCapacityMinutes: profile.DailyCapacityMinutes,
		ReserveMinutes: reserve, FocusSessionMinutes: profile.FocusSessionMinutes, ExpectedRevision: expected})
	if err != nil {
		return Profile{}, err
	}
	date := clock.Now().In(zone).AddDate(0, 0, 1).Format("2006-01-02")
	_, err = tx.ExecContext(ctx, `INSERT INTO actor_planning_reserve_adjustments(owner_subject,profile_revision,effective_from,previous_reserve_minutes)
		VALUES(?,?,?,?)`, owner, updated.Revision, date, profile.ReserveMinutes)
	return updated, err
}
