package readiness

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	ledger "deployment-manager/internal/releases"

	domain "deployment-manager/readiness"
	"deployment-manager/shared"
)

func (r *SQLRepository) SetGoal(ctx context.Context, key, goal string) error {
	if strings.TrimSpace(goal) == "" {
		return errors.New("goal reference is required")
	}
	return r.updateOne(ctx, `UPDATE readiness_reviews SET goal_ref = %s, updated_at = %s WHERE review_key = %s`, goal, time.Now().UTC(), key)
}

func (r *SQLRepository) RecordGoalClosure(ctx context.Context, key string, at time.Time) error {
	if at.IsZero() {
		return errors.New("goal closure time is required")
	}
	return r.updateOne(ctx, `UPDATE readiness_reviews SET goal_closed_at = %s, updated_at = %s WHERE review_key = %s AND goal_ref IS NOT NULL`, at.UTC(), time.Now().UTC(), key)
}

func (r *SQLRepository) Approve(ctx context.Context, key string, identity domain.ReviewIdentity, actor string, at time.Time) error {
	if strings.TrimSpace(actor) == "" || at.IsZero() {
		return errors.New("approval actor and time are required")
	}
	expected, err := identity.Key()
	if err != nil {
		return err
	}
	if expected != key {
		return errors.New("approval identity does not match review key")
	}
	if !domain.CanTransitionReviewStatus(domain.ReviewAgentReview, domain.ReviewApproved) {
		return domain.ErrInvalidReviewTransition{From: domain.ReviewAgentReview, To: domain.ReviewApproved}
	}
	// Preparation only creates an independent goal for findings. A first
	// evaluation with no findings must still cover every active criterion.
	// The handler revalidates freshness, identity and policy before this write.
	policy := domain.DefaultChecklist()
	p := r.placeholder
	result, err := r.db.ExecContext(ctx, fmt.Sprintf(`UPDATE readiness_reviews SET status = %s,
        approved_at = %s, approved_by = %s, updated_at = %s
        WHERE review_key = %s AND status = %s AND (
          (goal_ref IS NOT NULL AND goal_closed_at IS NOT NULL) OR (
           goal_ref IS NULL AND policy_version = %s AND
           NOT EXISTS(SELECT 1 FROM readiness_findings f WHERE f.review_key=readiness_reviews.review_key) AND
           NOT EXISTS(SELECT 1 FROM readiness_evidence e WHERE e.review_key=readiness_reviews.review_key AND e.status NOT IN ('passed','not_applicable')) AND
           (SELECT COUNT(DISTINCT e.criterion_id) FROM readiness_evidence e WHERE e.review_key=readiness_reviews.review_key) = %s
          )
        )`, p(1), p(2), p(3), p(4), p(5), p(6), p(7), p(8)), domain.ReviewApproved, at.UTC(), actor, time.Now().UTC(), key, domain.ReviewAgentReview, policy.Version, len(policy.Items))
	if err != nil {
		return err
	}
	rows, _ := result.RowsAffected()
	if rows != 1 {
		return errors.New("review is not eligible for exact-identity approval")
	}
	return nil
}

func (r *SQLRepository) MarkPromoted(ctx context.Context, key string, at time.Time) error {
	if at.IsZero() {
		return errors.New("promotion time is required")
	}
	if !domain.CanTransitionReviewStatus(domain.ReviewApproved, domain.ReviewPromoted) || !domain.CanTransitionReviewStatus(domain.ReviewPromoted, domain.ReviewSuperseded) {
		return domain.ErrInvalidReviewTransition{From: domain.ReviewApproved, To: domain.ReviewPromoted}
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	p := r.placeholder
	result, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE readiness_reviews SET status = %s,
		updated_at = %s WHERE review_key = %s AND status = %s`, p(1), p(2), p(3), p(4)),
		domain.ReviewPromoted, at.UTC(), key, domain.ReviewApproved)
	if err != nil {
		return err
	}
	rows, _ := result.RowsAffected()
	if rows != 1 {
		return domain.ErrReviewStatusConflict{ReviewKey: key, Expected: domain.ReviewApproved}
	}
	_, err = tx.ExecContext(ctx, fmt.Sprintf(`WITH `+ledger.ReviewScopes+`
        UPDATE readiness_reviews SET status = %s, updated_at = %s
        WHERE status = %s AND review_key <> %s AND review_key IN (
           SELECT review_key FROM review_scopes
           WHERE (scenario, profile_id, channel, targets_json, scope) =
             (SELECT scenario, profile_id, channel, targets_json, scope FROM review_scopes WHERE review_key = %s))`,
		p(1), p(2), p(3), p(4), p(5)), domain.ReviewSuperseded, at.UTC(), domain.ReviewPromoted, key, key)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLRepository) SaveHumanCheck(ctx context.Context, check domain.HumanCheck) error {
	if check.ReviewKey == "" || check.CriterionID == "" || check.Actor == "" || check.EvidenceReference == "" || check.ReviewedAt.IsZero() {
		return errors.New("human check review, criterion, actor, evidence reference, and review time are required")
	}
	if check.Verdict != "passed" && check.Verdict != "failed" {
		return errors.New("human check verdict must be passed or failed")
	}
	// A judgement belongs to an outstanding independent check on the
	// current review. A stale screen cannot rewrite a completed release.
	p := r.placeholder
	result, err := r.db.ExecContext(ctx, fmt.Sprintf(`INSERT INTO readiness_human_checks
        (review_key,criterion_id,verdict,actor,evidence_reference,reviewed_at)
        SELECT r.review_key,e.criterion_id,%s,%s,%s,%s
        FROM readiness_reviews r JOIN readiness_evidence e ON e.review_key=r.review_key
        WHERE r.review_key=%s AND e.criterion_id=%s AND e.status='unknown'
          AND r.status IN ('agent_review','blocked') AND r.policy_version=%s
        ON CONFLICT(review_key,criterion_id) DO UPDATE SET verdict=excluded.verdict,
        actor=excluded.actor, evidence_reference=excluded.evidence_reference,
        reviewed_at=excluded.reviewed_at WHERE excluded.reviewed_at > readiness_human_checks.reviewed_at`,
		p(1), p(2), p(3), p(4), p(5), p(6), p(7)), check.Verdict, check.Actor, check.EvidenceReference, check.ReviewedAt.UTC(),
		check.ReviewKey, check.CriterionID, domain.DefaultChecklist().Version)
	if err != nil {
		return err
	}
	if rows, _ := result.RowsAffected(); rows != 1 {
		return errors.New("this check is no longer pending or has a newer result. Refresh the review")
	}
	return nil
}

func (r *SQLRepository) ListHumanChecks(ctx context.Context, key string) ([]domain.HumanCheck, error) {
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`SELECT review_key, criterion_id, verdict,
		actor, evidence_reference, reviewed_at FROM readiness_human_checks
		WHERE review_key = %s ORDER BY criterion_id`, r.placeholder(1)), key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var checks []domain.HumanCheck
	for rows.Next() {
		var check domain.HumanCheck
		if err := rows.Scan(&check.ReviewKey, &check.CriterionID, &check.Verdict, &check.Actor, &check.EvidenceReference, &check.ReviewedAt); err != nil {
			return nil, err
		}
		checks = append(checks, check)
	}
	return checks, rows.Err()
}

func (r *SQLRepository) updateOne(ctx context.Context, query string, args ...any) error {
	p := r.placeholder
	query = fmt.Sprintf(query, p(1), p(2), p(3))
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	rows, _ := result.RowsAffected()
	if rows != 1 {
		return sql.ErrNoRows
	}
	return nil
}

func nullString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

type SQLRepository struct {
	db          shared.RoutedDBTX
	placeholder func(int) string
}

func NewSQLRepository(db shared.RoutedDBTX, dialect string) *SQLRepository {
	p := func(i int) string { return fmt.Sprintf("$%d", i) }
	if strings.EqualFold(dialect, "sqlite") {
		p = func(int) string { return "?" }
	}
	return &SQLRepository{db: db, placeholder: p}
}

func (r *SQLRepository) CreateOrGet(ctx context.Context, review *domain.Review) (bool, error) {
	if r == nil || r.db == nil {
		return false, errors.New("readiness repository is not configured")
	}

	if err := prepareReview(review); err != nil {
		return false, err
	}
	return r.insertReview(ctx, review)
}

func prepareReview(review *domain.Review) error {
	if review == nil {
		return errors.New("review is required")
	}
	identity, err := review.Identity.Canonical()
	if err != nil {
		return err
	}
	key, err := identity.Key()
	if err != nil {
		return err
	}
	if review.Key != "" && review.Key != key {
		return errors.New("review key does not match identity")
	}
	review.Key, review.Identity = key, identity
	if review.Status == "" {
		review.Status = domain.ReviewCollecting
	}
	if review.Status != domain.ReviewCollecting {
		return domain.ErrInvalidReviewStatus{Status: review.Status}
	}
	if review.ComparisonMode == "" {
		review.ComparisonMode = domain.ComparisonUnavailable
	}
	return nil
}

func (r *SQLRepository) insertReview(ctx context.Context, review *domain.Review) (bool, error) {
	identity, key := review.Identity, review.Key
	targets, err := json.Marshal(identity.Targets)
	if err != nil {
		return false, err
	}
	now := time.Now().UTC()
	p := r.placeholder
	result, err := r.db.ExecContext(ctx, fmt.Sprintf(`INSERT INTO readiness_reviews
		(review_key, scenario, profile_id, candidate_commit, artifact_digest, targets_json,
		 channel, policy_version, status, comparison_mode, predecessor_release_id,
		 predecessor_commit, predecessor_artifact_digest, created_at, updated_at)
		VALUES (%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s)
		ON CONFLICT (review_key) DO NOTHING`, p(1), p(2), p(3), p(4), p(5), p(6), p(7), p(8), p(9), p(10), p(11), p(12), p(13), p(14), p(15)),
		key, identity.Scenario, identity.ProfileID, identity.CandidateCommit, identity.ArtifactDigest, string(targets),
		identity.Channel, identity.PolicyVersion, review.Status, review.ComparisonMode,
		nullString(review.PredecessorReleaseID), nullString(review.PredecessorCommit), nullString(review.PredecessorArtifactDigest), now, now)
	if err != nil {
		return false, fmt.Errorf("insert readiness review: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if rows == 0 {
		existing, err := r.Get(ctx, key)
		if err != nil {
			return false, err
		}
		if !reflect.DeepEqual(existing.Identity, identity) {
			return false, errors.New("stored review identity does not match deterministic key")
		}
		*review = *existing
		return true, nil
	}
	if err := r.saveReleaseBinding(ctx, key, identity); err != nil {
		return false, err
	}
	review.CreatedAt, review.UpdatedAt = now, now
	return false, nil
}

const reviewSelect = `SELECT r.review_key, r.scenario, r.profile_id, r.candidate_commit,
 r.artifact_digest, r.targets_json, r.channel, r.policy_version, r.status, r.comparison_mode,
 r.predecessor_release_id, r.predecessor_commit, r.predecessor_artifact_digest, r.goal_ref,
 r.goal_closed_at, r.approved_at, r.approved_by, r.created_at, r.updated_at,
 COALESCE(b.candidate_id,''), COALESCE(b.destination_revision_id,''), COALESCE(b.authorization_epoch,0)
 FROM readiness_reviews AS r LEFT JOIN readiness_review_release_bindings AS b ON b.review_key = r.review_key`

func (r *SQLRepository) Get(ctx context.Context, key string) (*domain.Review, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("readiness repository is not configured")
	}
	return scanReview(r.db.QueryRowContext(ctx, reviewSelect+" WHERE r.review_key = "+r.placeholder(1), key))
}

// LatestForCommit chooses the newest review regardless of its outcome.
// An older approved review cannot silently select a different candidate.
func (r *SQLRepository) LatestForCommit(ctx context.Context, profileID, commit string) (*domain.Review, error) {
	return scanReview(r.db.QueryRowContext(ctx, reviewSelect+" WHERE r.profile_id="+r.placeholder(1)+" AND r.candidate_commit="+r.placeholder(2)+" ORDER BY r.created_at DESC,r.review_key DESC LIMIT 1", profileID, commit))
}

func scanReview(row interface{ Scan(...any) error }) (*domain.Review, error) {
	var review domain.Review
	var targets string
	var predRelease, predCommit, predArtifact, goal, approvedBy sql.NullString
	var goalClosed, approved sql.NullTime
	err := row.Scan(
		&review.Key, &review.Identity.Scenario, &review.Identity.ProfileID, &review.Identity.CandidateCommit,
		&review.Identity.ArtifactDigest, &targets, &review.Identity.Channel, &review.Identity.PolicyVersion,
		&review.Status, &review.ComparisonMode, &predRelease, &predCommit, &predArtifact, &goal,
		&goalClosed, &approved, &approvedBy, &review.CreatedAt, &review.UpdatedAt,
		&review.Identity.CandidateID, &review.Identity.DestinationRevisionID, &review.Identity.AuthorizationEpoch)
	if err != nil {
		return nil, err
	}
	if !domain.ValidReviewStatus(review.Status) {
		return nil, domain.ErrInvalidReviewStatus{Status: review.Status}
	}
	if err := json.Unmarshal([]byte(targets), &review.Identity.Targets); err != nil {
		return nil, fmt.Errorf("decode review targets: %w", err)
	}
	review.PredecessorReleaseID, review.PredecessorCommit, review.PredecessorArtifactDigest = predRelease.String, predCommit.String, predArtifact.String
	review.GoalRef, review.ApprovedBy = goal.String, approvedBy.String
	if goalClosed.Valid {
		value := goalClosed.Time
		review.GoalClosedAt = &value
	}
	if approved.Valid {
		value := approved.Time
		review.ApprovedAt = &value
	}
	return &review, nil
}

func (r *SQLRepository) saveReleaseBinding(ctx context.Context, key string, identity domain.ReviewIdentity) error {
	if identity.CandidateID == "" {
		return nil
	}
	p := r.placeholder
	_, err := r.db.ExecContext(ctx, fmt.Sprintf(`INSERT INTO readiness_review_release_bindings
		(review_key, candidate_id, destination_revision_id, authorization_epoch, created_at)
		VALUES (%s,%s,%s,%s,%s) ON CONFLICT (review_key) DO NOTHING`, p(1), p(2), p(3), p(4), p(5)),
		key, identity.CandidateID, identity.DestinationRevisionID, identity.AuthorizationEpoch, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("store readiness release binding: %w", err)
	}
	var candidateID, destinationID string
	var epoch uint64
	if err := r.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT candidate_id, destination_revision_id, authorization_epoch
		FROM readiness_review_release_bindings WHERE review_key = %s`, p(1)), key).Scan(&candidateID, &destinationID, &epoch); err != nil {
		return fmt.Errorf("read readiness release binding: %w", err)
	}
	if candidateID != identity.CandidateID || destinationID != identity.DestinationRevisionID || epoch != identity.AuthorizationEpoch {
		return errors.New("stored readiness release binding does not match deterministic review identity")
	}
	return nil
}

func (r *SQLRepository) ListReviews(ctx context.Context, filter domain.ReviewQuery) ([]domain.Review, error) {
	query := reviewSelect
	var args []any
	var conditions []string
	bind := func(value any) string {
		args = append(args, value)
		return r.placeholder(len(args))
	}
	if filter.Scenario != "" {
		conditions = append(conditions, "r.scenario = "+bind(filter.Scenario))
	}
	if filter.ProfileID != "" {
		conditions = append(conditions, "r.profile_id = "+bind(filter.ProfileID))
	}
	if filter.Status != "" {
		conditions = append(conditions, "r.status = "+bind(filter.Status))
	}
	if filter.After != "" {
		conditions = append(conditions, "(r.created_at, r.review_key) < (SELECT created_at, review_key FROM readiness_reviews WHERE review_key = "+bind(filter.After)+")")
	}
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	if filter.Limit < 1 || filter.Limit > 501 {
		filter.Limit = 100
	}
	query += " ORDER BY r.created_at DESC, r.review_key DESC LIMIT " + bind(filter.Limit)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []domain.Review
	for rows.Next() {
		review, err := scanReview(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, *review)
	}
	return result, rows.Err()
}
