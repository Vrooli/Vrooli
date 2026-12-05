package control

import (
	"context"
	"errors"
	"testing"

	"device-control/strategy"
)

func TestInputStepRunnersDispatchExpectedActuations(t *testing.T) {
	tests := []struct {
		name          string
		step          Step
		run           func(context.Context, stepDispatch, Step) error
		wantN         int
		wantKind      string
		wantKey       string
		wantText      string
		wantAct       string
		wantDirection string
	}{
		{name: "tap", step: Step{ID: "tap", Kind: "tap", Arguments: map[string]any{"x": .2, "y": .7}}, run: runTapStep, wantN: 1, wantKind: "tap"},
		{name: "pixel tap", step: Step{ID: "tap", Kind: "tap", Arguments: map[string]any{"x": 20., "y": 70., "coordinate_space": "pixel"}}, run: runTapStep, wantN: 1, wantKind: "tap"},
		{name: "key", step: Step{Kind: "key", Target: "BACK"}, run: runKeyStep, wantN: 1, wantKey: "BACK"},
		{name: "swipe", step: gestureTestStep("swipe"), run: runSwipeStep, wantN: 1, wantKind: "swipe"},
		{name: "long press", step: gestureTestStep("long-press"), run: runLongPressStep, wantN: 1, wantKind: "long-press"},
		{name: "double tap", step: gestureTestStep("double-tap"), run: runDoubleTapStep, wantN: 2, wantKind: "tap"},
		{name: "drag", step: gestureTestStep("drag"), run: runDragStep, wantN: 1, wantKind: "drag"},
		{name: "fling", step: gestureTestStep("fling"), run: runFlingStep, wantN: 1, wantKind: "fling"},
		{name: "pinch", step: gestureTestStep("pinch"), run: runPinchStep, wantN: 1, wantAct: "pinch"},
		{name: "scroll to", step: Step{Kind: "scroll-to", Target: "Settings"}, run: runScrollToStep, wantN: 1, wantAct: "scroll-to"},
		{name: "scroll up", step: Step{Kind: "scroll-to", Target: "Settings", Arguments: map[string]any{"direction": "up"}}, run: runScrollToStep, wantN: 1, wantAct: "scroll-to", wantDirection: "up"},
		{name: "text", step: Step{Kind: "text", Target: "hello"}, run: runTextStep, wantN: 1, wantText: "hello"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []strategy.Actuation
			dispatch := func(_ context.Context, event strategy.Actuation) error {
				got = append(got, event)
				return nil
			}
			if err := tt.run(context.Background(), dispatch, tt.step); err != nil {
				t.Fatalf("runner returned error: %v", err)
			}
			if len(got) != tt.wantN {
				t.Fatalf("dispatch count = %d, want %d", len(got), tt.wantN)
			}
			first := got[0]
			if tt.wantKind != "" && (first.Pointer == nil || first.Pointer.Kind != tt.wantKind) {
				t.Fatalf("pointer event = %#v, want kind %q", first.Pointer, tt.wantKind)
			}
			if tt.wantKey != "" && (first.Key == nil || first.Key.Key != tt.wantKey) {
				t.Fatalf("key event = %#v, want key %q", first.Key, tt.wantKey)
			}
			if tt.wantText != "" && first.Text != tt.wantText {
				t.Fatalf("text = %q, want %q", first.Text, tt.wantText)
			}
			if tt.wantAct != "" && first.Action != tt.wantAct {
				t.Fatalf("action = %q, want %q", first.Action, tt.wantAct)
			}
			if tt.wantDirection != "" && first.Direction != tt.wantDirection {
				t.Fatalf("direction = %q, want %q", first.Direction, tt.wantDirection)
			}
		})
	}
}

func TestTapRunnerPreservesValidationAndDispatchErrors(t *testing.T) {
	called := false
	dispatch := func(context.Context, strategy.Actuation) error {
		called = true
		return nil
	}
	if err := runTapStep(context.Background(), dispatch, Step{ID: "invalid", Kind: "tap"}); err == nil {
		t.Fatal("expected malformed tap to fail")
	}
	if called {
		t.Fatal("malformed tap was dispatched")
	}

	wantErr := errors.New("dispatch failed")
	err := runTapStep(context.Background(), func(context.Context, strategy.Actuation) error { return wantErr }, Step{
		ID: "tap", Kind: "tap", Arguments: map[string]any{"x": .1, "y": .2},
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want wrapped dispatch error %v", err, wantErr)
	}
}

func gestureTestStep(kind string) Step {
	return Step{ID: kind, Kind: kind, Arguments: map[string]any{
		"x": .1, "y": .2, "start_x": .1, "start_y": .2, "end_x": .8, "end_y": .9,
	}}
}
