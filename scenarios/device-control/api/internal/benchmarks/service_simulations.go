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

var ErrSimulationNotFound = errors.New("simulation not found")

// RunSimulation executes a closed-loop deterministic simulation against the
// fixture models and persists the evaluation. Trace mode loads the stored
// trace first and never contacts a browser or device.
func (s *Service) RunSimulation(ctx context.Context, request SimulationRequest) (SimulationEvaluation, error) {
	var trace *ObservationTrace
	if traceID := strings.TrimSpace(request.TraceID); traceID != "" {
		stored, found, err := s.GetTrace(ctx, traceID)
		if err != nil {
			return SimulationEvaluation{}, err
		}
		if !found {
			return SimulationEvaluation{}, ErrTraceNotFound
		}
		trace = &stored
	}
	evaluation, err := EvaluateSimulation(ctx, s.Catalog, request, trace)
	if err != nil {
		return SimulationEvaluation{}, err
	}
	evaluation.ID = uuid.NewString()
	evaluation.CreatedAt = s.Now().UTC()
	payload, err := json.Marshal(evaluation)
	if err != nil {
		return SimulationEvaluation{}, fmt.Errorf("encode simulation evaluation: %w", err)
	}
	if s.DB != nil {
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO device_control_benchmark_simulations
			(id, fixture, created_at, simulation_json) VALUES (?, ?, ?, ?)`,
			evaluation.ID, evaluation.Fixture, evaluation.CreatedAt.UTC().Format(time.RFC3339Nano), string(payload)); err != nil {
			return SimulationEvaluation{}, fmt.Errorf("persist simulation evaluation: %w", err)
		}
		return evaluation, nil
	}
	s.traceMu.Lock()
	defer s.traceMu.Unlock()
	if s.simulationMemory == nil {
		s.simulationMemory = map[string]SimulationEvaluation{}
	}
	s.simulationMemory[evaluation.ID] = evaluation
	return evaluation, nil
}

// GetSimulation returns one persisted closed-loop simulation evaluation.
func (s *Service) GetSimulation(ctx context.Context, id string) (SimulationEvaluation, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return SimulationEvaluation{}, false, nil
	}
	if s.DB != nil {
		var payload string
		err := s.DB.QueryRowContext(ctx, `SELECT simulation_json FROM device_control_benchmark_simulations WHERE id = ?`, id).Scan(&payload)
		if errors.Is(err, sql.ErrNoRows) {
			return SimulationEvaluation{}, false, nil
		}
		if err != nil {
			return SimulationEvaluation{}, false, fmt.Errorf("read simulation evaluation: %w", err)
		}
		var evaluation SimulationEvaluation
		if err := json.Unmarshal([]byte(payload), &evaluation); err != nil {
			return SimulationEvaluation{}, false, fmt.Errorf("decode simulation evaluation: %w", err)
		}
		return evaluation, true, nil
	}
	s.traceMu.Lock()
	defer s.traceMu.Unlock()
	evaluation, ok := s.simulationMemory[id]
	return evaluation, ok, nil
}

// ListSimulations returns newest-first persisted simulations, optionally
// scoped to one fixture.
func (s *Service) ListSimulations(ctx context.Context, fixture string, limit int) ([]SimulationEvaluation, error) {
	limit = normalizedTraceLimit(limit)
	fixture = strings.TrimSpace(fixture)
	simulations := make([]SimulationEvaluation, 0)
	if s.DB != nil {
		query := `SELECT simulation_json FROM device_control_benchmark_simulations`
		args := []any{}
		if fixture != "" {
			query += ` WHERE fixture = ?`
			args = append(args, fixture)
		}
		query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
		args = append(args, limit)
		rows, err := s.DB.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("list simulation evaluations: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var payload string
			if err := rows.Scan(&payload); err != nil {
				return nil, fmt.Errorf("scan simulation evaluation: %w", err)
			}
			var evaluation SimulationEvaluation
			if err := json.Unmarshal([]byte(payload), &evaluation); err != nil {
				return nil, fmt.Errorf("decode simulation evaluation: %w", err)
			}
			simulations = append(simulations, evaluation)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("list simulation evaluations: %w", err)
		}
	} else {
		s.traceMu.Lock()
		for _, evaluation := range s.simulationMemory {
			if fixture == "" || evaluation.Fixture == fixture {
				simulations = append(simulations, evaluation)
			}
		}
		s.traceMu.Unlock()
		sort.SliceStable(simulations, func(i, j int) bool {
			if simulations[i].CreatedAt.Equal(simulations[j].CreatedAt) {
				return simulations[i].ID > simulations[j].ID
			}
			return simulations[i].CreatedAt.After(simulations[j].CreatedAt)
		})
		if len(simulations) > limit {
			simulations = simulations[:limit]
		}
	}
	return simulations, nil
}
