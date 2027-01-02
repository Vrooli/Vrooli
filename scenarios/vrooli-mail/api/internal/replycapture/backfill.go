package replycapture

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"vrooli-mail/internal/communication"
	"vrooli-mail/internal/gmail"
)

type BackfillDB interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// Backfill processes bounded durable scans. It only observes previously
// captured content; it neither contacts a provider nor routes notifications.
type Backfill struct{ DB BackfillDB }

type damagedCapture struct{ command string }

func (e damagedCapture) Error() string { return "captured message unavailable for reply backfill" }

func (b Backfill) Process(ctx context.Context, scope communication.ProposalScope, budget int) error {
	if b.DB == nil || strings.TrimSpace(scope.OwnerSubject) == "" || strings.TrimSpace(scope.AccountID) == "" || budget < 1 || budget > 100 {
		return errors.New("invalid reply backfill")
	}
	var failures []error
	for i := 0; i < budget; i++ {
		found, err := b.step(ctx, scope)
		if err != nil {
			var damaged damagedCapture
			if !errors.As(err, &damaged) {
				return errors.Join(append(failures, err)...)
			}
			// The failed transaction has rolled back before recording the delay;
			// no cursor advances past content that has not been examined.
			_, deferErr := b.DB.ExecContext(ctx, `INSERT INTO mail_reply_backfill_retries (command_id,retry_after_unix_ms) VALUES (?,?) ON CONFLICT(command_id) DO UPDATE SET retry_after_unix_ms=excluded.retry_after_unix_ms`, damaged.command, time.Now().Add(time.Minute).UnixMilli())
			if deferErr != nil {
				return errors.Join(append(failures, err, deferErr)...)
			}
			failures = append(failures, err)
			continue
		}
		if !found {
			return errors.Join(failures...)
		}
	}
	return errors.Join(failures...)
}

func (b Backfill) step(ctx context.Context, scope communication.ProposalScope) (bool, error) {
	tx, err := b.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var command, cursor, thread string
	err = tx.QueryRowContext(ctx, `SELECT b.command_id,b.after_message_id,c.provider_thread_id FROM mail_reply_backfills b JOIN mail_send_commands c ON c.command_id=b.command_id AND c.owner_subject=b.owner_subject AND c.account_id=b.account_id LEFT JOIN mail_reply_backfill_retries r ON r.command_id=b.command_id WHERE b.owner_subject=? AND b.account_id=? AND b.complete=0 AND c.state='sent' AND c.provider_thread_id<>'' AND (r.command_id IS NULL OR r.retry_after_unix_ms<=?) ORDER BY b.command_id LIMIT 1`, scope.OwnerSubject, scope.AccountID, time.Now().UnixMilli()).Scan(&command, &cursor, &thread)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var id string
	var payload []byte
	var captured int64
	var result sql.Result
	err = tx.QueryRowContext(ctx, `SELECT provider_message_id,payload_json,captured_unix_ms FROM mail_captured_messages WHERE account_id=? AND provider_thread_id=? AND provider_message_id>? ORDER BY provider_message_id LIMIT 1`, scope.AccountID, thread, cursor).Scan(&id, &payload, &captured)
	if errors.Is(err, sql.ErrNoRows) {
		result, err = tx.ExecContext(ctx, `UPDATE mail_reply_backfills SET complete=1 WHERE command_id=? AND owner_subject=? AND account_id=? AND after_message_id=? AND complete=0`, command, scope.OwnerSubject, scope.AccountID, cursor)
	} else if err == nil {
		var message gmail.Message
		if len(payload) > 40<<20 || json.Unmarshal(payload, &message) != nil || message.ID != id || message.ThreadID != thread || message.Payload == nil {
			return false, damagedCapture{command: command}
		}
		if err = (ReplyCapture{}).Upsert(ctx, tx, scope.AccountID, message, captured); err != nil {
			return false, err
		}
		result, err = tx.ExecContext(ctx, `UPDATE mail_reply_backfills SET after_message_id=? WHERE command_id=? AND owner_subject=? AND account_id=? AND after_message_id=? AND complete=0`, id, command, scope.OwnerSubject, scope.AccountID, cursor)
	}
	if err != nil {
		return false, err
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		return false, errors.New("reply backfill cursor changed")
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM mail_reply_backfill_retries WHERE command_id=?`, command); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// Callback supplies a bounded best-effort pass after an authorized operation.
// Errors are returned to the owner for logging; the durable cursor is retained.
func (b Backfill) Callback(ctx context.Context, scope communication.ProposalScope) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return b.Process(ctx, scope, 8)
}
