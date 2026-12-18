package integrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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
	if batch.cursor == "" {
		return Connection{}, errors.New("provider returned no final sync token")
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
	if batch.full {
		// Each configured connection selects one calendar. A reset or selection
		// change replaces only this connection, including obsolete query scopes.
		for _, statement := range []string{
			"DELETE FROM imported_events WHERE connection_id=?",
			"DELETE FROM provider_calendar_events WHERE connection_id=?",
			"DELETE FROM provider_calendar_sync WHERE connection_id=?",
		} {
			if _, err := tx.ExecContext(ctx, statement, in.ID); err != nil {
				return Connection{}, err
			}
		}
	}
	now := r.clock.Now().UTC().Format(time.RFC3339Nano)
	for _, event := range batch.events {
		if err := replaceProviderEvent(ctx, tx, in.ID, batch, event, now); err != nil {
			return Connection{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO provider_calendar_sync (connection_id,calendar_id,query_scope,sync_token,window_start,window_end) VALUES (?,?,?,?,?,?)
		ON CONFLICT(connection_id,calendar_id,query_scope) DO UPDATE SET sync_token=excluded.sync_token`, in.ID, batch.calendarID, batch.scope, batch.cursor, batch.window.Start.Format(time.DateOnly), batch.window.End.Format(time.DateOnly)); err != nil {
		return Connection{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE provider_connections SET calendar_count=1, last_sync_at=?,
		imported_event_count=(SELECT COUNT(*) FROM provider_calendar_events WHERE connection_id=? AND json_extract(payload,'$.Status')<>'cancelled'),
		busy_minutes=(SELECT COALESCE(SUM(duration_minutes),0) FROM imported_events WHERE connection_id=? AND busy=1) WHERE id=?`, now, in.ID, in.ID, in.ID); err != nil {
		return Connection{}, err
	}
	return commitProviderConnection(ctx, tx, in.ID, batch.full || len(batch.events) > 0 || !lease.previousFresh)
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

func replaceProviderEvent(ctx context.Context, tx *sql.Tx, connectionID string, batch refreshBatch, event ImportedEvent, now string) error {
	key := uuid.NewSHA1(uuid.NameSpaceURL, []byte(event.RemoteID)).String()
	if event.SeriesID != "" && event.OriginalStart != "" {
		key = uuid.NewSHA1(uuid.NameSpaceURL, []byte(event.SeriesID+"\x00"+event.OriginalStart)).String()
	}
	var previousKey string
	err := tx.QueryRowContext(ctx, `SELECT occurrence_key FROM provider_calendar_events WHERE connection_id=? AND calendar_id=? AND remote_id=?`, connectionID, batch.calendarID, event.RemoteID).Scan(&previousKey)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if previousKey != "" && previousKey != key {
		// A sparse tombstone may contain only the provider's event ID.
		if event.Status == "cancelled" && event.OriginalStart == "" {
			key = previousKey
		} else if err := deleteProviderEvent(ctx, tx, connectionID, batch.calendarID, previousKey); err != nil {
			return err
		}
	}
	prefix := providerProjectionPrefix(connectionID, batch.calendarID, key)
	if _, err := tx.ExecContext(ctx, `DELETE FROM imported_events WHERE connection_id=? AND id GLOB ?`, connectionID, prefix+"*"); err != nil {
		return err
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO provider_calendar_events (connection_id,calendar_id,occurrence_key,remote_id,payload) VALUES (?,?,?,?,?)
		ON CONFLICT(connection_id,calendar_id,occurrence_key) DO UPDATE SET remote_id=excluded.remote_id, payload=excluded.payload`, connectionID, batch.calendarID, key, event.RemoteID, string(payload)); err != nil {
		return err
	}
	if event.Status == "cancelled" {
		return nil
	}
	for i, slice := range eventDays(event, batch.location, batch.window) {
		id := fmt.Sprintf("%s%s/%d", prefix, slice.date, i)
		if _, err := tx.ExecContext(ctx, `INSERT INTO imported_events (id,connection_id,remote_event_id,local_date,start_minutes,duration_minutes,title,busy,status,updated_at)
			VALUES (?,?,?,?,?,?,?,?,'active',?)`, id, connectionID, id, slice.date, slice.start, slice.duration, event.Title, event.Busy, now); err != nil {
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
