package control

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	testutil "github.com/vrooli/cli-core/cliapptest"
)

func TestBenchmarkRouteRunSendsDecisionOwnedRequest(t *testing.T) {
	var received map[string]any
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/api/v1/benchmarks/experiments", r.URL.Path)
		require.NoError(t, json.NewDecoder(r.Body).Decode(&received))
		_, _ = w.Write([]byte(`{"id":"exp-1","status":"running"}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	require.NoError(t, err)
	var command cliapp.Command
	for _, candidate := range BenchmarkGroup(core).Subcommands {
		if candidate.Name == "route-run" {
			command = candidate
		}
	}
	require.NotNil(t, command.RunCtx)
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(command.Args, []string{
		"decision-1", "--max-trials", "1", "--seed", "7", "--route-note", "live benchmark", "--no-watch", "--json",
	}, core, &out, &out)
	require.NoError(t, err)
	require.NoError(t, command.RunCtx(ctx))
	require.Equal(t, "decision-1", received["route_decision_id"])
	require.Equal(t, "live benchmark", received["route_note"])
	require.Equal(t, float64(7), received["seed"])
	_, hasBenchmarks := received["benchmarks"]
	_, hasControllers := received["controllers"]
	require.False(t, hasBenchmarks)
	require.False(t, hasControllers)
	policy, ok := received["policy"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, float64(1), policy["max_trials"])
}
