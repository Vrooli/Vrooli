package deployments

import (
	"context"
	"errors"
	"strings"
	"testing"

	"deployment-manager/releases"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
)

func TestUnverifiedCloudJourney(t *testing.T) {
	for _, tc := range []struct {
		state  validationv1.ReceiptState
		reason validationv1.ValidationReasonCode
	}{
		{validationv1.ReceiptState_RECEIPT_STATE_FAILED, validationv1.ValidationReasonCode_VALIDATION_REASON_CODE_DEADLINE_EXCEEDED},
		{validationv1.ReceiptState_RECEIPT_STATE_CANCELLED, validationv1.ValidationReasonCode_VALIDATION_REASON_CODE_ABORTED},
		{validationv1.ReceiptState_RECEIPT_STATE_DEGRADED, validationv1.ValidationReasonCode_VALIDATION_REASON_CODE_UNRESOLVED_INPUT},
		{validationv1.ReceiptState_RECEIPT_STATE_SUPERSEDED, validationv1.ValidationReasonCode_VALIDATION_REASON_CODE_SUPERSEDED},
	} {
		for _, review := range []string{"current", "refreshed"} {
			t.Run(tc.reason.String()+"/"+review, func(t *testing.T) {
				j := interruptedBeforeRead(t, true)
				if review == "current" {
					j.current.EvidenceSetDigest = j.original
				}
				terminal := j.receipt(tc.state)
				terminal.ReasonCode = tc.reason
				terminal.ProducedEvidenceSet, terminal.ObservedIdentity = nil, nil
				j.journey.getReceipt = terminal
				op := j.call(j.ResumeCloudVerification, 200)
				j.assertInconclusive(op, tc.reason)
				j.closeUnverified(op)
				j.checkCalls(false, 1)
			})
		}
	}
}

func (j *interruptedJourney) assertInconclusive(op releases.Operation, reason validationv1.ValidationReasonCode) {
	j.Helper()
	if op.Status != releases.OperationAmbiguous || op.CloudStep.TargetVerificationState != releases.JourneyInconclusive || op.CloudRecoveryHandoff != nil {
		j.Fatal("missing decision or invented recovery")
	}
	saved := savedTargetReceipt(j.T, op.CloudStep.TargetVerificationReceipt)
	if saved.GetReasonCode() != reason || saved.GetReceiptId() != j.journey.createReceipt.GetReceiptId() || saved.GetProducedEvidenceSet() != nil {
		j.Fatal("lost the exact terminal outcome")
	}
	j.call(j.ResumeCloudVerification, 409)
}

func (j *interruptedJourney) closeUnverified(before releases.Operation) {
	j.Helper()
	j.call(j.ResumeCloudOperation, 409)
	j.call(j.ReconcileCloudRecoveryOperation, 409)
	j.call(j.CloseUnapprovedCloudRelease, 401)
	j.WithAuthorization(func(context.Context) error { return nil })
	closed := j.call(j.CloseUnapprovedCloudRelease, 200)
	j.checkUnverifiedClosure(before, closed)
	j.call(j.CloseUnapprovedCloudRelease, 409)
	j.call(j.ResumeCloudVerification, 409)
	j.call(j.ResumeCloudOperation, 409)
	j.call(j.ReconcileCloudRecoveryOperation, 409)
	j.checkEffects()
	request := j.req
	if request.CloudAcquireCompute {
		revision := releases.CloudDestinationRevision("profile-1", "web-console", "staging", "east", request.CloudTargetID, "staging.vrooli.com")
		destination, err := j.repo.RegisterDestinationRevision(j.Context(), revision)
		if err != nil {
			j.Fatal(err)
		}
		request.DestinationRevisionID = destination.ID
	}
	assertClosedCloudPredecessor(j.T, j.repo, request)
}

func TestUnverifiedCloudJourneyFirstStagingOrder(t *testing.T) {
	j := interruptCloudRelease(t, true, true, nil)
	r := j.receipt(validationv1.ReceiptState_RECEIPT_STATE_CANCELLED)
	r.ProducedEvidenceSet, r.ObservedIdentity = nil, nil
	r.ReasonCode = validationv1.ValidationReasonCode_VALIDATION_REASON_CODE_ABORTED
	j.journey.getReceipt = r
	op := j.call(j.ResumeCloudVerification, 200)
	j.assertInconclusive(op, r.ReasonCode)
	j.closeUnverified(op)
	j.checkCalls(false, 1)
}

func (j *interruptedJourney) checkUnverifiedClosure(before, closed releases.Operation) {
	if closed.Status != releases.OperationFailed || closed.CloudStep.State != "closed_unverified" || closed.CloudStep.RecoveryState != "" || closed.CloudRecoveryHandoff != nil {
		j.Fatal("closure invented a recovery decision")
	}
	after := j.call(j.GetOperation, 200)
	if string(before.CloudStep.TargetVerificationReceipt) != string(after.CloudStep.TargetVerificationReceipt) {
		j.Fatal("closure changed the saved Test Genie outcome")
	}
	j.assertClosureObservation(after.CloudStep, before.CloudStep.TargetVerificationState)
}

func (j *interruptedJourney) assertClosureObservation(step *releases.CloudStep, state string) {
	c := step.PublicationClosure
	if c == nil || c.ObservedBundleSHA256 != j.req.CloudBundleSHA256 || c.ClosedBy != "operator" || c.CurrentEvidenceDigest != j.current.EvidenceSetDigest || step.TargetVerificationState != state {
		j.Fatal("closure did not capture the exact deployment and review")
	}
}

func TestUnverifiedCloudJourneyInitialResult(t *testing.T) {
	for _, reply := range []string{"create", "wait"} {
		t.Run(reply, func(t *testing.T) {

			j := interruptJourney(t, true, func(j *interruptedJourney) {
				admission, err := j.reader.cloudTargetVerificationAdmission(t.Context(), j.req, j.owner.receipt, "")
				if err != nil {
					t.Fatal(err)
				}
				receipt := terminalTargetReceipt(admission.request, j.journey.createReceipt.GetReceiptId(), validationv1.ReceiptState_RECEIPT_STATE_CANCELLED)
				receipt.ReasonCode = validationv1.ValidationReasonCode_VALIDATION_REASON_CODE_ABORTED
				receipt.ObservedIdentity, receipt.ProducedEvidenceSet = nil, nil
				j.journey.timedOut = false
				if reply == "create" {
					j.journey.createReceipt = receipt
				} else {
					j.journey.waitReceipt = receipt
				}
			})
			op := j.call(j.GetOperation, 200)
			j.assertInconclusive(op, validationv1.ValidationReasonCode_VALIDATION_REASON_CODE_ABORTED)
			j.closeUnverified(op)
			if reply == "wait" {
				j.checkCalls(false, 0)
			} else if j.journey.getCalls != 0 || j.journey.waitCalls != 0 || len(j.journey.created) != 1 || j.owner.deploys != 1 {
				t.Fatal("duplicate effects after a terminal admission response")
			}
		})
	}
}

func TestUnverifiedCloudJourneyLostAcknowledgement(t *testing.T) {
	j := interruptJourney(t, true, func(j *interruptedJourney) {
		j.journey.createErr = errors.New("lost reply after dispatch")
	})
	j.WithAuthorization(func(context.Context) error { return nil })
	j.call(j.ResumeCloudVerification, 412)
	j.call(j.CloseUnapprovedCloudRelease, 409)
	// A later authorization failure must never rewrite the lost receipt into a pre-dispatch stop.
	j.req.AuthorizationCheck = func(context.Context) error { return errors.New("approval lapsed") }
	step, err := j.reader.ResumeCloudVerification(t.Context(), j.req)
	if err == nil || step == nil || step.TargetVerificationState != "ambiguous" {
		t.Fatal("lost acknowledgment was reclassified as unstarted")
	}
	j.call(j.CloseUnapprovedCloudRelease, 409)
	if j.owner.checks != 1 || len(j.journey.created) != 1 || j.journey.getCalls != 0 {
		t.Fatal("unknown receipt was treated as settled")
	}
}

func TestUnverifiedCloudJourneyRejectsWrongOrUnfinishedReceipt(t *testing.T) {
	j := interruptedBeforeRead(t, true)
	j.WithAuthorization(func(context.Context) error { return nil })
	j.journey.getReceipt = nil
	j.call(j.ResumeCloudVerification, 409)
	j.call(j.CloseUnapprovedCloudRelease, 409)
	j.journey.getReceipt = j.receipt(validationv1.ReceiptState_RECEIPT_STATE_RUNNING)
	j.call(j.ResumeCloudVerification, 200)
	j.call(j.CloseUnapprovedCloudRelease, 409)
	r := j.receipt(validationv1.ReceiptState_RECEIPT_STATE_CANCELLED)
	r.ProducedEvidenceSet, r.ObservedIdentity = nil, nil
	r.CloudTargetVerification.TargetKey = "other"
	j.journey.getReceipt = r
	j.call(j.ResumeCloudVerification, 409)
	j.call(j.CloseUnapprovedCloudRelease, 409)
	if j.owner.checks != 1 {
		t.Fatal("owner consulted before validating journey")
	}
	j.journey.getReceipt = j.receipt(validationv1.ReceiptState_RECEIPT_STATE_CANCELLED)
	j.call(j.ResumeCloudVerification, 200)
	j.owner.receipt.BundleSHA256 = strings.Repeat("d", 64)
	j.call(j.CloseUnapprovedCloudRelease, 409)
	j.owner.receipt.BundleSHA256 = j.req.CloudBundleSHA256
	if _, err := j.db.Exec("UPDATE release_operation_cloud_steps SET target_verification_request_digest='wrong' WHERE operation_id=?", j.req.OperationID); err != nil {
		t.Fatal(err)
	}
	j.call(j.CloseUnapprovedCloudRelease, 409)
	if op := j.call(j.GetOperation, 200); op.Status != releases.OperationAmbiguous || op.CloudStep.PublicationClosure != nil || op.CloudRecoveryHandoff != nil {
		t.Fatal("closed on conflicting owner identity")
	}
}

func TestUnverifiedCloudJourneyClosureRollback(t *testing.T) {
	j := interruptedBeforeRead(t, false)
	j.journey.getReceipt = j.receipt(validationv1.ReceiptState_RECEIPT_STATE_CANCELLED)
	j.call(j.ResumeCloudVerification, 200)
	j.WithAuthorization(func(context.Context) error { return nil })
	if _, err := j.db.Exec(`CREATE TRIGGER interrupt_closure BEFORE INSERT ON release_operation_events BEGIN SELECT RAISE(ABORT,'stop'); END`); err != nil {
		t.Fatal(err)
	}
	j.call(j.CloseUnapprovedCloudRelease, 409)
	if _, err := j.db.Exec("DROP TRIGGER interrupt_closure"); err != nil {
		t.Fatal(err)
	}
	if op := j.call(j.GetOperation, 200); op.Status != releases.OperationAmbiguous || op.CloudStep.PublicationClosure != nil {
		t.Fatal("partial closure committed")
	}
	j.call(j.CloseUnapprovedCloudRelease, 200)
	j.checkEffects()
	j.checkObservationAfterClosure()
}

func (j *interruptedJourney) checkObservationAfterClosure() {
	observation, err := j.reader.ObserveCloudHealth(j.Context(), j.req.OperationID)
	if err != nil || observation.DeploymentID != "east" || observation.ObservedReleaseDigest != j.req.CloudBundleSHA256 {
		j.Fatal("failed to observe service after closure", err)
	}
	if j.journey.getCalls != 1 || j.journey.waitCalls != 1 || len(j.journey.created) != 1 || j.owner.deploys != 1 {
		j.Fatal("checking health retried a journey or deployment")
	}
}
