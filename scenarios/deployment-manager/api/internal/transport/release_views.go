package transport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"deployment-manager/releases"

	"connectrpc.com/connect"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func typedValueRequest(fields map[string]interface{}) *connect.Request[structpb.Value] {
	value, err := structpb.NewValue(fields)
	if err != nil {
		return connect.NewRequest(structpb.NewNullValue())
	}
	return connect.NewRequest(value)
}

func (s releasesService) releaseEnvelope(ctx context.Context, value *structpb.Value, key string) ([]*releasesv1.ReleaseView, error) {
	raw, ok := value.AsInterface().(map[string]interface{})
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, errors.New("release response is not an object"))
	}
	items, ok := raw[key].([]interface{})
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, errors.New("release response list is malformed"))
	}
	result := make([]*releasesv1.ReleaseView, 0, len(items))
	for _, item := range items {
		view, err := releaseView(item)
		if err != nil {
			return nil, err
		}
		if err := s.enrichReleaseView(ctx, view); err != nil {
			return nil, err
		}
		result = append(result, view)
	}
	return result, nil
}

func (s releasesService) releaseEnvelopeOne(ctx context.Context, value *structpb.Value, key string) (*releasesv1.ReleaseView, error) {
	raw, ok := value.AsInterface().(map[string]interface{})
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, errors.New("release response is not an object"))
	}
	// Get, Verify and Reconcile write the release directly. Older adapters
	// placed the same row inside a "release" envelope.
	item := raw
	if nested, present := raw[key]; present {
		item, _ = nested.(map[string]interface{})
	}
	if stringValue(item["id"]) == "" || stringValue(item["profile_id"]) == "" {
		return nil, connect.NewError(connect.CodeInternal, errors.New("release response is missing a release"))
	}
	view, err := releaseView(item)
	if err != nil {
		return nil, err
	}
	if err := s.enrichReleaseView(ctx, view); err != nil {
		return nil, err
	}
	return view, nil
}

func (s releasesService) enrichReleaseView(ctx context.Context, view *releasesv1.ReleaseView) error {
	if s.releaseIdentity == nil || view == nil {
		return nil
	}

	if err := s.loadReleaseIdentities(ctx, view); err != nil {
		return err
	}
	if view.GetReleaseId() == "" {
		return nil
	}
	return s.loadReleaseReceipts(ctx, view)
}

func (s releasesService) loadReleaseIdentities(ctx context.Context, view *releasesv1.ReleaseView) error {
	if view.GetCandidateId() != "" {
		record, err := s.releaseIdentity.GetCandidate(ctx, view.GetCandidateId())
		if err != nil {
			return connect.NewError(connect.CodeInternal, fmt.Errorf("load candidate %q: %w", view.GetCandidateId(), err))
		}
		candidate, err := record.Candidate.Proto()
		if err != nil {
			return connect.NewError(connect.CodeInternal, fmt.Errorf("encode candidate %q: %w", view.GetCandidateId(), err))
		}
		view.Candidate = candidate
	}
	if view.GetDestinationRevisionId() != "" {
		record, err := s.releaseIdentity.GetDestinationRevision(ctx, view.GetDestinationRevisionId())
		if err != nil {
			return connect.NewError(connect.CodeInternal, fmt.Errorf("load destination revision %q: %w", view.GetDestinationRevisionId(), err))
		}
		destination, err := record.Revision.Proto()
		if err != nil {
			return connect.NewError(connect.CodeInternal, fmt.Errorf("encode destination revision %q: %w", view.GetDestinationRevisionId(), err))
		}
		view.DestinationRevision = destination
	}
	if view.GetReadinessReviewKey() != "" {
		record, err := s.releaseIdentity.GetReview(ctx, view.GetReadinessReviewKey())
		if err != nil {
			return connect.NewError(connect.CodeInternal, fmt.Errorf("load review binding %q: %w", view.GetReadinessReviewKey(), err))
		}
		binding, err := record.Binding.Proto()
		if err != nil {
			return connect.NewError(connect.CodeInternal, fmt.Errorf("encode review binding %q: %w", view.GetReadinessReviewKey(), err))
		}
		view.ReviewBinding = binding
	}
	return nil
}

func (s releasesService) loadReleaseReceipts(ctx context.Context, view *releasesv1.ReleaseView) error {
	if receipts, ok := s.releaseIdentity.(releases.PublicationReceiptRepository); ok && len(view.PublicationReceipts) == 0 {
		stored, err := receipts.ListPublicationReceipts(ctx, view.GetReleaseId())
		if err != nil {
			return connect.NewError(connect.CodeInternal, fmt.Errorf("load publication receipts for %q: %w", view.GetReleaseId(), err))
		}
		view.PublicationReceipts = receiptProtos(stored)
	}
	if receipts, ok := s.releaseIdentity.(releases.RecoveryReceiptRepository); ok && len(view.RecoveryReceipts) == 0 {
		stored, err := receipts.ListRecoveryReceipts(ctx, view.GetReleaseId())
		if err != nil {
			return connect.NewError(connect.CodeInternal, fmt.Errorf("load recovery receipts for %q: %w", view.GetReleaseId(), err))
		}
		view.RecoveryReceipts = receiptProtos(stored)
	}
	if receipts, ok := s.releaseIdentity.(releases.ClientUpdateReceiptRepository); ok && len(view.ClientUpdateReceipts) == 0 {
		stored, err := receipts.ListClientUpdateReceipts(ctx, view.GetReleaseId())
		if err != nil {
			return connect.NewError(connect.CodeInternal, fmt.Errorf("load client update receipts for %q: %w", view.GetReleaseId(), err))
		}
		view.ClientUpdateReceipts = receiptProtos(stored)
	}
	return nil
}

func receiptProtos[T any, R interface{ Proto() T }](receipts []R) []T {
	var values []T
	for _, receipt := range receipts {
		values = append(values, receipt.Proto())
	}
	return values
}

func releaseView(value interface{}) (*releasesv1.ReleaseView, error) {
	raw, ok := value.(map[string]interface{})
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, errors.New("release record is malformed"))
	}
	view := &releasesv1.ReleaseView{
		OperationId: stringValue(raw["operation_id"]),
		ReleaseId:   stringValue(raw["id"]), ProfileId: stringValue(raw["profile_id"]), DeploymentId: stringValue(raw["deployment_id"]), GitCommitHash: stringValue(raw["git_commit_hash"]),
		ArtifactDigest: stringValue(raw["artifact_digest"]), CandidateId: stringValue(raw["candidate_id"]), DestinationRevisionId: stringValue(raw["destination_revision_id"]),
		AuthorizationEpoch: uint64Value(raw["authorization_epoch"]), ReadinessReviewKey: stringValue(raw["readiness_review_key"]), ReleaseVersion: stringValue(raw["release_version"]),
		Channel: stringValue(raw["channel"]), Status: stringValue(raw["status"]), ReleaseNotes: stringValue(raw["release_notes"]), ReleasedBy: stringValue(raw["released_by"]),
		CreatedAt: timestampValue(raw["created_at"]), PublishedAt: timestampValue(raw["published_at"]), UpdatedAt: timestampValue(raw["updated_at"]),
	}
	if platforms, ok := raw["platforms"].([]interface{}); ok {
		for _, item := range platforms {
			platform, ok := item.(map[string]interface{})
			if !ok {
				return nil, connect.NewError(connect.CodeInternal, errors.New("release platform record is malformed"))
			}
			view.Platforms = append(view.Platforms, &releasesv1.ReleasePlatformView{Platform: stringValue(platform["platform"]), Status: stringValue(platform["status"]), Error: stringValue(platform["error"])})
		}
	}

	if checks, ok := raw["verification_evidence"].([]interface{}); ok {
		for _, item := range checks {
			check, ok := item.(map[string]interface{})
			if !ok {
				return nil, connect.NewError(connect.CodeInternal, errors.New("release verification record is malformed"))
			}
			view.VerificationEvidence = append(view.VerificationEvidence, &releasesv1.ReleaseVerificationView{
				Platform: stringValue(check["platform"]), Channel: stringValue(check["channel"]),
				ExpectedVersion: stringValue(check["expected_version"]), ObservedVersion: stringValue(check["observed_version"]),
				Sha512Match: boolValue(check["sha512_match"]), Match: boolValue(check["match"]),
				CheckedAt: timestampValue(check["checked_at"]), Error: stringValue(check["error"]),
			})
		}
	}
	if err := decodeReceipts(raw, view); err != nil {
		return nil, err
	}
	return view, nil
}

func decodeReceipts(raw map[string]interface{}, view *releasesv1.ReleaseView) error {
	if receipts, ok := raw["recovery_receipts"].([]interface{}); ok {
		for _, item := range receipts {
			receipt, ok := item.(map[string]interface{})
			if !ok {
				return connect.NewError(connect.CodeInternal, errors.New("recovery receipt record is malformed"))
			}
			view.RecoveryReceipts = append(view.RecoveryReceipts, &releasesv1.RecoveryReceipt{
				ReleaseId: stringValue(receipt["release_id"]), CandidateId: stringValue(receipt["candidate_id"]),
				DestinationRevisionId: stringValue(receipt["destination_revision_id"]), DeploymentId: stringValue(receipt["deployment_id"]),
				Action: stringValue(receipt["action"]), Outcome: stringValue(receipt["outcome"]), Health: stringValue(receipt["health"]),
				BundleSha256: stringValue(receipt["bundle_sha256"]), ExternalReceipt: stringValue(receipt["external_receipt"]), ObservedAt: timestampValue(receipt["observed_at"]),
				DryRun: boolValue(receipt["dry_run"]), PreviewRef: stringValue(receipt["preview_ref"]), ReleaseDigest: stringValue(receipt["release_digest"]),
			})
		}
	}
	if receipts, ok := raw["publication_receipts"].([]interface{}); ok {
		for _, item := range receipts {
			receipt, ok := item.(map[string]interface{})
			if !ok {
				return connect.NewError(connect.CodeInternal, errors.New("publication receipt record is malformed"))
			}
			view.PublicationReceipts = append(view.PublicationReceipts, &releasesv1.PublicationReceipt{
				CandidateId: stringValue(receipt["candidate_id"]), DestinationRevisionId: stringValue(receipt["destination_revision_id"]),
				TargetId: stringValue(receipt["target_id"]), ArtifactDigest: stringValue(receipt["artifact_digest"]),
				DestinationObject: stringValue(receipt["destination_object"]), Producer: stringValue(receipt["producer"]),
				ExternalReceipt: stringValue(receipt["external_receipt"]), Outcome: releaseReceiptOutcomeProto(releases.ReceiptOutcome(stringValue(receipt["outcome"]))),
				ObservedAt: timestampValue(receipt["observed_at"]),
			})
		}
	}
	if receipts, ok := raw["client_update_receipts"].([]interface{}); ok {
		for _, item := range receipts {
			receipt, ok := item.(map[string]interface{})
			if !ok {
				return connect.NewError(connect.CodeInternal, errors.New("client update receipt record is malformed"))
			}
			view.ClientUpdateReceipts = append(view.ClientUpdateReceipts, &releasesv1.ClientUpdateReceipt{
				CandidateId: stringValue(receipt["candidate_id"]), PredecessorRef: stringValue(receipt["predecessor_ref"]),
				SuccessorDigest: stringValue(receipt["successor_digest"]), TargetId: stringValue(receipt["target_id"]),
				VerifiedVersion: stringValue(receipt["verified_version"]), Outcome: releaseReceiptOutcomeProto(releases.ReceiptOutcome(stringValue(receipt["outcome"]))),
				Producer: stringValue(receipt["producer"]), ExternalReceipt: stringValue(receipt["external_receipt"]), ObservedAt: timestampValue(receipt["observed_at"]),
			})
		}
	}
	return nil
}

func releaseDossier(value interface{}) (*releasesv1.ReleaseDossier, error) {
	raw, ok := value.(map[string]interface{})
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, errors.New("release dossier is malformed"))
	}
	releaseRaw, ok := raw["release"].(map[string]interface{})
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, errors.New("release dossier is missing a release"))
	}
	release, err := releaseView(releaseRaw)
	if err != nil {
		return nil, err
	}
	dossier := &releasesv1.ReleaseDossier{
		SchemaVersion: uint32Value(raw["schema_version"]), GeneratedAt: timestampValue(raw["generated_at"]), Release: release,
	}
	if healthRaw, ok := raw["health"].(map[string]interface{}); ok {
		var health releases.ReleaseHealth
		if err := decodeJSONValue(healthRaw, &health); err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("decode release health: %w", err))
		}
		dossier.Health = releaseHealthProto(health)
	} else {
		return nil, connect.NewError(connect.CodeInternal, errors.New("release dossier is missing health"))
	}

	if err := decodeDossierRecords(raw, dossier); err != nil {
		return nil, err
	}
	if missing, ok := raw["missing_proof"].([]interface{}); ok {
		for _, item := range missing {
			dossier.MissingProof = append(dossier.MissingProof, stringValue(item))
		}
	}
	return dossier, nil
}

func decodeDossierRecords(raw map[string]interface{}, dossier *releasesv1.ReleaseDossier) error {
	if candidateRaw, ok := raw["candidate"].(map[string]interface{}); ok {
		var record releases.CandidateRecord
		if err := decodeJSONValue(candidateRaw, &record); err != nil {
			return connect.NewError(connect.CodeInternal, fmt.Errorf("decode candidate record: %w", err))
		}
		candidate, err := record.Candidate.Proto()
		if err != nil {
			return connect.NewError(connect.CodeInternal, fmt.Errorf("encode candidate record: %w", err))
		}
		dossier.Candidate = &releasesv1.CandidateRecord{CandidateId: record.ID, Candidate: candidate, ArtifactManifestDigest: record.ArtifactManifestDigest, CreatedAt: timestampValue(record.CreatedAt.Format(time.RFC3339Nano))}
	}
	if destinationRaw, ok := raw["destination"].(map[string]interface{}); ok {
		var record releases.DestinationRevisionRecord
		if err := decodeJSONValue(destinationRaw, &record); err != nil {
			return connect.NewError(connect.CodeInternal, fmt.Errorf("decode destination record: %w", err))
		}
		destination, err := record.Revision.Proto()
		if err != nil {
			return connect.NewError(connect.CodeInternal, fmt.Errorf("encode destination record: %w", err))
		}
		dossier.Destination = &releasesv1.DestinationRevisionRecord{DestinationRevisionId: record.ID, Revision: destination, CreatedAt: timestampValue(record.CreatedAt.Format(time.RFC3339Nano))}
	}
	if reviewRaw, ok := raw["review"].(map[string]interface{}); ok {
		var record releases.ReviewRecord
		if err := decodeJSONValue(reviewRaw, &record); err != nil {
			return connect.NewError(connect.CodeInternal, fmt.Errorf("decode review record: %w", err))
		}
		binding, err := record.Binding.Proto()
		if err != nil {
			return connect.NewError(connect.CodeInternal, fmt.Errorf("encode review record: %w", err))
		}
		dossier.Review = &releasesv1.ReviewRecord{ReviewId: record.ID, Binding: binding, Status: record.Status, ApprovedAt: releaseTimeProto(record.ApprovedAt), RevokedAt: releaseTimeProto(record.RevokedAt), CreatedAt: releaseTimeProto(&record.CreatedAt)}
	}
	return nil
}

func releaseOperation(value interface{}) (*releasesv1.ReleaseOperation, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("encode release operation: %w", err))
	}
	var operation releases.Operation
	if err := json.Unmarshal(data, &operation); err != nil || operation.ID == "" {
		if err == nil {
			err = errors.New("operation is missing an operation_id")
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("decode release operation: %w", err))
	}
	return operation.Proto(), nil
}

func decodeJSONValue(value interface{}, target interface{}) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(encoded, target)
}

func releaseHealthProto(health releases.ReleaseHealth) *releasesv1.ReleaseHealth {
	value := &releasesv1.ReleaseHealth{ReleaseId: health.ReleaseID, Status: health.Status, ObservedAt: timestamppb.New(health.ObservedAt), PublicationVerified: health.PublicationVerified, ClientUpdatesHealthy: health.ClientUpdatesHealthy, RecoveryStanding: health.RecoveryStanding, KnownDurationsMillis: health.KnownDurationsMillis, SupportedControls: health.SupportedControls, UnsupportedControls: health.UnsupportedControls}
	for _, alert := range health.Alerts {
		value.Alerts = append(value.Alerts, &releasesv1.ReleaseAlert{Code: alert.Code, Severity: alert.Severity, Target: alert.Target, Message: alert.Message, NextAction: alert.NextAction})
	}
	return value
}

func releaseReceiptOutcomeProto(outcome releases.ReceiptOutcome) releasesv1.ReceiptOutcome {
	values := map[releases.ReceiptOutcome]releasesv1.ReceiptOutcome{
		releases.ReceiptPrepared:    releasesv1.ReceiptOutcome_RECEIPT_OUTCOME_PREPARED,
		releases.ReceiptStaged:      releasesv1.ReceiptOutcome_RECEIPT_OUTCOME_STAGED,
		releases.ReceiptPublished:   releasesv1.ReceiptOutcome_RECEIPT_OUTCOME_PUBLISHED,
		releases.ReceiptVerified:    releasesv1.ReceiptOutcome_RECEIPT_OUTCOME_VERIFIED,
		releases.ReceiptFailed:      releasesv1.ReceiptOutcome_RECEIPT_OUTCOME_FAILED,
		releases.ReceiptAmbiguous:   releasesv1.ReceiptOutcome_RECEIPT_OUTCOME_AMBIGUOUS,
		releases.ReceiptUnavailable: releasesv1.ReceiptOutcome_RECEIPT_OUTCOME_UNAVAILABLE,
		releases.ReceiptInReview:    releasesv1.ReceiptOutcome_RECEIPT_OUTCOME_IN_REVIEW,
		releases.ReceiptRefused:     releasesv1.ReceiptOutcome_RECEIPT_OUTCOME_REFUSED,
		releases.ReceiptHalted:      releasesv1.ReceiptOutcome_RECEIPT_OUTCOME_HALTED,
		releases.ReceiptWithdrawn:   releasesv1.ReceiptOutcome_RECEIPT_OUTCOME_WITHDRAWN,
		releases.ReceiptNeedsPerson: releasesv1.ReceiptOutcome_RECEIPT_OUTCOME_NEEDS_PERSON,
	}
	return values[outcome]
}

func releaseTimeProto(value *time.Time) *timestamppb.Timestamp {
	if value == nil || value.IsZero() {
		return nil
	}
	return timestamppb.New(*value)
}

func stringValue(value interface{}) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

func uint64Value(value interface{}) uint64 {
	if number, ok := value.(float64); ok && number >= 0 {
		return uint64(number)
	}
	return 0
}

func uint32Value(value interface{}) uint32 {
	if number, ok := value.(float64); ok && number >= 0 {
		return uint32(number)
	}
	return 0
}

func boolValue(value interface{}) bool {
	boolean, _ := value.(bool)
	return boolean
}

func timestampValue(value interface{}) *timestamppb.Timestamp {
	parsed, err := time.Parse(time.RFC3339Nano, stringValue(value))
	if err != nil || parsed.IsZero() {
		return nil
	}
	return timestamppb.New(parsed)
}
