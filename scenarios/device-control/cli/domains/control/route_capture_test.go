package control

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	testutil "github.com/vrooli/cli-core/cliapptest"
)

func TestParseRouteCapture(t *testing.T) {
	build := func(t *testing.T, args ...string) cliapp.RunContext {
		t.Helper()
		ctx, err := cliapp.NewTestRunContextFromArgs(cliapp.ArgSchema{Flags: routeCaptureFlags}, args, nil, &bytes.Buffer{}, &bytes.Buffer{})
		require.NoError(t, err)
		return ctx
	}
	route, err := parseRouteCapture(build(t))
	require.NoError(t, err)
	require.Nil(t, route)

	route, err = parseRouteCapture(build(t, "--route-decision", "decision-1", "--route-metric", "42.5", "--route-note", "live"))
	require.NoError(t, err)
	require.Equal(t, "decision-1", route["decision_id"])
	require.Equal(t, 42.5, route["metric"])
	require.Equal(t, "live", route["note"])

	_, err = parseRouteCapture(build(t, "--route-metric", "42"))
	require.ErrorContains(t, err, "--route-decision is required")
	_, err = parseRouteCapture(build(t, "--route-decision", "decision-1", "--route-metric", "NaN"))
	require.ErrorContains(t, err, "finite number")
}

func TestFlowRunAndAgentSessionRunSendRouteCaptureBinding(t *testing.T) {
	var flowBody struct {
		Route struct {
			DecisionID string   `json:"decision_id"`
			Metric     *float64 `json:"metric"`
			Note       string   `json:"note"`
		} `json:"route"`
	}
	flowServer := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/api/v1/flows/run", r.URL.Path)
		require.NoError(t, json.NewDecoder(r.Body).Decode(&flowBody))
		_, _ = w.Write([]byte(`{"disposition":"passed","route_capture":{"decision_id":"decision-1","feedback_id":"feedback-1"}}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: flowServer.URL, AllowAnonymous: true})
	require.NoError(t, err)
	flowPath := filepath.Join(t.TempDir(), "flow.json")
	require.NoError(t, os.WriteFile(flowPath, []byte(`{"steps":[{"id":"home","kind":"key","target":"KEYCODE_HOME"}]}`), 0o600))
	var run cliapp.Command
	for _, candidate := range FlowGroup(core).Subcommands {
		if candidate.Name == "run" {
			run = candidate
		}
	}
	require.NotNil(t, run.RunCtx)
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(run.Args, []string{
		"--file", flowPath, "--device", "phone", "--route-decision", "decision-1",
		"--route-metric", "19.5", "--route-note", "flow live", "--json",
	}, core, &out, &out)
	require.NoError(t, err)
	require.NoError(t, run.RunCtx(ctx))
	require.Equal(t, "decision-1", flowBody.Route.DecisionID)
	require.NotNil(t, flowBody.Route.Metric)
	require.Equal(t, 19.5, *flowBody.Route.Metric)
	require.Equal(t, "flow live", flowBody.Route.Note)

	graphPath := filepath.Join(t.TempDir(), "live-graph.yaml")
	require.NoError(t, os.WriteFile(graphPath, []byte("output: verify\nnodes:\n  - {id: world, type: observer.world}\n"), 0o600))
	var sessionBody struct {
		PlannerTimeoutMS       int            `json:"planner_timeout_ms"`
		PlannerMaxOutputTokens int            `json:"planner_max_output_tokens"`
		NavigationMemory       string         `json:"navigation_memory"`
		ExpectText             string         `json:"expect_text"`
		Graph                  map[string]any `json:"graph"`
		Route                  struct {
			DecisionID string   `json:"decision_id"`
			Metric     *float64 `json:"metric"`
		} `json:"route"`
	}
	sessionServer := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/agent-sessions/session-1":
			_, _ = w.Write([]byte(`{"session":{"revision":3}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/agent-sessions/session-1/run":
			require.NoError(t, json.NewDecoder(r.Body).Decode(&sessionBody))
			_, _ = w.Write([]byte(`{"session":{"id":"session-1","runs":[]}}`))
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	core, err = cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: sessionServer.URL, AllowAnonymous: true})
	require.NoError(t, err)
	var sessionRun cliapp.Command
	for _, candidate := range AgentSessionGroup(core).Subcommands {
		if candidate.Name == "run" {
			sessionRun = candidate
		}
	}
	require.NotNil(t, sessionRun.RunCtx)
	out.Reset()
	ctx, err = cliapp.NewTestRunContextFromArgs(sessionRun.Args, []string{
		"session-1", "--skill-available", "--expected-revision", "3", "--planner-timeout-ms", "4000", "--planner-max-output-tokens", "128", "--navigation-memory", "disabled", "--expect-text", "Outcome: saved", "--graph", graphPath, "--route-decision", "decision-2", "--route-metric", "8", "--json",
	}, core, &out, &out)
	require.NoError(t, err)
	require.NoError(t, sessionRun.RunCtx(ctx))
	require.Equal(t, "decision-2", sessionBody.Route.DecisionID)
	require.NotNil(t, sessionBody.Route.Metric)
	require.Equal(t, 8.0, *sessionBody.Route.Metric)
	require.Equal(t, 4000, sessionBody.PlannerTimeoutMS)
	require.Equal(t, 128, sessionBody.PlannerMaxOutputTokens)
	require.Equal(t, "disabled", sessionBody.NavigationMemory)
	require.Equal(t, "Outcome: saved", sessionBody.ExpectText)
	require.Equal(t, "verify", sessionBody.Graph["output"])
}
