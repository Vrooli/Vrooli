package focus

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

type RepositoryOptions struct{ IDGenerator func() string }

type sqliteRepository struct {
	db          database.SQLExecutor
	clock       schedule.Clock
	idGenerator func() string
}

func NewSQLiteRepository(db database.SQLExecutor, clock schedule.Clock) Repository {
	return NewSQLiteRepositoryWithOptions(db, clock, RepositoryOptions{})
}

func NewSQLiteRepositoryWithOptions(db database.SQLExecutor, clock schedule.Clock, options RepositoryOptions) Repository {
	if options.IDGenerator == nil {
		options.IDGenerator = uuid.NewString
	}
	return &sqliteRepository{db: db, clock: clock, idGenerator: options.IDGenerator}
}

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func unixPtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Unix()
}

func (r *sqliteRepository) SaveNote(ctx context.Context, note SessionNote) (SessionNote, error) {
	_, err := r.db.ExecContext(ctx, `INSERT INTO focus_session_notes(session_id,local_date,note,updated_at) VALUES (?,?,?,?) ON CONFLICT(session_id) DO UPDATE SET local_date=excluded.local_date,note=excluded.note,updated_at=excluded.updated_at`, note.SessionID, note.LocalDate, note.Note, unix(note.UpdatedAt))
	if err != nil {
		return SessionNote{}, fmt.Errorf("save focus session note: %w", err)
	}
	return note, nil
}

func (r *sqliteRepository) ListNotes(ctx context.Context, localDate string) ([]SessionNote, error) {
	query := `SELECT session_id,local_date,note,updated_at FROM focus_session_notes`
	args := []any{}
	if localDate != "" {
		query += ` WHERE local_date=?`
		args = append(args, localDate)
	}
	query += ` ORDER BY updated_at DESC,session_id`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list focus session notes: %w", err)
	}
	defer rows.Close()
	out := []SessionNote{}
	for rows.Next() {
		var note SessionNote
		var updated int64
		if err := rows.Scan(&note.SessionID, &note.LocalDate, &note.Note, &updated); err != nil {
			return nil, err
		}
		note.UpdatedAt = time.Unix(updated, 0).UTC()
		out = append(out, note)
	}
	return out, rows.Err()
}

func (r *sqliteRepository) RecordPauseEvent(ctx context.Context, event PauseEvent) (PauseEvent, error) {
	if event.ID == "" {
		event.ID = r.idGenerator()
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO focus_pause_events(id,session_id,local_date,reason,recorded_at) VALUES (?,?,?,?,?)`, event.ID, event.SessionID, event.LocalDate, event.Reason, unix(event.RecordedAt))
	if err != nil {
		return PauseEvent{}, fmt.Errorf("record focus pause event: %w", err)
	}
	return event, nil
}

func (r *sqliteRepository) ListPauseEvents(ctx context.Context, localDate string) ([]PauseEvent, error) {
	query := `SELECT id,session_id,local_date,reason,recorded_at FROM focus_pause_events`
	args := []any{}
	if localDate != "" {
		query += ` WHERE local_date=?`
		args = append(args, localDate)
	}
	query += ` ORDER BY recorded_at DESC,id`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list focus pause events: %w", err)
	}
	defer rows.Close()
	out := []PauseEvent{}
	for rows.Next() {
		var event PauseEvent
		var recorded int64
		if err := rows.Scan(&event.ID, &event.SessionID, &event.LocalDate, &event.Reason, &recorded); err != nil {
			return nil, err
		}
		event.RecordedAt = time.Unix(recorded, 0).UTC()
		out = append(out, event)
	}
	return out, rows.Err()
}

func (r *sqliteRepository) ListActuals(ctx context.Context, localDate string) ([]Actual, error) {
	query := actualSelect
	args := []any{}
	if localDate != "" {
		query += ` WHERE m.local_date = ?`
		args = append(args, localDate)
	}
	query += ` ORDER BY m.local_date DESC,m.created_at DESC,m.id DESC`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list manual actuals: %w", err)
	}
	defer rows.Close()
	var actuals []Actual
	for rows.Next() {
		actual, err := scanActual(rows)
		if err != nil {
			return nil, err
		}
		actuals = append(actuals, actual)
	}
	return actuals, rows.Err()
}

func (r *sqliteRepository) ListCorrections(ctx context.Context, actualID, localDate string, limit int) ([]Correction, error) {
	query := `SELECT c.id,c.actual_id,c.previous_minutes,c.new_minutes,c.previous_certainty,c.new_certainty,c.reason,c.created_at FROM actual_corrections c JOIN manual_actuals a ON a.id=c.actual_id`
	args := []any{}
	conditions := []string{}
	if actualID != "" {
		conditions = append(conditions, "c.actual_id = ?")
		args = append(args, actualID)
	}
	if localDate != "" {
		conditions = append(conditions, "a.local_date = ?")
		args = append(args, localDate)
	}
	if len(conditions) > 0 {
		query += " WHERE " + stringsJoin(conditions, " AND ")
	}
	query += ` ORDER BY c.created_at DESC,c.id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list actual corrections: %w", err)
	}
	defer rows.Close()
	corrections := []Correction{}
	for rows.Next() {
		var correction Correction
		var created int64
		if err := rows.Scan(&correction.ID, &correction.ActualID, &correction.PreviousMinutes, &correction.NewMinutes, &correction.PreviousCertainty, &correction.NewCertainty, &correction.Reason, &created); err != nil {
			return nil, err
		}
		correction.CreatedAt = time.Unix(created, 0).UTC()
		corrections = append(corrections, correction)
	}
	return corrections, rows.Err()
}

func stringsJoin(values []string, separator string) string {
	result := ""
	for i, value := range values {
		if i > 0 {
			result += separator
		}
		result += value
	}
	return result
}
