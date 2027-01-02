package benchmarks

import (
	"fmt"
	"math"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
)

// RuntimeFromController maps a benchmark-selected controller specification
// into the bounded agent-session runtime vocabulary. Only controllers of kind
// agent-session are deployable as live sessions; every option must be
// explicitly understood, so unknown options, wrong types, or out-of-vocabulary
// values fail closed instead of being silently ignored.
func RuntimeFromController(controller ControllerSpec) (routecapture.Runtime, error) {
	if controller.Kind != ControllerAgentSession {
		return routecapture.Runtime{}, fmt.Errorf(
			"%w: controller kind %q is not deployable to an agent session; only %q controllers carry agent runtime settings",
			routecapture.ErrRuntimeNotApplicable, controller.Kind, ControllerAgentSession,
		)
	}
	runtime := routecapture.Runtime{}
	for key, raw := range controller.Options {
		switch key {
		case "planning_mode":
			value, err := runtimeStringOption(key, raw)
			if err != nil {
				return routecapture.Runtime{}, err
			}
			runtime.PlanningMode = value
		case "observation_preference":
			value, err := runtimeStringOption(key, raw)
			if err != nil {
				return routecapture.Runtime{}, err
			}
			runtime.ObservationPreference = value
		case "inference_profile":
			value, err := runtimeStringOption(key, raw)
			if err != nil {
				return routecapture.Runtime{}, err
			}
			runtime.InferenceProfile = value
		case "max_iterations":
			value, err := runtimePositiveIntOption(key, raw)
			if err != nil {
				return routecapture.Runtime{}, err
			}
			runtime.MaxIterations = value
		case "max_duration_ms":
			value, err := runtimePositiveIntOption(key, raw)
			if err != nil {
				return routecapture.Runtime{}, err
			}
			runtime.MaxDurationMS = value
		case "planner_timeout_ms":
			value, err := runtimePositiveIntOption(key, raw)
			if err != nil {
				return routecapture.Runtime{}, err
			}
			runtime.PlannerTimeoutMS = value
		case "planner_max_output_tokens":
			value, err := runtimePositiveIntOption(key, raw)
			if err != nil {
				return routecapture.Runtime{}, err
			}
			runtime.PlannerMaxOutputTokens = value
		case "navigation_memory":
			value, err := runtimeStringOption(key, raw)
			if err != nil {
				return routecapture.Runtime{}, err
			}
			runtime.NavigationMemory = value
		case "model", "provider", "backend", "endpoint":
			return routecapture.Runtime{}, fmt.Errorf(
				"%w: controller option %q is not an agent-session runtime setting; ai-gateway owns provider and model selection",
				routecapture.ErrRuntimeNotApplicable, key,
			)
		case "graph":
			document, err := control.NormalizeLiveGraphDocument(raw)
			if err != nil {
				return routecapture.Runtime{}, fmt.Errorf(
					"%w: controller option %q is not a valid live agent graph: %v",
					routecapture.ErrRuntimeNotApplicable, key, err,
				)
			}
			runtime.Graph = document
		default:
			return routecapture.Runtime{}, fmt.Errorf(
				"%w: controller option %q is not an agent-session runtime setting",
				routecapture.ErrRuntimeNotApplicable, key,
			)
		}
	}
	normalized, err := routecapture.NormalizeRuntime(runtime)
	if err != nil {
		return routecapture.Runtime{}, err
	}
	return normalized, nil
}

func runtimeStringOption(key string, raw any) (string, error) {
	value, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("%w: controller option %q must be a string", routecapture.ErrRuntimeNotApplicable, key)
	}
	if strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("%w: controller option %q must not be empty", routecapture.ErrRuntimeNotApplicable, key)
	}
	return strings.TrimSpace(value), nil
}

func runtimePositiveIntOption(key string, raw any) (int, error) {
	var value int
	switch typed := raw.(type) {
	case int:
		value = typed
	case int64:
		if int64(int(typed)) != typed {
			return 0, fmt.Errorf("%w: controller option %q is out of range", routecapture.ErrRuntimeNotApplicable, key)
		}
		value = int(typed)
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || math.Trunc(typed) != typed || typed > math.MaxInt32 || typed < math.MinInt32 {
			return 0, fmt.Errorf("%w: controller option %q must be an integer", routecapture.ErrRuntimeNotApplicable, key)
		}
		value = int(typed)
	default:
		return 0, fmt.Errorf("%w: controller option %q must be an integer", routecapture.ErrRuntimeNotApplicable, key)
	}
	if value <= 0 {
		return 0, fmt.Errorf("%w: controller option %q must be positive", routecapture.ErrRuntimeNotApplicable, key)
	}
	return value, nil
}

// annotateRouteDecisionRuntime makes the selected controller's deployability
// to a live agent session queryable alongside every route decision. A
// benchmark-only controller remains valid evidence for benchmark execution;
// the annotation states why a live session cannot reuse it.
func annotateRouteDecisionRuntime(decision *RoutePolicyDecision) {
	if decision == nil || !decision.Routed || decision.Selected == nil {
		return
	}
	runtime, err := RuntimeFromController(*decision.Selected)
	if err != nil {
		decision.Runtime = nil
		decision.RuntimeError = err.Error()
		return
	}
	decision.Runtime = &runtime
	decision.RuntimeError = ""
}
