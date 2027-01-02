package emaildelivery

import (
	"context"
	"database/sql"
	"time"
)

type AdminReportStore interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// AdminDetails reads optional quota, queue, and message history sections for
// the operator report. Unavailable sections are omitted independently.
func AdminDetails(ctx context.Context, db AdminReportStore, recipient, messageID string) map[string]any {
	result := map[string]any{}
	if db == nil {
		return result
	}
	if quotas, err := quotaAdminRows(ctx, db); err == nil {
		result["quotas"] = quotas
	}
	if queue, err := queueHealth(ctx, db); err == nil {
		result["queue_health"] = queue
	}
	if history, err := messageHistory(ctx, db, recipient, messageID); err == nil {
		result["history"] = history
	}
	return result
}

func quotaAdminRows(ctx context.Context, db AdminReportStore) ([]map[string]any, error) {
	rows, err := db.QueryContext(ctx, `SELECT provider_id, window_key, used_count, ceiling, window_started_at, window_ends_at FROM email_quota_windows WHERE window_ends_at > NOW() ORDER BY provider_id, window_ends_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []map[string]any
	for rows.Next() {
		var provider, key string
		var used, ceiling int
		var started, ends time.Time
		if err := rows.Scan(&provider, &key, &used, &ceiling, &started, &ends); err != nil {
			return nil, err
		}
		result = append(result, map[string]any{"provider_id": provider, "window": key, "used": used, "ceiling": ceiling, "started_at": started, "ends_at": ends})
	}
	return result, rows.Err()
}

func queueHealth(ctx context.Context, db AdminReportStore) (map[string]any, error) {
	rows, err := db.QueryContext(ctx, `SELECT priority, COUNT(*), COALESCE(EXTRACT(EPOCH FROM (NOW() - MIN(requested_at))),0)::bigint FROM email_outbox WHERE status IN ('pending','retry','unknown','claimed') GROUP BY priority ORDER BY priority DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byPriority := []map[string]any{}
	var oldest int64
	for rows.Next() {
		var priority, count int
		var age int64
		if err := rows.Scan(&priority, &count, &age); err != nil {
			return nil, err
		}
		if age > oldest {
			oldest = age
		}
		byPriority = append(byPriority, map[string]any{"priority": priority, "depth": count, "oldest_age_seconds": age})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var median sql.NullFloat64
	if err := db.QueryRowContext(ctx, `SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY EXTRACT(EPOCH FROM (accepted_at - requested_at))) FROM email_outbox WHERE accepted_at IS NOT NULL AND requested_at >= NOW() - INTERVAL '24 hours'`).Scan(&median); err != nil {
		return nil, err
	}
	var medianValue any
	if median.Valid {
		medianValue = median.Float64
	}
	return map[string]any{"by_priority": byPriority, "oldest_wait_seconds": oldest, "median_acceptance_seconds_24h": medianValue}, nil
}

func messageHistory(ctx context.Context, db AdminReportStore, recipient, messageID string) ([]map[string]any, error) {
	rows, err := db.QueryContext(ctx, `SELECT id::text, purpose, recipient, requested_at, provider_id, accepted_at, status, last_error, provider_message_id FROM email_outbox WHERE ($1 = '' OR recipient ILIKE '%' || $1 || '%') AND ($2 = '' OR id::text = $2) ORDER BY requested_at DESC LIMIT 50`, recipient, messageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []map[string]any
	for rows.Next() {
		var id, purpose, to, status string
		var provider, lastError, providerMessage sql.NullString
		var requested time.Time
		var accepted sql.NullTime
		if err := rows.Scan(&id, &purpose, &to, &requested, &provider, &accepted, &status, &lastError, &providerMessage); err != nil {
			return nil, err
		}
		item := map[string]any{"id": id, "purpose": purpose, "recipient": to, "requested_at": requested, "provider_id": provider.String, "status": status, "last_error": lastError.String, "provider_message_id": providerMessage.String}
		if accepted.Valid {
			item["accepted_at"] = accepted.Time
			item["acceptance_seconds"] = accepted.Time.Sub(requested).Seconds()
		}
		item["attempts"] = attemptHistory(ctx, db, id)
		result = append(result, item)
	}
	return result, rows.Err()
}

func attemptHistory(ctx context.Context, db AdminReportStore, outboxID string) []map[string]any {
	rows, err := db.QueryContext(ctx, `SELECT attempt_number, provider_id, outcome, diagnostic_code, provider_message_id, started_at, finished_at FROM email_attempts WHERE outbox_id=$1 ORDER BY attempt_number`, outboxID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var result []map[string]any
	for rows.Next() {
		var number int
		var provider, outcome string
		var diagnostic, message sql.NullString
		var started time.Time
		var finished sql.NullTime
		if rows.Scan(&number, &provider, &outcome, &diagnostic, &message, &started, &finished) != nil {
			continue
		}
		item := map[string]any{"attempt": number, "provider_id": provider, "outcome": outcome, "diagnostic": diagnostic.String, "provider_message_id": message.String, "started_at": started}
		if finished.Valid {
			item["finished_at"] = finished.Time
		}
		result = append(result, item)
	}
	return result
}
