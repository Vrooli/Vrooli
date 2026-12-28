package access

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// SQLExecutor is the part of a database that the store uses.
type SQLExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Store keeps the questions of this computer.
type Store struct{ db SQLExecutor }

func NewStore(db SQLExecutor) *Store { return &Store{db: db} }

const (
	fixedTime = "2006-01-02T15:04:05.000000000Z"
	selectAsk = `SELECT detail_json FROM access_asks `
)

// open stores a question, or answers the one that is open already.
func (s *Store) open(ctx context.Context, ask Ask) (Ask, error) {
	detail, err := json.Marshal(ask)
	if err != nil {
		return Ask{}, err
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO access_asks (id, node_id, level, open, detail_json, asked_at) VALUES (?, ?, ?, 1, ?, ?)
ON CONFLICT(node_id, level) WHERE open = 1 DO NOTHING`, ask.ID, ask.NodeID, ask.Level, string(detail), ask.AskedAt.UTC().Format(fixedTime))
	if err != nil {
		return Ask{}, fmt.Errorf("record the question: %w", err)
	}
	if added, err := result.RowsAffected(); err != nil || added == 1 {
		return ask, err
	}
	return scan(s.db.QueryRowContext(ctx, selectAsk+`WHERE node_id = ? AND level = ? AND open = 1`, ask.NodeID, ask.Level))
}

// save changes a question that is still open. One that was answered meanwhile
// stays as it is.
func (s *Store) save(ctx context.Context, ask Ask) error {
	return s.write(ctx, ask, ` AND open = 1`)
}

// settle records an answer, also for a question that ended here before it came.
func (s *Store) settle(ctx context.Context, ask Ask) error { return s.write(ctx, ask, "") }

func (s *Store) write(ctx context.Context, ask Ask, only string) error {
	detail, err := json.Marshal(ask)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE access_asks SET open = ?, detail_json = ? WHERE id = ?`+only, ask.State == Waiting, string(detail), ask.ID); err != nil {
		return fmt.Errorf("record the question: %w", err)
	}
	return nil
}

func (s *Store) get(ctx context.Context, id string) (Ask, error) {
	return scan(s.db.QueryRowContext(ctx, selectAsk+`WHERE id = ?`, id))
}

// last is the newest question for a computer and level.
func (s *Store) last(ctx context.Context, nodeID, level string) (Ask, error) {
	return scan(s.db.QueryRowContext(ctx, selectAsk+`WHERE node_id = ? AND level = ? ORDER BY asked_at DESC LIMIT 1`, nodeID, level))
}

func (s *Store) list(ctx context.Context, where string, args ...any) ([]Ask, error) {
	rows, err := s.db.QueryContext(ctx, selectAsk+where+` ORDER BY asked_at DESC LIMIT 500`, args...)
	if err != nil {
		return nil, fmt.Errorf("list the questions: %w", err)
	}
	defer rows.Close()
	var asks []Ask
	for rows.Next() {
		ask, err := scan(rows)
		if err != nil {
			return nil, err
		}
		asks = append(asks, ask)
	}
	return asks, rows.Err()
}

func scan(row interface{ Scan(...any) error }) (Ask, error) {
	var detail string
	if err := row.Scan(&detail); errors.Is(err, sql.ErrNoRows) {
		return Ask{}, ErrNotFound
	} else if err != nil {
		return Ask{}, fmt.Errorf("read a question: %w", err)
	}
	var ask Ask
	return ask, json.Unmarshal([]byte(detail), &ask)
}

// overdue is when a question that nobody answered ends.
func (a Ask) overdue(now time.Time) bool { return !now.Before(a.ExpiresAt) }
