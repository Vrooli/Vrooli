// Package routecapture defines the narrow contract between live executions
// (flows and interactive agent sessions) and the benchmark router feedback
// owner. It carries only routing lineage and measured outcome facts; scoring,
// persistence, model refit and regret stay with the benchmark service.
package routecapture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

const MaxNoteLength = 2000

var (
	ErrCaptureUnavailable   = errors.New("route capture is not configured")
	ErrDecisionNotFound     = errors.New("route decision not found")
	ErrDecisionNotRouted    = errors.New("route decision did not select a configuration")
	ErrInvalidRequest       = errors.New("invalid route capture request")
	ErrRuntimeUnavailable   = errors.New("route runtime resolution is not configured")
	ErrRuntimeNotApplicable = errors.New("route decision configuration cannot be applied to a live agent session")
	ErrRuntimeConflict      = errors.New("route decision runtime conflicts with explicit run settings")
)

const (
	PlanningModeAutomatic = "automatic"
	PlanningModeDirect    = "direct"
	PlanningModeDecision  = "decide_accurate_controller"

	ObservationSemanticFirst = "semantic-first"
	ObservationImageFirst    = "image-first"
	ObservationSemanticOnly  = "semantic-only"
	ObservationImageOnly     = "image-only"

	NavigationMemoryAuto     = "auto"
	NavigationMemoryDisabled = "disabled"

	InferenceProfileLocalOnly    = "local-only"
	InferenceProfileLocalFirst   = "local-first"
	InferenceProfileCheapFirst   = "cheap-first"
	InferenceProfileQualityFirst = "quality-first"
)

// Runtime is the bounded agent-session configuration a selected benchmark
// controller may own. It is deliberately engine-neutral: benchmark controllers
// map their measured options into this vocabulary, and the control service
// validates the final values against its own run bounds before any device
// action. Unsupported controller options never silently degrade into a
// different runtime.
type Runtime struct {
	PlanningMode           string         `json:"planning_mode,omitempty"`
	ObservationPreference  string         `json:"observation_preference,omitempty"`
	MaxIterations          int            `json:"max_iterations,omitempty"`
	MaxDurationMS          int            `json:"max_duration_ms,omitempty"`
	PlannerTimeoutMS       int            `json:"planner_timeout_ms,omitempty"`
	PlannerMaxOutputTokens int            `json:"planner_max_output_tokens,omitempty"`
	NavigationMemory       string         `json:"navigation_memory,omitempty"`
	InferenceProfile       string         `json:"inference_profile,omitempty"`
	Graph                  map[string]any `json:"graph,omitempty"`
}

// IsZero reports whether a selected configuration specifies no runtime
// overrides, leaving the caller's bounded defaults in effect.
func (r Runtime) IsZero() bool {
	return r.PlanningMode == "" && r.ObservationPreference == "" && r.MaxIterations == 0 &&
		r.MaxDurationMS == 0 && r.PlannerTimeoutMS == 0 && r.PlannerMaxOutputTokens == 0 &&
		r.NavigationMemory == "" && r.InferenceProfile == "" && len(r.Graph) == 0
}

// NormalizeRuntime trims and validates the runtime vocabulary without applying
// service-specific iteration or duration ceilings. Those bounds stay owned by
// the agent runtime that enforces them.
func NormalizeRuntime(r Runtime) (Runtime, error) {
	normalized := Runtime{
		PlanningMode:           strings.TrimSpace(r.PlanningMode),
		ObservationPreference:  strings.TrimSpace(r.ObservationPreference),
		MaxIterations:          r.MaxIterations,
		MaxDurationMS:          r.MaxDurationMS,
		PlannerTimeoutMS:       r.PlannerTimeoutMS,
		PlannerMaxOutputTokens: r.PlannerMaxOutputTokens,
		NavigationMemory:       strings.ToLower(strings.TrimSpace(r.NavigationMemory)),
		InferenceProfile:       strings.ToLower(strings.TrimSpace(r.InferenceProfile)),
	}
	if r.Graph != nil {
		if len(r.Graph) == 0 {
			return Runtime{}, fmt.Errorf("%w: graph must not be empty", ErrRuntimeNotApplicable)
		}
		encoded, err := json.Marshal(r.Graph)
		if err != nil {
			return Runtime{}, fmt.Errorf("%w: graph is not JSON-serializable: %v", ErrRuntimeNotApplicable, err)
		}
		if len(encoded) > 64*1024 {
			return Runtime{}, fmt.Errorf("%w: graph exceeds 65536 bytes", ErrRuntimeNotApplicable)
		}
		var canonical map[string]any
		if err := json.Unmarshal(encoded, &canonical); err != nil {
			return Runtime{}, fmt.Errorf("%w: graph has an invalid shape: %v", ErrRuntimeNotApplicable, err)
		}
		normalized.Graph = canonical
	}
	if normalized.PlanningMode != "" {
		switch normalized.PlanningMode {
		case PlanningModeAutomatic, PlanningModeDirect, PlanningModeDecision:
		default:
			return Runtime{}, fmt.Errorf("%w: planning_mode must be automatic, direct, or decide_accurate_controller", ErrRuntimeNotApplicable)
		}
	}
	if normalized.ObservationPreference != "" {
		switch normalized.ObservationPreference {
		case ObservationSemanticFirst, ObservationImageFirst, ObservationSemanticOnly, ObservationImageOnly:
		default:
			return Runtime{}, fmt.Errorf("%w: observation_preference must be semantic-first, image-first, semantic-only, or image-only", ErrRuntimeNotApplicable)
		}
	}
	if normalized.MaxIterations < 0 {
		return Runtime{}, fmt.Errorf("%w: max_iterations must be positive", ErrRuntimeNotApplicable)
	}
	if normalized.MaxDurationMS < 0 {
		return Runtime{}, fmt.Errorf("%w: max_duration_ms must be positive", ErrRuntimeNotApplicable)
	}
	if normalized.PlannerTimeoutMS != 0 && (normalized.PlannerTimeoutMS < 100 || normalized.PlannerTimeoutMS > 120000) {
		return Runtime{}, fmt.Errorf("%w: planner_timeout_ms must be between 100 and 120000", ErrRuntimeNotApplicable)
	}
	if normalized.PlannerMaxOutputTokens != 0 && (normalized.PlannerMaxOutputTokens < 8 || normalized.PlannerMaxOutputTokens > 4096) {
		return Runtime{}, fmt.Errorf("%w: planner_max_output_tokens must be between 8 and 4096", ErrRuntimeNotApplicable)
	}
	if normalized.NavigationMemory != "" {
		switch normalized.NavigationMemory {
		case NavigationMemoryAuto, NavigationMemoryDisabled:
		default:
			return Runtime{}, fmt.Errorf("%w: navigation_memory must be auto or disabled", ErrRuntimeNotApplicable)
		}
	}
	if normalized.InferenceProfile != "" {
		switch normalized.InferenceProfile {
		case InferenceProfileLocalOnly, InferenceProfileLocalFirst, InferenceProfileCheapFirst, InferenceProfileQualityFirst:
		default:
			return Runtime{}, fmt.Errorf("%w: inference_profile must be local-only, local-first, cheap-first, or quality-first", ErrRuntimeNotApplicable)
		}
	}
	return normalized, nil
}

const (
	MetricSourceWallMS           = "wall_ms"
	MetricSourceActionsPerSecond = "actions_per_second"
	MetricSourceInferenceCalls   = "inference_calls"
)

// Metric describes the benchmark metric a captured outcome is scored against.
type Metric struct {
	Name      string `json:"name"`
	Unit      string `json:"unit"`
	Direction string `json:"direction"`
	// Source optionally binds this metric to execution telemetry so a live
	// outcome can derive its score without a harness-supplied value.
	Source string `json:"source,omitempty"`
}

// TelemetryValue derives the benchmark score from measured execution
// telemetry when the benchmark declares a telemetry source. Nil means the task
// harness must supply the score explicitly.
func (m Metric) TelemetryValue(wallMS int64, actions, inferenceCalls int) *float64 {
	switch strings.ToLower(strings.TrimSpace(m.Source)) {
	case MetricSourceWallMS:
		value := float64(wallMS)
		return &value
	case MetricSourceActionsPerSecond:
		if wallMS <= 0 {
			return nil
		}
		value := float64(actions) * 1000 / float64(wallMS)
		return &value
	case MetricSourceInferenceCalls:
		value := float64(inferenceCalls)
		return &value
	default:
		return nil
	}
}

// Binding is the persisted benchmark route decision a live execution is bound
// to. It is resolved before any device action so unknown decisions fail closed.
type Binding struct {
	DecisionID        string `json:"decision_id"`
	BenchmarkID       string `json:"benchmark_id"`
	PolicyID          string `json:"policy_id"`
	SelectedConfigKey string `json:"selected_config_key,omitempty"`
	Metric            Metric `json:"metric"`
}

// Request asks a flow or agent-session run to record its completion as route
// feedback. Metric is the benchmark task score; it is supplied by the task
// harness because execution telemetry alone cannot invent a benchmark score.
type Request struct {
	DecisionID string   `json:"decision_id"`
	Metric     *float64 `json:"metric,omitempty"`
	Note       string   `json:"note,omitempty"`
}

// Outcome is the measured completion of one route-bound live execution.
type Outcome struct {
	DecisionID     string
	Source         string
	SourceID       string
	Success        bool
	Metric         *float64
	WallMS         int64
	Actions        int
	CostMicros     int64
	InferenceCalls int
	InputTokens    int
	OutputTokens   int
	Note           string
}

// Receipt is the benchmark service's persisted feedback acknowledgement.
type Receipt struct {
	FeedbackID   string  `json:"feedback_id"`
	DecisionID   string  `json:"decision_id"`
	Source       string  `json:"source,omitempty"`
	SourceID     string  `json:"source_id,omitempty"`
	Reward       float64 `json:"reward"`
	Regret       float64 `json:"regret"`
	Optimal      bool    `json:"optimal"`
	ModelVersion int     `json:"model_version,omitempty"`
}

// Result is attached to a flow result or agent-session run summary. A failed
// capture keeps the execution outcome intact and reports Error explicitly.
type Result struct {
	DecisionID   string   `json:"decision_id"`
	BenchmarkID  string   `json:"benchmark_id,omitempty"`
	Source       string   `json:"source,omitempty"`
	SourceID     string   `json:"source_id,omitempty"`
	Metric       *float64 `json:"metric,omitempty"`
	FeedbackID   string   `json:"feedback_id,omitempty"`
	Reward       *float64 `json:"reward,omitempty"`
	Regret       *float64 `json:"regret,omitempty"`
	Optimal      bool     `json:"optimal,omitempty"`
	ModelVersion int      `json:"model_version,omitempty"`
	Error        string   `json:"error,omitempty"`
}

// Sink is implemented by the benchmark service and injected into the control
// service by the composition root.
type Sink interface {
	BindRouteDecision(ctx context.Context, decisionID string) (Binding, error)
	RecordRouteOutcome(ctx context.Context, outcome Outcome) (Receipt, error)
}

// RuntimeSink is the optional extension used by live agent-session runs. A
// sink that cannot resolve the selected controller's runtime fails closed
// rather than letting a route-bound run ignore its configuration.
type RuntimeSink interface {
	Sink
	ResolveRouteRuntime(ctx context.Context, decisionID string) (Binding, Runtime, error)
}

// NormalizeRequest trims identifiers and validates bounded request fields.
// A nil request remains nil.
func NormalizeRequest(request *Request) (*Request, error) {
	if request == nil {
		return nil, nil
	}
	normalized := *request
	normalized.DecisionID = strings.TrimSpace(normalized.DecisionID)
	normalized.Note = strings.TrimSpace(normalized.Note)
	if normalized.DecisionID == "" {
		return nil, fmt.Errorf("%w: decision_id is required", ErrInvalidRequest)
	}
	if len(normalized.Note) > MaxNoteLength {
		return nil, fmt.Errorf("%w: note exceeds %d bytes", ErrInvalidRequest, MaxNoteLength)
	}
	if normalized.Metric != nil {
		if math.IsNaN(*normalized.Metric) || math.IsInf(*normalized.Metric, 0) {
			return nil, fmt.Errorf("%w: metric must be a finite number", ErrInvalidRequest)
		}
		copied := *normalized.Metric
		normalized.Metric = &copied
	}
	return &normalized, nil
}
