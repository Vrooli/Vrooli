package harnesscontract

import (
	"strings"
	"testing"
	"time"
)

func TestAdmitChatRoleNeedsNoToolEvidence(t *testing.T) {
	contract, _ := Load("")
	decision := contract.Admit(Requirement{Role: "chat.default", Model: "qwen3.5:4b", Capabilities: []string{"chat"}}, nil, time.Now())
	if !decision.Admitted || decision.Stage != "declared" {
		t.Fatalf("chat should be admitted without tool evidence: %+v", decision)
	}
}

func TestAdmitToolRoleRequiresEveryProbe(t *testing.T) {
	contract, _ := Load("")
	now := time.Now()
	evidence := &Evidence{SuiteVersion: contract.ProbeSuite.Version, Models: map[string]ModelEvidence{}}
	evidence.Models["weak:1b"] = ModelEvidence{
		Harness:    "opencode",
		ObservedAt: now,
		Probes: map[string]ProbeResult{
			"structured_call": {Pass: true},
		},
	}
	decision := contract.Admit(Requirement{Role: "code.local", Model: "weak:1b", Capabilities: []string{"tools"}}, evidence.EvidenceFor("weak:1b"), now)
	if decision.Admitted {
		t.Fatalf("partial evidence must not admit: %+v", decision)
	}
	if len(decision.Missing) == 0 {
		t.Fatalf("expected missing probes: %+v", decision)
	}
}

func TestAdmitRejectsStaleEvidence(t *testing.T) {
	contract, _ := Load("")
	now := time.Now()
	record := passingRecord(contract, now.Add(-40*24*time.Hour))
	decision := contract.Admit(Requirement{Role: "code.local", Model: "gemma:12b", Capabilities: []string{"tools"}}, &record, now)
	if decision.Admitted {
		t.Fatalf("stale evidence must not admit: %+v", decision)
	}
}

func TestAdmitRejectsDigestMismatch(t *testing.T) {
	contract, _ := Load("")
	now := time.Now()
	record := passingRecord(contract, now)
	record.Digest = "sha256:old"
	decision := contract.Admit(Requirement{Role: "code.local", Model: "gemma:12b", Capabilities: []string{"tools"}, Digest: "sha256:new"}, &record, now)
	if decision.Admitted {
		t.Fatalf("digest mismatch must not admit: %+v", decision)
	}
}

func TestAdmitAcceptsMeasuredIdentity(t *testing.T) {
	contract, _ := Load("")
	now := time.Now()
	record := passingRecord(contract, now)
	record.Digest = "sha256:new"
	decision := contract.Admit(Requirement{Role: "code.local", Model: "gemma:12b", Capabilities: []string{"tools"}, Digest: "sha256:new"}, &record, now)
	if !decision.Admitted || decision.Stage != "measured" {
		t.Fatalf("measured evidence should admit: %+v", decision)
	}
}

func passingRecord(contract *Contract, observed time.Time) ModelEvidence {
	return passingRecordWithDigest(contract, observed, "")
}

func passingRecordWithDigest(contract *Contract, observed time.Time, digest string) ModelEvidence {
	probes := map[string]ProbeResult{}
	for _, id := range contract.RequiredProbes() {
		probes[id] = ProbeResult{Pass: true, Detail: "fixture"}
	}
	return ModelEvidence{
		Harness: contract.Harness.ID, SuiteVersion: contract.ProbeSuite.Version,
		ObservedAt: observed, Digest: digest, Probes: probes,
	}
}

func TestAdmitMeasuredJoinsProductionBehaviorToTheProbeGate(t *testing.T) {
	contract, _ := Load("")
	now := time.Now()
	record := passingRecord(contract, now)
	measurement := &ModelMeasurement{Model: "gemma:12b", Turns: 100, Judged: true, Pass: false, EmptyCompletionRate: 0.3}
	requirement := Requirement{Role: "code.local", Model: "gemma:12b", Capabilities: []string{"tools"}}

	contract.Admission.MeasurementMode = MeasurementModeWarn
	warned := contract.AdmitMeasured(requirement, &record, measurement, now)
	if !warned.Admitted || warned.Warning == "" {
		t.Fatalf("warn mode should admit with a warning: %+v", warned)
	}

	contract.Admission.MeasurementMode = MeasurementModeEnforce
	refused := contract.AdmitMeasured(requirement, &record, measurement, now)
	if refused.Admitted || !strings.Contains(refused.Reason, "measured regression") {
		t.Fatalf("enforce mode should refuse: %+v", refused)
	}

	contract.Admission.MeasurementMode = MeasurementModeOff
	ignored := contract.AdmitMeasured(requirement, &record, measurement, now)
	if !ignored.Admitted || ignored.Warning != "" {
		t.Fatalf("off mode should ignore measurement: %+v", ignored)
	}
}

func TestAdmitMeasuredStillRequiresProbeEvidence(t *testing.T) {
	contract, _ := Load("")
	now := time.Now()
	measurement := &ModelMeasurement{Model: "gemma:12b", Turns: 100, Judged: true, Pass: true}
	decision := contract.AdmitMeasured(Requirement{Role: "code.local", Model: "gemma:12b", Capabilities: []string{"tools"}}, nil, measurement, now)
	if decision.Admitted {
		t.Fatalf("good measurement must not replace probe evidence: %+v", decision)
	}
}
