package supplement

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	"nutrition-planner/internal/decimalx"
)

type sqliteRepository struct {
	db    database.SQLTxExecutor
	clock schedule.Clock
}

func NewSQLiteRepository(db database.SQLTxExecutor, clock schedule.Clock) Repository {
	return &sqliteRepository{db: db, clock: clock}
}

func (r *sqliteRepository) Create(ctx context.Context, s Schedule) (Schedule, error) {
	if err := Validate(s); err != nil {
		return Schedule{}, err
	}
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	if s.Revision == 0 {
		s.Revision = 1
	}
	if s.CreatedAt.IsZero() {
		s.CreatedAt = r.clock.Now().UTC()
	}
	s.LocalTimes = slices.Clone(s.LocalTimes)
	slices.Sort(s.LocalTimes)
	now := s.CreatedAt.Format(time.RFC3339Nano)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Schedule{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO supplement_schedules(id,workspace_id,current_revision,created_at,updated_at) VALUES(?,?,?,?,?)`, s.ID, s.WorkspaceID, s.Revision, now, now); err != nil {
		return Schedule{}, fmt.Errorf("insert supplement schedule: %w", err)
	}
	if err := InsertRevision(ctx, tx, s); err != nil {
		return Schedule{}, err
	}
	if err := tx.Commit(); err != nil {
		return Schedule{}, err
	}
	return s, nil
}

// InsertRevision stores schedule history while its caller holds the owning transaction.
func InsertRevision(ctx context.Context, tx *sql.Tx, s Schedule) error {
	weekdays, _ := json.Marshal(s.Weekdays)
	times, _ := json.Marshal(append([]string{}, s.LocalTimes...))
	_, err := tx.ExecContext(ctx, `INSERT INTO supplement_schedule_revisions(schedule_id,revision,workspace_id,product_revision_id,dose,dose_unit,weekdays_json,start_date,end_date,paused,confirmed,created_at,local_times_json) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, s.ID, s.Revision, s.WorkspaceID, s.ProductRevisionID, s.Dose.String(), s.DoseUnit, string(weekdays), s.StartDate, s.EndDate, boolInt(s.Paused), boolInt(s.Confirmed), s.CreatedAt.UTC().Format(time.RFC3339Nano), string(times))
	if err != nil {
		return fmt.Errorf("insert supplement revision: %w", err)
	}
	return nil
}

const revisionColumns = `v.schedule_id,v.revision,v.workspace_id,v.product_revision_id,v.dose,v.dose_unit,v.weekdays_json,v.start_date,v.end_date,v.paused,v.confirmed,v.created_at,v.local_times_json`

func (r *sqliteRepository) List(ctx context.Context, workspaceID string) ([]Schedule, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+revisionColumns+` FROM supplement_schedules s JOIN supplement_schedule_revisions v ON v.schedule_id=s.id AND v.revision=s.current_revision WHERE s.workspace_id=? ORDER BY s.updated_at DESC,s.id`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSchedules(rows)
}

// ListRevisionHistory reads all revisions from the same snapshot as their references.
func ListRevisionHistory(ctx context.Context, tx *sql.Tx, workspaceID string) ([]Schedule, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+revisionColumns+` FROM supplement_schedule_revisions v JOIN supplement_schedules s ON s.id=v.schedule_id WHERE s.workspace_id=? ORDER BY v.schedule_id,v.revision`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSchedules(rows)
}

func scanSchedules(rows *sql.Rows) ([]Schedule, error) {
	var out []Schedule
	for rows.Next() {
		v, e := scan(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *sqliteRepository) Get(ctx context.Context, id, workspaceID string, revision int64) (Schedule, error) {
	return readRevision(ctx, r.db, id, workspaceID, revision)
}

func readRevision(ctx context.Context, db intakeExecutor, id, workspaceID string, revision int64) (Schedule, error) {
	row := db.QueryRowContext(ctx, `SELECT `+revisionColumns+` FROM supplement_schedule_revisions v WHERE v.schedule_id=? AND v.revision=? AND v.workspace_id=?`, id, revision, workspaceID)
	v, err := scan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Schedule{}, ErrNotFound{id, revision}
	}
	if err != nil {
		return Schedule{}, err
	}
	return v, nil
}

func (r *sqliteRepository) Update(ctx context.Context, in UpdateInput) (Schedule, error) {
	current, err := r.Get(ctx, in.ID, in.WorkspaceID, in.ExpectedRevision)
	if err != nil {
		return Schedule{}, err
	}
	next := current
	next.Revision++
	if in.ProductRevisionID != "" {
		next.ProductRevisionID = in.ProductRevisionID
	}
	next.Dose = in.Dose
	next.DoseUnit = in.DoseUnit
	next.StartDate = in.StartDate
	next.EndDate = in.EndDate
	next.Weekdays = in.Weekdays
	if in.LocalTimes != nil {
		next.LocalTimes = slices.Clone(*in.LocalTimes)
		slices.Sort(next.LocalTimes)
	}
	next.Paused = in.Paused
	next.Confirmed = in.Confirmed
	next.CreatedAt = r.clock.Now().UTC()
	if err = Validate(next); err != nil {
		return Schedule{}, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Schedule{}, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE supplement_schedules SET current_revision=?,updated_at=? WHERE id=? AND workspace_id=? AND current_revision=?`, next.Revision, next.CreatedAt.Format(time.RFC3339Nano), next.ID, next.WorkspaceID, in.ExpectedRevision)
	if err != nil {
		return Schedule{}, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return Schedule{}, err
	}
	if changed == 0 {
		var actual int64
		if err := tx.QueryRowContext(ctx, `SELECT current_revision FROM supplement_schedules WHERE id=? AND workspace_id=?`, in.ID, in.WorkspaceID).Scan(&actual); err != nil {
			return Schedule{}, err
		}
		return Schedule{}, ErrConflict{in.ID, in.ExpectedRevision, actual}
	}
	if err := InsertRevision(ctx, tx, next); err != nil {
		return Schedule{}, err
	}
	if err := tx.Commit(); err != nil {
		return Schedule{}, err
	}
	return next, nil
}

func scan(s interface{ Scan(...any) error }) (Schedule, error) {
	var v Schedule
	var dose, weekdays, created, times string
	var paused, confirmed int
	if err := s.Scan(&v.ID, &v.Revision, &v.WorkspaceID, &v.ProductRevisionID, &dose, &v.DoseUnit, &weekdays, &v.StartDate, &v.EndDate, &paused, &confirmed, &created, &times); err != nil {
		return Schedule{}, err
	}
	var err error
	v.Dose, err = decimalx.Parse(dose)
	if err != nil {
		return Schedule{}, err
	}
	if err = json.Unmarshal([]byte(weekdays), &v.Weekdays); err != nil {
		return Schedule{}, err
	}
	if times != "[]" {
		if err := json.Unmarshal([]byte(times), &v.LocalTimes); err != nil {
			return Schedule{}, err
		}
	}
	v.Paused = paused != 0
	v.Confirmed = confirmed != 0
	v.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return Schedule{}, err
	}
	if err := Validate(v); err != nil {
		return Schedule{}, fmt.Errorf("invalid persisted supplement schedule: %w", err)
	}
	return v, nil
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
