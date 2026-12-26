package work

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/calendar"
	"personal-planner/internal/workspace"
)

type SQLExecutor interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Store owns work items and every owner command on them. Commands that change
// when work happens run inside the canonical schedule writer so the work item,
// its reservations and the schedule revision change together.
type Store struct {
	db    SQLExecutor
	clock schedule.Clock
	newID func() string
}

type StoreOptions struct {
	IDGenerator func() string
}

func NewStore(db SQLExecutor, clock schedule.Clock, options StoreOptions) *Store {
	if options.IDGenerator == nil {
		options.IDGenerator = uuid.NewString
	}
	return &Store{db: db, clock: clock, newID: options.IDGenerator}
}

// triageExpression derives the triage state from the stored decision, the
// status and accepted reservations, so it can never disagree with Calendar.
const triageExpression = `CASE
	WHEN w.status='cancelled' THEN 'dropped'
	WHEN w.triage_decision='someday' THEN 'someday'
	WHEN w.status NOT IN ('open','in_progress','blocked') THEN 'planned'
	WHEN w.triage_decision='goal' THEN 'planned'
	WHEN EXISTS(SELECT 1 FROM calendar_allocations a WHERE a.work_item_id=w.id AND a.state='accepted') THEN 'planned'
	ELSE 'inbox' END`

const itemColumns = `w.id,w.title,w.description,w.remaining_minutes,w.original_estimate_minutes,w.source_label,w.status,
	w.kind,w.due_date,w.goal_id,w.triage_decision,w.snoozed_until,w.origin_ref,w.completed_at,w.revision,w.created_at,w.updated_at,` + triageExpression + `,
	(SELECT COUNT(*) FROM work_item_steps s WHERE s.work_item_id=w.id),
	(SELECT COUNT(*) FROM work_item_steps s WHERE s.work_item_id=w.id AND s.done=1),
	(SELECT COALESCE(MAX(a.local_date),'') FROM calendar_allocations a WHERE a.work_item_id=w.id AND a.state='accepted')`

func scanItem(row interface{ Scan(...any) error }) (WorkItem, error) {
	var item WorkItem
	var completed, created, updated string
	err := row.Scan(&item.ID, &item.Title, &item.Description, &item.RemainingMinutes, &item.OriginalEstimateMinutes,
		&item.SourceLabel, &item.Status, &item.Kind, &item.DueDate, &item.GoalID, &item.Decision, &item.SnoozedUntil, &item.OriginRef,
		&completed, &item.Revision, &created, &updated, &item.Triage, &item.StepsTotal, &item.StepsDone, &item.LatestReservedDate)
	if err != nil {
		return WorkItem{}, err
	}
	if item.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return WorkItem{}, err
	}
	if item.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated); err != nil {
		return WorkItem{}, err
	}
	if completed != "" && item.Status == StatusComplete {
		if item.CompletedAt, err = time.Parse(time.RFC3339Nano, completed); err != nil {
			return WorkItem{}, err
		}
	}
	return item, nil
}

func loadItem(ctx context.Context, db database.SQLExecutor, id string) (WorkItem, error) {
	item, err := scanItem(db.QueryRowContext(ctx, `SELECT `+itemColumns+` FROM work_items w WHERE w.id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return WorkItem{}, ErrWorkItemNotFound{id}
	}
	if err != nil {
		return WorkItem{}, fmt.Errorf("get work item %q: %w", id, err)
	}
	sources, err := calendar.WorkSourceIDs(ctx, db, []string{id})
	if err != nil {
		return WorkItem{}, fmt.Errorf("read work item %q source: %w", id, err)
	}
	item.CalendarSourceID = sources[id]
	return item, nil
}

// queryItems reads work items and the calendar source each belongs to.
func queryItems(ctx context.Context, db database.SQLExecutor, query string, args ...any) ([]WorkItem, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []WorkItem
	var ids []string
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
		ids = append(ids, item.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sources, err := calendar.WorkSourceIDs(ctx, db, ids)
	if err != nil {
		return nil, fmt.Errorf("read work sources: %w", err)
	}
	for i := range items {
		items[i].CalendarSourceID = sources[items[i].ID]
	}
	return items, nil
}

func (s *Store) Get(ctx context.Context, id string) (WorkItem, error) {
	if strings.TrimSpace(id) == "" {
		return WorkItem{}, ErrInvalidWorkItem{"id", "required"}
	}
	return loadItem(ctx, s.db, id)
}

func (s *Store) List(ctx context.Context, limit int, scope ListScope) ([]WorkItem, error) {
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, 1000)
	query := `SELECT ` + itemColumns + ` FROM work_items w WHERE `
	var args []any
	switch scope {
	case ScopeActive:
		query += `w.status IN ('open','in_progress','blocked') AND w.triage_decision<>'someday'`
	case ScopeCompleted:
		query += `w.status='complete'`
	case ScopeSomeday:
		query += `w.status IN ('open','in_progress','blocked') AND w.triage_decision='someday'`
	case ScopeDropped:
		query += `w.status='cancelled'`
	case ScopeMixed:
		query += `w.status NOT IN ('archived','source_managed','source_released')`
	default:
		return nil, ErrInvalidWorkItem{"scope", "unsupported work list scope"}
	}
	if scope == ScopeActive || scope == ScopeMixed {
		now, err := s.localNowOn(ctx, s.db)
		if err != nil {
			return nil, err
		}
		query += ` AND (w.snoozed_until='' OR w.snoozed_until<=?)`
		args = append(args, now.Format(time.DateOnly))
	}
	items, err := queryItems(ctx, s.db, query+` ORDER BY w.created_at DESC,w.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, fmt.Errorf("list work items: %w", err)
	}
	return items, nil
}

// ListInbox returns open, undecided work with no accepted reservation, oldest
// first. It is the work part of the Inbox read model.
func (s *Store) ListInbox(ctx context.Context, view TriageState) ([]WorkItem, error) {
	if view != TriageInbox && view != TriageSomeday {
		return nil, ErrInvalidWorkItem{"view", "choose the inbox or someday"}
	}
	items, err := queryItems(ctx, s.db, `SELECT `+itemColumns+` FROM work_items w
		WHERE w.status IN ('open','in_progress','blocked') AND (`+triageExpression+`)=?
		ORDER BY w.created_at,w.id LIMIT 500`, string(view))
	if err != nil {
		return nil, fmt.Errorf("list inbox work: %w", err)
	}
	return items, nil
}

// LocalNow is the current instant in the workspace timezone; UTC before a
// profile exists.
func (s *Store) LocalNow(ctx context.Context) (time.Time, error) { return s.localNowOn(ctx, s.db) }

func (s *Store) localNowOn(ctx context.Context, db database.SQLExecutor) (time.Time, error) {
	location := time.UTC
	principal, _ := identity.PrincipalFromContext(ctx)
	if owner := principal.OwnerSubject(); owner != "" {
		var err error
		location, err = workspace.ReadTimezone(ctx, db, owner)
		if err != nil {
			return time.Time{}, fmt.Errorf("read workspace timezone: %w", err)
		}
	}
	return s.clock.Now().In(location), nil
}

// write runs fn in one transaction holding the schedule writer.
func (s *Store) write(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := calendar.ScheduleWrite(ctx, s.db)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// InTx lets a composing read model (Inbox) run several work commands and its
// own records in one transaction holding the schedule writer.
func (s *Store) InTx(ctx context.Context, fn func(*sql.Tx) error) error { return s.write(ctx, fn) }

// commandTarget loads work for an owner command and enforces its revision and
// ownership. Zero expected skips the revision check.
func commandTarget(ctx context.Context, tx *sql.Tx, id string, expected int64) (WorkItem, error) {
	if strings.TrimSpace(id) == "" {
		return WorkItem{}, ErrInvalidWorkItem{"id", "required"}
	}
	item, err := loadItem(ctx, tx, id)
	if err != nil {
		return WorkItem{}, err
	}
	if item.Status == StatusArchived {
		return WorkItem{}, ErrWorkItemNotFound{id}
	}
	if item.ReadOnly() {
		return WorkItem{}, ErrReadOnly
	}
	if expected != 0 && expected != item.Revision {
		return WorkItem{}, ErrRevisionConflict
	}
	return item, nil
}

func (item WorkItem) active() bool {
	return item.Status == StatusOpen || item.Status == StatusInProgress || item.Status == StatusBlocked
}

func (s *Store) stamp() string { return s.clock.Now().UTC().Format(time.RFC3339Nano) }

// touch advances the revision of a work item changed by a command.
func (s *Store) touch(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `UPDATE work_items SET revision=revision+1,updated_at=? WHERE id=?`, s.stamp(), id)
	return err
}

func (s *Store) recordEvent(ctx context.Context, tx *sql.Tx, id, kind string, detail any) error {
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO work_item_events(id,work_item_id,kind,detail_json,occurred_at) VALUES(?,?,?,?,?)`,
		s.newID(), id, kind, string(raw), s.stamp())
	return err
}

func goalExists(ctx context.Context, db database.SQLExecutor, goalID string) error {
	principal, _ := identity.PrincipalFromContext(ctx)
	var exists bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM goals g JOIN goal_owners o ON o.goal_id=g.id
		WHERE g.id=? AND o.owner_subject=?)`, goalID, principal.OwnerSubject()).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check goal: %w", err)
	}
	if !exists {
		return ErrInvalidWorkItem{"goal_id", "choose one of your goals"}
	}
	return nil
}
