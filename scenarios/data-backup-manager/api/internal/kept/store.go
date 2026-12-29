package kept

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/api-core/database"
)

type store struct{ db database.SQLExecutor }

const copyColumns = `id, idempotency_key, name, folder, days, state, reason, reason_detail, description, left_out,
	destination_id, destination_name, snapshot_id, created_at, verified_at, keep_until`

const restoreColumns = `id, idempotency_key, copy_id, target, state, reason, reason_detail, created_at, finished_at`

func (s store) insertCopy(ctx context.Context, c Copy) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO kept_copies (id, idempotency_key, name, folder, days, state, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(idempotency_key) DO NOTHING`,
		c.ID, c.Key, c.Name, c.Folder, c.Days, c.State, stamp(c.CreatedAt))
	return err
}

// saveCopy writes what the worker learned. from is the state the row must
// still be in, so two writers never both move it.
func (s store) saveCopy(ctx context.Context, c Copy, from State) (bool, error) {
	about, err := json.Marshal(c.Description)
	if err != nil {
		return false, err
	}
	return changed(s.db.ExecContext(ctx, `UPDATE kept_copies SET name=?, days=?, state=?, reason=?, reason_detail=?, description=?,
		left_out=?, destination_id=?, destination_name=?, snapshot_id=?, verified_at=?, keep_until=? WHERE id=? AND state=?`,
		c.Name, c.Days, c.State, c.Reason, c.Detail, string(about), c.LeftOut, c.DestinationID, c.DestinationName, c.SnapshotID,
		stamp(c.VerifiedAt), stamp(c.KeepUntil), c.ID, from))
}

// startEnding refuses while a restore is reading the copy.
func (s store) startEnding(ctx context.Context, id string) (bool, error) {
	return changed(s.db.ExecContext(ctx, `UPDATE kept_copies SET state=? WHERE id=? AND state=? AND NOT EXISTS
		(SELECT 1 FROM kept_restores WHERE copy_id=kept_copies.id AND state=?)`, Ending, id, Kept, Working))
}

func (s store) copyBy(ctx context.Context, column, value string) (Copy, error) {
	list, err := s.copies(ctx, `WHERE `+column+`=?`, value)
	if err != nil {
		return Copy{}, err
	}
	if len(list) == 0 {
		return Copy{}, ErrNotFound{ID: value}
	}
	return list[0], nil
}

func (s store) copies(ctx context.Context, where string, args ...any) ([]Copy, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+copyColumns+` FROM kept_copies `+where+` ORDER BY created_at DESC, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Copy
	for rows.Next() {
		var c Copy
		var about, created, verified, until string
		if err := rows.Scan(&c.ID, &c.Key, &c.Name, &c.Folder, &c.Days, &c.State, &c.Reason, &c.Detail, &about, &c.LeftOut,
			&c.DestinationID, &c.DestinationName, &c.SnapshotID, &created, &verified, &until); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(about), &c.Description); err != nil {
			return nil, fmt.Errorf("kept copy %s: %w", c.ID, err)
		}
		if err := readTimes(field{created, &c.CreatedAt}, field{verified, &c.VerifiedAt}, field{until, &c.KeepUntil}); err != nil {
			return nil, fmt.Errorf("kept copy %s: %w", c.ID, err)
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// insertRestore only starts on a copy that is still kept.
func (s store) insertRestore(ctx context.Context, r Restore) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO kept_restores (id, idempotency_key, copy_id, target, state, created_at)
		SELECT ?, ?, id, ?, ?, ? FROM kept_copies WHERE id=? AND state=?
		ON CONFLICT(idempotency_key) DO NOTHING`, r.ID, r.Key, r.To, r.State, stamp(r.CreatedAt), r.CopyID, Kept)
	return err
}

func (s store) saveRestore(ctx context.Context, r Restore, from RestoreState) (bool, error) {
	return changed(s.db.ExecContext(ctx, `UPDATE kept_restores SET state=?, reason=?, reason_detail=?, finished_at=?
		WHERE id=? AND state=? AND (? <> ? OR EXISTS (SELECT 1 FROM kept_copies WHERE id=kept_restores.copy_id AND state=?))`,
		r.State, r.Reason, r.Detail, stamp(r.FinishedAt), r.ID, from, r.State, Working, Kept))
}

func (s store) restoreBy(ctx context.Context, column, value string) (Restore, error) {
	list, err := s.restores(ctx, `WHERE `+column+`=?`, value)
	if err != nil {
		return Restore{}, err
	}
	if len(list) == 0 {
		return Restore{}, ErrNotFound{ID: value}
	}
	return list[0], nil
}

func (s store) restores(ctx context.Context, where string, args ...any) ([]Restore, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+restoreColumns+` FROM kept_restores `+where+` ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Restore
	for rows.Next() {
		var r Restore
		var created, finished string
		if err := rows.Scan(&r.ID, &r.Key, &r.CopyID, &r.To, &r.State, &r.Reason, &r.Detail, &created, &finished); err != nil {
			return nil, err
		}
		if err := readTimes(field{created, &r.CreatedAt}, field{finished, &r.FinishedAt}); err != nil {
			return nil, fmt.Errorf("restore %s: %w", r.ID, err)
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

func changed(result sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

type field struct {
	text string
	into *time.Time
}

func readTimes(fields ...field) (err error) {
	for _, f := range fields {
		if f.text == "" {
			continue
		}
		if *f.into, err = time.Parse(time.RFC3339Nano, f.text); err != nil {
			return err
		}
	}
	return nil
}

func isNotFound(err error) bool {
	var missing ErrNotFound
	return errors.As(err, &missing)
}
