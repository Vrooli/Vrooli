package benchmarks

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
)

// RoutePolicyRequest asks a declared deployable router policy to choose a
// configuration for one benchmark and target task context from stored
// training evidence. When TaskSetID is set, that task set's train selector is
// required, its holdout selector is excluded, and its strip_context_keys are
// applied; otherwise all stored evidence is eligible unless inline strip keys
// are provided.
type RoutePolicyRequest struct {
	Policy           RoutePolicySpec   `json:"policy"`
	Context          map[string]string `json:"context,omitempty"`
	Constraints      RouteConstraints  `json:"constraints,omitempty"`
	TaskSetID        string            `json:"task_set_id,omitempty"`
	StripContextKeys []string          `json:"strip_context_keys,omitempty"`
}

// RoutePolicyDecision is a deployable policy's selection for one task context.
// Routed is false when no training configuration satisfies the policy and hard
// constraints; that is an honest answer, not an error.
type RoutePolicyDecision struct {
	DecisionID        string                `json:"decision_id,omitempty"`
	BenchmarkID       string                `json:"benchmark_id"`
	Metric            Metric                `json:"metric"`
	Policy            RoutePolicySpec       `json:"policy"`
	PolicyID          string                `json:"policy_id"`
	TaskSetID         string                `json:"task_set_id,omitempty"`
	Context           map[string]string     `json:"context,omitempty"`
	StripContextKeys  []string              `json:"strip_context_keys,omitempty"`
	Constraints       RouteConstraints      `json:"constraints,omitempty"`
	Routed            bool                  `json:"routed"`
	Selected          *ControllerSpec       `json:"selected,omitempty"`
	SelectedConfigKey string                `json:"selected_config_key,omitempty"`
	SelectionSource   string                `json:"selection_source,omitempty"`
	RuleIndex         *int                  `json:"rule_index,omitempty"`
	Evidence          *ConfigRecommendation `json:"evidence,omitempty"`
	Model             *RouterModel          `json:"model,omitempty"`
	Runtime           *routecapture.Runtime `json:"runtime,omitempty"`
	RuntimeError      string                `json:"runtime_error,omitempty"`
	Reason            string                `json:"reason"`
	EvaluatedAt       time.Time             `json:"evaluated_at"`
}

// RouteWithPolicy resolves a deployable policy to a configuration using
// stored training evidence. The oracle policy is refused because it depends
// on held-out outcomes and cannot route a new task.
func RouteWithPolicy(catalog Catalog, experiments []Experiment, benchmarkID string, request RoutePolicyRequest) (RoutePolicyDecision, error) {
	return routeWithPolicy(catalog, experiments, nil, benchmarkID, request)
}

// routeWithPolicy is the shared runtime path with optional online feedback
// evidence. Successful measured feedback joins training evidence for this
// benchmark after the same task-set train/holdout isolation rules; failures
// remain in the adaptive state and regret stream.
func routeWithPolicy(catalog Catalog, experiments []Experiment, feedback []RouteFeedback, benchmarkID string, request RoutePolicyRequest) (RoutePolicyDecision, error) {
	item, ok := catalog.Benchmark(benchmarkID)
	if !ok {
		return RoutePolicyDecision{}, fmt.Errorf("unknown benchmark %q", benchmarkID)
	}
	policy, err := normalizeRoutePolicySpec(request.Policy)
	if err != nil {
		return RoutePolicyDecision{}, err
	}
	if !routePolicyDeployable(policy.Kind) {
		return RoutePolicyDecision{}, fmt.Errorf("route policy %q is not deployable; use it only for held-out evaluation", policy.EffectiveID())
	}
	contextMap, err := normalizeContextMap(request.Context)
	if err != nil {
		return RoutePolicyDecision{}, fmt.Errorf("route policy context: %w", err)
	}
	if err := ValidateRouteConstraints(request.Constraints); err != nil {
		return RoutePolicyDecision{}, err
	}
	if len(request.Constraints.Context) > 0 {
		return RoutePolicyDecision{}, fmt.Errorf("route policy constraints must not include context; pass the target context separately")
	}
	constraints := request.Constraints
	constraints.Context = nil
	decision := RoutePolicyDecision{
		BenchmarkID: benchmarkID, Metric: item.Metric,
		Policy: policy, PolicyID: policy.EffectiveID(),
		TaskSetID: strings.TrimSpace(request.TaskSetID),
		Context:   copyStringMap(contextMap), Constraints: constraints,
	}
	scope := routeTrainingScope{}
	if taskSetID := strings.TrimSpace(request.TaskSetID); taskSetID != "" {
		if len(request.StripContextKeys) > 0 {
			return RoutePolicyDecision{}, fmt.Errorf("task_set_id cannot be combined with inline strip_context_keys")
		}
		taskSet, ok := catalog.TaskSet(taskSetID)
		if !ok {
			return RoutePolicyDecision{}, fmt.Errorf("unknown task set %q", taskSetID)
		}
		if len(taskSet.Benchmarks) > 0 {
			allowed := false
			for _, id := range taskSet.Benchmarks {
				if strings.TrimSpace(id) == benchmarkID {
					allowed = true
					break
				}
			}
			if !allowed {
				return RoutePolicyDecision{}, fmt.Errorf("benchmark %q is not part of task set %q", benchmarkID, taskSetID)
			}
		}
		if scope.holdout, err = normalizeContextMap(taskSet.Holdout); err != nil {
			return RoutePolicyDecision{}, fmt.Errorf("task set %q holdout selector: %w", taskSetID, err)
		}
		if scope.train, err = normalizeContextMap(taskSet.Train); err != nil {
			return RoutePolicyDecision{}, fmt.Errorf("task set %q train selector: %w", taskSetID, err)
		}
		if scope.stripKeys, err = normalizeStripContextKeys(taskSet.StripContextKeys); err != nil {
			return RoutePolicyDecision{}, fmt.Errorf("task set %q strip_context_keys: %w", taskSetID, err)
		}
	} else {
		if scope.stripKeys, err = normalizeStripContextKeys(request.StripContextKeys); err != nil {
			return RoutePolicyDecision{}, fmt.Errorf("strip_context_keys: %w", err)
		}
	}
	if decision.TaskSetID == "" {
		decision.StripContextKeys = append([]string(nil), scope.stripKeys...)
	}
	needed := map[string]bool{benchmarkID: true}
	trainingExperiments := append([]Experiment{}, experiments...)
	trainingExperiments = append(trainingExperiments,
		routeFeedbackExperiments(feedback, benchmarkID, decision.TaskSetID, scope)...)
	training, _, err := buildRouteTrainingEvidence(catalog, trainingExperiments, needed, scope)
	if err != nil {
		return RoutePolicyDecision{}, err
	}
	task := routeEvalTask{
		BenchmarkID: benchmarkID, Context: contextMap,
		Sig: routeTaskSignature(contextMap),
		Recommendation: Recommendation{
			BenchmarkID: benchmarkID, Metric: item.Metric,
		},
	}
	selector := newRoutePolicySelector(policy, training, constraints)
	selection := selector.selectForTask(task)
	if selection.ConfigKey == "" {
		decision.Reason = selection.Reason
		decision.SelectionSource = selection.Source
		if selector.models != nil {
			decision.Model = selector.models[benchmarkID]
		}
		return decision, nil
	}
	if selector.models != nil {
		decision.Model = selector.models[benchmarkID]
	}
	controller := selection.Controller
	decision.Routed = true
	decision.Selected = &controller
	decision.SelectedConfigKey = selection.ConfigKey
	decision.SelectionSource = selection.Source
	decision.RuleIndex = selection.RuleIndex
	if evidence, found := findTrainingConfig(training, benchmarkID, selection.ConfigKey); found {
		evidenceCopy := evidence
		decision.Evidence = &evidenceCopy
		if evidenceCopy.MetricMedian != nil {
			decision.Reason = fmt.Sprintf("selected %s via %s (training median %.2f %s, %d trial(s))", selection.ConfigKey, selection.Source, *evidenceCopy.MetricMedian, item.Metric.Unit, evidenceCopy.Trials)
		}
	}
	if decision.Reason == "" {
		decision.Reason = fmt.Sprintf("selected %s via %s", selection.ConfigKey, selection.Source)
	}
	return decision, nil
}

// RouteUsingPolicy applies a deployable router policy to stored experiment
// evidence and stamps the decision time.
func (s *Service) RouteUsingPolicy(ctx context.Context, benchmarkID string, request RoutePolicyRequest) (RoutePolicyDecision, error) {
	if _, ok := s.Catalog.Benchmark(benchmarkID); !ok {
		return RoutePolicyDecision{}, fmt.Errorf("unknown benchmark %q", benchmarkID)
	}
	experiments, err := s.listAllExperiments(ctx)
	if err != nil {
		return RoutePolicyDecision{}, fmt.Errorf("read stored experiment evidence: %w", err)
	}
	feedback, err := s.listAllRouteFeedback(ctx)
	if err != nil {
		return RoutePolicyDecision{}, fmt.Errorf("read stored route feedback: %w", err)
	}
	decision, err := routeWithPolicy(s.Catalog, experiments, feedback, benchmarkID, request)
	if err != nil {
		return RoutePolicyDecision{}, err
	}
	decision.DecisionID = uuid.NewString()
	decision.EvaluatedAt = s.Now().UTC()
	annotateRouteDecisionRuntime(&decision)
	if err := s.persistRouteDecision(ctx, decision); err != nil {
		return RoutePolicyDecision{}, err
	}
	return decision, nil
}
