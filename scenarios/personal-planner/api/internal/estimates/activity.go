package estimates

import (
	"context"
	"fmt"
	"time"

	"github.com/vrooli/api-core/database"
)

// Activity is recorded time attributed to the civil day it started on, with
// the work item's goal and kind as they are now.
type Activity struct {
	WorkItemID, GoalID, Kind, LocalDate string
	Seconds                             int64
	// Logged is true for time the owner entered by hand; false for focus sessions.
	Logged bool
}

// Focus sessions are attributed to their start day; logged time keeps the
// date the owner chose. Sessions with no work item have empty ids.
const activitySQL = `
SELECT s.work_item_id, COALESCE(w.goal_id,''), COALESCE(w.kind,''), s.started_at, '', s.active_seconds, 0
FROM focus_effective_session_actuals s LEFT JOIN work_items w ON w.id=s.work_item_id
WHERE s.active_seconds>0 AND s.started_at>=? AND s.started_at<?
UNION ALL
SELECT m.work_item_id, COALESCE(w.goal_id,''), COALESCE(w.kind,''), 0, m.local_date, m.reported_minutes*60, 1
FROM focus_effective_manual_actuals m LEFT JOIN work_items w ON w.id=m.work_item_id
WHERE m.reported_minutes>0 AND m.local_date BETWEEN ? AND ?`

// ReadActivity returns recorded time on local dates [from, until] in zone.
func ReadActivity(ctx context.Context, db database.SQLExecutor, zone *time.Location, from, until string) ([]Activity, error) {
	start, err := time.ParseInLocation(time.DateOnly, from, zone)
	if err != nil {
		return nil, fmt.Errorf("activity window start: %w", err)
	}
	end, err := time.ParseInLocation(time.DateOnly, until, zone)
	if err != nil {
		return nil, fmt.Errorf("activity window end: %w", err)
	}
	rows, err := db.QueryContext(ctx, activitySQL, start.Unix(), end.AddDate(0, 0, 1).Unix(), from, until)
	if err != nil {
		return nil, fmt.Errorf("read recorded activity: %w", err)
	}
	defer rows.Close()
	out := []Activity{}
	for rows.Next() {
		var a Activity
		var startedAt int64
		if err := rows.Scan(&a.WorkItemID, &a.GoalID, &a.Kind, &startedAt, &a.LocalDate, &a.Seconds, &a.Logged); err != nil {
			return nil, err
		}
		if !a.Logged {
			a.LocalDate = time.Unix(startedAt, 0).In(zone).Format(time.DateOnly)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
