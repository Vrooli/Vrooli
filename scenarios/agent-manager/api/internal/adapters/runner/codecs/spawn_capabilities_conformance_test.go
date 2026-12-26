package codecs

import (
	"reflect"
	"testing"
)

type spawnCapabilityReceipt struct {
	runnerType    string
	executionMode string
	sandboxModes  []string
	nativeGoal    bool
	receiptPath   string
	harness       string
}

func TestSpawnCapabilitiesConformance(t *testing.T) {
	receipts := []spawnCapabilityReceipt{
		{runnerType: "opencode", executionMode: "codec_pipe", sandboxModes: []string{"off"}, receiptPath: "docs/reference/opencode-research-smoke.md", harness: "opencode 2.3.2 2026-12-21"},
		{runnerType: "claude-code", executionMode: "interactive", sandboxModes: []string{"tracking", "off"}, nativeGoal: true, receiptPath: "evidence/04-conformance/claude", harness: "claude-code haiku 2026-09-12"},
		{runnerType: "codex", executionMode: "codec_pipe", sandboxModes: []string{"protected", "tracking", "off"}, receiptPath: "evidence/00-baseline/codex-codec-pipe", harness: "codex-cli 0.153.4"},
		{runnerType: "codex", executionMode: "interactive", sandboxModes: []string{"tracking", "off"}, nativeGoal: true, receiptPath: "evidence/04-conformance/codex", harness: "codex-cli 0.153.4 2026-09-12"},
	}
	codecs := []Codec{NewClaudeForTest(), NewCodexForTest(), NewGrokForTest(), NewOpenCodeForTest(), NewAntigravityForTest()}
	for _, codec := range codecs {
		for _, capability := range codec.Capabilities().SpawnCapabilities {
			var matched *spawnCapabilityReceipt
			for i := range receipts {
				candidate := &receipts[i]
				if candidate.runnerType == string(codec.Type()) && candidate.executionMode == capability.ExecutionMode && candidate.nativeGoal == capability.NativeObjective && reflect.DeepEqual(candidate.sandboxModes, capability.SandboxModes) {
					matched = candidate
					break
				}
			}
			if matched == nil {
				t.Fatalf("%s declares spawn capability without a matching live-smoke receipt: %+v", codec.Type(), capability)
			}
			if matched.receiptPath == "" || matched.harness == "" {
				t.Fatalf("%s receipt metadata is incomplete: %+v", codec.Type(), *matched)
			}
		}
	}
}
