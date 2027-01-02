package reviewjobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"git-control-tower/internal/dbschema"
	"git-control-tower/internal/gitpaths"
)

func (s *Store) ensureWorktreeQueue(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS gct_worktree_suggestion_queues (repository_id TEXT PRIMARY KEY, revision INTEGER NOT NULL DEFAULT 0, next_sequence INTEGER NOT NULL DEFAULT 1, stage_dispatch_entry_id TEXT NOT NULL DEFAULT '')`); err != nil {
		return err
	}
	if err := migrateWorktreeQueueStageDispatch(ctx, s.db); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS gct_worktree_suggestion_queue_entries (
		id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, job_id TEXT, snapshot_digest TEXT NOT NULL,
		paths_json TEXT NOT NULL, mode INTEGER NOT NULL, request_key TEXT NOT NULL, sequence INTEGER NOT NULL,
		state INTEGER NOT NULL, failure_reason TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
		first_staged_at TEXT, suggestion_authorized_by TEXT NOT NULL DEFAULT '', suggestion_authorized_at TEXT NOT NULL DEFAULT '',
		UNIQUE(repository_id, request_key), UNIQUE(repository_id, sequence))`)
	if err != nil {
		return err
	}
	if err := migrateWorktreeQueueMembership(ctx, s.db); err != nil {
		return err
	}
	if err := migrateWorktreeQueueJobOptional(ctx, s.db); err != nil {
		return err
	}
	if err := migrateWorktreeQueueFirstStagedAt(ctx, s.db); err != nil {
		return err
	}
	if err := migrateWorktreeQueueSuggestionAuthorization(ctx, s.db); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS gct_worktree_suggestion_start_claims (
		entry_id TEXT PRIMARY KEY, request_key TEXT NOT NULL, claimed_at TEXT NOT NULL)`); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_gct_worktree_queue_first_staged ON gct_worktree_suggestion_queue_entries(first_staged_at DESC) WHERE first_staged_at IS NOT NULL`); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS gct_worktree_selection_payloads (entry_id TEXT PRIMARY KEY, selection_id TEXT NOT NULL UNIQUE, source INTEGER NOT NULL, payload_json TEXT NOT NULL, FOREIGN KEY(entry_id) REFERENCES gct_worktree_suggestion_queue_entries(id) ON DELETE CASCADE)`)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS gct_worktree_stage_grants (
		entry_id TEXT PRIMARY KEY REFERENCES gct_worktree_selection_payloads(entry_id) ON DELETE CASCADE,
		snapshot_digest TEXT NOT NULL, authorized_by TEXT NOT NULL, authorized_at TEXT NOT NULL)`)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS gct_worktree_stage_dispatch_intents (
		entry_id TEXT PRIMARY KEY REFERENCES gct_worktree_stage_grants(entry_id) ON DELETE CASCADE,
		snapshot_digest TEXT NOT NULL, state TEXT NOT NULL, fence INTEGER NOT NULL DEFAULT 0,
		lease_until TEXT NOT NULL DEFAULT '', failure_reason TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`)
	if err != nil {
		return err
	}
	if _, err = s.db.ExecContext(ctx, `INSERT INTO gct_worktree_stage_dispatch_intents(entry_id,snapshot_digest,state,created_at,updated_at)
		SELECT g.entry_id,g.snapshot_digest,'authorized',q.created_at,q.updated_at FROM gct_worktree_stage_grants g
		JOIN gct_worktree_suggestion_queue_entries q ON q.id=g.entry_id AND q.snapshot_digest=g.snapshot_digest
		WHERE NOT EXISTS (SELECT 1 FROM gct_worktree_stage_dispatch_intents i WHERE i.entry_id=g.entry_id)`); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS gct_worktree_stage_apply_receipts (
		entry_id TEXT PRIMARY KEY REFERENCES gct_worktree_selection_payloads(entry_id) ON DELETE CASCADE,
		snapshot_digest TEXT NOT NULL, started_at TEXT NOT NULL, returned_at TEXT NOT NULL)`)
	return err
}

// migrateWorktreeQueueSuggestionAuthorization stores the verified human who
// explicitly requested provider work so the server can resume admission after
// a browser disconnect or process restart.
func migrateWorktreeQueueSuggestionAuthorization(ctx context.Context, db dbschema.DB) error {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(gct_worktree_suggestion_queue_entries)`)
	if err != nil {
		return err
	}
	foundBy, foundAt := false, false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue any
		if err = rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return err
		}
		foundBy = foundBy || name == "suggestion_authorized_by"
		foundAt = foundAt || name == "suggestion_authorized_at"
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	for _, column := range []struct {
		found bool
		name  string
	}{{foundBy, "suggestion_authorized_by"}, {foundAt, "suggestion_authorized_at"}} {
		if column.found {
			continue
		}
		if _, err = db.ExecContext(ctx, `ALTER TABLE gct_worktree_suggestion_queue_entries ADD COLUMN `+column.name+` TEXT NOT NULL DEFAULT ''`); err == nil {
			continue
		}
		check, queryErr := db.QueryContext(ctx, `PRAGMA table_info(gct_worktree_suggestion_queue_entries)`)
		if queryErr != nil {
			return err
		}
		appeared := false
		for check.Next() {
			var cid, notNull, primaryKey int
			var name, columnType string
			var defaultValue any
			if scanErr := check.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); scanErr != nil {
				check.Close()
				return err
			}
			appeared = appeared || name == column.name
		}
		closeErr := check.Close()
		if closeErr != nil || !appeared {
			return err
		}
	}
	return nil
}

// migrateWorktreeQueueStageDispatch persists the post-commit handoff intent so
// a browser restart between head retirement and tail staging cannot strand the
// next immutable selection.
func migrateWorktreeQueueStageDispatch(ctx context.Context, db dbschema.DB) error {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(gct_worktree_suggestion_queues)`)
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue any
		if err = rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return err
		}
		found = found || name == "stage_dispatch_entry_id"
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	if found {
		return nil
	}
	if _, err = db.ExecContext(ctx, `ALTER TABLE gct_worktree_suggestion_queues ADD COLUMN stage_dispatch_entry_id TEXT NOT NULL DEFAULT ''`); err != nil {
		// Concurrent store initialization may complete the same additive
		// migration after this process reads table_info. Accept only that race.
		check, queryErr := db.QueryContext(ctx, `PRAGMA table_info(gct_worktree_suggestion_queues)`)
		if queryErr != nil {
			return err
		}
		defer check.Close()
		for check.Next() {
			var cid, notNull, primaryKey int
			var name, columnType string
			var defaultValue any
			if scanErr := check.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); scanErr != nil {
				return err
			}
			if name == "stage_dispatch_entry_id" {
				return nil
			}
		}
		return err
	}
	return nil
}

// migrateWorktreeQueueFirstStagedAt adds an explicit, nullable first-stage
// receipt. Legacy rows stay unknown; updated_at is not a valid substitute.
func migrateWorktreeQueueFirstStagedAt(ctx context.Context, db dbschema.DB) error {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(gct_worktree_suggestion_queue_entries)`)
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue any
		if err = rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return err
		}
		found = found || name == "first_staged_at"
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	if found {
		return nil
	}
	if _, err = db.ExecContext(ctx, `ALTER TABLE gct_worktree_suggestion_queue_entries ADD COLUMN first_staged_at TEXT`); err != nil {
		// Another initializer can finish the additive migration after this
		// process reads PRAGMA. Accept only that exact benign race.
		check, queryErr := db.QueryContext(ctx, `PRAGMA table_info(gct_worktree_suggestion_queue_entries)`)
		if queryErr != nil {
			return err
		}
		defer check.Close()
		for check.Next() {
			var cid, notNull, primaryKey int
			var name, columnType string
			var defaultValue any
			if scanErr := check.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); scanErr != nil {
				return err
			}
			if name == "first_staged_at" {
				return nil
			}
		}
		return err
	}
	return nil
}

// migrateWorktreeQueueJobOptional lets a selection own an ordered queue row
// before an AI job exists. Existing rows retain their identity and sequence.
func migrateWorktreeQueueJobOptional(ctx context.Context, db dbschema.DB) error {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(gct_worktree_suggestion_queue_entries)`)
	if err != nil {
		return err
	}
	jobNotNull := false
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var def any
		if err = rows.Scan(&cid, &name, &typ, &notNull, &def, &pk); err != nil {
			rows.Close()
			return err
		}
		if name == "job_id" {
			jobNotNull = notNull != 0
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	if !jobNotNull {
		_, err = db.ExecContext(ctx, `CREATE UNIQUE INDEX IF NOT EXISTS idx_gct_worktree_queue_job ON gct_worktree_suggestion_queue_entries(repository_id,job_id) WHERE job_id IS NOT NULL AND job_id<>''`)
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `ALTER TABLE gct_worktree_suggestion_queue_entries RENAME TO gct_worktree_suggestion_queue_entries_old`); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `CREATE TABLE gct_worktree_suggestion_queue_entries (
		id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, job_id TEXT, snapshot_digest TEXT NOT NULL,
		paths_json TEXT NOT NULL, mode INTEGER NOT NULL, request_key TEXT NOT NULL, sequence INTEGER NOT NULL,
		state INTEGER NOT NULL, failure_reason TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
		UNIQUE(repository_id, request_key), UNIQUE(repository_id, sequence))`)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO gct_worktree_suggestion_queue_entries SELECT * FROM gct_worktree_suggestion_queue_entries_old`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DROP TABLE gct_worktree_suggestion_queue_entries_old`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `CREATE UNIQUE INDEX IF NOT EXISTS idx_gct_worktree_queue_job ON gct_worktree_suggestion_queue_entries(repository_id,job_id) WHERE job_id IS NOT NULL AND job_id<>''`); err != nil {
		return err
	}
	return tx.Commit()
}

// migrateWorktreeQueueMembership folds the legacy active/disposition pair into
// the queue lifecycle state. All rows and their prior meaning are preserved.
func migrateWorktreeQueueMembership(ctx context.Context, db dbschema.DB) error {
	columns := map[string]bool{}
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(gct_worktree_suggestion_queue_entries)`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue any
		if err = rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return err
		}
		columns[name] = true
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	activeExists, dispositionExists := columns["active"], columns["disposition"]
	if !activeExists && !dispositionExists {
		return nil
	}
	if !activeExists || !dispositionExists {
		return fmt.Errorf("incomplete legacy worktree queue membership columns")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var invalidRows int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM gct_worktree_suggestion_queue_entries WHERE state NOT BETWEEN ? AND ? OR active NOT IN (0,1) OR disposition NOT IN (0,1,2) OR (active=1 AND disposition<>0) OR (active=0 AND disposition NOT IN (1,2))`, WorktreeQueueQueued, WorktreeQueueCommitPending).Scan(&invalidRows); err != nil {
		return err
	}
	if invalidRows != 0 {
		return fmt.Errorf("cannot migrate %d worktree queue rows with inconsistent legacy membership", invalidRows)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queue_entries SET state=CASE disposition WHEN 1 THEN ? WHEN 2 THEN ? ELSE state END WHERE active=0`, WorktreeQueueCommitted, WorktreeQueueRemoved); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `ALTER TABLE gct_worktree_suggestion_queue_entries DROP COLUMN disposition`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `ALTER TABLE gct_worktree_suggestion_queue_entries DROP COLUMN active`); err != nil {
		return err
	}
	return tx.Commit()
}

func ensureWorktreePathsAvailable(ctx context.Context, tx *sql.Tx, repo, replacingID string, requested []string) error {
	if err := validateWorktreeQueuePaths(requested); err != nil {
		return err
	}
	wanted := make(map[string]struct{}, len(requested))
	for _, path := range requested {
		wanted[path] = struct{}{}
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,paths_json FROM gct_worktree_suggestion_queue_entries WHERE repository_id=? AND state NOT IN (?,?)`, repo, WorktreeQueueCommitted, WorktreeQueueRemoved)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, raw string
		if err = rows.Scan(&id, &raw); err != nil {
			return err
		}
		if id == replacingID {
			continue
		}
		var paths []string
		if err = json.Unmarshal([]byte(raw), &paths); err != nil {
			return fmt.Errorf("decode active queue paths: %w", err)
		}
		if err = validateWorktreeQueuePaths(paths); err != nil {
			return fmt.Errorf("validate active queue paths: %w", err)
		}
		for _, path := range paths {
			if _, exists := wanted[path]; exists {
				return ErrQueuePathConflict
			}
		}
	}
	return rows.Err()
}

func validateWorktreeQueuePaths(paths []string) error {
	return gitpaths.ValidateRepositoryRelativePaths(paths)
}

func sameWorktreeQueuePaths(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
