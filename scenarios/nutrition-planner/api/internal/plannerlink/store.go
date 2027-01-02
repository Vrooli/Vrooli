package plannerlink

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"time"

	"nutrition-planner/internal/timing"
)

//go:embed schema.sql
var schemaSQL string

// Schema returns the planner request tables.
func Schema() string { return schemaSQL }

// SQLExecutor is the subset of the scenario database the store needs.
type SQLExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Block is one stored request and the planner's latest answer.
type Block struct {
	ExternalID        string
	Date              string
	SlotName          string
	Kind              string
	RecipeName        string
	Minutes           int
	Window            timing.Window
	SourceRevision    string
	Wanted            bool
	DeliveredRevision string
	State             State
	Placement         *Placement
	PlannerReminds    bool
	PlannerRevision   int64
}

// Connection is the last outcome of talking to the planner.
type Connection struct {
	ListRevision  int64
	LastSyncedAt  time.Time
	LastAttemptAt time.Time
	LastError     string
}

// ConnectionState summarizes a Connection for people.
func (c Connection) State() string {
	switch {
	case c.LastAttemptAt.IsZero():
		return "never_synced"
	case c.LastSyncedAt.Before(c.LastAttemptAt):
		// The last attempt did not get through. A pass that got through
		// with a refused request still counts as connected; its error
		// stays in LastError.
		return "unreachable"
	default:
		return "connected"
	}
}

// Store keeps the requests the app made and the planner's answers.
type Store struct{ db SQLExecutor }

func NewStore(db SQLExecutor) Store { return Store{db: db} }

type storedWindow struct {
	Activity string  `json:"activity"`
	Group    string  `json:"group"`
	Start    int     `json:"start"`
	End      int     `json:"end"`
	Strength float64 `json:"strength"`
	Samples  int     `json:"samples"`
	Basis    string  `json:"basis"`
}

// Blocks returns the workspace's blocks dated within [from, to].
func (s Store) Blocks(ctx context.Context, workspaceID, from, to string) ([]Block, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT external_id,date,slot_name,kind,recipe_name,minutes,window_json,source_revision,wanted,
		delivered_revision,state,placed_date,placed_start,placed_minutes,planner_reminds,planner_revision
		FROM planner_time_requests WHERE workspace_id=? AND date BETWEEN ? AND ? ORDER BY date,slot_name`, workspaceID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Block
	for rows.Next() {
		var block Block
		var window, state, placedDate string
		var placedStart, placedMinutes int
		if err := rows.Scan(&block.ExternalID, &block.Date, &block.SlotName, &block.Kind, &block.RecipeName, &block.Minutes, &window,
			&block.SourceRevision, &block.Wanted, &block.DeliveredRevision, &state, &placedDate, &placedStart, &placedMinutes,
			&block.PlannerReminds, &block.PlannerRevision); err != nil {
			return nil, err
		}
		block.State = State(state)
		if placedDate != "" && placedStart >= 0 {
			block.Placement = &Placement{Date: placedDate, StartMinute: placedStart, Minutes: placedMinutes}
		}
		var stored storedWindow
		if err := json.Unmarshal([]byte(window), &stored); err == nil {
			block.Window = timing.Window{
				Key:   timing.Key{Activity: timing.Activity(stored.Activity), Slot: block.SlotName, Group: timing.DayGroup(stored.Group)},
				Start: stored.Start, End: stored.End, Strength: stored.Strength, Samples: stored.Samples, Basis: timing.Basis(stored.Basis),
			}
		}
		result = append(result, block)
	}
	return result, rows.Err()
}

// SaveWanted records a block the plan needs. A changed source revision
// marks it for re-delivery; the planner's last answer is kept until then.
func (s Store) SaveWanted(ctx context.Context, workspaceID string, desired Desired, now time.Time) error {
	window, _ := json.Marshal(storedWindow{
		Activity: string(desired.Window.Activity), Group: string(desired.Window.Group), Start: desired.Window.Start, End: desired.Window.End,
		Strength: desired.Window.Strength, Samples: desired.Window.Samples, Basis: string(desired.Window.Basis),
	})
	_, err := s.db.ExecContext(ctx, `INSERT INTO planner_time_requests(workspace_id,external_id,date,slot_name,kind,recipe_name,minutes,window_json,
		source_revision,wanted,state,updated_at) VALUES (?,?,?,?,?,?,?,?,?,1,?,?)
		ON CONFLICT(workspace_id,external_id) DO UPDATE SET kind=excluded.kind, recipe_name=excluded.recipe_name, minutes=excluded.minutes,
		window_json=excluded.window_json, source_revision=excluded.source_revision, wanted=1, updated_at=excluded.updated_at`,
		workspaceID, desired.ExternalID, desired.Date, desired.SlotName, desired.Kind, desired.RecipeName, desired.Minutes, string(window),
		desired.SourceRevision, string(StateRequested), stamp(now))
	return err
}

// MarkUnwanted records that the plan no longer needs a block.
func (s Store) MarkUnwanted(ctx context.Context, workspaceID, externalID string, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE planner_time_requests SET wanted=0, updated_at=? WHERE workspace_id=? AND external_id=?`,
		stamp(now), workspaceID, externalID)
	return err
}

// SaveView stores the planner's answer. delivered is the source revision
// the answer acknowledges, or "" when the view came from a list pull.
func (s Store) SaveView(ctx context.Context, workspaceID string, view View, delivered string, now time.Time) error {
	placedDate, placedStart, placedMinutes := "", -1, 0
	if view.Placement != nil {
		placedDate, placedStart, placedMinutes = view.Placement.Date, view.Placement.StartMinute, view.Placement.Minutes
	}
	_, err := s.db.ExecContext(ctx, `UPDATE planner_time_requests SET state=?, placed_date=?, placed_start=?, placed_minutes=?,
		planner_reminds=?, planner_revision=?, delivered_revision=CASE WHEN ?='' THEN delivered_revision ELSE ? END, updated_at=?
		WHERE workspace_id=? AND external_id=? AND (?<>'' OR planner_revision<=?)`,
		string(view.State), placedDate, placedStart, placedMinutes, view.PlannerReminds, view.Revision, delivered, delivered, stamp(now),
		workspaceID, view.ExternalID, delivered, view.Revision)
	return err
}

// MarkUnreachable records that a block could not be delivered. The last
// known placement stays as the reminder time, but the app no longer counts
// on the planner to send that reminder.
func (s Store) MarkUnreachable(ctx context.Context, workspaceID, externalID string, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE planner_time_requests SET state=?, planner_reminds=0, updated_at=?
		WHERE workspace_id=? AND external_id=?`, string(StatePlannerUnreachable), stamp(now), workspaceID, externalID)
	return err
}

// Prune forgets blocks dated before the given day.
func (s Store) Prune(ctx context.Context, workspaceID, before string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM planner_time_requests WHERE workspace_id=? AND date < ?`, workspaceID, before)
	return err
}

// Connection reads the last outcome of talking to the planner.
func (s Store) Connection(ctx context.Context, workspaceID string) (Connection, error) {
	var result Connection
	var synced, attempted string
	err := s.db.QueryRowContext(ctx, `SELECT list_revision,last_synced_at,last_attempt_at,last_error FROM planner_link_state WHERE workspace_id=?`,
		workspaceID).Scan(&result.ListRevision, &synced, &attempted, &result.LastError)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	result.LastSyncedAt, _ = time.Parse(time.RFC3339Nano, synced)
	result.LastAttemptAt, _ = time.Parse(time.RFC3339Nano, attempted)
	return result, err
}

// SaveConnection records a pass. A successful pass clears the error.
func (s Store) SaveConnection(ctx context.Context, workspaceID string, connection Connection) error {
	synced := ""
	if !connection.LastSyncedAt.IsZero() {
		synced = stamp(connection.LastSyncedAt)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO planner_link_state(workspace_id,list_revision,last_synced_at,last_attempt_at,last_error)
		VALUES (?,?,?,?,?) ON CONFLICT(workspace_id) DO UPDATE SET list_revision=excluded.list_revision,
		last_synced_at=excluded.last_synced_at, last_attempt_at=excluded.last_attempt_at, last_error=excluded.last_error`,
		workspaceID, connection.ListRevision, synced, stamp(connection.LastAttemptAt), connection.LastError)
	return err
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
