package calendar

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
)

const providerFreshnessWindow = 30 * time.Minute

type externalBusyResult struct {
	intervals []capacityInterval
	minutes   int
	events    int
	freshness string
}

func (r *sqliteRepository) externalBusyOn(ctx context.Context, db database.SQLExecutor, date string) (externalBusyResult, error) {
	rows, err := db.QueryContext(ctx, `SELECT c.status,c.source_kind,c.last_sync_at,COALESCE(s.window_start,''),COALESCE(s.window_end,''),e.id,e.start_minutes,e.duration_minutes
		FROM provider_connections c LEFT JOIN imported_events e
		ON c.id=e.connection_id AND e.local_date=? AND e.status='active' AND e.busy=1 AND c.status<>'disconnected'
		LEFT JOIN provider_calendar_sync s ON s.connection_id=c.id`, date)
	if err != nil {
		// Calendar unit fixtures from before the integrations domain do not have
		// its optional tables. A fresh production schema always does.
		if strings.Contains(err.Error(), "no such table: provider_connections") ||
			strings.Contains(err.Error(), "no such table: imported_events") {
			return externalBusyResult{}, nil
		}
		return externalBusyResult{}, err
	}
	defer rows.Close()
	result := externalBusyResult{}
	var providerFreshness string
	eventIDs := make(map[string]struct{})
	cutoff := r.clock.Now().Add(-providerFreshnessWindow)
	for rows.Next() {
		var status, kind, last, windowStart, windowEnd string
		var id sql.NullString
		var start, duration sql.NullInt32
		if err := rows.Scan(&status, &kind, &last, &windowStart, &windowEnd, &id, &start, &duration); err != nil {
			return externalBusyResult{}, err
		}
		if status == "disconnected" {
			if kind == "provider" {
				providerFreshness = "disconnected"
			} else if result.freshness == "" {
				result.freshness = "disconnected"
			}
			continue
		}
		if kind == "provider" {
			synced, _ := time.Parse(time.RFC3339Nano, last)
			if status != "synced" || synced.Before(cutoff) || date < windowStart || date >= windowEnd {
				providerFreshness = "stale"
			} else if providerFreshness != "stale" {
				providerFreshness = "fresh"
			}
		}
		if id.Valid && start.Valid && duration.Valid {
			result.intervals = append(result.intervals, capacityInterval{start: int(start.Int32), end: int(start.Int32) + int(duration.Int32)})
			eventID := id.String
			if kind == "provider" {
				// An occurrence can have several slices on a clock-change day.
				if prefix, _, ok := strings.Cut(eventID, "/"); ok {
					eventID = prefix
				}
			}
			eventIDs[eventID] = struct{}{}
		}
		if kind != "provider" && status == "synced" {
			result.freshness = "fresh"
		}
	}
	if err := rows.Err(); err != nil {
		return externalBusyResult{}, err
	}
	if providerFreshness != "" {
		result.freshness = providerFreshness
	}
	result.events = len(eventIDs)
	result.minutes = intervalUnionMinutes(append([]capacityInterval(nil), result.intervals...))
	return result, nil
}
