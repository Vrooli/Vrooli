package readiness

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	domain "deployment-manager/readiness"
)

func (r *SQLRepository) SaveWaiver(ctx context.Context, waiver domain.ReviewWaiver) error {
	if waiver.ReviewKey == "" || waiver.CriterionID == "" || strings.TrimSpace(waiver.Actor) == "" || strings.TrimSpace(waiver.Reason) == "" || waiver.ExpiresAt.IsZero() {
		return errors.New("waiver review, criterion, actor, reason, and expiry are required")
	}
	if waiver.CreatedAt.IsZero() {
		waiver.CreatedAt = time.Now().UTC()
	}
	if !waiver.ExpiresAt.After(waiver.CreatedAt) {
		return errors.New("waiver expiry must be after creation")
	}
	p := r.placeholder
	_, err := r.db.ExecContext(ctx, fmt.Sprintf(`INSERT INTO readiness_review_waivers
		(review_key, criterion_id, actor, reason, expires_at, invalidation_trigger, created_at)
		VALUES (%s,%s,%s,%s,%s,%s,%s)
		ON CONFLICT (review_key, criterion_id) DO UPDATE SET actor=excluded.actor, reason=excluded.reason,
		expires_at=excluded.expires_at, invalidation_trigger=excluded.invalidation_trigger, created_at=excluded.created_at`, p(1), p(2), p(3), p(4), p(5), p(6), p(7)), waiver.ReviewKey, waiver.CriterionID, waiver.Actor, waiver.Reason, waiver.ExpiresAt.UTC(), nullString(waiver.Trigger), waiver.CreatedAt.UTC())
	return err
}

func (r *SQLRepository) SaveObservation(ctx context.Context, observation domain.EvidenceObservation) error {
	identity, err := observation.Identity.Canonical()
	if err != nil {
		return err
	}
	key, err := identity.Key()
	if err != nil {
		return err
	}
	evidence := observation.Evidence
	if observation.CriterionID == "" || observation.ProducerBinding == "" || evidence.Producer == "" || evidence.Reference == "" || evidence.ObservedAt.IsZero() {
		return errors.New("criterion, producer binding, producer, observation time, and evidence reference are required")
	}

	switch evidence.Status {
	case domain.SignalPassed, domain.SignalFailed, domain.SignalUnknown, domain.SignalUnavailable:
	default:
		return errors.New("producer observation status must be passed, failed, unknown, or unavailable")
	}
	p := r.placeholder
	_, err = r.db.ExecContext(ctx, fmt.Sprintf(`INSERT INTO readiness_observations
		(identity_key, criterion_id, producer_binding, producer, producer_version,
		 candidate_commit, artifact_digest, target, environment, policy_version,
		 status, observed_at, evidence_reference, detail)
		VALUES (%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s)
		ON CONFLICT (identity_key, criterion_id, producer_binding) DO UPDATE SET
		producer=excluded.producer, producer_version=excluded.producer_version,
		candidate_commit=excluded.candidate_commit, artifact_digest=excluded.artifact_digest,
		target=excluded.target, environment=excluded.environment, policy_version=excluded.policy_version,
		status=excluded.status, observed_at=excluded.observed_at,
		evidence_reference=excluded.evidence_reference, detail=excluded.detail
		WHERE excluded.observed_at > readiness_observations.observed_at
 OR (excluded.observed_at = readiness_observations.observed_at
  AND readiness_observations.status = 'passed' AND excluded.status <> 'passed')`,
		p(1), p(2), p(3), p(4), p(5), p(6), p(7), p(8), p(9), p(10), p(11), p(12), p(13), p(14)),
		key, observation.CriterionID, observation.ProducerBinding, evidence.Producer, nullString(evidence.ProducerVersion),
		identity.CandidateCommit, identity.ArtifactDigest, strings.Join(identity.Targets, ","), identity.Channel,
		identity.PolicyVersion, evidence.Status, evidence.ObservedAt.UTC(), evidence.Reference, nullString(evidence.Detail))
	return err
}

func (r *SQLRepository) FindObservation(ctx context.Context, identity domain.ReviewIdentity, criterionID, producerBinding string) (*domain.EvidenceItem, error) {
	key, err := identity.Key()
	if err != nil {
		return nil, err
	}
	var item domain.EvidenceItem
	err = r.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT criterion_id, status, producer,
		COALESCE(producer_version, ''), candidate_commit, artifact_digest, target,
		environment, policy_version, observed_at, evidence_reference, COALESCE(detail, '')
		FROM readiness_observations WHERE identity_key = %s AND criterion_id = %s
		AND producer_binding = %s`, r.placeholder(1), r.placeholder(2), r.placeholder(3)), key, criterionID, producerBinding).Scan(
		&item.CriterionID, &item.Status, &item.Producer, &item.ProducerVersion,
		&item.CandidateCommit, &item.ArtifactDigest, &item.Target, &item.Environment,
		&item.PolicyVersion, &item.ObservedAt, &item.Reference, &item.Detail)
	if err != nil {
		return nil, err
	}
	item.Applicability = "applicable"
	return &item, nil
}
