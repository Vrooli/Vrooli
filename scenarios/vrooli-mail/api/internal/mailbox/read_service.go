package mailbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/gmail"
)

var ErrMessageDenied = errors.New("mail message unavailable")

type MessageDB interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}
type CapturedMessage struct {
	AccountID      string
	Message        gmail.Message
	CapturedUnixMS int64
}
type MessageCursor struct {
	CapturedUnixMS int64
	ID             string
}
type MessagePage struct {
	Messages []CapturedMessage
	Next     *MessageCursor
}

// ReadService enforces account-specific grants before loading protected cached
// content and rechecks before returning it. Provider content remains untrusted.
type ReadService struct {
	DB     MessageDB
	Grants ReadGrant
	Now    func() time.Time
}

func (s ReadService) authorize(ctx context.Context, account string) (identity.Principal, error) {
	if s.DB == nil || s.Grants == nil || s.Now == nil || !valid(account, 128) {
		return identity.Principal{}, ErrMessageDenied
	}
	p, err := accounts.RequireAccountCapability(ctx, "vrooli-mail:read", "mail.message.read", account)
	if err != nil || !p.IsVerified() || p.Source == "" || p.Source == identity.SourceUnknown || p.Source == identity.SourceUIFailOpen || strings.TrimSpace(p.OwnerSubject()) == "" || (!p.ExpiresAt.IsZero() && !s.Now().Before(p.ExpiresAt)) {
		return identity.Principal{}, ErrMessageDenied
	}
	ok, err := s.Grants.CanRead(ctx, p, account)
	if err != nil || !ok {
		return identity.Principal{}, ErrMessageDenied
	}
	return p, nil
}
func (s ReadService) recheck(ctx context.Context, p identity.Principal, account string) error {
	ok, err := s.Grants.CanRead(ctx, p, account)
	if err != nil || !ok || (!p.ExpiresAt.IsZero() && !s.Now().Before(p.ExpiresAt)) {
		return ErrMessageDenied
	}
	return nil
}
func decodeCaptured(account, id, thread string, payload []byte, captured int64) (CapturedMessage, error) {
	var m gmail.Message
	if json.Unmarshal(payload, &m) != nil || m.ID != id || m.ThreadID != thread || m.Payload == nil {
		return CapturedMessage{}, ErrMessageDenied
	}
	return CapturedMessage{AccountID: account, Message: m, CapturedUnixMS: captured}, nil
}

// Get does not distinguish absent, unauthorized and malformed messages.
func (s ReadService) Get(ctx context.Context, account, id string) (CapturedMessage, error) {
	p, err := s.authorize(ctx, account)
	if err != nil || !valid(id, 256) {
		return CapturedMessage{}, ErrMessageDenied
	}
	var thread string
	var payload []byte
	var captured int64
	err = s.DB.QueryRowContext(ctx, `SELECT provider_thread_id,payload_json,captured_unix_ms FROM mail_captured_messages WHERE account_id=? AND provider_message_id=?`, account, id).Scan(&thread, &payload, &captured)
	if err != nil {
		return CapturedMessage{}, ErrMessageDenied
	}
	message, err := decodeCaptured(account, id, thread, payload, captured)
	if err != nil {
		return CapturedMessage{}, err
	}
	if err = s.recheck(ctx, p, account); err != nil {
		return CapturedMessage{}, err
	}
	return message, nil
}

// List uses a stable account-scoped cursor and does not imply capture or index
// completeness. Callers must present separate synchronization freshness.
func (s ReadService) List(ctx context.Context, account string, limit int, cursor *MessageCursor) (MessagePage, error) {
	return s.list(ctx, account, "", "", limit, cursor)
}

// ListThread returns captured messages in one account-scoped provider thread.
// It does not assert that every message in the provider thread was captured.
func (s ReadService) ListThread(ctx context.Context, account, thread string, limit int, cursor *MessageCursor) (MessagePage, error) {
	if !valid(thread, 256) {
		return MessagePage{}, ErrInvalid
	}
	return s.list(ctx, account, thread, "", limit, cursor)
}

// ListFiltered applies a provider label to individual captured messages. An
// optional thread constraint does not imply a thread-wide label.
func (s ReadService) ListFiltered(ctx context.Context, account, thread, label string, limit int, cursor *MessageCursor) (MessagePage, error) {
	if !valid(label, 256) || (thread != "" && !valid(thread, 256)) {
		return MessagePage{}, ErrInvalid
	}
	return s.list(ctx, account, thread, label, limit, cursor)
}

func (s ReadService) list(ctx context.Context, account, thread, label string, limit int, cursor *MessageCursor) (MessagePage, error) {
	p, err := s.authorize(ctx, account)
	if err != nil {
		return MessagePage{}, err
	}
	if limit < 1 || limit > 100 || (cursor != nil && (!valid(cursor.ID, 256) || cursor.CapturedUnixMS < 0)) {
		return MessagePage{}, ErrInvalid
	}
	query := `SELECT provider_message_id,provider_thread_id,payload_json,captured_unix_ms FROM mail_captured_messages WHERE account_id=?`
	args := []any{account}
	if thread != "" {
		query += ` AND provider_thread_id=?`
		args = append(args, thread)
	}
	if label != "" {
		query += ` AND EXISTS (SELECT 1 FROM json_each(CAST(payload_json AS TEXT), '$.labelIds') WHERE type='text' AND value=?)`
		args = append(args, label)
	}
	if cursor != nil {
		query += ` AND (captured_unix_ms<? OR (captured_unix_ms=? AND provider_message_id>?))`
		args = append(args, cursor.CapturedUnixMS, cursor.CapturedUnixMS, cursor.ID)
	}
	query += ` ORDER BY captured_unix_ms DESC,provider_message_id ASC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return MessagePage{}, ErrMessageDenied
	}
	items := make([]CapturedMessage, 0, limit+1)
	var totalBytes int
	hasMore := false
	for rows.Next() {
		var id, thread string
		var data []byte
		var at int64
		if err = rows.Scan(&id, &thread, &data, &at); err != nil {
			rows.Close()
			return MessagePage{}, ErrMessageDenied
		}
		if totalBytes+len(data) > 40<<20 {
			if len(items) == 0 {
				rows.Close()
				return MessagePage{}, ErrMessageDenied
			}
			hasMore = true
			break
		}
		totalBytes += len(data)
		m, e := decodeCaptured(account, id, thread, data, at)
		if e != nil {
			rows.Close()
			return MessagePage{}, ErrMessageDenied
		}
		items = append(items, m)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return MessagePage{}, ErrMessageDenied
	}
	var next *MessageCursor
	if len(items) > limit {
		items = items[:limit]
		hasMore = true
	}
	if hasMore {
		last := items[len(items)-1]
		next = &MessageCursor{CapturedUnixMS: last.CapturedUnixMS, ID: last.Message.ID}
	}
	if err = s.recheck(ctx, p, account); err != nil {
		return MessagePage{}, err
	}
	return MessagePage{Messages: items, Next: next}, nil
}
