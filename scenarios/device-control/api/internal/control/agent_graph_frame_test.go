package control

import (
	"bytes"
	"context"
	"database/sql"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/agentgraph"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
	_ "modernc.org/sqlite"
)

func testFramePNG(t *testing.T, paint func(x, y int) bool) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			pixel := color.RGBA{R: 255, G: 255, B: 255, A: 255}
			if paint(x, y) {
				pixel = color.RGBA{R: 230, G: 20, B: 20, A: 255}
			}
			img.SetRGBA(x, y, pixel)
		}
	}
	var out bytes.Buffer
	require.NoError(t, png.Encode(&out, img))
	return out.Bytes()
}

func TestLiveGraphFramePolicyBridgesPixelsToTypedTapPlan(t *testing.T) {
	document := map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "frame", "type": LiveGraphObserverFrame},
			map[string]any{
				"id": "target", "type": LiveGraphDetectorColor, "inputs": []any{"frame"},
				"config": map[string]any{
					"regions":   []any{map[string]any{"center": []any{400, 300}}},
					"predicate": map[string]any{"min_red": 200, "max_green": 80, "max_blue": 80},
				},
			},
			map[string]any{"id": "act", "type": LiveGraphPolicyReactive, "inputs": []any{"target"}},
			map[string]any{"id": "plan", "type": LiveGraphBridgePlan, "inputs": []any{"act"}},
			map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"plan"}},
		},
	}
	spec, err := DecodeLiveGraphSpec(document)
	require.NoError(t, err)
	planner, err := NewLiveGraphPlanner(spec, nil)
	require.NoError(t, err)
	frameBytes := testFramePNG(t, func(x, y int) bool { return x >= 380 && x <= 420 && y >= 280 && y <= 320 })
	world := internalflows.AgentWorld{
		Goal: "tap the red target", StepKinds: []string{"tap", "key"},
		FrameAvailable: true, FrameMediaType: "image/png", FrameWidth: 800, FrameHeight: 600, FrameBytes: frameBytes,
	}
	plan, evidence, err := planner.PlanWithEvidence(context.Background(), world)
	require.NoError(t, err)
	require.Nil(t, evidence)
	require.Equal(t, "tap", plan.StepKind)
	require.NotNil(t, plan.Point)
	require.InDelta(t, 0.5, plan.Point.X, 0.001)
	require.InDelta(t, 0.5, plan.Point.Y, 0.001)
	summary := planner.GraphSummary()
	require.Equal(t, 1, summary.Ticks)
	require.Equal(t, 1, summary.Nodes["frame"].Executions)
	require.Equal(t, 1, summary.Nodes["target"].Executions)
	require.Equal(t, 1, summary.Nodes["plan"].Executions)
	require.Zero(t, summary.Nodes["verify"].Errors)
}

func TestLiveGraphFrameControlBridgesKeysWithPlatformKeyMap(t *testing.T) {
	document := map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "frame", "type": LiveGraphObserverFrame},
			map[string]any{
				"id": "target", "type": LiveGraphDetectorColor, "inputs": []any{"frame"},
				"config": map[string]any{
					"regions":   []any{map[string]any{"center": []any{400, 480}}},
					"predicate": map[string]any{"min_red": 200, "max_green": 80, "max_blue": 80},
				},
			},
			map[string]any{
				"id": "actuator", "type": LiveGraphDetectorColor, "inputs": []any{"frame"},
				"config": map[string]any{
					"regions":   []any{map[string]any{"center": []any{400, 220}}},
					"predicate": map[string]any{"min_red": 200, "max_green": 80, "max_blue": 80},
				},
			},
			map[string]any{"id": "target_track", "type": LiveGraphTrackerLinear, "inputs": []any{"target"}},
			map[string]any{"id": "actuator_track", "type": LiveGraphTrackerLinear, "inputs": []any{"actuator"}},
			map[string]any{"id": "control", "type": LiveGraphPolicyControl, "inputs": []any{"target_track", "actuator_track"}},
			map[string]any{
				"id": "plan", "type": LiveGraphBridgePlan, "inputs": []any{"control"},
				"config": map[string]any{"key_map": map[string]any{"ArrowDown": "KEYCODE_DPAD_DOWN"}},
			},
			map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"plan"}},
		},
	}
	spec, err := DecodeLiveGraphSpec(document)
	require.NoError(t, err)
	planner, err := NewLiveGraphPlanner(spec, nil)
	require.NoError(t, err)
	frameBytes := testFramePNG(t, func(x, y int) bool { return x >= 390 && x <= 410 && y >= 200 && y <= 500 })
	world := internalflows.AgentWorld{
		Goal: "move downward", StepKinds: []string{"tap", "key"},
		FrameAvailable: true, FrameMediaType: "image/png", FrameWidth: 800, FrameHeight: 600, FrameBytes: frameBytes,
	}
	plan, _, err := planner.PlanWithEvidence(context.Background(), world)
	require.NoError(t, err)
	require.Equal(t, internalflows.AgentPlan{StepKind: "key", Value: "KEYCODE_DPAD_DOWN"}, plan)
}

func TestLiveGraphValidationRejectsFrameBridgeMismatches(t *testing.T) {
	for name, document := range map[string]map[string]any{
		"detector needs frame": {
			"output": "verify",
			"nodes": []any{
				map[string]any{"id": "world", "type": LiveGraphObserverWorld},
				map[string]any{"id": "bad", "type": LiveGraphDetectorBlob, "inputs": []any{"world"}, "config": map[string]any{"predicate": map[string]any{"min_red": 200}}},
				map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"bad"}},
			},
		},
		"bridge needs frame policy": {
			"output": "verify",
			"nodes": []any{
				map[string]any{"id": "world", "type": LiveGraphObserverWorld},
				map[string]any{"id": "plan", "type": LiveGraphBridgePlan, "inputs": []any{"world"}},
				map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"plan"}},
			},
		},
		"bridge key map must be frame keys": {
			"output": "verify",
			"nodes": []any{
				map[string]any{"id": "frame", "type": LiveGraphObserverFrame},
				map[string]any{"id": "target", "type": LiveGraphDetectorColor, "inputs": []any{"frame"}, "config": map[string]any{"regions": []any{map[string]any{"center": []any{400, 300}}}, "predicate": map[string]any{"min_red": 200}}},
				map[string]any{"id": "act", "type": LiveGraphPolicyReactive, "inputs": []any{"target"}},
				map[string]any{"id": "plan", "type": LiveGraphBridgePlan, "inputs": []any{"act"}, "config": map[string]any{"key_map": map[string]any{"bogus": "KEYCODE_DPAD_DOWN"}}},
				map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"plan"}},
			},
		},
	} {
		_, err := DecodeLiveGraphSpec(document)
		require.Error(t, err, name)
	}
}

func TestLiveGraphBridgeStagesFocusedTextAsTapThenText(t *testing.T) {
	// A focused OCR policy must not hide two distinct operations in one plan.
	// The bridge first emits a normalized tap, then emits the text only if the
	// next tick still proposes the same focus.
	document := map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "frame", "type": LiveGraphObserverFrame},
			map[string]any{
				"id": "ocr", "type": LiveGraphObserverOCR, "inputs": []any{"frame"},
				"config": map[string]any{"roi": []any{20, 60, 760, 160}},
			},
			map[string]any{
				"id": "text", "type": LiveGraphPolicyText, "inputs": []any{"ocr"},
				"config": map[string]any{"focus": []any{400, 328}, "normalize": "collapse", "max_chars": 40},
			},
			map[string]any{"id": "plan", "type": LiveGraphBridgePlan, "inputs": []any{"text"}},
			map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"plan"}},
		},
	}
	spec, err := DecodeLiveGraphSpec(document)
	require.NoError(t, err)
	planner, err := NewLiveGraphPlanner(spec, nil)
	require.NoError(t, err)

	node := agentgraph.NodeSpec{ID: "plan", Type: LiveGraphBridgePlan, Inputs: []string{"text"}}
	state := map[string]any{}
	action := map[string]any{"action": "text", "text": "abc def", "focus": []any{400.0, 328.0}, "found": true}
	call := agentgraph.Call{Node: node, Inputs: map[string]any{"text": action}, State: state}

	first, err := planner.bridgePlan(context.Background(), call)
	require.NoError(t, err)
	firstEnvelope := first.Value.(map[string]any)
	require.Equal(t, "focus_tap", firstEnvelope["stage"])
	firstPlan, err := extractLiveGraphPlan(first.Value)
	require.NoError(t, err)
	require.Equal(t, "tap", firstPlan.StepKind)
	require.NotNil(t, firstPlan.Point)
	require.InDelta(t, 0.5, firstPlan.Point.X, 0.001)
	require.InDelta(t, 328.0/600.0, firstPlan.Point.Y, 0.001)

	second, err := planner.bridgePlan(context.Background(), call)
	require.NoError(t, err)
	secondPlan, err := extractLiveGraphPlan(second.Value)
	require.NoError(t, err)
	require.Equal(t, "text", secondPlan.StepKind)
	require.Equal(t, "abc def", secondPlan.Value)
	require.Empty(t, state, "typing consumes the staged focus")

	// Moving the focus invalidates the stage and requires a fresh tap.
	first, err = planner.bridgePlan(context.Background(), call)
	require.NoError(t, err)
	firstPlan, _ = extractLiveGraphPlan(first.Value)
	require.Equal(t, "tap", firstPlan.StepKind)
	moved := map[string]any{"action": "text", "text": "abc def", "focus": []any{500.0, 328.0}, "found": true}
	call.Inputs["text"] = moved
	repTap, err := planner.bridgePlan(context.Background(), call)
	require.NoError(t, err)
	repPlan, _ := extractLiveGraphPlan(repTap.Value)
	require.Equal(t, "tap", repPlan.StepKind)
	require.InDelta(t, 500.0/800.0, repPlan.Point.X, 0.001)

	// Unfocused text is a single step and clears any staged focus first.
	call.Inputs["text"] = map[string]any{"action": "text", "text": "plain", "found": true}
	plain, err := planner.bridgePlan(context.Background(), call)
	require.NoError(t, err)
	plainPlan, _ := extractLiveGraphPlan(plain.Value)
	require.Equal(t, "text", plainPlan.StepKind)
	require.Equal(t, "plain", plainPlan.Value)
	require.Empty(t, state)

	// A wait observation also clears the stage so a later recovery taps again.
	call.Inputs["text"] = map[string]any{"action": "text", "text": "abc def", "focus": []any{400.0, 328.0}, "found": true}
	first, err = planner.bridgePlan(context.Background(), call)
	require.NoError(t, err)
	firstPlan, _ = extractLiveGraphPlan(first.Value)
	require.Equal(t, "tap", firstPlan.StepKind)
	call.Inputs["text"] = map[string]any{"action": "wait", "found": false, "reason": "empty"}
	wait, err := planner.bridgePlan(context.Background(), call)
	require.NoError(t, err)
	_, err = extractLiveGraphPlan(wait.Value)
	require.Error(t, err)
	require.Empty(t, state)
}

type liveFrameAgentFixture struct {
	*fakes.Strategy
	frame      strategy.Frame
	foreground string
}

func (f *liveFrameAgentFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked", ForegroundPackage: f.foreground}, nil
}

func (f *liveFrameAgentFixture) Observe(context.Context) (strategy.Frame, error) {
	return f.frame, nil
}

func TestLiveGraphFramePolicyExecutesTapThroughAgentLoop(t *testing.T) {
	frameBytes := testFramePNG(t, func(x, y int) bool { return x >= 380 && x <= 420 && y >= 280 && y <= 320 })
	fixture := &liveFrameAgentFixture{
		Strategy: fakes.New("live-frame-agent", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot),
		frame:    strategy.Frame{Width: 800, Height: 600, Scale: 1, MediaType: "image/png", Bytes: frameBytes},
	}
	db, err := sql.Open("sqlite", "file:live-frame-agent?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)
	const deviceID = "live-frame-device"
	svc.devices.Upsert(devicedomain.Record{ID: deviceID, StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})

	document := map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "world", "type": LiveGraphObserverWorld},
			map[string]any{
				"id": "done", "type": LiveGraphPolicyRules, "inputs": []any{"world"},
				"config": map[string]any{"rules": []any{map[string]any{
					"when": map[string]any{"field": "history_length", "op": "gt", "value": 0},
					"plan": map[string]any{"goal_met": true},
				}}},
			},
			map[string]any{"id": "frame", "type": LiveGraphObserverFrame},
			map[string]any{
				"id": "target", "type": LiveGraphDetectorColor, "inputs": []any{"frame"},
				"config": map[string]any{
					"regions":   []any{map[string]any{"center": []any{400, 300}}},
					"predicate": map[string]any{"min_red": 200, "max_green": 80, "max_blue": 80},
				},
			},
			map[string]any{"id": "act", "type": LiveGraphPolicyReactive, "inputs": []any{"target"}},
			map[string]any{"id": "tap", "type": LiveGraphBridgePlan, "inputs": []any{"act"}},
			map[string]any{
				"id": "choose", "type": LiveGraphSelectFirst, "inputs": []any{"done", "tap"},
				"config": map[string]any{"predicate": map[string]any{"field": "confident", "op": "equals", "value": true}},
			},
			map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"choose"}},
		},
	}
	spec, err := DecodeLiveGraphSpec(document)
	require.NoError(t, err)
	ctx, err := internalflows.WithAgentRuntimeOptions(context.Background(), internalflows.AgentRuntimeOptions{GraphSpec: &spec})
	require.NoError(t, err)
	policy := internalflows.DefaultAgentPolicy()
	policy.MaxIterations = 2
	run, err := svc.StartAgentWithAssertions(ctx, "tap the red target", deviceID, "operator", true, false, policy, false, AgentOutcomeAssertions{})
	require.NoError(t, err)
	require.Len(t, fixture.Calls(), 1, "%+v", run.Result.Chapters)
	pointer := fixture.Calls()[0].Pointer
	require.NotNil(t, pointer)
	require.Equal(t, "tap", pointer.Kind)
	require.True(t, pointer.Normalized)
	require.InDelta(t, 0.5, pointer.X, 0.001)
	require.InDelta(t, 0.5, pointer.Y, 0.001)
	require.NotNil(t, run.StageMetrics.Graph)
	require.Equal(t, 2, run.StageMetrics.Graph.Ticks)
	require.Equal(t, 2, run.StageMetrics.Graph.Nodes["verify"].Executions)
	require.Zero(t, run.StageMetrics.Graph.Nodes["verify"].Errors)
}

func TestLiveGraphControlsCompletionWhenAssertionIsAlreadySatisfied(t *testing.T) {
	fixture := &liveFrameAgentFixture{
		Strategy:   fakes.New("live-graph-assertion", strategy.StatusAvailable, strategy.CapInput),
		foreground: "com.android.settings",
	}
	db, err := sql.Open("sqlite", "file:live-graph-assertion?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)
	const deviceID = "live-graph-assertion-device"
	svc.devices.Upsert(devicedomain.Record{ID: deviceID, StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	document := map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "world", "type": LiveGraphObserverWorld},
			map[string]any{"id": "plan", "type": LiveGraphPolicyRules, "inputs": []any{"world"}, "config": map[string]any{
				"rules": []any{
					map[string]any{"when": map[string]any{"field": "history_length", "op": "equals", "value": 0}, "plan": map[string]any{"step_kind": "key", "value": "KEYCODE_DPAD_DOWN"}},
					map[string]any{"when": map[string]any{"field": "history_length", "op": "equals", "value": 1}, "plan": map[string]any{"step_kind": "key", "value": "KEYCODE_DPAD_UP"}},
					map[string]any{"when": map[string]any{"field": "history_length", "op": "gte", "value": 2}, "plan": map[string]any{"goal_met": true}},
				},
			}},
			map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"plan"}},
		},
	}
	spec, err := DecodeLiveGraphSpec(document)
	require.NoError(t, err)
	ctx, err := internalflows.WithAgentRuntimeOptions(context.Background(), internalflows.AgentRuntimeOptions{GraphSpec: &spec})
	require.NoError(t, err)
	run, err := svc.StartAgentWithAssertions(ctx, "press down then up", deviceID, "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: "com.android.settings"})
	require.NoError(t, err)
	require.Equal(t, "completed", run.State, "%+v", run.Result.Chapters)
	require.True(t, run.GoalVerified)
	require.Equal(t, 2, run.ActionAttempts, "a pre-satisfied assertion must not credit an unrelated first action with completion")
	require.Equal(t, 2, run.ActionCompletions)
	require.Len(t, fixture.Calls(), 2)
	require.Equal(t, 3, run.StageMetrics.Graph.Ticks)
}

func TestLiveGraphVisualDetectorGroundsTargetAndBridgesTap(t *testing.T) {
	document := map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "frame", "type": LiveGraphObserverFrame},
			map[string]any{
				"id": "visual", "type": LiveGraphDetectorVisual, "inputs": []any{"frame"},
				"config": map[string]any{"target": "the Settings gear icon", "confidence_threshold": 0.8},
			},
			map[string]any{"id": "act", "type": LiveGraphPolicyReactive, "inputs": []any{"visual"}},
			map[string]any{"id": "plan", "type": LiveGraphBridgePlan, "inputs": []any{"act"}},
			map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"plan"}},
		},
	}
	spec, err := DecodeLiveGraphSpec(document)
	require.NoError(t, err)
	_, err = NewLiveGraphPlanner(spec, nil)
	require.ErrorContains(t, err, "detector.visual requires a configured visual resolver")

	var gotTarget string
	var gotFrame internalflows.Frame
	locator := func(_ context.Context, target string, frame internalflows.Frame) (internalflows.Result, error) {
		gotTarget, gotFrame = target, frame
		return internalflows.Result{
			Status: "resolved", Rung: internalflows.VisionRung,
			Bounds: []float64{0.25, 0.25, 0.75, 0.75}, Confidence: 0.94,
			Provider: "ollama", Model: "vision-fixture",
		}, nil
	}
	planner, err := NewLiveGraphPlanner(spec, nil, WithLiveGraphVisualLocator(locator))
	require.NoError(t, err)
	require.True(t, planner.GraphUsesGateway())
	frameBytes := testFramePNG(t, func(x, y int) bool { return x >= 380 && x <= 420 && y >= 280 && y <= 320 })
	world := internalflows.AgentWorld{
		Goal: "open Settings", StepKinds: []string{"tap", "key"},
		FrameAvailable: true, FrameMediaType: "image/png", FrameWidth: 800, FrameHeight: 600, FrameBytes: frameBytes,
	}
	plan, evidence, err := planner.PlanWithEvidence(context.Background(), world)
	require.NoError(t, err)
	require.Equal(t, "the Settings gear icon", gotTarget)
	require.Equal(t, frameBytes, gotFrame.Bytes)
	require.Equal(t, 800, gotFrame.Width)
	require.Equal(t, 600, gotFrame.Height)
	require.Equal(t, "tap", plan.StepKind)
	require.NotNil(t, plan.Point)
	require.InDelta(t, 0.5, plan.Point.X, 0.001)
	require.InDelta(t, 0.5, plan.Point.Y, 0.001)
	require.NotNil(t, evidence)
	require.Equal(t, internalflows.LocateVisualRole, evidence.Role)
	require.Equal(t, "ollama", evidence.Provider)
	require.Equal(t, "vision-fixture", evidence.Model)
	require.Equal(t, "selected", evidence.Outcome)
	require.True(t, evidence.GatewayCallAttempted)
	summary := planner.GraphSummary()
	require.Equal(t, 1, summary.Nodes["visual"].Executions)
	require.Equal(t, 1, summary.Nodes["visual"].Calls)
	require.Zero(t, summary.Nodes["visual"].Errors)
}

func TestLiveGraphVisualDetectorUnresolvedFallsBackWithoutError(t *testing.T) {
	document := map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "world", "type": LiveGraphObserverWorld},
			map[string]any{"id": "frame", "type": LiveGraphObserverFrame},
			map[string]any{
				"id": "visual", "type": LiveGraphDetectorVisual, "inputs": []any{"frame"},
				"config": map[string]any{"target": "missing target"},
			},
			map[string]any{"id": "act", "type": LiveGraphPolicyReactive, "inputs": []any{"visual"}},
			map[string]any{"id": "frame_plan", "type": LiveGraphBridgePlan, "inputs": []any{"act"}},
			map[string]any{
				"id": "fallback", "type": LiveGraphPolicyRules, "inputs": []any{"world"},
				"config": map[string]any{"default": map[string]any{"goal_met": true}},
			},
			map[string]any{
				"id": "choose", "type": LiveGraphSelectFirst, "inputs": []any{"frame_plan", "fallback"},
				"config": map[string]any{"predicate": map[string]any{"field": "confident", "op": "equals", "value": true}},
			},
			map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"choose"}},
		},
	}
	spec, err := DecodeLiveGraphSpec(document)
	require.NoError(t, err)
	locator := func(context.Context, string, internalflows.Frame) (internalflows.Result, error) {
		return internalflows.Result{}, &internalflows.UnavailableError{Reason: "vision_route_unavailable"}
	}
	planner, err := NewLiveGraphPlanner(spec, nil, WithLiveGraphVisualLocator(locator))
	require.NoError(t, err)
	frameBytes := testFramePNG(t, func(int, int) bool { return false })
	world := internalflows.AgentWorld{
		Goal: "do the thing", StepKinds: []string{"tap"},
		FrameAvailable: true, FrameMediaType: "image/png", FrameWidth: 800, FrameHeight: 600, FrameBytes: frameBytes,
	}
	plan, _, err := planner.PlanWithEvidence(context.Background(), world)
	require.NoError(t, err)
	require.True(t, plan.GoalMet)
}

func TestLiveGraphVisualDetectorValidation(t *testing.T) {
	for name, document := range map[string]map[string]any{
		"requires frame": {
			"output": "verify",
			"nodes": []any{
				map[string]any{"id": "world", "type": LiveGraphObserverWorld},
				map[string]any{"id": "visual", "type": LiveGraphDetectorVisual, "inputs": []any{"world"}, "config": map[string]any{"target": "Settings"}},
				map[string]any{"id": "act", "type": LiveGraphPolicyReactive, "inputs": []any{"visual"}},
				map[string]any{"id": "plan", "type": LiveGraphBridgePlan, "inputs": []any{"act"}},
				map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"plan"}},
			},
		},
		"requires target": {
			"output": "verify",
			"nodes": []any{
				map[string]any{"id": "frame", "type": LiveGraphObserverFrame},
				map[string]any{"id": "visual", "type": LiveGraphDetectorVisual, "inputs": []any{"frame"}},
				map[string]any{"id": "act", "type": LiveGraphPolicyReactive, "inputs": []any{"visual"}},
				map[string]any{"id": "plan", "type": LiveGraphBridgePlan, "inputs": []any{"act"}},
				map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"plan"}},
			},
		},
		"rejects target and goal": {
			"output": "verify",
			"nodes": []any{
				map[string]any{"id": "frame", "type": LiveGraphObserverFrame},
				map[string]any{"id": "visual", "type": LiveGraphDetectorVisual, "inputs": []any{"frame"}, "config": map[string]any{"target": "Settings", "from_goal": true}},
				map[string]any{"id": "act", "type": LiveGraphPolicyReactive, "inputs": []any{"visual"}},
				map[string]any{"id": "plan", "type": LiveGraphBridgePlan, "inputs": []any{"act"}},
				map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"plan"}},
			},
		},
		"rejects out of range confidence": {
			"output": "verify",
			"nodes": []any{
				map[string]any{"id": "frame", "type": LiveGraphObserverFrame},
				map[string]any{"id": "visual", "type": LiveGraphDetectorVisual, "inputs": []any{"frame"}, "config": map[string]any{"from_goal": true, "confidence_threshold": 1.2}},
				map[string]any{"id": "act", "type": LiveGraphPolicyReactive, "inputs": []any{"visual"}},
				map[string]any{"id": "plan", "type": LiveGraphBridgePlan, "inputs": []any{"act"}},
				map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"plan"}},
			},
		},
	} {
		_, err := DecodeLiveGraphSpec(document)
		require.Error(t, err, name)
	}
}

func TestLiveGraphVisualDetectorExecutesTapThroughAgentLoop(t *testing.T) {
	frameBytes := testFramePNG(t, func(int, int) bool { return false })
	fixture := &liveFrameAgentFixture{
		Strategy: fakes.New("live-visual-agent", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot),
		frame:    strategy.Frame{Width: 800, Height: 600, Scale: 1, MediaType: "image/png", Bytes: frameBytes},
	}
	db, err := sql.Open("sqlite", "file:live-visual-agent?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)
	gateway := &visualInferenceFixture{}
	svc.SetVisualInferenceRunner(gateway)
	const deviceID = "live-visual-device"
	svc.devices.Upsert(devicedomain.Record{ID: deviceID, StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})

	document := map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "world", "type": LiveGraphObserverWorld},
			map[string]any{
				"id": "done", "type": LiveGraphPolicyRules, "inputs": []any{"world"},
				"config": map[string]any{"rules": []any{map[string]any{
					"when": map[string]any{"field": "history_length", "op": "gt", "value": 0},
					"plan": map[string]any{"goal_met": true},
				}}},
			},
			map[string]any{"id": "frame", "type": LiveGraphObserverFrame, "when": map[string]any{"input": "world", "field": "history_length", "op": "equals", "value": 0}},
			map[string]any{
				"id": "visual", "type": LiveGraphDetectorVisual, "inputs": []any{"frame"},
				"when":   map[string]any{"input": "world", "field": "history_length", "op": "equals", "value": 0},
				"config": map[string]any{"from_goal": true},
			},
			map[string]any{"id": "act", "type": LiveGraphPolicyReactive, "inputs": []any{"visual"}, "when": map[string]any{"input": "world", "field": "history_length", "op": "equals", "value": 0}},
			map[string]any{"id": "tap", "type": LiveGraphBridgePlan, "inputs": []any{"act"}, "when": map[string]any{"input": "world", "field": "history_length", "op": "equals", "value": 0}},
			map[string]any{
				"id": "choose", "type": LiveGraphSelectFirst, "inputs": []any{"done", "tap"},
				"config": map[string]any{"predicate": map[string]any{"field": "confident", "op": "equals", "value": true}},
			},
			map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"choose"}},
		},
	}
	spec, err := DecodeLiveGraphSpec(document)
	require.NoError(t, err)
	ctx, err := internalflows.WithAgentRuntimeOptions(context.Background(), internalflows.AgentRuntimeOptions{GraphSpec: &spec})
	require.NoError(t, err)
	policy := internalflows.DefaultAgentPolicy()
	policy.MaxIterations = 2
	run, err := svc.StartAgentWithAssertions(ctx, "tap the Settings icon", deviceID, "operator", true, false, policy, false, AgentOutcomeAssertions{})
	require.NoError(t, err)
	require.Len(t, fixture.Calls(), 1, "%+v", run.Result.Chapters)
	pointer := fixture.Calls()[0].Pointer
	require.NotNil(t, pointer)
	require.Equal(t, "tap", pointer.Kind)
	require.True(t, pointer.Normalized)
	require.InDelta(t, 0.25, pointer.X, 0.001)
	require.InDelta(t, 0.4, pointer.Y, 0.001)
	require.NotNil(t, gateway.request)
	require.Equal(t, "locate.visual", gateway.request.GetRole())
	require.Len(t, gateway.request.GetAttachments(), 1)
	require.Len(t, run.InferenceCalls, 1, "a live visual grounding call must be attributed to the run and route outcome")
	require.Equal(t, internalflows.LocateVisualRole, run.InferenceCalls[0].Role)
	require.Equal(t, "ollama", run.InferenceCalls[0].Provider)
	require.Equal(t, "vision-fixture", run.InferenceCalls[0].Model)
	require.Equal(t, "selected", run.InferenceCalls[0].Outcome)
	require.NotNil(t, run.StageMetrics.Graph)
	require.True(t, run.StageMetrics.GraphUsedGateway)
	require.Equal(t, 2, run.StageMetrics.Graph.Nodes["verify"].Executions)
	require.Zero(t, run.StageMetrics.Graph.Nodes["verify"].Errors)
}

func TestLiveGraphVisualDetectorSessionRunReportsInferenceEvidence(t *testing.T) {
	frameBytes := testFramePNG(t, func(int, int) bool { return false })
	fixture := &liveFrameAgentFixture{
		Strategy: fakes.New("live-visual-session", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot),
		frame:    strategy.Frame{Width: 800, Height: 600, Scale: 1, MediaType: "image/png", Bytes: frameBytes},
	}
	db, err := sql.Open("sqlite", "file:live-visual-session?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewWithDB(strategyregistry.New(fixture), db, evidenceRoots(t))
	require.NoError(t, err)
	svc.SetVisualInferenceRunner(&visualInferenceFixture{})
	const deviceID = "live-visual-session-device"
	svc.devices.Upsert(devicedomain.Record{ID: deviceID, StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	session, err := svc.CreateAgentSession(context.Background(), AgentSessionCreateInput{
		Owner: "operator", DeviceID: deviceID, Goal: "tap the Settings icon", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	document := map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "world", "type": LiveGraphObserverWorld},
			map[string]any{
				"id": "done", "type": LiveGraphPolicyRules, "inputs": []any{"world"},
				"config": map[string]any{"rules": []any{map[string]any{
					"when": map[string]any{"field": "history_length", "op": "gt", "value": 0},
					"plan": map[string]any{"goal_met": true},
				}}},
			},
			map[string]any{"id": "frame", "type": LiveGraphObserverFrame, "when": map[string]any{"input": "world", "field": "history_length", "op": "equals", "value": 0}},
			map[string]any{
				"id": "visual", "type": LiveGraphDetectorVisual, "inputs": []any{"frame"},
				"when":   map[string]any{"input": "world", "field": "history_length", "op": "equals", "value": 0},
				"config": map[string]any{"from_goal": true},
			},
			map[string]any{"id": "act", "type": LiveGraphPolicyReactive, "inputs": []any{"visual"}, "when": map[string]any{"input": "world", "field": "history_length", "op": "equals", "value": 0}},
			map[string]any{"id": "tap", "type": LiveGraphBridgePlan, "inputs": []any{"act"}, "when": map[string]any{"input": "world", "field": "history_length", "op": "equals", "value": 0}},
			map[string]any{
				"id": "choose", "type": LiveGraphSelectFirst, "inputs": []any{"done", "tap"},
				"config": map[string]any{"predicate": map[string]any{"field": "confident", "op": "equals", "value": true}},
			},
			map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"choose"}},
		},
	}
	started, err := svc.StartAgentSessionRun(context.Background(), "operator", session.ID, AgentSessionRunInput{
		ExpectedRevision: sessionRevision(t, svc, "operator", session.ID), SkillAvailable: true,
		ObservationPreference: internalflows.ObservationImageOnly, MaxIterations: 2, Graph: document,
	})
	require.NoError(t, err)
	require.NotEmpty(t, started.ActiveRunID)
	require.Eventually(t, func() bool {
		current, getErr := svc.GetAgentSession("operator", session.ID)
		return getErr == nil && current.ActiveRunID == "" && len(current.Runs) == 1 && current.Runs[0].State != "running"
	}, 5*time.Second, 20*time.Millisecond)
	final, err := svc.GetAgentSession("operator", session.ID)
	require.NoError(t, err)
	require.Equal(t, 1, final.Runs[0].InferenceCalls, "session summary must attribute the live visual gateway call")
	require.Equal(t, 1, final.Runs[0].ActionAttempts)
	require.Equal(t, 1, final.Runs[0].ActionCompletions)
	require.Len(t, fixture.Calls(), 1)
}

func TestLiveGraphVisualFailureReasonPropagatesToPlannerError(t *testing.T) {
	document := map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "frame", "type": LiveGraphObserverFrame},
			map[string]any{"id": "visual", "type": LiveGraphDetectorVisual, "inputs": []any{"frame"}, "config": map[string]any{"target": "Settings"}},
			map[string]any{"id": "act", "type": LiveGraphPolicyReactive, "inputs": []any{"visual"}},
			map[string]any{"id": "plan", "type": LiveGraphBridgePlan, "inputs": []any{"act"}},
			map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"plan"}},
		},
	}
	spec, err := DecodeLiveGraphSpec(document)
	require.NoError(t, err)
	locator := func(context.Context, string, internalflows.Frame) (internalflows.Result, error) {
		return internalflows.Result{}, &internalflows.UnavailableError{Reason: "vision_route_unavailable"}
	}
	planner, err := NewLiveGraphPlanner(spec, nil, WithLiveGraphVisualLocator(locator))
	require.NoError(t, err)
	frameBytes := testFramePNG(t, func(int, int) bool { return false })
	world := internalflows.AgentWorld{
		Goal: "open Settings", StepKinds: []string{"tap"},
		FrameAvailable: true, FrameMediaType: "image/png", FrameWidth: 800, FrameHeight: 600, FrameBytes: frameBytes,
	}
	_, _, err = planner.PlanWithEvidence(context.Background(), world)
	require.ErrorContains(t, err, "vision_unavailable: vision_route_unavailable")
}
