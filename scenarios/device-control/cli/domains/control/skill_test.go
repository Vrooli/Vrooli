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

func TestParseSkillArgumentsParsesScalarsAndRejectsDuplicates(t *testing.T) {
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "arg", Repeated: true}, {Name: "args"},
	}}
	ctx, err := cliapp.NewTestRunContextFromArgs(schema, []string{
		"--arg", "settle_ms=5", "--arg", "enabled=true", "--arg", "label=hello",
	}, nil, &bytes.Buffer{}, &bytes.Buffer{})
	require.NoError(t, err)
	arguments, err := parseSkillArguments(ctx)
	require.NoError(t, err)
	require.Equal(t, 5.0, arguments["settle_ms"])
	require.Equal(t, true, arguments["enabled"])
	require.Equal(t, "hello", arguments["label"])

	ctx, err = cliapp.NewTestRunContextFromArgs(schema, []string{`--args`, `{"count":2,"text":"quoted"}`, "--arg", "flag=false"}, nil, &bytes.Buffer{}, &bytes.Buffer{})
	require.NoError(t, err)
	arguments, err = parseSkillArguments(ctx)
	require.NoError(t, err)
	require.Equal(t, 2.0, arguments["count"])
	require.Equal(t, "quoted", arguments["text"])
	require.Equal(t, false, arguments["flag"])

	for _, args := range [][]string{{"--arg", "missing-equals"}, {"--arg", "=value"}, {"--arg", "a=1", "--arg", "a=2"}, {"--args", "[]"}} {
		ctx, err := cliapp.NewTestRunContextFromArgs(schema, args, nil, &bytes.Buffer{}, &bytes.Buffer{})
		require.NoError(t, err)
		_, err = parseSkillArguments(ctx)
		require.Error(t, err, args)
	}
}

func TestSkillGroupListAndGet(t *testing.T) {
	paths := []string{}
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/api/v1/skills/settle" {
			_, _ = w.Write([]byte(`{"skill":{"id":"settle"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"catalog_version":1,"skills":[]}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	require.NoError(t, err)
	group := SkillGroup(core)
	var list, get cliapp.Command
	for _, candidate := range group.Subcommands {
		switch candidate.Name {
		case "list":
			list = candidate
		case "get":
			get = candidate
		}
	}
	require.NotNil(t, list.RunCtx)
	require.NotNil(t, get.RunCtx)
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(list.Args, []string{"--json"}, core, &out, &out)
	require.NoError(t, err)
	require.NoError(t, list.RunCtx(ctx))
	ctx, err = cliapp.NewTestRunContextFromArgs(get.Args, []string{"settle", "--json"}, core, &out, &out)
	require.NoError(t, err)
	require.NoError(t, get.RunCtx(ctx))
	require.Equal(t, []string{"/api/v1/skills", "/api/v1/skills/settle"}, paths)
}

func TestAgentSessionSkillsAndSkillCommands(t *testing.T) {
	var body struct {
		Skill            string         `json:"skill"`
		Arguments        map[string]any `json:"arguments"`
		ExpectedRevision int64          `json:"expected_revision"`
	}
	paths := []string{}
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/agent-sessions/s1/skills":
			_, _ = w.Write([]byte(`{"session_id":"s1","revision":4,"skills":[]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/agent-sessions/s1":
			_, _ = w.Write([]byte(`{"session":{"id":"s1","revision":4}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/agent-sessions/s1/skill":
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			_, _ = w.Write([]byte(`{"session":{"id":"s1"},"outcomes":[]}`))
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	require.NoError(t, err)
	var skills, skill cliapp.Command
	for _, candidate := range AgentSessionGroup(core).Subcommands {
		switch candidate.Name {
		case "skills":
			skills = candidate
		case "skill":
			skill = candidate
		}
	}
	require.NotNil(t, skills.RunCtx)
	require.NotNil(t, skill.RunCtx)
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(skills.Args, []string{"s1", "--json"}, core, &out, &out)
	require.NoError(t, err)
	require.NoError(t, skills.RunCtx(ctx))

	out.Reset()
	ctx, err = cliapp.NewTestRunContextFromArgs(skill.Args, []string{
		"s1", "settle", "--arg", "settle_ms=1", "--arg", "count=3", "--json",
	}, core, &out, &out)
	require.NoError(t, err)
	require.NoError(t, skill.RunCtx(ctx))
	require.Equal(t, "settle", body.Skill)
	require.Equal(t, int64(4), body.ExpectedRevision)
	require.Equal(t, 1.0, body.Arguments["settle_ms"])
	require.Equal(t, 3.0, body.Arguments["count"])
	require.Equal(t, []string{
		"GET /api/v1/agent-sessions/s1/skills",
		"GET /api/v1/agent-sessions/s1",
		"POST /api/v1/agent-sessions/s1/skill",
	}, paths)
}
