package calendar

import (
	"context"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
)

// FixedStart is a timed busy event: its start, end and title for the owner's
// own reminders (decision D1), without provider details or private notes.
// ID is internal to the workspace.
type FixedStart struct {
	ID, Title string
	At, End   time.Time
}

// FixedStarts reads active native events and fresh, timed provider occurrences
// from calendars that need the owner ("Just so I know" calendars never count).
// Exact provider instants are used instead of capacity slices, so a long or
// clock-change event does not generate an extra start notice.
func FixedStarts(ctx context.Context, db database.SQLExecutor, owner string, now, through time.Time) ([]FixedStart, error) {
	kinds, err := loadSourceKinds(ctx, db)
	if err != nil {
		return nil, err
	}
	from := now.Add(-time.Minute)
	rows, err := db.QueryContext(ctx, `
		WITH starts(id, source, at, end_at, title) AS (
			SELECT 'native/'||e.id,'',e.start_at,e.end_at,e.title
			FROM calendar_events e JOIN calendar_event_owners o ON o.event_id=e.id
			WHERE o.owner_subject=? AND e.all_day=0 AND e.availability='busy'
			  AND e.range_start BETWEEN ? AND ?
			  AND NOT EXISTS (SELECT 1 FROM calendar_event_cancellations c WHERE c.event_id=e.id)
			UNION ALL
			SELECT 'provider/'||e.connection_id||'/'||e.calendar_id||'/'||e.occurrence_key,e.connection_id||char(31)||e.calendar_id,
				json_extract(e.payload,'$.StartAt'),
				json_extract(e.payload,'$.EndAt'),COALESCE(json_extract(e.payload,'$.Title'),'')
			FROM provider_calendar_events e JOIN provider_connections c ON c.id=e.connection_id
			WHERE c.source_kind='provider' AND c.status='synced' AND julianday(c.last_sync_at)>=julianday(?)
			  AND COALESCE(json_extract(e.payload,'$.Status'),'')<>'cancelled' AND json_extract(e.payload,'$.Busy')=1
		)
		SELECT id,source,at,COALESCE(end_at,at),title FROM starts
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
		var source, at, end string
		if err := rows.Scan(&event.ID, &source, &at, &end, &event.Title); err != nil {
			return nil, err
		}
		if connection, calendar, ok := strings.Cut(source, "\x1f"); ok && !kinds.counts(ConnectedCalendarSourceID(connection, calendar)) {
			continue
		}
		if event.At, err = time.Parse(time.RFC3339Nano, at); err != nil {
			return nil, err
		}
		if event.End, err = time.Parse(time.RFC3339Nano, end); err != nil {
			return nil, err
		}
		event.At, event.End = event.At.UTC(), event.End.UTC()
		starts = append(starts, event)
	}
	return starts, rows.Err()
}
