package integrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"personal-planner/internal/temporal"
)

func (r *SQLiteRepository) calendarCursor(ctx context.Context, connectionID, calendarID, scope string) (string, error) {
	var cursor string
	err := r.db.QueryRowContext(ctx, `SELECT sync_token FROM provider_calendar_sync WHERE connection_id=? AND calendar_id=? AND query_scope=?`, connectionID, calendarID, scope).Scan(&cursor)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return cursor, err
}

func ensureProviderConnection(ctx context.Context, tx *sql.Tx) error {
	configured := configuredGoogleConnection()
	_, err := tx.ExecContext(ctx, `INSERT INTO provider_connections (id,provider,display_name,source_kind,status,health_message) VALUES (?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`, configured.ID, configured.Provider, configured.DisplayName, configured.SourceKind, configured.Status, configured.HealthMessage)
	return err
}

func prepareProviderUpdate(ctx context.Context, tx *sql.Tx, in SyncInput, status, message string) error {
	if err := ensureProviderConnection(ctx, tx); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE provider_connections SET status=?, health_message=?, revision=revision+1 WHERE id=? AND source_kind='provider' AND revision=?`, status, message, in.ID, in.ExpectedRevision)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return ErrConflict{in.ID}
	}
	return err
}

func (r *SQLiteRepository) recordProviderFailure(ctx context.Context, in SyncInput, lease refreshLease, status, message string) (Connection, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Connection{}, err
	}
	defer tx.Rollback()
	if err := r.finishProviderRefresh(ctx, tx, lease, false); err != nil {
		return Connection{}, err
	}
	if err := prepareProviderUpdate(ctx, tx, in, status, message); err != nil {
		return Connection{}, err
	}
	return commitProviderConnection(ctx, tx, in.ID, lease.previousStatus != status)
}

func (r *SQLiteRepository) commitProviderSync(ctx context.Context, in SyncInput, lease refreshLease, batch refreshBatch) (Connection, error) {
	for _, calendar := range batch.calendars {
		if calendar.cursor == "" {
			return Connection{}, errors.New("provider returned no final sync token")
		}
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Connection{}, err
	}
	defer tx.Rollback()
	if err := r.finishProviderRefresh(ctx, tx, lease, true); err != nil {
		return Connection{}, err
	}
	if err := prepareProviderUpdate(ctx, tx, in, "synced", "Google Calendar was refreshed."); err != nil {
		return Connection{}, err
	}
	synced := make([]any, 0, len(batch.calendars))
	for _, calendar := range batch.calendars {
		synced = append(synced, calendar.calendar.ID)
	}
	// Calendars no longer synced (or rows from before per-calendar
	// projection) leave the connection entirely.
	notSynced := "connection_id=? AND calendar_id NOT IN (" + strings.TrimSuffix(strings.Repeat("?,", len(synced)), ",") + ")"
	for _, table := range []string{"imported_events", "provider_calendar_events", "provider_calendar_sync", "provider_calendars"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE "+notSynced, append([]any{in.ID}, synced...)...); err != nil {
			return Connection{}, err
		}
	}
	now := r.clock.Now().UTC().Format(time.RFC3339Nano)
	changed := false
	for _, calendar := range batch.calendars {
		if err := commitCalendarBatch(ctx, tx, in.ID, batch, calendar, now); err != nil {
			return Connection{}, err
		}
		changed = changed || calendar.full || len(calendar.events) > 0
	}
	if _, err := tx.ExecContext(ctx, `UPDATE provider_connections SET calendar_count=?, last_sync_at=?,
		imported_event_count=(SELECT COUNT(*) FROM provider_calendar_events WHERE connection_id=? AND json_extract(payload,'$.Status')<>'cancelled'),
		busy_minutes=(SELECT COALESCE(SUM(duration_minutes),0) FROM imported_events WHERE connection_id=? AND busy=1) WHERE id=?`, len(batch.calendars), now, in.ID, in.ID, in.ID); err != nil {
		return Connection{}, err
	}
	return commitProviderConnection(ctx, tx, in.ID, changed || !lease.previousFresh)
}

func commitCalendarBatch(ctx context.Context, tx *sql.Tx, connectionID string, batch refreshBatch, calendar calendarBatch, now string) error {
	id := calendar.calendar.ID
	if calendar.full {
		// A reset or zone change replaces only this calendar, including
		// obsolete query scopes.
		for _, table := range []string{"imported_events", "provider_calendar_events", "provider_calendar_sync"} {
			if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE connection_id=? AND calendar_id=?", connectionID, id); err != nil {
				return err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO provider_calendars(connection_id,calendar_id,summary,access_role,primary_calendar) VALUES(?,?,?,?,?)
		ON CONFLICT(connection_id,calendar_id) DO UPDATE SET summary=excluded.summary,access_role=excluded.access_role,primary_calendar=excluded.primary_calendar`,
		connectionID, id, calendarSummary(calendar.calendar), calendar.calendar.AccessRole, calendar.calendar.Primary); err != nil {
		return err
	}
	for _, event := range calendar.events {
		if err := replaceProviderEvent(ctx, tx, connectionID, id, batch, event, now); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO provider_calendar_sync (connection_id,calendar_id,query_scope,sync_token,window_start,window_end) VALUES (?,?,?,?,?,?)
		ON CONFLICT(connection_id,calendar_id,query_scope) DO UPDATE SET sync_token=excluded.sync_token`, connectionID, id, batch.scope, calendar.cursor, batch.window.Start.Format(time.DateOnly), batch.window.End.Format(time.DateOnly))
	return err
}

func calendarSummary(calendar ProviderCalendar) string {
	if summary := strings.TrimSpace(calendar.Summary); summary != "" {
		return summary
	}
	return calendar.ID
}

func commitProviderConnection(ctx context.Context, tx *sql.Tx, id string, capacityChanged bool) (Connection, error) {
	if capacityChanged {
		return commitConnection(ctx, tx, id)
	}
	item, err := getConnection(ctx, tx, id)
	if err != nil {
		return Connection{}, err
	}
	return item, tx.Commit()
}

func replaceProviderEvent(ctx context.Context, tx *sql.Tx, connectionID, calendarID string, batch refreshBatch, event ImportedEvent, now string) error {
	key := uuid.NewSHA1(uuid.NameSpaceURL, []byte(event.RemoteID)).String()
	if event.SeriesID != "" && event.OriginalStart != "" {
		key = uuid.NewSHA1(uuid.NameSpaceURL, []byte(event.SeriesID+"\x00"+event.OriginalStart)).String()
	}
	var previousKey string
	err := tx.QueryRowContext(ctx, `SELECT occurrence_key FROM provider_calendar_events WHERE connection_id=? AND calendar_id=? AND remote_id=?`, connectionID, calendarID, event.RemoteID).Scan(&previousKey)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if previousKey != "" && previousKey != key {
		// A sparse tombstone may contain only the provider's event ID.
		if event.Status == "cancelled" && event.OriginalStart == "" {
			key = previousKey
		} else if err := deleteProviderEvent(ctx, tx, connectionID, calendarID, previousKey); err != nil {
			return err
		}
	}
	prefix := providerProjectionPrefix(connectionID, calendarID, key)
	if _, err := tx.ExecContext(ctx, `DELETE FROM imported_events WHERE connection_id=? AND id GLOB ?`, connectionID, prefix+"*"); err != nil {
		return err
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO provider_calendar_events (connection_id,calendar_id,occurrence_key,remote_id,payload) VALUES (?,?,?,?,?)
		ON CONFLICT(connection_id,calendar_id,occurrence_key) DO UPDATE SET remote_id=excluded.remote_id, payload=excluded.payload`, connectionID, calendarID, key, event.RemoteID, string(payload)); err != nil {
		return err
	}
	if event.Status == "cancelled" {
		return nil
	}
	for i, slice := range eventDays(event, batch.location, batch.window) {
		id := fmt.Sprintf("%s%s/%d", prefix, slice.date, i)
		if _, err := tx.ExecContext(ctx, `INSERT INTO imported_events (id,connection_id,remote_event_id,local_date,start_minutes,duration_minutes,title,busy,status,updated_at,calendar_id,occurrence_key,all_day,location,link)
			VALUES (?,?,?,?,?,?,?,?,'active',?,?,?,?,?,?)`, id, connectionID, id, slice.date, slice.start, slice.duration, event.Title, event.Busy, now,
			calendarID, prefix, event.StartAt.IsZero(), event.Location, event.Link); err != nil {
			return err
		}
	}
	return nil
}

func deleteProviderEvent(ctx context.Context, tx *sql.Tx, connectionID, calendarID, key string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM imported_events WHERE connection_id=? AND id GLOB ?`, connectionID, providerProjectionPrefix(connectionID, calendarID, key)+"*"); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM provider_calendar_events WHERE connection_id=? AND calendar_id=? AND occurrence_key=?`, connectionID, calendarID, key)
	return err
}

func providerProjectionPrefix(connectionID, calendarID, key string) string {
	return fmt.Sprintf("%s-%s-", connectionID, uuid.NewSHA1(uuid.NameSpaceURL, []byte(calendarID+"\x00"+key)))
}

type daySlice struct {
	date            string
	start, duration int
}

// Planner's capacity grid is in civil minutes. All-day events keep their
// dates, and timed events split at each workspace midnight.
func eventDays(event ImportedEvent, loc *time.Location, window CalendarWindow) []daySlice {
	var out []daySlice
	if event.StartAt.IsZero() {
		first, _ := time.Parse(time.DateOnly, event.LocalDate)
		end, _ := time.Parse(time.DateOnly, event.EndDate)
		windowStart, _ := time.Parse(time.DateOnly, window.Start.Format(time.DateOnly))
		windowEnd, _ := time.Parse(time.DateOnly, window.End.Format(time.DateOnly))
		if first.Before(windowStart) {
			first = windowStart
		}
		if end.After(windowEnd) {
			end = windowEnd
		}
		for day := first; day.Before(end); day = day.AddDate(0, 0, 1) {
			out = append(out, daySlice{day.Format(time.DateOnly), 0, 1440})
		}
		return out
	}
	cursor, end := event.StartAt.In(loc), event.EndAt.In(loc)
	if cursor.Before(window.Start) {
		cursor = window.Start.In(loc)
	}
	if end.After(window.End) {
		end = window.End.In(loc)
	}
	for _, span := range temporal.WallSpans(cursor, end, loc) {
		out = append(out, daySlice{span.Date, span.StartMinute, span.EndMinute - span.StartMinute})
	}
	return out
}
