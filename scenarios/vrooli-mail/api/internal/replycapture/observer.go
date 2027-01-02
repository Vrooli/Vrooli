package replycapture

import (
	"context"
	"database/sql"
	"encoding/json"

	"vrooli-mail/internal/communication"
	"vrooli-mail/internal/gmail"
)

// ReplyCapture records only unverified possible replies, atomically with the
// mailbox capture that produced them. It performs no external notification.
type ReplyCapture struct{}

func (ReplyCapture) Upsert(ctx context.Context, tx *sql.Tx, account string, message gmail.Message, observed int64) error {
	if _, err := tx.ExecContext(ctx, `UPDATE mail_reply_candidates SET active=0 WHERE account_id=? AND provider_message_id=?`, account, message.ID); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT c.owner_subject,c.command_id,c.message_id,c.snapshot_bytes,c.snapshot_digest,c.binding_id,a.provider,a.provider_account_id FROM mail_send_commands c JOIN mail_accounts a ON a.id=c.account_id JOIN mail_account_bindings b ON b.account_id=a.id AND b.owner_subject=c.owner_subject WHERE c.account_id=? AND c.state='sent' AND c.provider_thread_id=? AND c.provider_message_id<>'' AND c.provider_message_id<>?`, account, message.ThreadID, message.ID)
	if err != nil {
		return err
	}
	type match struct{ owner, command string }
	var matches []match
	for rows.Next() {
		var owner, command, messageID, digest, binding, provider, providerID string
		var raw []byte
		if err = rows.Scan(&owner, &command, &messageID, &raw, &digest, &binding, &provider, &providerID); err != nil {
			rows.Close()
			return err
		}
		var snapshot communication.Snapshot
		if json.Unmarshal(raw, &snapshot) != nil || snapshot.AccountID != account || snapshot.BindingID != binding || snapshot.ProviderID != provider || snapshot.ProviderAccountID != providerID || !communication.ValidMessageID(messageID) {
			continue
		}
		actual, e := snapshot.Digest()
		if e != nil || actual != digest {
			continue
		}
		if gmail.PossibleReplyTo(message, messageID) {
			matches = append(matches, match{owner, command})
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, m := range matches {
		_, err = tx.ExecContext(ctx, `INSERT INTO mail_reply_candidates (owner_subject,account_id,command_id,provider_message_id,observed_unix_ms,active) VALUES (?,?,?,?,?,1) ON CONFLICT(owner_subject,account_id,command_id,provider_message_id) DO UPDATE SET active=1,observed_unix_ms=excluded.observed_unix_ms`, m.owner, account, m.command, message.ID, observed)
		if err != nil {
			return err
		}
	}
	return nil
}

func (ReplyCapture) Delete(ctx context.Context, tx *sql.Tx, account, message string) error {
	_, err := tx.ExecContext(ctx, `UPDATE mail_reply_candidates SET active=0 WHERE account_id=? AND provider_message_id=?`, account, message)
	return err
}

func (ReplyCapture) Reconcile(ctx context.Context, tx *sql.Tx, account string) error {
	_, err := tx.ExecContext(ctx, `UPDATE mail_reply_candidates SET active=0 WHERE account_id=? AND NOT EXISTS (SELECT 1 FROM mail_captured_messages m WHERE m.account_id=mail_reply_candidates.account_id AND m.provider_message_id=mail_reply_candidates.provider_message_id)`, account)
	return err
}
