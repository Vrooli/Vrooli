// Package threads stores Prompt Manager's operator-to-run references. The
// transcript, continuation authority and run lifecycle stay with Agent Manager.
package threads

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/vrooli/api-core/database"
)

func Schema() string {
	return `
CREATE TABLE IF NOT EXISTS conversation_threads (
 first_request_id TEXT PRIMARY KEY,
 owner_binding TEXT NOT NULL,
 agent_id TEXT NOT NULL,
 team_id TEXT NOT NULL,
 created_at TEXT NOT NULL,
 run_id TEXT UNIQUE
);
CREATE INDEX IF NOT EXISTS conversation_threads_member
 ON conversation_threads(owner_binding,agent_id,team_id,created_at DESC);
`
}

type Thread struct {
	FirstRequestID, RunID, AgentID, TeamID, CreatedAt string
}
type Index struct{ db *database.RoutedDB }

func New(db *database.RoutedDB) *Index { return &Index{db: db} }

var ErrConflict = errors.New("conversation binding does not match")

// Reserve before task creation. A pre-index task cannot be claimed by
// presenting a known request ID. Unverified local calls stay browser-only.
func (i *Index) Reserve(ctx context.Context, owner string, t Thread, newTask bool) (bool, error) {
	if newTask && owner != "" {
		_, err := i.db.ExecContext(ctx, `INSERT INTO conversation_threads(first_request_id, owner_binding, agent_id, team_id, created_at)
 VALUES(?,?,?,?,?) ON CONFLICT(first_request_id) DO NOTHING`, t.FirstRequestID, owner, t.AgentID, t.TeamID, time.Now().UTC().Format(time.RFC3339Nano))
		if err != nil {
			return false, err
		}
	}
	var who, agent, team string
	err := i.db.QueryRowContext(ctx, "SELECT owner_binding, agent_id, team_id FROM conversation_threads WHERE first_request_id=?", t.FirstRequestID).Scan(&who, &agent, &team)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if who != owner || agent != t.AgentID || team != t.TeamID {
		return false, ErrConflict
	}
	return true, nil
}

func (i *Index) Accept(ctx context.Context, owner, request, run string) error {
	if run == "" {
		return ErrConflict
	}
	result, err := i.db.ExecContext(ctx, `UPDATE conversation_threads SET run_id=? WHERE first_request_id=? AND owner_binding=? AND (run_id IS NULL OR run_id=?)`, run, request, owner, run)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrConflict
	}
	return nil
}

func (i *Index) Lookup(ctx context.Context, run string) (string, Thread, error) {
	var t Thread
	var owner string
	err := i.db.QueryRowContext(ctx, "SELECT owner_binding,first_request_id,agent_id,team_id FROM conversation_threads WHERE run_id=?", run).Scan(&owner, &t.FirstRequestID, &t.AgentID, &t.TeamID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", Thread{}, nil
	}
	return owner, t, err
}

func (i *Index) List(ctx context.Context, owner, agent, team string) ([]Thread, error) {
	if owner == "" {
		return nil, ErrConflict
	}
	rows, err := i.db.QueryContext(ctx, `SELECT first_request_id,coalesce(run_id,''),created_at FROM conversation_threads
 WHERE owner_binding=? AND agent_id=? AND team_id=? ORDER BY created_at DESC,first_request_id`, owner, agent, team)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Thread
	for rows.Next() {
		t := Thread{AgentID: agent, TeamID: team}
		if err := rows.Scan(&t.FirstRequestID, &t.RunID, &t.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, t)
	}
	return result, rows.Err()
}
