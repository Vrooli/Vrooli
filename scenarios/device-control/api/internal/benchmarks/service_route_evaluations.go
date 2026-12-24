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

// RunRouteEvaluation evaluates declared router policies against held-out
// experiment evidence and persists the result. Held-out experiments matching
// the task set's holdout selector are never used to fit a policy.
func (s *Service) RunRouteEvaluation(ctx context.Context, request RouteEvaluationRequest) (RouteEvaluation, error) {
	experiments, err := s.listAllExperiments(ctx)
	if err != nil {
		return RouteEvaluation{}, fmt.Errorf("read stored experiment evidence: %w", err)
	}
	evaluation, err := EvaluateRoutes(s.Catalog, experiments, request)
	if err != nil {
		return RouteEvaluation{}, err
	}
	evaluation.ID = uuid.NewString()
	evaluation.EvaluatedAt = s.Now().UTC()
	payload, err := json.Marshal(evaluation)
	if err != nil {
		return RouteEvaluation{}, fmt.Errorf("encode route evaluation: %w", err)
	}
	if s.DB != nil {
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO device_control_benchmark_route_evaluations
			(id, task_set_id, created_at, evaluation_json) VALUES (?, ?, ?, ?)`,
			evaluation.ID, evaluation.TaskSetID, evaluation.EvaluatedAt.UTC().Format(time.RFC3339Nano), string(payload)); err != nil {
			return RouteEvaluation{}, fmt.Errorf("persist route evaluation: %w", err)
		}
		return evaluation, nil
	}
	s.traceMu.Lock()
	defer s.traceMu.Unlock()
	if s.routeEvaluationMemory == nil {
		s.routeEvaluationMemory = map[string]RouteEvaluation{}
	}
	s.routeEvaluationMemory[evaluation.ID] = evaluation
	return evaluation, nil
}

// GetRouteEvaluation returns one persisted router-gap evaluation.
func (s *Service) GetRouteEvaluation(ctx context.Context, id string) (RouteEvaluation, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return RouteEvaluation{}, false, nil
	}
	if s.DB != nil {
		var payload string
		err := s.DB.QueryRowContext(ctx, `SELECT evaluation_json FROM device_control_benchmark_route_evaluations WHERE id = ?`, id).Scan(&payload)
		if errors.Is(err, sql.ErrNoRows) {
			return RouteEvaluation{}, false, nil
		}
		if err != nil {
			return RouteEvaluation{}, false, fmt.Errorf("read route evaluation: %w", err)
		}
		var evaluation RouteEvaluation
		if err := json.Unmarshal([]byte(payload), &evaluation); err != nil {
			return RouteEvaluation{}, false, fmt.Errorf("decode route evaluation: %w", err)
		}
		return evaluation, true, nil
	}
	s.traceMu.Lock()
	defer s.traceMu.Unlock()
	evaluation, ok := s.routeEvaluationMemory[id]
	return evaluation, ok, nil
}

// ListRouteEvaluations returns newest-first persisted router evaluations,
// optionally scoped to one task set.
func (s *Service) ListRouteEvaluations(ctx context.Context, taskSetID string, limit int) ([]RouteEvaluation, error) {
	limit = normalizedTraceLimit(limit)
	taskSetID = strings.TrimSpace(taskSetID)
	evaluations := make([]RouteEvaluation, 0)
	if s.DB != nil {
		query := `SELECT evaluation_json FROM device_control_benchmark_route_evaluations`
		args := []any{}
		if taskSetID != "" {
			query += ` WHERE task_set_id = ?`
			args = append(args, taskSetID)
		}
		query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
		args = append(args, limit)
		rows, err := s.DB.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("list route evaluations: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var payload string
			if err := rows.Scan(&payload); err != nil {
				return nil, fmt.Errorf("scan route evaluation: %w", err)
			}
			var evaluation RouteEvaluation
			if err := json.Unmarshal([]byte(payload), &evaluation); err != nil {
				return nil, fmt.Errorf("decode route evaluation: %w", err)
			}
			evaluations = append(evaluations, evaluation)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("list route evaluations: %w", err)
		}
		return evaluations, nil
	}
	s.traceMu.Lock()
	for _, evaluation := range s.routeEvaluationMemory {
		if taskSetID == "" || evaluation.TaskSetID == taskSetID {
			evaluations = append(evaluations, evaluation)
		}
	}
	s.traceMu.Unlock()
	sort.SliceStable(evaluations, func(i, j int) bool {
		if evaluations[i].EvaluatedAt.Equal(evaluations[j].EvaluatedAt) {
			return evaluations[i].ID > evaluations[j].ID
		}
		return evaluations[i].EvaluatedAt.After(evaluations[j].EvaluatedAt)
	})
	if len(evaluations) > limit {
		evaluations = evaluations[:limit]
	}
	return evaluations, nil
}
