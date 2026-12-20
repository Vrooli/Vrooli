package monetization

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// SQLDialect selects the placeholder syntax used by a durable outbox store.
// The store assumes the shared monetization_usage_outbox schema and a unique
// operation_id constraint supplied by the scenario's migration.
type SQLDialect string

const (
	SQLDialectSQLite   SQLDialect = "sqlite"
	SQLDialectPostgres SQLDialect = "postgres"
)

const (
	sqlPlaceholderFirst  = 1
	sqlPlaceholderSecond = 2
	sqlPlaceholderThird  = 3
)

// SQLExecutor is the narrow database seam needed by SQLStore. It deliberately
// excludes transactions because each state transition is one atomic SQL
// statement guarded by the operation id.
type SQLExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// SQLStore persists the shared outbox contract in SQLite or PostgreSQL. It
// stores the full usage event so retries preserve the same idempotency key and
// payload across process restarts.
type SQLStore struct {
	db      SQLExecutor
	dialect SQLDialect
}

// NewSQLStore constructs a durable shared outbox store. The caller owns the
// database lifecycle and must have applied the shared outbox schema first.
func NewSQLStore(db SQLExecutor, dialect SQLDialect) *SQLStore {
	return &SQLStore{db: db, dialect: dialect}
}

func (s *SQLStore) placeholder(index int) string {
	if s != nil && s.dialect == SQLDialectPostgres {
		return fmt.Sprintf("$%d", index)
	}
	return "?"
}

// Append treats an identical event as an idempotent no-op. A duplicate
// cannot replace the earlier subject or silently acknowledge different units.
func (s *SQLStore) Append(ctx context.Context, usage Usage) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilOutbox
	}
	payload, err := json.Marshal(usage)
	if err != nil {
		return false, fmt.Errorf("marshal monetization usage: %w", err)
	}
	query := fmt.Sprintf(`
		INSERT INTO monetization_usage_outbox (operation_id, user_identity, payload, status, next_attempt_at)
		VALUES (%s, %s, %s, 'pending', CURRENT_TIMESTAMP)
		ON CONFLICT(operation_id) DO NOTHING
	`, s.placeholder(sqlPlaceholderFirst), s.placeholder(sqlPlaceholderSecond), s.placeholder(sqlPlaceholderThird))
	result, err := s.db.ExecContext(ctx, query, usage.OperationID, usage.UserIdentity, string(payload))
	if err != nil {
		return false, fmt.Errorf("persist monetization usage: %w", err)
	}
	inserted, err := result.RowsAffected()
	if err != nil || inserted > 0 {
		return inserted > 0, err
	}
	query = "SELECT user_identity, payload FROM monetization_usage_outbox WHERE operation_id=" + s.placeholder(1)
	rows, err := s.db.QueryContext(ctx, query, usage.OperationID)
	if err != nil {
		return false, fmt.Errorf("read existing operation: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return false, err
		}
		return false, ErrUsageConflict
	}
	var owner string
	var raw []byte
	if err := rows.Scan(&owner, &raw); err != nil {
		return false, err
	}
	var original Usage
	if owner != usage.UserIdentity || json.Unmarshal(raw, &original) != nil || !sameUsage(original, usage) {
		return false, ErrUsageConflict
	}
	return false, nil
}

// Pending returns ready undelivered events ordered by creation time.
func (s *SQLStore) Pending(ctx context.Context, limit int, now time.Time) ([]OutboxRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilOutbox
	}
	if limit <= 0 {
		return nil, nil
	}
	const pending = `SELECT operation_id,user_identity,payload,attempts,next_attempt_at,last_error,delivered_at
 FROM monetization_usage_outbox WHERE status='pending' AND delivered_at IS NULL`
	query := pending + " AND next_attempt_at <= $1 ORDER BY created_at, operation_id LIMIT $2"
	args := []any{now.UTC(), limit}
	if s.dialect == SQLDialectSQLite {
		// SQLite compares TIMESTAMP strings lexically. A local offset can make
		// a retry scheduled minutes ahead immediately eligible or hours late.
		// Use its date parser as a coarse filter. Older Go driver timestamps
		// need exact parsing below before they count toward the delivery limit.
		query = pending + ` AND (julianday(next_attempt_at)<=julianday(?) OR julianday(next_attempt_at) IS NULL)
 ORDER BY created_at, operation_id`
		args = []any{now.UTC().Format(time.RFC3339Nano)}
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query pending monetization usage: %w", err)
	}
	defer rows.Close()
	result := make([]OutboxRecord, 0, min(limit, 128))
	for len(result) < limit && rows.Next() {
		var operationID, identity, payload string
		var attempts int
		var nextAttemptValue any
		var lastError sql.NullString
		var deliveredAtValue any
		if err := rows.Scan(&operationID, &identity, &payload, &attempts, &nextAttemptValue, &lastError, &deliveredAtValue); err != nil {
			return nil, fmt.Errorf("scan pending monetization usage: %w", err)
		}
		deadline := databaseTimeOrZero(nextAttemptValue)
		if deadline.IsZero() || deadline.After(now) {
			continue
		}
		var usage Usage
		if err := json.Unmarshal([]byte(payload), &usage); err != nil {
			return nil, fmt.Errorf("decode pending monetization usage: %w", err)
		}
		if usage.OperationID == "" {
			usage.OperationID = operationID
		}
		if operationID == "" || usage.OperationID != operationID || identity == "" || usage.UserIdentity != identity {
			return nil, fmt.Errorf("%w: persisted outbox identity mismatch", ErrInvalidUsage)
		}
		record := OutboxRecord{Usage: usage, Attempts: attempts, NextAttemptAt: deadline}
		if lastError.Valid {
			record.LastError = lastError.String
		}
		record.DeliveredAt = databaseTimeOrZero(deliveredAtValue)
		result = append(result, record)
	}
	return result, rows.Err()
}

// MarkDelivered records the durable acknowledgement after the authority has
// accepted the event. The authority's operation id remains the final dedupe.
func (s *SQLStore) MarkDelivered(ctx context.Context, operationID string, at time.Time) error {
	if s == nil || s.db == nil {
		return ErrNilOutbox
	}
	query := fmt.Sprintf(`UPDATE monetization_usage_outbox SET status = 'delivered', delivered_at = %s, last_error = NULL, updated_at = CURRENT_TIMESTAMP WHERE operation_id = %s AND status='pending' AND delivered_at IS NULL`, s.placeholder(sqlPlaceholderFirst), s.placeholder(sqlPlaceholderSecond))
	_, err := s.db.ExecContext(ctx, query, s.timestamp(at), operationID)
	return err
}

// MarkRetry stores the next attempt time and error so a restart retains the
// retry schedule.
func (s *SQLStore) MarkRetry(ctx context.Context, operationID string, next time.Time, reason string) error {
	if s == nil || s.db == nil {
		return ErrNilOutbox
	}
	query := fmt.Sprintf(`UPDATE monetization_usage_outbox SET attempts = attempts + 1, last_error = %s, next_attempt_at = %s, updated_at = CURRENT_TIMESTAMP WHERE operation_id = %s AND status='pending' AND delivered_at IS NULL`, s.placeholder(sqlPlaceholderFirst), s.placeholder(sqlPlaceholderSecond), s.placeholder(sqlPlaceholderThird))
	_, err := s.db.ExecContext(ctx, query, reason, s.timestamp(next), operationID)
	return err
}

// PendingCount counts durable undelivered records for an account surface.
func (s *SQLStore) PendingCount(ctx context.Context, userIdentity string) (int, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilOutbox
	}
	userIdentity = strings.TrimSpace(userIdentity)
	if userIdentity == "" {
		return 0, nil
	}
	query := fmt.Sprintf(`SELECT COUNT(*) FROM monetization_usage_outbox WHERE status = 'pending' AND user_identity = %s`, s.placeholder(1))
	rows, err := s.db.QueryContext(ctx, query, userIdentity)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var count int
	if err := rows.Scan(&count); err != nil {
		return 0, err
	}
	return count, rows.Err()
}

func (s *SQLStore) timestamp(at time.Time) any {
	if s.dialect == SQLDialectSQLite {
		return at.UTC().Format(time.RFC3339Nano)
	}
	return at.UTC()
}

func databaseTimeOrZero(value any) time.Time {
	switch typed := value.(type) {
	case time.Time:
		return typed
	case string:
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05.999999999", "2006-01-02 15:04:05"} {
			if parsed, err := time.Parse(layout, typed); err == nil {
				return parsed
			}
		}
		// The former modernc default stored time.Time.String(), including
		// a numeric offset and a variable-length zone abbreviation.
		parts := strings.Fields(typed)
		if len(parts) >= 3 {
			if parsed, err := time.Parse("2006-01-02 15:04:05 -0700", strings.Join(parts[:3], " ")); err == nil {
				return parsed
			}
		}
	case []byte:
		return databaseTimeOrZero(string(typed))
	}
	return time.Time{}
}

var (
	_ OutboxStore    = (*SQLStore)(nil)
	_ PendingCounter = (*SQLStore)(nil)
)
