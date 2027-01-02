package work

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"personal-planner/internal/calendar"

	"github.com/vrooli/api-core/database"
)

// Origin work is flexible work whose facts another app owns: an app's time
// request or a Portfolio action. Planner keeps one work item per origin
// reference ("<app>:<record>", apps.OriginRef) and the planner places it like
// any other flexible work. The app's facts (title, note, length, due day)
// arrive through SyncOriginWork; the owner's decisions (done, dropped,
// someday, goal) stay the owner's.

// OriginWork is one app record's facts.
type OriginWork struct {
	OriginRef, Title, Description, SourceLabel string
	// DueDate is YYYY-MM-DD or "".
	DueDate string
	// Minutes 0 means unknown: the owner's default length applies.
	Minutes int
	Kind    Kind
	// Renew starts a new work item when the last one for the origin is no
	// longer active (the app asked again after Planner let it go). Without
	// it, finished or dropped work is never brought back.
	Renew bool
}

// SyncOriginWorkTx creates the work item for in.OriginRef, or replaces its
// facts when the app changed them. Call it only when the source record
// changed: the facts overwrite the owner's edits to the same fields. Work the
// owner finished or dropped is returned unchanged; it is never reopened.
func (s *Store) SyncOriginWorkTx(ctx context.Context, tx *sql.Tx, in OriginWork) (WorkItem, error) {
	title, err := normalizeTitle(in.Title)
	if err != nil {
		return WorkItem{}, err
	}
	if err := errors.Join(validateDescription(in.Description), validateEffortMinutes(in.Minutes), validateKind(in.Kind),
		validateOptionalDate("due_date", in.DueDate)); err != nil {
		return WorkItem{}, err
	}
	if in.OriginRef == "" {
		return WorkItem{}, ErrInvalidWorkItem{"origin_ref", "required"}
	}
	now := s.clock.Now().UTC()
	current, err := originItem(ctx, tx, in.OriginRef)
	if err == nil && !current.active() && in.Renew {
		err = ErrWorkItemNotFound{in.OriginRef}
	}
	switch {
	case errors.As(err, new(ErrWorkItemNotFound)):
		item := WorkItem{ID: s.newID(), Title: title, Description: in.Description, RemainingMinutes: in.Minutes,
			SourceLabel: in.SourceLabel, Kind: in.Kind, DueDate: in.DueDate, OriginRef: in.OriginRef, CreatedAt: now, UpdatedAt: now}
		if err := insertWorkItem(ctx, tx, item); err != nil {
			return WorkItem{}, err
		}
		return loadItem(ctx, tx, item.ID)
	case err != nil:
		return WorkItem{}, err
	case !current.active():
		return current, nil
	}
	if current.Title == title && current.Description == in.Description && current.RemainingMinutes == in.Minutes &&
		current.DueDate == in.DueDate && current.SourceLabel == in.SourceLabel && current.Kind == in.Kind {
		return current, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE work_items SET title=?,description=?,remaining_minutes=?,due_date=?,source_label=?,kind=?,
		revision=revision+1,updated_at=? WHERE id=?`, title, in.Description, in.Minutes, in.DueDate, in.SourceLabel, string(in.Kind),
		now.Format(time.RFC3339Nano), current.ID); err != nil {
		return WorkItem{}, fmt.Errorf("refresh origin work %q: %w", current.ID, err)
	}
	return loadItem(ctx, tx, current.ID)
}

// CloseOriginWorkTx lets the work for an origin go because its app withdrew
// it: unfinished work is cancelled and its unstarted reservations released.
// Finished work and unknown origins are left alone.
func (s *Store) CloseOriginWorkTx(ctx context.Context, tx *sql.Tx, originRef string) error {
	item, err := originItem(ctx, tx, originRef)
	if errors.As(err, new(ErrWorkItemNotFound)) {
		return nil
	}
	if err != nil || !item.active() {
		return err
	}
	now, err := s.localNowOn(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := calendar.ReleaseWorkSlots(ctx, tx, item.ID, now); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE work_items SET status='cancelled',revision=revision+1,updated_at=? WHERE id=?`,
		s.clock.Now().UTC().Format(time.RFC3339Nano), item.ID)
	return err
}

// OriginWorkItems returns the work for each origin reference that has some.
func OriginWorkItems(ctx context.Context, db database.SQLExecutor, refs []string) (map[string]WorkItem, error) {
	out := make(map[string]WorkItem, len(refs))
	for _, ref := range refs {
		item, err := originItem(ctx, db, ref)
		if errors.As(err, new(ErrWorkItemNotFound)) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[ref] = item
	}
	return out, nil
}

func originItem(ctx context.Context, db database.SQLExecutor, ref string) (WorkItem, error) {
	var id string
	err := db.QueryRowContext(ctx, `SELECT id FROM work_items WHERE origin_ref=? ORDER BY created_at DESC,rowid DESC LIMIT 1`, ref).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkItem{}, ErrWorkItemNotFound{ref}
	}
	if err != nil {
		return WorkItem{}, err
	}
	return loadItem(ctx, db, id)
}
