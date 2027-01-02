package recovery

import (
	"strings"
	"testing"
)

func TestRecoveryPromptUsesSupportedScenarioReadAndBoundedSearches(t *testing.T) {
	prompt := CodingAgentPrompt(CodingAgentRequest{Scenario: "experience-manager", Reason: "health check exhausted"})
	for _, want := range []string{
		"vrooli scenario status \"experience-manager\" --json",
		"scenarios/experience-manager",
		"never recursively search /, the whole repository, home, backup, or mounted media roots",
		"Treat a timed-out command as still running",
		"do not repeat an unchanged search",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("recovery prompt missing %q", want)
		}
	}
}

func TestOpenCodeRecoveryUsesPrivateServer(t *testing.T) {
	got := CodingAgentArguments("opencode", "recover this scenario")
	want := []string{"--standalone", "run", "recover this scenario"}
	if len(got) != len(want) {
		t.Fatalf("OpenCode args = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("OpenCode args = %q, want %q", got, want)
		}
	}
}
