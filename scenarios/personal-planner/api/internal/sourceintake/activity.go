package sourceintake

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/machineactivity"

	"personal-planner/internal/apps"
)

// Machine activity is FYI: a source reports what the machine is doing and
// Planner shows it beside the day. It is stored apart from scheduling intents
// because it has no Work item, no allocation and no reservation actions, so no
// capacity, forecast or schedule query can ever read it as the owner's time.
// It is a local observation, like other source facts, and is not part of a
// portable workspace backup.

// ActivityRetention keeps finished activity for review and month views.
const ActivityRetention = 35 * 24 * time.Hour

// activityNoticeWindow is how long after a job ends a "tell me when it ends"
// notice stays deliverable.
const activityNoticeWindow = 2 * time.Hour

// instantLayout is fixed-width so stored instants compare as text.
const instantLayout = "2006-01-02T15:04:05.000000Z"

// ActivityState is the Entry state of every machine activity observation.
const ActivityState = "activity"

// Activity is one job as the calendar feed and FYI lane read it.
type Activity struct {
	ID         string `json:"id"`
	Source     string `json:"source"`
	SourceName string `json:"sourceName"`
	ObjectType string `json:"objectType"`
	ObjectID   string `json:"objectId"`
	Title      string `json:"title"`
	machineactivity.Facts
	OwnerRoute string `json:"ownerRoute,omitempty"`
	// OpenURL is the absolute address of OwnerRoute in the source's app for
	// the browser asking, or "" when it cannot be resolved (see apps.Links).
	OpenURL    string    `json:"openUrl"`
	ObservedAt time.Time `json:"observedAt"`
	Sequence   int64     `json:"sequence"`
	// Start and End are the display window: actual times when known, else
	// planned. An unfinished job with no known end runs until now.
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	// NotifyWhenDone is the owner's "tell me when it ends" choice.
	NotifyWhenDone bool `json:"notifyWhenDone"`
}

// ActivityWatch is the owner's "tell me when it ends" choice for one job.
type ActivityWatch struct {
	NotifyWhenDone bool `json:"notifyWhenDone"`
}

// FinishedActivity is a watched job that ended recently: the activity_finished
// notice hook. A notice ID derived from ID and State is stable across ticks.
type FinishedActivity struct {
	ID      string
	Title   string
	State   machineactivity.State
	EndedAt time.Time
}

func activityWindow(f machineactivity.Facts) (start time.Time, end string) {
	start = *firstTime(f.ActualStart, f.PlannedStart)
	switch {
	case f.ActualEnd != nil && f.ActualEnd.Before(start):
		// Ended (for example canceled) before it was due to start.
		return start, instant(start)
	case f.ActualEnd != nil:
		return start, instant(*f.ActualEnd)
	case f.PlannedEnd != nil && f.PlannedEnd.After(start):
		return start, instant(*f.PlannedEnd)
	default:
		// Open-ended (or running past its plan): the reader extends it to now.
		return start, ""
	}
}

func firstTime(values ...*time.Time) *time.Time {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}

func instant(t time.Time) string { return t.UTC().Format(instantLayout) }

// deliverActivity records the newest observation of one job. The source
// sequence orders observations; a replay is a no-op, an older observation is
// ignored and a different payload at the same sequence conflicts.
func (s *Store) deliverActivity(ctx context.Context, delivery Delivery, now time.Time) (Entry, error) {
	in := delivery.Intent
	src := in.Source
	raw, err := json.Marshal(in)
	if err != nil {
		return Entry{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Entry{}, err
	}
	defer tx.Rollback()
	var id, prior string
	var sequence int64
	err = tx.QueryRowContext(ctx, `SELECT id,sequence,intent_json FROM source_activity WHERE source_id=? AND object_type=? AND object_id=?`,
		src.AppID, src.ObjectType, src.ObjectID).Scan(&id, &sequence, &prior)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		id = uuid.NewString()
		state, start, end := activityColumns(in)
		if _, err := tx.ExecContext(ctx, `INSERT INTO source_activity
			(id,source_id,object_type,object_id,sequence,intent_json,removed,state,window_start,window_end,updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?)`, id, src.AppID, src.ObjectType, src.ObjectID, src.Sequence, string(raw),
			in.Removed, state, start, end, instant(now)); err != nil {
			return Entry{}, err
		}
	case err != nil:
		return Entry{}, err
	case src.Sequence == sequence:
		if hash([]byte(prior)) != hash(raw) {
			return Entry{}, ErrConflict
		}
	case src.Sequence > sequence:
		state, start, end := activityColumns(in)
		if _, err := tx.ExecContext(ctx, `UPDATE source_activity SET sequence=?,intent_json=?,removed=?,state=?,window_start=?,window_end=?,updated_at=? WHERE id=?`,
			src.Sequence, string(raw), in.Removed, state, start, end, instant(now), id); err != nil {
			return Entry{}, err
		}
	}
	if err := pruneActivity(ctx, tx, now); err != nil {
		return Entry{}, err
	}
	var stored string
	if err := tx.QueryRowContext(ctx, `SELECT intent_json FROM source_activity WHERE id=?`, id).Scan(&stored); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// An observation older than retention is accepted and not kept.
			return Entry{ID: id, Intent: in, State: ActivityState}, tx.Commit()
		}
		return Entry{}, err
	}
	out := Entry{ID: id, State: ActivityState}
	if err := json.Unmarshal([]byte(stored), &out.Intent); err != nil {
		return Entry{}, err
	}
	return out, tx.Commit()
}

// activityColumns are the indexed columns of an observation; a tombstone has none.
func activityColumns(in Intent) (state, start, end string) {
	if in.Removed {
		return "", "", ""
	}
	startAt, endAt := activityWindow(*in.Activity)
	return string(in.Activity.State), instant(startAt), endAt
}

// pruneActivity drops activity that ended, or was withdrawn, before retention.
func pruneActivity(ctx context.Context, tx *sql.Tx, now time.Time) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM source_activity WHERE updated_at<? AND (removed=1 OR (window_end<>'' AND window_end<?))`,
		instant(now.Add(-ActivityRetention)), instant(now.Add(-ActivityRetention)))
	return err
}

const activitySelect = `SELECT id,source_id,object_type,object_id,sequence,intent_json,notify_when_done FROM source_activity `

// ReadActivities returns the jobs whose display window overlaps [from, to),
// earliest first. Withdrawn jobs are omitted. It reads through any executor so
// a calendar feed can include it in the transaction that reads the rest of
// the day.
func ReadActivities(ctx context.Context, db database.SQLExecutor, from, to, now time.Time) ([]Activity, error) {
	if !to.After(from) {
		return nil, Invalid{"choose an ordered activity range"}
	}
	rows, err := db.QueryContext(ctx, activitySelect+`WHERE removed=0 AND window_start<?
		AND (CASE WHEN window_end='' THEN ? ELSE window_end END)>=?
		ORDER BY window_start,id LIMIT 1000`, instant(to), instant(now), instant(from))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Activity{}
	for rows.Next() {
		item, err := readActivity(rows, now)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func readActivity(row interface{ Scan(...any) error }, now time.Time) (Activity, error) {
	var item Activity
	var raw string
	err := row.Scan(&item.ID, &item.Source, &item.ObjectType, &item.ObjectID, &item.Sequence, &raw, &item.NotifyWhenDone)
	if errors.Is(err, sql.ErrNoRows) {
		return item, ErrNotFound
	}
	if err != nil {
		return item, err
	}
	var in Intent
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return item, err
	}
	if in.Removed || in.Activity == nil {
		return item, ErrWithdrawn
	}
	if app, ok := apps.Get(item.Source); ok {
		item.SourceName = app.DisplayName
	}
	item.Title, item.Facts, item.OwnerRoute = in.Title, *in.Activity, in.OwnerRoute
	if in.ObservedAt != nil {
		item.ObservedAt = *in.ObservedAt
	}
	start, end := activityWindow(item.Facts)
	item.Start = start
	if end == "" {
		item.End = now.UTC()
		if item.End.Before(start) {
			item.End = start
		}
	} else {
		item.End, _ = time.Parse(instantLayout, end)
	}
	return item, nil
}

// ListActivities is ReadActivities over the workspace store.
func (s *Store) ListActivities(ctx context.Context, from, to time.Time) ([]Activity, error) {
	return ReadActivities(ctx, s.db, from, to, s.clock.Now())
}

// GetActivity opens one job.
func (s *Store) GetActivity(ctx context.Context, id string) (Activity, error) {
	item, err := readActivity(s.db.QueryRowContext(ctx, activitySelect+`WHERE id=?`, id), s.clock.Now())
	if errors.Is(err, ErrWithdrawn) {
		return Activity{}, ErrNotFound
	}
	return item, err
}

// WatchActivity records the owner's "tell me when it ends" choice. Setting the
// same choice again is a no-op, so retries need no key.
func (s *Store) WatchActivity(ctx context.Context, id string, watch ActivityWatch) (Activity, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE source_activity SET notify_when_done=? WHERE id=? AND removed=0`, watch.NotifyWhenDone, id)
	if err != nil {
		return Activity{}, err
	}
	if changed, err := result.RowsAffected(); err != nil || changed == 0 {
		if err == nil {
			err = ErrNotFound
		}
		return Activity{}, err
	}
	return s.GetActivity(ctx, id)
}

// FinishedActivities returns watched jobs that ended within the notice window
// before now: the activity_finished notice hook.
func FinishedActivities(ctx context.Context, db database.SQLExecutor, now time.Time) ([]FinishedActivity, error) {
	rows, err := db.QueryContext(ctx, activitySelect+`WHERE removed=0 AND notify_when_done=1 AND state IN (?,?,?)
		AND window_end>=? AND window_end<=? ORDER BY window_end,id`,
		string(machineactivity.StateDone), string(machineactivity.StateFailed), string(machineactivity.StateCanceled), instant(now.Add(-activityNoticeWindow)), instant(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FinishedActivity{}
	for rows.Next() {
		item, err := readActivity(rows, now)
		if err != nil {
			return nil, err
		}
		out = append(out, FinishedActivity{ID: item.ID, Title: item.Title, State: item.State, EndedAt: item.End})
	}
	return out, rows.Err()
}

// ActivityDelivery maps one published observation onto the stored envelope.
// The event ID is the delivery key; the source sequence orders observations.
func ActivityDelivery(source, eventID string, a machineactivity.Activity) (Delivery, error) {
	if err := a.Validate(); err != nil {
		return Delivery{}, Invalid{strings.TrimPrefix(err.Error(), machineactivity.ErrInvalid.Error()+": ")}
	}
	observed := a.ObservedAt.UTC()
	facts := a.Facts
	return Delivery{CommandKey: eventID, Intent: Intent{
		SchemaVersion: contractVersion,
		Source: Reference{AppID: source, ObjectType: a.ObjectType, ObjectID: a.JobID,
			SourceRevision: "seq-" + strconv.FormatInt(a.Sequence, 10), Sequence: a.Sequence},
		Title: a.Title, Kind: KindActivity, Attention: "none", OwnerRoute: a.OwnerRoute,
		ObservedAt: &observed, Activity: &facts,
	}}, nil
}
