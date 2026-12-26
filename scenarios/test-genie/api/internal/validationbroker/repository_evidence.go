package validationbroker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/proto"
)

// RepositoryValidationEvidence is Test Genie's owner-produced, immutable
// projection for a terminal repository validation. IntentDigest pins the
// complete admitted suite request; ReceiptDigest pins the terminal result.
// Both are computed from deterministic protobuf encodings owned by Test Genie.
type RepositoryValidationEvidence struct {
	ReceiptID                   string
	TargetKind                  commonv1.ValidationTargetKind
	TargetID                    string
	SourceIdentity              string
	IntentDigest                string
	ReceiptDigest               string
	EvidenceDigest              string
	AdmittedSourceTree          string
	ObservedSourceTree          string
	SuiteID                     string
	SuiteDigest                 string
	Outcome                     validationv1.RepositoryTestOutcome
	WorkspaceSandboxOperationID string
	ResultDigest                string
	CleanupDigest               string
	SourceIntactBefore          bool
	SourceIntactAfter           bool
	CleanupComplete             bool
	ReceiptState                validationv1.ReceiptState
	Children                    []RepositoryValidationChild
}

type RepositoryValidationChild struct {
	Owner       string
	OperationID string
	State       validationv1.ChildOperationState
}

// ReadRepositoryValidationEvidence reads the owner-stored intent and receipt
// and returns digest-pinned evidence for downstream corpus and pair-outcome
// admission. It never reconstructs a test verdict from logs or caller data.
func ReadRepositoryValidationEvidence(ctx context.Context, owner ReceiptRepository, receiptID string) (RepositoryValidationEvidence, error) {
	if owner == nil {
		return RepositoryValidationEvidence{}, errors.New("Test Genie receipt owner is unavailable")
	}
	if receiptID == "" {
		return RepositoryValidationEvidence{}, errors.New("receipt ID is required")
	}
	receipt, err := owner.Get(ctx, receiptID)
	if err != nil {
		return RepositoryValidationEvidence{}, fmt.Errorf("read Test Genie receipt: %w", err)
	}
	intent, err := owner.GetIntent(ctx, receiptID)
	if err != nil {
		return RepositoryValidationEvidence{}, fmt.Errorf("read Test Genie intent: %w", err)
	}
	if receipt == nil || intent == nil || receipt.GetReceiptId() != receiptID || receipt.GetIntentId() != intent.GetIntentId() {
		return RepositoryValidationEvidence{}, errors.New("Test Genie receipt and intent identity do not match")
	}
	if receipt.GetState() != validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED && receipt.GetState() != validationv1.ReceiptState_RECEIPT_STATE_FAILED {
		return RepositoryValidationEvidence{}, fmt.Errorf("Test Genie receipt is not terminal: %s", receipt.GetState())
	}
	if receipt.GetTerminalAt() == nil {
		return RepositoryValidationEvidence{}, errors.New("terminal Test Genie receipt has no terminal timestamp")
	}
	if len(intent.GetTargets()) != 1 || intent.GetTargets()[0] == nil || intent.GetTargets()[0].GetKind() == commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_UNSPECIFIED || intent.GetTargets()[0].GetId() == "" {
		return RepositoryValidationEvidence{}, errors.New("repository evidence requires exactly one identified validation target")
	}
	var repositoryResult *validationv1.RepositoryTestExecutionResult
	if execution := intent.GetRepositoryTestExecution(); execution != nil {
		if execution.GetCaseId() != intent.GetTargets()[0].GetId() || execution.GetBaseTreeDigest() == "" || execution.GetSuiteId() != repositoryTestSuiteID || execution.GetSuiteDigest() != repositoryTestSuiteDigest {
			return RepositoryValidationEvidence{}, errors.New("repository evidence suite identity differs from its admitted intent")
		}
		result := receipt.GetRepositoryTestResult()
		if result == nil || result.GetCaseId() != execution.GetCaseId() || result.GetBaseTreeDigest() != execution.GetBaseTreeDigest() || result.GetSuiteId() != execution.GetSuiteId() || result.GetSuiteDigest() != execution.GetSuiteDigest() || result.GetOperationId() == "" || !result.GetCleanupComplete() || !result.GetSourceIntactBefore() || !result.GetSourceIntactAfter() || !lowerSHA256Hex(result.GetResultDigest()) || !lowerSHA256Hex(result.GetCleanupDigest()) {
			return RepositoryValidationEvidence{}, errors.New("Test Genie receipt lacks complete source-stable repository suite evidence")
		}
		if receipt.GetState() == validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED && result.GetOutcome() != validationv1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_PASSED || receipt.GetState() == validationv1.ReceiptState_RECEIPT_STATE_FAILED && result.GetOutcome() != validationv1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_FAILED {
			return RepositoryValidationEvidence{}, errors.New("Test Genie receipt terminal disposition differs from the typed objective test outcome")
		}
		repositoryResult = result
	} else if len(intent.GetPhases()) == 0 {
		return RepositoryValidationEvidence{}, errors.New("repository evidence requires an explicit pinned suite phase set")
	}
	identity := receipt.GetAdmittedIdentity()
	if identity == nil || identity.GetIdentity() == "" || intent.GetExpectedIdentity() == nil || intent.GetExpectedIdentity().GetIdentity() != identity.GetIdentity() {
		return RepositoryValidationEvidence{}, errors.New("Test Genie receipt does not pin the requested source identity")
	}
	if receipt.GetState() == validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED && receipt.GetObservedIdentity().GetIdentity() != identity.GetIdentity() {
		return RepositoryValidationEvidence{}, errors.New("successful Test Genie receipt observed a different source identity")
	}
	children := make([]RepositoryValidationChild, 0, len(receipt.GetChildren()))
	expectedChildOwner := "test-genie"
	if intent.GetRepositoryTestExecution() != nil {
		expectedChildOwner = "workspace-sandbox"
	}
	for _, child := range receipt.GetChildren() {
		if child.GetKind() != validationv1.ChildOperationKind_CHILD_OPERATION_KIND_TEST_RUN || child.GetOwner() != expectedChildOwner {
			continue
		}
		if child.GetOperationId() == "" {
			return RepositoryValidationEvidence{}, errors.New("Test Genie child operation ID is missing")
		}
		children = append(children, RepositoryValidationChild{Owner: child.GetOwner(), OperationID: child.GetOperationId(), State: child.GetState()})
	}
	if len(children) != 1 {
		return RepositoryValidationEvidence{}, errors.New("repository evidence requires exactly one Test Genie suite run")
	}
	wantChildState := validationv1.ChildOperationState_CHILD_OPERATION_STATE_SUCCEEDED
	if receipt.GetState() == validationv1.ReceiptState_RECEIPT_STATE_FAILED {
		wantChildState = validationv1.ChildOperationState_CHILD_OPERATION_STATE_FAILED
	}
	if children[0].State != wantChildState {
		return RepositoryValidationEvidence{}, errors.New("Test Genie terminal receipt and suite run state disagree")
	}
	if execution := intent.GetRepositoryTestExecution(); execution != nil && children[0].OperationID != receipt.GetRepositoryTestResult().GetOperationId() {
		return RepositoryValidationEvidence{}, errors.New("Test Genie suite child differs from the persisted Sandbox owner result")
	}
	intentBytes, err := proto.MarshalOptions{Deterministic: true}.Marshal(intent)
	if err != nil {
		return RepositoryValidationEvidence{}, fmt.Errorf("encode Test Genie intent: %w", err)
	}
	receiptBytes, err := proto.MarshalOptions{Deterministic: true}.Marshal(receipt)
	if err != nil {
		return RepositoryValidationEvidence{}, fmt.Errorf("encode Test Genie receipt: %w", err)
	}
	intentDigest := digestBytes(intentBytes)
	receiptDigest := digestBytes(receiptBytes)
	evidence := RepositoryValidationEvidence{
		ReceiptID: receiptID, TargetKind: intent.GetTargets()[0].GetKind(), TargetID: intent.GetTargets()[0].GetId(),
		SourceIdentity: identity.GetIdentity(), IntentDigest: intentDigest, ReceiptDigest: receiptDigest,
		EvidenceDigest: digestBytes([]byte(receiptID + "\x00" + intentDigest + "\x00" + receiptDigest + "\x00" + identity.GetIdentity())),
		Children:       children, AdmittedSourceTree: identity.GetIdentity(), ReceiptState: receipt.GetState(),
	}
	if repositoryResult != nil {
		execution := intent.GetRepositoryTestExecution()
		evidence.AdmittedSourceTree = execution.GetBaseTreeDigest()
		evidence.ObservedSourceTree = strings.TrimPrefix(receipt.GetObservedIdentity().GetIdentity(), "sha256:")
		evidence.SuiteID, evidence.SuiteDigest = execution.GetSuiteId(), execution.GetSuiteDigest()
		evidence.Outcome = repositoryResult.GetOutcome()
		evidence.WorkspaceSandboxOperationID = repositoryResult.GetOperationId()
		evidence.ResultDigest, evidence.CleanupDigest = repositoryResult.GetResultDigest(), repositoryResult.GetCleanupDigest()
		evidence.SourceIntactBefore, evidence.SourceIntactAfter = repositoryResult.GetSourceIntactBefore(), repositoryResult.GetSourceIntactAfter()
		evidence.CleanupComplete = repositoryResult.GetCleanupComplete()
	}
	return evidence, nil
}

// GetRepositoryTestEvidence is the narrow durable owner read for objective
// repository-suite receipts. It returns no source bodies or test output.
func GetRepositoryTestEvidence(ctx context.Context, owner ReceiptRepository, receiptID string) (RepositoryValidationEvidence, error) {
	evidence, err := ReadRepositoryValidationEvidence(ctx, owner, receiptID)
	if err != nil {
		return RepositoryValidationEvidence{}, err
	}
	if evidence.SuiteID == "" || evidence.SuiteDigest == "" || evidence.WorkspaceSandboxOperationID == "" || evidence.ResultDigest == "" || evidence.CleanupDigest == "" {
		return RepositoryValidationEvidence{}, errors.New("receipt is not a complete objective repository test")
	}
	return evidence, nil
}

func digestBytes(value []byte) string {
	sum := sha256.Sum256(value)
	return "sha256:" + hex.EncodeToString(sum[:])
}
