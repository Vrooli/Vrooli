package releases

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"deployment-manager/shared"
)

// SQLRepository implements Repository with PostgreSQL.
type SQLRepository struct {
	db shared.RoutedDBTX
}

// NewSQLRepository creates a new SQL-backed release repository.
func NewSQLRepository(db shared.RoutedDBTX) *SQLRepository {
	return &SQLRepository{db: db}
}

// Insert creates a release row with per-platform rows in one transaction.
func (r *SQLRepository) Insert(ctx context.Context, release *Release) error {
	if err := prepareInsert(release); err != nil {
		return err
	}
	if err := r.validateInsertIdentity(ctx, release); err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // rollback is best-effort after the transaction has completed

	now := time.Now().UTC()
	release.CreatedAt = now
	release.UpdatedAt = now

	_, err = tx.ExecContext(ctx, `
		INSERT INTO releases
			(id, profile_id, deployment_id, profile_version, git_commit_hash,
			 artifact_digest, candidate_id, destination_revision_id, authorization_epoch, idempotency_key,
			 readiness_review_key, release_version, channel, status, release_notes, released_by,
			 promoted_from_release_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $18)
	`,
		release.ID, release.ProfileID, nullString(release.DeploymentID),
		nullIntPtr(release.ProfileVersion), release.GitCommitHash,
		nullString(release.ArtifactDigest), nullString(release.CandidateID), nullString(release.DestinationRevisionID), release.AuthorizationEpoch,
		nullString(release.IdempotencyKey), nullString(release.ReadinessReviewKey), release.ReleaseVersion, release.Channel, release.Status,
		nullString(release.ReleaseNotes), nullString(release.ReleasedBy), nullString(release.PromotedFromReleaseID), now,
	)
	if err != nil {
		return fmt.Errorf("insert release: %w", err)
	}

	for _, p := range release.Platforms {
		status := p.Status
		if status == "" {
			status = PlatformStatusPending
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO release_platforms (release_id, platform, status, approval_id)
			VALUES ($1, $2, $3, $4)
		`, release.ID, p.Platform, status, nullString(p.ApprovalID)); err != nil {
			return fmt.Errorf("insert release_platforms(%s): %w", p.Platform, err)
		}
	}

	return tx.Commit()
}

// Get fetches a release plus its platform rows.
func (r *SQLRepository) Get(ctx context.Context, releaseID string) (*Release, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, profile_id, deployment_id, profile_version, git_commit_hash, artifact_digest, candidate_id, destination_revision_id, authorization_epoch, idempotency_key, readiness_review_key,
		       release_version, channel, status, release_notes, released_by,
		       promoted_from_release_id, readiness_goal_ref, approved_at_commit,
		       verification_evidence, created_at,
		       published_at, updated_at
		FROM releases
		WHERE id = $1
	`, releaseID)

	rel, err := scanRelease(row)
	if err != nil {
		return nil, err
	}

	platforms, err := r.listPlatforms(ctx, releaseID)
	if err != nil {
		return nil, fmt.Errorf("list platforms: %w", err)
	}
	rel.Platforms = platforms
	return rel, nil
}

// GetByIdempotencyKey returns the durable lifecycle record for a repeated
// request, if one exists. A missing key is a normal cache miss.
func (r *SQLRepository) GetByIdempotencyKey(ctx context.Context, profileID, key string) (*Release, error) {
	if strings.TrimSpace(key) == "" {
		return nil, nil
	}
	row := r.db.QueryRowContext(ctx, `
		SELECT id, profile_id, deployment_id, profile_version, git_commit_hash, artifact_digest, candidate_id, destination_revision_id, authorization_epoch, idempotency_key, readiness_review_key,
		       release_version, channel, status, release_notes, released_by,
		       promoted_from_release_id, readiness_goal_ref, approved_at_commit,
		       verification_evidence, created_at, published_at, updated_at
		FROM releases
		WHERE profile_id = $1 AND idempotency_key = $2
		LIMIT 1
	`, profileID, key)
	rel, err := scanRelease(row)
	if err != nil && strings.Contains(err.Error(), "release not found") {
		return nil, nil
	}
	return rel, err
}

// ListByProfile returns recent releases for a profile (newest first).
func (r *SQLRepository) ListByProfile(ctx context.Context, profileID string, limit int) ([]*Release, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, profile_id, deployment_id, profile_version, git_commit_hash, artifact_digest, candidate_id, destination_revision_id, authorization_epoch, idempotency_key, readiness_review_key,
		       release_version, channel, status, release_notes, released_by,
		       promoted_from_release_id, readiness_goal_ref, approved_at_commit,
		       verification_evidence, created_at,
		       published_at, updated_at
		FROM releases
		WHERE profile_id = $1
		ORDER BY created_at DESC
		LIMIT $2
	`, profileID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*Release
	for rows.Next() {
		rel, err := scanReleaseRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Attach platform rows per release (small N; OK to loop).
	for _, rel := range out {
		platforms, err := r.listPlatforms(ctx, rel.ID)
		if err != nil {
			return nil, err
		}
		rel.Platforms = platforms
	}
	return out, nil
}

// UpdateStatus transitions the release status, stamping published_at on terminal success.
func (r *SQLRepository) UpdateStatus(ctx context.Context, releaseID, status string) error {
	var current string
	if err := r.db.QueryRowContext(ctx, `SELECT status FROM releases WHERE id = $1`, releaseID).Scan(&current); err != nil {
		return fmt.Errorf("load release status: %w", err)
	}
	if err := ReleaseStatus(current).ValidateTransition(ReleaseStatus(status)); err != nil {
		return err
	}
	now := time.Now().UTC()
	set := `status = $2, updated_at = $3`
	if status == StatusPublished {
		set += `, published_at = COALESCE(published_at, $3)`
	}
	query := fmt.Sprintf(`UPDATE releases SET %s WHERE id = $1 AND status = $4`, set)
	args := []interface{}{releaseID, status, now, current}
	if lease, ok := operationLeaseFromContext(ctx); ok {
		query = fmt.Sprintf(`UPDATE releases SET %s WHERE id = $1 AND status = $4 AND EXISTS (
			SELECT 1 FROM release_operations o
			JOIN release_operation_leases l ON l.operation_id = o.id
			WHERE o.release_id = releases.id AND l.operation_id = $5 AND l.owner = $6 AND l.fence = $7 AND l.lease_until > CURRENT_TIMESTAMP
		)`, set)
		args = append(args, lease.OperationID, lease.Owner, lease.Fence)
	}
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return fmt.Errorf("release %q status changed from %q before transition", releaseID, current)
	}
	return nil
}

// SetDeploymentID records the exact owner deployment identity only after the
// owner has returned a validated receipt. Operation workers use the same
// fencing predicate as other release writes.
func (r *SQLRepository) SetDeploymentID(ctx context.Context, releaseID, deploymentID string) error {
	if strings.TrimSpace(releaseID) == "" || strings.TrimSpace(deploymentID) == "" {
		return fmt.Errorf("release and deployment identities are required")
	}
	if lease, ok := operationLeaseFromContext(ctx); ok {
		_, err := r.db.ExecContext(ctx, `
			UPDATE releases
			SET deployment_id = $2, updated_at = CURRENT_TIMESTAMP
			WHERE id = $1 AND EXISTS (
				SELECT 1 FROM release_operations o
				JOIN release_operation_leases l ON l.operation_id = o.id
				WHERE o.release_id = releases.id AND l.operation_id = $3 AND l.owner = $4 AND l.fence = $5 AND l.lease_until > CURRENT_TIMESTAMP
			)
		`, releaseID, deploymentID, lease.OperationID, lease.Owner, lease.Fence)
		return err
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE releases SET deployment_id = $2, updated_at = CURRENT_TIMESTAMP WHERE id = $1
	`, releaseID, deploymentID)
	return err
}

// SetVerificationEvidence persists the per-platform verify outcomes as JSON.
func (r *SQLRepository) SetVerificationEvidence(ctx context.Context, releaseID string, items []VerificationItem) error {
	data, err := json.Marshal(items)
	if err != nil {
		return err
	}
	if lease, ok := operationLeaseFromContext(ctx); ok {
		_, err = r.db.ExecContext(ctx, `
			UPDATE releases SET verification_evidence = $2, updated_at = CURRENT_TIMESTAMP
			WHERE id = $1 AND EXISTS (
				SELECT 1 FROM release_operations o
				JOIN release_operation_leases l ON l.operation_id = o.id
				WHERE o.release_id = releases.id AND l.operation_id = $3 AND l.owner = $4 AND l.fence = $5 AND l.lease_until > CURRENT_TIMESTAMP
			)
		`, releaseID, data, lease.OperationID, lease.Owner, lease.Fence)
		return err
	}
	_, err = r.db.ExecContext(ctx, `
		UPDATE releases SET verification_evidence = $2, updated_at = CURRENT_TIMESTAMP WHERE id = $1
	`, releaseID, data)
	return err
}

// MarkSuperseded marks prior published releases for the same profile+channel
// as superseded so that only one release is current per (profile, channel).
func (r *SQLRepository) MarkSuperseded(ctx context.Context, profileID, channel, exceptReleaseID string) error {
	if err := ReleaseStatus(StatusPublished).ValidateTransition(ReleaseStatus(StatusSuperseded)); err != nil {
		return err
	}
	if lease, ok := operationLeaseFromContext(ctx); ok {
		_, err := r.db.ExecContext(ctx, `
			UPDATE releases
			SET status = $4, updated_at = CURRENT_TIMESTAMP
			WHERE profile_id = $1 AND channel = $2 AND id <> $3 AND status = $5 AND EXISTS (
				SELECT 1 FROM release_operations o
				JOIN release_operation_leases l ON l.operation_id = o.id
				WHERE o.release_id = $3 AND l.operation_id = $6 AND l.owner = $7 AND l.fence = $8 AND l.lease_until > CURRENT_TIMESTAMP
			)
		`, profileID, channel, exceptReleaseID, StatusSuperseded, StatusPublished, lease.OperationID, lease.Owner, lease.Fence)
		return err
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE releases
		SET status = $4, updated_at = CURRENT_TIMESTAMP
		WHERE profile_id = $1 AND channel = $2 AND id <> $3 AND status = $5
	`, profileID, channel, exceptReleaseID, StatusSuperseded, StatusPublished)
	return err
}

// AcquireProfileLock takes a durable profile-scoped lock. The lock row is
// portable across SQLite and PostgreSQL and remains held until release is
// called, so request cancellation cannot silently abandon ownership.
func (r *SQLRepository) AcquireProfileLock(ctx context.Context, profileID string) (bool, func(), error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, nil, err
	}
	result, err := tx.ExecContext(ctx, `
		INSERT INTO release_profile_locks (profile_id, acquired_at)
		VALUES ($1, CURRENT_TIMESTAMP)
		ON CONFLICT (profile_id) DO NOTHING
	`, profileID)
	if err != nil {
		_ = tx.Rollback()
		return false, nil, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		_ = tx.Rollback()
		return false, nil, err
	}
	if rows == 0 {
		_ = tx.Rollback()
		return false, func() {}, nil
	}
	if err := tx.Commit(); err != nil {
		return false, nil, err
	}
	release := func() {
		_, _ = r.db.ExecContext(context.WithoutCancel(ctx),
			`DELETE FROM release_profile_locks WHERE profile_id = $1`, profileID)
	}
	return true, release, nil
}

type rowScanner interface {
	Scan(dest ...interface{}) error
}

func scanRelease(row *sql.Row) (*Release, error) {
	rel, err := scanReleaseFields(row)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("release not found")
	}
	return rel, err
}

func scanReleaseRow(rows *sql.Rows) (*Release, error) {
	return scanReleaseFields(rows)
}

func scanReleaseFields(row rowScanner) (*Release, error) {
	rel := &Release{}
	var deploymentID, artifactDigest, candidateID, destinationRevisionID, idempotencyKey, readinessReviewKey, releaseNotes, releasedBy, promotedFrom, readinessGoalRef, approvedAtCommit sql.NullString
	var profileVersion sql.NullInt32
	var authorizationEpoch sql.NullInt64
	var publishedAt sql.NullTime
	var evidence []byte

	err := row.Scan(
		&rel.ID, &rel.ProfileID, &deploymentID, &profileVersion,
		&rel.GitCommitHash, &artifactDigest, &candidateID, &destinationRevisionID, &authorizationEpoch, &idempotencyKey, &readinessReviewKey, &rel.ReleaseVersion, &rel.Channel, &rel.Status,
		&releaseNotes, &releasedBy, &promotedFrom, &readinessGoalRef, &approvedAtCommit, &evidence,
		&rel.CreatedAt, &publishedAt, &rel.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	rel.DeploymentID = deploymentID.String
	rel.ArtifactDigest = artifactDigest.String
	rel.CandidateID = candidateID.String
	rel.DestinationRevisionID = destinationRevisionID.String
	if authorizationEpoch.Valid && authorizationEpoch.Int64 > 0 {
		rel.AuthorizationEpoch = uint64(authorizationEpoch.Int64)
	}
	rel.IdempotencyKey = idempotencyKey.String
	rel.ReadinessReviewKey = readinessReviewKey.String
	rel.ReleaseNotes = releaseNotes.String
	rel.ReleasedBy = releasedBy.String
	rel.PromotedFromReleaseID = promotedFrom.String
	rel.ReadinessGoalRef = readinessGoalRef.String
	rel.ApprovedAtCommit = approvedAtCommit.String
	if profileVersion.Valid {
		rel.ProfileVersion = int(profileVersion.Int32)
	}
	if publishedAt.Valid {
		t := publishedAt.Time
		rel.PublishedAt = &t
	}
	if len(evidence) > 0 {
		if err := json.Unmarshal(evidence, &rel.VerificationEvidence); err != nil {
			return nil, fmt.Errorf("decode release verification evidence: %w", err)
		}
	}
	return rel, nil
}

func nullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

func nullTime(value *time.Time) sql.NullTime {
	if value == nil || value.IsZero() {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: value.UTC(), Valid: true}
}

func nullIntPtr(n int) sql.NullInt32 {
	if n <= 0 || n > math.MaxInt32 {
		return sql.NullInt32{}
	}
	return sql.NullInt32{Int32: int32(n), Valid: true}
}

func prepareInsert(release *Release) error {
	if release == nil {
		return fmt.Errorf("release is required")
	}
	if release.Channel == "" {
		release.Channel = "stable"
	}
	if release.Status == "" {
		release.Status = StatusPending
	}
	if release.AuthorizationEpoch == 0 {
		release.AuthorizationEpoch = 1
	}
	if (strings.TrimSpace(release.CandidateID) == "") != (strings.TrimSpace(release.DestinationRevisionID) == "") {
		return fmt.Errorf("release candidate and destination identities must be supplied together")
	}
	if release.ProfileVersion < 0 || release.ProfileVersion > math.MaxInt32 {
		return fmt.Errorf("invalid release profile version")
	}
	return nil
}

func (r *SQLRepository) validateInsertIdentity(ctx context.Context, release *Release) error {
	if strings.TrimSpace(release.CandidateID) != "" {
		candidate, err := r.GetCandidate(ctx, release.CandidateID)
		if err != nil {
			return fmt.Errorf("validate release candidate: %w", err)
		}
		if candidate == nil || candidate.Candidate.SourceRevision != release.GitCommitHash || candidate.ArtifactManifestDigest != release.ArtifactDigest {
			return fmt.Errorf("release candidate %q does not match the requested source or artifact identity", release.CandidateID)
		}
		destination, err := r.GetDestinationRevision(ctx, release.DestinationRevisionID)
		if err != nil {
			return fmt.Errorf("validate release destination: %w", err)
		}
		if destination == nil || destination.Revision.Channel != release.Channel {
			return fmt.Errorf("release destination %q does not match channel %q", release.DestinationRevisionID, release.Channel)
		}
	}
	return nil
}
