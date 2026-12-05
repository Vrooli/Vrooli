package calendar

import (
	"context"
	"time"

	"github.com/vrooli/api-core/database"
)

// FixedStart represents a timed busy event without its title, provider
// details, or private reason. ID is internal to the workspace.
type FixedStart struct {
	ID string
	At time.Time
}

// FixedStarts reads active native events and fresh, timed provider occurrences.
// Exact provider instants are used instead of capacity slices, so a long or
// clock-change event does not generate an extra start notice.
func FixedStarts(ctx context.Context, db database.SQLExecutor, owner string, now, through time.Time) ([]FixedStart, error) {
	from := now.Add(-time.Minute)
	rows, err := db.QueryContext(ctx, `
		WITH starts(id, at) AS (
			SELECT 'native/'||e.id,e.start_at
			FROM calendar_events e JOIN calendar_event_owners o ON o.event_id=e.id
			WHERE o.owner_subject=? AND e.all_day=0 AND e.availability='busy'
			  AND e.range_start BETWEEN ? AND ?
			  AND NOT EXISTS (SELECT 1 FROM calendar_event_cancellations c WHERE c.event_id=e.id)
			UNION ALL
			SELECT 'provider/'||e.connection_id||'/'||e.calendar_id||'/'||e.occurrence_key,json_extract(e.payload,'$.StartAt')
			FROM provider_calendar_events e JOIN provider_connections c ON c.id=e.connection_id
			WHERE c.source_kind='provider' AND c.status='synced' AND julianday(c.last_sync_at)>=julianday(?)
			  AND COALESCE(json_extract(e.payload,'$.Status'),'')<>'cancelled' AND json_extract(e.payload,'$.Busy')=1
		)
		SELECT id,at FROM starts
		WHERE julianday(at) BETWEEN julianday(?) AND julianday(?)
		ORDER BY julianday(at),id`, owner, from.UTC().AddDate(0, 0, -1).Format(time.DateOnly),
		through.UTC().AddDate(0, 0, 1).Format(time.DateOnly), now.Add(-providerFreshnessWindow).UTC().Format(time.RFC3339Nano),
		from.UTC().Format(time.RFC3339Nano), through.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var starts []FixedStart
	for rows.Next() {
		var event FixedStart
		var at string
		if err := rows.Scan(&event.ID, &at); err != nil {
			return nil, err
		}
		event.At, err = time.Parse(time.RFC3339Nano, at)
		if err != nil {
			return nil, err
		}
		event.At = event.At.UTC()
		starts = append(starts, event)
	}
	return starts, rows.Err()
}
