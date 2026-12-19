package work

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

type HistoryKind string

const (
	HistoryCreated         HistoryKind = "created"
	HistoryEstimateChanged HistoryKind = "estimate_changed"
	HistorySnoozed         HistoryKind = "snoozed"
	HistoryRescheduled     HistoryKind = "rescheduled"
	HistoryActualRecorded  HistoryKind = "actual_recorded"
	HistoryCompleted       HistoryKind = HistoryKind(eventCompleted)
	HistoryReopened        HistoryKind = HistoryKind(eventReopened)
	HistoryDropped         HistoryKind = HistoryKind(eventDropped)
	HistoryRestored        HistoryKind = HistoryKind(eventRestored)
	HistorySomeday         HistoryKind = HistoryKind(eventSomeday)
	HistoryGoalChanged     HistoryKind = HistoryKind(eventGoalChanged)
	HistoryEdited          HistoryKind = HistoryKind(eventEdited)
)

type HistoryEntry struct {
	Kind                        HistoryKind
	At                          time.Time
	Reason                      string
	PreviousMinutes, NewMinutes int
	FromDate, ToDate            string
	GoalID                      string
}

// historySources is one read model over every table that records a change to
// work. Each row yields kind, instant text (RFC 3339) or unix seconds, and the
// fields that kind uses; detail is JSON for owner command events.
const historySources = `
SELECT 'created',created_at,0,'',0,0,'','','{}',0 FROM work_items WHERE id=?1
UNION ALL SELECT 'estimate_changed',changed_at,0,reason_code,previous_minutes,new_minutes,'','','{}',rowid
	FROM work_item_estimation_changes WHERE work_item_id=?1
UNION ALL SELECT 'snoozed',created_at,0,reason,0,0,'',until_date,'{}',rowid FROM work_item_snoozes WHERE work_item_id=?1
UNION ALL SELECT 'rescheduled',h.rescheduled_at,0,h.reason_code,0,0,h.from_date,h.to_date,'{}',h.rowid
	FROM reschedule_history h JOIN calendar_allocations a ON a.id=h.allocation_id WHERE a.work_item_id=?1
UNION ALL SELECT 'actual_recorded','',created_at,certainty,0,reported_minutes,'',local_date,'{}',0
	FROM focus_effective_manual_actuals WHERE work_item_id=?1
UNION ALL SELECT kind,occurred_at,0,'',0,0,'','',detail_json,rowid FROM work_item_events WHERE work_item_id=?1`

func (s *Store) History(ctx context.Context, id string) ([]HistoryEntry, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, historySources, id)
	if err != nil {
		return nil, fmt.Errorf("read work history: %w", err)
	}
	defer rows.Close()
	type row struct {
		entry HistoryEntry
		seq   int64
	}
	var read []row
	for rows.Next() {
		var entry HistoryEntry
		var at, detail string
		var unix, seq int64
		if err := rows.Scan(&entry.Kind, &at, &unix, &entry.Reason, &entry.PreviousMinutes, &entry.NewMinutes,
			&entry.FromDate, &entry.ToDate, &detail, &seq); err != nil {
			return nil, err
		}
		if at != "" {
			if entry.At, err = time.Parse(time.RFC3339Nano, at); err != nil {
				return nil, err
			}
		} else {
			entry.At = time.Unix(unix, 0).UTC()
		}
		var fields struct {
			GoalID string `json:"goalId"`
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal([]byte(detail), &fields); err != nil {
			return nil, err
		}
		entry.GoalID = fields.GoalID
		if fields.Reason != "" {
			entry.Reason = fields.Reason
		}
		read = append(read, row{entry, seq})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Newest first. Creation is the origin of every same-instant tie; within
	// one table the later row is newer.
	sort.SliceStable(read, func(i, j int) bool {
		a, b := read[i], read[j]
		if !a.entry.At.Equal(b.entry.At) {
			return a.entry.At.After(b.entry.At)
		}
		if (a.entry.Kind == HistoryCreated) != (b.entry.Kind == HistoryCreated) {
			return b.entry.Kind == HistoryCreated
		}
		return a.seq > b.seq
	})
	out := make([]HistoryEntry, len(read))
	for i, r := range read {
		out[i] = r.entry
	}
	return out, nil
}
