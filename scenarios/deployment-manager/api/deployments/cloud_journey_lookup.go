package deployments

import (
	"context"
	"encoding/json"
	"errors"

	"connectrpc.com/connect"
	"deployment-manager/releases"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/encoding/protojson"
)

// The lookup boundary cannot dispatch evidence production, wait on a producer,
// start a deployment or promote a release.
type journeyReceiptReader interface {
	GetValidation(context.Context, *connect.Request[validationv1.GetValidationRequest]) (*connect.Response[validationv1.GetValidationResponse], error)
}

// ReadIssuedCloudJourney changes only the supplied copy of the durable step.
// The release owner settles the result and operation together under its lease.
func (o *Orchestrator) ReadIssuedCloudJourney(ctx context.Context, req releases.DeployRequest, step *releases.CloudStep) error {
	if step == nil || o.targetVerificationClient == nil {
		return errors.New("customer journey readback is unavailable")
	}
	admission, err := o.savedCloudJourney(ctx, req, step)
	if err != nil {
		return err
	}
	standing := targetVerificationStanding(step, false)
	current, err := admission.readJourneyReceipt(ctx, o.targetVerificationClient)
	if err != nil {
		return err
	}
	return admission.applyReadback(step, &standing, current)
}

// ValidateCloudJourneyBinding reconstructs the exact admission without
// calling Test Genie. A no-promotion decision must be tied to this build.
func (o *Orchestrator) ValidateCloudJourneyBinding(ctx context.Context, req releases.DeployRequest, step *releases.CloudStep) error {
	_, err := o.savedCloudJourney(ctx, req, step)
	return err
}

func (o *Orchestrator) savedCloudJourney(ctx context.Context, req releases.DeployRequest, step *releases.CloudStep) (*cloudTargetVerificationAdmission, error) {
	receipt, _, err := cloudVerificationReceipt(req, step)
	if err != nil {
		return nil, err
	}
	admission, err := o.cloudTargetVerificationAdmission(ctx, req, receipt, "")
	if err != nil {
		return nil, err
	}
	standing := targetVerificationStanding(step, false)
	if standing.Key != admission.request.GetIdempotencyKey() || standing.RequestDigest != admission.requestDigest {
		return nil, errors.New("the saved journey does not match this candidate and server")
	}
	if err := admission.restoreBinding(standing.Receipt); err != nil {
		return nil, err
	}
	return admission, nil
}

func (a *cloudTargetVerificationAdmission) restoreBinding(raw json.RawMessage) error {
	var saved cloudTargetVerificationRecord
	if json.Unmarshal(raw, &saved) != nil || !a.record.MatchesBinding(saved.Binding, saved.ReleaseQualification, saved.S2DCandidateArtifact) {
		return errors.New("persisted target-verification binding does not match the exact operation identity")
	}
	a.record = saved
	return nil
}

func (a *cloudTargetVerificationAdmission) readJourneyReceipt(ctx context.Context, client journeyReceiptReader) (*validationv1.ValidationReceipt, error) {
	var stored validationv1.ValidationReceipt
	if protojson.Unmarshal(a.record.Receipt, &stored) != nil || stored.GetReceiptId() == "" {
		return nil, errors.New("stored Test Genie receipt cannot be read back")
	}
	got, err := client.GetValidation(ctx, connect.NewRequest(&validationv1.GetValidationRequest{ReceiptId: stored.GetReceiptId()}))
	if err != nil || got == nil || got.Msg.GetReceipt() == nil {
		return nil, errors.New("Test Genie receipt readback was inconclusive")
	}
	receipt := got.Msg.GetReceipt()
	if err := a.checkReadback(&stored, receipt); err != nil {
		return nil, err
	}
	return receipt, nil
}

func (a *cloudTargetVerificationAdmission) checkReadback(stored, receipt *validationv1.ValidationReceipt) error {
	if receipt.GetReceiptId() != stored.GetReceiptId() {
		return errors.New(cloudTargetReceiptMismatch)
	}
	if receipt.GetRevision() < stored.GetRevision() {
		return errors.New("Test Genie returned an older receipt revision")
	}
	if receipt.GetCloudTargetVerification() != nil || receipt.GetReleaseQualification() != nil || receipt.GetS2DCandidateArtifact() != nil {
		if !a.record.MatchesBinding(receipt.GetCloudTargetVerification(), receipt.GetReleaseQualification(), receipt.GetS2DCandidateArtifact()) {
			return errors.New("Test Genie returned a different cloud, release or artifact binding")
		}
	}
	return nil
}

func (a *cloudTargetVerificationAdmission) applyReadback(step *releases.CloudStep, standing *cloudTargetVerificationStanding, receipt *validationv1.ValidationReceipt) error {
	switch receipt.GetState() {
	case validationv1.ReceiptState_RECEIPT_STATE_ADMITTED, validationv1.ReceiptState_RECEIPT_STATE_ATTACHED,
		validationv1.ReceiptState_RECEIPT_STATE_QUEUED, validationv1.ReceiptState_RECEIPT_STATE_RUNNING,
		validationv1.ReceiptState_RECEIPT_STATE_RETRY_PENDING:
		step.Reason = "Test Genie is still checking the customer journey. Check the saved receipt again."
		return nil
	}
	state, err := a.record.Outcome(receipt)
	if err != nil {
		return err
	}
	if err := bindTargetVerificationReceipt(step, standing, false, a, receipt, state); err != nil {
		return err
	}
	if state == "passed" {
		step.Reason = "The customer journey passed. The original approval is no longer current. Review the evidence before deciding on publication."
	}
	return nil
}
