package benchmarks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

var ErrTraceNotFound = errors.New("observation trace not found")

func normalizedTraceLimit(limit int) int {
	if limit < 1 {
		return traceDefaultListLimit
	}
	if limit > traceMaxListLimit {
		return traceMaxListLimit
	}
	return limit
}

// RecordTrace persists one bounded observation trace. It is the runner's
// persistence hook when a controller requests `record_trace`.
func (s *Service) RecordTrace(ctx context.Context, trace ObservationTrace) error {
	if strings.TrimSpace(trace.ID) == "" {
		trace.ID = uuid.NewString()
	}
	if trace.CreatedAt.IsZero() {
		trace.CreatedAt = s.Now().UTC()
	}
	payload, err := json.Marshal(trace)
	if err != nil {
		return fmt.Errorf("encode observation trace: %w", err)
	}
	if s.DB != nil {
		_, err := s.DB.ExecContext(ctx, `INSERT INTO device_control_benchmark_traces
			(id, experiment_id, benchmark_id, controller_id, trial, fixture, created_at, trace_json)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			trace.ID, trace.ExperimentID, trace.BenchmarkID, trace.ControllerID,
			trace.Trial, trace.Fixture, trace.CreatedAt.UTC().Format(time.RFC3339Nano), string(payload))
		if err != nil {
			return fmt.Errorf("persist observation trace: %w", err)
		}
		return nil
	}
	s.traceMu.Lock()
	defer s.traceMu.Unlock()
	if s.traceMemory == nil {
		s.traceMemory = map[string]ObservationTrace{}
	}
	if _, exists := s.traceMemory[trace.ID]; exists {
		return fmt.Errorf("observation trace %q already exists", trace.ID)
	}
	s.traceMemory[trace.ID] = trace
	return nil
}

// ListTraces returns newest-first trace summaries, optionally scoped to one
// experiment. The probabilistic bytes are not included in the summary.
func (s *Service) ListTraces(ctx context.Context, experimentID string, limit int) ([]TraceSummary, error) {
	limit = normalizedTraceLimit(limit)
	experimentID = strings.TrimSpace(experimentID)
	traces := make([]ObservationTrace, 0)
	if s.DB != nil {
		query := `SELECT trace_json FROM device_control_benchmark_traces`
		args := []any{}
		if experimentID != "" {
			query += ` WHERE experiment_id = ?`
			args = append(args, experimentID)
		}
		query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
		args = append(args, limit)
		rows, err := s.DB.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("list observation traces: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var payload string
			if err := rows.Scan(&payload); err != nil {
				return nil, fmt.Errorf("scan observation trace: %w", err)
			}
			var trace ObservationTrace
			if err := json.Unmarshal([]byte(payload), &trace); err != nil {
				return nil, fmt.Errorf("decode observation trace: %w", err)
			}
			traces = append(traces, trace)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("list observation traces: %w", err)
		}
	} else {
		s.traceMu.Lock()
		for _, trace := range s.traceMemory {
			if experimentID == "" || trace.ExperimentID == experimentID {
				traces = append(traces, trace)
			}
		}
		s.traceMu.Unlock()
		sort.SliceStable(traces, func(i, j int) bool {
			if traces[i].CreatedAt.Equal(traces[j].CreatedAt) {
				return traces[i].ID > traces[j].ID
			}
			return traces[i].CreatedAt.After(traces[j].CreatedAt)
		})
		if len(traces) > limit {
			traces = traces[:limit]
		}
	}
	summaries := make([]TraceSummary, 0, len(traces))
	for _, trace := range traces {
		summaries = append(summaries, summarizeTrace(trace))
	}
	return summaries, nil
}

// GetTrace returns one full trace, including bounded observable payloads.
func (s *Service) GetTrace(ctx context.Context, id string) (ObservationTrace, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return ObservationTrace{}, false, nil
	}
	if s.DB != nil {
		var payload string
		err := s.DB.QueryRowContext(ctx, `SELECT trace_json FROM device_control_benchmark_traces WHERE id = ?`, id).Scan(&payload)
		if errors.Is(err, sql.ErrNoRows) {
			return ObservationTrace{}, false, nil
		}
		if err != nil {
			return ObservationTrace{}, false, fmt.Errorf("read observation trace: %w", err)
		}
		var trace ObservationTrace
		if err := json.Unmarshal([]byte(payload), &trace); err != nil {
			return ObservationTrace{}, false, fmt.Errorf("decode observation trace: %w", err)
		}
		return trace, true, nil
	}
	s.traceMu.Lock()
	defer s.traceMu.Unlock()
	trace, ok := s.traceMemory[id]
	return trace, ok, nil
}

// ReplayTrace evaluates declared perception detectors against one stored
// trace with no browser or device interaction and persists the evaluation.
func (s *Service) ReplayTrace(ctx context.Context, traceID string, request ReplayRequest) (ReplayEvaluation, error) {
	trace, found, err := s.GetTrace(ctx, traceID)
	if err != nil {
		return ReplayEvaluation{}, err
	}
	if !found {
		return ReplayEvaluation{}, ErrTraceNotFound
	}
	evaluation, err := EvaluateReplay(ctx, trace, request)
	if err != nil {
		return ReplayEvaluation{}, err
	}
	evaluation.ID = uuid.NewString()
	evaluation.TraceID = trace.ID
	evaluation.ExperimentID = trace.ExperimentID
	evaluation.BenchmarkID = trace.BenchmarkID
	evaluation.Fixture = trace.Fixture
	evaluation.CreatedAt = s.Now().UTC()
	payload, err := json.Marshal(evaluation)
	if err != nil {
		return ReplayEvaluation{}, fmt.Errorf("encode replay evaluation: %w", err)
	}
	if s.DB != nil {
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO device_control_benchmark_replays
			(id, trace_id, created_at, replay_json) VALUES (?, ?, ?, ?)`,
			evaluation.ID, evaluation.TraceID, evaluation.CreatedAt.UTC().Format(time.RFC3339Nano), string(payload)); err != nil {
			return ReplayEvaluation{}, fmt.Errorf("persist replay evaluation: %w", err)
		}
		return evaluation, nil
	}
	s.traceMu.Lock()
	defer s.traceMu.Unlock()
	if s.replayMemory == nil {
		s.replayMemory = map[string]ReplayEvaluation{}
	}
	s.replayMemory[evaluation.ID] = evaluation
	return evaluation, nil
}

// ListReplays returns newest-first persisted replay evaluations, optionally
// scoped to one trace.
func (s *Service) ListReplays(ctx context.Context, traceID string, limit int) ([]ReplayEvaluation, error) {
	limit = normalizedTraceLimit(limit)
	traceID = strings.TrimSpace(traceID)
	evaluations := make([]ReplayEvaluation, 0)
	if s.DB != nil {
		query := `SELECT replay_json FROM device_control_benchmark_replays`
		args := []any{}
		if traceID != "" {
			query += ` WHERE trace_id = ?`
			args = append(args, traceID)
		}
		query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
		args = append(args, limit)
		rows, err := s.DB.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("list replay evaluations: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var payload string
			if err := rows.Scan(&payload); err != nil {
				return nil, fmt.Errorf("scan replay evaluation: %w", err)
			}
			var evaluation ReplayEvaluation
			if err := json.Unmarshal([]byte(payload), &evaluation); err != nil {
				return nil, fmt.Errorf("decode replay evaluation: %w", err)
			}
			evaluations = append(evaluations, evaluation)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("list replay evaluations: %w", err)
		}
	} else {
		s.traceMu.Lock()
		for _, evaluation := range s.replayMemory {
			if traceID == "" || evaluation.TraceID == traceID {
				evaluations = append(evaluations, evaluation)
			}
		}
		s.traceMu.Unlock()
		sort.SliceStable(evaluations, func(i, j int) bool {
			if evaluations[i].CreatedAt.Equal(evaluations[j].CreatedAt) {
				return evaluations[i].ID > evaluations[j].ID
			}
			return evaluations[i].CreatedAt.After(evaluations[j].CreatedAt)
		})
		if len(evaluations) > limit {
			evaluations = evaluations[:limit]
		}
	}
	return evaluations, nil
}
