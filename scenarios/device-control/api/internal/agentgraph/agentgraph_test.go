package agentgraph

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func testHandlers() map[string]Handler {
	return map[string]Handler{
		"source": func(_ context.Context, call Call) (Result, error) {
			value, _ := call.State["value"]
			if value == nil {
				value = call.Node.Config["value"]
			}
			return Result{Value: value, Calls: 1, InputTokens: 3, OutputTokens: 2}, nil
		},
		"double": func(_ context.Context, call Call) (Result, error) {
			input, _ := call.Inputs["source"].(float64)
			return Result{Value: input * 2}, nil
		},
		"collect": func(_ context.Context, call Call) (Result, error) {
			return Result{Value: call.Inputs}, nil
		},
		"remember": func(_ context.Context, call Call) (Result, error) {
			count, _ := call.State["count"].(int)
			count++
			call.State["count"] = count
			return Result{Value: count}, nil
		},
		"boom": func(context.Context, Call) (Result, error) {
			return Result{}, errors.New("handler failed")
		},
	}
}

func TestValidateRejectsMalformedGraphs(t *testing.T) {
	known := map[string]bool{"source": true, "double": true, "collect": true, "remember": true, "boom": true}
	cases := []struct {
		name string
		spec Spec
		want string
	}{
		{"no nodes", Spec{Output: "a"}, "at least one node"},
		{"missing output", Spec{Nodes: []NodeSpec{{ID: "a", Type: "source"}}}, "requires output"},
		{"unknown output", Spec{Nodes: []NodeSpec{{ID: "a", Type: "source"}}, Output: "b"}, "not a declared node"},
		{"duplicate id", Spec{Nodes: []NodeSpec{{ID: "a", Type: "source"}, {ID: "a", Type: "source"}}, Output: "a"}, "duplicated"},
		{"unknown type", Spec{Nodes: []NodeSpec{{ID: "a", Type: "vision"}}, Output: "a"}, "unknown component type"},
		{"unknown input", Spec{Nodes: []NodeSpec{{ID: "a", Type: "source"}, {ID: "b", Type: "double", Inputs: []string{"missing"}}}, Output: "b"}, "not a declared node"},
		{"self input", Spec{Nodes: []NodeSpec{{ID: "a", Type: "double", Inputs: []string{"a"}}}, Output: "a"}, "cannot depend on itself"},
		{"cycle", Spec{Nodes: []NodeSpec{{ID: "a", Type: "double", Inputs: []string{"b"}}, {ID: "b", Type: "double", Inputs: []string{"a"}}}, Output: "a"}, "dependency cycle"},
		{"bad condition input", Spec{Nodes: []NodeSpec{{ID: "a", Type: "source", When: &Condition{Input: "missing", Op: "exists"}}}, Output: "a"}, "condition input"},
		{"bad condition op", Spec{Nodes: []NodeSpec{{ID: "a", Type: "source"}, {ID: "b", Type: "double", Inputs: []string{"a"}, When: &Condition{Input: "a", Op: "matches", Value: 1}}}, Output: "b"}, "unknown condition operator"},
		{"condition missing value", Spec{Nodes: []NodeSpec{{ID: "a", Type: "source"}, {ID: "b", Type: "double", Inputs: []string{"a"}, When: &Condition{Input: "a", Op: "equals"}}}, Output: "b"}, "requires a value"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := Validate(test.spec, known)
			require.Error(t, err)
			require.Contains(t, err.Error(), test.want)
		})
	}
	require.NoError(t, Validate(Spec{Nodes: []NodeSpec{{ID: "a", Type: "source"}, {ID: "b", Type: "double", Inputs: []string{"a"}}}, Output: "b"}, known))
}

func TestConditionMatchingSupportsNestedFieldsAndOperators(t *testing.T) {
	value := map[string]any{"confidence": 0.8, "nested": map[string]any{"label": "save", "ok": true}}
	trueCases := []Condition{
		{Field: "nested.ok", Value: true},
		{Field: "confidence", Op: "gte", Value: 0.5},
		{Field: "confidence", Op: "lt", Value: 1.0},
		{Field: "nested.label", Op: "in", Value: []any{"cancel", "save"}},
		{Field: "nested.ok", Op: "exists"},
		{Field: "missing", Op: "not_exists"},
		{Op: "equals", Value: value},
	}
	for _, condition := range trueCases {
		ok, err := Match(condition, value)
		require.NoError(t, err, condition)
		require.True(t, ok, condition)
	}
	falseCases := []Condition{
		{Field: "nested.ok", Value: false},
		{Field: "nested.label", Op: "not_equals", Value: "save"},
		{Field: "confidence", Op: "gt", Value: 0.8},
		{Field: "missing", Op: "exists"},
		{Field: "nested.label", Op: "in", Value: []any{"cancel", "delete"}},
	}
	for _, condition := range falseCases {
		ok, err := Match(condition, value)
		require.NoError(t, err, condition)
		require.False(t, ok, condition)
	}
	ok, err := Match(Condition{Field: "missing", Op: "not_equals", Value: "x"}, value)
	require.NoError(t, err)
	require.True(t, ok)
}

func TestTickExecutesInDependencyOrderAndHonorsGuards(t *testing.T) {
	spec := Spec{
		Output: "collect",
		Nodes: []NodeSpec{
			{ID: "collect", Type: "collect", Inputs: []string{"first", "second"}},
			{ID: "second", Type: "double", Inputs: []string{"first"}, When: &Condition{Input: "first", Op: "gte", Value: 10}},
			{ID: "first", Type: "source", Config: map[string]any{"value": 4.0}},
		},
	}
	engine, err := New(spec, testHandlers())
	require.NoError(t, err)
	tick, err := engine.Tick(context.Background())
	require.NoError(t, err)
	require.Len(t, tick.Traces, 3)
	require.Equal(t, "first", tick.Traces[0].NodeID)
	require.Equal(t, "collect", tick.Traces[2].NodeID)
	require.Equal(t, "skipped", tick.Traces[1].Status)
	outputs := tick.Output.(map[string]any)
	require.Equal(t, 4.0, outputs["first"])
	require.Nil(t, outputs["second"])
	summary := engine.Summary()
	require.Equal(t, 1, summary.Ticks)
	require.Equal(t, 1, summary.Nodes["first"].Calls)
	require.Equal(t, 3, summary.Nodes["first"].InputTokens)
	require.Equal(t, 1, summary.Nodes["second"].Skips)
	require.Equal(t, 0, summary.Nodes["second"].Executions)
}

func TestTickRedirectsConditionAsDataChangesAndPersistsNodeState(t *testing.T) {
	spec := Spec{
		Output: "collect",
		Nodes: []NodeSpec{
			{ID: "collect", Type: "collect", Inputs: []string{"source", "double"}},
			{ID: "double", Type: "double", Inputs: []string{"source"}, When: &Condition{Input: "source", Op: "gte", Value: 10}},
			{ID: "source", Type: "source", Config: map[string]any{"value": 4.0}},
		},
	}
	engine, err := New(spec, testHandlers())
	require.NoError(t, err)
	first, err := engine.Tick(context.Background())
	require.NoError(t, err)
	require.Nil(t, first.Outputs["double"])
	// Change the handler-visible value between ticks to prove guards are
	// evaluated per tick rather than baked at construction.
	engine.handlers["source"] = func(_ context.Context, call Call) (Result, error) {
		return Result{Value: 12.0}, nil
	}
	second, err := engine.Tick(context.Background())
	require.NoError(t, err)
	require.Equal(t, 24.0, second.Outputs["double"])

	memorySpec := Spec{Output: "remember", Nodes: []NodeSpec{{ID: "remember", Type: "remember"}}}
	memory, err := New(memorySpec, testHandlers())
	require.NoError(t, err)
	for expected := 1; expected <= 3; expected++ {
		tick, err := memory.Tick(context.Background())
		require.NoError(t, err)
		require.Equal(t, expected, tick.Output)
	}
	require.Equal(t, 3, memory.Summary().Nodes["remember"].Executions)
}

func TestTickStopsOnHandlerErrorAndCancellation(t *testing.T) {
	spec := Spec{
		Output: "collect",
		Nodes: []NodeSpec{
			{ID: "boom", Type: "boom"},
			{ID: "collect", Type: "collect", Inputs: []string{"boom"}},
		},
	}
	engine, err := New(spec, testHandlers())
	require.NoError(t, err)
	tick, err := engine.Tick(context.Background())
	require.ErrorContains(t, err, "handler failed")
	require.Len(t, tick.Traces, 1)
	require.Equal(t, "error", tick.Traces[0].Status)
	require.Equal(t, 1, engine.Summary().Nodes["boom"].Errors)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = engine.Tick(ctx)
	require.ErrorIs(t, err, context.Canceled)
}

func TestTickRecordsDurationAndIsConcurrentSafe(t *testing.T) {
	spec := Spec{Output: "slow", Nodes: []NodeSpec{{ID: "slow", Type: "slow"}}}
	handlers := map[string]Handler{"slow": func(context.Context, Call) (Result, error) {
		time.Sleep(time.Millisecond)
		return Result{Value: "done"}, nil
	}}
	engine, err := New(spec, handlers)
	require.NoError(t, err)
	done := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			_, tickErr := engine.Tick(context.Background())
			done <- tickErr
		}()
	}
	require.NoError(t, <-done)
	require.NoError(t, <-done)
	summary := engine.Summary()
	require.Equal(t, 2, summary.Ticks)
	require.Equal(t, 2, summary.Nodes["slow"].Executions)
	require.GreaterOrEqual(t, summary.Nodes["slow"].DurationMicros, int64(1000))
}
