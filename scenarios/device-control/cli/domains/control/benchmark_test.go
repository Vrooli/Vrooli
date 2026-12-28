package control

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	testutil "github.com/vrooli/cli-core/cliapptest"
)

func TestParseBenchmarkControllerCollectsRepeatedArgs(t *testing.T) {
	spec, err := parseBenchmarkController("ext=external-command,command=/path/adapter,args=--suite,args=demo,input_mode=keys")
	require.NoError(t, err)
	require.Equal(t, "ext", spec["id"])
	require.Equal(t, "external-command", spec["kind"])
	options := spec["options"].(map[string]any)
	require.Equal(t, "/path/adapter", options["command"])
	require.Equal(t, []string{"--suite", "demo"}, options["args"])
	require.Equal(t, "keys", options["input_mode"])

	single, err := parseBenchmarkController("ext=external-command,args=demo")
	require.NoError(t, err)
	require.Equal(t, []string{"demo"}, single["options"].(map[string]any)["args"])

	numeric, err := parseBenchmarkController("guided=ollama-browser,history=2,flag=true,toggle=false")
	require.NoError(t, err)
	numericOptions := numeric["options"].(map[string]any)
	require.Equal(t, 2, numericOptions["history"], "numeric option values must not be parsed as booleans")
	require.Equal(t, true, numericOptions["flag"])
	require.Equal(t, false, numericOptions["toggle"])
}

func TestBuildOptimizationCLIRequestMergesSpaceAndFlags(t *testing.T) {
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "benchmark", Repeated: true},
		{Name: "seed"},
	}}
	ctx, err := cliapp.NewTestRunContextFromArgs(schema, []string{"--seed", "7", "--benchmark", "reaction-time", "--benchmark", "2048"}, nil, io.Discard, io.Discard)
	require.NoError(t, err)
	space := `
id: reaction-space
base:
  kind: scripted-browser
  options:
    observation: frame
dimensions:
  - option: observation
    values: [frame, oracle]
max_candidates: 2
`
	request, err := buildOptimizationCLIRequest([]byte(space), ctx, map[string]any{"max_trials": 2})
	require.NoError(t, err)
	require.Equal(t, []string{"reaction-time", "2048"}, request["benchmarks"])
	require.Equal(t, map[string]any{"max_trials": 2}, request["policy"])
	require.Equal(t, int64(7), request["seed"])
	spaceMap, ok := request["space"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "reaction-space", spaceMap["id"])
	require.Equal(t, "scripted-browser", spaceMap["base"].(map[string]any)["kind"])

	full := `
benchmarks: [minesweeper]
space:
  id: nested-space
  base: {kind: scripted-browser}
policy:
  max_trials: 5
`
	ctx, err = cliapp.NewTestRunContextFromArgs(schema, []string{"--seed", "9"}, nil, io.Discard, io.Discard)
	require.NoError(t, err)
	request, err = buildOptimizationCLIRequest([]byte(full), ctx, map[string]any{"min_trials": 1})
	require.NoError(t, err)
	require.Equal(t, []any{"minesweeper"}, request["benchmarks"])
	require.Equal(t, "nested-space", request["space"].(map[string]any)["id"])
	require.Equal(t, map[string]any{"max_trials": 5, "min_trials": 1}, request["policy"])
	require.Equal(t, int64(9), request["seed"])

	_, err = buildOptimizationCLIRequest([]byte("- not\n- a\n- map"), ctx, nil)
	require.Error(t, err)
	_, err = buildOptimizationCLIRequest([]byte(""), ctx, nil)
	require.Error(t, err)
}

func TestBuildRouteEvaluationCLIRequestMergesDocumentAndFlags(t *testing.T) {
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "request"}, {Name: "task-set"}, {Name: "holdout", Repeated: true}, {Name: "train", Repeated: true},
		{Name: "strip-context-key", Repeated: true}, {Name: "benchmark", Repeated: true},
		{Name: "policy", Repeated: true}, {Name: "max-wall-ms"}, {Name: "max-cost-micros"},
		{Name: "max-inference-calls"}, {Name: "min-success-rate"}, {Name: "require-target", Bool: true},
		{Name: "allowed-kinds"}, {Name: "excluded-kinds"},
	}}
	document := `
policies:
  - id: rule
    kind: rules
    rules:
      - when: {platform: linux}
        config_key: "scripted-browser:abc123"
constraints:
  min_success_rate: 0.9
`
	ctx, err := cliapp.NewTestRunContextFromArgs(schema, []string{
		"--holdout", "split=holdout", "--train", "split=train", "--strip-context-key", "split",
		"--benchmark", "2048", "--max-wall-ms", "500", "--require-target",
	}, nil, io.Discard, io.Discard)
	require.NoError(t, err)
	request, err := buildRouteEvaluationCLIRequest(ctx, []byte(document))
	require.NoError(t, err)
	require.Equal(t, map[string]string{"split": "holdout"}, request["holdout"])
	require.Equal(t, map[string]string{"split": "train"}, request["train"])
	require.Equal(t, []string{"split"}, request["strip_context_keys"])
	require.Equal(t, []string{"2048"}, request["benchmarks"])
	policies := request["policies"].([]any)
	require.Len(t, policies, 1)
	require.Equal(t, "rules", policies[0].(map[string]any)["kind"])
	constraints := request["constraints"].(map[string]any)
	require.Equal(t, 0.9, constraints["min_success_rate"])
	require.Equal(t, 500.0, constraints["max_wall_ms"])
	require.Equal(t, true, constraints["require_target"])

	ctx, err = cliapp.NewTestRunContextFromArgs(schema, []string{
		"--task-set", "simulated-context-holdout-v1", "--policy", "global", "--policy", "oracle",
	}, nil, io.Discard, io.Discard)
	require.NoError(t, err)
	request, err = buildRouteEvaluationCLIRequest(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, "simulated-context-holdout-v1", request["task_set_id"])
	require.Len(t, request["policies"].([]map[string]any), 2)

	_, err = buildRouteEvaluationCLIRequest(ctx, []byte("- not\n- a\n- map"))
	require.Error(t, err)
	_, err = buildRouteEvaluationCLIRequest(ctx, []byte("   "))
	require.ErrorContains(t, err, "empty")
}

func TestBuildRoutePolicyCLIRequestMergesDocumentAndFlags(t *testing.T) {
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "request"}, {Name: "policy"}, {Name: "task-set"}, {Name: "context", Repeated: true},
		{Name: "strip-context-key", Repeated: true}, {Name: "max-wall-ms"}, {Name: "max-cost-micros"},
		{Name: "max-inference-calls"}, {Name: "min-success-rate"}, {Name: "require-target", Bool: true},
		{Name: "allowed-kinds"}, {Name: "excluded-kinds"},
	}}
	document := `
policy:
  id: rule
  kind: rules
  rules:
    - when: {platform: linux}
      config_key: "scripted-browser:abc123"
constraints:
  min_success_rate: 0.9
`
	ctx, err := cliapp.NewTestRunContextFromArgs(schema, []string{
		"--context", "platform=linux", "--context", "app=chromium", "--strip-context-key", "split",
		"--max-wall-ms", "500", "--require-target",
	}, nil, io.Discard, io.Discard)
	require.NoError(t, err)
	request, err := buildRoutePolicyCLIRequest(ctx, []byte(document))
	require.NoError(t, err)
	require.Equal(t, "rules", request["policy"].(map[string]any)["kind"])
	require.Equal(t, map[string]string{"platform": "linux", "app": "chromium"}, request["context"])
	require.Equal(t, []string{"split"}, request["strip_context_keys"])
	constraints := request["constraints"].(map[string]any)
	require.Equal(t, 0.9, constraints["min_success_rate"])
	require.Equal(t, 500.0, constraints["max_wall_ms"])
	require.Equal(t, true, constraints["require_target"])

	ctx, err = cliapp.NewTestRunContextFromArgs(schema, []string{
		"--policy", "context-nearest", "--task-set", "simulated-context-holdout-v1", "--context", "platform=linux",
	}, nil, io.Discard, io.Discard)
	require.NoError(t, err)
	request, err = buildRoutePolicyCLIRequest(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, "context-nearest", request["policy"].(map[string]any)["kind"])
	require.Equal(t, "simulated-context-holdout-v1", request["task_set_id"])
	require.Equal(t, map[string]string{"platform": "linux"}, request["context"])

	ctx, err = cliapp.NewTestRunContextFromArgs(schema, []string{}, nil, io.Discard, io.Discard)
	require.NoError(t, err)
	request, err = buildRoutePolicyCLIRequest(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, "global", request["policy"].(map[string]any)["kind"])

	_, err = buildRoutePolicyCLIRequest(ctx, []byte("   "))
	require.ErrorContains(t, err, "empty")
}

func TestBuildRouteFeedbackCLIRequestMergesDocumentAndFlags(t *testing.T) {
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "request"}, {Name: "decision"}, {Name: "metric"}, {Name: "failed", Bool: true},
		{Name: "wall-ms"}, {Name: "actions"}, {Name: "cost-micros"}, {Name: "inference-calls"},
		{Name: "input-tokens"}, {Name: "output-tokens"}, {Name: "note"},
	}}
	ctx, err := cliapp.NewTestRunContextFromArgs(schema, []string{
		"--decision", "decision-1", "--metric", "64", "--wall-ms", "450", "--actions", "3",
		"--cost-micros", "120", "--inference-calls", "2", "--input-tokens", "30", "--output-tokens", "8",
		"--note", "live check",
	}, nil, io.Discard, io.Discard)
	require.NoError(t, err)
	request, err := buildRouteFeedbackCLIRequest(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, "decision-1", request["decision_id"])
	require.Equal(t, 64.0, request["metric"])
	require.Equal(t, int64(450), request["wall_ms"])
	require.Equal(t, 3, request["actions"])
	require.Equal(t, int64(120), request["cost_micros"])
	require.Equal(t, 2, request["inference_calls"])
	require.Equal(t, 30, request["input_tokens"])
	require.Equal(t, 8, request["output_tokens"])
	require.Equal(t, "live check", request["note"])
	require.NotContains(t, request, "success")

	ctx, err = cliapp.NewTestRunContextFromArgs(schema, []string{"--failed", "--note", "timeout"}, nil, io.Discard, io.Discard)
	require.NoError(t, err)
	request, err = buildRouteFeedbackCLIRequest(ctx, []byte("decision_id: from-doc\n"))
	require.NoError(t, err)
	require.Equal(t, "from-doc", request["decision_id"])
	require.Equal(t, false, request["success"])

	ctx, err = cliapp.NewTestRunContextFromArgs(schema, []string{"--metric", "nope"}, nil, io.Discard, io.Discard)
	require.NoError(t, err)
	_, err = buildRouteFeedbackCLIRequest(ctx, nil)
	require.ErrorContains(t, err, "metric must be a number")
	ctx, err = cliapp.NewTestRunContextFromArgs(schema, []string{"--actions", "two"}, nil, io.Discard, io.Discard)
	require.NoError(t, err)
	_, err = buildRouteFeedbackCLIRequest(ctx, nil)
	require.ErrorContains(t, err, "actions must be an integer")
	ctx, err = cliapp.NewTestRunContextFromArgs(schema, []string{}, nil, io.Discard, io.Discard)
	require.NoError(t, err)
	_, err = buildRouteFeedbackCLIRequest(ctx, []byte("   "))
	require.ErrorContains(t, err, "empty")
}

func TestBuildOptimizationPresetCLIRequestReadsDeclaredSpace(t *testing.T) {
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "/api/v1/benchmarks", r.URL.Path)
		require.NoError(t, json.NewEncoder(w).Encode(map[string]any{
			"optimization_spaces": []map[string]any{{
				"id":         "reaction-grid",
				"benchmarks": []string{"reaction-time"},
				"space": map[string]any{
					"id":   "reaction-grid",
					"base": map[string]any{"kind": "scripted-browser", "options": map[string]any{"observation": "frame"}},
					"dimensions": []map[string]any{{
						"option": "observation", "values": []any{"frame", "oracle"},
					}},
				},
			}},
		}))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	require.NoError(t, err)
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "benchmark", Repeated: true}, {Name: "seed"},
	}}
	ctx, err := cliapp.NewTestRunContextFromArgs(schema, []string{"--seed", "9"}, nil, io.Discard, io.Discard)
	require.NoError(t, err)
	request, err := buildOptimizationPresetCLIRequest(ctx, core, "reaction-grid", map[string]any{"max_trials": 2})
	require.NoError(t, err)
	require.Equal(t, []string{"reaction-time"}, request["benchmarks"])
	require.Equal(t, int64(9), request["seed"])
	require.Equal(t, map[string]any{"max_trials": 2}, request["policy"])
	space := request["space"].(map[string]any)
	require.Equal(t, "reaction-grid", space["id"])
	require.Equal(t, "scripted-browser", space["base"].(map[string]any)["kind"])

	ctx, err = cliapp.NewTestRunContextFromArgs(schema, []string{"--benchmark", "typing-test"}, nil, io.Discard, io.Discard)
	require.NoError(t, err)
	request, err = buildOptimizationPresetCLIRequest(ctx, core, "reaction-grid", nil)
	require.NoError(t, err)
	require.Equal(t, []string{"typing-test"}, request["benchmarks"], "explicit benchmark flags override preset targets")

	_, err = buildOptimizationPresetCLIRequest(ctx, core, "missing-space", nil)
	require.ErrorContains(t, err, "is not declared")
}
