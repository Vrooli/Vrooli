package workspace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
)

type sqlTransactor interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

type sqliteRepository struct {
	db    database.SQLExecutor
	clock schedule.Clock
}

func NewSQLiteRepository(db database.SQLExecutor, clock schedule.Clock) Repository {
	return &sqliteRepository{db: db, clock: clock}
}

func workspaceOwner(ctx context.Context) (string, error) {
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok {
		return "", ErrUnverifiedWorkspacePrincipal
	}
	owner := principal.OwnerSubject()
	if owner == "" {
		return "", ErrUnverifiedWorkspacePrincipal
	}
	return owner, nil
}

// DefaultPlanningProfile describes the initial schedule before the device sets its time zone.
func DefaultPlanningProfile() Profile {
	p := Profile{ID: profileID, Timezone: "UTC", WeekStart: "monday", ReserveMinutes: 60, FocusSessionMinutes: 45, DefaultFlexibleMinutes: DefaultFlexibleMinutes, Revision: 1}
	p.DailyCapacityMinutes = LongestDayMinutes(DefaultWeeklyHours(p.Timezone))
	return p
}

func readPlanningProfile(ctx context.Context, db database.SQLExecutor, owner string) (Profile, error) {
	var p Profile
	var updated int64
	err := db.QueryRowContext(ctx, `SELECT id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at
		FROM actor_planning_profiles WHERE owner_subject=? AND id=?`, owner, profileID).
		Scan(&p.ID, &p.Timezone, &p.WeekStart, &p.DailyCapacityMinutes, &p.ReserveMinutes, &p.FocusSessionMinutes, &p.Revision, &updated)
	if err != nil {
		return Profile{}, err
	}
	p.UpdatedAt = time.Unix(updated, 0).UTC()
	hours, err := ReadWeeklyHours(ctx, db, owner)
	if err != nil {
		return Profile{}, err
	}
	p.DailyCapacityMinutes = LongestDayMinutes(hours.Windows)
	p.DefaultFlexibleMinutes, err = ReadDefaultFlexibleMinutes(ctx, db, owner)
	return p, err
}

// ReadDefaultFlexibleMinutes is the owner's length for flexible work with no
// estimate, DefaultFlexibleMinutes until they choose one.
func ReadDefaultFlexibleMinutes(ctx context.Context, db database.SQLExecutor, owner string) (int, error) {
	minutes := DefaultFlexibleMinutes
	err := db.QueryRowContext(ctx, `SELECT minutes FROM actor_flexible_defaults WHERE owner_subject=? AND id='default'`, owner).Scan(&minutes)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultFlexibleMinutes, nil
	}
	return minutes, err
}

func readAvailabilityWindows(ctx context.Context, db database.SQLExecutor, owner string) ([]AvailabilityWindow, error) {
	rows, err := db.QueryContext(ctx, `SELECT id,weekday,start_minute,end_minute,timezone,effective_start_date,effective_end_date,priority,revision FROM actor_availability_rules WHERE owner_subject=? ORDER BY weekday,start_minute,id`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var windows []AvailabilityWindow
	for rows.Next() {
		var w AvailabilityWindow
		if err := rows.Scan(&w.ID, &w.Weekday, &w.StartMinute, &w.EndMinute, &w.Timezone, &w.EffectiveStartDate, &w.EffectiveEndDate, &w.Priority, &w.Revision); err != nil {
			return nil, err
		}
		windows = append(windows, w)
	}
	return windows, rows.Err()
}

// InspectPlanningProfile returns the current policy without creating a row.
func InspectPlanningProfile(ctx context.Context, db database.SQLExecutor) (Profile, error) {
	owner, err := workspaceOwner(ctx)
	if err != nil {
		return Profile{}, err
	}
	p, err := readPlanningProfile(ctx, db, owner)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultPlanningProfile(), nil
	}
	return p, err
}

func (r *sqliteRepository) Get(ctx context.Context) (Profile, error) {
	owner, err := workspaceOwner(ctx)
	if err != nil {
		return Profile{}, err
	}
	p, err := readPlanningProfile(ctx, r.db, owner)
	if !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	p = DefaultPlanningProfile()
	p.UpdatedAt = r.clock.Now().UTC()
	_, err = r.db.ExecContext(ctx, `INSERT OR IGNORE INTO actor_planning_profiles (owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES (?,?,?,?,?,?,?,?,?)`,
		owner, p.ID, p.Timezone, p.WeekStart, p.DailyCapacityMinutes, p.ReserveMinutes, p.FocusSessionMinutes, p.Revision, p.UpdatedAt.Unix())
	if err != nil {
		return Profile{}, err
	}
	return readPlanningProfile(ctx, r.db, owner)
}

func (r *sqliteRepository) Update(ctx context.Context, in UpdateInput) (Profile, error) {
	owner, err := workspaceOwner(ctx)
	if err != nil {
		return Profile{}, err
	}
	now := r.clock.Now().UTC()
	current, err := r.Get(ctx)
	if err != nil {
		return Profile{}, err
	}
	// The stored capacity follows the hours (D2) for v1 backup readers.
	res, err := r.db.ExecContext(ctx, `UPDATE actor_planning_profiles SET timezone=?,week_start=?,daily_capacity_minutes=?,reserve_minutes=?,focus_session_minutes=?,revision=revision+1,updated_at=? WHERE owner_subject=? AND id=? AND revision=?`, in.Timezone, in.WeekStart, current.DailyCapacityMinutes, in.ReserveMinutes, in.FocusSessionMinutes, now.Unix(), owner, profileID, in.ExpectedRevision)
	if err != nil {
		return Profile{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Profile{}, err
	}
	if n != 1 {
		return Profile{}, ErrRevisionConflict{}
	}
	if in.DefaultFlexibleMinutes != 0 {
		if _, err := r.db.ExecContext(ctx, `INSERT INTO actor_flexible_defaults(owner_subject,id,minutes) VALUES(?,'default',?)
			ON CONFLICT(owner_subject,id) DO UPDATE SET minutes=excluded.minutes`, owner, in.DefaultFlexibleMinutes); err != nil {
			return Profile{}, err
		}
	}
	return r.Get(ctx)
}

func (r *sqliteRepository) ListAvailability(ctx context.Context) (Availability, error) {
	owner, err := workspaceOwner(ctx)
	if err != nil {
		return Availability{}, err
	}
	p, err := r.Get(ctx)
	if err != nil {
		return Availability{}, err
	}
	hours, err := ReadWeeklyHours(ctx, r.db, owner)
	if err != nil {
		return Availability{}, err
	}
	a := Availability{Revision: p.Revision, Windows: hours.Windows, DefaultHours: hours.Default}
	erows, err := r.db.QueryContext(ctx, `SELECT id,date,start_minute,end_minute,kind,reason,revision FROM actor_availability_exceptions WHERE owner_subject=? ORDER BY date,start_minute,id`, owner)
	if err != nil {
		return Availability{}, err
	}
	defer erows.Close()
	for erows.Next() {
		var e AvailabilityException
		if err := erows.Scan(&e.ID, &e.Date, &e.StartMinute, &e.EndMinute, &e.Kind, &e.Reason, &e.Revision); err != nil {
			return Availability{}, err
		}
		a.Exceptions = append(a.Exceptions, e)
	}
	return a, erows.Err()
}

func (r *sqliteRepository) ReplaceAvailability(ctx context.Context, in AvailabilityInput) (Availability, error) {
	owner, err := workspaceOwner(ctx)
	if err != nil {
		return Availability{}, err
	}
	p, err := r.Get(ctx)
	if err != nil {
		return Availability{}, err
	}
	if p.Revision != in.ExpectedRevision {
		return Availability{}, ErrRevisionConflict{}
	}
	db, ok := r.db.(sqlTransactor)
	if !ok {
		return Availability{}, errors.New("workspace database does not support transactions")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Availability{}, err
	}
	defer tx.Rollback()
	now := r.clock.Now().UTC().Unix()
	if _, err = tx.ExecContext(ctx, `DELETE FROM actor_availability_rules WHERE owner_subject=?`, owner); err != nil {
		return Availability{}, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM actor_availability_exceptions WHERE owner_subject=?`, owner); err != nil {
		return Availability{}, err
	}
	for i, w := range in.Windows {
		id := w.ID
		if id == "" {
			id = fmt.Sprintf("window-%d", i+1)
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO actor_availability_rules (owner_subject,id,weekday,start_minute,end_minute,timezone,effective_start_date,effective_end_date,priority,revision) VALUES (?,?,?,?,?,?,?,?,?,?)`, owner, id, w.Weekday, w.StartMinute, w.EndMinute, w.Timezone, w.EffectiveStartDate, w.EffectiveEndDate, w.Priority, p.Revision+1); err != nil {
			return Availability{}, err
		}
	}
	for i, e := range in.Exceptions {
		id := e.ID
		if id == "" {
			id = fmt.Sprintf("exception-%d", i+1)
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO actor_availability_exceptions (owner_subject,id,date,start_minute,end_minute,kind,reason,revision) VALUES (?,?,?,?,?,?,?,?)`, owner, id, e.Date, e.StartMinute, e.EndMinute, e.Kind, e.Reason, p.Revision+1); err != nil {
			return Availability{}, err
		}
	}
	res, err := tx.ExecContext(ctx, `UPDATE actor_planning_profiles SET daily_capacity_minutes=?,revision=revision+1,updated_at=? WHERE owner_subject=? AND id=? AND revision=?`, LongestDayMinutes(in.Windows), now, owner, profileID, in.ExpectedRevision)
	if err != nil {
		return Availability{}, err
	}
	if n, affectedErr := res.RowsAffected(); affectedErr != nil {
		return Availability{}, affectedErr
	} else if n != 1 {
		return Availability{}, ErrRevisionConflict{}
	}
	// Saved hours replace the default week for good, even when every day is off.
	if _, err = tx.ExecContext(ctx, `INSERT INTO actor_weekly_hours_state (owner_subject,id,set_at) VALUES (?,?,?)
		ON CONFLICT(owner_subject,id) DO UPDATE SET set_at=excluded.set_at`, owner, profileID, now); err != nil {
		return Availability{}, err
	}
	if err := tx.Commit(); err != nil {
		return Availability{}, err
	}
	return r.ListAvailability(ctx)
}
