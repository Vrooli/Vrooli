package calendar

import (
	"context"
	"personal-planner/internal/placement"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
)

const providerFreshnessWindow = 30 * time.Minute

type externalBusyResult struct {
	// Busy time from calendars that need the owner. Only this counts.
	intervals []capacityInterval
	// Busy time from "just so I know" calendars; shown, never counted.
	uncounted []capacityInterval
	// Counted entries with their titles, for the owner's own day view.
	holds     []DayHold
	minutes   int
	events    int
	freshness string
}

func (r *sqliteRepository) externalBusyOn(ctx context.Context, db database.SQLExecutor, date string, kinds sourceKinds) (externalBusyResult, error) {
	result := externalBusyResult{}
	freshness, connected, err := r.externalFreshness(ctx, db, date)
	if err != nil || !connected {
		return result, err
	}
	result.freshness = freshness
	rows, err := db.QueryContext(ctx, `SELECT e.connection_id,e.calendar_id,e.id,e.occurrence_key,e.title,e.start_minutes,e.duration_minutes
		FROM imported_events e JOIN provider_connections c ON c.id=e.connection_id
		WHERE e.local_date=? AND e.status='active' AND e.busy=1 AND c.status<>'disconnected'
		ORDER BY e.start_minutes,e.id`, date)
	if err != nil {
		return externalBusyResult{}, err
	}
	defer rows.Close()
	eventIDs := make(map[string]struct{})
	for rows.Next() {
		var connectionID, calendarID, id, occurrence, title string
		var start, duration int
		if err := rows.Scan(&connectionID, &calendarID, &id, &occurrence, &title, &start, &duration); err != nil {
			return externalBusyResult{}, err
		}
		interval := capacityInterval{Start: start, End: start + duration}
		if !kinds.counts(ConnectedCalendarSourceID(connectionID, calendarID)) {
			result.uncounted = append(result.uncounted, interval)
			continue
		}
		result.intervals = append(result.intervals, interval)
		result.holds = append(result.holds, DayHold{ID: "imported/" + id, Title: title, Kind: "imported", Start: interval.Start, End: interval.End, AllDay: interval.Start == 0 && interval.End == 1440})
		// An occurrence has one slice per civil day it touches.
		if occurrence == "" {
			occurrence, _, _ = strings.Cut(id, "/")
		}
		eventIDs[occurrence] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return externalBusyResult{}, err
	}
	result.events = len(eventIDs)
	result.minutes = placement.UnionMinutes(append([]capacityInterval(nil), result.intervals...))
	return result, nil
}

// externalFreshness reports fresh, stale, disconnected or "" (not yet
// synced) for the day. connected is false when no connection can exist.
func (r *sqliteRepository) externalFreshness(ctx context.Context, db database.SQLExecutor, date string) (freshness string, connected bool, err error) {
	rows, err := db.QueryContext(ctx, `SELECT c.status,c.source_kind,c.last_sync_at,COALESCE(MAX(s.window_start),''),COALESCE(MIN(s.window_end),'')
		FROM provider_connections c LEFT JOIN provider_calendar_sync s ON s.connection_id=c.id GROUP BY c.id`)
	if err != nil {
		// Calendar unit fixtures from before the integrations domain do not have
		// its optional tables. A fresh production schema always does.
		if strings.Contains(err.Error(), "no such table") {
			return "", false, nil
		}
		return "", false, err
	}
	defer rows.Close()
	cutoff := r.clock.Now().Add(-providerFreshnessWindow)
	fixture, provider := "", ""
	for rows.Next() {
		var status, kind, last, windowStart, windowEnd string
		if err := rows.Scan(&status, &kind, &last, &windowStart, &windowEnd); err != nil {
			return "", false, err
		}
		if kind != "provider" {
			switch {
			case status == "synced":
				fixture = "fresh"
			case status == "disconnected" && fixture == "":
				fixture = "disconnected"
			}
			continue
		}
		synced, _ := time.Parse(time.RFC3339Nano, last)
		switch {
		case status == "disconnected":
			provider = "disconnected"
		case status != "synced" || synced.Before(cutoff) || date < windowStart || date >= windowEnd:
			provider = "stale"
		case provider == "":
			provider = "fresh"
		}
	}
	if err := rows.Err(); err != nil {
		return "", false, err
	}
	if provider != "" {
		return provider, true, nil
	}
	return fixture, true, nil
}
