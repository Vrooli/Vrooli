package harnesscontract

import (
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
