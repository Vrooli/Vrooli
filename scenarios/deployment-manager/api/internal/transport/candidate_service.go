package transport

import (
	"context"
	"errors"
	"strings"

	"deployment-manager/releases"

	"connectrpc.com/connect"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (s releasesService) RegisterCandidate(ctx context.Context, req *connect.Request[releasesv1.RegisterCandidateRequest]) (*connect.Response[releasesv1.RegisterCandidateResponse], error) {
	if req == nil || req.Msg == nil || req.Msg.GetCandidate() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("candidate is required"))
	}
	if s.preparationAuthorize == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("release preparation authorization is not configured"))
	}
	if err := s.preparationAuthorize(ctx); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	repository, ok := s.releaseIdentity.(releases.IdentityRepository)
	if !ok {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("release identity repository is unavailable"))
	}
	candidate, err := releases.CandidateFromProto(req.Msg.GetCandidate())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	record, err := repository.RegisterCandidate(ctx, candidate)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	value, err := record.Candidate.Proto()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&releasesv1.RegisterCandidateResponse{Candidate: &releasesv1.CandidateRecord{
		CandidateId: record.ID, Candidate: value, ArtifactManifestDigest: record.ArtifactManifestDigest,
		CreatedAt: timestamppb.New(record.CreatedAt),
	}}), nil
}

func (s releasesService) CreateCandidateIntent(ctx context.Context, req *connect.Request[releasesv1.CreateCandidateIntentRequest]) (*connect.Response[releasesv1.CreateCandidateIntentResponse], error) {
	if req == nil || req.Msg == nil || req.Msg.GetIntent() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("candidate intent is required"))
	}
	if s.candidateIntentAuthorize == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("candidate preparation authorization is not configured"))
	}
	if err := s.candidateIntentAuthorize(ctx); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}

	return s.registerIntent(ctx, req.Msg)
}

func (s releasesService) registerIntent(ctx context.Context, msg *releasesv1.CreateCandidateIntentRequest) (*connect.Response[releasesv1.CreateCandidateIntentResponse], error) {
	repository, ok := s.releaseIdentity.(releases.CandidateIntentRepository)
	if !ok {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("candidate intent repository is unavailable"))
	}
	intent, err := releases.CandidateIntentFromProto(msg.GetIntent())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if s.candidateIntentValidator == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("current candidate intent validation is unavailable"))
	}
	if err := s.candidateIntentValidator(ctx, intent); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	record, err := repository.RegisterCandidateIntent(ctx, intent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	return s.materializeIntent(ctx, repository, record)
}

func (s releasesService) materializeIntent(ctx context.Context, repository releases.CandidateIntentRepository, record *releases.CandidateIntentRecord) (*connect.Response[releasesv1.CreateCandidateIntentResponse], error) {
	value, err := record.CandidateIntent.Proto()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if s.candidateMaterializer == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("scenario-to-desktop candidate materializer is unavailable"))
	}
	if _, ok := s.releaseIdentity.(releases.IdentityRepository); !ok {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("finalized candidate repository is unavailable"))
	}
	pipelineIntent, err := candidateIntentForDesktop(record.CandidateIntent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	materialized, err := s.candidateMaterializer.MaterializeCandidateArtifact(ctx, record.ID, pipelineIntent)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	candidate, err := finalizeCandidateIntent(record, materialized)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	candidateRecord, err := s.releaseIdentity.(releases.IdentityRepository).RegisterCandidate(ctx, candidate)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if err := repository.BindCandidateIntent(ctx, record.ID, candidateRecord.ID); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	candidateProto, err := candidateRecord.Candidate.Proto()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&releasesv1.CreateCandidateIntentResponse{
		CandidateIntent: &releasesv1.CandidateIntentRecord{CandidateIntentId: record.ID, Intent: value, CreatedAt: timestamppb.New(record.CreatedAt)},
		Candidate:       &releasesv1.CandidateRecord{CandidateId: candidateRecord.ID, Candidate: candidateProto, ArtifactManifestDigest: candidateRecord.ArtifactManifestDigest, CreatedAt: timestamppb.New(candidateRecord.CreatedAt)},
	}), nil
}

func (s releasesService) GetCandidateIntent(ctx context.Context, req *connect.Request[releasesv1.GetCandidateIntentRequest]) (*connect.Response[releasesv1.GetCandidateIntentResponse], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetCandidateIntentId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("candidate_intent_id is required"))
	}
	if s.preparationAuthorize == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("release preparation authorization is not configured"))
	}
	if err := s.preparationAuthorize(ctx); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	repository, ok := s.releaseIdentity.(releases.CandidateIntentRepository)
	if !ok {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("candidate intent repository is unavailable"))
	}
	record, err := repository.GetCandidateIntent(ctx, req.Msg.GetCandidateIntentId())
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	value, err := record.CandidateIntent.Proto()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&releasesv1.GetCandidateIntentResponse{CandidateIntent: &releasesv1.CandidateIntentRecord{CandidateIntentId: record.ID, Intent: value, CreatedAt: timestamppb.New(record.CreatedAt)}}), nil
}

func (s releasesService) GetCandidatePreparationContext(ctx context.Context, req *connect.Request[releasesv1.GetCandidatePreparationContextRequest]) (*connect.Response[releasesv1.GetCandidatePreparationContextResponse], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetProfileId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("profile_id is required"))
	}
	if s.readAuthorize == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("release read authorization is not configured"))
	}
	if err := s.readAuthorize(ctx); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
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
		PolicyVersion: value.PolicyVersion, PolicyDigest: value.PolicyDigest, LinuxSignerRef: value.LinuxSignerRef,
	}}), nil
}

func (s releasesService) StartCandidateQualification(ctx context.Context, req *connect.Request[releasesv1.StartCandidateQualificationRequest]) (*connect.Response[releasesv1.StartCandidateQualificationResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}
	if s.preparationAuthorize == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("release preparation authorization is not configured"))
	}
	if err := s.preparationAuthorize(ctx); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	if s.candidateQualification == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("Test Genie qualification client is unavailable"))
	}

	candidate, intent, err := s.boundCandidate(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return s.qualifyCandidate(ctx, candidate, intent)
}

func (s releasesService) boundCandidate(ctx context.Context, msg *releasesv1.StartCandidateQualificationRequest) (*releases.CandidateRecord, *releases.CandidateIntentRecord, error) {
	identities, ok := s.releaseIdentity.(releases.IdentityRepository)
	if !ok {
		return nil, nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("candidate repository is unavailable"))
	}
	intents, ok := s.releaseIdentity.(releases.CandidateIntentRepository)
	if !ok {
		return nil, nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("candidate intent repository is unavailable"))
	}
	candidate, err := identities.GetCandidate(ctx, msg.GetCandidateId())
	if err != nil {
		return nil, nil, connect.NewError(connect.CodeNotFound, err)
	}
	intent, err := intents.GetCandidateIntent(ctx, msg.GetCandidateIntentId())
	if err != nil {
		return nil, nil, connect.NewError(connect.CodeNotFound, err)
	}
	boundCandidate, err := intents.CandidateIntentCandidate(ctx, intent.ID)
	if err != nil || boundCandidate != candidate.ID {
		return nil, nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("finalized candidate is not bound to this exact candidate intent"))
	}

	return candidate, intent, nil
}

const custodyPrefix = "s2d-custody:"

func validateQualification(candidate *releases.CandidateRecord, intent *releases.CandidateIntentRecord) error {
	if candidate.Candidate.SourceRevision != intent.CandidateCommit || candidate.Candidate.ProfileRevision != intent.ProfileRevision ||
		candidate.Candidate.PolicyDigest != intent.PolicyDigest || len(candidate.Candidate.Artifacts) != len(intent.Targets) {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("final candidate does not match the pre-build intent"))
	}
	if len(candidate.Candidate.Artifacts) != 1 {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("qualification currently requires exactly one finalized target artifact"))
	}
	a := candidate.Candidate.Artifacts[0]
	if a.SignerRef != intent.ExpectedLinuxSignerRef {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("final candidate signer differs from candidate intent"))
	}
	if !strings.HasPrefix(a.ImmutableRef, custodyPrefix) {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("candidate artifact is not an S2D custody object"))
	}
	if len(intent.Targets) != 1 || intent.Targets[0] != a.Target {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("candidate artifact target differs from candidate intent"))
	}
	return nil
}

func (s releasesService) qualifyCandidate(ctx context.Context, candidate *releases.CandidateRecord, intent *releases.CandidateIntentRecord) (*connect.Response[releasesv1.StartCandidateQualificationResponse], error) {
	if err := validateQualification(candidate, intent); err != nil {
		return nil, err
	}
	a := candidate.Candidate.Artifacts[0]
	release := &validationv1.ReleaseQualificationIdentity{Scenario: intent.Scenario, ProfileId: intent.ProfileID, CandidateCommit: intent.CandidateCommit, ArtifactDigest: candidate.ArtifactManifestDigest, Targets: []string{a.Target.ID}, Channel: intent.Channel, PolicyVersion: intent.PolicyVersion, CandidateId: candidate.ID, DestinationRevisionId: intent.DestinationRevisionID, AuthorizationEpoch: intent.AuthorizationEpoch}
	s2d := &validationv1.S2DCandidateArtifactBinding{ObjectId: strings.TrimPrefix(a.ImmutableRef, custodyPrefix), TargetArtifactDigest: "sha256:" + strings.TrimPrefix(a.Digest, "sha256:"), Target: a.Target.ID, Platform: a.Target.Platform, SourceReleaseDigest: intent.SourceReleaseDigest,
		Qualification: &validationv1.S2DQualificationIdentity{Scenario: intent.Scenario, ProfileId: intent.ProfileID, CandidateCommit: intent.CandidateCommit, ArtifactManifestDigest: candidate.ArtifactManifestDigest, Target: a.Target.ID, Channel: intent.Channel, PolicyVersion: intent.PolicyVersion, CandidateId: candidate.ID, DestinationRevisionId: intent.DestinationRevisionID, AuthorizationEpoch: intent.AuthorizationEpoch}}
	key := "dm-lpbs-qualification:" + candidate.ID + ":" + intent.ID
	created, err := s.candidateQualification.CreateEvidenceProduction(ctx, connect.NewRequest(&validationv1.CreateEvidenceProductionRequest{IdempotencyKey: key, Provider: "landing-page-business-suite", Producer: "journey-qualification", CandidateScenario: intent.Scenario, ExpectedCandidateIdentity: &validationv1.SourceIdentity{Commit: intent.CandidateCommit}, CallerScenario: "deployment-manager", CallerExecutionId: candidate.ID, PlanId: intent.ID, ReleaseQualification: release, S2DCandidateArtifact: s2d}))
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	if created == nil || created.Msg == nil || created.Msg.GetReceipt() == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("Test Genie returned no durable qualification receipt"))
	}
	return connect.NewResponse(&releasesv1.StartCandidateQualificationResponse{CandidateId: candidate.ID, CandidateIntentId: intent.ID, Receipt: created.Msg.GetReceipt()}), nil
}

func (s releasesService) requireQualificationRead(ctx context.Context) error {
	if s.readAuthorize == nil {
		return connect.NewError(connect.CodeUnauthenticated, errors.New("release read authorization is not configured"))
	}
	if err := s.readAuthorize(ctx); err != nil {
		return connect.NewError(connect.CodePermissionDenied, err)
	}
	if s.candidateQualification == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("Test Genie qualification client is unavailable"))
	}
	return nil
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
	if response == nil || response.Msg == nil || response.Msg.GetReceipt() == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("Test Genie returned no durable receipt"))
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
	if response == nil || response.Msg == nil || response.Msg.GetReceipt() == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("Test Genie returned no durable receipt"))
	}
	return connect.NewResponse(&releasesv1.WaitCandidateQualificationResponse{Receipt: response.Msg.GetReceipt(), TimedOut: response.Msg.GetTimedOut(), WaitCancelled: response.Msg.GetWaitCancelled()}), nil
}

func (s releasesService) RegisterDestinationRevision(ctx context.Context, req *connect.Request[releasesv1.RegisterDestinationRevisionRequest]) (*connect.Response[releasesv1.RegisterDestinationRevisionResponse], error) {
	if req == nil || req.Msg == nil || req.Msg.GetRevision() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("destination revision is required"))
	}
	if s.preparationAuthorize == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("release preparation authorization is not configured"))
	}
	if err := s.preparationAuthorize(ctx); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	repository, ok := s.releaseIdentity.(releases.IdentityRepository)
	if !ok {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("release identity repository is unavailable"))
	}
	revision, err := releases.DestinationRevisionFromProto(req.Msg.GetRevision())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	record, err := repository.RegisterDestinationRevision(ctx, revision)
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
