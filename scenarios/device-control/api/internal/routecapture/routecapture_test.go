package routecapture

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeRequestValidatesAndCopiesFields(t *testing.T) {
	normalized, err := NormalizeRequest(nil)
	require.NoError(t, err)
	require.Nil(t, normalized)

	metric := 12.5
	original := Request{DecisionID: "  decision-1 ", Metric: &metric, Note: "  live task  "}
	normalized, err = NormalizeRequest(&original)
	require.NoError(t, err)
	require.Equal(t, "decision-1", normalized.DecisionID)
	require.Equal(t, "live task", normalized.Note)
	require.NotSame(t, original.Metric, normalized.Metric)
	require.Equal(t, 12.5, *normalized.Metric)

	nan := math.NaN()
	for name, request := range map[string]*Request{
		"missing decision": {DecisionID: " "},
		"nan metric":       {DecisionID: "decision-1", Metric: &nan},
		"long note":        {DecisionID: "decision-1", Note: string(make([]byte, MaxNoteLength+1))},
	} {
		_, err := NormalizeRequest(request)
		require.ErrorIs(t, err, ErrInvalidRequest, name)
	}
}

func TestNormalizeRuntimeValidatesTypedVocabulary(t *testing.T) {
	normalized, err := NormalizeRuntime(Runtime{
		PlanningMode: " direct ", ObservationPreference: " image-first ",
		MaxIterations: 4, MaxDurationMS: 30000,
		PlannerTimeoutMS: 12000, PlannerMaxOutputTokens: 512, NavigationMemory: " DISABLED ",
		InferenceProfile: " LOCAL-FIRST ",
		Graph:            map[string]any{"output": "verify", "nodes": []any{}},
	})
	require.NoError(t, err)
	require.Equal(t, Runtime{
		PlanningMode: PlanningModeDirect, ObservationPreference: ObservationImageFirst,
		MaxIterations: 4, MaxDurationMS: 30000,
		PlannerTimeoutMS: 12000, PlannerMaxOutputTokens: 512, NavigationMemory: NavigationMemoryDisabled,
		InferenceProfile: InferenceProfileLocalFirst,
		Graph:            map[string]any{"output": "verify", "nodes": []any{}},
	}, normalized)
	require.False(t, normalized.IsZero())
	require.True(t, (Runtime{}).IsZero())

	for name, runtime := range map[string]Runtime{
		"planning mode":        {PlanningMode: "baseline"},
		"observation":          {ObservationPreference: "screenshot"},
		"iterations zero":      {MaxIterations: -1},
		"duration":             {MaxDurationMS: -1},
		"planner timeout low":  {PlannerTimeoutMS: 99},
		"planner timeout high": {PlannerTimeoutMS: 120001},
		"planner tokens low":   {PlannerMaxOutputTokens: 7},
		"planner tokens high":  {PlannerMaxOutputTokens: 4097},
		"navigation memory":    {NavigationMemory: "always"},
		"inference profile":    {InferenceProfile: "remote-only"},
		"empty graph":          {Graph: map[string]any{}},
	} {
		_, err := NormalizeRuntime(runtime)
		require.ErrorIs(t, err, ErrRuntimeNotApplicable, name)
	}
}

func TestMetricTelemetryValueDerivesOnlyDeclaredSources(t *testing.T) {
	wall := 1250.0
	value := Metric{Name: "wall_ms", Source: "wall_ms"}.TelemetryValue(1250, 4, 2)
	require.NotNil(t, value)
	require.Equal(t, wall, *value)
	rate := Metric{Name: "actions_per_second", Source: "actions_per_second"}.TelemetryValue(2000, 4, 2)
	require.NotNil(t, rate)
	require.Equal(t, 2.0, *rate)
	inferences := Metric{Name: "inference_calls", Source: "inference_calls"}.TelemetryValue(100, 1, 3)
	require.NotNil(t, inferences)
	require.Equal(t, 3.0, *inferences)
	require.Nil(t, Metric{Name: "score"}.TelemetryValue(100, 2, 1))
	require.Nil(t, Metric{Name: "actions_per_second", Source: "actions_per_second"}.TelemetryValue(0, 2, 1))
}
