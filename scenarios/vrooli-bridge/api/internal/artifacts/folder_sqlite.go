package artifacts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type sqliteFolderRepository struct{ db SQLExecutor }

func NewSQLiteFolderRepository(db SQLExecutor) FolderRepository {
	return &sqliteFolderRepository{db: db}
}

const selectFolderSQL = `SELECT id, idempotency_key, node_id, direction, state, standby_node_id, detail_json, created_at, updated_at FROM folder_transfers `

func (s *sqliteFolderRepository) Create(ctx context.Context, t FolderTransfer) (FolderTransfer, bool, error) {
	detail, err := json.Marshal(t)
	if err != nil {
		return t, false, err
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO folder_transfers
(id, idempotency_key, node_id, direction, state, standby_node_id, open, detail_json, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?, ?) ON CONFLICT(idempotency_key) DO NOTHING`,
		t.ID, t.Key, t.NodeID, t.Direction, t.State, t.StandbyID, string(detail), t.CreatedAt.UTC().Format(timeFormat), t.UpdatedAt.UTC().Format(timeFormat))
	if err != nil {
		return t, false, fmt.Errorf("record folder transfer: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil || n == 1 {
		return t, true, err
	}
	stored, err := s.ByKey(ctx, t.Key)
	return stored, false, err
}

func (s *sqliteFolderRepository) ByKey(ctx context.Context, key string) (FolderTransfer, error) {
	return scanFolder(s.db.QueryRowContext(ctx, selectFolderSQL+`WHERE idempotency_key = ?`, key))
}

func (s *sqliteFolderRepository) Get(ctx context.Context, id string) (FolderTransfer, error) {
	return scanFolder(s.db.QueryRowContext(ctx, selectFolderSQL+`WHERE id = ?`, id))
}

func (s *sqliteFolderRepository) Save(ctx context.Context, t FolderTransfer) error {
	detail, err := json.Marshal(t)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE folder_transfers SET state = ?, standby_node_id = ?, open = ?, detail_json = ?, updated_at = ? WHERE id = ?`,
		t.State, t.StandbyID, t.open(), string(detail), t.UpdatedAt.UTC().Format(timeFormat), t.ID); err != nil {
		return fmt.Errorf("save folder transfer: %w", err)
	}
	return nil
}

func (s *sqliteFolderRepository) List(ctx context.Context, filter FolderFilter) ([]FolderTransfer, error) {
	var where []string
	var args []any
	if filter.NodeID != "" {
		where, args = append(where, `node_id = ?`), append(args, filter.NodeID)
	}
	if filter.Open || filter.Unfinished {
		where = append(where, `open = 1`)
	}
	if filter.Unfinished {
		where, args = append(where, `state NOT IN (?, ?, ?)`), append(args, FolderSent, FolderHome, FolderFailed)
	}
	query := selectFolderSQL
	if len(where) > 0 {
		query += `WHERE ` + strings.Join(where, ` AND `)
	}
	query += ` ORDER BY created_at DESC`
	if filter.Limit > 0 {
		query, args = query+` LIMIT ?`, append(args, filter.Limit)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list folder transfers: %w", err)
	}
	defer rows.Close()
	var found []FolderTransfer
	for rows.Next() {
		t, err := scanFolder(rows)
		if err != nil {
			return nil, err
		}
		found = append(found, t)
	}
	return found, rows.Err()
}

func scanFolder(row interface{ Scan(...any) error }) (FolderTransfer, error) {
	var t FolderTransfer
	var detail, created, updated string
	err := row.Scan(&t.ID, &t.Key, &t.NodeID, &t.Direction, &t.State, &t.StandbyID, &detail, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrFolderTransferNotFound
	}
	if err != nil {
		return t, fmt.Errorf("read folder transfer: %w", err)
	}
	if err := json.Unmarshal([]byte(detail), &t); err != nil {
		return t, fmt.Errorf("read folder transfer %s: %w", t.ID, err)
	}
	if t.CreatedAt, err = time.Parse(timeFormat, created); err != nil {
		return t, err
	}
	t.UpdatedAt, err = time.Parse(timeFormat, updated)
	return t, err
}
