package harnesscontract

import (
	"strings"
	"testing"
	"time"
)

func withDeclaredLocalAgent(t *testing.T, contract *Contract, config map[string]any) map[string]any {
	t.Helper()
	profile, ok := contract.AgentProfile("local-compact")
	if !ok {
		t.Fatal("local-compact profile missing")
	}
	tools := map[string]any{}
	for name, enabled := range profile.Tools {
		tools[name] = enabled
	}
	config["default_agent"] = "local"
	config["agent"] = map[string]any{
		"local": map[string]any{
			"description": profile.Description,
			"mode":        profile.Mode,
			"prompt":      profile.Prompt,
			"tools":       tools,
		},
	}
	return config
}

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
		Config: withDeclaredLocalAgent(t, contract, config), Policy: policy, Evidence: evidence,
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
		Config: withDeclaredLocalAgent(t, contract, config), Policy: policy, Evidence: evidence,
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

func TestConformanceWarnsOnMeasuredRegressionForExposedModel(t *testing.T) {
	contract, _ := Load("")
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	config := map[string]any{
		"model": "ollama/m",
	}
	evidence := &Evidence{Models: map[string]ModelEvidence{
		"m": passingRecordWithDigest(contract, now, "sha256:m"),
	}}
	measurements := &MeasurementEvidence{
		GeneratedAt: now.Add(-time.Hour),
		Models: map[string]ModelMeasurement{
			"ollama/m": {Model: "ollama/m", Turns: 100, Judged: true, Pass: false, EmptyCompletionRate: 0.3},
		},
	}
	verdict := contract.Conformance(Topology{
		Config: config, Evidence: evidence, Measurements: measurements,
		Digests: map[string]string{"m": "sha256:m"}, Now: now,
	})
	if !hasCode(verdict.Findings, "measured_regression") {
		t.Fatalf("findings = %+v", verdict.Findings)
	}
	if verdict.Warnings == 0 {
		t.Fatal("a measured regression should be reported as an advisory finding")
	}
}

func TestConformanceIgnoresRegressionForModelOutsideTheTopology(t *testing.T) {
	contract, _ := Load("")
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	measurements := &MeasurementEvidence{
		GeneratedAt: now.Add(-time.Hour),
		Models: map[string]ModelMeasurement{
			"ollama/chat-only": {Model: "ollama/chat-only", Turns: 100, Judged: true, Pass: false, EmptyCompletionRate: 0.3},
		},
	}
	verdict := contract.Conformance(Topology{Config: map[string]any{}, Measurements: measurements, Now: now})
	if hasCode(verdict.Findings, "measured_regression") {
		t.Fatalf("a chat-only model outside the topology must not be reported: %+v", verdict.Findings)
	}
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

func TestConformanceRefusesMeasuredRegressionInEnforceMode(t *testing.T) {
	contract, _ := Load("")
	contract.Admission.MeasurementMode = MeasurementModeEnforce
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	config := map[string]any{"model": "ollama/m"}
	evidence := &Evidence{Models: map[string]ModelEvidence{
		"m": passingRecordWithDigest(contract, now, "sha256:m"),
	}}
	measurements := &MeasurementEvidence{
		GeneratedAt: now.Add(-time.Hour),
		Models: map[string]ModelMeasurement{
			"ollama/m": {Model: "ollama/m", Turns: 100, Judged: true, Pass: false, EmptyCompletionRate: 0.3},
		},
	}
	verdict := contract.Conformance(Topology{
		Config: config, Evidence: evidence, Measurements: measurements,
		Digests: map[string]string{"m": "sha256:m"}, Now: now,
	})
	if verdict.Pass {
		t.Fatalf("enforce mode must refuse a measured regression: %+v", verdict.Findings)
	}
	if !hasCode(verdict.Findings, "unmeasured_agent_model") {
		t.Fatalf("findings = %+v", verdict.Findings)
	}
	for _, finding := range verdict.Findings {
		if finding.Code == "unmeasured_agent_model" && !strings.Contains(finding.Message, "harness measure") {
			t.Fatalf("measurement refusal should point at measurement, got %q", finding.Message)
		}
	}
}

func TestConformanceRejectsLocalModelUnderUnmeasuredAgent(t *testing.T) {
	contract, _ := Load("")
	config := map[string]any{
		"default_agent": "build",
		"provider": map[string]any{
			"ollama": map[string]any{"models": map[string]any{"gemma:12b": map[string]any{}}},
		},
	}
	verdict := contract.Conformance(Topology{Config: config, Now: time.Now()})
	if verdict.Pass || !hasCode(verdict.Findings, "local_model_exposed_to_unsafe_agent") {
		t.Fatalf("a local model under the full build agent must fail: %+v", verdict.Findings)
	}
}

func TestConformanceTreatsSlashNamedOllamaModelAsLocal(t *testing.T) {
	contract, _ := Load("")
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	model := "model-forge/foo:1b"
	config := map[string]any{
		"provider": map[string]any{
			"ollama": map[string]any{
				"models": map[string]any{model: map[string]any{}},
			},
		},
	}
	evidence := &Evidence{Models: map[string]ModelEvidence{
		model: passingRecordWithDigest(contract, now, "sha256:foo"),
	}}
	verdict := contract.Conformance(Topology{
		Config: withDeclaredLocalAgent(t, contract, config), Evidence: evidence,
		Digests: map[string]string{model: "sha256:foo"}, Now: now,
	})
	if !verdict.Pass || findingFor(verdict.Findings, model) {
		t.Fatalf("a slash-named Ollama model must be admitted, not treated as hosted: %+v", verdict.Findings)
	}
}

func TestConformanceReportsUnboundSlashNamedOllamaModel(t *testing.T) {
	contract, _ := Load("")
	model := "model-forge/foo:1b"
	config := map[string]any{
		"provider": map[string]any{
			"ollama": map[string]any{
				"models": map[string]any{model: map[string]any{}},
			},
		},
	}
	verdict := contract.Conformance(Topology{Config: config, Now: time.Now()})
	if verdict.Pass || !hasCode(verdict.Findings, "unbound_runtime_digest") {
		t.Fatalf("an unbound local slash name must fail as unbound: %+v", verdict.Findings)
	}
}

func TestLocalProfileRejectsStepLimits(t *testing.T) {
	contract, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	profile, ok := contract.AgentProfile("local-compact")
	if !ok || profile.Steps != 0 {
		t.Fatal("local profile must have no step limit")
	}
	entry := map[string]any{"prompt": profile.Prompt, "tools": boolMapToAny(profile.Tools)}
	if !contract.matchesProfile(entry) {
		t.Fatal("unlimited profile should match")
	}
	for _, key := range []string{"steps", "maxSteps"} {
		entry[key] = float64(24)
		if contract.matchesProfile(entry) {
			t.Fatalf("profile accepted %s limit", key)
		}
		delete(entry, key)
	}
}
