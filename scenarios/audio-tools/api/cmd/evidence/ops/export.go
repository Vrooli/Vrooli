package ops

import (
	. "audio-tools/internal/evidence"
	"context"
	"database/sql"
	"fmt"
)

// Snapshot is a complete read-only export of the single evidence store.
type Snapshot struct {
	Qualifications []Qualification      `json:"dictation_qualifications"`
	Rejections     []RouteRejection     `json:"route_rejections"`
	Cases          []map[string]any     `json:"cases"`
	Takes          []Take               `json:"takes"`
	Readings       map[string][]Reading `json:"readings"`
	Picks          []OperatorPick       `json:"operator_picks"`
	Fallbacks      []Fallback           `json:"fallbacks"`
	CanaryRuns     []CanaryRun          `json:"canary_runs"`
	Profiles       []RouteProfile       `json:"route_profiles"`
	Counts         map[string]int       `json:"counts"`
}

// ExportAll returns the complete evidence store contents for inspection and
// evidence artifacts.
func ExportAll(s *Store, ctx context.Context) (Snapshot, error) {
	snap := Snapshot{Readings: map[string][]Reading{}, Counts: map[string]int{}}
	caseRows, err := s.DB().QueryContext(ctx, `SELECT id, job, case_key, source_ref, frozen, created_at FROM evidence_cases ORDER BY job, case_key`)
	if err != nil {
		return Snapshot{}, err
	}
	for caseRows.Next() {
		var id, job, key, source string
		var frozen int
		var created string
		if err := caseRows.Scan(&id, &job, &key, &source, &frozen, &created); err != nil {
			caseRows.Close()
			return Snapshot{}, err
		}
		snap.Cases = append(snap.Cases, map[string]any{
			"id": id, "job": job, "case_key": key, "source_ref": source, "frozen": frozen != 0, "created_at": created,
		})
	}
	caseRows.Close()
	if err := caseRows.Err(); err != nil {
		return Snapshot{}, err
	}

	takes, err := s.ListTakes(ctx, "", "", "")
	if err != nil {
		return Snapshot{}, err
	}
	snap.Takes = takes
	for _, t := range takes {
		readings, err := s.ListReadings(ctx, t.ID)
		if err != nil {
			return Snapshot{}, err
		}
		snap.Readings[t.ID] = readings
	}

	pickRows, err := s.DB().QueryContext(ctx, `SELECT id, job, winner_take_id, loser_take_id, winner_route_id,
		loser_route_id, note, operator, picked_at FROM evidence_operator_picks ORDER BY picked_at, id`)
	if err != nil {
		return Snapshot{}, err
	}
	for pickRows.Next() {
		var p OperatorPick
		var job string
		if err := pickRows.Scan(&p.ID, &job, &p.WinnerTakeID, &p.LoserTakeID, &p.WinnerRouteID,
			&p.LoserRouteID, &p.Note, &p.Operator, &p.PickedAt); err != nil {
			pickRows.Close()
			return Snapshot{}, err
		}
		p.Job = Job(job)
		snap.Picks = append(snap.Picks, p)
	}
	pickRows.Close()
	if err := pickRows.Err(); err != nil {
		return Snapshot{}, err
	}

	fallbacks, err := s.ListFallbacks(ctx, "")
	if err != nil {
		return Snapshot{}, err
	}
	snap.Fallbacks = fallbacks

	canaryRows, err := s.DB().QueryContext(ctx, `SELECT id, job, platform, condition, previous_condition, device_class,
		trigger, status, changed, table_json, reason, run_at FROM evidence_canary_runs ORDER BY run_at, id`)
	if err != nil {
		return Snapshot{}, err
	}
	for canaryRows.Next() {
		var run CanaryRun
		var job, table string
		var changed int
		if err := canaryRows.Scan(&run.ID, &job, &run.Platform, &run.Condition, &run.PreviousCondition,
			&run.DeviceClass, &run.Trigger, &run.Status, &changed, &table, &run.Reason, &run.RunAt); err != nil {
			canaryRows.Close()
			return Snapshot{}, err
		}
		run.Job = Job(job)
		run.Changed = changed != 0
		run.Table = unmarshalJSONObject(table)
		snap.CanaryRuns = append(snap.CanaryRuns, run)
	}
	canaryRows.Close()
	if err := canaryRows.Err(); err != nil {
		return Snapshot{}, err
	}

	profiles, err := s.ListRouteProfiles(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	snap.Profiles = profiles
	snap.Qualifications, err = s.ListQualifications(ctx, "", "")
	if err != nil {
		return Snapshot{}, err
	}
	snap.Rejections, err = s.ListRouteRejections(ctx, "")
	if err != nil {
		return Snapshot{}, err
	}
	snap.Counts = map[string]int{
		"dictation_qualifications": len(snap.Qualifications),
		"cases":                    len(snap.Cases), "takes": len(snap.Takes),
		"readings": countReadings(snap.Readings), "operator_picks": len(snap.Picks),
		"fallbacks": len(snap.Fallbacks), "canary_runs": len(snap.CanaryRuns),
		"route_profiles": len(snap.Profiles), "route_rejections": len(snap.Rejections),
	}
	return snap, nil
}

func countReadings(values map[string][]Reading) int {
	total := 0
	for _, readings := range values {
		total += len(readings)
	}
	return total
}

// TableCounts returns the row count of every evidence table for status proofs.
func TableCounts(s *Store, ctx context.Context) (map[string]int, error) {
	out := map[string]int{}
	for _, table := range []string{
		"evidence_cases", "evidence_takes", "evidence_readings", "evidence_operator_picks",
		"evidence_fallbacks", "evidence_canary_runs", "evidence_route_profiles", "evidence_route_rejections", "evidence_dictation_qualifications",
	} {
		var count int
		if err := s.DB().QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM %s", table)).Scan(&count); err != nil {
			return nil, err
		}
		out[table] = count
	}
	return out, nil
}

var _ = sql.ErrNoRows
