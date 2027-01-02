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

func TestAgentSessionRuntimeSendsExpectedRevision(t *testing.T) {
	var body struct {
		Variant               string `json:"variant"`
		ObservationPreference string `json:"observation_preference"`
		PlanningMode          string `json:"planning_mode"`
		InferenceProfile      string `json:"inference_profile"`
		ExpectedRevision      int64  `json:"expected_revision"`
	}
	paths := []string{}
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/agent-sessions/s1":
			_, _ = w.Write([]byte(`{"session":{"id":"s1","revision":7}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/agent-sessions/s1/runtime":
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			_, _ = w.Write([]byte(`{"session":{"id":"s1"}}`))
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	require.NoError(t, err)
	var runtime cliapp.Command
	for _, candidate := range AgentSessionGroup(core).Subcommands {
		if candidate.Name == "runtime" {
			runtime = candidate
		}
	}
	require.NotNil(t, runtime.RunCtx)
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(runtime.Args, []string{
		"s1", "--variant", "alternate", "--observation-preference", "image-first",
		"--planning-mode", "direct", "--inference-profile", "local-first", "--json",
	}, core, &out, &out)
	require.NoError(t, err)
	require.NoError(t, runtime.RunCtx(ctx))
	require.Equal(t, "alternate", body.Variant)
	require.Equal(t, "image-first", body.ObservationPreference)
	require.Equal(t, "direct", body.PlanningMode)
	require.Equal(t, "local-first", body.InferenceProfile)
	require.Equal(t, int64(7), body.ExpectedRevision)
	require.Equal(t, []string{
		"GET /api/v1/agent-sessions/s1",
		"POST /api/v1/agent-sessions/s1/runtime",
	}, paths)
}

func TestAgentSessionPlanPostsProbe(t *testing.T) {
	paths := []string{}
	var body struct {
		Goal string `json:"goal"`
	}
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/agent-sessions/s1/plan" {
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			_, _ = w.Write([]byte(`{"probe":{"session_id":"s1","runtime":{"inference_profile":"local-first"},"latency_ms":2}}`))
			return
		}
		t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	require.NoError(t, err)
	var plan cliapp.Command
	for _, candidate := range AgentSessionGroup(core).Subcommands {
		if candidate.Name == "plan" {
			plan = candidate
		}
	}
	require.NotNil(t, plan.RunCtx)
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(plan.Args, []string{"s1", "--goal", "Wait for the screen to settle", "--json"}, core, &out, &out)
	require.NoError(t, err)
	require.NoError(t, plan.RunCtx(ctx))
	require.Equal(t, "Wait for the screen to settle", body.Goal)
	require.Equal(t, []string{"POST /api/v1/agent-sessions/s1/plan"}, paths)
}
