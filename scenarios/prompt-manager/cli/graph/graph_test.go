package graph

import (
	"errors"
	"strings"
	"testing"

	clitest "prompt-manager/cli/internal/testutil"
)

func TestCommandsRegistersGraphCommand(t *testing.T) {
	group := Commands(nil)
	if group.Title != "Graph" || len(group.Commands) != 1 {
		t.Fatalf("unexpected command group: %+v", group)
	}
	if group.Commands[0].Name != "graph" || !group.Commands[0].NeedsAPI || !group.Commands[0].PassHelpToRun {
		t.Fatalf("unexpected command metadata: %+v", group.Commands[0])
	}
}

func TestUsageTextDocumentsHealthCommand(t *testing.T) {
	for _, command := range []string{"health", "cliless-skills", "runtime"} {
		if !strings.Contains(usageText(), command) {
			t.Errorf("usage text missing %q command: %s", command, usageText())
		}
	}
}

func TestHelpRoutesToSubcommandUsageWithoutReadingTheGraph(t *testing.T) {
	if err := route(nil, []string{"--help"}); err != nil {
		t.Fatalf("route --help error = %v", err)
	}
}

func TestCmdShowFetchesGraphAndPrintsContractSummary(t *testing.T) {
	ctx := clitest.NewContext(t)
	ctx.Respond("GET", "/graph", graphIndex{
		GeneratedAt: "2026-05-01T12:00:00Z",
		Graph: graph{
			Nodes: []node{
				{ID: "team-1", Type: "team", Label: "Core Team"},
				{ID: "agent-1", Type: "agent", Label: "Runtime Agent"},
				{ID: "skill-1", Type: "skill", Label: "Testing Skill"},
				{ID: "cli:prompt-manager", Type: "cli", Label: "prompt-manager"},
			},
			Edges: []edge{
				{From: "agent-1", To: "skill-1", Kind: "skill-use"},
				{From: "skill-1", To: "cli:prompt-manager", Kind: "code-usage"},
			},
			HealthScores: []healthScore{
				{NodeID: "agent-1", Score: 0.90},
				{NodeID: "skill-1", Score: 0.70},
			},
		},
	})

	stdout, stderr, err := clitest.Output(t, func() error {
		return cmdShow(ctx, nil)
	})
	if err != nil {
		t.Fatalf("cmdShow: %v", err)
	}
	if stderr != "" {
		t.Fatalf("unexpected stderr: %s", stderr)
	}

	req := ctx.LastRequest()
	if req.Method != "GET" || req.Path != "/graph" {
		t.Fatalf("unexpected request: %+v", req)
	}
	for _, want := range []string{
		"Graph Summary (generated 2026-05-01T12:00:00Z)",
		"Teams:  1",
		"Agents: 1",
		"Skills: 1",
		"CLIs:   1",
		"skill-use: 1",
		"code-usage: 1",
		"Health: 0.80 avg across 2 scored nodes",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout missing %q: %s", want, stdout)
		}
	}
}

func TestCmdNodeRejectsMissingIDBeforeAPI(t *testing.T) {
	ctx := clitest.NewContext(t)
	err := cmdNode(ctx, nil)
	if err == nil {
		t.Fatal("expected missing node id to fail")
	}
	if !strings.Contains(err.Error(), "usage: graph node") {
		t.Fatalf("unexpected error: %v", err)
	}
	ctx.RequireNoRequests()
}

func TestCmdPopularSurfacesAPIError(t *testing.T) {
	ctx := clitest.NewContext(t)
	ctx.Fail("GET", "/graph/popular", errors.New("graph index unavailable"))

	err := cmdPopular(ctx, []string{"--limit=3"})
	if err == nil {
		t.Fatal("expected API error")
	}
	if !strings.Contains(err.Error(), "failed to fetch popular nodes") || !strings.Contains(err.Error(), "graph index unavailable") {
		t.Fatalf("unexpected error: %v", err)
	}

	req := ctx.LastRequest()
	if req.Method != "GET" || req.Path != "/graph/popular" || req.Query.Get("limit") != "3" {
		t.Fatalf("unexpected request: %+v", req)
	}
}

func TestCmdHealthTypeFilterFetchesGraphAndFiltersScores(t *testing.T) {
	ctx := clitest.NewContext(t)
	ctx.Respond("GET", "/graph/health", []healthScore{
		{
			NodeID: "agent-1",
			Score:  0.63,
			Messages: []healthMessage{{
				Severity: "warning",
				Summary:  "missing linked skills",
			}},
		},
		{
			NodeID: "skill-1",
			Score:  0.91,
			Messages: []healthMessage{{
				Severity: "info",
				Summary:  "well connected",
			}},
		},
	})
	ctx.Respond("GET", "/graph", graphIndex{
		Graph: graph{
			Nodes: []node{
				{ID: "agent-1", Type: "agent", Label: "Runtime Agent"},
				{ID: "skill-1", Type: "skill", Label: "Testing Skill"},
			},
		},
	})

	stdout, stderr, err := clitest.Output(t, func() error {
		return cmdHealth(ctx, []string{"--type=skill"})
	})
	if err != nil {
		t.Fatalf("cmdHealth: %v", err)
	}
	if stderr != "" {
		t.Fatalf("unexpected stderr: %s", stderr)
	}
	if !strings.Contains(stdout, "Health summary: 1 scored nodes") || !strings.Contains(stdout, "skill-1") || !strings.Contains(stdout, "well connected") {
		t.Fatalf("stdout missing filtered health result: %s", stdout)
	}
	if strings.Contains(stdout, "agent-1") || strings.Contains(stdout, "missing linked skills") {
		t.Fatalf("stdout included filtered-out agent score: %s", stdout)
	}

	requests := ctx.Requests()
	if len(requests) != 2 {
		t.Fatalf("request count = %d, want 2: %+v", len(requests), requests)
	}
	if requests[0].Method != "GET" || requests[0].Path != "/graph/health" {
		t.Fatalf("unexpected health request: %+v", requests[0])
	}
	if requests[1].Method != "GET" || requests[1].Path != "/graph" {
		t.Fatalf("unexpected graph request: %+v", requests[1])
	}
}

func TestCmdHealthFiltersTeamSortsWorstAndEmitsJSON(t *testing.T) {
	ctx := clitest.NewContext(t)
	ctx.Respond("GET", "/graph/health", []healthScore{
		{NodeID: "member-a", Score: 0.4},
		{NodeID: "team-a", Score: 0.2},
		{NodeID: "member-b", Score: 0.1},
		{NodeID: "skill-1", Score: 0.0},
	})
	ctx.Respond("GET", "/graph", graphIndex{Graph: graph{
		Nodes: []node{
			{ID: "team-a", Type: "team"},
			{ID: "member-a", Type: "agent"},
			{ID: "member-b", Type: "agent"},
			{ID: "skill-1", Type: "skill"},
		},
		Edges: []edge{{From: "team-a", To: "member-a", Kind: "membership"}, {From: "team-a", To: "member-b", Kind: "membership"}},
	}})

	stdout, _, err := clitest.Output(t, func() error {
		return cmdHealth(ctx, []string{"--team", "team-a", "--worst", "2"})
	})
	if err != nil {
		t.Fatalf("cmdHealth: %v", err)
	}
	// The summary covers every node the filters kept (team-a, member-a,
	// member-b), not just the two rows --worst prints. Summarising the
	// truncated rows would report the mean of the worst N as if it were the
	// corpus score.
	if !strings.Contains(stdout, "Health summary: 3 scored nodes | mean 0.23 | below 0.30: 2") {
		t.Fatalf("missing summary: %s", stdout)
	}
	if strings.Index(stdout, "member-b") > strings.Index(stdout, "team-a") {
		t.Fatalf("worst rows not ascending: %s", stdout)
	}
	if strings.Contains(stdout, "member-a") || strings.Contains(stdout, "skill-1") {
		t.Fatalf("team/worst filter leaked rows: %s", stdout)
	}

	jsonOut, _, err := clitest.Output(t, func() error {
		return cmdHealth(ctx, []string{"--team", "team-a", "--json"})
	})
	if err != nil {
		t.Fatalf("cmdHealth json: %v", err)
	}
	if !strings.HasPrefix(strings.TrimSpace(jsonOut), "[") || !strings.Contains(jsonOut, `"score": 0.1`) {
		t.Fatalf("expected parseable score JSON: %s", jsonOut)
	}
}

func TestCmdHealthExcludesSyntheticCLINodesByDefault(t *testing.T) {
	respond := func(ctx *clitest.Context) {
		ctx.Respond("GET", "/graph/health", []healthScore{
			{NodeID: "cli:awk", Score: 0.0},
			{NodeID: "cli:cat", Score: 0.0},
			{NodeID: "skill-1", Score: 0.4},
		})
		ctx.Respond("GET", "/graph", graphIndex{Graph: graph{
			Nodes: []node{
				{ID: "cli:awk", Type: "cli"},
				{ID: "cli:cat", Type: "cli"},
				{ID: "skill-1", Type: "skill"},
			},
		}})
	}

	ctx := clitest.NewContext(t)
	respond(ctx)
	stdout, _, err := clitest.Output(t, func() error {
		return cmdHealth(ctx, []string{"--worst", "3"})
	})
	if err != nil {
		t.Fatalf("cmdHealth: %v", err)
	}
	// cli nodes are synthetic and score 0 by construction, so an unfiltered
	// ranking would bury every authored finding under cli:awk / cli:cat.
	if strings.Contains(stdout, "cli:awk") || strings.Contains(stdout, "cli:cat") {
		t.Fatalf("synthetic cli nodes leaked into default ranking: %s", stdout)
	}
	if !strings.Contains(stdout, "skill-1") {
		t.Fatalf("authored node missing from ranking: %s", stdout)
	}

	ctx2 := clitest.NewContext(t)
	respond(ctx2)
	cliOut, _, err := clitest.Output(t, func() error {
		return cmdHealth(ctx2, []string{"--type", "cli", "--worst", "3"})
	})
	if err != nil {
		t.Fatalf("cmdHealth --type cli: %v", err)
	}
	if !strings.Contains(cliOut, "cli:awk") {
		t.Fatalf("explicit --type cli should surface cli nodes: %s", cliOut)
	}
}

func TestHealthTypeFilterAcceptsCommaSeparatedTypes(t *testing.T) {
	allowed := healthTypeFilter("skill, agent")
	if !allowed["skill"] || !allowed["agent"] {
		t.Fatalf("comma-separated types not parsed: %#v", allowed)
	}
	if allowed["cli"] || allowed["team"] {
		t.Fatalf("unnamed types must not be allowed: %#v", allowed)
	}
}
