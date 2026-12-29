package server

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"deployment-manager/readiness"
	"deployment-manager/releases"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
)

// Read back the producer's durable receipt for the stored observation. A
// status string or launch sidecar alone cannot qualify an installer. This is
// a read, never a request to create a replacement qualification.
type desktopQualificationProducer struct {
	reviews        readiness.ReviewRepository
	candidates     releases.IdentityRepository
	intents        releases.CandidateIntentRepository
	validateIntent func(context.Context, releases.CandidateIntent) error
	reader         releases.CloudQualificationReader
}

func (p desktopQualificationProducer) Collect(ctx context.Context, id readiness.ReviewIdentity, criterion readiness.Item) (readiness.EvidenceItem, error) {
	var empty readiness.EvidenceItem
	// The application-specific policies consume the same verified producer
	// result. Test Genie reports exactly once, independent of the app name.
	switch criterion.ID {
	case deliveryramp.DesktopQualificationCriterion:
	case "web-console-desktop-qualification":
		if id.Scenario != "web-console" || id.Channel != "stable" || len(id.Targets) != 1 || id.Targets[0] != "linux-x64" {
			return empty, errors.New("the protected download requires its stable Linux package")
		}
	case "lpbs-journey-qualification":
		if id.Scenario != "landing-page-business-suite" {
			return empty, errors.New("the release does not own this customer journey")
		}
	default:
		return empty, errors.New("unrecognized desktop package policy")
	}
	if p.reviews == nil || p.candidates == nil || p.intents == nil || p.reader == nil || p.validateIntent == nil {
		return empty, errors.New("the signed package qualification owner is unavailable")
	}
	observed, err := p.reviews.FindObservation(ctx, id, deliveryramp.DesktopQualificationCriterion, deliveryramp.DesktopQualificationBinding)
	if err != nil || observed == nil {
		return empty, errors.New("run the declared package qualification for this candidate")
	}
	observed.CriterionID = criterion.ID
	if observed.Status != readiness.SignalPassed {
		return *observed, nil
	}
	candidate, err := reviewCandidate(ctx, p.candidates, id)
	if err != nil {
		return empty, err
	}
	intent, err := reviewSourceIntent(ctx, p.intents, id)
	if err != nil || intent == nil {
		return empty, errors.New("the desktop package lacks a matching signed intent")
	}
	if err := p.validateIntent(ctx, intent.CandidateIntent); err != nil {
		return empty, err
	}
	if err := intent.ValidateFinalArtifact(candidate.Candidate); err != nil {
		return empty, err
	}
	expected := releases.CandidateQualificationRequest(candidate, intent)
	if expected.GetProducer() != "journey-qualification" {
		return empty, errors.New("the release requires a desktop package producer")
	}
	receiptID, run, err := deliveryramp.ParseQualificationReference(observed.Reference)
	if err != nil {
		return empty, err
	}
	response, err := p.reader.GetValidation(ctx, connect.NewRequest(&validationv1.GetValidationRequest{ReceiptId: receiptID}))
	if err != nil || response == nil {
		return empty, errors.New("Test Genie could not confirm the retained package receipt")
	}
	receipt := response.Msg.GetReceipt()
	if receipt.GetReceiptId() != receiptID || receipt.GetState() != validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED ||
		receipt.GetProducedEvidenceSet().GetRunId() != run || !observed.ObservedAt.Equal(receipt.GetTerminalAt().AsTime()) {
		return empty, errors.New("package observation and retained terminal receipt differ")
	}
	if err := deliveryramp.CheckQualificationReceipt(receipt, expected); err != nil {
		return empty, err
	}
	// Test Genie can replay a pending report during readback. A newer failure
	// or a different producer result must take precedence over the first read.
	latest, err := p.reviews.FindObservation(ctx, id, deliveryramp.DesktopQualificationCriterion, deliveryramp.DesktopQualificationBinding)
	if err != nil || latest == nil || latest.Status != observed.Status || latest.Reference != observed.Reference || !latest.ObservedAt.Equal(observed.ObservedAt) {
		return empty, errors.New("package qualification changed during readback. Prepare the current observations")
	}
	if err := p.validateIntent(ctx, intent.CandidateIntent); err != nil {
		return empty, err
	}
	latest.CriterionID = criterion.ID
	return *latest, nil
}
