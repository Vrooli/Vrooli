package fasting

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

type sqliteRepository struct {
	db    database.SQLExecutor
	clock schedule.Clock
}

func NewSQLiteRepository(db database.SQLExecutor, clock schedule.Clock) Repository {
	return &sqliteRepository{db: db, clock: clock}
}

func (r *sqliteRepository) Create(ctx context.Context, schedule Schedule) (Schedule, error) {
	return r.write(ctx, func(repo *sqliteRepository) (Schedule, error) { return repo.create(ctx, schedule) })
}

func (r *sqliteRepository) create(ctx context.Context, schedule Schedule) (Schedule, error) {
	if err := Validate(schedule); err != nil {
		return Schedule{}, err
	}
	if schedule.IdempotencyKey == "" {
		return Schedule{}, errors.New("idempotency_key: required")
	}
	hash, err := requestHash(schedule)
	if err != nil {
		return Schedule{}, err
	}
	var priorRaw, priorHash string
	err = r.db.QueryRowContext(ctx, `SELECT data_json,request_hash FROM fast_schedules WHERE workspace_id=? AND idempotency_key=?`, schedule.WorkspaceID, schedule.IdempotencyKey).Scan(&priorRaw, &priorHash)
	if err == nil {
		if priorHash != hash {
			return Schedule{}, ErrIdempotencyConflict{Key: schedule.IdempotencyKey}
		}
		return decode(priorRaw)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Schedule{}, err
	}
	if schedule.ID == "" {
		schedule.ID = uuid.NewString()
	}
	schedule.Revision = 1
	schedule.CreatedAt = r.clock.Now().UTC()
	raw, err := encode(schedule)
	if err != nil {
		return Schedule{}, err
	}
	stamp := schedule.CreatedAt.Format(time.RFC3339Nano)
	if _, err = r.db.ExecContext(ctx, `INSERT INTO fast_schedules(id,workspace_id,revision,data_json,idempotency_key,request_hash,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`, schedule.ID, schedule.WorkspaceID, schedule.Revision, raw, schedule.IdempotencyKey, hash, stamp, stamp); err != nil {
		return Schedule{}, fmt.Errorf("insert fast schedule: %w", err)
	}
	if _, err = r.db.ExecContext(ctx, `INSERT INTO fast_schedule_revisions(schedule_id,revision,workspace_id,data_json,created_at) VALUES(?,?,?,?,?)`, schedule.ID, schedule.Revision, schedule.WorkspaceID, raw, stamp); err != nil {
		return Schedule{}, fmt.Errorf("insert fast schedule revision: %w", err)
	}
	return schedule, nil
}

func (r *sqliteRepository) List(ctx context.Context, workspaceID string) ([]Schedule, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT data_json FROM fast_schedules WHERE workspace_id=? ORDER BY updated_at DESC,id`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Schedule
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		schedule, err := decode(raw)
		if err != nil {
			return nil, fmt.Errorf("decode fast schedule: %w", err)
		}
		if err := Validate(schedule); err != nil {
			return nil, fmt.Errorf("stored fast schedule is invalid: %w", err)
		}
		out = append(out, schedule)
	}
	return out, rows.Err()
}

func (r *sqliteRepository) Update(ctx context.Context, in UpdateInput) (Schedule, error) {
	return r.write(ctx, func(repo *sqliteRepository) (Schedule, error) { return repo.update(ctx, in) })
}

func (r *sqliteRepository) update(ctx context.Context, in UpdateInput) (Schedule, error) {
	if in.WorkspaceID == "" || in.ID == "" || in.ExpectedRevision < 1 {
		return Schedule{}, errors.New("workspace, schedule, and expected revision are required")
	}
	var current Schedule
	var raw string
	err := r.db.QueryRowContext(ctx, `SELECT data_json FROM fast_schedules WHERE id=? AND workspace_id=?`, in.ID, in.WorkspaceID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Schedule{}, ErrNotFound{ID: in.ID}
	}
	if err != nil {
		return Schedule{}, err
	}
	if err := json.Unmarshal([]byte(raw), &current); err != nil {
		return Schedule{}, err
	}
	if current.Revision != in.ExpectedRevision {
		return Schedule{}, ErrConflict{ID: in.ID, Expected: in.ExpectedRevision, Actual: current.Revision}
	}
	next := Schedule{ID: current.ID, Revision: current.Revision + 1, WorkspaceID: current.WorkspaceID, StartDate: in.StartDate, StartTime: in.StartTime, Timezone: in.Timezone, DurationMinutes: in.DurationMinutes, Weekdays: in.Weekdays, EndDate: in.EndDate, Active: in.Active, CreatedAt: r.clock.Now().UTC()}
	if err := Validate(next); err != nil {
		return Schedule{}, err
	}
	raw, err = encode(next)
	if err != nil {
		return Schedule{}, err
	}
	stamp := next.CreatedAt.Format(time.RFC3339Nano)
	result, err := r.db.ExecContext(ctx, `UPDATE fast_schedules SET revision=?,data_json=?,updated_at=? WHERE id=? AND workspace_id=? AND revision=?`, next.Revision, raw, stamp, next.ID, next.WorkspaceID, in.ExpectedRevision)
	if err != nil {
		return Schedule{}, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return Schedule{}, err
	}
	if changed != 1 {
		return Schedule{}, ErrConflict{ID: in.ID, Expected: in.ExpectedRevision, Actual: next.Revision - 1}
	}
	if _, err := r.db.ExecContext(ctx, `INSERT INTO fast_schedule_revisions(schedule_id,revision,workspace_id,data_json,created_at) VALUES(?,?,?,?,?)`, next.ID, next.Revision, next.WorkspaceID, raw, stamp); err != nil {
		return Schedule{}, fmt.Errorf("insert fast schedule revision: %w", err)
	}
	return next, nil
}

func (r *sqliteRepository) write(ctx context.Context, operation func(*sqliteRepository) (Schedule, error)) (Schedule, error) {
	if tx, ok := r.db.(*sql.Tx); ok {
		return operation(&sqliteRepository{db: tx, clock: r.clock})
	}
	db, ok := r.db.(database.SQLTxExecutor)
	if !ok {
		return Schedule{}, errors.New("fast schedule writes require a transaction")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Schedule{}, err
	}
	defer tx.Rollback()
	schedule, err := operation(&sqliteRepository{db: tx, clock: r.clock})
	if err != nil {
		return Schedule{}, err
	}
	if err := tx.Commit(); err != nil {
		return Schedule{}, err
	}
	return schedule, nil
}
