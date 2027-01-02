package validationbroker

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/proto"
)

func candidateEvidenceFixture() (*validationv1.ValidationIntent, *validationv1.CandidateEvidenceReference) {
	digest := strings.Repeat("a", 64)
	candidate := &validationv1.CandidateEvidenceReference{
		CandidateId: "code-facts:invariant-candidate:demo:runtime_guard:api/server.go",
		Scenario:    "demo", RelativePath: "api/server.go", SourceLine: 12, SourceFileSha256: digest,
	}
	intent := validIntent("candidate-owner", "candidate-run")
	intent.Targets = []*commonv1.ValidationTarget{{Kind: commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_SCENARIO, Id: "demo", Root: "scenarios/demo"}}
	intent.ContentInputs = []*validationv1.ContentInputRoot{{Name: "candidate", Root: "scenarios/demo", Selections: []*validationv1.InputSelection{{Glob: "**", Required: true}}}}
	intent.ExpectedIdentity = &validationv1.SourceIdentity{SchemaVersion: 1, Identity: "candidate-v1", Roots: []*validationv1.ContentRootIdentity{{
		Name: "candidate", Files: []*validationv1.ContentFileIdentity{{Path: "api/server.go", Digest: "sha256:" + digest, Size: 64}},
	}}}
	intent.CandidateEvidence = candidate
	return intent, candidate
}

func TestCandidateEvidenceReferenceRequiresExactBoundedSourceIdentity(t *testing.T) {
	intent, candidate := candidateEvidenceFixture()
	if _, err := normalizeIntent(intent); err != nil {
		t.Fatalf("exact candidate source reference rejected: %v", err)
	}
	for name, mutate := range map[string]func(*validationv1.ValidationIntent){
		"scenario mismatch": func(value *validationv1.ValidationIntent) { value.CandidateEvidence.Scenario = "other" },
		"path traversal":    func(value *validationv1.ValidationIntent) { value.CandidateEvidence.RelativePath = "../outside.go" },
		"candidate ID path mismatch": func(value *validationv1.ValidationIntent) {
			value.CandidateEvidence.CandidateId = strings.TrimSuffix(value.CandidateEvidence.CandidateId, "api/server.go") + "api/other.go"
		},
		"candidate kind malformed": func(value *validationv1.ValidationIntent) {
			value.CandidateEvidence.CandidateId = strings.Replace(value.CandidateEvidence.CandidateId, "runtime_guard", "runtime-guard", 1)
		},
		"digest mismatch": func(value *validationv1.ValidationIntent) {
			value.CandidateEvidence.SourceFileSha256 = strings.Repeat("b", 64)
		},
		"missing identity root": func(value *validationv1.ValidationIntent) { value.ExpectedIdentity.Roots = nil },
	} {
		t.Run(name, func(t *testing.T) {
			copy := proto.Clone(intent).(*validationv1.ValidationIntent)
			mutate(copy)
			if _, err := normalizeIntent(copy); err == nil {
				t.Fatal("mismatched candidate evidence was admitted")
			}
		})
	}
	if err := validateCandidateEvidenceReference(candidate, "other"); err == nil {
		t.Fatal("candidate reference escaped its target scenario")
	}
}

func TestCandidateReceiptMatchIsUnknownWithoutExactSuccessfulJoin(t *testing.T) {
	intent, candidate := candidateEvidenceFixture()
	receipt := &validationv1.ValidationReceipt{
		CandidateEvidence: candidate,
		State:             validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED,
		AdmittedIdentity:  intent.GetExpectedIdentity(), ObservedIdentity: intent.GetExpectedIdentity(),
	}
	status, _ := candidateReceiptMatch(receipt, intent, candidate)
	if status != validationv1.CandidateReceiptMatchStatus_CANDIDATE_RECEIPT_MATCH_STATUS_EXACT_MATCH {
		t.Fatalf("exact receipt candidate status = %v", status)
	}
	wrong := proto.Clone(candidate).(*validationv1.CandidateEvidenceReference)
	wrong.CandidateId += ":other"
	for _, tc := range []struct {
		name      string
		receipt   *validationv1.ValidationReceipt
		intent    *validationv1.ValidationIntent
		candidate *validationv1.CandidateEvidenceReference
	}{
		{name: "candidate mismatch", receipt: receipt, intent: intent, candidate: wrong},
		{name: "legacy receipt", receipt: &validationv1.ValidationReceipt{State: validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED, AdmittedIdentity: intent.GetExpectedIdentity(), ObservedIdentity: intent.GetExpectedIdentity()}, intent: intent, candidate: candidate},
		{name: "nonterminal receipt", receipt: &validationv1.ValidationReceipt{CandidateEvidence: candidate, State: validationv1.ReceiptState_RECEIPT_STATE_RUNNING, AdmittedIdentity: intent.GetExpectedIdentity(), ObservedIdentity: intent.GetExpectedIdentity()}, intent: intent, candidate: candidate},
		{name: "changed observed identity", receipt: &validationv1.ValidationReceipt{CandidateEvidence: candidate, State: validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED, AdmittedIdentity: intent.GetExpectedIdentity(), ObservedIdentity: &validationv1.SourceIdentity{Identity: "different"}}, intent: intent, candidate: candidate},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, reason := candidateReceiptMatch(tc.receipt, tc.intent, tc.candidate)
			if status != validationv1.CandidateReceiptMatchStatus_CANDIDATE_RECEIPT_MATCH_STATUS_UNKNOWN || reason == "" {
				t.Fatalf("candidate mismatch status=%v reason=%q", status, reason)
			}
		})
	}
}

func TestGetCandidateReceiptMatchReadsDurableReceiptAndIntent(t *testing.T) {
	intent, candidate := candidateEvidenceFixture()
	repo := NewRepository(testsqllite(t))
	ctx := context.Background()
	admission, err := repo.Admit(ctx, intent)
	if err != nil {
		t.Fatalf("admit candidate validation: %v", err)
	}
	for _, state := range []validationv1.ReceiptState{
		validationv1.ReceiptState_RECEIPT_STATE_QUEUED,
		validationv1.ReceiptState_RECEIPT_STATE_RUNNING,
		validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED,
	} {
		admission.Receipt, err = repo.Transition(ctx, admission.Receipt.GetReceiptId(), state, func(receipt *validationv1.ValidationReceipt) error {
			if state == validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED {
				receipt.ObservedIdentity = intent.GetExpectedIdentity()
			}
			return nil
		})
		if err != nil {
			t.Fatalf("transition to %s: %v", state, err)
		}
	}
	storedIntent, err := repo.GetIntent(ctx, admission.Receipt.GetReceiptId())
	if err != nil || !sameCandidateEvidence(storedIntent.GetCandidateEvidence(), candidate) || !sameCandidateEvidence(admission.Receipt.GetCandidateEvidence(), candidate) {
		t.Fatalf("candidate link did not persist with intent and receipt: intent=%+v receipt=%+v err=%v", storedIntent, admission.Receipt, err)
	}
	service := NewService(repo, nil)
	response, err := service.GetCandidateReceiptMatch(ctx, connect.NewRequest(&validationv1.GetCandidateReceiptMatchRequest{ReceiptId: admission.Receipt.GetReceiptId(), Candidate: candidate}))
	if err != nil || response.Msg.GetStatus() != validationv1.CandidateReceiptMatchStatus_CANDIDATE_RECEIPT_MATCH_STATUS_EXACT_MATCH {
		t.Fatalf("candidate verification response=%+v err=%v", response, err)
	}
	missing, err := service.GetCandidateReceiptMatch(ctx, connect.NewRequest(&validationv1.GetCandidateReceiptMatchRequest{ReceiptId: "missing", Candidate: candidate}))
	if err != nil || missing.Msg.GetStatus() != validationv1.CandidateReceiptMatchStatus_CANDIDATE_RECEIPT_MATCH_STATUS_UNKNOWN {
		t.Fatalf("missing receipt must stay UNKNOWN: response=%+v err=%v", missing, err)
	}
}
