package validationbroker

import (
	"context"
	"fmt"
	"strings"
	"time"

	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/proto"
)

type repositoryTestIdentityOwner interface {
	IdentityResolver
	WorkspaceSandboxSealOwner
}

func (p *RunProducer) executeRepositoryTest(ctx context.Context, current *validationv1.ValidationReceipt, intent *validationv1.ValidationIntent, transition TransitionFunc) error {
	execution := intent.GetRepositoryTestExecution()
	if p == nil || p.repositoryTest == nil || p.identity == nil || current == nil || execution == nil {
		return fmt.Errorf("Test Genie objective repository test producer is unavailable")
	}
	resolver, ok := p.identity.(repositoryTestIdentityOwner)
	if !ok {
		return p.terminalizeFailure(ctx, current.GetReceiptId(), transition, validationv1.ValidationReasonCode_VALIDATION_REASON_CODE_PROVIDER_UNAVAILABLE, "objective repository suite requires Workspace Sandbox seal ownership")
	}
	seal := &validationv1.WorkspaceSandboxSealReference{CaseId: execution.GetCaseId(), Role: validationv1.WorkspaceSandboxSealRole_WORKSPACE_SANDBOX_SEAL_ROLE_SOURCE, SealDigest: execution.GetBaseTreeDigest()}
	receiptID := current.GetReceiptId()
	childID := "repository-test:" + execution.GetCaseId()
	child := childByID(current, childID)
	admitted := current.GetAdmittedIdentity()
	if child == nil {
		if err := resolver.VerifyReplaySeal(ctx, seal); err != nil {
			return p.terminalizeResolutionFailure(ctx, receiptID, transition, err)
		}
		observed, err := resolver.Resolve(ctx, intent)
		if err != nil {
			return p.terminalizeResolutionFailure(ctx, receiptID, transition, err)
		}
		if observed.GetIdentity() != "sha256:"+strings.ToLower(execution.GetBaseTreeDigest()) || (admitted != nil && !proto.Equal(admitted, observed)) {
			return p.terminalizeIdentityChange(ctx, receiptID, observed, transition, "objective repository source seal identity changed")
		}
		admitted = observed
	}
	if admitted == nil {
		return p.terminalizeFailure(ctx, receiptID, transition, validationv1.ValidationReasonCode_VALIDATION_REASON_CODE_IDENTITY_CHANGED, "admitted objective repository identity is unavailable")
	}
	if state := current.GetState(); state == validationv1.ReceiptState_RECEIPT_STATE_ADMITTED || state == validationv1.ReceiptState_RECEIPT_STATE_RETRY_PENDING {
		var err error
		current, err = transition(ctx, receiptID, validationv1.ReceiptState_RECEIPT_STATE_QUEUED, nil)
		if err != nil {
			return err
		}
	}
	if child == nil {
		updated, err := transition(ctx, receiptID, validationv1.ReceiptState_RECEIPT_STATE_RUNNING, func(receipt *validationv1.ValidationReceipt) error {
			receipt.AdmittedIdentity = cloneIdentity(admitted)
			receipt.Children = append(receipt.Children, &validationv1.ChildOperation{ChildId: childID, Kind: validationv1.ChildOperationKind_CHILD_OPERATION_KIND_TEST_RUN, State: validationv1.ChildOperationState_CHILD_OPERATION_STATE_PENDING, Owner: "workspace-sandbox"})
			return nil
		})
		if err != nil {
			return err
		}
		current = updated
		child = childByID(current, childID)
	}
	var result RepositoryTestResult
	if child.GetOperationId() == "" {
		request := RepositoryTestRequest{IdempotencyKey: "test-genie-repository-test-" + receiptID, CaseID: execution.GetCaseId(), SealDigest: execution.GetBaseTreeDigest(), BaseTreeDigest: execution.GetBaseTreeDigest(), SuiteID: execution.GetSuiteId(), SuiteDigest: execution.GetSuiteDigest(), Timeout: time.Duration(execution.GetTimeoutSeconds()) * time.Second}
		started, err := p.repositoryTest.Start(ctx, request)
		if err != nil {
			return errEvidencePending
		}
		if err := validateRepositoryTestResult(started, execution, ""); err != nil {
			return p.terminalizeFailure(ctx, receiptID, transition, validationv1.ValidationReasonCode_VALIDATION_REASON_CODE_PROVIDER_UNAVAILABLE, err.Error())
		}
		current, err = transition(ctx, receiptID, validationv1.ReceiptState_RECEIPT_STATE_RUNNING, func(receipt *validationv1.ValidationReceipt) error {
			child := childByID(receipt, childID)
			if child == nil {
				return fmt.Errorf("objective repository child disappeared")
			}
			child.OperationId = started.OperationID
			child.State = validationv1.ChildOperationState_CHILD_OPERATION_STATE_RUNNING
			return nil
		})
		if err != nil {
			return err
		}
		child = childByID(current, childID)
		result = started
	} else {
		result = RepositoryTestResult{OperationID: child.GetOperationId(), CaseID: execution.GetCaseId(), BaseTreeDigest: execution.GetBaseTreeDigest(), SuiteID: execution.GetSuiteId(), SuiteDigest: execution.GetSuiteDigest(), Outcome: RepositoryTestRunning}
	}
	if result.Outcome == RepositoryTestRunning {
		waitBudget := time.Duration(execution.GetTimeoutSeconds()) * time.Second
		if waitBudget <= 0 {
			waitBudget = 120 * time.Second
		}
		waited, err := p.repositoryTest.Wait(ctx, result, waitBudget)
		if err != nil {
			return errEvidencePending
		}
		result = waited
		if result.Outcome == RepositoryTestRunning {
			return errEvidencePending
		}
	}
	if err := resolver.VerifyReplaySeal(ctx, seal); err != nil {
		result.Outcome = RepositoryTestInfrastructureFailed
		result.SourceIntactAfter = false
		result.Detail = "source seal verification failed after objective test: " + err.Error()
	}
	if err := validateRepositoryTestResult(result, execution, child.GetOperationId()); err != nil {
		result.Outcome = RepositoryTestInfrastructureFailed
		result.Detail = err.Error()
	}
	state := validationv1.ReceiptState_RECEIPT_STATE_FAILED
	reason := validationv1.ValidationReasonCode_VALIDATION_REASON_CODE_PROVIDER_UNAVAILABLE
	outcome := validationv1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_INFRASTRUCTURE_FAILED
	if result.Outcome == RepositoryTestPassed {
		state = validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED
		reason = validationv1.ValidationReasonCode_VALIDATION_REASON_CODE_NONE
		outcome = validationv1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_PASSED
	} else if result.Outcome == RepositoryTestFailed {
		reason = validationv1.ValidationReasonCode_VALIDATION_REASON_CODE_REQUIRED_EVIDENCE_FAILED
		outcome = validationv1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_FAILED
	} else if result.Outcome == RepositoryTestInterrupted {
		outcome = validationv1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_INTERRUPTED
	}
	if result.Detail == "" {
		result.Detail = "objective repository suite completed"
	}
	if len(result.Detail) > 2048 {
		result.Detail = result.Detail[:2048]
	}
	_, err := transition(ctx, receiptID, state, func(receipt *validationv1.ValidationReceipt) error {
		receipt.RepositoryTestResult = &validationv1.RepositoryTestExecutionResult{OperationId: result.OperationID, CaseId: result.CaseID, BaseTreeDigest: result.BaseTreeDigest, SuiteId: result.SuiteID, SuiteDigest: result.SuiteDigest, Outcome: outcome, ResultDigest: result.ResultDigest, SourceIntactBefore: result.SourceIntactBefore, SourceIntactAfter: result.SourceIntactAfter, CleanupComplete: result.CleanupComplete, CleanupDigest: result.CleanupDigest, Detail: result.Detail}
		receipt.ObservedIdentity = cloneIdentity(admitted)
		receipt.ReasonCode = reason
		receipt.Detail = result.Detail
		if child := childByID(receipt, childID); child != nil {
			if state == validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED {
				child.State = validationv1.ChildOperationState_CHILD_OPERATION_STATE_SUCCEEDED
			} else {
				child.State = validationv1.ChildOperationState_CHILD_OPERATION_STATE_FAILED
			}
			child.Detail = result.Detail
		}
		if state == validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED {
			receipt.AchievedStrength = intent.GetRequiredStrength()
			receipt.Retry = &validationv1.RetryDisposition{Kind: validationv1.RetryKind_RETRY_KIND_NOT_NEEDED, MaximumAttempts: intent.GetDeadlinePolicy().GetMaximumAttempts()}
		}
		return nil
	})
	return err
}

func validateRepositoryTestResult(result RepositoryTestResult, execution *validationv1.RepositoryTestExecution, expectedOperationID string) error {
	if result.OperationID == "" || result.CaseID != execution.GetCaseId() || result.BaseTreeDigest != execution.GetBaseTreeDigest() || result.SuiteID != execution.GetSuiteId() || result.SuiteDigest != execution.GetSuiteDigest() {
		return fmt.Errorf("Workspace Sandbox returned a mismatched objective repository suite identity")
	}
	if expectedOperationID != "" && result.OperationID != expectedOperationID {
		return fmt.Errorf("Workspace Sandbox returned a different repository test operation during recovery")
	}
	if result.Outcome == RepositoryTestRunning {
		return nil
	}
	if result.Outcome != RepositoryTestPassed && result.Outcome != RepositoryTestFailed && result.Outcome != RepositoryTestInfrastructureFailed && result.Outcome != RepositoryTestInterrupted {
		return fmt.Errorf("Workspace Sandbox returned an unknown objective repository outcome")
	}
	if !resultDigestValid(result.ResultDigest) || !resultDigestValid(result.CleanupDigest) || !result.CleanupComplete || !result.SourceIntactBefore || !result.SourceIntactAfter {
		return fmt.Errorf("Workspace Sandbox terminal result lacks digest-pinned cleanup or unchanged-source proof")
	}
	return nil
}
