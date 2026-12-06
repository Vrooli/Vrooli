package mailbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/mailbox/flow/generated"
)

type historyBatch struct{ Binding, Start, Page, Next, Checkpoint string }

func batch(ctx context.Context, tx *sql.Tx, account string) (historyBatch, error) {
	var b historyBatch
	err := tx.QueryRowContext(ctx, `SELECT binding_id,start_history_id,page_token,next_page_token,checkpoint FROM mail_history_batches WHERE account_id=?`, account).Scan(&b.Binding, &b.Start, &b.Page, &b.Next, &b.Checkpoint)
	return b, err
}
func sameState(a, b State) bool {
	return a.AccountID == b.AccountID && a.BindingID == b.BindingID && a.Phase == "catchup" && b.Phase == "catchup" && a.Revision == b.Revision && a.Generation == b.Generation && a.ReconcileFull == b.ReconcileFull && a.PageToken == b.PageToken && a.StartHistoryID == b.StartHistoryID
}

// StageHistory durably records the complete set of changed IDs from one
// provider page before processing any of them. Beginning another full scan
// clears staged work as part of the same transaction.
func (s Store) StageHistory(ctx context.Context, expected State, ids []string, next, checkpoint string) (State, error) {
	if s.DB == nil || s.Now == nil || expected.Phase != "catchup" || !valid(expected.AccountID, 128) || !valid(expected.BindingID, 128) || len(next) > 4096 || len(checkpoint) > 256 || (next == "" && !valid(checkpoint, 256)) {
		return State{}, ErrInvalid
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !valid(id, 256) || seen[id] {
			return State{}, ErrInvalid
		}
		seen[id] = true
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
	if err != nil || !sameState(current, expected) {
		return State{}, ErrConflict
	}
	if _, err = batch(ctx, tx, expected.AccountID); !errors.Is(err, sql.ErrNoRows) {
		return State{}, ErrConflict
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO mail_history_batches VALUES (?,?,?,?,?,?)`, expected.AccountID, expected.BindingID, expected.StartHistoryID, expected.PageToken, next, checkpoint)
	if err != nil {
		return State{}, err
	}
	for _, id := range ids {
		if _, err = tx.ExecContext(ctx, `INSERT INTO mail_history_pending VALUES (?,?)`, expected.AccountID, id); err != nil {
			return State{}, err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE mail_sync_state SET revision=revision+1,updated_unix_ms=? WHERE account_id=?`, s.now(), expected.AccountID); err != nil {
		return State{}, err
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

// PendingHistory returns at most limit IDs from the staged page. No protected
// message data is disclosed; the caller must still verify the live binding.
func (s Store) PendingHistory(ctx context.Context, expected State, limit int) ([]string, bool, error) {
	if s.DB == nil || expected.Phase != "catchup" || limit < 1 || limit > 100 {
		return nil, false, ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	if !bindingCurrent(ctx, tx, expected.AccountID, expected.BindingID) {
		return nil, false, ErrConflict
	}
	current, err := state(ctx, tx, expected.AccountID)
	if err != nil || !sameState(current, expected) {
		return nil, false, ErrConflict
	}
	b, err := batch(ctx, tx, expected.AccountID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if b.Binding != expected.BindingID || b.Start != expected.StartHistoryID || b.Page != expected.PageToken {
		return nil, false, ErrConflict
	}
	rows, err := tx.QueryContext(ctx, `SELECT message_id FROM mail_history_pending WHERE account_id=? ORDER BY message_id LIMIT ?`, expected.AccountID, limit)
	if err != nil {
		return nil, false, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, false, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, false, err
	}
	if err = tx.Commit(); err != nil {
		return nil, false, err
	}
	return ids, true, nil
}

// ApplyHistoryChunk commits a bounded subset and only advances the provider
// page when every staged ID has been processed successfully.
func (s Store) ApplyHistoryChunk(ctx context.Context, expected State, messages []gmail.Message, deleted []string) (State, error) {
	if s.DB == nil || s.Now == nil || expected.Phase != "catchup" || len(messages)+len(deleted) > 5 {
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
	for _, id := range deleted {
		if !valid(id, 256) || seen[id] {
			return State{}, ErrInvalid
		}
		seen[id] = true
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
	if err != nil || !sameState(current, expected) {
		return State{}, ErrConflict
	}
	b, err := batch(ctx, tx, expected.AccountID)
	if err != nil || b.Binding != expected.BindingID || b.Start != expected.StartHistoryID || b.Page != expected.PageToken {
		return State{}, ErrConflict
	}
	for id := range seen {
		var n int
		if err = tx.QueryRowContext(ctx, `SELECT 1 FROM mail_history_pending WHERE account_id=? AND message_id=?`, expected.AccountID, id).Scan(&n); err != nil {
			return State{}, ErrConflict
		}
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
	for _, id := range deleted {
		if _, err = tx.ExecContext(ctx, `DELETE FROM mail_captured_messages WHERE account_id=? AND provider_message_id=?`, expected.AccountID, id); err != nil {
			return State{}, err
		}
		if s.Observer != nil {
			if err = s.Observer.Delete(ctx, tx, expected.AccountID, id); err != nil {
				return State{}, err
			}
		}
	}
	for id := range seen {
		if _, err = tx.ExecContext(ctx, `DELETE FROM mail_history_pending WHERE account_id=? AND message_id=?`, expected.AccountID, id); err != nil {
			return State{}, err
		}
	}
	var remaining int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM mail_history_pending WHERE account_id=?`, expected.AccountID).Scan(&remaining); err != nil {
		return State{}, err
	}
	if len(seen) == 0 && remaining > 0 {
		return State{}, ErrConflict
	}
	event := generated.SyncHistoryChunk
	if remaining == 0 {
		if b.Next == "" {
			event = generated.SyncHistoryFinish
		} else {
			event = generated.SyncHistoryPage
		}
	}
	phase, err := nextPhase(current.Phase, event)
	if err != nil {
		return State{}, err
	}
	history, page := current.StartHistoryID, current.PageToken
	if remaining == 0 {
		page = b.Next
		if b.Next == "" {
			history = b.Checkpoint
			if current.ReconcileFull {
				if _, err = tx.ExecContext(ctx, `DELETE FROM mail_captured_messages WHERE account_id=? AND generation<>?`, expected.AccountID, current.Generation); err != nil {
					return State{}, err
				}
				if s.Observer != nil {
					if err = s.Observer.Reconcile(ctx, tx, expected.AccountID); err != nil {
						return State{}, err
					}
				}
			}
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM mail_history_batches WHERE account_id=?`, expected.AccountID); err != nil {
			return State{}, err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE mail_sync_state SET phase=?,start_history_id=?,page_token=?,reconcile_full=?,captured_count=(SELECT count(*) FROM mail_captured_messages WHERE account_id=?),revision=revision+1,updated_unix_ms=? WHERE account_id=?`, phase, history, page, phase != "idle" && current.ReconcileFull, expected.AccountID, now, expected.AccountID)
	if err != nil {
		return State{}, err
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
