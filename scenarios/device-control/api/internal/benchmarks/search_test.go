package benchmarks

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestGenerateCandidatesGridExpandsAndCapsDeterministically(t *testing.T) {
	space := SearchSpace{
		ID: "grid-search",
		Base: ControllerSpec{
			ID: "browser", Kind: ControllerScriptedBrowser,
			Options: map[string]any{"observation": "frame"},
		},
		Dimensions: []SearchDimension{
			{Option: "observation", Values: []any{"frame", "oracle"}},
			{Option: "input_mode", Values: []any{"text", "keys"}},
		},
		Sampler:       SamplerGrid,
		MaxCandidates: 3,
	}
	candidates, summary, err := GenerateCandidates(space)
	require.NoError(t, err)
	require.Len(t, candidates, 3)
	require.Equal(t, int64(4), summary.SpaceSize)
	require.Equal(t, 3, summary.CandidateCount)
	require.True(t, summary.Truncated)
	require.Equal(t, "browser-001", candidates[0].ID)
	require.Equal(t, "frame", candidates[0].Options["observation"])
	require.Equal(t, "text", candidates[0].Options["input_mode"])
	require.Equal(t, "keys", candidates[1].Options["input_mode"])
	require.Equal(t, "oracle", candidates[2].Options["observation"])
	require.Equal(t, "grid-search", candidates[0].Labels["space"])
	require.Equal(t, "1", candidates[0].Labels["candidate"])

	again, summaryAgain, err := GenerateCandidates(space)
	require.NoError(t, err)
	require.Equal(t, candidates, again)
	require.Equal(t, summary, summaryAgain)
	// Base options must not be mutated by candidate generation.
	require.Equal(t, "frame", space.Base.Options["observation"])
	_, hasInputMode := space.Base.Options["input_mode"]
	require.False(t, hasInputMode)
}

func TestGenerateCandidatesRandomIsSeededUniqueAndBound(t *testing.T) {
	space := SearchSpace{
		ID: "random-search",
		Base: ControllerSpec{
			ID: "browser", Kind: ControllerScriptedBrowser,
		},
		Dimensions: []SearchDimension{
			{Option: "observation", Values: []any{"frame", "oracle"}},
			{Option: "input_mode", Values: []any{"text", "keys"}},
			{Option: "poll_ms", Values: []any{1, 5, 10, 25}},
		},
		Sampler:       SamplerRandom,
		MaxCandidates: 5,
		Seed:          42,
	}
	first, firstSummary, err := GenerateCandidates(space)
	require.NoError(t, err)
	require.Len(t, first, 5)
	require.Equal(t, int64(16), firstSummary.SpaceSize)
	require.True(t, firstSummary.Truncated)
	seen := map[string]bool{}
	for _, candidate := range first {
		key := candidate.ID
		require.False(t, seen[key], "candidate ids must be unique")
		seen[key] = true
	}
	second, _, err := GenerateCandidates(space)
	require.NoError(t, err)
	require.Equal(t, first, second, "the same seed must produce the same candidate set")
}

func TestSearchSpaceValidationFailsClosed(t *testing.T) {
	valid := func() SearchSpace {
		return SearchSpace{
			Base:       ControllerSpec{Kind: ControllerScriptedBrowser},
			Dimensions: []SearchDimension{{Option: "observation", Values: []any{"frame", "oracle"}}},
		}
	}
	_, _, err := GenerateCandidates(valid())
	require.NoError(t, err)

	badKind := valid()
	badKind.Base.Kind = "missing"
	_, _, err = GenerateCandidates(badKind)
	require.ErrorContains(t, err, "not a declared controller")

	badSampler := valid()
	badSampler.Sampler = "evolutionary"
	_, _, err = GenerateCandidates(badSampler)
	require.ErrorContains(t, err, "sampler must be")

	duplicate := valid()
	duplicate.Dimensions = append(duplicate.Dimensions, duplicate.Dimensions[0])
	_, _, err = GenerateCandidates(duplicate)
	require.ErrorContains(t, err, "repeated")

	emptyValues := valid()
	emptyValues.Dimensions[0].Values = nil
	_, _, err = GenerateCandidates(emptyValues)
	require.ErrorContains(t, err, "requires at least one value")

	nonScalar := valid()
	nonScalar.Dimensions[0].Values = []any{map[string]any{"nested": true}}
	_, _, err = GenerateCandidates(nonScalar)
	require.ErrorContains(t, err, "must be a scalar")

	tooMany := valid()
	tooMany.MaxCandidates = maxCandidatesLimit + 1
	_, _, err = GenerateCandidates(tooMany)
	require.ErrorContains(t, err, "max_candidates")

	overflow := valid()
	overflow.Dimensions = nil
	values := make([]any, maxDimensionValues)
	for i := range values {
		values[i] = i
	}
	for i := 0; i < maxDimensions; i++ {
		overflow.Dimensions = append(overflow.Dimensions, SearchDimension{Option: fmt.Sprintf("o%d", i), Values: values})
	}
	_, _, err = GenerateCandidates(overflow)
	require.ErrorContains(t, err, "overflows")

	nonFinite := valid()
	nonFinite.Dimensions[0].Values = []any{math.Inf(1)}
	_, _, err = GenerateCandidates(nonFinite)
	require.ErrorContains(t, err, "must be finite")
}

func TestParseOptimizationRequestAcceptsYAML(t *testing.T) {
	request, err := ParseOptimizationRequest([]byte(`
benchmarks: [reaction-time]
space:
  id: reaction-yaml
  base:
    kind: scripted-browser
  dimensions:
    - option: observation
      values: [frame, oracle]
  sampler: grid
policy:
  max_trials: 1
`))
	require.NoError(t, err)
	require.Equal(t, []string{"reaction-time"}, request.Benchmarks)
	require.Equal(t, "reaction-yaml", request.Space.ID)
	require.Equal(t, ControllerScriptedBrowser, request.Space.Base.Kind)
	require.Len(t, request.Space.Dimensions, 1)
	require.Equal(t, 1, request.Policy.MaxTrials)
}

func TestServiceOptimizationRunsCandidatesAndPreservesSummary(t *testing.T) {
	catalog := Catalog{Version: 1, Benchmarks: []Benchmark{externalTestBenchmark(externalTestCommand())}}
	service := NewService(catalog, NewPlaygroundOracle(), nil, nil)
	experiment, err := service.CreateOptimization(context.Background(), "owner", "http://fixture.local", OptimizationRequest{
		Benchmarks: []string{"external-fixture"},
		Space: SearchSpace{
			ID: "external-space",
			Base: ControllerSpec{
				ID: "adapter", Kind: ControllerExternalCommand,
				Options: map[string]any{"env": map[string]any{"GO_WANT_EXTERNAL_HELPER": "1"}},
			},
			Dimensions:    []SearchDimension{{Option: "args", Values: []any{"--one", "--two"}}},
			MaxCandidates: 2,
		},
		Policy: EarlyStopPolicy{MinTrials: 1, MaxTrials: 1},
	})
	require.NoError(t, err)
	require.NotNil(t, experiment.Optimization)
	require.Equal(t, "external-space", experiment.Optimization.SearchSpaceID)
	require.Equal(t, 2, experiment.Optimization.CandidateCount)
	var final Experiment
	require.Eventually(t, func() bool {
		got, found, err := service.GetExperiment(context.Background(), experiment.ID)
		if err != nil || !found {
			return false
		}
		final = got
		return got.Status == "completed" || got.Status == "failed" || got.Status == "cancelled"
	}, 10*time.Second, 10*time.Millisecond)
	require.Equal(t, "completed", final.Status)
	require.NotNil(t, final.Optimization)
	require.Equal(t, "external-space", final.Optimization.SearchSpaceID)
	require.Len(t, final.Arms, 2)
	for _, arm := range final.Arms {
		require.Equal(t, 1, arm.TrialsRun)
		require.NotNil(t, arm.MetricMedian)
		raw, err := json.Marshal(arm.Controller.Options["args"])
		require.NoError(t, err)
		require.Contains(t, []string{`"--one"`, `"--two"`}, string(raw))
	}
	require.NotEmpty(t, final.Winners["external-fixture"])
}

func graphSearchGraphNode(t *testing.T, graph map[string]any, id string) map[string]any {
	t.Helper()
	for _, raw := range graph["nodes"].([]any) {
		node := raw.(map[string]any)
		if node["id"] == id {
			return node
		}
	}
	t.Fatalf("graph node %q not found", id)
	return nil
}

func TestGenerateCandidatesGraphDimensionsVaryNodeConfigAndTopology(t *testing.T) {
	baseGraph := model2048Graph("direct", 1)
	space := SearchSpace{
		ID: "graph-architecture",
		Base: ControllerSpec{
			ID: "graph", Kind: ControllerGraphBrowser,
			Options: map[string]any{
				"graph": baseGraph, "model": "test-model", "endpoint": "http://127.0.0.1:11434", "poll_ms": 1,
			},
		},
		Dimensions: []SearchDimension{
			{Option: "prompt_style", Path: "graph.nodes.slow.config.prompt_style", Values: []any{"direct", "guided"}},
			{Option: "history_max", Path: "graph.nodes.history.config.max", Values: []any{0, 2}},
		},
		Sampler: SamplerGrid,
	}
	candidates, summary, err := GenerateCandidates(space)
	require.NoError(t, err)
	require.Len(t, candidates, 4)
	require.Equal(t, int64(4), summary.SpaceSize)
	require.Len(t, summary.Dimensions, 2)
	require.Equal(t, "graph.nodes.slow.config.prompt_style", summary.Dimensions[0].Path)
	require.Equal(t, "graph.nodes.history.config.max", summary.Dimensions[1].Path)
	require.Equal(t, "direct", candidates[0].Labels["prompt_style"])
	require.Equal(t, "0", candidates[0].Labels["history_max"])
	require.Equal(t, "guided", candidates[2].Labels["prompt_style"])
	require.Equal(t, "0", candidates[2].Labels["history_max"])
	require.Equal(t, "2", candidates[3].Labels["history_max"])

	wantStyles := []string{"direct", "direct", "guided", "guided"}
	wantHistory := []float64{0, 2, 0, 2}
	for index, candidate := range candidates {
		graph := candidate.Options["graph"].(map[string]any)
		slow := graphSearchGraphNode(t, graph, "slow")
		history := graphSearchGraphNode(t, graph, "history")
		require.Equal(t, wantStyles[index], slow["config"].(map[string]any)["prompt_style"])
		require.EqualValues(t, wantHistory[index], history["config"].(map[string]any)["max"])
		require.NotContains(t, candidate.Options, "prompt_style", "path dimensions must not also create flat options")
		_, err := resolveGraphConfig(candidate)
		require.NoError(t, err, "candidate %s must remain a valid graph", candidate.ID)
	}
	// Candidate generation must not mutate the base graph shared by callers.
	baseSlow := graphSearchGraphNode(t, baseGraph, "slow")
	baseHistory := graphSearchGraphNode(t, baseGraph, "history")
	require.Equal(t, "direct", baseSlow["config"].(map[string]any)["prompt_style"])
	require.EqualValues(t, 1, baseHistory["config"].(map[string]any)["max"])

	// A topology dimension can vary a router default without touching flat
	// controller options or duplicating the graph.
	cascade := cascade2048Graph()
	topologySpace := SearchSpace{
		ID: "graph-routing",
		Base: ControllerSpec{
			ID: "cascade", Kind: ControllerGraphBrowser,
			Options: map[string]any{
				"graph": cascade, "model": "test-model", "endpoint": "http://127.0.0.1:11434", "poll_ms": 1,
			},
		},
		Dimensions: []SearchDimension{{
			Option: "route_default", Path: "graph.nodes.route.config.default", Values: []any{"model", "heuristic"},
		}},
	}
	topologies, topologySummary, err := GenerateCandidates(topologySpace)
	require.NoError(t, err)
	require.Len(t, topologies, 2)
	require.Equal(t, "graph.nodes.route.config.default", topologySummary.Dimensions[0].Path)
	for index, want := range []string{"model", "heuristic"} {
		graph := topologies[index].Options["graph"].(map[string]any)
		route := graphSearchGraphNode(t, graph, "route")
		require.Equal(t, want, route["config"].(map[string]any)["default"])
		_, err := resolveGraphConfig(topologies[index])
		require.NoError(t, err)
	}
	baseRoute := graphSearchGraphNode(t, cascade, "route")
	require.Equal(t, "model", baseRoute["config"].(map[string]any)["default"])
}

func TestSearchDimensionPathsFailClosed(t *testing.T) {
	base := func() SearchSpace {
		return SearchSpace{
			Base: ControllerSpec{
				Kind: ControllerGraphBrowser,
				Options: map[string]any{
					"graph": model2048Graph("direct", 1),
				},
			},
			Dimensions: []SearchDimension{{
				Option: "prompt_style", Path: "graph.nodes.slow.config.prompt_style", Values: []any{"direct", "guided"},
			}},
		}
	}
	_, _, err := GenerateCandidates(base())
	require.NoError(t, err)

	missingNode := base()
	missingNode.Dimensions[0].Path = "graph.nodes.missing.config.prompt_style"
	_, _, err = GenerateCandidates(missingNode)
	require.ErrorContains(t, err, "matches no array index or id")

	scalarTraversal := base()
	scalarTraversal.Dimensions[0].Path = "graph.output.extra"
	_, _, err = GenerateCandidates(scalarTraversal)
	require.ErrorContains(t, err, "path parent")
	deeperScalarTraversal := base()
	deeperScalarTraversal.Dimensions[0].Path = "graph.output.value.extra"
	_, _, err = GenerateCandidates(deeperScalarTraversal)
	require.ErrorContains(t, err, "cannot traverse")

	emptySegment := base()
	emptySegment.Dimensions[0].Path = "graph..nodes"
	_, _, err = GenerateCandidates(emptySegment)
	require.ErrorContains(t, err, "must not be empty")

	whitespaceSegment := base()
	whitespaceSegment.Dimensions[0].Path = "graph. nodes"
	_, _, err = GenerateCandidates(whitespaceSegment)
	require.ErrorContains(t, err, "surrounding whitespace")

	indexed := base()
	indexed.Dimensions[0].Path = "graph.nodes.3.config.prompt_style"
	candidates, _, err := GenerateCandidates(indexed)
	require.NoError(t, err)
	require.Len(t, candidates, 2)
	slow := graphSearchGraphNode(t, candidates[1].Options["graph"].(map[string]any), "slow")
	require.Equal(t, "guided", slow["config"].(map[string]any)["prompt_style"])

	badIndex := base()
	badIndex.Dimensions[0].Path = "graph.nodes.99.config.prompt_style"
	_, _, err = GenerateCandidates(badIndex)
	require.ErrorContains(t, err, "out of range")

	duplicateDestination := base()
	duplicateDestination.Dimensions = append(duplicateDestination.Dimensions, SearchDimension{
		Option: "style_again", Path: "graph.nodes.slow.config.prompt_style", Values: []any{"direct"},
	})
	_, _, err = GenerateCandidates(duplicateDestination)
	require.ErrorContains(t, err, "repeats destination")

	emptyOptions := SearchSpace{
		Base:       ControllerSpec{Kind: ControllerGraphBrowser},
		Dimensions: []SearchDimension{{Option: "x", Path: "graph.output", Values: []any{"a"}}},
	}
	_, _, err = GenerateCandidates(emptyOptions)
	require.ErrorContains(t, err, "base.options must not be empty")
}

type freshModelBrowserFactory struct{ oracle *PlaygroundOracle }

func (f freshModelBrowserFactory) Open(context.Context, string) (ScriptedSession, error) {
	return &fakeModel2048Session{oracle: f.oracle}, nil
}

func TestServiceOptimizationRunsGraphTopologyCandidates(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	fake := &fakeOllama{model: "test-model", actions: []string{`{"action":"left"}`}}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()
	oracle := NewPlaygroundOracle()
	service := NewService(catalog, oracle, freshModelBrowserFactory{oracle: oracle}, nil)
	experiment, err := service.CreateOptimization(context.Background(), "owner", "http://fixture.local", OptimizationRequest{
		Benchmarks: []string{"2048"},
		Space: SearchSpace{
			ID: "cascade-guard-search",
			Base: ControllerSpec{
				ID: "cascade", Kind: ControllerGraphBrowser,
				Options: map[string]any{
					"graph": cascade2048Graph(), "endpoint": server.URL, "model": "test-model", "poll_ms": 1,
				},
			},
			Dimensions: []SearchDimension{{
				Option: "route_guard", Path: "graph.nodes.route.config.rules.0.value", Values: []any{true, false},
			}},
			MaxCandidates: 2,
		},
		Policy: EarlyStopPolicy{MinTrials: 1, MaxTrials: 1},
	})
	require.NoError(t, err)
	require.NotNil(t, experiment.Optimization)
	require.Equal(t, "cascade-guard-search", experiment.Optimization.SearchSpaceID)
	require.Equal(t, "graph.nodes.route.config.rules.0.value", experiment.Optimization.Dimensions[0].Path)
	require.Len(t, experiment.Arms, 2)

	var final Experiment
	require.Eventually(t, func() bool {
		got, found, err := service.GetExperiment(context.Background(), experiment.ID)
		if err != nil || !found {
			return false
		}
		final = got
		return got.Status == "completed" || got.Status == "failed" || got.Status == "cancelled"
	}, 10*time.Second, 10*time.Millisecond)
	require.Equal(t, "completed", final.Status, final.Error)
	require.Len(t, final.Arms, 2)
	byGuard := map[string]ArmState{}
	for _, arm := range final.Arms {
		byGuard[arm.Controller.Labels["route_guard"]] = arm
		require.NotNil(t, arm.MetricMedian)
		require.Equal(t, 128.0, *arm.MetricMedian)
	}
	require.Equal(t, 0, byGuard["true"].InferenceCalls, "guard true skips the model node")
	require.Positive(t, byGuard["false"].InferenceCalls, "guard false executes the model node")
	fake.mu.Lock()
	require.NotEmpty(t, fake.requests, "the model node must have reached the local endpoint when not guarded away")
	fake.mu.Unlock()
}

func trackedReactionVariant() GraphVariant {
	return GraphVariant{
		Option: "tracked",
		Operations: []GraphMutation{
			{Op: "add_node", Node: map[string]any{
				"id": "track", "type": GraphTrackerLinear, "inputs": []any{"detect"},
				"config": map[string]any{"horizon_ms": 50},
			}},
			{Op: "add_node", Node: map[string]any{
				"id": "click_track", "type": GraphPolicyTracker, "inputs": []any{"track"},
				"config": map[string]any{"target": "predicted"},
			}},
			{Op: "set_inputs", ID: "execute", Inputs: []string{"click_track"}},
			{Op: "remove_node", ID: "click"},
		},
	}
}

func TestGenerateCandidatesAppliesStructuralGraphVariants(t *testing.T) {
	space := SearchSpace{
		ID: "reaction-structural",
		Base: ControllerSpec{
			ID: "reaction", Kind: ControllerGraphBrowser,
			Options: map[string]any{"graph": reactionFrameGraph(), "poll_ms": 1},
		},
		Dimensions: []SearchDimension{
			{Option: "min_blue", Path: "graph.nodes.detect.config.predicate.min_green", Values: []any{111, 120}},
		},
		Variants: []GraphVariant{
			{
				Option: "direct",
				Operations: []GraphMutation{
					{Op: "set_inputs", ID: "execute", Inputs: []string{"click"}},
				},
			},
			trackedReactionVariant(),
		},
		MaxCandidates: 8,
	}
	candidates, summary, err := GenerateCandidates(space)
	require.NoError(t, err)
	require.Equal(t, int64(4), summary.SpaceSize)
	require.Len(t, candidates, 4)
	require.Len(t, summary.Variants, 2)
	require.Equal(t, "graph", summary.Variants[0].Path)
	require.Equal(t, "graph", summary.Variants[1].Path)

	require.Equal(t, "direct", candidates[0].Labels["variant"])
	require.Equal(t, "tracked", candidates[1].Labels["variant"])
	require.Equal(t, "direct", candidates[2].Labels["variant"])
	require.Equal(t, "tracked", candidates[3].Labels["variant"])
	require.Equal(t, "111", candidates[0].Labels["min_blue"])
	require.Equal(t, "120", candidates[2].Labels["min_blue"])

	directGraph := candidates[0].Options["graph"].(map[string]any)
	require.False(t, graphSearchHasNode(directGraph, "track"))
	require.True(t, graphSearchHasNode(directGraph, "click"))

	trackedGraph := candidates[1].Options["graph"].(map[string]any)
	require.True(t, graphSearchHasNode(trackedGraph, "track"))
	require.True(t, graphSearchHasNode(trackedGraph, "click_track"))
	require.False(t, graphSearchHasNode(trackedGraph, "click"))
	execute := graphSearchGraphNode(t, trackedGraph, "execute")
	require.Equal(t, []any{"click_track"}, execute["inputs"])
	track := graphSearchGraphNode(t, trackedGraph, "track")
	require.EqualValues(t, 50, track["config"].(map[string]any)["horizon_ms"])
	_, err = resolveGraphConfig(candidates[1])
	require.NoError(t, err)
	_, err = resolveGraphConfig(candidates[3])
	require.NoError(t, err)

	// Base graph is never mutated by structural candidate generation.
	baseGraph := space.Base.Options["graph"].(map[string]any)
	require.True(t, graphSearchHasNode(baseGraph, "click"))
	require.False(t, graphSearchHasNode(baseGraph, "track"))
}

func TestServiceOptimizationRunsStructuralGraphVariants(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	oracle := NewPlaygroundOracle()
	session := &fakePlaygroundSession{oracle: oracle}
	service := NewService(catalog, oracle, fakeBrowserFactory{session: session}, nil)
	experiment, err := service.CreateOptimization(context.Background(), "owner", "http://fixture.local", OptimizationRequest{
		Benchmarks: []string{"reaction-time"},
		Space: SearchSpace{
			ID: "reaction-structural-live",
			Base: ControllerSpec{
				ID: "reaction", Kind: ControllerGraphBrowser,
				Options: map[string]any{"graph": reactionFrameGraph(), "poll_ms": 1},
			},
			Variants: []GraphVariant{
				{
					Option: "direct",
					Operations: []GraphMutation{
						{Op: "set_inputs", ID: "execute", Inputs: []string{"click"}},
					},
				},
				trackedReactionVariant(),
			},
			MaxCandidates: 2,
		},
		Policy: EarlyStopPolicy{MinTrials: 1, MaxTrials: 1},
	})
	require.NoError(t, err)
	require.NotNil(t, experiment.Optimization)
	require.Equal(t, "reaction-structural-live", experiment.Optimization.SearchSpaceID)
	require.Len(t, experiment.Optimization.Variants, 2)
	require.Len(t, experiment.Arms, 2)

	var final Experiment
	require.Eventually(t, func() bool {
		got, found, err := service.GetExperiment(context.Background(), experiment.ID)
		if err != nil || !found {
			return false
		}
		final = got
		return got.Status == "completed" || got.Status == "failed" || got.Status == "cancelled"
	}, 10*time.Second, 10*time.Millisecond)
	require.Equal(t, "completed", final.Status, final.Error)
	require.Len(t, final.Arms, 2)
	variants := map[string]bool{}
	for _, arm := range final.Arms {
		variants[arm.Controller.Labels["variant"]] = true
		require.NotNil(t, arm.MetricMedian)
		require.Equal(t, 120.5, *arm.MetricMedian)
	}
	require.Equal(t, map[string]bool{"direct": true, "tracked": true}, variants)
}

func TestStructuralGraphVariantsFailClosed(t *testing.T) {
	valid := func() SearchSpace {
		return SearchSpace{
			Base: ControllerSpec{
				Kind:    ControllerGraphBrowser,
				Options: map[string]any{"graph": reactionFrameGraph()},
			},
			Variants: []GraphVariant{trackedReactionVariant()},
		}
	}
	_, _, err := GenerateCandidates(valid())
	require.NoError(t, err)

	noOps := valid()
	noOps.Variants[0].Operations = nil
	_, _, err = GenerateCandidates(noOps)
	require.ErrorContains(t, err, "requires at least one operation")

	emptyOption := valid()
	emptyOption.Variants[0].Option = " "
	_, _, err = GenerateCandidates(emptyOption)
	require.ErrorContains(t, err, "requires an option name")

	duplicateOption := valid()
	duplicateOption.Variants = append(duplicateOption.Variants, duplicateOption.Variants[0])
	_, _, err = GenerateCandidates(duplicateOption)
	require.ErrorContains(t, err, "repeated")

	unsupported := valid()
	unsupported.Variants[0].Operations[0].Op = "clone_node"
	_, _, err = GenerateCandidates(unsupported)
	require.ErrorContains(t, err, "unsupported op")

	missingPath := valid()
	missingPath.Variants[0].Path = "missing"
	_, _, err = GenerateCandidates(missingPath)
	require.ErrorContains(t, err, "was not found")

	noNodes := valid()
	noNodes.Base.Options = map[string]any{"graph": map[string]any{"output": "execute"}}
	noNodes.Variants[0].Path = "graph"
	_, _, err = GenerateCandidates(noNodes)
	require.ErrorContains(t, err, "has no nodes array")

	addWithoutType := valid()
	addWithoutType.Variants[0].Operations[0].Node = map[string]any{"id": "track"}
	_, _, err = GenerateCandidates(addWithoutType)
	require.ErrorContains(t, err, "requires node.type")

	removeMissing := valid()
	removeMissing.Variants[0].Operations[3].ID = "missing"
	_, _, err = GenerateCandidates(removeMissing)
	require.ErrorContains(t, err, "was not found")

	duplicateAdd := valid()
	duplicateAdd.Variants[0].Operations = append(duplicateAdd.Variants[0].Operations, GraphMutation{Op: "add_node", Node: map[string]any{"id": "track", "type": GraphTrackerLinear}})
	_, _, err = GenerateCandidates(duplicateAdd)
	require.ErrorContains(t, err, "adds duplicate node")

	invalidFinalGraph := valid()
	invalidFinalGraph.Variants[0].Operations = invalidFinalGraph.Variants[0].Operations[:3]
	invalidFinalGraph.Variants[0].Operations = append(invalidFinalGraph.Variants[0].Operations, GraphMutation{Op: "remove_node", ID: "execute"})
	_, _, err = GenerateCandidates(invalidFinalGraph)
	require.ErrorContains(t, err, "produced an invalid graph")

	badOutput := valid()
	badOutput.Variants[0].Operations = append(badOutput.Variants[0].Operations, GraphMutation{Op: "set_output"})
	_, _, err = GenerateCandidates(badOutput)
	require.ErrorContains(t, err, "set_output requires output")
}

func graphSearchHasNode(graph map[string]any, id string) bool {
	for _, raw := range graph["nodes"].([]any) {
		if node, ok := raw.(map[string]any); ok && node["id"] == id {
			return true
		}
	}
	return false
}
