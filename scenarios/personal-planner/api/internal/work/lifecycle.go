package work

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/schedule"
)

var (
	ErrArchiveChanged  = errors.New("task archive changed; reload before trying again")
	ErrArchiveCalendar = errors.New("a released time slot is now in use; move the conflict before restoring the task")
	ErrCurrentFocus    = errors.New("end the task's current focus session first")
	ErrDeletionPreview = errors.New("review the current deletion summary before confirming")
)

type Lifecycle struct {
	db                 SQLExecutor
	clock              schedule.Clock
	archiveAllocations func(context.Context, *sql.Tx, string, time.Time) error
	restoreAllocations func(context.Context, *sql.Tx, string, time.Time) error
}

func NewLifecycle(db SQLExecutor, clock schedule.Clock,
	archive, restore func(context.Context, *sql.Tx, string, time.Time) error,
) *Lifecycle {
	return &Lifecycle{db: db, clock: clock, archiveAllocations: archive, restoreAllocations: restore}
}

type LifecycleTask struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	ArchivedAt      string `json:"archived_at,omitempty"`
	ArchiveRevision string `json:"archive_revision,omitempty"`
}

type DeletionPreview struct {
	Task           LifecycleTask `json:"task"`
	Allocations    int           `json:"allocations"`
	Actuals        int           `json:"actuals"`
	FocusSessions  int           `json:"focus_sessions"`
	MilestoneLinks int           `json:"milestone_links"`
	Digest         string        `json:"digest"`
}

func (s *Lifecycle) List(ctx context.Context, archived bool, search string) ([]LifecycleTask, error) {
	query := `SELECT w.id,w.title,COALESCE(a.archived_at,''),COALESCE(a.revision,'')
		FROM work_items w LEFT JOIN work_item_archives a ON a.work_item_id=w.id WHERE `
	if archived {
		query += "a.work_item_id IS NOT NULL"
	} else {
		query += "a.work_item_id IS NULL AND w.status NOT IN ('archived','source_managed','source_released')"
	}
	query += " AND instr(lower(w.title),lower(?))>0 ORDER BY w.updated_at DESC,w.id LIMIT 100"
	rows, err := s.db.QueryContext(ctx, query, strings.TrimSpace(search))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LifecycleTask{}
	for rows.Next() {
		var task LifecycleTask
		if err := rows.Scan(&task.ID, &task.Title, &task.ArchivedAt, &task.ArchiveRevision); err != nil {
			return nil, err
		}
		out = append(out, task)
	}
	return out, rows.Err()
}

func (s *Lifecycle) Archive(ctx context.Context, owner, id string) (LifecycleTask, error) {
	tx, err := s.startWrite(ctx)
	if err != nil {
		return LifecycleTask{}, err
	}
	defer tx.Rollback()
	var task LifecycleTask
	var status string
	err = tx.QueryRowContext(ctx, `SELECT w.id,w.title,w.status,COALESCE(a.archived_at,''),COALESCE(a.revision,'')
		FROM work_items w LEFT JOIN work_item_archives a ON a.work_item_id=w.id WHERE w.id=?`, id).
		Scan(&task.ID, &task.Title, &status, &task.ArchivedAt, &task.ArchiveRevision)
	if errors.Is(err, sql.ErrNoRows) {
		return task, ErrWorkItemNotFound{ID: id}
	}
	if err != nil || task.ArchiveRevision != "" {
		return task, err
	}
	if status == "source_managed" || status == "source_released" {
		return task, ErrWorkItemNotFound{ID: id}
	}
	if status == "archived" {
		return task, ErrArchiveChanged
	}
	if err := noCurrentFocus(ctx, tx, id); err != nil {
		return task, err
	}
	now, err := s.localNow(ctx, tx, owner)
	if err != nil {
		return task, err
	}
	task.ArchiveRevision = uuid.NewString()
	task.ArchivedAt = s.clock.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, `INSERT INTO work_item_archives(work_item_id,previous_status,archived_at,revision) VALUES(?,?,?,?)`,
		id, status, task.ArchivedAt, task.ArchiveRevision); err != nil {
		return task, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE work_items SET status='archived',updated_at=?,revision=revision+1 WHERE id=?`, task.ArchivedAt, id); err != nil {
		return task, err
	}
	if err := s.archiveAllocations(ctx, tx, id, now); err != nil {
		return task, err
	}
	return task, finishLifecycle(ctx, tx)
}

func (s *Lifecycle) Undo(ctx context.Context, owner, id, revision string) error {
	if revision == "" {
		return ErrArchiveChanged
	}
	tx, err := s.startWrite(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var previous, current string
	err = tx.QueryRowContext(ctx, `SELECT a.previous_status,a.revision FROM work_item_archives a JOIN work_items w ON w.id=a.work_item_id WHERE w.id=? AND w.status='archived'`, id).Scan(&previous, &current)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrWorkItemNotFound{ID: id}
	}
	if err != nil {
		return err
	}
	if current != revision {
		return ErrArchiveChanged
	}
	now, err := s.localNow(ctx, tx, owner)
	if err != nil {
		return err
	}
	if err := s.restoreAllocations(ctx, tx, id, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE work_items SET status=?,updated_at=?,revision=revision+1 WHERE id=?`, previous, s.clock.Now().UTC().Format(time.RFC3339Nano), id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM work_item_archives WHERE work_item_id=?`, id); err != nil {
		return err
	}
	return finishLifecycle(ctx, tx)
}

func (s *Lifecycle) DeletionPreview(ctx context.Context, owner, id string) (DeletionPreview, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return DeletionPreview{}, err
	}
	defer tx.Rollback()
	return deletionPreview(ctx, tx, owner, id)
}

func deletionPreview(ctx context.Context, tx *sql.Tx, owner, id string) (DeletionPreview, error) {
	var p DeletionPreview
	err := tx.QueryRowContext(ctx, `SELECT w.id,w.title,a.archived_at,a.revision,
		(SELECT COUNT(*) FROM calendar_allocations WHERE work_item_id=w.id),
		(SELECT COUNT(*) FROM manual_actuals WHERE work_item_id=w.id),
		(SELECT COUNT(*) FROM focus_sessions WHERE work_item_id=w.id),
		(SELECT COUNT(*) FROM milestone_work_links WHERE work_item_id=w.id)
		FROM work_items w JOIN work_item_archives a ON a.work_item_id=w.id WHERE w.id=? AND w.status='archived'`, id).
		Scan(&p.Task.ID, &p.Task.Title, &p.Task.ArchivedAt, &p.Task.ArchiveRevision, &p.Allocations, &p.Actuals, &p.FocusSessions, &p.MilestoneLinks)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrWorkItemNotFound{ID: id}
	}
	if err != nil {
		return p, err
	}
	if err := noCurrentFocus(ctx, tx, id); err != nil {
		return p, err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return p, err
	}
	sum := sha256.Sum256(append([]byte(owner+"\x00"), raw...))
	p.Digest = hex.EncodeToString(sum[:])
	return p, nil
}

func (s *Lifecycle) Delete(ctx context.Context, owner, id, digest string) error {
	if len(digest) != 64 {
		return ErrDeletionPreview
	}
	tx, err := s.startWrite(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	preview, err := deletionPreview(ctx, tx, owner, id)
	var missing ErrWorkItemNotFound
	if errors.As(err, &missing) {
		if found, readErr := readDeletionReceipt(ctx, tx, id, digest); readErr != nil || found {
			return readErr
		}
	}
	if err != nil {
		return err
	}
	if preview.Digest != digest {
		return ErrDeletionPreview
	}
	if err := deleteWorkPayloads(ctx, tx, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO work_item_deletion_receipts(id_digest,preview_digest) VALUES(?,?)`, lifecycleDigest(id), digest); err != nil {
		return err
	}
	return finishLifecycle(ctx, tx)
}

func (s *Lifecycle) startWrite(ctx context.Context) (*sql.Tx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE calendar_schedule_state SET revision=revision WHERE id='default'`); err != nil {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			return nil, errors.Join(err, fmt.Errorf("rollback lifecycle write: %w", rollbackErr))
		}
		return nil, err
	}
	return tx, nil
}

func (s *Lifecycle) localNow(ctx context.Context, tx *sql.Tx, owner string) (time.Time, error) {
	var zone string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT timezone FROM actor_planning_profiles WHERE owner_subject=? AND id='default'),'UTC')`, owner).Scan(&zone)
	if err != nil {
		return time.Time{}, err
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, err
	}
	return s.clock.Now().In(location), nil
}

func noCurrentFocus(ctx context.Context, tx *sql.Tx, id string) error {
	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM focus_sessions WHERE work_item_id=? AND state IN ('running','paused'))`, id).Scan(&active); err != nil {
		return err
	}
	if active {
		return ErrCurrentFocus
	}
	return nil
}

func finishLifecycle(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `UPDATE calendar_schedule_state SET revision=revision+1 WHERE id='default'`); err != nil {
		return fmt.Errorf("invalidate schedule proposals: %w", err)
	}
	return tx.Commit()
}

func readDeletionReceipt(ctx context.Context, tx *sql.Tx, id, digest string) (bool, error) {
	var found bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM work_item_deletion_receipts WHERE id_digest=? AND preview_digest=?)`,
		lifecycleDigest(id), digest).Scan(&found)
	return found, err
}
