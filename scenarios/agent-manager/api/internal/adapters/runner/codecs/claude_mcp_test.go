package codecs

import (
	"slices"
	"testing"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/domain"
	"github.com/google/uuid"
)

func TestClaudeBuildArgsUsesStrictRunScopedMCPConfig(t *testing.T) {
	c := NewClaudeForTest()
	config := &domain.RunConfig{RunnerType: domain.RunnerTypeClaudeCode, MaxTurns: 1}
	env := map[string]string{claudeMCPConfigEnv: "/run/private/mcp/selection.json"}
	args := c.BuildArgs(c.NewState(), runner.ExecuteRequest{ResolvedConfig: config, Environment: env})
	want := []string{"--mcp-config", env[claudeMCPConfigEnv], "--strict-mcp-config"}
	if index := slices.Index(args, "--mcp-config"); index < 0 || index+3 > len(args) || !slices.Equal(args[index:index+3], want) {
		t.Fatalf("Claude launch arguments lack the strict selected MCP config: %v", args)
	}
	continued := c.BuildContinueArgs(c.NewState(), runner.ContinueRequest{RunID: uuid.New(), SessionID: "session-1", ResolvedConfig: config, Environment: env})
	if index := slices.Index(continued, "--mcp-config"); index < 0 || index+3 > len(continued) || !slices.Equal(continued[index:index+3], want) {
		t.Fatalf("Claude continuation arguments lack the strict selected MCP config: %v", continued)
	}
}
