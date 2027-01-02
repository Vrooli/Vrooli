package flows

import (
	"context"
	"fmt"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/agentgraph"
)

const (
	AgentNavigationMemoryAuto     = "auto"
	AgentNavigationMemoryDisabled = "disabled"

	minPlannerTimeoutMS       = 100
	maxPlannerTimeoutMS       = 120000
	minPlannerMaxOutputTokens = 8
	maxPlannerMaxOutputTokens = 4096
)

// AgentRuntimeOptions are the per-run planner and navigation-memory settings a
// caller or benchmark-selected runtime may supply. They are carried on the
// context for one bounded run so shared planner/control objects stay immutable
// and concurrent sessions cannot leak settings into each other.
type AgentRuntimeOptions struct {
	PlannerTimeoutMS       int
	PlannerMaxOutputTokens int
	NavigationMemory       string
	InferenceProfile       string
	GraphSpec              *agentgraph.Spec
}

// NormalizeAgentRuntimeOptions validates the bounded runtime vocabulary.
// Zero planner limits select the configured planner defaults.
func NormalizeAgentRuntimeOptions(options AgentRuntimeOptions) (AgentRuntimeOptions, error) {
	normalized := AgentRuntimeOptions{
		PlannerTimeoutMS:       options.PlannerTimeoutMS,
		PlannerMaxOutputTokens: options.PlannerMaxOutputTokens,
		NavigationMemory:       strings.ToLower(strings.TrimSpace(options.NavigationMemory)),
		InferenceProfile:       options.InferenceProfile,
		GraphSpec:              options.GraphSpec,
	}
	if normalized.PlannerTimeoutMS != 0 && (normalized.PlannerTimeoutMS < minPlannerTimeoutMS || normalized.PlannerTimeoutMS > maxPlannerTimeoutMS) {
		return AgentRuntimeOptions{}, fmt.Errorf("planner timeout must be between %d and %d ms", minPlannerTimeoutMS, maxPlannerTimeoutMS)
	}
	if normalized.PlannerMaxOutputTokens != 0 && (normalized.PlannerMaxOutputTokens < minPlannerMaxOutputTokens || normalized.PlannerMaxOutputTokens > maxPlannerMaxOutputTokens) {
		return AgentRuntimeOptions{}, fmt.Errorf("planner max output tokens must be between %d and %d", minPlannerMaxOutputTokens, maxPlannerMaxOutputTokens)
	}
	switch normalized.NavigationMemory {
	case "", AgentNavigationMemoryAuto, AgentNavigationMemoryDisabled:
	default:
		return AgentRuntimeOptions{}, fmt.Errorf("navigation_memory must be auto or disabled")
	}
	profile, err := NormalizeInferenceProfile(normalized.InferenceProfile)
	if err != nil {
		return AgentRuntimeOptions{}, err
	}
	normalized.InferenceProfile = profile
	return normalized, nil
}

type agentRuntimeOptionsKey struct{}

// WithAgentRuntimeOptions validates and attaches one run's runtime options.
func WithAgentRuntimeOptions(ctx context.Context, options AgentRuntimeOptions) (context.Context, error) {
	normalized, err := NormalizeAgentRuntimeOptions(options)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, agentRuntimeOptionsKey{}, normalized), nil
}

// AgentRuntimeOptionsFromContext returns the normalized options attached to a
// run, or zero values when the caller did not supply overrides.
func AgentRuntimeOptionsFromContext(ctx context.Context) AgentRuntimeOptions {
	if ctx == nil {
		return AgentRuntimeOptions{}
	}
	options, _ := ctx.Value(agentRuntimeOptionsKey{}).(AgentRuntimeOptions)
	return options
}
