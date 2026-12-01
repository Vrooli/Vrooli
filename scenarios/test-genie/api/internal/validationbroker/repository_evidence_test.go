package validationbroker

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type repositoryEvidenceFixture struct {
	ReceiptRepository
	receipt *validationv1.ValidationReceipt
	intent  *validationv1.ValidationIntent
}

func (f repositoryEvidenceFixture) Get(context.Context, string) (*validationv1.ValidationReceipt, error) {
	return proto.Clone(f.receipt).(*validationv1.ValidationReceipt), nil
}

func (f repositoryEvidenceFixture) GetIntent(context.Context, string) (*validationv1.ValidationIntent, error) {
	return proto.Clone(f.intent).(*validationv1.ValidationIntent), nil
}

func TestReadRepositoryValidationEvidencePinsFixtureIdentitySuiteAndRun(t *testing.T) {
	fixtureRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(fixtureRoot, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fixtureRoot, "src", "answer.txt"), []byte("fixture only\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	content := sha256.Sum256([]byte("fixture only\n"))
	identity := "sha256:" + fmt.Sprintf("%x", content)
	intent := &validationv1.ValidationIntent{
		IntentId:         "intent-fixture-1",
		Targets:          []*commonv1.ValidationTarget{{Kind: commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_PROJECT, Id: "fixture-project", Root: "."}},
		Phases:           []string{"repository_tests"},
		ExpectedIdentity: &validationv1.SourceIdentity{SchemaVersion: 1, Identity: identity},
	}
	receipt := &validationv1.ValidationReceipt{
		ReceiptId: "receipt-fixture-1", IntentId: intent.GetIntentId(),
		State:            validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED,
		TerminalAt:       timestamppb.Now(),
		AdmittedIdentity: proto.Clone(intent.GetExpectedIdentity()).(*validationv1.SourceIdentity),
		ObservedIdentity: proto.Clone(intent.GetExpectedIdentity()).(*validationv1.SourceIdentity),
		Children: []*validationv1.ChildOperation{{
			Kind:  validationv1.ChildOperationKind_CHILD_OPERATION_KIND_TEST_RUN,
			Owner: "test-genie", OperationId: "run-fixture-1",
			State: validationv1.ChildOperationState_CHILD_OPERATION_STATE_SUCCEEDED,
		}},
	}
	owner := repositoryEvidenceFixture{receipt: receipt, intent: intent}
	got, err := ReadRepositoryValidationEvidence(context.Background(), owner, receipt.GetReceiptId())
	if err != nil {
		t.Fatalf("ReadRepositoryValidationEvidence: %v", err)
	}
	if got.ReceiptID != receipt.GetReceiptId() || got.TargetKind != intent.GetTargets()[0].GetKind() || got.TargetID != "fixture-project" || got.SourceIdentity != identity {
		t.Fatalf("evidence identity = %#v", got)
	}
	if got.IntentDigest == "" || got.ReceiptDigest == "" || got.EvidenceDigest == "" || got.Children[0].OperationID != "run-fixture-1" {
		t.Fatalf("evidence lacks pinned suite, receipt, or child: %#v", got)
	}
	changed := proto.Clone(intent).(*validationv1.ValidationIntent)
	changed.Phases = []string{"other_suite"}
	other, err := ReadRepositoryValidationEvidence(context.Background(), repositoryEvidenceFixture{receipt: receipt, intent: changed}, receipt.GetReceiptId())
	if err != nil {
		t.Fatalf("read changed suite fixture: %v", err)
	}
	if got.IntentDigest == other.IntentDigest {
		t.Fatal("suite change did not change the pinned intent digest")
	}
}

func TestReadRepositoryValidationEvidenceRejectsUnknownAndUnpinnedRuns(t *testing.T) {
	identity := &validationv1.SourceIdentity{SchemaVersion: 1, Identity: "sha256:fixture"}
	intent := &validationv1.ValidationIntent{IntentId: "intent", Targets: []*commonv1.ValidationTarget{{Kind: commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_PROJECT, Id: "fixture"}}, Phases: []string{"repository_tests"}, ExpectedIdentity: proto.Clone(identity).(*validationv1.SourceIdentity)}
	receipt := &validationv1.ValidationReceipt{ReceiptId: "receipt", IntentId: "intent", State: validationv1.ReceiptState_RECEIPT_STATE_RUNNING, AdmittedIdentity: proto.Clone(identity).(*validationv1.SourceIdentity), TerminalAt: timestamppb.Now()}
	owner := repositoryEvidenceFixture{receipt: receipt, intent: intent}
	if _, err := ReadRepositoryValidationEvidence(context.Background(), owner, "receipt"); err == nil {
		t.Fatal("accepted a nonterminal receipt")
	}
	receipt.State = validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED
	if _, err := ReadRepositoryValidationEvidence(context.Background(), owner, "receipt"); err == nil {
		t.Fatal("accepted a successful receipt without an owner-managed suite child")
	}
	receipt.Children = []*validationv1.ChildOperation{{Kind: validationv1.ChildOperationKind_CHILD_OPERATION_KIND_TEST_RUN, Owner: "test-genie", OperationId: "run", State: validationv1.ChildOperationState_CHILD_OPERATION_STATE_SUCCEEDED}}
	receipt.ObservedIdentity = &validationv1.SourceIdentity{SchemaVersion: 1, Identity: "sha256:drift"}
	if _, err := ReadRepositoryValidationEvidence(context.Background(), owner, "receipt"); err == nil {
		t.Fatal("accepted a successful receipt with source drift")
	}
}
