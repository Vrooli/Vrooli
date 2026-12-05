package work

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/goals"
	"personal-planner/internal/workspace"
)

type (
	SQLExecutor interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
		ExecContext(context.Context, string, ...any) (sql.Result, error)
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}
	sqliteRepository struct {
		db          SQLExecutor
		clock       schedule.Clock
		idGenerator func() string
	}
)

func NewSQLiteRepository(db SQLExecutor, clock schedule.Clock) Repository {
	return NewSQLiteRepositoryWithOptions(db, clock, RepositoryOptions{})
}

type RepositoryOptions struct {
	IDGenerator func() string
}

func NewSQLiteRepositoryWithOptions(db SQLExecutor, clock schedule.Clock, options RepositoryOptions) Repository {
	if options.IDGenerator == nil {
		options.IDGenerator = uuid.NewString
	}
	return &sqliteRepository{db: db, clock: clock, idGenerator: options.IDGenerator}
}

func (s *sqliteRepository) Create(ctx context.Context, item WorkItem, key string) (WorkItem, error) {
	item.Status = StatusOpen
	if item.ID == "" {
		item.ID = s.idGenerator()
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = s.clock.Now().UTC()
	}
	if item.UpdatedAt.IsZero() {
		item.UpdatedAt = item.CreatedAt
	}
	if key == "" {
		if err := insertWorkItem(ctx, s.db, item); err != nil {
			return WorkItem{}, err
		}
		return item, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return WorkItem{}, fmt.Errorf("begin work item create: %w", err)
	}
	defer tx.Rollback()
	receipt, err := json.Marshal(item)
	if err != nil {
		return WorkItem{}, fmt.Errorf("encode work item create receipt: %w", err)
	}
	// Claim the key before reading so concurrent transactions resolve through
	// the unique index without a read-to-write lock upgrade.
	result, err := tx.ExecContext(ctx, `INSERT INTO work_item_create_receipts (idempotency_key,result_json) VALUES (?,?) ON CONFLICT (idempotency_key) DO NOTHING`, key, string(receipt))
	if err != nil {
		return WorkItem{}, fmt.Errorf("claim work item create key: %w", err)
	}
	claimed, err := result.RowsAffected()
	if err != nil {
		return WorkItem{}, fmt.Errorf("check work item create key: %w", err)
	}
	if claimed == 0 {
		return readWorkItemCreateReceipt(ctx, tx, item, key)
	}
	var erased bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM deleted_work_create_keys WHERE key_digest=?)`,
		lifecycleDigest(key)).Scan(&erased); err != nil {
		return WorkItem{}, err
	}
	if erased {
		return WorkItem{}, ErrCreateConflict{}
	}
	if err := insertWorkItem(ctx, tx, item); err != nil {
		return WorkItem{}, err
	}
	if err := tx.Commit(); err != nil {
		return WorkItem{}, fmt.Errorf("commit work item create: %w", err)
	}
	return item, nil
}

func insertWorkItem(ctx context.Context, db database.SchemaExecer, item WorkItem) error {
	_, err := db.ExecContext(ctx, `INSERT INTO work_items (id,title,description,remaining_minutes,original_estimate_minutes,status,source_label,created_at,updated_at) VALUES (?,?,?,?,?,'open',?,?,?)`, item.ID, item.Title, item.Description, item.RemainingMinutes, item.RemainingMinutes, item.SourceLabel, item.CreatedAt.Format(time.RFC3339Nano), item.UpdatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("insert work item %q: %w", item.ID, err)
	}
	return nil
}

func readWorkItemCreateReceipt(ctx context.Context, tx *sql.Tx, item WorkItem, key string) (WorkItem, error) {
	var receipt string
	if err := tx.QueryRowContext(ctx, `SELECT result_json FROM work_item_create_receipts WHERE idempotency_key=?`, key).Scan(&receipt); err != nil {
		return WorkItem{}, fmt.Errorf("read work item create receipt: %w", err)
	}
	var original WorkItem
	if err := json.Unmarshal([]byte(receipt), &original); err != nil {
		return WorkItem{}, fmt.Errorf("decode work item create receipt: %w", err)
	}
	if original.Title != item.Title || original.Description != item.Description || original.RemainingMinutes != item.RemainingMinutes || original.SourceLabel != item.SourceLabel {
		return WorkItem{}, ErrCreateConflict{}
	}
	if original.Status == "" {
		// Older create receipts predate the status projection; creation
		// always wrote open, even when the item was completed later.
		original.Status = StatusOpen
	}
	return original, nil
}

func (s *sqliteRepository) Get(ctx context.Context, id string) (WorkItem, error) {
	var item WorkItem
	var created, updated string
	err := s.db.QueryRowContext(ctx, `SELECT id,title,description,remaining_minutes,source_label,status,created_at,updated_at FROM work_items WHERE id = ?`, id).Scan(&item.ID, &item.Title, &item.Description, &item.RemainingMinutes, &item.SourceLabel, &item.Status, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkItem{}, ErrWorkItemNotFound{id}
	}
	if err != nil {
		return WorkItem{}, fmt.Errorf("get work item %q: %w", id, err)
	}
	item.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return WorkItem{}, err
	}
	item.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	return item, err
}

func (s *sqliteRepository) List(ctx context.Context, limit int, scope ListScope) ([]WorkItem, error) {
	query := `SELECT id,title,description,remaining_minutes,source_label,status,created_at,updated_at FROM work_items WHERE `
	var args []any
	switch scope {
	case ScopeActive:
		query += `status IN ('open','in_progress','blocked')`
	case ScopeCompleted:
		query += `status='complete'`
	case ScopeMixed:
		query += `status NOT IN ('archived','source_managed','source_released')`
	default:
		return nil, ErrInvalidWorkItem{"scope", "unsupported work list scope"}
	}
	if scope != ScopeCompleted {
		location := time.UTC
		principal, _ := identity.PrincipalFromContext(ctx)
		if owner := principal.OwnerSubject(); owner != "" {
			var err error
			location, err = workspace.ReadTimezone(ctx, s.db, owner)
			if err != nil {
				return nil, fmt.Errorf("read work list timezone: %w", err)
			}
		}
		query += ` AND (snoozed_until='' OR snoozed_until<=?)`
		args = append(args, s.clock.Now().In(location).Format(time.DateOnly))
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY created_at DESC,id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, fmt.Errorf("list work items: %w", err)
	}
	defer rows.Close()
	var result []WorkItem
	for rows.Next() {
		var item WorkItem
		var created, updated string
		if err := rows.Scan(&item.ID, &item.Title, &item.Description, &item.RemainingMinutes, &item.SourceLabel, &item.Status, &created, &updated); err != nil {
			return nil, err
		}
		item.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
		if err != nil {
			return nil, err
		}
		item.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *sqliteRepository) Snooze(ctx context.Context, id, until, reason string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin snooze for work item %q: %w", id, err)
	}
	defer tx.Rollback()

	now := s.clock.Now().UTC().Format(time.RFC3339Nano)
	result, err := tx.ExecContext(ctx, `UPDATE work_items SET snoozed_until=?,updated_at=? WHERE id=? AND status NOT IN ('complete','archived','source_managed','source_released')`, until, now, id)
	if err != nil {
		return fmt.Errorf("snooze work item %q: %w", id, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrWorkItemNotFound{id}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO work_item_snoozes(id,work_item_id,until_date,reason,created_at) VALUES (?,?,?,?,?)`, s.idGenerator(), id, until, reason, now); err != nil {
		return fmt.Errorf("record snooze for work item %q: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit snooze for work item %q: %w", id, err)
	}
	return nil
}

func (s *sqliteRepository) UpdateEstimate(ctx context.Context, id string, minutes int, reason string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin estimate update for work item %q: %w", id, err)
	}
	defer tx.Rollback()

	var previous int
	var status string
	if err := tx.QueryRowContext(ctx, `SELECT remaining_minutes,status FROM work_items WHERE id=?`, id).Scan(&previous, &status); errors.Is(err, sql.ErrNoRows) {
		return ErrWorkItemNotFound{id}
	} else if err != nil {
		return fmt.Errorf("read work item %q for estimate update: %w", id, err)
	} else if status == "source_managed" || status == "source_released" {
		return ErrWorkItemNotFound{ID: id}
	} else if status == "complete" || status == "archived" {
		return ErrInvalidWorkItem{"id", "completed or archived work items cannot be re-estimated"}
	}
	now := s.clock.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, `UPDATE work_items SET remaining_minutes=?,updated_at=? WHERE id=? AND status NOT IN ('complete','archived','source_managed','source_released')`, minutes, now, id); err != nil {
		return fmt.Errorf("update estimate for work item %q: %w", id, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO work_item_estimation_changes(id,work_item_id,previous_minutes,new_minutes,reason_code,changed_at) VALUES (?,?,?,?,?,?)`, s.idGenerator(), id, previous, minutes, reason, now); err != nil {
		return fmt.Errorf("record estimate change for %q: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit estimate update for work item %q: %w", id, err)
	}
	return nil
}

func (s *sqliteRepository) Complete(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin completion for work item %q: %w", id, err)
	}
	defer tx.Rollback()
	now := s.clock.Now().UTC()
	completedAt := now.Format(time.RFC3339Nano)
	result, err := tx.ExecContext(ctx, `UPDATE work_items SET status='complete',remaining_minutes=0,completed_at=?,updated_at=? WHERE id=? AND status NOT IN ('complete','archived','source_managed','source_released')`, completedAt, completedAt, id)
	if err != nil {
		return fmt.Errorf("complete work item %q: %w", id, err)
	}
	if count, err := result.RowsAffected(); err != nil {
		return err
	} else if count == 0 {
		var completed bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM work_items WHERE id=? AND status='complete')`, id).Scan(&completed); err != nil {
			return fmt.Errorf("resolve repeated work completion %q: %w", id, err)
		}
		if completed {
			return nil
		}
		return ErrWorkItemNotFound{id}
	}
	// Completing an item does not provide a measured actual. The estimate and
	// remaining estimate cannot be used to manufacture actual time or variance.
	if err := goals.CompleteWorkMilestones(ctx, tx, id, now); err != nil {
		return fmt.Errorf("advance linked milestones for work item %q: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit completion for work item %q: %w", id, err)
	}
	return nil
}
