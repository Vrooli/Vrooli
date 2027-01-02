package research

import (
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/research"
	"strings"
	"testing"
)

func TestRecoveryInstructions(t *testing.T) {
	if len(recoveryInstructions([]*researchv1.SourceRecovery{nil})) != 0 {
		t.Fatal("readable pages should not produce a handoff")
	}
	step := &researchv1.SourceRecovery{Url: "https://example.org", Action: "user_review", Instruction: "Request an excerpt", Skill: "browser-agent-access"}
	text := strings.Join(recoveryInstructions([]*researchv1.SourceRecovery{step, step}), "\n")
	if !strings.Contains(text, "Request an excerpt") || !strings.Contains(text, "https://example.org") || strings.Count(text, "prompt-manager skill read browser-agent-access") != 1 {
		t.Fatal(text)
	}
}
