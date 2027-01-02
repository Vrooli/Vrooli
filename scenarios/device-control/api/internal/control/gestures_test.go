package control

import (
	"context"
	"testing"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"

	"github.com/stretchr/testify/require"
)

type inputFixture struct {
	*fakes.Strategy
	send func(context.Context, strategy.Actuation) error
}

func (f inputFixture) Actuate(ctx context.Context, event strategy.Actuation) error {
	return f.send(ctx, event)
}

func runInput(ctx context.Context, send func(context.Context, strategy.Actuation) error, step Step) error {
	op := strategy.Operation(step.Kind)
	fixture := inputFixture{fakes.New("input", strategy.StatusAvailable, strategy.CapInput), send}
	e := flowStep{flowRun: &flowRun{adapter: fixture}, step: step, op: op}
	return nativeHandlers[op.Route](&e, ctx)
}

func TestGestureVocabularyBuildsTypedPointerEvents(t *testing.T) {
	tests := []struct {
		name  string
		step  Step
		calls int
	}{
		{name: "long press", step: Step{ID: "hold", Kind: "long-press", Arguments: map[string]any{"x": .2, "y": .3}}, calls: 1},
		{name: "double tap", step: Step{ID: "double", Kind: "double-tap", Arguments: map[string]any{"x": .2, "y": .3}}, calls: 2},
		{name: "drag", step: Step{ID: "drag", Kind: "drag", Arguments: map[string]any{"start_x": .1, "start_y": .2, "end_x": .8, "end_y": .9}}, calls: 1},
		{name: "fling", step: Step{ID: "fling", Kind: "fling", Arguments: map[string]any{"start_x": .1, "start_y": .8, "end_x": .1, "end_y": .1}}, calls: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var events []strategy.Actuation
			err := runInput(context.Background(), func(_ context.Context, event strategy.Actuation) error {
				events = append(events, event)
				return nil
			}, tc.step)
			require.NoError(t, err)
			require.Len(t, events, tc.calls)
			for _, event := range events {
				require.NotNil(t, event.Pointer)
				require.True(t, event.Pointer.Normalized)
			}
		})
	}
}

func TestRecordedGestureRequiresBothFrameDimensions(t *testing.T) {
	ctx := t.Context()
	for _, kind := range []string{"tap", "swipe"} {
		t.Run(kind, func(t *testing.T) {

			args := map[string]any{"x": .5, "y": .75}
			if kind == "swipe" {

				args = map[string]any{"start_x": .5, "start_y": .75, "end_x": .5, "end_y": .25, "duration_ms": 725}
			}
			step := Step{ID: "gesture", Kind: kind, Arguments: args}
			calls := 0
			dispatch := func(_ context.Context, event strategy.Actuation) error {
				calls++
				require.Equal(t, 320, event.Pointer.Width)
				require.Equal(t, 640, event.Pointer.Height)
				require.True(t, event.Pointer.Normalized)
				if kind == "swipe" {
					require.Equal(t, 725, event.Pointer.DurationMS)
				}
				return nil
			}
			args["width"] = 320
			require.Error(t, runInput(ctx, dispatch, step))
			for _, height := range []any{nil, 0, 0.1, -1, 640.01, "640", 1000000} {
				args["height"] = height
				require.Error(t, runInput(ctx, dispatch, step))
			}
			require.Zero(t, calls)
			args["height"] = 640.0
			require.NoError(t, runInput(ctx, dispatch, step))
			require.Equal(t, 1, calls)
			require.Equal(t, "frame-size", classifyFlowFailure(strategy.ErrInputFrame))
		})
	}
}
