package harnesscontract

import (
	"testing"
	"time"
)

func TestConformanceRejectsHandWrittenPatchAgent(t *testing.T) {
	contract, _ := Load("")
	config := map[string]any{
		"default_agent": "local",
		"agent": map[string]any{
			"local": map[string]any{"prompt": "You are a compact agent", "tools": map[string]any{"read": true}},
		},
	}
	verdict := contract.Conformance(Topology{Config: config, Now: time.Now()})
	if verdict.Pass {
		t.Fatal("patch agent should fail conformance")
	}
	if !hasCode(verdict.Findings, "patch_agent") || !hasCode(verdict.Findings, "default_agent_is_patch") {
		t.Fatalf("findings = %+v", verdict.Findings)
	}
}

func TestConformanceRejectsUnmeasuredLocalModels(t *testing.T) {
	contract, _ := Load("")
	now := time.Now()
	config := map[string]any{
		"model": "ollama/granite:8b",
		"provider": map[string]any{
			"ollama": map[string]any{
				"models": map[string]any{"granite:8b": map[string]any{}, "gemma:12b": map[string]any{}},
			},
		},
	}
	policy := &RunnerPolicy{Roles: map[string]RunnerRole{
		"code.local": {Model: "gemma:12b", Capabilities: []string{"code", "tools"}},
	}}
	evidence := &Evidence{Models: map[string]ModelEvidence{
		"gemma:12b": passingRecordWithDigest(contract, now, "sha256:gemma"),
	}}
	verdict := contract.Conformance(Topology{
		Config: config, Policy: policy, Evidence: evidence,
		Digests: map[string]string{"gemma:12b": "sha256:gemma"}, Now: now,
	})
	if verdict.Pass {
		t.Fatal("granite has no evidence and must fail")
	}
	if !findingFor(verdict.Findings, "granite:8b") {
		t.Fatalf("granite finding missing: %+v", verdict.Findings)
	}
	if findingFor(verdict.Findings, "gemma:12b") {
		t.Fatalf("admitted gemma should not be reported: %+v", verdict.Findings)
	}
}

func TestConformancePassesMeasuredTopology(t *testing.T) {
	contract, _ := Load("")
	now := time.Now()
	config := map[string]any{
		"default_agent": "build",
		"model":         "opencode-go/deepseek-v4.1-flash",
		"provider": map[string]any{
			"ollama": map[string]any{"models": map[string]any{"gemma:12b": map[string]any{}}},
		},
	}
	policy := &RunnerPolicy{Roles: map[string]RunnerRole{
		"code.local": {Model: "gemma:12b", Capabilities: []string{"code", "tools"}},
		"chat.local": {Model: "chat:4b", Capabilities: []string{"chat"}},
	}}
	evidence := &Evidence{Models: map[string]ModelEvidence{
		"gemma:12b": passingRecordWithDigest(contract, now, "sha256:gemma"),
	}}
	verdict := contract.Conformance(Topology{
		Config: config, Policy: policy, Evidence: evidence,
		Digests: map[string]string{"gemma:12b": "sha256:gemma"}, Now: now,
	})
	if !verdict.Pass || verdict.Errors != 0 {
		t.Fatalf("expected pass: %+v", verdict)
	}
}

func TestConformanceRejectsUnboundLocalDigest(t *testing.T) {
	contract, _ := Load("")
	now := time.Now()
	config := map[string]any{
		"provider": map[string]any{
			"ollama": map[string]any{"models": map[string]any{"gemma:12b": map[string]any{}}},
		},
	}
	evidence := &Evidence{Models: map[string]ModelEvidence{
		"gemma:12b": passingRecordWithDigest(contract, now, "sha256:gemma"),
	}}
	verdict := contract.Conformance(Topology{Config: config, Evidence: evidence, Now: now})
	if verdict.Pass || !hasCode(verdict.Findings, "unbound_runtime_digest") {
		t.Fatalf("expected an unbound digest finding: %+v", verdict.Findings)
	}
}

func TestConformanceRejectsDigestMismatch(t *testing.T) {
	contract, _ := Load("")
	now := time.Now()
	config := map[string]any{
		"provider": map[string]any{
			"ollama": map[string]any{"models": map[string]any{"gemma:12b": map[string]any{}}},
		},
	}
	evidence := &Evidence{Models: map[string]ModelEvidence{
		"gemma:12b": passingRecordWithDigest(contract, now, "sha256:old"),
	}}
	verdict := contract.Conformance(Topology{
		Config: config, Evidence: evidence,
		Digests: map[string]string{"gemma:12b": "sha256:live"}, Now: now,
	})
	if verdict.Pass || !findingFor(verdict.Findings, "gemma:12b") {
		t.Fatalf("digest mismatch must fail: %+v", verdict.Findings)
	}
}

func hasCode(findings []Finding, code string) bool {
	for _, finding := range findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func findingFor(findings []Finding, model string) bool {
	for _, finding := range findings {
		if finding.Model == model {
			return true
		}
	}
	return false
}

func TestConformanceAcceptsADeclaredAgentProfile(t *testing.T) {
	contract, _ := Load("")
	profile, ok := contract.AgentProfile("local-compact")
	if !ok {
		t.Fatal("local-compact profile missing")
	}
	config := map[string]any{
		"default_agent": "local",
		"model":         "ollama/gemma:12b",
		"agent": map[string]any{
			"local": map[string]any{
				"mode":   profile.Mode,
				"model":  "ollama/gemma:12b",
				"prompt": profile.Prompt,
				"steps":  float64(profile.Steps),
				"tools":  boolMapToAny(profile.Tools),
			},
		},
		"provider": map[string]any{"ollama": map[string]any{"models": map[string]any{}}},
	}
	verdict := contract.Conformance(Topology{Config: config, Now: time.Now()})
	for _, finding := range verdict.Findings {
		if finding.Code == "patch_agent" || finding.Code == "default_agent_is_patch" {
			t.Fatalf("declared profile was treated as a patch: %+v", finding)
		}
	}
}

func boolMapToAny(in map[string]bool) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func TestConformanceWarnsOnStaleRunnerPolicy(t *testing.T) {
	contract, _ := Load("")
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	policy := &RunnerPolicy{
		Provenance:          RunnerProvenance{ObservedAt: "2026-11-01"},
		StalenessBudgetDays: 14,
		Roles:               map[string]RunnerRole{},
	}
	verdict := contract.Conformance(Topology{Config: map[string]any{}, Policy: policy, Now: now})
	if !hasCode(verdict.Findings, "policy_stale") {
		t.Fatalf("findings = %+v", verdict.Findings)
	}
}

func TestConformanceChecksOtherLocalProviders(t *testing.T) {
	contract, _ := Load("")
	config := map[string]any{
		"provider": map[string]any{
			"llama-cpp": map[string]any{
				"options": map[string]any{"baseURL": "http://127.0.0.1:8090/v1"},
				"models":  map[string]any{"local:7b": map[string]any{}},
			},
		},
	}
	verdict := contract.Conformance(Topology{Config: config, Now: time.Now()})
	if !findingFor(verdict.Findings, "local:7b") {
		t.Fatalf("llama-cpp model was not checked: %+v", verdict.Findings)
	}
}
