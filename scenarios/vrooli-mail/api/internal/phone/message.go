package phone

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Message sources. Reader is the macOS chat.db path; webhook-* are the
// platform forwarders; imessage/sms/rcs describe the transport itself.
const (
	SourceIMessage       = "imessage"
	SourceSMS            = "sms"
	SourceRCS            = "rcs"
	SourceWebhookIOS     = "webhook-ios"
	SourceWebhookAndroid = "webhook-android"
	SourceReader         = "reader"
)

// Message is one captured inbound message. The body is captured text and is
// untrusted. A verification code is never a stored field of this record.
type Message struct {
	AccountID      string
	MessageID      string
	Source         string
	Sender         string
	ReceivedUnixMS int64
	Body           string
	IngestedUnixMS int64
	Platform       string
}

var ErrInvalidMessage = errors.New("phone message identity, sender, and body are required")

func nowUnixMS() int64 { return time.Now().UnixMilli() }

// MessageStore persists captured phone messages and answers bounded recent
// reads. It is the seam the code service scans.
type MessageStore struct {
	DB  SQLExecutor
	Now func() time.Time
}

func (s MessageStore) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

// Ingest stores a captured message. Re-ingesting the same message id for the
// same account is a no-op, so a retried webhook or a repeated reader run can
// never duplicate or overwrite history.
func (s MessageStore) Ingest(ctx context.Context, m Message) error {
	_, err := s.IngestNew(ctx, m)
	return err
}

// IngestNew stores a captured message and reports whether a new row was
// inserted. It returns false when the (account_id, message_id) pair already
// existed, which is how a repeated reader run stays idempotent.
func (s MessageStore) IngestNew(ctx context.Context, m Message) (bool, error) {
	if strings.TrimSpace(m.AccountID) == "" || strings.TrimSpace(m.MessageID) == "" || strings.TrimSpace(m.Sender) == "" || strings.TrimSpace(m.Body) == "" {
		return false, ErrInvalidMessage
	}
	received := m.ReceivedUnixMS
	if received <= 0 {
		received = s.now().UnixMilli()
	}
	source := m.Source
	if strings.TrimSpace(source) == "" {
		source = SourceReader
	}
	platform := NormalizePlatform(m.Platform)
	result, err := s.DB.ExecContext(ctx, `INSERT INTO phone_messages (account_id, message_id, source, sender, received_unix_ms, body, ingested_unix_ms, platform) VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(account_id, message_id) DO NOTHING`,
		m.AccountID, m.MessageID, source, m.Sender, received, m.Body, s.now().UnixMilli(), platform)
	if err != nil {
		return false, err
	}
	// The insert succeeded. If the driver cannot report affected rows, treat the
	// message as ingested rather than silently dropping it from a count.
	affected, err := result.RowsAffected()
	if err != nil {
		return true, nil
	}
	return affected > 0, nil
}

// Recent returns the newest captured messages for an account at or after
// sinceUnixMS, newest first, bounded by limit.
func (s MessageStore) Recent(ctx context.Context, accountID string, sinceUnixMS int64, limit int) ([]Message, error) {
	if strings.TrimSpace(accountID) == "" {
		return nil, ErrInvalidMessage
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT account_id, message_id, source, sender, received_unix_ms, body, ingested_unix_ms, platform FROM phone_messages WHERE account_id = ? AND received_unix_ms >= ? ORDER BY received_unix_ms DESC, message_id ASC LIMIT ?`,
		accountID, sinceUnixMS, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.AccountID, &m.MessageID, &m.Source, &m.Sender, &m.ReceivedUnixMS, &m.Body, &m.IngestedUnixMS, &m.Platform); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// LastReceivedUnixMS reports the newest captured message time across every
// account; 0 when nothing has been captured. It powers setup readiness.
func (s MessageStore) LastReceivedUnixMS(ctx context.Context) (int64, error) {
	var last int64
	err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(received_unix_ms), 0) FROM phone_messages`).Scan(&last)
	return last, err
}
