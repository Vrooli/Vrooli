// Package mailbox owns durable account-scoped mailbox capture state. It does
// not authorize user reads or obtain provider credentials.
package mailbox

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/mailbox/flow/generated"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

var ErrConflict = errors.New("mailbox sync state changed or binding unavailable")
var ErrInvalid = errors.New("invalid mailbox sync input")
var ErrSyncNotStarted = errors.New("mailbox sync has not started")

type DB interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}
type Store struct {
	DB       DB
	Now      func() time.Time
	Observer CaptureObserver
}

// CaptureObserver records derived evidence in the same transaction as the
// source message. It must not perform external effects inside the transaction.
type CaptureObserver interface {
	Upsert(context.Context, *sql.Tx, string, gmail.Message, int64) error
	Delete(context.Context, *sql.Tx, string, string) error
	Reconcile(context.Context, *sql.Tx, string) error
}
type State struct {
	AccountID, BindingID, Phase, StartHistoryID, PageToken string
	Revision, CapturedCount, Generation, UpdatedUnixMS     int64
	ReconcileFull                                          bool
}

func valid(s string, limit int) bool { return strings.TrimSpace(s) != "" && len(s) <= limit }
func nextPhase(current string, event generated.Event) (string, error) {
	if current == "" {
		current = string(generated.SyncUninitialized)
	}
	next, err := generated.TransitionSyncStatus(generated.Status(current), event)
	if err != nil {
		return "", ErrConflict
	}
	return string(next), nil
}
func (s Store) now() int64 { return s.Now().UnixMilli() }
func bindingCurrent(ctx context.Context, tx *sql.Tx, account, binding string) bool {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM mail_accounts a JOIN mail_account_bindings b ON b.account_id=a.id WHERE a.id=? AND a.binding_id=? AND b.binding_id=?`, account, binding, binding).Scan(&n)
	return err == nil
}
func state(ctx context.Context, tx *sql.Tx, account string) (State, error) {
	var v State
	err := tx.QueryRowContext(ctx, `SELECT account_id,binding_id,phase,start_history_id,page_token,revision,captured_count,generation,reconcile_full,updated_unix_ms FROM mail_sync_state WHERE account_id=?`, account).Scan(&v.AccountID, &v.BindingID, &v.Phase, &v.StartHistoryID, &v.PageToken, &v.Revision, &v.CapturedCount, &v.Generation, &v.ReconcileFull, &v.UpdatedUnixMS)
	return v, err
}

// Load resumes durable state only for the same local binding. The caller must
// independently check the live Hub binding before any provider or content use.
func (s Store) Load(ctx context.Context, account, binding string) (State, error) {
	if s.DB == nil || !valid(account, 128) || !valid(binding, 128) {
		return State{}, ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return State{}, err
	}
	defer tx.Rollback()
	if !bindingCurrent(ctx, tx, account, binding) {
		return State{}, ErrConflict
	}
	v, err := state(ctx, tx, account)
	if errors.Is(err, sql.ErrNoRows) {
		return State{}, ErrSyncNotStarted
	}
	if err != nil || v.BindingID != binding {
		return State{}, ErrConflict
	}
	if err = tx.Commit(); err != nil {
		return State{}, err
	}
	return v, nil
}

// BeginFull starts a new bounded scan using the provider history observed
// before listing. The caller must enforce the scan scope and live binding.
// It never discards already captured mail. Starting a new scan
// invalidates all outstanding batch revisions, even after a binding change.
func (s Store) BeginFull(ctx context.Context, account, binding, history string) (State, error) {
	if s.DB == nil || s.Now == nil || !valid(account, 128) || !valid(binding, 128) || !valid(history, 256) {
		return State{}, ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return State{}, err
	}
	defer tx.Rollback()
	if !bindingCurrent(ctx, tx, account, binding) {
		return State{}, ErrConflict
	}
	previous, e := state(ctx, tx, account)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return State{}, e
	}
	phase, e := nextPhase(previous.Phase, generated.SyncBeginFull)
	if e != nil {
		return State{}, e
	}
	for _, table := range []string{"mail_history_pending", "mail_history_batches"} {
		if _, err = tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE account_id=?`, account); err != nil {
			return State{}, err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO mail_sync_state (account_id,binding_id,phase,start_history_id,page_token,revision,captured_count,generation,reconcile_full,updated_unix_ms) VALUES (?,?, ?,?,'',1,0,1,1,?) ON CONFLICT(account_id) DO UPDATE SET binding_id=excluded.binding_id,phase=excluded.phase,start_history_id=excluded.start_history_id,page_token='',revision=mail_sync_state.revision+1,captured_count=0,generation=mail_sync_state.generation+1,reconcile_full=1,updated_unix_ms=excluded.updated_unix_ms`, account, binding, phase, history, s.now())
	if err != nil {
		return State{}, err
	}
	v, err := state(ctx, tx, account)
	if err != nil {
		return State{}, err
	}
	if err = checkSyncCommit(ctx, tx, account, binding); err != nil {
		return State{}, err
	}
	if err = tx.Commit(); err != nil {
		return State{}, err
	}
	return v, nil
}

// CapturePage atomically persists a completely fetched page and advances its
// page token. Each supplied message must correspond to the provider page; the
// caller is responsible for fetching and validating the complete page first.
// End-of-list enters catchup; it is not a completed or indexed mailbox.
func (s Store) CapturePage(ctx context.Context, expected State, messages []gmail.Message, next string) (State, error) {
	if s.DB == nil || s.Now == nil || !valid(expected.AccountID, 128) || !valid(expected.BindingID, 128) || expected.Phase != "full" || expected.Revision < 1 || len(messages) > 500 || len(next) > 4096 {
		return State{}, ErrInvalid
	}
	seen := map[string]bool{}
	encoded := make([][]byte, len(messages))
	for i, m := range messages {
		if !valid(m.ID, 256) || !valid(m.ThreadID, 256) || m.Payload == nil || seen[m.ID] {
			return State{}, ErrInvalid
		}
		seen[m.ID] = true
		var err error
		encoded[i], err = json.Marshal(m)
		if err != nil {
			return State{}, ErrInvalid
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return State{}, err
	}
	defer tx.Rollback()
	if !bindingCurrent(ctx, tx, expected.AccountID, expected.BindingID) {
		return State{}, ErrConflict
	}
	current, err := state(ctx, tx, expected.AccountID)
	if err != nil || current.BindingID != expected.BindingID || current.Phase != "full" || current.Revision != expected.Revision || current.PageToken != expected.PageToken || current.StartHistoryID != expected.StartHistoryID {
		return State{}, ErrConflict
	}
	now := s.now()
	for i, m := range messages {
		_, err = tx.ExecContext(ctx, `INSERT INTO mail_captured_messages (account_id,provider_message_id,provider_thread_id,provider_history_id,payload_json,captured_unix_ms,generation) VALUES (?,?,?,?,?,?,?) ON CONFLICT(account_id,provider_message_id) DO UPDATE SET provider_thread_id=excluded.provider_thread_id,provider_history_id=excluded.provider_history_id,payload_json=excluded.payload_json,captured_unix_ms=excluded.captured_unix_ms,generation=excluded.generation`, expected.AccountID, m.ID, m.ThreadID, m.HistoryID, encoded[i], now, current.Generation)
		if err != nil {
			return State{}, err
		}
		if s.Observer != nil {
			if err = s.Observer.Upsert(ctx, tx, expected.AccountID, m, now); err != nil {
				return State{}, err
			}
		}
	}
	event := generated.SyncScanMore
	if next == "" {
		event = generated.SyncScanFinish
	}
	phase, err := nextPhase(current.Phase, event)
	if err != nil {
		return State{}, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE mail_sync_state SET phase=?,page_token=?,revision=revision+1,captured_count=captured_count+?,updated_unix_ms=? WHERE account_id=? AND binding_id=? AND revision=?`, phase, next, len(messages), now, expected.AccountID, expected.BindingID, expected.Revision)
	if err != nil {
		return State{}, err
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return State{}, ErrConflict
	}
	v, err := state(ctx, tx, expected.AccountID)
	if err != nil {
		return State{}, err
	}
	if err = checkSyncCommit(ctx, tx, expected.AccountID, expected.BindingID); err != nil {
		return State{}, err
	}
	if err = tx.Commit(); err != nil {
		return State{}, err
	}
	return v, nil
}

// CapturedIDs reports which message ids are already stored for one account.
func (s Store) CapturedIDs(ctx context.Context, account string, ids []string) (map[string]bool, error) {
	result := make(map[string]bool, len(ids))
	if s.DB == nil || !valid(account, 128) || len(ids) > 500 {
		return nil, ErrInvalid
	}
	if len(ids) == 0 {
		return result, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, 0, len(ids)+1)
	args = append(args, account)
	for i, id := range ids {
		if !valid(id, 256) {
			return nil, ErrInvalid
		}
		placeholders[i] = "?"
		args = append(args, id)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT provider_message_id FROM mail_captured_messages WHERE account_id=? AND provider_message_id IN (`+strings.Join(placeholders, ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		result[id] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	return result, tx.Commit()
}

// CaptureMessages upserts recent messages without advancing a scan cursor.
// The sync guard and binding must still be current at commit time.
func (s Store) CaptureMessages(ctx context.Context, expected State, messages []gmail.Message) error {
	if s.DB == nil || s.Now == nil || !valid(expected.AccountID, 128) || !valid(expected.BindingID, 128) || len(messages) > 500 {
		return ErrInvalid
	}
	seen := map[string]bool{}
	encoded := make([][]byte, len(messages))
	for i, m := range messages {
		if !valid(m.ID, 256) || !valid(m.ThreadID, 256) || m.Payload == nil || seen[m.ID] {
			return ErrInvalid
		}
		seen[m.ID] = true
		var err error
		encoded[i], err = json.Marshal(m)
		if err != nil {
			return ErrInvalid
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if !bindingCurrent(ctx, tx, expected.AccountID, expected.BindingID) {
		return ErrConflict
	}
	current, err := state(ctx, tx, expected.AccountID)
	if err != nil || current.BindingID != expected.BindingID {
		return ErrConflict
	}
	now := s.now()
	for i, m := range messages {
		_, err = tx.ExecContext(ctx, `INSERT INTO mail_captured_messages (account_id,provider_message_id,provider_thread_id,provider_history_id,payload_json,captured_unix_ms,generation) VALUES (?,?,?,?,?,?,?) ON CONFLICT(account_id,provider_message_id) DO UPDATE SET provider_thread_id=excluded.provider_thread_id,provider_history_id=excluded.provider_history_id,payload_json=excluded.payload_json,captured_unix_ms=excluded.captured_unix_ms,generation=excluded.generation`, expected.AccountID, m.ID, m.ThreadID, m.HistoryID, encoded[i], now, current.Generation)
		if err != nil {
			return err
		}
		if s.Observer != nil {
			if err = s.Observer.Upsert(ctx, tx, expected.AccountID, m, now); err != nil {
				return err
			}
		}
	}
	if err = checkSyncCommit(ctx, tx, expected.AccountID, expected.BindingID); err != nil {
		return err
	}
	return tx.Commit()
}

// BeginIncremental resumes from the last committed history checkpoint. It
// does not mark unseen cached messages for deletion, unlike a full scan.
func (s Store) BeginIncremental(ctx context.Context, account, binding string) (State, error) {
	if s.DB == nil || s.Now == nil || !valid(account, 128) || !valid(binding, 128) {
		return State{}, ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return State{}, err
	}
	defer tx.Rollback()
	if !bindingCurrent(ctx, tx, account, binding) {
		return State{}, ErrConflict
	}
	current, err := state(ctx, tx, account)
	if err != nil || current.BindingID != binding || current.Phase != "idle" || current.ReconcileFull || !valid(current.StartHistoryID, 256) || current.PageToken != "" {
		return State{}, ErrConflict
	}
	if _, err = batch(ctx, tx, account); !errors.Is(err, sql.ErrNoRows) {
		return State{}, ErrConflict
	}
	phase, err := nextPhase(current.Phase, generated.SyncBeginIncremental)
	if err != nil {
		return State{}, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE mail_sync_state SET phase=?,reconcile_full=0,revision=revision+1,updated_unix_ms=? WHERE account_id=? AND binding_id=? AND revision=? AND phase='idle'`, phase, s.now(), account, binding, current.Revision)
	if err != nil {
		return State{}, err
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return State{}, ErrConflict
	}
	v, err := state(ctx, tx, account)
	if err != nil {
		return State{}, err
	}
	if err = checkSyncCommit(ctx, tx, account, binding); err != nil {
		return State{}, err
	}
	if err = tx.Commit(); err != nil {
		return State{}, err
	}
	return v, nil
}
