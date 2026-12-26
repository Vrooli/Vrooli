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

func routeFeedbackStateKey(benchmarkID, policyID, taskSetID string) string {
	return strings.TrimSpace(benchmarkID) + "\x00" + strings.TrimSpace(policyID) + "\x00" + strings.TrimSpace(taskSetID)
}

// persistRouteDecision stores every runtime route-policy decision so feedback
// can reference exactly what was chosen. Decisions are immutable audit rows.
func (s *Service) persistRouteDecision(ctx context.Context, decision RoutePolicyDecision) error {
	if strings.TrimSpace(decision.DecisionID) == "" {
		return fmt.Errorf("route decision id is required")
	}
	payload, err := json.Marshal(decision)
	if err != nil {
		return fmt.Errorf("encode route decision: %w", err)
	}
	if s.DB != nil {
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO device_control_benchmark_route_decisions
			(id, benchmark_id, policy_id, created_at, decision_json) VALUES (?, ?, ?, ?, ?)`,
			decision.DecisionID, decision.BenchmarkID, decision.PolicyID,
			decision.EvaluatedAt.UTC().Format(time.RFC3339Nano), string(payload)); err != nil {
			return fmt.Errorf("persist route decision: %w", err)
		}
		return nil
	}
	s.traceMu.Lock()
	defer s.traceMu.Unlock()
	if s.routeDecisionMemory == nil {
		s.routeDecisionMemory = map[string]RoutePolicyDecision{}
	}
	s.routeDecisionMemory[decision.DecisionID] = decision
	return nil
}

// GetRouteDecision returns one persisted runtime routing decision.
func (s *Service) GetRouteDecision(ctx context.Context, id string) (RoutePolicyDecision, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return RoutePolicyDecision{}, false, nil
	}
	if s.DB != nil {
		var payload string
		err := s.DB.QueryRowContext(ctx, `SELECT decision_json FROM device_control_benchmark_route_decisions WHERE id = ?`, id).Scan(&payload)
		if errors.Is(err, sql.ErrNoRows) {
			return RoutePolicyDecision{}, false, nil
		}
		if err != nil {
			return RoutePolicyDecision{}, false, fmt.Errorf("read route decision: %w", err)
		}
		var decision RoutePolicyDecision
		if err := json.Unmarshal([]byte(payload), &decision); err != nil {
			return RoutePolicyDecision{}, false, fmt.Errorf("decode route decision: %w", err)
		}
		annotateRouteDecisionRuntime(&decision)
		return decision, true, nil
	}
	s.traceMu.Lock()
	defer s.traceMu.Unlock()
	decision, ok := s.routeDecisionMemory[id]
	annotateRouteDecisionRuntime(&decision)
	return decision, ok, nil
}

// ListRouteDecisions returns newest-first persisted runtime decisions, scoped
// optionally by benchmark and policy id.
func (s *Service) ListRouteDecisions(ctx context.Context, benchmarkID, policyID string, limit int) ([]RoutePolicyDecision, error) {
	limit = normalizedTraceLimit(limit)
	benchmarkID = strings.TrimSpace(benchmarkID)
	policyID = strings.TrimSpace(policyID)
	decisions := make([]RoutePolicyDecision, 0)
	if s.DB != nil {
		query := `SELECT decision_json FROM device_control_benchmark_route_decisions`
		clauses := []string{}
		args := []any{}
		if benchmarkID != "" {
			clauses = append(clauses, `benchmark_id = ?`)
			args = append(args, benchmarkID)
		}
		if policyID != "" {
			clauses = append(clauses, `policy_id = ?`)
			args = append(args, policyID)
		}
		if len(clauses) > 0 {
			query += ` WHERE ` + strings.Join(clauses, ` AND `)
		}
		query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
		args = append(args, limit)
		rows, err := s.DB.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("list route decisions: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var payload string
			if err := rows.Scan(&payload); err != nil {
				return nil, fmt.Errorf("scan route decision: %w", err)
			}
			var decision RoutePolicyDecision
			if err := json.Unmarshal([]byte(payload), &decision); err != nil {
				return nil, fmt.Errorf("decode route decision: %w", err)
			}
			annotateRouteDecisionRuntime(&decision)
			decisions = append(decisions, decision)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("list route decisions: %w", err)
		}
		return decisions, nil
	}
	s.traceMu.Lock()
	for _, decision := range s.routeDecisionMemory {
		if benchmarkID != "" && decision.BenchmarkID != benchmarkID {
			continue
		}
		if policyID != "" && decision.PolicyID != policyID {
			continue
		}
		decisions = append(decisions, decision)
	}
	s.traceMu.Unlock()
	for i := range decisions {
		annotateRouteDecisionRuntime(&decisions[i])
	}
	sort.SliceStable(decisions, func(i, j int) bool {
		if decisions[i].EvaluatedAt.Equal(decisions[j].EvaluatedAt) {
			return decisions[i].DecisionID > decisions[j].DecisionID
		}
		return decisions[i].EvaluatedAt.After(decisions[j].EvaluatedAt)
	})
	if len(decisions) > limit {
		decisions = decisions[:limit]
	}
	return decisions, nil
}

func (s *Service) persistRouteFeedback(ctx context.Context, feedback RouteFeedback) error {
	persisted := feedback
	persisted.Summary = nil
	payload, err := json.Marshal(persisted)
	if err != nil {
		return fmt.Errorf("encode route feedback: %w", err)
	}
	if s.DB != nil {
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO device_control_benchmark_route_feedback
			(id, benchmark_id, policy_id, task_set_id, decision_id, created_at, feedback_json)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			feedback.ID, feedback.BenchmarkID, feedback.PolicyID, feedback.TaskSetID,
			feedback.DecisionID, feedback.RecordedAt.UTC().Format(time.RFC3339Nano), string(payload)); err != nil {
			return fmt.Errorf("persist route feedback: %w", err)
		}
		return nil
	}
	s.traceMu.Lock()
	defer s.traceMu.Unlock()
	if s.routeFeedbackMemory == nil {
		s.routeFeedbackMemory = map[string]RouteFeedback{}
	}
	s.routeFeedbackMemory[feedback.ID] = persisted
	return nil
}

// GetRouteFeedback returns one persisted live routing outcome.
func (s *Service) GetRouteFeedback(ctx context.Context, id string) (RouteFeedback, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return RouteFeedback{}, false, nil
	}
	if s.DB != nil {
		var payload string
		err := s.DB.QueryRowContext(ctx, `SELECT feedback_json FROM device_control_benchmark_route_feedback WHERE id = ?`, id).Scan(&payload)
		if errors.Is(err, sql.ErrNoRows) {
			return RouteFeedback{}, false, nil
		}
		if err != nil {
			return RouteFeedback{}, false, fmt.Errorf("read route feedback: %w", err)
		}
		var feedback RouteFeedback
		if err := json.Unmarshal([]byte(payload), &feedback); err != nil {
			return RouteFeedback{}, false, fmt.Errorf("decode route feedback: %w", err)
		}
		return feedback, true, nil
	}
	s.traceMu.Lock()
	defer s.traceMu.Unlock()
	feedback, ok := s.routeFeedbackMemory[id]
	return feedback, ok, nil
}

// ListRouteFeedback returns newest-first feedback, optionally filtered by
// benchmark, policy id and task set.
func (s *Service) ListRouteFeedback(ctx context.Context, filter RouteFeedbackFilter) ([]RouteFeedback, error) {
	limit := normalizedTraceLimit(filter.Limit)
	benchmarkID := strings.TrimSpace(filter.BenchmarkID)
	policyID := strings.TrimSpace(filter.PolicyID)
	taskSetID := strings.TrimSpace(filter.TaskSetID)
	feedback := make([]RouteFeedback, 0)
	if s.DB != nil {
		query := `SELECT feedback_json FROM device_control_benchmark_route_feedback`
		clauses := []string{}
		args := []any{}
		if benchmarkID != "" {
			clauses = append(clauses, `benchmark_id = ?`)
			args = append(args, benchmarkID)
		}
		if policyID != "" {
			clauses = append(clauses, `policy_id = ?`)
			args = append(args, policyID)
		}
		if taskSetID != "" {
			clauses = append(clauses, `task_set_id = ?`)
			args = append(args, taskSetID)
		}
		if len(clauses) > 0 {
			query += ` WHERE ` + strings.Join(clauses, ` AND `)
		}
		query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
		args = append(args, limit)
		rows, err := s.DB.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("list route feedback: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var payload string
			if err := rows.Scan(&payload); err != nil {
				return nil, fmt.Errorf("scan route feedback: %w", err)
			}
			var item RouteFeedback
			if err := json.Unmarshal([]byte(payload), &item); err != nil {
				return nil, fmt.Errorf("decode route feedback: %w", err)
			}
			feedback = append(feedback, item)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("list route feedback: %w", err)
		}
		return feedback, nil
	}
	s.traceMu.Lock()
	for _, item := range s.routeFeedbackMemory {
		if benchmarkID != "" && item.BenchmarkID != benchmarkID {
			continue
		}
		if policyID != "" && item.PolicyID != policyID {
			continue
		}
		if taskSetID != "" && item.TaskSetID != taskSetID {
			continue
		}
		feedback = append(feedback, item)
	}
	s.traceMu.Unlock()
	sort.SliceStable(feedback, func(i, j int) bool {
		if feedback[i].RecordedAt.Equal(feedback[j].RecordedAt) {
			return feedback[i].ID > feedback[j].ID
		}
		return feedback[i].RecordedAt.After(feedback[j].RecordedAt)
	})
	if len(feedback) > limit {
		feedback = feedback[:limit]
	}
	return feedback, nil
}

func (s *Service) listAllRouteFeedback(ctx context.Context) ([]RouteFeedback, error) {
	feedback := make([]RouteFeedback, 0)
	if s.DB != nil {
		rows, err := s.DB.QueryContext(ctx, `SELECT feedback_json FROM device_control_benchmark_route_feedback ORDER BY created_at ASC, id ASC`)
		if err != nil {
			return nil, fmt.Errorf("list route feedback: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var payload string
			if err := rows.Scan(&payload); err != nil {
				return nil, fmt.Errorf("scan route feedback: %w", err)
			}
			var item RouteFeedback
			if err := json.Unmarshal([]byte(payload), &item); err != nil {
				return nil, fmt.Errorf("decode route feedback: %w", err)
			}
			feedback = append(feedback, item)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("list route feedback: %w", err)
		}
		return feedback, nil
	}
	s.traceMu.Lock()
	for _, item := range s.routeFeedbackMemory {
		feedback = append(feedback, item)
	}
	s.traceMu.Unlock()
	sort.SliceStable(feedback, func(i, j int) bool {
		if feedback[i].RecordedAt.Equal(feedback[j].RecordedAt) {
			return feedback[i].ID < feedback[j].ID
		}
		return feedback[i].RecordedAt.Before(feedback[j].RecordedAt)
	})
	return feedback, nil
}

// RecordRouteFeedback attaches a live outcome to a persisted route decision,
// derives selection reward/regret against all known evidence, refits learned
// router models with the outcome included, and persists the evolved state.
func (s *Service) RecordRouteFeedback(ctx context.Context, request RouteFeedbackRequest) (RouteFeedback, error) {
	decisionID := strings.TrimSpace(request.DecisionID)
	if decisionID == "" {
		return RouteFeedback{}, fmt.Errorf("decision_id is required")
	}
	success, metric, err := validateRouteFeedbackRequest(request)
	if err != nil {
		return RouteFeedback{}, err
	}
	decision, found, err := s.GetRouteDecision(ctx, decisionID)
	if err != nil {
		return RouteFeedback{}, err
	}
	if !found {
		return RouteFeedback{}, fmt.Errorf("%w: %q", ErrRouteDecisionNotFound, decisionID)
	}
	if !decision.Routed || decision.Selected == nil || strings.TrimSpace(decision.SelectedConfigKey) == "" {
		return RouteFeedback{}, fmt.Errorf("route decision %q did not select a configuration", decisionID)
	}
	experiments, err := s.listAllExperiments(ctx)
	if err != nil {
		return RouteFeedback{}, fmt.Errorf("read stored experiment evidence: %w", err)
	}
	existing, err := s.listAllRouteFeedback(ctx)
	if err != nil {
		return RouteFeedback{}, fmt.Errorf("read route feedback: %w", err)
	}
	source := strings.TrimSpace(request.Source)
	sourceID := strings.TrimSpace(request.SourceID)
	if source != "" || sourceID != "" {
		for _, item := range existing {
			if item.DecisionID == decisionID && item.Source == source && item.SourceID == sourceID {
				summary := summarizeRouteFeedback(existing, defaultRouteFeedbackDriftWindow)
				item.Summary = &summary
				return item, nil
			}
		}
	}
	version := 1
	taskSetID := strings.TrimSpace(decision.TaskSetID)
	for _, item := range existing {
		if routeFeedbackStateKey(item.BenchmarkID, item.PolicyID, item.TaskSetID) ==
			routeFeedbackStateKey(decision.BenchmarkID, decision.PolicyID, taskSetID) {
			version++
		}
	}
	selected := *decision.Selected
	feedback := RouteFeedback{
		ID: uuid.NewString(), DecisionID: decisionID,
		BenchmarkID: decision.BenchmarkID, BenchmarkMetric: decision.Metric,
		Policy: decision.Policy, PolicyID: decision.PolicyID,
		TaskSetID: taskSetID, Context: copyStringMap(decision.Context),
		Constraints: decision.Constraints, SelectedConfigKey: decision.SelectedConfigKey,
		Selected: &selected, ObservedMetric: metric, Success: success,
		WallMS: request.WallMS, Actions: request.Actions,
		CostMicros: request.CostMicros, InferenceCalls: request.InferenceCalls,
		InputTokens: request.InputTokens, OutputTokens: request.OutputTokens,
		ModelVersion: version, RecordedAt: s.Now().UTC(), Note: strings.TrimSpace(request.Note),
		Source: source, SourceID: sourceID,
	}
	if err := evaluateRouteFeedbackOutcome(s.Catalog, experiments, existing, &feedback); err != nil {
		return RouteFeedback{}, err
	}
	allFeedback := append(append([]RouteFeedback{}, existing...), feedback)
	if routePolicyLearned(decision.Policy.Kind) {
		routeRequest := RoutePolicyRequest{
			Policy: decision.Policy, Context: decision.Context,
			Constraints: decision.Constraints, TaskSetID: taskSetID,
		}
		if taskSetID == "" {
			routeRequest.StripContextKeys = append([]string(nil), decision.StripContextKeys...)
		}
		updated, routeErr := routeWithPolicy(s.Catalog, experiments, allFeedback, decision.BenchmarkID, routeRequest)
		if routeErr != nil {
			return RouteFeedback{}, fmt.Errorf("update learned router model: %w", routeErr)
		}
		feedback.Model = updated.Model
	}
	if err := s.persistRouteFeedback(ctx, feedback); err != nil {
		return RouteFeedback{}, err
	}
	summary := summarizeRouteFeedback(allFeedback, defaultRouteFeedbackDriftWindow)
	feedback.Summary = &summary
	return feedback, nil
}

// RouterState returns adaptive summaries grouped by (benchmark, policy id,
// task set) over the live feedback stream.
func (s *Service) RouterState(ctx context.Context, query RouteFeedbackStateQuery) ([]RouteFeedbackSummary, error) {
	window, err := normalizeRouteFeedbackDriftWindow(query.DriftWindow)
	if err != nil {
		return nil, err
	}
	feedback, err := s.listAllRouteFeedback(ctx)
	if err != nil {
		return nil, err
	}
	benchmarkID := strings.TrimSpace(query.BenchmarkID)
	policyID := strings.TrimSpace(query.PolicyID)
	taskSetID := strings.TrimSpace(query.TaskSetID)
	groups := map[string][]RouteFeedback{}
	for _, item := range feedback {
		if benchmarkID != "" && item.BenchmarkID != benchmarkID {
			continue
		}
		if policyID != "" && item.PolicyID != policyID {
			continue
		}
		if taskSetID != "" && item.TaskSetID != taskSetID {
			continue
		}
		key := routeFeedbackStateKey(item.BenchmarkID, item.PolicyID, item.TaskSetID)
		groups[key] = append(groups[key], item)
	}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	summaries := make([]RouteFeedbackSummary, 0, len(keys))
	for _, key := range keys {
		summaries = append(summaries, summarizeRouteFeedback(groups[key], window))
	}
	sort.SliceStable(summaries, func(i, j int) bool {
		if summaries[i].LastObservedAt != nil && summaries[j].LastObservedAt != nil && !summaries[i].LastObservedAt.Equal(*summaries[j].LastObservedAt) {
			return summaries[i].LastObservedAt.After(*summaries[j].LastObservedAt)
		}
		if summaries[i].BenchmarkID != summaries[j].BenchmarkID {
			return summaries[i].BenchmarkID < summaries[j].BenchmarkID
		}
		if summaries[i].PolicyID != summaries[j].PolicyID {
			return summaries[i].PolicyID < summaries[j].PolicyID
		}
		return summaries[i].TaskSetID < summaries[j].TaskSetID
	})
	return summaries, nil
}
