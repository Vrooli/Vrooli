package workspaceactor

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"strings"

	"github.com/google/uuid"

	"web-console/internal/dbx"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

// Target identifies a provider target within one verified workspace owner's scope.
type Target struct {
	OwnerKey string
	Provider string
	ID       string
}

// SharedTarget is a selector. Every provider operation still authorizes it.
type SharedTarget struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
}

type Store struct{ db dbx.Handle }

func New(db dbx.Handle) *Store { return &Store{db: db} }

// Bind preserves the first conversation for an admitted target turn. An
// explicit share also updates that conversation's most recently shared target.
func (s *Store) Bind(ctx context.Context, target Target, run uuid.UUID, session string, shared bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // the committed transaction has nothing to roll back.
	_, err = tx.ExecContext(ctx, `
INSERT INTO workspace_target_actors (owner_key, provider, target_id, run_id, session_id)
VALUES (?, ?, ?, ?, ?) ON CONFLICT (owner_key, provider, target_id, run_id) DO NOTHING`,
		target.OwnerKey, target.Provider, target.ID, run.String(), session)
	if err != nil {
		return err
	}
	if shared {
		_, err = tx.ExecContext(ctx, `
INSERT INTO workspace_conversation_targets (owner_key, session_id, provider, target_id)
VALUES (?, ?, ?, ?) ON CONFLICT (owner_key, session_id)
DO UPDATE SET provider = excluded.provider, target_id = excluded.target_id`,
			target.OwnerKey, session, target.Provider, target.ID)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) ConversationTarget(ctx context.Context, ownerKey, session string) (*SharedTarget, error) {
	var target SharedTarget
	err := s.db.QueryRowContext(ctx, `
SELECT provider, target_id FROM workspace_conversation_targets
WHERE owner_key = ? AND session_id = ?`, ownerKey, session).Scan(&target.Provider, &target.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &target, nil
}

// SharedSessions lists a verified owner's current conversation selectors for
// one target, or for one provider's inventory when target.ID is empty.
func (s *Store) SharedSessions(ctx context.Context, target Target) (map[string][]string, error) {
	query := `SELECT target_id, session_id FROM workspace_conversation_targets WHERE owner_key = ? AND provider = ?`
	args := []any{target.OwnerKey, target.Provider}
	if target.ID != "" {
		query += " AND target_id = ?"
		args = append(args, target.ID)
	}
	rows, err := s.db.QueryContext(ctx, query+" ORDER BY target_id, session_id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string][]string)
	for rows.Next() {
		var targetID, sessionID string
		if err := rows.Scan(&targetID, &sessionID); err != nil {
			return nil, err
		}
		result[targetID] = append(result[targetID], sessionID)
	}
	return result, rows.Err()
}

func (s *Store) Sessions(ctx context.Context, target Target, runs []uuid.UUID) (map[uuid.UUID]string, error) {
	if len(runs) == 0 {
		return nil, nil
	}
	args := []any{target.OwnerKey, target.Provider, target.ID}
	for _, run := range runs {
		args = append(args, run.String())
	}
	placeholders := strings.Repeat("?,", len(runs)-1) + "?"
	rows, err := s.db.QueryContext(ctx, `
SELECT run_id, session_id FROM workspace_target_actors
WHERE owner_key = ? AND provider = ? AND target_id = ? AND run_id IN (`+placeholders+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[uuid.UUID]string, len(runs))
	for rows.Next() {
		var run uuid.UUID
		var session string
		if err := rows.Scan(&run, &session); err != nil {
			return nil, err
		}
		result[run] = session
	}
	return result, rows.Err()
}
