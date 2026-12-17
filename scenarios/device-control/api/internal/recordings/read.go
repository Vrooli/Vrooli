// Package recordings owns reads of the redacted Studio action timeline.
// A recording identifies past input. It grants no authority over a target.
package recordings

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type Database interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type Snapshot struct {
	ID          string     `json:"id"`
	SurfaceID   string     `json:"surface_id"`
	DeviceID    string     `json:"device_id,omitempty"`
	Kind        string     `json:"kind"`
	State       string     `json:"state"`
	StartedAt   time.Time  `json:"started_at"`
	StoppedAt   *time.Time `json:"stopped_at,omitempty"`
	Interrupted bool       `json:"interrupted,omitempty"`
	Events      []Event    `json:"events"`
}

// The payload intentionally has no raw text, arbitrary command, transport
// endpoint, unfiltered property value, or lease field.
type Event struct {
	strategy.ControllerState
	Seq       int        `json:"seq,omitempty"`
	At        *time.Time `json:"at,omitempty"`
	Action    string     `json:"action"`
	Redacted  bool       `json:"redacted,omitempty"`
	URL       string     `json:"url,omitempty"`
	Key       string     `json:"key,omitempty"`
	Media     string     `json:"media,omitempty"`
	Selector  string     `json:"selector,omitempty"`
	FramePath []string   `json:"frame_path,omitempty"`
	// Document is a local sequence number, never a driver ID or a URL.
	Document       int      `json:"document,omitempty"`
	ClickCount     int      `json:"click_count,omitempty"`
	TargetSelector string   `json:"target_selector,omitempty"`
	TargetOffsetX  *int     `json:"target_offset_x,omitempty"`
	TargetOffsetY  *int     `json:"target_offset_y,omitempty"`
	X              *int     `json:"x,omitempty"`
	Y              *int     `json:"y,omitempty"`
	X2             *int     `json:"x2,omitempty"`
	Y2             *int     `json:"y2,omitempty"`
	Width          int      `json:"width,omitempty"`
	Height         int      `json:"height,omitempty"`
	DurationMS     int      `json:"duration_ms,omitempty"`
	DeltaX         *float64 `json:"delta_x,omitempty"`
	DeltaY         *float64 `json:"delta_y,omitempty"`
}

// An abandoned recording closes at its final durable event. This remains
// stable across restarts and subsequent recordings, regardless of read time.
const LastAction = "coalesce((SELECT max(at_ms) FROM surface_actions WHERE recording_id=surface_recordings.id), started_ms)"
const columns = "id, surface_id, kind, started_ms, expires_ms, stopped_ms, interrupted, CASE WHEN stopped_ms IS NULL THEN " + LastAction + " ELSE stopped_ms END"

func scan(row interface{ Scan(...any) error }, current string) (Snapshot, error) {
	var rec Snapshot
	var start, expires, last int64
	var stop sql.NullInt64
	if err := row.Scan(&rec.ID, &rec.SurfaceID, &rec.Kind, &start, &expires, &stop, &rec.Interrupted, &last); err != nil {
		return Snapshot{}, err
	}
	rec.State = "recording"
	rec.StartedAt = time.UnixMilli(start).UTC()
	if rec.Kind != "browser" {
		rec.DeviceID = rec.SurfaceID
	}
	if !stop.Valid {
		if current != rec.ID || time.Now().UnixMilli() >= expires {
			stop = sql.NullInt64{Int64: last, Valid: true}
			rec.Interrupted = true
		}
	}
	if stop.Valid {
		rec.State = "stopped"
		stamp := time.UnixMilli(stop.Int64).UTC()
		rec.StoppedAt = &stamp
	}
	return rec, nil
}

// ReadStopped only returns the exact owner's durably closed timeline.
// An unknown identifier, another owner and an ongoing turn are indistinguishable.
func ReadStopped(ctx context.Context, db Database, owner, id string) (Snapshot, error) {
	if owner == "" || id == "" {
		return Snapshot{}, sql.ErrNoRows
	}
	row := db.QueryRowContext(ctx, "SELECT "+columns+` FROM surface_recordings WHERE owner_key=? AND id=? AND stopped_ms IS NOT NULL`, owner, id)
	return read(ctx, db, row, "")
}

// Read includes a current human turn. An abandoned cursor is shown as
// interrupted without treating an open database row as importable.
func Read(ctx context.Context, db Database, owner, surface, id, current string) (Snapshot, error) {
	row := db.QueryRowContext(ctx, "SELECT "+columns+` FROM surface_recordings WHERE owner_key=? AND surface_id=? AND (id=? OR ?='') ORDER BY started_ms DESC,rowid DESC LIMIT 1`, owner, surface, id, id)
	return read(ctx, db, row, current)
}

func read(ctx context.Context, db Database, row *sql.Row, current string) (Snapshot, error) {
	rec, err := scan(row, current)
	if err != nil {
		return Snapshot{}, err
	}
	rows, err := db.QueryContext(ctx, `SELECT sequence,at_ms,payload FROM surface_actions WHERE recording_id=? ORDER BY sequence`, rec.ID)
	if err != nil {
		return Snapshot{}, err
	}
	defer rows.Close()
	rec.Events = []Event{}
	for rows.Next() {
		var item Event
		var stamp int64
		var payload string
		if err := rows.Scan(&item.Seq, &stamp, &payload); err != nil {
			return Snapshot{}, err
		}
		if err := json.Unmarshal([]byte(payload), &item); err != nil {
			return Snapshot{}, err
		}
		at := time.UnixMilli(stamp).UTC()
		item.At = &at
		rec.Events = append(rec.Events, item)
	}
	return rec, rows.Err()
}

func List(ctx context.Context, db Database, owner, surface, current string) ([]Snapshot, error) {
	rows, err := db.QueryContext(ctx, "SELECT "+columns+` FROM surface_recordings WHERE owner_key=? AND surface_id=? ORDER BY started_ms DESC,rowid DESC LIMIT 100`, owner, surface)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Snapshot{}
	for rows.Next() {
		item, err := scan(rows, current)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
