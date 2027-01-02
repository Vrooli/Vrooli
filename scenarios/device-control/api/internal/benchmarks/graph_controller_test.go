package benchmarks

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/agentgraph"
)

func heuristic2048Graph() map[string]any {
	return map[string]any{
		"output": "execute",
		"nodes": []any{
			map[string]any{"id": "state", "type": GraphObserverOracle},
			map[string]any{"id": "project", "type": GraphTransformerProject, "inputs": []any{"state"}, "config": map[string]any{"fields": []any{"grid"}}},
			map[string]any{"id": "fast", "type": GraphPolicyHeuristic, "inputs": []any{"project"}},
			map[string]any{"id": "verify", "type": GraphVerifierAction, "inputs": []any{"fast"}},
			map[string]any{"id": "execute", "type": GraphExecutorBrowser, "inputs": []any{"verify"}},
		},
	}
}

func model2048Graph(style string, historyMax int) map[string]any {
	return map[string]any{
		"output": "execute",
		"nodes": []any{
			map[string]any{"id": "state", "type": GraphObserverOracle},
			map[string]any{"id": "project", "type": GraphTransformerProject, "inputs": []any{"state"}, "config": map[string]any{"fields": []any{"grid"}}},
			map[string]any{"id": "history", "type": GraphMemoryRecent, "config": map[string]any{"max": historyMax}},
			map[string]any{"id": "slow", "type": GraphPolicyOllama, "inputs": []any{"project", "history"}, "config": map[string]any{"prompt_style": style}},
			map[string]any{"id": "verify", "type": GraphVerifierAction, "inputs": []any{"slow"}},
			map[string]any{"id": "execute", "type": GraphExecutorBrowser, "inputs": []any{"verify"}},
		},
	}
}

func cascade2048Graph() map[string]any {
	return map[string]any{
		"output": "execute",
		"nodes": []any{
			map[string]any{"id": "state", "type": GraphObserverOracle},
			map[string]any{"id": "project", "type": GraphTransformerProject, "inputs": []any{"state"}, "config": map[string]any{"fields": []any{"grid"}}},
			map[string]any{"id": "fast", "type": GraphPolicyHeuristic, "inputs": []any{"project"}},
			map[string]any{"id": "route", "type": GraphRouterRule, "inputs": []any{"fast"}, "config": map[string]any{
				"rules":   []any{map[string]any{"field": "confident", "op": "equals", "value": true, "route": "heuristic"}},
				"default": "model",
			}},
			map[string]any{"id": "slow", "type": GraphPolicyOllama, "inputs": []any{"project"}, "when": map[string]any{"input": "route", "op": "equals", "value": "model"}},
			map[string]any{"id": "choose", "type": GraphSelectFirst, "inputs": []any{"fast", "slow"}, "config": map[string]any{
				"predicate": map[string]any{"field": "confident", "op": "equals", "value": true},
			}},
			map[string]any{"id": "verify", "type": GraphVerifierAction, "inputs": []any{"choose"}},
			map[string]any{"id": "execute", "type": GraphExecutorBrowser, "inputs": []any{"verify"}},
		},
	}
}

func graphController(id string, graph map[string]any, extra map[string]any) ControllerSpec {
	options := map[string]any{"graph": graph, "poll_ms": 1}
	for key, value := range extra {
		options[key] = value
	}
	return ControllerSpec{ID: id, Kind: ControllerGraphBrowser, Options: options}
}

func reactionFrameGraph() map[string]any {
	return map[string]any{
		"output": "execute",
		"nodes": []any{
			map[string]any{"id": "frame", "type": GraphObserverFrame},
			map[string]any{"id": "detect", "type": GraphDetectorColor, "inputs": []any{"frame"}, "config": map[string]any{
				"regions": []any{map[string]any{
					"center": []any{400, 300},
					"offsets": []any{
						[]any{-80, -50}, []any{80, -50}, []any{-80, 50}, []any{80, 50}, []any{-50, -20},
					},
					"min_matches": 3,
				}},
				"predicate": map[string]any{"min_green": 111, "min_green_over_red": 31, "min_green_over_blue": 31},
			}},
			map[string]any{"id": "click", "type": GraphPolicyReactive, "inputs": []any{"detect"}},
			map[string]any{"id": "execute", "type": GraphExecutorBrowser, "inputs": []any{"click"}},
		},
	}
}

func whackFrameGraph() map[string]any {
	regions := []any{}
	for _, center := range moleCenters {
		regions = append(regions, map[string]any{
			"center": []any{center[0], center[1]},
			"offsets": []any{
				[]any{0, 0}, []any{-12, 0}, []any{12, 0}, []any{0, -12}, []any{0, 12},
			},
			"min_matches": 3,
		})
	}
	return map[string]any{
		"output": "execute",
		"nodes": []any{
			map[string]any{"id": "frame", "type": GraphObserverFrame},
			map[string]any{"id": "detect", "type": GraphDetectorColor, "inputs": []any{"frame"}, "config": map[string]any{
				"regions": regions,
				"predicate": map[string]any{
					"min_red": 131, "max_green": 124, "max_blue": 89, "min_red_over_green": 41,
				},
			}},
			map[string]any{"id": "click", "type": GraphPolicyReactive, "inputs": []any{"detect"}, "config": map[string]any{"cooldown_ms": 80}},
			map[string]any{"id": "execute", "type": GraphExecutorBrowser, "inputs": []any{"click"}},
		},
	}
}

func aimFrameGraph() map[string]any {
	return map[string]any{
		"output": "execute",
		"nodes": []any{
			map[string]any{"id": "frame", "type": GraphObserverFrame},
			map[string]any{"id": "detect", "type": GraphDetectorBlob, "inputs": []any{"frame"}, "config": map[string]any{
				"predicate": map[string]any{
					"min_blue": 200, "max_red": 100, "max_green": 150,
					"min_blue_over_red": 100, "min_blue_over_green": 80,
				},
				"stride": 8, "min_pixels": 4,
			}},
			map[string]any{"id": "track", "type": GraphTrackerLinear, "inputs": []any{"detect"}, "config": map[string]any{
				"horizon_ms": 0, "reset_distance": 120,
			}},
			map[string]any{"id": "click", "type": GraphPolicyTracker, "inputs": []any{"track"}, "config": map[string]any{
				"target": "predicted", "min_samples": 1,
			}},
			map[string]any{"id": "execute", "type": GraphExecutorBrowser, "inputs": []any{"click"}},
		},
	}
}

func typingFrameGraph() map[string]any {
	return map[string]any{
		"output": "execute",
		"nodes": []any{
			map[string]any{"id": "frame", "type": GraphObserverFrame},
			map[string]any{"id": "ocr", "type": GraphObserverOCR, "inputs": []any{"frame"}, "config": map[string]any{
				"roi": []any{20, 60, 760, 160}, "language": "eng", "psm": 6, "scale": 2, "min_confidence": 0,
			}},
			map[string]any{"id": "type", "type": GraphPolicyText, "inputs": []any{"ocr"}, "config": map[string]any{
				"focus": []any{400, 328}, "normalize": "collapse", "max_chars": 200,
			}},
			map[string]any{"id": "execute", "type": GraphExecutorBrowser, "inputs": []any{"type"}},
		},
	}
}

func pongFrameGraph() map[string]any {
	return map[string]any{
		"output": "execute",
		"nodes": []any{
			map[string]any{"id": "frame", "type": GraphObserverFrame},
			map[string]any{"id": "ball_detect", "type": GraphDetectorBlob, "inputs": []any{"frame"}, "config": map[string]any{
				"predicate": map[string]any{
					"min_red": 200, "min_green": 120, "max_blue": 100,
					"min_red_over_blue": 100, "min_green_over_blue": 60,
				},
				"stride": 4, "min_pixels": 2,
			}},
			map[string]any{"id": "paddle_detect", "type": GraphDetectorBlob, "inputs": []any{"frame"}, "config": map[string]any{
				"predicate": map[string]any{"min_red": 230, "min_green": 230, "min_blue": 230},
				"roi":       []any{0, 0, 120, 600}, "stride": 4, "min_pixels": 6,
			}},
			map[string]any{"id": "ball_track", "type": GraphTrackerLinear, "inputs": []any{"ball_detect"}, "config": map[string]any{
				"horizon_ms": 100, "smoothing": 0.5, "reset_distance": 150, "stale_ms": 500,
			}},
			map[string]any{"id": "paddle_track", "type": GraphTrackerLinear, "inputs": []any{"paddle_detect"}, "config": map[string]any{
				"horizon_ms": 0, "smoothing": 0.5, "reset_distance": 60, "stale_ms": 500,
			}},
			map[string]any{"id": "drive", "type": GraphPolicyControl, "inputs": []any{"ball_track", "paddle_track"}, "config": map[string]any{
				"axis": "y", "deadband": 14, "negative_key": "ArrowUp", "positive_key": "ArrowDown", "cooldown_ms": 25,
			}},
			map[string]any{"id": "execute", "type": GraphExecutorBrowser, "inputs": []any{"drive"}},
		},
	}
}

func reactionVLMGraph() map[string]any {
	return map[string]any{
		"output": "execute",
		"nodes": []any{
			map[string]any{"id": "frame", "type": GraphObserverFrame},
			map[string]any{"id": "vlm", "type": GraphDetectorVLM, "inputs": []any{"frame"}, "config": map[string]any{
				"mode":   "presence",
				"prompt": "The reaction target box is ready when its background is green, not pale gray-green.",
			}},
			map[string]any{"id": "click", "type": GraphPolicyReactive, "inputs": []any{"vlm"}, "config": map[string]any{
				"click": []any{400, 300},
			}},
			map[string]any{"id": "execute", "type": GraphExecutorBrowser, "inputs": []any{"click"}},
		},
	}
}

func decodeDetectorConfig(t *testing.T, graph map[string]any) graphColorDetectorConfig {
	t.Helper()
	for _, raw := range graph["nodes"].([]any) {
		node := raw.(map[string]any)
		if node["id"] != "detect" {
			continue
		}
		encoded, err := json.Marshal(node["config"])
		require.NoError(t, err)
		var cfg graphColorDetectorConfig
		require.NoError(t, json.Unmarshal(encoded, &cfg))
		return cfg
	}
	t.Fatal("detect node not found")
	return graphColorDetectorConfig{}
}

func TestGraphConfigValidationRejectsMalformedArchitectures(t *testing.T) {
	_, err := resolveGraphConfig(ControllerSpec{ID: "g", Kind: ControllerGraphBrowser})
	require.ErrorContains(t, err, "requires a graph option")

	unknown := heuristic2048Graph()
	unknown["nodes"].([]any)[2].(map[string]any)["type"] = "policy.magic"
	_, err = resolveGraphConfig(graphController("g", unknown, nil))
	require.ErrorContains(t, err, "unknown component type")

	noExecutor := map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "state", "type": GraphObserverOracle},
			map[string]any{"id": "fast", "type": GraphPolicyHeuristic, "inputs": []any{"state"}},
			map[string]any{"id": "verify", "type": GraphVerifierAction, "inputs": []any{"fast"}},
		},
	}
	_, err = resolveGraphConfig(graphController("g", noExecutor, nil))
	require.ErrorContains(t, err, "requires at least one executor.browser")

	noPolicy := map[string]any{
		"output": "execute",
		"nodes": []any{
			map[string]any{"id": "state", "type": GraphObserverOracle},
			map[string]any{"id": "execute", "type": GraphExecutorBrowser, "inputs": []any{"state"}},
		},
	}
	_, err = resolveGraphConfig(graphController("g", noPolicy, nil))
	require.ErrorContains(t, err, "requires at least one policy node")

	cycle := map[string]any{
		"output": "a",
		"nodes": []any{
			map[string]any{"id": "a", "type": GraphTransformerProject, "inputs": []any{"b"}, "config": map[string]any{"fields": []any{"grid"}}},
			map[string]any{"id": "b", "type": GraphTransformerProject, "inputs": []any{"a"}, "config": map[string]any{"fields": []any{"grid"}}},
		},
	}
	_, err = resolveGraphConfig(graphController("g", cycle, nil))
	require.ErrorContains(t, err, "dependency cycle")

	badRoute := cascade2048Graph()
	badRoute["nodes"].([]any)[3].(map[string]any)["config"] = map[string]any{
		"rules":   []any{map[string]any{"field": "confident", "op": "matches", "value": true, "route": "heuristic"}},
		"default": "model",
	}
	_, err = resolveGraphConfig(graphController("g", badRoute, nil))
	require.ErrorContains(t, err, "unknown condition operator")

	badStyle := model2048Graph("verbose", 2)
	_, err = resolveGraphConfig(graphController("g", badStyle, map[string]any{"model": "test-model"}))
	require.ErrorContains(t, err, "prompt_style must be direct or guided")

	badInput := heuristic2048Graph()
	badInput["nodes"].([]any)[2].(map[string]any)["config"] = map[string]any{"state_input": "missing"}
	_, err = resolveGraphConfig(graphController("g", badInput, nil))
	require.ErrorContains(t, err, "state_input")

	projectFields := heuristic2048Graph()
	projectFields["nodes"].([]any)[1].(map[string]any)["config"] = map[string]any{"fields": []any{}}
	_, err = resolveGraphConfig(graphController("g", projectFields, nil))
	require.ErrorContains(t, err, "at least one projected field")
}

func TestGraphGateChecksFixtureAndOnlyProbesModelWhenUsed(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	game2048, _ := catalog.Benchmark("2048")
	reaction, _ := catalog.Benchmark("reaction-time")
	oracle := NewPlaygroundOracle()
	runner := &ScriptedRunner{
		Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner",
		Browser: fakeBrowserFactory{session: &fakeModel2048Session{oracle: oracle}},
	}

	require.NoError(t, runner.Gate(context.Background(), game2048, graphController("fast", heuristic2048Graph(), nil)))
	require.NoError(t, runner.Gate(context.Background(), reaction, graphController("visual", reactionFrameGraph(), nil)))
	aim, _ := catalog.Benchmark("aim-trainer")
	require.NoError(t, runner.Gate(context.Background(), aim, graphController("aim-visual", aimFrameGraph(), nil)))
	typing, _ := catalog.Benchmark("typing-test")
	require.NoError(t, runner.Gate(context.Background(), typing, graphController("typing-ocr", typingFrameGraph(), nil)))
	pong, _ := catalog.Benchmark("pong")
	require.NoError(t, runner.Gate(context.Background(), pong, graphController("pong-control", pongFrameGraph(), nil)))
	require.ErrorContains(t, runner.Gate(context.Background(), reaction, graphController("typing-ocr", typingFrameGraph(), nil)), "does not support node type")
	require.ErrorContains(t, runner.Gate(context.Background(), reaction, graphController("pong-control", pongFrameGraph(), nil)), "does not support node type")
	require.ErrorContains(t, runner.Gate(context.Background(), reaction, graphController("fast", heuristic2048Graph(), nil)), "does not support node type")
	require.ErrorContains(t, runner.Gate(context.Background(), game2048, graphController("visual", reactionFrameGraph(), nil)), "does not support frame node type")
	require.ErrorContains(t, runner.Gate(context.Background(), game2048, graphController("model", model2048Graph("direct", 2), nil)), "requires a model option")

	fake := &fakeOllama{model: "test-model"}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()
	require.NoError(t, runner.Gate(context.Background(), game2048, graphController("model", model2048Graph("direct", 2), map[string]any{"endpoint": server.URL, "model": "test-model"})))
	require.ErrorContains(t, runner.Gate(context.Background(), game2048, graphController("model", model2048Graph("direct", 2), map[string]any{"endpoint": server.URL, "model": "missing-model"})), "not available")
}

func TestGraphRunnerExecutesHeuristicPipelineWithNodeProfile(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	benchmark, _ := catalog.Benchmark("2048")
	oracle := NewPlaygroundOracle()
	session := &fakeModel2048Session{oracle: oracle}
	runner := &ScriptedRunner{Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner", Browser: fakeBrowserFactory{session: session}}
	result, err := runner.Execute(context.Background(), TrialSpec{
		Benchmark:  benchmark,
		Controller: graphController("heuristic-graph", heuristic2048Graph(), nil),
		Seed:       1, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	require.NotNil(t, result.Metric)
	require.Equal(t, 128.0, *result.Metric)
	require.Equal(t, 2, result.Actions)
	require.Zero(t, result.InferenceCalls)
	require.Len(t, session.keys, 2)
	graphEvidence, ok := result.Evidence["graph"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, 2, graphEvidence["ticks"])
	nodes, ok := graphEvidence["nodes"].(map[string]agentgraph.NodeStats)
	require.True(t, ok)
	require.Equal(t, 2, nodes["fast"].Executions)
	require.Equal(t, 2, nodes["execute"].Executions)
	require.Zero(t, nodes["fast"].Calls)
}

func TestGraphRunnerModelPolicyRecordsPerNodeTokens(t *testing.T) {
	fake := &fakeOllama{model: "test-model", actions: []string{`{"action":"left"}`, `{"action":"right"}`}, prompt: 11, eval: 3}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	benchmark, _ := catalog.Benchmark("2048")
	oracle := NewPlaygroundOracle()
	session := &fakeModel2048Session{oracle: oracle}
	runner := &ScriptedRunner{Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner", Browser: fakeBrowserFactory{session: session}}
	result, err := runner.Execute(context.Background(), TrialSpec{
		Benchmark: benchmark,
		Controller: graphController("model-graph", model2048Graph("guided", 1), map[string]any{
			"endpoint": server.URL, "model": "test-model",
		}),
		Seed: 1, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Equal(t, 2, result.Actions)
	require.Equal(t, 2, result.InferenceCalls)
	require.Equal(t, 22, result.InputTokens)
	require.Equal(t, 6, result.OutputTokens)
	require.Equal(t, "test-model", result.Evidence["model"])
	graphEvidence := result.Evidence["graph"].(map[string]any)
	nodes := graphEvidence["nodes"].(map[string]agentgraph.NodeStats)
	require.Equal(t, 2, nodes["slow"].Calls)
	require.Equal(t, 22, nodes["slow"].InputTokens)
	require.Equal(t, 6, nodes["slow"].OutputTokens)
	require.Equal(t, 2, nodes["history"].Executions)
	fake.mu.Lock()
	require.Len(t, fake.requests, 2)
	require.Contains(t, fake.requests[0].Messages[0].Content, "Silently compare")
	require.Contains(t, fake.requests[1].Messages[1].Content, "Recent actions:")
	fake.mu.Unlock()
}

func TestGraphCascadeSkipsModelWhenHeuristicIsConfident(t *testing.T) {
	fake := &fakeOllama{model: "test-model", actions: []string{`{"action":"left"}`}}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	benchmark, _ := catalog.Benchmark("2048")
	oracle := NewPlaygroundOracle()
	session := &fakeModel2048Session{oracle: oracle}
	runner := &ScriptedRunner{Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner", Browser: fakeBrowserFactory{session: session}}
	result, err := runner.Execute(context.Background(), TrialSpec{
		Benchmark: benchmark,
		Controller: graphController("cascade", cascade2048Graph(), map[string]any{
			"endpoint": server.URL, "model": "test-model",
		}),
		Seed: 1, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Zero(t, result.InferenceCalls, "confident heuristic turns must never call the model")
	fake.mu.Lock()
	require.Empty(t, fake.requests)
	fake.mu.Unlock()
	nodes := result.Evidence["graph"].(map[string]any)["nodes"].(map[string]agentgraph.NodeStats)
	require.Equal(t, 2, nodes["fast"].Executions)
	require.Equal(t, 2, nodes["route"].Executions)
	require.Equal(t, 2, nodes["slow"].Skips)
	require.Equal(t, 0, nodes["slow"].Executions)
}

func TestGraphHeuristicReportsDeductionConfidenceOnMinesweeper(t *testing.T) {
	host := &graphBrowserHost{fixture: "minesweeper"}
	certainObservation := map[string]any{
		"revealed": []any{[]any{0.0, -1.0}},
		"flagged":  []any{[]any{false, false}},
	}
	action, confident, err := host.Heuristic(context.Background(), certainObservation)
	require.NoError(t, err)
	require.True(t, confident)
	require.Equal(t, "reveal", action["action"])
	require.Equal(t, 0, action["row"])
	require.Equal(t, 1, action["col"])

	uncertainObservation := map[string]any{
		"revealed": []any{[]any{1.0, -1.0}, []any{-1.0, -1.0}},
		"flagged":  []any{[]any{false, false}, []any{false, false}},
	}
	action, confident, err = host.Heuristic(context.Background(), uncertainObservation)
	require.NoError(t, err)
	require.False(t, confident)
	require.Equal(t, "reveal", action["action"])
}

func TestGraphFrameVisualPipelineWaitsDetectsAndClicks(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	benchmark, _ := catalog.Benchmark("reaction-time")
	oracle := NewPlaygroundOracle()
	session := &fakePlaygroundSession{oracle: oracle}
	runner := &ScriptedRunner{
		Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner",
		Browser: fakeBrowserFactory{session: session},
	}
	result, err := runner.Execute(context.Background(), TrialSpec{
		Benchmark:  benchmark,
		Controller: graphController("reaction-visual", reactionFrameGraph(), map[string]any{"poll_ms": 1}),
		Seed:       1, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	require.NotNil(t, result.Metric)
	require.Equal(t, 120.5, *result.Metric)
	require.Equal(t, 1, result.Actions)
	require.GreaterOrEqual(t, result.ObservationCalls, 2)
	require.Zero(t, result.InferenceCalls)
	session.mu.Lock()
	require.Equal(t, 1, session.clicks)
	require.GreaterOrEqual(t, session.frames, 2)
	session.mu.Unlock()
	graphEvidence, ok := result.Evidence["graph"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, 2, graphEvidence["ticks"])
	nodes := graphEvidence["nodes"].(map[string]agentgraph.NodeStats)
	require.Equal(t, 2, nodes["frame"].Executions)
	require.Equal(t, 2, nodes["detect"].Executions)
	require.Equal(t, 2, nodes["click"].Executions)
	require.Equal(t, 2, nodes["execute"].Executions)
}

func TestGraphColorDetectorFindsMoleAtDeclaredRegion(t *testing.T) {
	cfg := decodeDetectorConfig(t, whackFrameGraph())
	white := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			white.Set(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	empty := graphColorDetect(cfg, white)
	require.Equal(t, false, empty["found"])

	withMole := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			withMole.Set(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	for _, offset := range [][2]int{{0, 0}, {-12, 0}, {12, 0}, {0, -12}, {0, 12}} {
		withMole.Set(600+offset[0], 440+offset[1], color.RGBA{150, 90, 50, 255})
	}
	found := graphColorDetect(cfg, withMole)
	require.Equal(t, true, found["found"])
	require.Equal(t, 600.0, found["x"])
	require.Equal(t, 440.0, found["y"])
	require.Equal(t, 8, found["region"])
	require.EqualValues(t, 5, found["matched"])
}

func TestGraphReactivePolicyCooldownAndFrameValidation(t *testing.T) {
	state := map[string]any{}
	call := agentgraph.Call{State: state}
	cfg := graphReactivePolicyConfig{CooldownMS: 100}
	detector := map[string]any{"found": true, "x": 400.0, "y": 300.0}
	first := graphReactiveDecision(call, cfg, detector)
	firstMap := first.Value.(map[string]any)
	require.Equal(t, "click", firstMap["action"])
	second := graphReactiveDecision(call, cfg, detector)
	secondMap := second.Value.(map[string]any)
	require.Equal(t, "wait", secondMap["action"])
	require.Equal(t, "cooldown", secondMap["reason"])
	state["last_click_ns"] = time.Now().Add(-time.Second).UnixNano()
	third := graphReactiveDecision(call, cfg, detector)
	require.Equal(t, "click", third.Value.(map[string]any)["action"])
	miss := graphReactiveDecision(call, cfg, map[string]any{"found": false})
	require.Equal(t, "not_found", miss.Value.(map[string]any)["reason"])

	invalidPredicate := reactionFrameGraph()
	invalidPredicate["nodes"].([]any)[1].(map[string]any)["config"].(map[string]any)["predicate"] = map[string]any{}
	_, err := resolveGraphConfig(graphController("g", invalidPredicate, nil))
	require.ErrorContains(t, err, "at least one threshold")

	badCenter := reactionFrameGraph()
	badCenter["nodes"].([]any)[1].(map[string]any)["config"].(map[string]any)["regions"] = []any{map[string]any{"center": []any{900, 300}}}
	_, err = resolveGraphConfig(graphController("g", badCenter, nil))
	require.ErrorContains(t, err, "inside 800x600")

	badMatches := reactionFrameGraph()
	badMatches["nodes"].([]any)[1].(map[string]any)["config"].(map[string]any)["regions"] = []any{map[string]any{
		"center": []any{400, 300}, "offsets": []any{[]any{0, 0}}, "min_matches": 3,
	}}
	_, err = resolveGraphConfig(graphController("g", badMatches, nil))
	require.ErrorContains(t, err, "min_matches must be between 1 and 1")

	badDetectorInput := reactionFrameGraph()
	badDetectorInput["nodes"] = append(badDetectorInput["nodes"].([]any), map[string]any{"id": "other", "type": GraphExecutorBrowser, "inputs": []any{"frame"}})
	badDetectorInput["nodes"].([]any)[1].(map[string]any)["inputs"] = []any{"other"}
	_, err = resolveGraphConfig(graphController("g", badDetectorInput, nil))
	require.ErrorContains(t, err, "requires an observer.frame input")

	badPolicyInput := reactionFrameGraph()
	badPolicyInput["nodes"].([]any)[2].(map[string]any)["inputs"] = []any{"frame"}
	_, err = resolveGraphConfig(graphController("g", badPolicyInput, nil))
	require.ErrorContains(t, err, "requires a detector input")

	badClick := reactionFrameGraph()
	badClick["nodes"].([]any)[2].(map[string]any)["config"] = map[string]any{"click": []any{900, 300}}
	_, err = resolveGraphConfig(graphController("g", badClick, nil))
	require.ErrorContains(t, err, "click must be [x,y] inside 800x600")

	badCooldown := reactionFrameGraph()
	badCooldown["nodes"].([]any)[2].(map[string]any)["config"] = map[string]any{"cooldown_ms": -1}
	_, err = resolveGraphConfig(graphController("g", badCooldown, nil))
	require.ErrorContains(t, err, "cooldown_ms must be between 0 and 10000")
}

type aimVisualSession struct {
	mu     sync.Mutex
	oracle *PlaygroundOracle
	token  string
	frames int
	clicks []Point
}

func (s *aimVisualSession) Navigate(_ context.Context, address string) error {
	parsed, err := url.Parse(address)
	if err != nil {
		return err
	}
	s.token = parsed.Query().Get("token")
	s.oracle.ReportState(s.token, PlaygroundState{Phase: "active", Target: &Point{X: 400, Y: 300}, Sequence: 1})
	return nil
}

func (s *aimVisualSession) Click(_ context.Context, x, y float64) error {
	s.mu.Lock()
	s.clicks = append(s.clicks, Point{X: x, Y: y})
	s.mu.Unlock()
	s.oracle.ReportResult(s.token, PlaygroundResult{Metric: ptrFloat(3.5), Success: true, Details: map[string]any{"hits": 10, "misses": 0}})
	return nil
}

func (s *aimVisualSession) Text(context.Context, string) error { return nil }
func (s *aimVisualSession) Key(context.Context, string) error  { return nil }
func (s *aimVisualSession) Close(context.Context) error        { return nil }
func (s *aimVisualSession) Frame(context.Context) (image.Image, error) {
	s.frames++
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			img.Set(x, y, color.RGBA{244, 246, 245, 255})
		}
	}
	for y := 278; y <= 322; y++ {
		for x := 378; x <= 422; x++ {
			if (x-400)*(x-400)+(y-300)*(y-300) <= 22*22 {
				img.Set(x, y, color.RGBA{37, 99, 235, 255})
			}
		}
	}
	return img, nil
}

func ptrFloat(value float64) *float64 { return &value }

func (s *aimVisualSession) SetOracle(oracle *PlaygroundOracle) { s.oracle = oracle }

type aimVisualFactory struct {
	oracle  *PlaygroundOracle
	session *aimVisualSession
}

func (f aimVisualFactory) Open(context.Context, string) (ScriptedSession, error) {
	f.session.oracle = f.oracle
	return f.session, nil
}

func TestAimTrainerBlobTrackerGraphLocalizesAndClicksPixels(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	benchmark, _ := catalog.Benchmark("aim-trainer")
	oracle := NewPlaygroundOracle()
	session := &aimVisualSession{oracle: oracle}
	runner := &ScriptedRunner{
		Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner",
		Browser: aimVisualFactory{oracle: oracle, session: session},
	}
	result, err := runner.Execute(context.Background(), TrialSpec{
		Benchmark: benchmark, Controller: graphController("aim-visual", aimFrameGraph(), map[string]any{"poll_ms": 1}),
		Seed: 7, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	require.NotNil(t, result.Metric)
	require.Equal(t, 3.5, *result.Metric)
	require.Equal(t, 1, result.Actions)
	require.Zero(t, result.InferenceCalls)
	require.Len(t, session.clicks, 1)
	require.InDelta(t, 400, session.clicks[0].X, 4)
	require.InDelta(t, 300, session.clicks[0].Y, 4)
	graphEvidence := result.Evidence["graph"].(map[string]any)
	nodes := graphEvidence["nodes"].(map[string]agentgraph.NodeStats)
	require.Equal(t, 1, nodes["frame"].Executions)
	require.Equal(t, 1, nodes["detect"].Executions)
	require.Equal(t, 1, nodes["track"].Executions)
	require.Equal(t, 1, nodes["click"].Executions)
	require.Equal(t, 1, nodes["execute"].Executions)
	require.Zero(t, nodes["detect"].Errors)
}

func TestGraphDetectorBlobFindsLargestBlueTargetWithinROI(t *testing.T) {
	cfg := graphBlobDetectorConfig{
		Predicate: graphColorPredicate{
			MinBlue: intPtr(200), MaxRed: intPtr(100), MaxGreen: intPtr(150),
			MinBlueOverRed: 100, MinBlueOverGreen: 80,
		},
		Stride: 8, MinPixels: 4, ROI: []float64{0, 0, 400, 600},
	}
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			img.Set(x, y, color.RGBA{244, 246, 245, 255})
		}
	}
	fillBlue := func(cx, cy, radius int) {
		for y := cy - radius; y <= cy+radius; y++ {
			for x := cx - radius; x <= cx+radius; x++ {
				if (x-cx)*(x-cx)+(y-cy)*(y-cy) <= radius*radius {
					img.Set(x, y, color.RGBA{37, 99, 235, 255})
				}
			}
		}
	}
	fillBlue(120, 120, 24) // inside ROI, smaller
	fillBlue(600, 300, 40) // outside ROI, ignored
	found := graphDetectBlobs(cfg, img)
	require.Equal(t, true, found["found"])
	require.InDelta(t, 120, found["x"], 5)
	require.InDelta(t, 120, found["y"], 5)
	require.Equal(t, 1, found["components"])
	require.Greater(t, found["area"].(int), 4)

	cfg.ROI = []float64{500, 200, 200, 200}
	found = graphDetectBlobs(cfg, img)
	require.InDelta(t, 600, found["x"], 5)
	require.InDelta(t, 300, found["y"], 5)

	cfg.MinPixels = 5000
	miss := graphDetectBlobs(cfg, img)
	require.Equal(t, false, miss["found"])
}

func intPtr(value int) *int { return &value }

func TestGraphTrackerPredictsVelocityAndResetsOnJump(t *testing.T) {
	state := map[string]any{}
	cfg := graphTrackerConfig{HorizonMS: 100, ResetDistance: 80}
	first := graphTrackerUpdate(state, cfg, map[string]any{"found": true, "x": 100.0, "y": 100.0}, 1_000_000_000)
	require.Equal(t, 100.0, first["predicted_x"])
	require.Equal(t, 100.0, first["predicted_y"])
	second := graphTrackerUpdate(state, cfg, map[string]any{"found": true, "x": 120.0, "y": 90.0}, 1_100_000_000)
	require.InDelta(t, 100, second["vx"], 0.001)
	require.InDelta(t, -50, second["vy"], 0.001)
	require.InDelta(t, 130, second["predicted_x"], 0.001)
	require.InDelta(t, 85, second["predicted_y"], 0.001)
	require.Equal(t, 2, second["samples"])
	require.Equal(t, 0, second["missed"])

	// A repeated frame at a fast poll cadence must not decay velocity or count
	// as a fresh sample.
	repeated := graphTrackerUpdate(state, cfg, map[string]any{"found": true, "x": 120.0, "y": 90.0}, 1_150_000_000)
	require.Equal(t, 2, repeated["samples"])
	require.InDelta(t, 100, repeated["vx"], 0.001)
	require.InDelta(t, -50, repeated["vy"], 0.001)
	require.InDelta(t, 130, repeated["predicted_x"], 0.001)
	require.InDelta(t, 85, repeated["predicted_y"], 0.001)

	// A teleport beyond reset_distance resets velocity and does not extrapolate.
	third := graphTrackerUpdate(state, cfg, map[string]any{"found": true, "x": 500.0, "y": 400.0}, 1_200_000_000)
	require.Equal(t, 0.0, third["vx"])
	require.Equal(t, 0.0, third["vy"])
	require.Equal(t, 500.0, third["predicted_x"])
	require.Equal(t, 400.0, third["predicted_y"])
	require.Equal(t, 3, third["samples"])

	miss := graphTrackerUpdate(state, cfg, map[string]any{"found": false}, 1_300_000_000)
	require.Equal(t, false, miss["found"])
	require.Equal(t, 1, miss["missed"])
}

func TestGraphTrackerDuplicateStaleSampleResetsVelocity(t *testing.T) {
	state := map[string]any{}
	cfg := graphTrackerConfig{HorizonMS: 100, ResetDistance: 80, StaleMS: 500}
	graphTrackerUpdate(state, cfg, map[string]any{"found": true, "x": 100.0, "y": 100.0}, 1_000_000_000)
	graphTrackerUpdate(state, cfg, map[string]any{"found": true, "x": 120.0, "y": 90.0}, 1_100_000_000)
	stale := graphTrackerUpdate(state, cfg, map[string]any{"found": true, "x": 120.0, "y": 90.0}, 1_700_000_000)
	require.Equal(t, 2, stale["samples"])
	require.Equal(t, 0.0, stale["vx"])
	require.Equal(t, 0.0, stale["vy"])
	require.Equal(t, 120.0, stale["predicted_x"])
	require.Equal(t, 90.0, stale["predicted_y"])
}

func TestGraphTrackerPolicyAndBlobTrackerValidation(t *testing.T) {
	call := agentgraph.Call{State: map[string]any{}}
	tracker := map[string]any{
		"found": true, "x": 100.0, "y": 110.0,
		"predicted_x": 140.0, "predicted_y": 90.0, "samples": 2,
	}
	policy := graphTrackerPolicyConfig{Target: "predicted", MinSamples: 2, CooldownMS: 100}
	first := graphTrackerDecision(call, policy, tracker).Value.(map[string]any)
	require.Equal(t, "click", first["action"])
	require.Equal(t, 140.0, first["x"])
	require.Equal(t, 90.0, first["y"])
	require.Equal(t, true, first["predicted"])
	second := graphTrackerDecision(call, policy, tracker).Value.(map[string]any)
	require.Equal(t, "wait", second["action"])
	require.Equal(t, "cooldown", second["reason"])
	warming := graphTrackerDecision(agentgraph.Call{State: map[string]any{}}, graphTrackerPolicyConfig{MinSamples: 3}, tracker).Value.(map[string]any)
	require.Equal(t, "warming", warming["reason"])
	miss := graphTrackerDecision(call, policy, map[string]any{"found": false}).Value.(map[string]any)
	require.Equal(t, "not_found", miss["reason"])

	badPredicate := aimFrameGraph()
	badPredicate["nodes"].([]any)[1].(map[string]any)["config"].(map[string]any)["predicate"] = map[string]any{}
	_, err := resolveGraphConfig(graphController("g", badPredicate, nil))
	require.ErrorContains(t, err, "at least one threshold")

	badStride := aimFrameGraph()
	badStride["nodes"].([]any)[1].(map[string]any)["config"].(map[string]any)["stride"] = 1
	_, err = resolveGraphConfig(graphController("g", badStride, nil))
	require.ErrorContains(t, err, "stride must be between 2 and 40")

	badROI := aimFrameGraph()
	badROI["nodes"].([]any)[1].(map[string]any)["config"].(map[string]any)["roi"] = []any{700, 100, 200, 200}
	_, err = resolveGraphConfig(graphController("g", badROI, nil))
	require.ErrorContains(t, err, "roi must fit inside 800x600")

	badBlobInput := reactionFrameGraph()
	badBlobInput["nodes"] = append(badBlobInput["nodes"].([]any), map[string]any{"id": "other", "type": GraphExecutorBrowser, "inputs": []any{"frame"}})
	badBlobInput["nodes"].([]any)[1].(map[string]any)["type"] = GraphDetectorBlob
	badBlobInput["nodes"].([]any)[1].(map[string]any)["config"] = map[string]any{"predicate": map[string]any{"min_blue": 200}}
	badBlobInput["nodes"].([]any)[1].(map[string]any)["inputs"] = []any{"other"}
	_, err = resolveGraphConfig(graphController("g", badBlobInput, nil))
	require.ErrorContains(t, err, "requires an observer.frame input")

	badTracker := aimFrameGraph()
	badTracker["nodes"].([]any)[2].(map[string]any)["config"] = map[string]any{"smoothing": 2.0}
	_, err = resolveGraphConfig(graphController("g", badTracker, nil))
	require.ErrorContains(t, err, "smoothing must be between 0 and 1")

	badHorizon := aimFrameGraph()
	badHorizon["nodes"].([]any)[2].(map[string]any)["config"] = map[string]any{"horizon_ms": 2000}
	_, err = resolveGraphConfig(graphController("g", badHorizon, nil))
	require.ErrorContains(t, err, "horizon_ms must be between 0 and 1000")

	badTrackerInput := aimFrameGraph()
	badTrackerInput["nodes"].([]any)[2].(map[string]any)["inputs"] = []any{"frame"}
	_, err = resolveGraphConfig(graphController("g", badTrackerInput, nil))
	require.ErrorContains(t, err, "requires a detector input")

	badPolicyTarget := aimFrameGraph()
	badPolicyTarget["nodes"].([]any)[3].(map[string]any)["config"] = map[string]any{"target": "magic"}
	_, err = resolveGraphConfig(graphController("g", badPolicyTarget, nil))
	require.ErrorContains(t, err, "target must be observed or predicted")

	badPolicyInput2 := aimFrameGraph()
	badPolicyInput2["nodes"].([]any)[3].(map[string]any)["inputs"] = []any{"frame"}
	_, err = resolveGraphConfig(graphController("g", badPolicyInput2, nil))
	require.ErrorContains(t, err, "requires a tracker.linear input")

	badCooldown2 := aimFrameGraph()
	badCooldown2["nodes"].([]any)[3].(map[string]any)["config"] = map[string]any{"cooldown_ms": -1}
	_, err = resolveGraphConfig(graphController("g", badCooldown2, nil))
	require.ErrorContains(t, err, "cooldown_ms must be between 0 and 10000")
}

func TestTypingOCRFrGraphTypesNormalizedTextIntoFocusedInput(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	benchmark, _ := catalog.Benchmark("typing-test")
	oracle := NewPlaygroundOracle()
	session := &fakePlaygroundSession{oracle: oracle}
	original := graphOCRRunner
	graphOCRRunner = func(_ context.Context, cfg graphOCRConfig, _ image.Image) (map[string]any, error) {
		require.Equal(t, []float64{20, 60, 760, 160}, cfg.ROI)
		return map[string]any{"text": "  abc   def\n", "confidence": 96.5, "engine": "fake"}, nil
	}
	defer func() { graphOCRRunner = original }()
	runner := &ScriptedRunner{
		Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner",
		Browser: fakeBrowserFactory{session: session},
	}
	result, err := runner.Execute(context.Background(), TrialSpec{
		Benchmark: benchmark, Controller: graphController("typing-ocr", typingFrameGraph(), map[string]any{"poll_ms": 1}),
		Seed: 3, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	require.NotNil(t, result.Metric)
	require.Equal(t, 60.0, *result.Metric)
	require.Equal(t, 2, result.Actions, "focus click plus text input")
	require.Equal(t, 1, result.ObservationCalls)
	require.Zero(t, result.InferenceCalls)
	graphEvidence := result.Evidence["graph"].(map[string]any)
	require.Equal(t, 1, graphEvidence["ticks"])
	nodes := graphEvidence["nodes"].(map[string]agentgraph.NodeStats)
	require.Equal(t, 1, nodes["frame"].Executions)
	require.Equal(t, 1, nodes["ocr"].Executions)
	require.Equal(t, 1, nodes["type"].Executions)
	require.Equal(t, 1, nodes["execute"].Executions)
	require.Zero(t, nodes["execute"].Errors)
	session.mu.Lock()
	require.Equal(t, "abc def", session.text)
	session.mu.Unlock()
}

func TestTesseractTSVParserBuildsLinesWordsAndConfidence(t *testing.T) {
	raw := "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n" +
		"1\t1\t0\t0\t0\t0\t0\t0\t760\t120\t-1\t\n" +
		"5\t1\t1\t1\t1\t1\t10\t20\t100\t30\t95.5\tLocal\n" +
		"5\t1\t1\t1\t1\t2\t120\t20\t80\t30\t90.0\tcontrol\n" +
		"5\t1\t1\t1\t2\t1\t10\t60\t70\t30\t80.0\tloops\n" +
		"5\t1\t1\t1\t2\t2\t90\t60\t20\t30\t20.0\tnoise\n"
	text, lines, words, confidence := parseTesseractTSVOutput(raw, 10)
	require.Equal(t, "Local control\nloops noise", text)
	require.Equal(t, []string{"Local control", "loops noise"}, lines)
	require.Len(t, words, 4)
	require.Equal(t, "noise", words[3].Text)
	require.Equal(t, "Local", words[0].Text)
	require.Equal(t, 0, words[0].Line)
	require.Equal(t, 1, words[3].Line)
	require.InDelta(t, (95.5*5+90*7+80*5+20*5)/22.0, confidence, 0.001)

	text, lines, words, confidence = parseTesseractTSVOutput(raw, 85)
	require.Equal(t, "Local control", text)
	require.Len(t, words, 2)
	require.InDelta(t, (95.5*5+90*7)/12.0, confidence, 0.001)
	require.Len(t, lines, 1)
}

func TestGraphTextDecisionAndOCRValidationFailClosed(t *testing.T) {
	cfg := graphTextPolicyConfig{Focus: []float64{400, 328}, Normalize: "collapse", MaxChars: 20}
	call, err := graphTextDecision(cfg, map[string]any{"text": "  abc   def\n", "confidence": 97.0})
	require.NoError(t, err)
	value := call.Value.(map[string]any)
	require.Equal(t, "text", value["action"])
	require.Equal(t, "abc def", value["text"])
	require.Equal(t, []float64{400.0, 328.0}, value["focus"])
	require.Equal(t, 97.0, value["confidence"])

	trimmed, err := graphTextDecision(graphTextPolicyConfig{Normalize: "trim"}, map[string]any{"text": "  abc  "})
	require.NoError(t, err)
	require.Equal(t, "abc", trimmed.Value.(map[string]any)["text"])
	empty, err := graphTextDecision(cfg, map[string]any{"text": "  \n "})
	require.NoError(t, err)
	require.Equal(t, "wait", empty.Value.(map[string]any)["action"])
	require.Equal(t, "empty", empty.Value.(map[string]any)["reason"])
	_, err = graphTextDecision(graphTextPolicyConfig{MaxChars: 3}, map[string]any{"text": "abcdef"})
	require.ErrorContains(t, err, "max_chars")

	badROI := typingFrameGraph()
	badROI["nodes"].([]any)[1].(map[string]any)["config"].(map[string]any)["roi"] = []any{700, 100, 200, 200}
	_, err = resolveGraphConfig(graphController("g", badROI, nil))
	require.ErrorContains(t, err, "roi must fit inside 800x600")

	badLanguage := typingFrameGraph()
	badLanguage["nodes"].([]any)[1].(map[string]any)["config"].(map[string]any)["language"] = "eng;rm"
	_, err = resolveGraphConfig(graphController("g", badLanguage, nil))
	require.ErrorContains(t, err, "unsupported character")

	badPSM := typingFrameGraph()
	badPSM["nodes"].([]any)[1].(map[string]any)["config"].(map[string]any)["psm"] = 14
	_, err = resolveGraphConfig(graphController("g", badPSM, nil))
	require.ErrorContains(t, err, "psm must be between 0 and 13")

	badScale := typingFrameGraph()
	badScale["nodes"].([]any)[1].(map[string]any)["config"].(map[string]any)["scale"] = 5
	_, err = resolveGraphConfig(graphController("g", badScale, nil))
	require.ErrorContains(t, err, "scale must be between 1 and 4")

	badConfidence := typingFrameGraph()
	badConfidence["nodes"].([]any)[1].(map[string]any)["config"].(map[string]any)["min_confidence"] = 101
	_, err = resolveGraphConfig(graphController("g", badConfidence, nil))
	require.ErrorContains(t, err, "min_confidence must be between 0 and 100")

	badTimeout := typingFrameGraph()
	badTimeout["nodes"].([]any)[1].(map[string]any)["config"].(map[string]any)["timeout_ms"] = 50
	_, err = resolveGraphConfig(graphController("g", badTimeout, nil))
	require.ErrorContains(t, err, "timeout_ms must be between 100 and 30000")

	badOCRInput := typingFrameGraph()
	badOCRInput["nodes"] = append(badOCRInput["nodes"].([]any), map[string]any{"id": "other", "type": GraphExecutorBrowser, "inputs": []any{"frame"}})
	badOCRInput["nodes"].([]any)[1].(map[string]any)["inputs"] = []any{"other"}
	_, err = resolveGraphConfig(graphController("g", badOCRInput, nil))
	require.ErrorContains(t, err, "requires an observer.frame input")

	badTextInput := typingFrameGraph()
	badTextInput["nodes"].([]any)[2].(map[string]any)["inputs"] = []any{"frame"}
	_, err = resolveGraphConfig(graphController("g", badTextInput, nil))
	require.ErrorContains(t, err, "requires an observer.ocr input")

	badFocus := typingFrameGraph()
	badFocus["nodes"].([]any)[2].(map[string]any)["config"].(map[string]any)["focus"] = []any{900, 328}
	_, err = resolveGraphConfig(graphController("g", badFocus, nil))
	require.ErrorContains(t, err, "focus must be [x,y] inside 800x600")

	badNormalize := typingFrameGraph()
	badNormalize["nodes"].([]any)[2].(map[string]any)["config"].(map[string]any)["normalize"] = "upper"
	_, err = resolveGraphConfig(graphController("g", badNormalize, nil))
	require.ErrorContains(t, err, "normalize must be trim or collapse")

	badMaxChars := typingFrameGraph()
	badMaxChars["nodes"].([]any)[2].(map[string]any)["config"].(map[string]any)["max_chars"] = 2001
	_, err = resolveGraphConfig(graphController("g", badMaxChars, nil))
	require.ErrorContains(t, err, "max_chars must be between 1 and 2000")

	// Frame fixtures cannot mix visual-click and typing/OCR components.
	mixed := reactionFrameGraph()
	mixed["nodes"] = append(mixed["nodes"].([]any), map[string]any{"id": "ocr", "type": GraphObserverOCR, "inputs": []any{"frame"}})
	mixedSpec, err := decodeGraphSpec(mixed)
	require.NoError(t, err)
	require.ErrorContains(t, validateGraphFixtureCapabilities(mixedSpec, "reaction-time"), "does not support node type")

	incompleteTyping := typingFrameGraph()
	incompleteTyping["nodes"] = incompleteTyping["nodes"].([]any)[:1]
	incompleteTyping["output"] = "frame"
	_, err = resolveGraphConfig(graphController("g", incompleteTyping, nil))
	require.ErrorContains(t, err, "requires at least one policy node")
}

func TestGraphFrameHostTextActionValidation(t *testing.T) {
	host := &graphFrameHost{fixture: "typing-test"}
	valid, err := host.ValidateAction(map[string]any{"action": "text", "text": "abc def", "focus": []any{400.0, 328.0}})
	require.NoError(t, err)
	require.Equal(t, "text", valid["action"])
	require.Equal(t, "abc def", valid["text"])
	require.Equal(t, []float64{400, 328}, valid["focus"])

	_, err = host.ValidateAction(map[string]any{"action": "text", "text": " "})
	require.ErrorContains(t, err, "non-empty text")
	_, err = host.ValidateAction(map[string]any{"action": "text", "text": "abc", "focus": []any{900, 328}})
	require.ErrorContains(t, err, "inside 800x600")
	_, err = host.ValidateAction(map[string]any{"action": "text", "text": "abc", "focus": []any{400}})
	require.ErrorContains(t, err, "[x,y]")
	_, err = host.ValidateAction(map[string]any{"action": "text", "text": strings.Repeat("a", 2001)})
	require.ErrorContains(t, err, "exceeds 2000 characters")
}

type pongVisualSession struct {
	mu     sync.Mutex
	oracle *PlaygroundOracle
	token  string
	keys   []string
	frames int
}

func (s *pongVisualSession) Navigate(_ context.Context, address string) error {
	parsed, err := url.Parse(address)
	if err != nil {
		return err
	}
	s.token = parsed.Query().Get("token")
	s.oracle.ReportState(s.token, PlaygroundState{Phase: "active", Sequence: 1})
	return nil
}

func (s *pongVisualSession) Click(context.Context, float64, float64) error { return nil }
func (s *pongVisualSession) Text(context.Context, string) error            { return nil }
func (s *pongVisualSession) Close(context.Context) error                   { return nil }
func (s *pongVisualSession) Key(_ context.Context, key string) error {
	s.mu.Lock()
	s.keys = append(s.keys, key)
	s.mu.Unlock()
	s.oracle.ReportResult(s.token, PlaygroundResult{Metric: ptrFloat(100), Success: true, Details: map[string]any{"returns": 10, "misses": 0, "served": 10}})
	return nil
}
func (s *pongVisualSession) Frame(context.Context) (image.Image, error) {
	s.frames++
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			img.Set(x, y, color.RGBA{20, 32, 26, 255})
		}
	}
	for y := 200; y < 300; y++ {
		for x := 40; x < 56; x++ {
			img.Set(x, y, color.RGBA{248, 250, 252, 255})
		}
	}
	for y := 340; y < 360; y++ {
		for x := 550; x < 570; x++ {
			img.Set(x, y, color.RGBA{251, 191, 36, 255})
		}
	}
	return img, nil
}

type pongVisualFactory struct {
	oracle  *PlaygroundOracle
	session *pongVisualSession
}

func (f pongVisualFactory) Open(context.Context, string) (ScriptedSession, error) {
	f.session.oracle = f.oracle
	return f.session, nil
}

func TestPongControlGraphTracksBallAndPaddleFromPixels(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	benchmark, _ := catalog.Benchmark("pong")
	oracle := NewPlaygroundOracle()
	session := &pongVisualSession{oracle: oracle}
	runner := &ScriptedRunner{
		Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner",
		Browser: pongVisualFactory{oracle: oracle, session: session},
	}
	result, err := runner.Execute(context.Background(), TrialSpec{
		Benchmark: benchmark, Controller: graphController("pong-control", pongFrameGraph(), map[string]any{"poll_ms": 1}),
		Seed: 9, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	require.NotNil(t, result.Metric)
	require.Equal(t, 100.0, *result.Metric)
	require.Equal(t, 1, result.Actions)
	require.Equal(t, 1, result.ObservationCalls)
	require.Zero(t, result.InferenceCalls)
	require.Equal(t, []string{"ArrowDown"}, session.keys, "ball center y=350 is below paddle center y=250")
	graphEvidence := result.Evidence["graph"].(map[string]any)
	require.Equal(t, 1, graphEvidence["ticks"])
	nodes := graphEvidence["nodes"].(map[string]agentgraph.NodeStats)
	for _, id := range []string{"frame", "ball_detect", "paddle_detect", "ball_track", "paddle_track", "drive", "execute"} {
		require.Equal(t, 1, nodes[id].Executions, id)
		require.Zero(t, nodes[id].Errors, id)
	}
}

func TestGraphControlDecisionTracksAxisDeadbandAndCooldown(t *testing.T) {
	state := map[string]any{}
	call := agentgraph.Call{State: state}
	cfg := graphControlPolicyConfig{Axis: "y", Deadband: 14, NegativeKey: "ArrowUp", PositiveKey: "ArrowDown", CooldownMS: 100}
	target := map[string]any{"found": true, "x": 400.0, "y": 260.0, "predicted_x": 400.0, "predicted_y": 350.0, "samples": 2}
	actuator := map[string]any{"found": true, "x": 48.0, "y": 250.0, "samples": 2}
	down := graphControlDecision(call, cfg, target, actuator).Value.(map[string]any)
	require.Equal(t, "key", down["action"])
	require.Equal(t, "ArrowDown", down["key"])
	require.Equal(t, 100.0, down["delta"], "policy uses predicted target coordinates")
	cooldown := graphControlDecision(call, cfg, target, actuator).Value.(map[string]any)
	require.Equal(t, "wait", cooldown["action"])
	require.Equal(t, "cooldown", cooldown["reason"])

	state["last_action_ns"] = time.Now().Add(-time.Second).UnixNano()
	target["predicted_y"] = 120.0
	up := graphControlDecision(call, cfg, target, actuator).Value.(map[string]any)
	require.Equal(t, "ArrowUp", up["key"])

	target["predicted_y"] = 255.0
	aligned := graphControlDecision(agentgraph.Call{State: map[string]any{}}, cfg, target, actuator).Value.(map[string]any)
	require.Equal(t, "wait", aligned["action"])
	require.Equal(t, "aligned", aligned["reason"])

	missing := graphControlDecision(call, cfg, map[string]any{"found": false}, actuator).Value.(map[string]any)
	require.Equal(t, "target_missing", missing["reason"])
	missingActuator := graphControlDecision(call, cfg, target, map[string]any{"found": false}).Value.(map[string]any)
	require.Equal(t, "actuator_missing", missingActuator["reason"])

	xTarget := map[string]any{"found": true, "x": 100.0, "y": 100.0, "predicted_x": 100.0, "predicted_y": 100.0}
	xActuator := map[string]any{"found": true, "x": 200.0, "y": 100.0}
	xPolicy := graphControlPolicyConfig{Axis: "x", Deadband: 10}
	left := graphControlDecision(agentgraph.Call{State: map[string]any{}}, xPolicy, xTarget, xActuator).Value.(map[string]any)
	require.Equal(t, "ArrowLeft", left["key"])
}

func TestGraphControlPolicyAndPongValidationFailClosed(t *testing.T) {
	badPolicyInputs := pongFrameGraph()
	badPolicyInputs["nodes"].([]any)[5].(map[string]any)["inputs"] = []any{"ball_track"}
	_, err := resolveGraphConfig(graphController("g", badPolicyInputs, nil))
	require.ErrorContains(t, err, "requires two or three inputs")

	badPolicyInputType := pongFrameGraph()
	badPolicyInputType["nodes"].([]any)[5].(map[string]any)["inputs"] = []any{"ball_detect", "paddle_track"}
	_, err = resolveGraphConfig(graphController("g", badPolicyInputType, nil))
	require.ErrorContains(t, err, "requires a tracker.linear input")

	badAxis := pongFrameGraph()
	badAxis["nodes"].([]any)[5].(map[string]any)["config"].(map[string]any)["axis"] = "z"
	_, err = resolveGraphConfig(graphController("g", badAxis, nil))
	require.ErrorContains(t, err, "axis must be x or y")

	badDeadband := pongFrameGraph()
	badDeadband["nodes"].([]any)[5].(map[string]any)["config"].(map[string]any)["deadband"] = 500
	_, err = resolveGraphConfig(graphController("g", badDeadband, nil))
	require.ErrorContains(t, err, "deadband must be between 0 and 400")

	badCooldown := pongFrameGraph()
	badCooldown["nodes"].([]any)[5].(map[string]any)["config"].(map[string]any)["cooldown_ms"] = 1001
	_, err = resolveGraphConfig(graphController("g", badCooldown, nil))
	require.ErrorContains(t, err, "cooldown_ms must be between 0 and 1000")

	badKey := pongFrameGraph()
	badKey["nodes"].([]any)[5].(map[string]any)["config"].(map[string]any)["positive_key"] = "F1"
	_, err = resolveGraphConfig(graphController("g", badKey, nil))
	require.ErrorContains(t, err, "not supported")

	sameKeys := pongFrameGraph()
	sameKeys["nodes"].([]any)[5].(map[string]any)["config"].(map[string]any)["negative_key"] = "down"
	_, err = resolveGraphConfig(graphController("g", sameKeys, nil))
	require.ErrorContains(t, err, "must differ")

	missingTracker := pongFrameGraph()
	missingTracker["nodes"] = []any{
		map[string]any{"id": "frame", "type": GraphObserverFrame},
		map[string]any{"id": "detect", "type": GraphDetectorBlob, "inputs": []any{"frame"}, "config": map[string]any{"predicate": map[string]any{"min_blue": 200}}},
		map[string]any{"id": "track", "type": GraphTrackerLinear, "inputs": []any{"detect"}},
		map[string]any{"id": "drive", "type": GraphPolicyControl, "inputs": []any{"track", "track"}},
		map[string]any{"id": "execute", "type": GraphExecutorBrowser, "inputs": []any{"drive"}},
	}
	missingTracker["output"] = "execute"
	pongSpec, err := decodeGraphSpec(missingTracker)
	require.NoError(t, err)
	// Duplicate inputs are rejected by the graph engine before fixtures.
	require.ErrorContains(t, agentgraph.Validate(pongSpec, knownGraphTypes()), "repeats input")

	controlSpec, err := decodeGraphSpec(pongFrameGraph())
	require.NoError(t, err)
	require.ErrorContains(t, validateGraphFixtureCapabilities(controlSpec, "reaction-time"), "does not support node type")
	typingSpec, err := decodeGraphSpec(typingFrameGraph())
	require.NoError(t, err)
	require.ErrorContains(t, validateGraphFixtureCapabilities(typingSpec, "pong"), "does not support node type")

	// Pong requires two trackers for target and actuator.
	oneTracker := map[string]any{
		"output": "execute",
		"nodes": []any{
			map[string]any{"id": "frame", "type": GraphObserverFrame},
			map[string]any{"id": "detect", "type": GraphDetectorBlob, "inputs": []any{"frame"}, "config": map[string]any{"predicate": map[string]any{"min_blue": 200}}},
			map[string]any{"id": "track", "type": GraphTrackerLinear, "inputs": []any{"detect"}},
			map[string]any{"id": "other", "type": GraphTrackerLinear, "inputs": []any{"detect"}},
			map[string]any{"id": "drive", "type": GraphPolicyControl, "inputs": []any{"track", "other"}},
			map[string]any{"id": "execute", "type": GraphExecutorBrowser, "inputs": []any{"drive"}},
		},
	}
	oneTracker["nodes"] = oneTracker["nodes"].([]any)[:4]
	oneTracker["nodes"] = append(oneTracker["nodes"].([]any), map[string]any{"id": "execute", "type": GraphExecutorBrowser, "inputs": []any{"track"}})
	// No policy.control survives; validation rejects the malformed architecture.
	_, err = resolveGraphConfig(graphController("g", oneTracker, nil))
	require.ErrorContains(t, err, "requires at least one policy node")
}

func TestGraphFrameHostKeyActionValidation(t *testing.T) {
	host := &graphFrameHost{fixture: "pong"}
	valid, err := host.ValidateAction(map[string]any{"action": "key", "key": "down"})
	require.NoError(t, err)
	require.Equal(t, "ArrowDown", valid["key"])
	valid, err = host.ValidateAction(map[string]any{"action": "key", "key": "space"})
	require.NoError(t, err)
	require.Equal(t, "Space", valid["key"])
	_, err = host.ValidateAction(map[string]any{"action": "key", "key": "F1"})
	require.ErrorContains(t, err, "not supported")
	_, err = host.ValidateAction(map[string]any{"action": "key"})
	require.ErrorContains(t, err, "requires key")
}

func TestGraphVLMPresenceDetectsAndClicksWithFakeModel(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	benchmark, _ := catalog.Benchmark("reaction-time")
	fake := &fakeOllama{model: "vision-test", actions: []string{`{"found":false}`, `{"found":true}`}, prompt: 100, eval: 20}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()
	oracle := NewPlaygroundOracle()
	session := &fakePlaygroundSession{oracle: oracle}
	runner := &ScriptedRunner{
		Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner",
		Browser: fakeBrowserFactory{session: session},
	}
	result, err := runner.Execute(context.Background(), TrialSpec{
		Benchmark: benchmark,
		Controller: graphController("reaction-vlm", reactionVLMGraph(), map[string]any{
			"model": "vision-test", "endpoint": server.URL, "max_tokens": 256, "timeout_ms": 5000, "poll_ms": 1,
		}),
		Seed: 5, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	require.NotNil(t, result.Metric)
	require.Equal(t, 120.5, *result.Metric)
	require.Equal(t, 1, result.Actions)
	require.GreaterOrEqual(t, result.ObservationCalls, 2)
	require.Equal(t, 2, result.InferenceCalls)
	require.Equal(t, 200, result.InputTokens)
	require.Equal(t, 40, result.OutputTokens)
	graphEvidence := result.Evidence["graph"].(map[string]any)
	require.Equal(t, 2, graphEvidence["ticks"])
	nodes := graphEvidence["nodes"].(map[string]agentgraph.NodeStats)
	require.Equal(t, 2, nodes["vlm"].Executions)
	require.Equal(t, 2, nodes["vlm"].Calls)
	require.Equal(t, 200, nodes["vlm"].InputTokens)
	require.Equal(t, 40, nodes["vlm"].OutputTokens)
	require.Zero(t, nodes["vlm"].Errors)
	require.Equal(t, 2, nodes["execute"].Executions)
	session.mu.Lock()
	require.Equal(t, 1, session.clicks)
	session.mu.Unlock()

	fake.mu.Lock()
	require.Len(t, fake.requests, 2)
	for _, request := range fake.requests {
		require.Len(t, request.Messages, 2)
		require.Equal(t, "system", request.Messages[0].Role)
		require.Len(t, request.Messages[1].Images, 1)
		require.NotEmpty(t, request.Messages[1].Images[0])
		require.False(t, strings.HasPrefix(request.Messages[1].Images[0], "data:"), "Ollama expects raw base64 image data")
	}
	fake.mu.Unlock()
}

func TestGraphVLMPointModeRetriesInvalidJSONAndReturnsCoordinates(t *testing.T) {
	fake := &fakeOllama{model: "vision-test", actions: []string{`not-json`, `{"found":true,"x":400,"y":300}`}, prompt: 50, eval: 10}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()
	model, err := resolveOllamaConfig(ControllerSpec{ID: "vlm", Kind: ControllerGraphBrowser, Options: map[string]any{
		"model": "vision-test", "endpoint": server.URL, "max_tokens": 64, "timeout_ms": 5000,
	}})
	require.NoError(t, err)
	run := &playgroundRun{}
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	found, err := graphVLMDetect(context.Background(), run, model, graphVLMDetectorConfig{
		Prompt: "Locate the blue circular target", Mode: "point",
	}, img)
	require.NoError(t, err)
	require.Equal(t, true, found["found"])
	require.Equal(t, 400.0, found["x"])
	require.Equal(t, 300.0, found["y"])
	require.Equal(t, "point", found["mode"])
	require.Equal(t, "vision-test", found["model"])
	require.Equal(t, 2, run.inferenceCalls, "one corrective retry after invalid JSON")
	require.Equal(t, 100, run.inputTokens)
	require.Equal(t, 20, run.outputTokens)

	badFake := &fakeOllama{model: "vision-test", actions: []string{`{"found":true,"x":900,"y":300}`, `{"found":true,"x":-1,"y":300}`}}
	badServer := httptest.NewServer(badFake.handler(t))
	defer badServer.Close()
	badModel, err := resolveOllamaConfig(ControllerSpec{ID: "vlm", Kind: ControllerGraphBrowser, Options: map[string]any{
		"model": "vision-test", "endpoint": badServer.URL, "max_tokens": 64, "timeout_ms": 5000,
	}})
	require.NoError(t, err)
	_, err = graphVLMDetect(context.Background(), &playgroundRun{}, badModel, graphVLMDetectorConfig{Prompt: "Locate target", Mode: "point"}, img)
	require.ErrorContains(t, err, "after 2 attempts")
	require.ErrorContains(t, err, "inside 800x600")
}

func TestGraphVLMConfigAndFixtureValidationFailClosed(t *testing.T) {
	fake := &fakeOllama{model: "vision-test", actions: []string{`{"found":false}`}}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()

	emptyPrompt := reactionVLMGraph()
	emptyPrompt["nodes"].([]any)[1].(map[string]any)["config"] = map[string]any{"mode": "presence"}
	_, err := resolveGraphConfig(graphController("g", emptyPrompt, nil))
	require.ErrorContains(t, err, "requires a non-empty prompt")

	longPrompt := reactionVLMGraph()
	longPrompt["nodes"].([]any)[1].(map[string]any)["config"] = map[string]any{"prompt": strings.Repeat("x", 2001)}
	_, err = resolveGraphConfig(graphController("g", longPrompt, nil))
	require.ErrorContains(t, err, "at most 2000 characters")

	badMode := reactionVLMGraph()
	badMode["nodes"].([]any)[1].(map[string]any)["config"] = map[string]any{"prompt": "find", "mode": "segment"}
	_, err = resolveGraphConfig(graphController("g", badMode, nil))
	require.ErrorContains(t, err, "mode must be presence or point")

	badInput := reactionVLMGraph()
	badInput["nodes"] = append(badInput["nodes"].([]any), map[string]any{"id": "other", "type": GraphExecutorBrowser, "inputs": []any{"frame"}})
	badInput["nodes"].([]any)[1].(map[string]any)["inputs"] = []any{"other"}
	_, err = resolveGraphConfig(graphController("g", badInput, nil))
	require.ErrorContains(t, err, "requires an observer.frame input")

	// VLM graphs require model options; Gate probes the model when present.
	withoutModel := graphController("vlm", reactionVLMGraph(), nil)
	_, err = resolveGraphConfig(withoutModel)
	require.ErrorContains(t, err, "requires a model option")

	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	reaction, _ := catalog.Benchmark("reaction-time")
	typing, _ := catalog.Benchmark("typing-test")
	pong, _ := catalog.Benchmark("pong")
	runner := &ScriptedRunner{Oracle: NewPlaygroundOracle(), BaseURL: "http://fixture.local", Browser: fakeBrowserFactory{session: &fakePlaygroundSession{oracle: NewPlaygroundOracle()}}}
	controller := graphController("vlm", reactionVLMGraph(), map[string]any{"model": "vision-test", "endpoint": server.URL, "max_tokens": 256, "timeout_ms": 5000})
	require.NoError(t, runner.Gate(context.Background(), reaction, controller))
	require.ErrorContains(t, runner.Gate(context.Background(), typing, controller), "does not support node type")
	require.ErrorContains(t, runner.Gate(context.Background(), pong, controller), "does not support node type")
	missingModel := graphController("vlm", reactionVLMGraph(), map[string]any{"model": "missing", "endpoint": server.URL})
	require.ErrorContains(t, runner.Gate(context.Background(), reaction, missingModel), "not available")
}

func TestGraphVLMPointRefinementSnapsCoarsePointToBlob(t *testing.T) {
	fake := &fakeOllama{model: "vision-test", actions: []string{`{"found":true,"x":219,"y":174}`}, prompt: 100, eval: 10}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()
	model, err := resolveOllamaConfig(ControllerSpec{ID: "vlm", Kind: ControllerGraphBrowser, Options: map[string]any{
		"model": "vision-test", "endpoint": server.URL, "max_tokens": 2048, "timeout_ms": 5000,
	}})
	require.NoError(t, err)
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			img.Set(x, y, color.RGBA{244, 246, 245, 255})
		}
	}
	for y := 128; y <= 172; y++ {
		for x := 178; x <= 222; x++ {
			if (x-200)*(x-200)+(y-150)*(y-150) <= 22*22 {
				img.Set(x, y, color.RGBA{37, 99, 235, 255})
			}
		}
	}
	predicate := graphColorPredicate{
		MinBlue: intPtr(200), MaxRed: intPtr(100), MaxGreen: intPtr(150),
		MinBlueOverRed: 100, MinBlueOverGreen: 80,
	}
	found, err := graphVLMDetect(context.Background(), &playgroundRun{}, model, graphVLMDetectorConfig{
		Prompt: "Locate the blue circular aim target", Mode: "point",
		Refine: &predicate, RefineRadius: 80, RefineStride: 4, RefineMinPixels: 2,
	}, img)
	require.NoError(t, err)
	require.Equal(t, true, found["found"])
	require.Equal(t, true, found["refined"])
	require.Equal(t, 219.0, found["coarse_x"])
	require.Equal(t, 174.0, found["coarse_y"])
	require.InDelta(t, 200, found["x"], 5)
	require.InDelta(t, 150, found["y"], 5)
	require.Greater(t, found["refine_delta"].(float64), 10.0)
}

func TestGraphVLMRefineConfigValidation(t *testing.T) {
	base := func() map[string]any {
		return reactionVLMGraph()
	}
	badPredicate := base()
	badPredicate["nodes"].([]any)[1].(map[string]any)["config"] = map[string]any{
		"prompt": "find", "mode": "point", "refine": map[string]any{},
	}
	_, err := resolveGraphConfig(graphController("g", badPredicate, nil))
	require.ErrorContains(t, err, "requires at least one threshold")

	badRadius := base()
	badRadius["nodes"].([]any)[1].(map[string]any)["config"] = map[string]any{
		"prompt": "find", "mode": "point",
		"refine": map[string]any{"min_blue": 200}, "refine_radius": 8,
	}
	_, err = resolveGraphConfig(graphController("g", badRadius, nil))
	require.ErrorContains(t, err, "refine_radius must be between 16 and 300")

	badStride := base()
	badStride["nodes"].([]any)[1].(map[string]any)["config"] = map[string]any{
		"prompt": "find", "mode": "point",
		"refine": map[string]any{"min_blue": 200}, "refine_stride": 1,
	}
	_, err = resolveGraphConfig(graphController("g", badStride, nil))
	require.ErrorContains(t, err, "refine_stride must be between 2 and 20")

	badPixels := base()
	badPixels["nodes"].([]any)[1].(map[string]any)["config"] = map[string]any{
		"prompt": "find", "mode": "point",
		"refine": map[string]any{"min_blue": 200}, "refine_min_pixels": 20000,
	}
	_, err = resolveGraphConfig(graphController("g", badPixels, nil))
	require.ErrorContains(t, err, "refine_min_pixels must be between 1 and 10000")
}

func TestGraphNormalizeFrameForVLMProducesLogical800x600(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1600, 1200))
	for y := 0; y < 1200; y++ {
		for x := 0; x < 1600; x++ {
			img.Set(x, y, color.RGBA{244, 246, 245, 255})
		}
	}
	for y := 836; y <= 907; y++ {
		for x := 1030; x <= 1101; x++ {
			if (x-1066)*(x-1066)+(y-872)*(y-872) <= 44*44 {
				img.Set(x, y, color.RGBA{37, 99, 235, 255})
			}
		}
	}
	normalized := graphNormalizeFrameForVLM(img)
	require.Equal(t, image.Rect(0, 0, 800, 600), normalized.Bounds())
	predicate := graphColorPredicate{
		MinBlue: intPtr(200), MaxRed: intPtr(100), MaxGreen: intPtr(150),
		MinBlueOverRed: 100, MinBlueOverGreen: 80,
	}
	found := graphDetectBlobs(graphBlobDetectorConfig{Predicate: predicate, Stride: 4, MinPixels: 2}, normalized)
	require.Equal(t, true, found["found"])
	require.InDelta(t, 533, found["x"], 5)
	require.InDelta(t, 436, found["y"], 5)
}

func TestGraphVLMPointNormalizedCoordinatesConvertAndRefine(t *testing.T) {
	fake := &fakeOllama{model: "vision-test", actions: []string{`{"found":true,"x":712,"y":693}`}, prompt: 100, eval: 10}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()
	model, err := resolveOllamaConfig(ControllerSpec{ID: "vlm", Kind: ControllerGraphBrowser, Options: map[string]any{
		"model": "vision-test", "endpoint": server.URL, "max_tokens": 256, "timeout_ms": 5000,
	}})
	require.NoError(t, err)
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			img.Set(x, y, color.RGBA{244, 246, 245, 255})
		}
	}
	for y := 414; y <= 458; y++ {
		for x := 511; x <= 555; x++ {
			if (x-533)*(x-533)+(y-436)*(y-436) <= 22*22 {
				img.Set(x, y, color.RGBA{37, 99, 235, 255})
			}
		}
	}
	predicate := graphColorPredicate{
		MinBlue: intPtr(200), MaxRed: intPtr(100), MaxGreen: intPtr(150),
		MinBlueOverRed: 100, MinBlueOverGreen: 80,
	}
	found, err := graphVLMDetect(context.Background(), &playgroundRun{}, model, graphVLMDetectorConfig{
		Prompt: "Locate the blue circular aim target", Mode: "point", Coordinates: "normalized_1000",
		Refine: &predicate, RefineRadius: 80, RefineStride: 4, RefineMinPixels: 2,
	}, img)
	require.NoError(t, err)
	require.Equal(t, true, found["found"])
	require.Equal(t, "normalized_1000", found["coordinates"])
	require.Equal(t, 712.0, found["raw_x"])
	require.Equal(t, 693.0, found["raw_y"])
	require.InDelta(t, 569.6, found["coarse_x"], 0.01)
	require.InDelta(t, 415.8, found["coarse_y"], 0.01)
	require.Equal(t, true, found["refined"])
	require.InDelta(t, 533, found["x"], 5)
	require.InDelta(t, 436, found["y"], 5)

	badCoordinates := reactionVLMGraph()
	badCoordinates["nodes"].([]any)[1].(map[string]any)["config"] = map[string]any{
		"prompt": "find", "mode": "point", "coordinates": "pixels",
	}
	_, err = resolveGraphConfig(graphController("g", badCoordinates, nil))
	require.ErrorContains(t, err, "coordinates must be logical or normalized_1000")
}

func TestGraphBlobSelectAndGapDetection(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			img.Set(x, y, color.RGBA{244, 246, 245, 255})
		}
	}
	green := color.RGBA{31, 157, 85, 255}
	// Leftmost pipe has a higher gap than the later pipe.
	for y := 0; y < 180; y++ {
		for x := 400; x < 460; x++ {
			img.Set(x, y, green)
		}
	}
	for y := 320; y < 600; y++ {
		for x := 400; x < 460; x++ {
			img.Set(x, y, green)
		}
	}
	for y := 0; y < 100; y++ {
		for x := 650; x < 710; x++ {
			img.Set(x, y, green)
		}
	}
	for y := 240; y < 600; y++ {
		for x := 650; x < 710; x++ {
			img.Set(x, y, green)
		}
	}
	// A passed pipe behind after_x must be ignored.
	for y := 0; y < 120; y++ {
		for x := 20; x < 80; x++ {
			img.Set(x, y, green)
		}
	}
	for y := 260; y < 600; y++ {
		for x := 20; x < 80; x++ {
			img.Set(x, y, green)
		}
	}
	predicate := graphColorPredicate{MinGreen: intPtr(120), MaxRed: intPtr(70), MaxBlue: intPtr(110)}
	gapCfg := graphGapDetectorConfig{Predicate: predicate, Stride: 4, MinPixels: 4, AfterX: 170}
	gap := graphDetectGap(gapCfg, img)
	require.Equal(t, true, gap["found"])
	require.InDelta(t, 430, gap["x"], 5)
	require.InDelta(t, 250, gap["y"], 5)
	require.InDelta(t, 180, gap["gap_top"], 5)
	require.InDelta(t, 320, gap["gap_bottom"], 5)
	gapCfg.AfterX = 500
	gap = graphDetectGap(gapCfg, img)
	require.Equal(t, true, gap["found"])
	require.InDelta(t, 680, gap["x"], 5)
	require.InDelta(t, 170, gap["y"], 5)

	gapCfg.AfterX = 170
	gapCfg.Skip = 1
	gap = graphDetectGap(gapCfg, img)
	require.Equal(t, true, gap["found"])
	require.InDelta(t, 680, gap["x"], 5)
	require.InDelta(t, 170, gap["y"], 5)
	gapCfg.Skip = 2
	require.Equal(t, false, graphDetectGap(gapCfg, img)["found"])
	gapCfg.Skip = 0

	// Blob selection can pick the nearest/last component rather than largest.
	blobImg := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			blobImg.Set(x, y, color.RGBA{244, 246, 245, 255})
		}
	}
	brown := color.RGBA{180, 83, 9, 255}
	for y := 500; y < 560; y++ {
		for x := 140; x < 162; x++ {
			blobImg.Set(x, y, brown)
		}
	}
	for y := 500; y < 520; y++ {
		for x := 600; x < 622; x++ {
			blobImg.Set(x, y, brown)
		}
	}
	brownPredicate := graphColorPredicate{MinRed: intPtr(150), MaxGreen: intPtr(120), MaxBlue: intPtr(60)}
	left := graphDetectBlobs(graphBlobDetectorConfig{Predicate: brownPredicate, Stride: 4, MinPixels: 2, Select: "leftmost"}, blobImg)
	require.Equal(t, true, left["found"])
	require.InDelta(t, 151, left["x"], 5)
	require.Equal(t, "leftmost", left["select"])
	right := graphDetectBlobs(graphBlobDetectorConfig{Predicate: brownPredicate, Stride: 4, MinPixels: 2, Select: "rightmost"}, blobImg)
	require.InDelta(t, 611, right["x"], 5)
	largest := graphDetectBlobs(graphBlobDetectorConfig{Predicate: brownPredicate, Stride: 4, MinPixels: 2}, blobImg)
	require.InDelta(t, 151, largest["x"], 5)
}

func TestGraphControlDecisionRangeDirectionAndValidation(t *testing.T) {
	cfg := graphControlPolicyConfig{
		Axis: "x", Deadband: 20, MaxDelta: 100, Trigger: "positive",
		NegativeKey: "ArrowLeft", PositiveKey: "Space",
	}
	call := agentgraph.Call{State: map[string]any{}}
	target := map[string]any{"found": true, "x": 150.0, "y": 100.0, "predicted_x": 150.0, "predicted_y": 100.0}
	actuator := map[string]any{"found": true, "x": 100.0, "y": 100.0}
	hit := graphControlDecision(call, cfg, target, actuator).Value.(map[string]any)
	require.Equal(t, "key", hit["action"])
	require.Equal(t, "Space", hit["key"])
	require.Equal(t, "positive", hit["trigger"])

	target["x"], target["predicted_x"] = 260.0, 260.0
	far := graphControlDecision(call, cfg, target, actuator).Value.(map[string]any)
	require.Equal(t, "wait", far["action"])
	require.Equal(t, "out_of_range", far["reason"])

	target["x"], target["predicted_x"] = 50.0, 50.0
	wrong := graphControlDecision(call, cfg, target, actuator).Value.(map[string]any)
	require.Equal(t, "wait", wrong["action"])
	require.Equal(t, "direction", wrong["reason"])

	negativeCfg := cfg
	negativeCfg.Trigger = "negative"
	negativeCfg.NegativeKey = "Space"
	negativeCfg.PositiveKey = "ArrowRight"
	negativeCfg.CooldownMS = 0
	flap := graphControlDecision(agentgraph.Call{State: map[string]any{}}, negativeCfg, target, actuator).Value.(map[string]any)
	require.Equal(t, "Space", flap["key"])
	require.Equal(t, "negative", flap["trigger"])

	// Actuator prediction compensates for capture latency when enabled.
	predictedActuator := map[string]any{"found": true, "x": 100.0, "y": 220.0, "predicted_x": 100.0, "predicted_y": 140.0}
	observedCfg := graphControlPolicyConfig{Axis: "y", Deadband: 29, Trigger: "negative", NegativeKey: "Space", PositiveKey: "ArrowDown"}
	belowTarget := map[string]any{"found": true, "x": 100.0, "y": 120.0, "predicted_x": 100.0, "predicted_y": 120.0}
	observed := graphControlDecision(agentgraph.Call{State: map[string]any{}}, observedCfg, belowTarget, predictedActuator).Value.(map[string]any)
	require.Equal(t, "key", observed["action"], "observed bird y=220 is below target and flaps")
	predictedCfg := observedCfg
	predictedCfg.Actuator = "predicted"
	predicted := graphControlDecision(agentgraph.Call{State: map[string]any{}}, predictedCfg, belowTarget, predictedActuator).Value.(map[string]any)
	require.Equal(t, "wait", predicted["action"], "predicted bird y=140 is inside deadband")
	predictedActuator["predicted_y"] = 180.0
	predicted = graphControlDecision(agentgraph.Call{State: map[string]any{}}, predictedCfg, belowTarget, predictedActuator).Value.(map[string]any)
	require.Equal(t, "key", predicted["action"])
	require.Equal(t, "Space", predicted["key"])
	require.Equal(t, 180.0, predicted["actuator"])

	previewCfg := graphControlPolicyConfig{Axis: "y", Deadband: 25, Trigger: "negative", NegativeKey: "ArrowUp", PreviewBias: 20}
	previewTarget := map[string]any{"found": true, "x": 100.0, "y": 240.0, "predicted_x": 100.0, "predicted_y": 240.0}
	previewActuator := map[string]any{"found": true, "x": 100.0, "y": 240.0}
	previewNext := map[string]any{"found": true, "x": 300.0, "y": 420.0, "predicted_x": 300.0, "predicted_y": 420.0}
	guided := graphControlDecision(agentgraph.Call{State: map[string]any{}}, previewCfg, previewTarget, previewActuator, previewNext).Value.(map[string]any)
	require.Equal(t, "wait", guided["action"], "preview bias shifts target down within the deadband")
	require.InDelta(t, 260.0, guided["target"], 0.001)
	require.InDelta(t, 20.0, guided["preview_offset"], 0.001)
	require.Equal(t, "aligned", guided["reason"])
	negativeNext := map[string]any{"found": true, "x": 300.0, "y": 60.0, "predicted_x": 300.0, "predicted_y": 60.0}
	guidedUp := graphControlDecision(agentgraph.Call{State: map[string]any{}}, previewCfg, previewTarget, previewActuator, negativeNext).Value.(map[string]any)
	require.InDelta(t, 220.0, guidedUp["target"], 0.001, "preview bias is clamped symmetrically and stays bounded")
	require.InDelta(t, -20.0, guidedUp["preview_offset"], 0.001)
	require.Equal(t, "wait", guidedUp["action"])
	require.Equal(t, "aligned", guidedUp["reason"])
	missingPreview := graphControlDecision(agentgraph.Call{State: map[string]any{}}, previewCfg, previewTarget, previewActuator, map[string]any{"found": false}).Value.(map[string]any)
	require.InDelta(t, 240.0, missingPreview["target"], 0.001)
	require.NotContains(t, missingPreview, "preview_offset")

	for _, tc := range []struct {
		mutate func(*graphControlPolicyConfig)
		want   string
	}{
		{func(c *graphControlPolicyConfig) { c.Trigger = "sideways" }, "trigger must be both, positive or negative"},
		{func(c *graphControlPolicyConfig) { c.MaxDelta = -1 }, "max_delta must be between 0 and 2000"},
		{func(c *graphControlPolicyConfig) { c.Deadband = 50; c.MaxDelta = 50 }, "max_delta must be greater than deadband"},
		{func(c *graphControlPolicyConfig) { c.Actuator = "future" }, "actuator must be observed or predicted"},
		{func(c *graphControlPolicyConfig) { c.PreviewBias = -1 }, "preview_bias must be between 0 and 400"},
	} {
		bad := graphControlPolicyConfig{Axis: "y", Deadband: 10, NegativeKey: "ArrowUp", PositiveKey: "ArrowDown"}
		tc.mutate(&bad)
		err := validateGraphControlPolicyConfig(bad)
		require.ErrorContains(t, err, tc.want)
	}
	badBlob := graphBlobDetectorConfig{Predicate: graphColorPredicate{MinRed: intPtr(200)}, Select: "nearest"}
	require.ErrorContains(t, validateGraphBlobDetectorConfig(badBlob), "select must be largest")
	badGap := graphGapDetectorConfig{Predicate: graphColorPredicate{MinGreen: intPtr(120)}, AfterX: 900}
	require.ErrorContains(t, validateGraphGapDetectorConfig(badGap), "after_x must be between 0 and 800")
}

func TestGraphControlFixturesAcceptDinoAndFlappyTopologies(t *testing.T) {
	build := func(useGap bool) map[string]any {
		secondType := GraphDetectorBlob
		secondConfig := map[string]any{
			"predicate": map[string]any{"min_red": 150, "max_green": 120, "max_blue": 60},
			"stride":    4, "min_pixels": 2, "select": "leftmost",
		}
		if useGap {
			secondType = GraphDetectorGap
			secondConfig = map[string]any{
				"predicate": map[string]any{"min_green": 120, "max_red": 70, "max_blue": 110},
				"stride":    4, "min_pixels": 4, "after_x": 150,
			}
		}
		return map[string]any{
			"output": "execute",
			"nodes": []any{
				map[string]any{"id": "frame", "type": GraphObserverFrame},
				map[string]any{"id": "actor", "type": GraphDetectorBlob, "inputs": []any{"frame"}, "config": map[string]any{
					"predicate": map[string]any{"min_blue": 200, "max_red": 100, "max_green": 150},
					"stride":    4, "min_pixels": 2, "roi": []any{0, 0, 260, 600},
				}},
				map[string]any{"id": "target", "type": secondType, "inputs": []any{"frame"}, "config": secondConfig},
				map[string]any{"id": "actor_track", "type": GraphTrackerLinear, "inputs": []any{"actor"}, "config": map[string]any{
					"horizon_ms": 80, "smoothing": 0.5, "reset_distance": 80, "stale_ms": 500,
				}},
				map[string]any{"id": "target_track", "type": GraphTrackerLinear, "inputs": []any{"target"}, "config": map[string]any{
					"horizon_ms": 0, "smoothing": 0.5, "reset_distance": 150, "stale_ms": 500,
				}},
				map[string]any{"id": "drive", "type": GraphPolicyControl, "inputs": []any{"target_track", "actor_track"}, "config": map[string]any{
					"axis": "y", "deadband": 53, "trigger": "negative", "actuator": "predicted",
					"negative_key": "ArrowUp", "positive_key": "ArrowDown", "cooldown_ms": 60,
				}},
				map[string]any{"id": "execute", "type": GraphExecutorBrowser, "inputs": []any{"drive"}},
			},
		}
	}
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	dino, _ := catalog.Benchmark("chrome-dino")
	flappy, _ := catalog.Benchmark("flappy-bird")
	reaction, _ := catalog.Benchmark("reaction-time")
	runner := &ScriptedRunner{Oracle: NewPlaygroundOracle(), BaseURL: "http://fixture.local", Browser: fakeBrowserFactory{session: &fakePlaygroundSession{oracle: NewPlaygroundOracle()}}}
	_, err = resolveGraphConfig(graphController("dino", build(false), nil))
	require.NoError(t, err)
	_, err = resolveGraphConfig(graphController("flappy", build(true), nil))
	require.NoError(t, err)
	require.NoError(t, runner.Gate(context.Background(), dino, graphController("dino-control", build(false), nil)))
	require.NoError(t, runner.Gate(context.Background(), flappy, graphController("flappy-control", build(true), nil)))
	require.ErrorContains(t, runner.Gate(context.Background(), reaction, graphController("flappy-control", build(true), nil)), "does not support node type")

	control := build(true)
	control["nodes"].([]any)[2].(map[string]any)["config"].(map[string]any)["after_x"] = 900
	_, err = resolveGraphConfig(graphController("flappy", control, nil))
	require.ErrorContains(t, err, "after_x must be between 0 and 800")

	preview := build(true)
	nodes := preview["nodes"].([]any)
	nodes = append(nodes[:5], append([]any{
		map[string]any{"id": "preview", "type": GraphDetectorGap, "inputs": []any{"frame"}, "config": map[string]any{
			"predicate": map[string]any{"min_green": 120, "max_red": 70, "max_blue": 110},
			"stride":    4, "min_pixels": 4, "after_x": 155, "skip": 1,
		}},
		map[string]any{"id": "preview_track", "type": GraphTrackerLinear, "inputs": []any{"preview"}, "config": map[string]any{
			"horizon_ms": 0, "smoothing": 0.5, "reset_distance": 150, "stale_ms": 500,
		}},
	}, nodes[5:]...)...)
	nodes[7].(map[string]any)["config"].(map[string]any)["preview_bias"] = 20
	nodes[7].(map[string]any)["inputs"] = []any{"target_track", "actor_track", "preview_track"}
	preview["nodes"] = nodes
	_, err = resolveGraphConfig(graphController("flappy-preview", preview, nil))
	require.NoError(t, err)

	badPreview := build(true)
	badPreview["nodes"].([]any)[5].(map[string]any)["inputs"] = []any{"target_track", "actor_track", "target_track"}
	_, err = resolveGraphConfig(graphController("flappy-bad-preview", badPreview, nil))
	require.ErrorContains(t, err, "repeats input")

	badSkip := build(true)
	badSkip["nodes"].([]any)[2].(map[string]any)["config"].(map[string]any)["skip"] = 4
	_, err = resolveGraphConfig(graphController("flappy", badSkip, nil))
	require.ErrorContains(t, err, "skip must be between 0 and 3")
}
