package transport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"deployment-manager/deployments"
	"deployment-manager/releases"

	"connectrpc.com/connect"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type releasesService struct{ *Handler }

func (s releasesService) List(ctx context.Context, req *connect.Request[releasesv1.ListReleasesRequest]) (*connect.Response[releasesv1.ListReleasesResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}
	response, err := s.ListReleases(ctx, typedValueRequest(map[string]interface{}{"profile_id": req.Msg.GetProfileId(), "limit": strconv.FormatUint(uint64(req.Msg.GetLimit()), 10)}))
	if err != nil {
		return nil, err
	}
	values, err := s.releaseEnvelope(ctx, response.Msg, "releases")
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&releasesv1.ListReleasesResponse{Releases: values}), nil
}

func (s releasesService) Get(ctx context.Context, req *connect.Request[releasesv1.GetReleaseRequest]) (*connect.Response[releasesv1.GetReleaseResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}
	response, err := s.GetRelease(ctx, typedValueRequest(map[string]interface{}{"release_id": req.Msg.GetReleaseId()}))
	if err != nil {
		return nil, err
	}
	release, err := s.releaseEnvelopeOne(ctx, response.Msg, "release")
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&releasesv1.GetReleaseResponse{Release: release}), nil
}

func (s releasesService) GetOperation(ctx context.Context, req *connect.Request[releasesv1.GetReleaseOperationRequest]) (*connect.Response[releasesv1.GetReleaseOperationResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}
	response, err := s.invoke(ctx, http.MethodGet, "/api/v1/release-operations/"+url.PathEscape(req.Msg.GetOperationId()), nil, s.releaseOperation, map[string]string{"operation_id": req.Msg.GetOperationId()}, nil)
	if err != nil {
		return nil, err
	}
	operation, err := releaseOperation(response.Msg.AsInterface())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&releasesv1.GetReleaseOperationResponse{Operation: operation}), nil
}

func (s releasesService) ListOperationsByProfile(ctx context.Context, req *connect.Request[releasesv1.ListReleaseOperationsByProfileRequest]) (*connect.Response[releasesv1.ListReleaseOperationsByProfileResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}
	profileID := strings.TrimSpace(req.Msg.GetProfileId())
	if profileID == "" || req.Msg.GetPageSize() < 0 || req.Msg.GetPageSize() > 100 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("profile_id and a page_size between 0 and 100 are required"))
	}
	query := url.Values{
		"page_size":  {strconv.FormatInt(int64(req.Msg.GetPageSize()), 10)},
		"page_token": {req.Msg.GetPageToken()},
	}
	response, err := s.invoke(ctx, http.MethodGet, "/api/v1/profiles/"+url.PathEscape(profileID)+"/release-operations", nil, s.releaseOperationIndex, map[string]string{"profile_id": profileID}, query)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(response.Msg.AsInterface())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("encode release operation index: %w", err))
	}
	var page struct {
		OperationIDs  []string `json:"operation_ids"`
		NextPageToken string   `json:"next_page_token"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("decode release operation index: %w", err))
	}
	if page.OperationIDs == nil {
		page.OperationIDs = []string{}
	}
	return connect.NewResponse(&releasesv1.ListReleaseOperationsByProfileResponse{OperationIds: page.OperationIDs, NextPageToken: page.NextPageToken}), nil
}

func (s releasesService) ResumeCloudOperation(ctx context.Context, req *connect.Request[releasesv1.ResumeCloudOperationRequest]) (*connect.Response[releasesv1.GetReleaseOperationResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}
	response, err := s.invoke(ctx, http.MethodPost, "/api/v1/release-operations/"+url.PathEscape(req.Msg.GetOperationId())+"/resume-cloud", nil, s.releaseOperationResume, map[string]string{"operation_id": req.Msg.GetOperationId()}, nil)
	if err != nil {
		return nil, err
	}
	operation, err := releaseOperation(response.Msg.AsInterface())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&releasesv1.GetReleaseOperationResponse{Operation: operation}), nil
}

func (s releasesService) CheckStagingOrder(ctx context.Context, req *connect.Request[releasesv1.CheckStagingOrderRequest]) (*connect.Response[releasesv1.GetReleaseOperationResponse], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetOperationId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("operation_id is required"))
	}
	response, err := s.invoke(ctx, http.MethodPost, "/api/v1/release-operations/"+url.PathEscape(req.Msg.GetOperationId())+"/check-staging-order", nil, s.checkStagingOrder, map[string]string{"operation_id": req.Msg.GetOperationId()}, nil)
	if err != nil {
		return nil, err
	}
	operation, err := releaseOperation(response.Msg.AsInterface())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&releasesv1.GetReleaseOperationResponse{Operation: operation}), nil
}

func (s releasesService) ResumeCloudVerification(ctx context.Context, req *connect.Request[releasesv1.ResumeCloudVerificationRequest]) (*connect.Response[releasesv1.GetReleaseOperationResponse], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetOperationId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("operation_id is required"))
	}
	response, err := s.invoke(ctx, http.MethodPost, "/api/v1/release-operations/"+url.PathEscape(req.Msg.GetOperationId())+"/resume-cloud-verification", nil, s.releaseOperationVerificationResume, map[string]string{"operation_id": req.Msg.GetOperationId()}, nil)
	if err != nil {
		return nil, err
	}
	operation, err := releaseOperation(response.Msg.AsInterface())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&releasesv1.GetReleaseOperationResponse{Operation: operation}), nil
}

func (s releasesService) CloseUnapprovedCloudRelease(ctx context.Context, req *connect.Request[releasesv1.CloseUnapprovedCloudReleaseRequest]) (*connect.Response[releasesv1.GetReleaseOperationResponse], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetOperationId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("operation_id is required"))
	}
	response, err := s.invoke(ctx, http.MethodPost, "/api/v1/release-operations/"+url.PathEscape(req.Msg.GetOperationId())+"/close-unapproved-cloud", nil, s.releaseOperationCloseUnapproved, map[string]string{"operation_id": req.Msg.GetOperationId()}, nil)
	if err != nil {
		return nil, err
	}
	operation, err := releaseOperation(response.Msg.AsInterface())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&releasesv1.GetReleaseOperationResponse{Operation: operation}), nil
}

func (s releasesService) ObserveCloudHealth(ctx context.Context, req *connect.Request[releasesv1.ObserveCloudHealthRequest]) (*connect.Response[releasesv1.ObserveCloudHealthResponse], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.OperationId) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("operation_id is required"))
	}
	// Initiating an owner probe requires the same execution capability as
	// interrupted verification. It does not require a new promotion decision.
	if err := s.authorizeMethod(ctx, http.MethodPost); err != nil {
		return nil, err
	}
	if s.orchestrator == nil {
		return nil, connect.NewError(connect.CodeUnavailable, deployments.ErrCloudObservationUnavailable)
	}
	sample, err := s.orchestrator.ObserveCloudHealth(ctx, req.Msg.OperationId)
	if errors.Is(err, deployments.ErrCloudObservationUnavailable) {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&releasesv1.ObserveCloudHealthResponse{
		OperationId: sample.OperationID, ReleaseId: sample.ReleaseID, ProfileId: sample.ProfileID,
		DeploymentId: sample.DeploymentID, Healthy: sample.Healthy, ObservedAt: timestamppb.New(sample.ObservedAt),
		ObservedReleaseDigest: sample.ObservedReleaseDigest, ExpectedReleaseDigest: sample.ExpectedReleaseDigest,
		TlsStatus: sample.TLSStatus, ReasonCode: sample.ReasonCode, Details: sample.Details,
	}), nil
}

func (s releasesService) RequestCloudTeardown(ctx context.Context, req *connect.Request[releasesv1.RequestCloudTeardownRequest]) (*connect.Response[releasesv1.GetReleaseOperationResponse], error) {
	if req == nil || strings.TrimSpace(req.Msg.GetOperationId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("operation_id is required"))
	}
	var query url.Values
	switch req.Msg.GetIntent() {
	case releasesv1.CloudTeardownIntent_CLOUD_TEARDOWN_INTENT_UNSPECIFIED:
	case releasesv1.CloudTeardownIntent_CLOUD_TEARDOWN_INTENT_CHECK:
		query = url.Values{"intent": {"check"}}
	case releasesv1.CloudTeardownIntent_CLOUD_TEARDOWN_INTENT_CANCEL_RESERVATION:
		query = url.Values{"intent": {"cancel-reservation"}}
	case releasesv1.CloudTeardownIntent_CLOUD_TEARDOWN_INTENT_RETRY:
		query = url.Values{"intent": {"retry"}}
	case releasesv1.CloudTeardownIntent_CLOUD_TEARDOWN_INTENT_IMPORT_RETIREMENT:
		query = url.Values{"intent": {"import-retirement"}}
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unknown retirement intent"))
	}
	response, err := s.invoke(ctx, http.MethodPost, "/api/v1/release-operations/"+url.PathEscape(req.Msg.GetOperationId())+"/request-cloud-teardown", nil, s.releaseOperationTeardown, map[string]string{"operation_id": req.Msg.GetOperationId()}, query)
	if err != nil {
		return nil, err
	}
	operation, err := releaseOperation(response.Msg.AsInterface())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&releasesv1.GetReleaseOperationResponse{Operation: operation}), nil
}

func (s releasesService) RequestCloudLeaseRenewal(ctx context.Context, req *connect.Request[releasesv1.RequestCloudLeaseRenewalRequest]) (*connect.Response[releasesv1.GetReleaseOperationResponse], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetOperationId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("operation_id is required"))
	}
	response, err := s.invoke(ctx, http.MethodPost, "/api/v1/release-operations/"+url.PathEscape(req.Msg.GetOperationId())+"/request-cloud-lease-renewal", nil, s.releaseOperationLeaseRenewal, map[string]string{"operation_id": req.Msg.GetOperationId()}, nil)
	if err != nil {
		return nil, err
	}
	operation, err := releaseOperation(response.Msg.AsInterface())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&releasesv1.GetReleaseOperationResponse{Operation: operation}), nil
}

func (s releasesService) ReconcileCloudRecoveryOperation(ctx context.Context, req *connect.Request[releasesv1.ReconcileCloudRecoveryOperationRequest]) (*connect.Response[releasesv1.GetReleaseOperationResponse], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetOperationId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("operation_id is required"))
	}
	response, err := s.invoke(ctx, http.MethodPost, "/api/v1/release-operations/"+url.PathEscape(req.Msg.GetOperationId())+"/reconcile-cloud-recovery", nil, s.releaseOperationRecoveryReconcile, map[string]string{"operation_id": req.Msg.GetOperationId()}, nil)
	if err != nil {
		return nil, err
	}
	operation, err := releaseOperation(response.Msg.AsInterface())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&releasesv1.GetReleaseOperationResponse{Operation: operation}), nil
}

func (s releasesService) Dossier(ctx context.Context, req *connect.Request[releasesv1.GetReleaseDossierRequest]) (*connect.Response[releasesv1.GetReleaseDossierResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}
	response, err := s.GetReleaseDossier(ctx, typedValueRequest(map[string]interface{}{"release_id": req.Msg.GetReleaseId()}))
	if err != nil {
		return nil, err
	}
	dossier, err := releaseDossier(response.Msg.AsInterface())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&releasesv1.GetReleaseDossierResponse{Dossier: dossier}), nil
}

func (s releasesService) Reverify(ctx context.Context, req *connect.Request[releasesv1.ReverifyReleaseRequest]) (*connect.Response[releasesv1.ReverifyReleaseResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}
	response, err := s.ReverifyRelease(ctx, typedValueRequest(map[string]interface{}{"release_id": req.Msg.GetReleaseId(), "deep": req.Msg.GetDeep()}))
	if err != nil {
		return nil, err
	}
	release, err := s.releaseEnvelopeOne(ctx, response.Msg, "release")
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&releasesv1.ReverifyReleaseResponse{Release: release}), nil
}

func (s releasesService) Reconcile(ctx context.Context, req *connect.Request[releasesv1.ReconcileReleaseRequest]) (*connect.Response[releasesv1.ReconcileReleaseResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}
	response, err := s.ReconcileRelease(ctx, typedValueRequest(map[string]interface{}{"release_id": req.Msg.GetReleaseId(), "deep": req.Msg.GetDeep()}))
	if err != nil {
		return nil, err
	}
	release, err := s.releaseEnvelopeOne(ctx, response.Msg, "release")
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&releasesv1.ReconcileReleaseResponse{Release: release}), nil
}

func (s releasesService) Recover(ctx context.Context, req *connect.Request[releasesv1.RecoverReleaseRequest]) (*connect.Response[releasesv1.RecoverReleaseResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}
	// Revision and artifact identities are int64. A structpb.Value round trip
	// would silently round them above 2^53.
	m := req.Msg
	body, err := json.Marshal(releases.RecoveryRequest{
		ReleaseID: m.ReleaseId, ReviewKey: m.ReviewKey, CandidateID: m.CandidateId,
		DestinationRevisionID: m.DestinationRevisionId, Action: m.Action, ExpectedPredecessor: m.ExpectedPredecessorRevision,
		DataCompatibility: m.DataCompatibility, RepairArtifactIDs: m.RepairArtifactIds, RepairBundleSHA256: m.RepairBundleSha256,
		IdempotencyKey: m.IdempotencyKey, Confirmation: m.Confirmation, DryRun: m.DryRun, PreviewRef: m.PreviewRef,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	response, err := s.invokeJSON(ctx, http.MethodPost, "/api/v1/releases/"+url.PathEscape(m.ReleaseId)+"/recover", body, s.releaseRecover, map[string]string{"release_id": m.ReleaseId}, nil)
	if err != nil {
		return nil, err
	}
	raw, ok := response.Msg.AsInterface().(map[string]interface{})
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, errors.New("release recovery response is not an object"))
	}
	var receipt releases.RecoveryReceipt
	if err := decodeJSONValue(raw["receipt"], &receipt); err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("decode recovery receipt: %w", err))
	}
	return connect.NewResponse(&releasesv1.RecoverReleaseResponse{ReleaseId: stringValue(raw["release_id"]), DryRun: boolValue(raw["dry_run"]), Receipt: receipt.Proto()}), nil
}

func (s releasesService) Start(ctx context.Context, req *connect.Request[releasesv1.StartReleaseRequest]) (*connect.Response[releasesv1.StartReleaseResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}

	fields, err := releaseStartFields(req.Msg)
	if err != nil {
		return nil, err
	}
	response, err := s.StartRelease(ctx, typedValueRequest(fields))
	if err != nil {
		return nil, err
	}
	raw, ok := response.Msg.AsInterface().(map[string]interface{})
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, errors.New("release start response is not an object"))
	}
	result := &releasesv1.StartReleaseResponse{OperationId: stringValue(raw["operation_id"]), ReleaseId: stringValue(raw["release_id"]), Status: stringValue(raw["status"])}
	if value, exists := raw["release"]; exists {
		release, err := releaseView(value)
		if err != nil {
			return nil, err
		}
		if err := s.enrichReleaseView(ctx, release); err != nil {
			return nil, err
		}
		result.Release = release
	}
	return connect.NewResponse(result), nil
}

func releaseStartFields(message *releasesv1.StartReleaseRequest) (map[string]interface{}, error) {
	platforms := make([]interface{}, 0, len(message.GetPlatforms()))
	for _, platform := range message.GetPlatforms() {
		platforms = append(platforms, platform)
	}
	fields := map[string]interface{}{
		"profile_id": message.GetProfileId(), "channel": message.GetChannel(), "git_commit_hash": message.GetGitCommitHash(),
		"artifact_digest": message.GetArtifactDigest(), "candidate_id": message.GetCandidateId(),
		"destination_revision_id": message.GetDestinationRevisionId(), "authorization_epoch": float64(message.GetAuthorizationEpoch()),
		"idempotency_key": message.GetIdempotencyKey(), "readiness_review_key": message.GetReadinessReviewKey(),
		"release_version": message.GetReleaseVersion(), "release_notes": message.GetReleaseNotes(), "platforms": platforms,
		"cloud_deployment_name": message.GetCloudDeploymentName(),
		"cloud_bundle_path":     message.GetCloudBundlePath(), "cloud_bundle_sha256": message.GetCloudBundleSha256(),
		"cloud_bundle_size_bytes": float64(message.GetCloudBundleSizeBytes()), "cloud_run_preflight": message.GetCloudRunPreflight(),
		"cloud_reviewed_plan_digest":   message.GetCloudReviewedPlanDigest(),
		"cloud_existing_deployment_id": message.GetCloudExistingDeploymentId(),
		"cloud_target_id":              message.GetCloudTargetId(), "cloud_data_compatibility": message.GetCloudDataCompatibility(),
		"cloud_spend_quote_idempotency_key": message.GetCloudSpendQuoteIdempotencyKey(),
		"cloud_compute_manager_instance_id": message.GetCloudComputeManagerInstanceId(),
		"cloud_acquire_compute":             message.GetCloudAcquireCompute(),
		"cloud_qualification_receipt_id":    message.GetCloudQualificationReceiptId(),
		"cloud_acquire_region":              message.GetCloudAcquireRegion(),
	}
	if raw := strings.TrimSpace(message.GetCloudManifestJson()); raw != "" {
		var manifest interface{}
		if err := json.Unmarshal([]byte(raw), &manifest); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("cloud manifest is invalid JSON: %w", err))
		}
		fields["cloud_manifest"] = manifest
	}

	return fields, nil
}

func (s releasesService) RecordClientUpdateReceipt(ctx context.Context, req *connect.Request[releasesv1.RecordClientUpdateReceiptRequest]) (*connect.Response[releasesv1.RecordClientUpdateReceiptResponse], error) {
	if req == nil || req.Msg == nil || req.Msg.GetReceipt() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("release id and receipt are required"))
	}
	if s.receiptAuthorize == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("client update receipt authorization is not configured"))
	}
	if err := s.receiptAuthorize(ctx); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	repository, ok := s.releaseIdentity.(releases.ClientUpdateReceiptRepository)
	if !ok {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("client update receipt repository is unavailable"))
	}
	releaseID := strings.TrimSpace(req.Msg.GetReleaseId())
	if releaseID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("release id is required"))
	}
	if err := repository.RecordClientUpdateReceipt(ctx, releaseID, releases.ClientUpdateReceiptFromProto(req.Msg.GetReceipt())); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(&releasesv1.RecordClientUpdateReceiptResponse{ReleaseId: releaseID, Accepted: true}), nil
}
