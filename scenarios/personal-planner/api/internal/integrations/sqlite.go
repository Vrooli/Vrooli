package integrations

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

type SQLiteRepository struct {
	db    *database.RoutedDB
	clock schedule.Clock
}

func NewSQLiteRepository(db *database.RoutedDB, clock schedule.Clock) *SQLiteRepository {
	return &SQLiteRepository{db: db, clock: clock}
}

func (r *SQLiteRepository) List(ctx context.Context) ([]Connection, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,provider,display_name,source_kind,status,health_message,read_only,calendar_count,imported_event_count,busy_minutes,revision,last_sync_at FROM provider_connections ORDER BY display_name,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Connection
	for rows.Next() {
		item, err := scanConnection(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *SQLiteRepository) CreateFixture(ctx context.Context, name string) (Connection, error) {
	id := "fixture-" + uuid.NewString()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Connection{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO provider_connections (id,provider,display_name,source_kind,status,health_message,read_only,revision) VALUES (?,?,?,?,?,?,?,?)`, id, "fixture", name, "fixture", "connected", "Synthetic read-only adapter; no provider account is connected.", 1, 1); err != nil {
		return Connection{}, err
	}
	// A fixture connection holds one synthetic calendar the owner can classify.
	if _, err := tx.ExecContext(ctx, `INSERT INTO provider_calendars (connection_id,calendar_id,summary,access_role,primary_calendar) VALUES (?,?,?,?,1)`, id, fixtureCalendarID, name, "owner"); err != nil {
		return Connection{}, err
	}
	item, err := getConnection(ctx, tx, id)
	if err != nil {
		return Connection{}, err
	}
	return item, tx.Commit()
}

const fixtureCalendarID = "sample"

func (r *SQLiteRepository) SyncFixture(ctx context.Context, in SyncInput) (Connection, error) {
	now := r.clock.Now().UTC()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Connection{}, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE provider_connections SET status='synced', health_message='Synthetic calendar refreshed.', calendar_count=1, imported_event_count=3, busy_minutes=120, revision=revision+1, last_sync_at=? WHERE id=? AND revision=? AND source_kind='fixture' AND status<>'disconnected'`, now.Format(time.RFC3339Nano), in.ID, in.ExpectedRevision)
	if err != nil {
		return Connection{}, err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		_ = tx.Rollback()
		return Connection{}, r.conflictOrNotFound(ctx, in.ID)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM imported_events WHERE connection_id=?`, in.ID); err != nil {
		return Connection{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO provider_calendars (connection_id,calendar_id,summary,access_role,primary_calendar)
		SELECT id,?,display_name,'owner',1 FROM provider_connections WHERE id=?`, fixtureCalendarID, in.ID); err != nil {
		return Connection{}, err
	}
	day := now.Format("2006-01-02")
	for i, event := range []struct {
		date            string
		start, duration int
		title           string
	}{{day, 600, 60, "Sample team sync"}, {day, 720, 30, "Sample appointment"}, {now.AddDate(0, 0, 1).Format("2006-01-02"), 900, 30, "Sample planning block"}} {
		eventID := fmt.Sprintf("%s-event-%d", in.ID, i+1)
		if _, err := tx.ExecContext(ctx, `INSERT INTO imported_events (id,connection_id,remote_event_id,local_date,start_minutes,duration_minutes,title,busy,status,updated_at,calendar_id,occurrence_key) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, eventID, in.ID, fmt.Sprintf("sample-%d", i+1), event.date, event.start, event.duration, event.title, 1, "active", now.Format(time.RFC3339Nano), fixtureCalendarID, eventID); err != nil {
			return Connection{}, err
		}
	}
	return commitConnection(ctx, tx, in.ID)
}

func (r *SQLiteRepository) Disconnect(ctx context.Context, in SyncInput, configuredProvider bool) (Connection, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Connection{}, err
	}
	defer tx.Rollback()
	if configuredProvider {
		// The configured row can be listed before its first refresh persists it.
		if err := ensureProviderConnection(ctx, tx); err != nil {
			return Connection{}, err
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE provider_connections SET status='disconnected', health_message='Disconnected. Last-known busy time is excluded from capacity.', revision=revision+1 WHERE id=? AND revision=? AND status<>'disconnected'`, in.ID, in.ExpectedRevision)
	if err != nil {
		return Connection{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return Connection{}, err
	}
	if n == 0 {
		if configuredProvider {
			return Connection{}, ErrConflict{in.ID}
		}
		_ = tx.Rollback()
		return Connection{}, r.conflictOrNotFound(ctx, in.ID)
	}
	if in.ID == googleConnectionID {
		// An in-flight response cannot publish, and a later reconnect can claim immediately.
		if _, err := tx.ExecContext(ctx, `UPDATE provider_refresh_clock SET lease_until=0,lease_token='' WHERE id=?`, in.ID); err != nil {
			return Connection{}, err
		}
	}
	return commitConnection(ctx, tx, in.ID)
}

func getConnection(ctx context.Context, db database.SQLExecutor, id string) (Connection, error) {
	row := db.QueryRowContext(ctx, `SELECT id,provider,display_name,source_kind,status,health_message,read_only,calendar_count,imported_event_count,busy_minutes,revision,last_sync_at FROM provider_connections WHERE id=?`, id)
	item, err := scanConnection(row)
	if err == sql.ErrNoRows {
		return Connection{}, ErrNotFound{id}
	}
	return item, err
}

func (r *SQLiteRepository) get(ctx context.Context, id string) (Connection, error) {
	return getConnection(ctx, r.db, id)
}

func commitConnection(ctx context.Context, tx *sql.Tx, id string) (Connection, error) {
	// Provider facts and freshness participate in the same proposal revision as
	// native allocations, so an apply cannot race an accepted sync batch.
	if _, err := tx.ExecContext(ctx, `UPDATE calendar_schedule_state SET revision=revision+1 WHERE id='default'`); err != nil {
		return Connection{}, err
	}
	item, err := getConnection(ctx, tx, id)
	if err != nil {
		return Connection{}, err
	}
	return item, tx.Commit()
}

func (r *SQLiteRepository) conflictOrNotFound(ctx context.Context, id string) error {
	if _, err := r.get(ctx, id); err != nil {
		return err
	}
	return ErrConflict{id}
}

type scanner interface{ Scan(...any) error }

func scanConnection(row scanner) (Connection, error) {
	var c Connection
	var readOnly int
	var last string
	if err := row.Scan(&c.ID, &c.Provider, &c.DisplayName, &c.SourceKind, &c.Status, &c.HealthMessage, &readOnly, &c.CalendarCount, &c.ImportedEventCount, &c.BusyMinutes, &c.Revision, &last); err != nil {
		return Connection{}, err
	}
	c.ReadOnly = readOnly == 1
	if strings.TrimSpace(last) != "" {
		parsed, err := time.Parse(time.RFC3339Nano, last)
		if err != nil {
			return Connection{}, err
		}
		c.LastSyncAt = parsed
	}
	return c, nil
}

//go:embed schema.sql
var schema string

func Schema() string { return schema }
