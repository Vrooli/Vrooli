package scenarioruntime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/sqliteutil"
)

func (s *SQLiteStore) RecordPhaseDuration(ctx context.Context, scenario, variant, phase string, duration time.Duration) error {
	if strings.TrimSpace(scenario) == "" || strings.TrimSpace(phase) == "" {
		return fmt.Errorf("record phase duration: scenario and phase are required")
	}
	if duration < 0 {
		return fmt.Errorf("record phase duration: negative duration")
	}
	variant = InstanceKey{Scenario: scenario, Variant: variant}.Normalize().Variant
	now := s.now()
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO runtime_phase_durations (scenario, variant, phase, duration_ms, recorded_at)
VALUES (?, ?, ?, ?, ?)`,
			scenario, variant, phase, duration.Milliseconds(), formatTime(now)); err != nil {
			return fmt.Errorf("insert phase duration: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
DELETE FROM runtime_phase_durations
WHERE scenario = ? AND variant = ? AND phase = ?
  AND rowid NOT IN (
    SELECT rowid FROM runtime_phase_durations
    WHERE scenario = ? AND variant = ? AND phase = ?
    ORDER BY recorded_at DESC, rowid DESC
    LIMIT ?)`,
			scenario, variant, phase,
			scenario, variant, phase,
			PhaseDurationKeep); err != nil {
			return fmt.Errorf("prune phase duration history: %w", err)
		}
		return nil
	})
}

func (s *SQLiteStore) PhaseDurationEstimates(ctx context.Context, scenario, variant string) (map[string]time.Duration, error) {
	variant = InstanceKey{Scenario: scenario, Variant: variant}.Normalize().Variant
	rows, err := s.db.QueryContext(ctx, `
SELECT phase, AVG(duration_ms)
FROM runtime_phase_durations
WHERE scenario = ? AND variant = ?
GROUP BY phase`, scenario, variant)
	if err != nil {
		return nil, fmt.Errorf("read phase duration estimates: %w", err)
	}
	defer rows.Close()
	out := map[string]time.Duration{}
	for rows.Next() {
		var phase string
		var avgMillis float64
		if err := rows.Scan(&phase, &avgMillis); err != nil {
			return nil, fmt.Errorf("scan phase duration estimate: %w", err)
		}
		out[phase] = time.Duration(avgMillis) * time.Millisecond
	}
	return out, rows.Err()
}

type timingSamples struct {
	scenario  string
	operation string
	step      string
	values    []float64
}

// StartTimingSummaries reads the durable operation rows and derives timing
// statistics in Go. The operation record is intentionally the source of truth
// for this view: its JSON step list preserves the operation dimension that the
// phase-duration ETA table does not retain.
func (s *SQLiteStore) StartTimingSummaries(ctx context.Context, scenario string) ([]StartTimingSummary, error) {
	return s.startTimingSummariesSince(ctx, scenario, time.Time{})
}

// StartTimingSummariesSince limits the retained timing view to records at or
// after since. A zero time preserves the all-retained-history behavior.
func (s *SQLiteStore) StartTimingSummariesSince(ctx context.Context, scenario string, since time.Time) ([]StartTimingSummary, error) {
	return s.startTimingSummariesSince(ctx, scenario, since)
}

func (s *SQLiteStore) startTimingSummariesSince(ctx context.Context, scenario string, since time.Time) ([]StartTimingSummary, error) {
	scenario = strings.TrimSpace(scenario)
	query := `
SELECT scenario, operation, steps_json
FROM runtime_start_operations
WHERE status != ?`
	args := []any{StartOperationStatusRunning}
	if !since.IsZero() {
		// runtime_start_operations records operation time as started_at. The
		// phase-duration table has recorded_at, but it does not retain the
		// operation step JSON needed by this view.
		query += " AND started_at >= ?"
		args = append(args, since.UTC().Format(time.RFC3339Nano))
	}
	if scenario != "" {
		query += " AND scenario = ?"
		args = append(args, scenario)
	}
	query += " ORDER BY scenario, started_at, operation_id"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("read start timing records: %w", err)
	}
	defer rows.Close()

	byScenario := map[string]map[string]*timingSamples{}
	byFleet := map[string]*timingSamples{}
	for rows.Next() {
		var recordScenario, operation, stepsJSON string
		if err := rows.Scan(&recordScenario, &operation, &stepsJSON); err != nil {
			return nil, fmt.Errorf("scan start timing record: %w", err)
		}
		var steps []StartOperationStep
		if strings.TrimSpace(stepsJSON) == "" || json.Unmarshal([]byte(stepsJSON), &steps) != nil {
			continue
		}
		for _, step := range steps {
			if step.EndedAt == nil || step.StartedAt.IsZero() || step.EndedAt.Before(step.StartedAt) {
				continue
			}
			key := operation + "\x00" + step.Name
			if byScenario[recordScenario] == nil {
				byScenario[recordScenario] = map[string]*timingSamples{}
			}
			if byScenario[recordScenario][key] == nil {
				byScenario[recordScenario][key] = &timingSamples{scenario: recordScenario, operation: operation, step: step.Name}
			}
			byScenario[recordScenario][key].values = append(byScenario[recordScenario][key].values, float64(step.EndedAt.Sub(step.StartedAt).Microseconds())/startopParameterC)
			if scenario == "" {
				if byFleet[key] == nil {
					byFleet[key] = &timingSamples{scenario: "fleet", operation: operation, step: step.Name}
				}
				byFleet[key].values = append(byFleet[key].values, float64(step.EndedAt.Sub(step.StartedAt).Microseconds())/startopParameterC)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read start timing records: %w", err)
	}

	return buildTimingSummaries(scenario, byScenario, byFleet), nil
}

func buildTimingSummaries(scenario string, byScenario map[string]map[string]*timingSamples, byFleet map[string]*timingSamples) []StartTimingSummary {
	result := make([]StartTimingSummary, 0)
	if scenario == "" {
		scenarios := make([]string, 0, len(byScenario))
		for name := range byScenario {
			scenarios = append(scenarios, name)
		}
		slices.Sort(scenarios)
		for _, name := range scenarios {
			result = append(result, summarizeTimingMap(byScenario[name])...)
		}
		fleet := make([]*timingSamples, 0, len(byFleet))
		for _, sample := range byFleet {
			fleet = append(fleet, sample)
		}
		result = append(result, summarizeTimingSamples(fleet)...)
		return result
	}

	return summarizeTimingMap(byScenario[scenario])
}

func summarizeTimingMap(samples map[string]*timingSamples) []StartTimingSummary {
	values := make([]*timingSamples, 0, len(samples))
	for _, sample := range samples {
		values = append(values, sample)
	}
	return summarizeTimingSamples(values)
}

func summarizeTimingSamples(values []*timingSamples) []StartTimingSummary {
	sort.Slice(values, func(i, j int) bool {
		if values[i].scenario != values[j].scenario {
			return values[i].scenario < values[j].scenario
		}
		if values[i].operation != values[j].operation {
			return values[i].operation < values[j].operation
		}
		return values[i].step < values[j].step
	})
	var scopeTotal float64
	for _, sample := range values {
		for _, value := range sample.values {
			scopeTotal += value
		}
	}
	result := make([]StartTimingSummary, 0, len(values))
	for _, sample := range values {
		if len(sample.values) == 0 {
			continue
		}
		sorted := append([]float64(nil), sample.values...)
		sort.Float64s(sorted)
		var total float64
		for _, value := range sorted {
			total += value
		}
		result = append(result, StartTimingSummary{
			Scenario:  sample.scenario,
			Operation: sample.operation,
			Step:      sample.step,
			Count:     len(sorted),
			MeanMS:    total / float64(len(sorted)),
			P50MS:     percentile(sorted, startopParameterA),
			P90MS:     percentile(sorted, startopParameterB),
			TotalMS:   total,
			Share:     total / scopeTotal,
		})
	}
	return result
}

// percentile uses linear interpolation for startup telemetry. This is a
// descriptive timing summary, not a scheduler admission input, so it does not
// adopt Test Genie's observed-value nearest-rank convention.
func percentile(sorted []float64, fraction float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	position := fraction * float64(len(sorted)-1)
	lower := int(position)
	upper := lower + 1
	if upper >= len(sorted) {
		return sorted[len(sorted)-1]
	}
	weight := position - float64(lower)
	return sorted[lower] + weight*(sorted[upper]-sorted[lower])
}

func scanStartOperation(row *sql.Row) (StartOperation, error) {
	var op StartOperation
	var initiatorPID, initiatorParentPID sql.NullInt64
	var startedAt, updatedAt string
	var finishedAt sql.NullString
	err := row.Scan(&op.OperationID, &op.FenceOperationID, &op.Scenario, &op.Variant, &op.Operation, &op.Status,
		&op.Verdict, &op.Error, &initiatorPID,
		&op.InitiatorArgv, &initiatorParentPID, &op.InitiatorParentArgv, &op.InitiatorScope,
		&startedAt, &updatedAt, &finishedAt,
		&op.CurrentStep, &op.DependencyCurrent, &op.DependencyIndex, &op.DependencyTotal,
		&op.StepsJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return StartOperation{}, ErrNotFound
	}
	if err != nil {
		return StartOperation{}, fmt.Errorf("scan start operation: %w", err)
	}
	if initiatorPID.Valid {
		pid := int(initiatorPID.Int64)
		op.InitiatorPID = &pid
	}
	if initiatorParentPID.Valid {
		pid := int(initiatorParentPID.Int64)
		op.InitiatorParentPID = &pid
	}
	if op.StartedAt, err = sqliteutil.ParseRequiredTime(startedAt); err != nil {
		return StartOperation{}, fmt.Errorf("parse start operation started_at: %w", err)
	}
	if op.UpdatedAt, err = sqliteutil.ParseRequiredTime(updatedAt); err != nil {
		return StartOperation{}, fmt.Errorf("parse start operation updated_at: %w", err)
	}
	if op.FinishedAt, err = sqliteutil.ParseOptionalTime(finishedAt); err != nil {
		return StartOperation{}, fmt.Errorf("parse start operation finished_at: %w", err)
	}
	return op, nil
}
