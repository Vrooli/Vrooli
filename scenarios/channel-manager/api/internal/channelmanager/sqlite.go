package channelmanager

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// RoutedDB, *sql.DB and transactions all preserve the request's selected store.
type SQLExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}
type transactional interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

// Existing installations have one unversioned row. Its missing revision is
// revision zero. Move historical receipts into the ledger on the first commit,
// without creating actions, scheduling reminders, or inferring outcomes.
const schema = `CREATE TABLE IF NOT EXISTS channel_manager_state (id INTEGER PRIMARY KEY CHECK(id=1), state_json TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS channel_release (
 id TEXT PRIMARY KEY NOT NULL,
 action_id TEXT NOT NULL UNIQUE,
 request_key TEXT NOT NULL UNIQUE,
 decision TEXT UNIQUE,
 placement TEXT UNIQUE,
 publisher_post TEXT UNIQUE,
 receipt_json TEXT NOT NULL CHECK(json_valid(receipt_json))
);
-- A deprecated unversioned writer must never shadow a migrated reservation.
CREATE TRIGGER IF NOT EXISTS channel_no_legacy_replace
BEFORE INSERT ON channel_manager_state
WHEN (json_extract(NEW.state_json,'$.revision') IS NULL OR json_type(NEW.state_json,'$.releases') IS NOT NULL)
 AND (EXISTS (SELECT 1 FROM channel_release)
      OR EXISTS (SELECT 1 FROM channel_manager_state WHERE json_extract(state_json,'$.revision') > 0))
BEGIN SELECT RAISE(ABORT,'the publication ledger requires a current writer'); END;
CREATE TRIGGER IF NOT EXISTS channel_forward_revision
BEFORE UPDATE ON channel_manager_state
WHEN COALESCE(json_extract(NEW.state_json,'$.revision'),0) <> COALESCE(json_extract(OLD.state_json,'$.revision'),0)+1
 OR json_type(NEW.state_json,'$.releases') IS NOT NULL
BEGIN SELECT RAISE(ABORT,'the publication ledger requires the next revision'); END;
CREATE TRIGGER IF NOT EXISTS channel_keep_released_state
BEFORE DELETE ON channel_manager_state WHEN EXISTS (SELECT 1 FROM channel_release)
BEGIN SELECT RAISE(ABORT,'release history requires its action ledger'); END;` + workspaceSchema + resultsSchema

func Schema() string { return schema }

type Store struct{ db SQLExecutor }

func NewStore(db SQLExecutor) Store { return Store{db: db} }

var ErrLedgerConflict = errors.New("The publishing ledger changed. Reload before continuing.")

// Snapshot is private to one request. A failed commit cannot leave mutated
// objects in a process cache, and every process sees the last committed state.
func (s Store) Snapshot(ctx context.Context, template *Service) (*Service, error) {
	if template == nil {
		return nil, errors.New("ledger configuration unavailable")
	}
	next, err := NewWithClock(nil, nil, template.clock)
	if err != nil {
		return nil, err
	}
	next.Provider = template.Provider
	next.Platforms, next.Programs, next.BrowserProfiles = template.Platforms, template.Programs, template.BrowserProfiles
	if err := s.load(ctx, next, template); err != nil {
		return nil, err
	}
	return next, nil
}

func (s Store) Load(ctx context.Context, service *Service) error {
	next, err := s.Snapshot(ctx, service)
	if err == nil {
		*service = *next
	}
	return err
}

func (s Store) load(ctx context.Context, next, template *Service) error {
	var raw string
	var state State
	err := sql.ErrNoRows
	if s.db != nil {
		// A single read snapshot includes the reservations even if a concurrent
		// writer moves a legacy release out of the old JSON document.
		err = s.db.QueryRowContext(ctx, `WITH ledger AS (
          SELECT count(*) n,json_group_object(request_key,json(receipt_json)) receipts FROM channel_release
        ) SELECT CASE
          WHEN ledger.n=0 THEN state_json
          WHEN state_json IS NULL OR json_type(state_json,'$.releases') IS NOT NULL THEN NULL
          ELSE json_set(state_json,'$.releases',json(ledger.receipts))
        END FROM ledger LEFT JOIN channel_manager_state ON id=1
        WHERE ledger.n>0 OR state_json IS NOT NULL`).Scan(&raw)
	}
	if errors.Is(err, sql.ErrNoRows) {
		if template.revision != 0 {
			return ErrLedgerConflict
		}
		encoded, err := json.Marshal(template.State())
		if err != nil {
			return err
		}
		raw = string(encoded)
	} else if err != nil {
		return fmt.Errorf("load publication ledger: %w", err)
	}
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return fmt.Errorf("decode publication ledger: %w", err)
	}
	next.Restore(state)
	if err := next.validateReservations(); err != nil {
		return err
	}
	return next.recoverLegacyAttempts()
}

func (next *Service) validateReservations() error {
	for key, r := range next.Releases {
		if r == nil || key == "" || r.IdempotencyKey != key || r.ID == "" {
			return errors.New("release ledger contains an invalid reservation")
		}
		a := next.Actions[r.ActionID]
		if a == nil || a.ID != r.ActionID || a.IdentityID != r.IdentityID || a.Kind != "publish" {
			return errors.New("release ledger is missing its original publish action")
		}
	}
	return nil
}

func (next *Service) recoverLegacyAttempts() error {
	for _, a := range next.Actions {
		// Prior versions allowed a manual retry after any browser error.
		// A lost response is never proof that the workflow did not run.
		if (a.FailureClass == "manual_fallback" || a.ExecutionID != "") && (a.Status == Scheduled || a.Status == Due) {
			if err := next.beginAction(a); err != nil {
				return err
			}
			a.Executor = "browser"
			if a.ExecutionID == "" {
				a.FailureClass = "reconciliation_required"
			} else {
				a.FailureClass = ""
			}
			a.ExecutionError = ""
		}
	}
	return nil
}

func (s Store) Save(ctx context.Context, service *Service) error {
	return s.Commit(ctx, service, nil)
}

// Commit atomically fences all managed writers, including browser intents.
// Workspace admission also consumes the exact revision reviewed by its owner.
// External calls run before or after this transaction, never inside it.
func (s Store) Commit(ctx context.Context, service *Service, ws *Workspace) error {
	db, ok := s.db.(transactional)
	if !ok {
		return errors.New("transactional ledger unavailable")
	}
	state := service.State()
	state.Revision++
	state.Releases = nil
	raw, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode publication ledger: %w", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := storeRevision(ctx, tx, raw, service.revision); err != nil {
		return err
	}
	if err := storeReservations(ctx, tx, service); err != nil {
		return err
	}
	if err := storeWorkspace(ctx, tx, ws); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	service.revision = state.Revision
	return nil
}

func storeRevision(ctx context.Context, tx *sql.Tx, raw []byte, revision int64) error {
	result, err := tx.ExecContext(ctx, `INSERT INTO channel_manager_state(id,state_json)
        SELECT 1,? WHERE ?=0 OR EXISTS(SELECT 1 FROM channel_manager_state)
        ON CONFLICT(id) DO UPDATE SET state_json=excluded.state_json
        WHERE COALESCE(json_extract(state_json,'$.revision'),0)=?`, string(raw), revision, revision)
	if err != nil {
		return fmt.Errorf("write publication ledger: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrLedgerConflict
	}
	return nil
}

func storeReservations(ctx context.Context, tx *sql.Tx, service *Service) error {
	for key, r := range service.Releases {
		record, err := json.Marshal(r)
		if err != nil {
			return err
		}
		var decision, placement, publisherPost any
		if r.Package != nil {
			decision = r.Package.Origin + "/" + r.Package.DecisionID
			if r.Status != "cancelled" && r.Package.Placement != "" {
				placement = r.Package.Placement
			}
			if r.PlatformPostID != "" {
				publisherPost = r.Package.PlatformID + "/" + r.PlatformPostID
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO channel_release(id,action_id,request_key,decision,placement,publisher_post,receipt_json)
            VALUES(?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET
            placement=excluded.placement,publisher_post=excluded.publisher_post,receipt_json=excluded.receipt_json
            WHERE channel_release.receipt_json<>excluded.receipt_json`,
			r.ID, r.ActionID, key, decision, placement, publisherPost, string(record))
		if err != nil {
			return fmt.Errorf("write release: %w", err)
		}
	}
	return nil
}

func storeWorkspace(ctx context.Context, tx *sql.Tx, ws *Workspace) error {
	if ws != nil && ws.State == nil {
		current, err := NewStore(tx).LoadWorkspace(ctx)
		if err != nil {
			return err
		}
		if current.Revision != ws.Revision {
			return ErrWorkspaceConflict
		}
	} else if ws != nil {
		if _, err := NewStore(tx).SaveWorkspace(ctx, *ws); err != nil {
			return err
		}
	}
	return nil
}
