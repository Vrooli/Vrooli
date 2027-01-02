package readiness

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	domain "deployment-manager/readiness"

	"github.com/google/uuid"
)

func (r *SQLRepository) ListEvaluation(ctx context.Context, key string) ([]domain.EvidenceItem, []domain.ReviewFinding, error) {
	if r == nil || r.db == nil {
		return nil, nil, errors.New("readiness repository is not configured")
	}

	evidence, err := r.listEvidence(ctx, key)
	if err != nil {
		return nil, nil, err
	}
	findings, err := r.listFindings(ctx, key)
	if err != nil {
		return nil, nil, err
	}
	return evidence, findings, nil
}

func (r *SQLRepository) listEvidence(ctx context.Context, key string) ([]domain.EvidenceItem, error) {
	p := r.placeholder
	evidenceRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`SELECT review_key, criterion_id, status,
		applicability, COALESCE(applicability_reason, ''), producer, COALESCE(producer_version, ''),
		candidate_commit, artifact_digest, target, environment, policy_version, observed_at,
		evidence_reference, COALESCE(detail, '') FROM readiness_evidence
		WHERE review_key = %s ORDER BY criterion_id`, p(1)), key)
	if err != nil {
		return nil, err
	}
	defer evidenceRows.Close()
	var evidence []domain.EvidenceItem
	for evidenceRows.Next() {
		var item domain.EvidenceItem
		if err := evidenceRows.Scan(&item.ReviewKey, &item.CriterionID, &item.Status, &item.Applicability,
			&item.ApplicabilityReason, &item.Producer, &item.ProducerVersion, &item.CandidateCommit,
			&item.ArtifactDigest, &item.Target, &item.Environment, &item.PolicyVersion, &item.ObservedAt,
			&item.Reference, &item.Detail); err != nil {
			return nil, err
		}
		evidence = append(evidence, item)
	}

	return evidence, evidenceRows.Err()
}

func (r *SQLRepository) listFindings(ctx context.Context, key string) ([]domain.ReviewFinding, error) {
	p := r.placeholder
	findingRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`SELECT review_key, criterion_id, severity,
		status, message FROM readiness_findings WHERE review_key = %s ORDER BY criterion_id`, p(1)), key)
	if err != nil {
		return nil, err
	}
	defer findingRows.Close()
	var findings []domain.ReviewFinding
	for findingRows.Next() {
		var finding domain.ReviewFinding
		if err := findingRows.Scan(&finding.ReviewKey, &finding.CriterionID, &finding.Severity, &finding.Status, &finding.Message); err != nil {
			return nil, err
		}
		findings = append(findings, finding)
	}

	return findings, findingRows.Err()
}

func (r *SQLRepository) ListActiveWaivers(ctx context.Context, key string, now time.Time) ([]domain.ReviewWaiver, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("readiness repository is not configured")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`SELECT review_key, criterion_id, actor, reason,
		expires_at, COALESCE(invalidation_trigger, ''), created_at FROM readiness_review_waivers
		WHERE review_key = %s AND expires_at > %s ORDER BY criterion_id`, r.placeholder(1), r.placeholder(2)), key, now.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []domain.ReviewWaiver
	for rows.Next() {
		var waiver domain.ReviewWaiver
		if err := rows.Scan(&waiver.ReviewKey, &waiver.CriterionID, &waiver.Actor, &waiver.Reason, &waiver.ExpiresAt, &waiver.Trigger, &waiver.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, waiver)
	}
	return result, rows.Err()
}

func (r *SQLRepository) ListWaivers(ctx context.Context, key string, limit int) ([]domain.ReviewWaiver, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	query := `SELECT review_key, criterion_id, actor, reason, expires_at, COALESCE(invalidation_trigger, ''), created_at FROM readiness_review_waivers`
	args := []any{}
	if strings.TrimSpace(key) != "" {
		query += fmt.Sprintf(" WHERE review_key = %s", r.placeholder(1))
		args = append(args, key)
	}
	query += fmt.Sprintf(" ORDER BY created_at DESC LIMIT %s", r.placeholder(len(args)+1))
	args = append(args, limit)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []domain.ReviewWaiver
	for rows.Next() {
		var waiver domain.ReviewWaiver
		if err := rows.Scan(&waiver.ReviewKey, &waiver.CriterionID, &waiver.Actor, &waiver.Reason, &waiver.ExpiresAt, &waiver.Trigger, &waiver.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, waiver)
	}
	return result, rows.Err()
}

func (r *SQLRepository) ReplaceEvaluation(ctx context.Context, review domain.Review, evidence []domain.EvidenceItem, findings []domain.ReviewFinding, status domain.ReviewStatus) error {
	if r == nil || r.db == nil {
		return errors.New("readiness repository is not configured")
	}
	key, expected := review.Key, review.Status
	if err := review.ApplyEvaluationStatus(status); err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	p := r.placeholder

	if err := r.archiveEvaluation(ctx, tx, key); err != nil {
		return err
	}
	if err := r.insertEvidence(ctx, tx, key, evidence); err != nil {
		return err
	}
	if err := r.insertFindings(ctx, tx, key, findings); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE readiness_reviews SET status = %s,
		comparison_mode = %s, predecessor_release_id = %s, predecessor_commit = %s, predecessor_artifact_digest = %s,
		goal_closed_at = NULL, approved_at = NULL, approved_by = NULL, updated_at = %s
		WHERE review_key = %s AND status = %s`, p(1), p(2), p(3), p(4), p(5), p(6), p(7), p(8)),
		review.Status, review.ComparisonMode, nullString(review.PredecessorReleaseID), nullString(review.PredecessorCommit),
		nullString(review.PredecessorArtifactDigest), time.Now().UTC(), key, expected)
	if err != nil {
		return err
	}
	rows, _ := result.RowsAffected()
	if rows != 1 {
		return domain.ErrReviewStatusConflict{ReviewKey: key, Expected: expected}
	}
	return tx.Commit()
}

func (r *SQLRepository) archiveEvaluation(ctx context.Context, tx *sql.Tx, key string) error {
	p := r.placeholder
	revisionID := uuid.NewString()
	replacedAt := time.Now().UTC()
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`INSERT INTO readiness_evidence_history
		(revision_id, review_key, criterion_id, status, applicability, applicability_reason,
		 producer, producer_version, candidate_commit, artifact_digest, target, environment,
		 policy_version, observed_at, evidence_reference, detail, replaced_at)
		SELECT %s, review_key, criterion_id, status, applicability, applicability_reason,
		 producer, producer_version, candidate_commit, artifact_digest, target, environment,
		 policy_version, observed_at, evidence_reference, detail, %s
		FROM readiness_evidence WHERE review_key = %s`, p(1), p(2), p(3)), revisionID, replacedAt, key); err != nil {
		return fmt.Errorf("archive readiness evidence: %w", err)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM readiness_evidence WHERE review_key = %s", p(1)), key); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM readiness_findings WHERE review_key = %s", p(1)), key); err != nil {
		return err
	}
	return nil
}

func evidenceMatches(item domain.EvidenceItem, key string) bool {
	return item.ReviewKey == key && item.CriterionID != "" && item.CandidateCommit != "" && item.ArtifactDigest != "" && item.Target != "" && item.Environment != "" && item.PolicyVersion > 0
}

func (r *SQLRepository) insertEvidence(ctx context.Context, tx *sql.Tx, key string, evidence []domain.EvidenceItem) error {
	p := r.placeholder
	for _, item := range evidence {
		if !evidenceMatches(item, key) || item.Producer == "" || item.ObservedAt.IsZero() || item.Reference == "" {
			return errors.New("evidence identity, attribution, observation, and reference are required")
		}
		if item.Applicability == "not_applicable" && item.ApplicabilityReason == "" {
			return errors.New("not_applicable evidence requires an attributable reason")
		}
		_, err := tx.ExecContext(ctx, fmt.Sprintf(`INSERT INTO readiness_evidence
			(review_key, criterion_id, status, applicability, applicability_reason, producer,
			 producer_version, candidate_commit, artifact_digest, target, environment,
			 policy_version, observed_at, evidence_reference, detail)
			VALUES (%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s)`, p(1), p(2), p(3), p(4), p(5), p(6), p(7), p(8), p(9), p(10), p(11), p(12), p(13), p(14), p(15)),
			key, item.CriterionID, item.Status, item.Applicability, nullString(item.ApplicabilityReason), item.Producer,
			nullString(item.ProducerVersion), item.CandidateCommit, item.ArtifactDigest, item.Target, item.Environment,
			item.PolicyVersion, item.ObservedAt.UTC(), item.Reference, nullString(item.Detail))
		if err != nil {
			return fmt.Errorf("insert readiness evidence: %w", err)
		}
	}
	return nil
}

func (r *SQLRepository) insertFindings(ctx context.Context, tx *sql.Tx, key string, findings []domain.ReviewFinding) error {
	p := r.placeholder
	for _, finding := range findings {
		if finding.ReviewKey != key || finding.CriterionID == "" || finding.Severity == "" || finding.Message == "" {
			return errors.New("finding identity, severity, and message are required")
		}
		_, err := tx.ExecContext(ctx, fmt.Sprintf(`INSERT INTO readiness_findings
			(review_key, criterion_id, severity, status, message) VALUES (%s,%s,%s,%s,%s)`, p(1), p(2), p(3), p(4), p(5)), key, finding.CriterionID, finding.Severity, finding.Status, finding.Message)
		if err != nil {
			return fmt.Errorf("insert readiness finding: %w", err)
		}
	}
	return nil
}
