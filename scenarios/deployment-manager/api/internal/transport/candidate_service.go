package transport

import (
	"context"
	"errors"
	"strings"

	"deployment-manager/releases"

	"connectrpc.com/connect"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func requireReleaseAccess(ctx context.Context, authorize func(context.Context) error, operation string) error {
	if authorize == nil {
		return connect.NewError(connect.CodeUnauthenticated, errors.New(operation+" authorization is not configured"))
	}
	if err := authorize(ctx); err != nil {
		return connect.NewError(connect.CodePermissionDenied, err)
	}
	return nil
}

func candidateRecordProto(record *releases.CandidateRecord) (*releasesv1.CandidateRecord, error) {
	value, err := record.Candidate.Proto()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return &releasesv1.CandidateRecord{
		CandidateId: record.ID, Candidate: value, ArtifactManifestDigest: record.ArtifactManifestDigest,
		CreatedAt: timestamppb.New(record.CreatedAt),
	}, nil
}

func intentRecordProto(record *releases.CandidateIntentRecord) (*releasesv1.CandidateIntentRecord, error) {
	value, err := record.CandidateIntent.Proto()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return &releasesv1.CandidateIntentRecord{CandidateIntentId: record.ID, Intent: value, CreatedAt: timestamppb.New(record.CreatedAt)}, nil
}

func (s releasesService) RegisterCandidate(ctx context.Context, req *connect.Request[releasesv1.RegisterCandidateRequest]) (*connect.Response[releasesv1.RegisterCandidateResponse], error) {
	if req == nil || req.Msg == nil || req.Msg.GetCandidate() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("candidate is required"))
	}
	if err := requireReleaseAccess(ctx, s.preparationAuthorize, "release preparation"); err != nil {
		return nil, err
	}
	if s.releaseIdentity == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("release identity repository is unavailable"))
	}
	candidate, err := releases.CandidateFromProto(req.Msg.GetCandidate())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	record, err := s.releaseIdentity.RegisterCandidate(ctx, candidate)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	value, err := candidateRecordProto(record)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&releasesv1.RegisterCandidateResponse{Candidate: value}), nil
}

func (s releasesService) CreateCandidateIntent(ctx context.Context, req *connect.Request[releasesv1.CreateCandidateIntentRequest]) (*connect.Response[releasesv1.CreateCandidateIntentResponse], error) {
	record, err := s.registerIntent(ctx, req)
	if err != nil {
		return nil, err
	}
	return s.materializeIntent(ctx, s.releaseIdentity.(releases.CandidateIntentRepository), record)
}

// ReserveCandidateIntent records the canonical input without starting the
// signing job. Its ID is safe to persist before the long call begins.
func (s releasesService) ReserveCandidateIntent(ctx context.Context, req *connect.Request[releasesv1.CreateCandidateIntentRequest]) (*connect.Response[releasesv1.GetCandidateIntentResponse], error) {
	record, err := s.registerIntent(ctx, req)
	if err != nil {
		return nil, err
	}
	return s.intentResult(ctx, record)
}

func (s releasesService) validateCurrentCandidate(ctx context.Context, intent releases.CandidateIntent) error {
	if s.candidateIntentValidator == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("current candidate intent validation is unavailable"))
	}
	if err := s.candidateIntentValidator(ctx, intent); err != nil {
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return nil
}

func (s releasesService) registerIntent(ctx context.Context, req *connect.Request[releasesv1.CreateCandidateIntentRequest]) (*releases.CandidateIntentRecord, error) {
	if req == nil || req.Msg == nil || req.Msg.GetIntent() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("candidate intent is required"))
	}
	if err := requireReleaseAccess(ctx, s.candidateIntentAuthorize, "candidate preparation"); err != nil {
		return nil, err
	}

	msg := req.Msg
	repository, ok := s.releaseIdentity.(releases.CandidateIntentRepository)
	if !ok {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("candidate intent repository is unavailable"))
	}
	intent, err := releases.CandidateIntentFromProto(msg.GetIntent())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := s.validateCurrentCandidate(ctx, intent); err != nil {
		return nil, err
	}
	record, err := repository.RegisterCandidateIntent(ctx, intent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	return record, nil
}

func (s releasesService) materializeIntent(ctx context.Context, repository releases.CandidateIntentRepository, record *releases.CandidateIntentRecord) (*connect.Response[releasesv1.CreateCandidateIntentResponse], error) {
	intent, err := intentRecordProto(record)
	if err != nil {
		return nil, err
	}
	materialized, err := s.buildCandidate(ctx, record)
	if err != nil {
		return nil, err
	}
	candidate, err := finalizeCandidateIntent(record, materialized)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	// Packaging can outlive the selected profile or signer. Never bind a
	// completed build under a changed policy.
	if err := s.validateCurrentCandidate(ctx, record.CandidateIntent); err != nil {
		return nil, err
	}
	candidateRecord, err := s.releaseIdentity.RegisterCandidate(ctx, candidate)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if err := s.bindRetainedCandidate(ctx, candidateRecord, materialized); err != nil {
		return nil, err
	}
	if err := repository.BindCandidateIntent(ctx, record.ID, candidateRecord.ID); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	value, err := candidateRecordProto(candidateRecord)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&releasesv1.CreateCandidateIntentResponse{CandidateIntent: intent, Candidate: value}), nil
}

func (s releasesService) buildCandidate(ctx context.Context, record *releases.CandidateIntentRecord) (*pipelinev1.MaterializeCandidateArtifactResponse, error) {
	if s.candidateMaterializer == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("scenario-to-desktop candidate materializer is unavailable"))
	}
	if s.releaseIdentity == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("finalized candidate repository is unavailable"))
	}
	pipelineIntent, err := candidateIntentForDesktop(record.CandidateIntent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	materialized, err := s.candidateMaterializer.MaterializeCandidateArtifact(ctx, &pipelinev1.MaterializeCandidateArtifactRequest{CandidateIntentId: record.ID, Intent: pipelineIntent})
	if err != nil {
		return nil, candidateOwnerError(err)
	}
	return materialized, nil
}

func (s releasesService) GetCandidateIntent(ctx context.Context, req *connect.Request[releasesv1.GetCandidateIntentRequest]) (*connect.Response[releasesv1.GetCandidateIntentResponse], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetCandidateIntentId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("candidate_intent_id is required"))
	}
	if err := requireReleaseAccess(ctx, s.candidateIntentAuthorize, "release preparation"); err != nil {
		return nil, err
	}
	repository, ok := s.releaseIdentity.(releases.CandidateIntentRepository)
	if !ok {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("candidate intent repository is unavailable"))
	}
	record, err := repository.GetCandidateIntent(ctx, req.Msg.GetCandidateIntentId())
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return s.intentResult(ctx, record)
}

func (s releasesService) GetCandidatePreparationContext(ctx context.Context, req *connect.Request[releasesv1.GetCandidatePreparationContextRequest]) (*connect.Response[releasesv1.GetCandidatePreparationContextResponse], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetProfileId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("profile_id is required"))
	}
	if err := requireReleaseAccess(ctx, s.readAuthorize, "release read"); err != nil {
		return nil, err
	}
	if s.candidatePreparationContext == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("candidate preparation context provider is unavailable"))
	}
	value, err := s.candidatePreparationContext(ctx, req.Msg.GetProfileId())
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&releasesv1.GetCandidatePreparationContextResponse{Context: &releasesv1.CandidatePreparationContext{
		ProfileId: value.ProfileID, Scenario: value.Scenario, ProfileVersion: value.ProfileVersion, ProfileRevision: value.ProfileRevision,
		PolicyVersion: value.PolicyVersion, PolicyDigest: value.PolicyDigest, LinuxSignerRef: value.LinuxSignerRef, SignerRef: value.SignerRef, Target: value.Target.Proto(), InstallationScopes: value.InstallationScopes,
	}}), nil
}

func (s releasesService) StartCandidateQualification(ctx context.Context, req *connect.Request[releasesv1.StartCandidateQualificationRequest]) (*connect.Response[releasesv1.StartCandidateQualificationResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}
	if err := requireReleaseAccess(ctx, s.candidateIntentAuthorize, "release preparation"); err != nil {
		return nil, err
	}
	if s.candidateQualification == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("Test Genie qualification client is unavailable"))
	}

	candidate, intent, err := s.boundCandidate(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	if err := s.validateCurrentCandidate(ctx, intent.CandidateIntent); err != nil {
		return nil, err
	}
	return s.qualifyCandidate(ctx, candidate, intent)
}

func (s releasesService) boundCandidate(ctx context.Context, msg *releasesv1.StartCandidateQualificationRequest) (*releases.CandidateRecord, *releases.CandidateIntentRecord, error) {
	if s.releaseIdentity == nil {
		return nil, nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("candidate repository is unavailable"))
	}
	intents, ok := s.releaseIdentity.(releases.CandidateIntentRepository)
	if !ok {
		return nil, nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("candidate intent repository is unavailable"))
	}
	candidate, err := s.releaseIdentity.GetCandidate(ctx, msg.GetCandidateId())
	if err != nil {
		return nil, nil, connect.NewError(connect.CodeNotFound, err)
	}
	intent, err := intents.GetCandidateIntent(ctx, msg.GetCandidateIntentId())
	if err != nil {
		return nil, nil, connect.NewError(connect.CodeNotFound, err)
	}
	if intent == nil || candidate == nil || candidate.ID != msg.GetCandidateId() || intent.ID != msg.GetCandidateIntentId() {
		return nil, nil, connect.NewError(connect.CodeDataLoss, errors.New("candidate store returned another identity"))
	}
	boundCandidate, err := intents.CandidateIntentCandidate(ctx, intent.ID)
	if err != nil || boundCandidate != candidate.ID {
		return nil, nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("finalized candidate is not bound to this exact candidate intent"))
	}

	return candidate, intent, nil
}

const custodyPrefix = "s2d-custody:"

func validateQualification(candidate *releases.CandidateRecord, intent *releases.CandidateIntentRecord) error {
	if candidate == nil || intent == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("a finalized candidate and intent are required"))
	}
	if err := intent.ValidateFinalArtifact(candidate.Candidate); err != nil {
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return nil
}

func (s releasesService) qualifyCandidate(ctx context.Context, candidate *releases.CandidateRecord, intent *releases.CandidateIntentRecord) (*connect.Response[releasesv1.StartCandidateQualificationResponse], error) {
	if err := validateQualification(candidate, intent); err != nil {
		return nil, err
	}
	expected := releases.CandidateQualificationRequest(candidate, intent)
	if err := deliveryramp.ValidateQualificationArtifact(expected.GetS2DCandidateArtifact(), expected.GetReleaseQualification()); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	created, err := s.candidateQualification.CreateEvidenceProduction(ctx, connect.NewRequest(expected))
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	if created == nil || strings.TrimSpace(created.Msg.GetReceipt().GetReceiptId()) == "" {
		return nil, missingQualificationReceipt()
	}
	if err := deliveryramp.CheckQualificationReceipt(created.Msg.GetReceipt(), expected); err != nil {
		return nil, connect.NewError(connect.CodeDataLoss, err)
	}
	if created.Msg.GetReceipt().GetState() == validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED {
		if err := s.validateCurrentCandidate(ctx, intent.CandidateIntent); err != nil {
			return nil, err
		}
	}
	return connect.NewResponse(&releasesv1.StartCandidateQualificationResponse{CandidateId: candidate.ID, CandidateIntentId: intent.ID, Receipt: created.Msg.GetReceipt()}), nil
}

func (s releasesService) requireQualificationRead(ctx context.Context) error {
	if err := requireReleaseAccess(ctx, s.readAuthorize, "release read"); err != nil {
		return err
	}
	if s.candidateQualification == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("Test Genie qualification client is unavailable"))
	}
	return nil
}

func missingQualificationReceipt() error {
	return connect.NewError(connect.CodeUnavailable, errors.New("Test Genie returned no durable qualification receipt"))
}

// A terminal state from another run must never appear here, even for the same build.
func (s releasesService) checkQualificationReceipt(ctx context.Context, requested string, receipt *validationv1.ValidationReceipt) error {
	returned := receipt.GetReceiptId()
	if strings.TrimSpace(returned) == "" {
		return missingQualificationReceipt()
	}
	if returned != requested {
		return connect.NewError(connect.CodeDataLoss, errors.New("Test Genie returned a different qualification receipt. Recheck the original request."))
	}
	if receipt.GetState() != validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED {
		return nil
	}
	repo, ok := s.releaseIdentity.(releases.CandidateIntentRepository)
	candidateID := receipt.GetReleaseQualification().GetCandidateId()
	if !ok || candidateID == "" {
		return connect.NewError(connect.CodeDataLoss, errors.New("no bound candidate for this qualification"))
	}
	intentID, err := repo.CandidateIntentForCandidate(ctx, candidateID)
	if err != nil || intentID == "" {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("no immutable intent for the returned candidate"))
	}
	candidate, intent, err := s.boundCandidate(ctx, &releasesv1.StartCandidateQualificationRequest{CandidateId: candidateID, CandidateIntentId: intentID})
	if err != nil {
		return err
	}
	if err := validateQualification(candidate, intent); err != nil {
		return err
	}
	if err := deliveryramp.CheckQualificationReceipt(receipt, releases.CandidateQualificationRequest(candidate, intent)); err != nil {
		return connect.NewError(connect.CodeDataLoss, err)
	}
	return s.validateCurrentCandidate(ctx, intent.CandidateIntent)
}

func (s releasesService) GetCandidateQualification(ctx context.Context, req *connect.Request[releasesv1.GetCandidateQualificationRequest]) (*connect.Response[releasesv1.GetCandidateQualificationResponse], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetReceiptId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("receipt_id is required"))
	}

	if err := s.requireQualificationRead(ctx); err != nil {
		return nil, err
	}
	response, err := s.candidateQualification.GetValidation(ctx, connect.NewRequest(&validationv1.GetValidationRequest{ReceiptId: req.Msg.GetReceiptId()}))
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	if response == nil {
		return nil, missingQualificationReceipt()
	}
	if err := s.checkQualificationReceipt(ctx, req.Msg.GetReceiptId(), response.Msg.GetReceipt()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&releasesv1.GetCandidateQualificationResponse{Receipt: response.Msg.GetReceipt()}), nil
}

func (s releasesService) WaitCandidateQualification(ctx context.Context, req *connect.Request[releasesv1.WaitCandidateQualificationRequest]) (*connect.Response[releasesv1.WaitCandidateQualificationResponse], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetReceiptId()) == "" || strings.TrimSpace(req.Msg.GetWaitId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("receipt_id and wait_id are required"))
	}

	if err := s.requireQualificationRead(ctx); err != nil {
		return nil, err
	}
	response, err := s.candidateQualification.WaitValidation(ctx, connect.NewRequest(&validationv1.WaitValidationRequest{ReceiptId: req.Msg.GetReceiptId(), WaitId: req.Msg.GetWaitId(), Timeout: req.Msg.GetTimeout(), AfterRevision: req.Msg.GetAfterRevision()}))
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	if response == nil {
		return nil, missingQualificationReceipt()
	}
	if err := s.checkQualificationReceipt(ctx, req.Msg.GetReceiptId(), response.Msg.GetReceipt()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&releasesv1.WaitCandidateQualificationResponse{Receipt: response.Msg.GetReceipt(), TimedOut: response.Msg.GetTimedOut(), WaitCancelled: response.Msg.GetWaitCancelled()}), nil
}

func (s releasesService) RegisterDestinationRevision(ctx context.Context, req *connect.Request[releasesv1.RegisterDestinationRevisionRequest]) (*connect.Response[releasesv1.RegisterDestinationRevisionResponse], error) {
	if req == nil || req.Msg == nil || req.Msg.GetRevision() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("destination revision is required"))
	}
	if err := requireReleaseAccess(ctx, s.preparationAuthorize, "release preparation"); err != nil {
		return nil, err
	}
	if s.releaseIdentity == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("release identity repository is unavailable"))
	}
	revision, err := releases.DestinationRevisionFromProto(req.Msg.GetRevision())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	record, err := s.releaseIdentity.RegisterDestinationRevision(ctx, revision)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	value, err := record.Revision.Proto()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&releasesv1.RegisterDestinationRevisionResponse{Destination: &releasesv1.DestinationRevisionRecord{
		DestinationRevisionId: record.ID, Revision: value, CreatedAt: timestamppb.New(record.CreatedAt),
	}}), nil
}
