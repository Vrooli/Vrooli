// Package devicehistory owns the private, bounded Android workspace timeline.
package devicehistory

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"time"
)

const (
	MaxImageBytes = 2 << 20
	maxAge        = 7 * 24 * time.Hour
)

const (
	Available   = "available"
	Unavailable = "unavailable"
	Withheld    = "withheld"
)

var ErrCheckpointNotFound = errors.New("Android screenshot is unavailable")

//go:embed schema.sql
var schema string

func Schema() string { return schema }

type Checkpoint struct {
	ID           string    `json:"id"`
	AgentRunID   string    `json:"agent_run_id"`
	Action       string    `json:"action"`
	CapturedAt   time.Time `json:"captured_at"`
	Width        int       `json:"width"`
	Height       int       `json:"height"`
	Availability string    `json:"availability"`
}

type DB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type Store struct {
	db DB
}

func New(db DB) Store { return Store{db: db} }

// AppendIfHeld publishes pixels and retention as one SQLite write. The
// durable session predicate serializes publication with release or takeover
// without taking an input-operation slot or holding the Go session lock.
func (s Store) AppendIfHeld(ctx context.Context, owner, target, epoch, actor string, entry Checkpoint, png []byte) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO device_target_checkpoints (id, owner_key, target_id, agent_run_id, turn_id, action, captured_at_ms, width, height, availability, png)
SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
WHERE EXISTS (
    SELECT 1 FROM device_control_sessions
    WHERE id = ? AND device_id = ? AND actor = ? AND state = 'held' AND observation_only = 0
      AND julianday(expires_at) > julianday('now')
) ON CONFLICT DO NOTHING`, entry.ID, owner, target, entry.AgentRunID, epoch, entry.Action, entry.CapturedAt.UnixMilli(), entry.Width, entry.Height,
		entry.Availability, png, epoch, target, actor)
	return err
}

func (s Store) Prune(ctx context.Context, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM device_target_checkpoints WHERE captured_at_ms <= ?`, now.Add(-maxAge).UnixMilli())
	return err
}

func (s Store) List(ctx context.Context, owner, target string, now time.Time) ([]Checkpoint, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, agent_run_id, action, captured_at_ms, width, height, availability
FROM device_target_checkpoints
WHERE owner_key = ? AND target_id = ? AND captured_at_ms > ?
ORDER BY sequence`, owner, target, now.Add(-maxAge).UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := make([]Checkpoint, 0)
	for rows.Next() {
		var entry Checkpoint
		var stamp int64
		if err := rows.Scan(&entry.ID, &entry.AgentRunID, &entry.Action, &stamp, &entry.Width, &entry.Height, &entry.Availability); err != nil {
			return nil, err
		}
		entry.CapturedAt = time.UnixMilli(stamp).UTC()
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func (s Store) Image(ctx context.Context, owner, target, id string, now time.Time) ([]byte, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT png FROM device_target_checkpoints
WHERE owner_key = ? AND target_id = ? AND id = ? AND availability = 'available' AND captured_at_ms > ?`,
		owner, target, id, now.Add(-maxAge).UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, ErrCheckpointNotFound
	}
	var png []byte
	if err := rows.Scan(&png); err != nil {
		return nil, err
	}
	return png, nil
}
