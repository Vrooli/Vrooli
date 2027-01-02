package provenance

import "testing"

func TestAnAgentProfileAndAPersonsSessionsAreNeverTheSameAgent(t *testing.T) {
	launched := AgentProfile("claude-code", nil)
	attached := AgentProfile("claude-code", map[string]string{"execution_mode": "attached"})
	permitted := AgentProfile("claude-code", map[string]string{"authorization_id": "g1"})
	if launched != "claude-code" || attached != "sessions:claude-code" || permitted != attached {
		t.Fatalf("%q %q %q", launched, attached, permitted)
	}
	if posing := AgentProfile(attached, nil); posing != "" {
		t.Fatalf("a launch profile passed for sessions: %q", posing)
	}
	if name := AgentName(attached); name != "Claude Code sessions you start in Web Console, signed in" || AgentName(launched) != launched {
		t.Fatal(name)
	}
}
