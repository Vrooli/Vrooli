package releases

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	ledger "deployment-manager/internal/releases"
	"deployment-manager/shared"
)

// SQLRepository uses the active workspace database.
type SQLRepository struct {
	db             shared.RoutedDBTX
	inlineProfiles sync.Map
}

// NewSQLRepository creates a new SQL-backed release repository.
func NewSQLRepository(db shared.RoutedDBTX) *SQLRepository {
	return &SQLRepository{db: db}
}

// Insert creates a release row with per-platform rows in one transaction.
func (r *SQLRepository) Insert(ctx context.Context, release *Release) error {
	return r.insert(ctx, release, nil)
}

// InsertWithOperation commits the retry key, platforms and execution snapshot
// together. A failed enqueue must leave the exact same request retryable.
func (r *SQLRepository) InsertWithOperation(ctx context.Context, release *Release, operation *Operation) error {
	if release == nil || operation == nil || !operation.belongsTo(release) {
		return fmt.Errorf("operation does not belong to this release")
	}
	if err := validateSnapshotInput(operation.ID, operation.RequestSnapshot); err != nil {
		return err
	}
	return r.insert(ctx, release, operation)
}

func (r *SQLRepository) insert(ctx context.Context, release *Release, operation *Operation) error {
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

	if err := insertReleaseRow(ctx, tx, release, operation == nil); err != nil {
		return err
	}
	if err := insertReleasePlatforms(ctx, tx, release); err != nil {
		return err
	}
	if operation != nil {
		if err := admitStagingOrder(ctx, tx, operation); err != nil {
			return err
		}
		if err := insertOperation(ctx, tx, operation); err != nil {
			return fmt.Errorf("enqueue release: %w", err)
		}
	}
	return tx.Commit()
}

var errConcurrentStart = errors.New("a competing release has been admitted")

// This is the transaction's first statement. SQLite serializes writers before
// evaluating the guard, so another writer cannot slip between the admission
// check and enqueue. A completed winner still owns its idempotency key.
func insertReleaseRow(ctx context.Context, tx *sql.Tx, release *Release, inline bool) error {
	now := time.Now().UTC()
	release.CreatedAt = now
	release.UpdatedAt = now

	result, err := tx.ExecContext(ctx, `
		INSERT INTO releases
			(id, profile_id, deployment_id, profile_version, git_commit_hash,
			 artifact_digest, candidate_id, destination_revision_id, authorization_epoch, idempotency_key,
			 readiness_review_key, release_version, channel, status, release_notes, released_by,
			 promoted_from_release_id, created_at, updated_at)
		SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $18
		WHERE $19 OR (
			NOT EXISTS (SELECT 1 FROM releases WHERE profile_id = $2 AND idempotency_key = $10)
			AND NOT EXISTS (SELECT 1 FROM release_operations WHERE profile_id = $2 AND status IN ($20, $21, $22))
		)
	`,
		release.ID, release.ProfileID, nullString(release.DeploymentID),
		nullIntPtr(release.ProfileVersion), release.GitCommitHash,
		nullString(release.ArtifactDigest), nullString(release.CandidateID), nullString(release.DestinationRevisionID), release.AuthorizationEpoch,
		nullString(release.IdempotencyKey), nullString(release.ReadinessReviewKey), release.ReleaseVersion, release.Channel, release.Status,
		nullString(release.ReleaseNotes), nullString(release.ReleasedBy), nullString(release.PromotedFromReleaseID), now,
		inline, OperationQueued, OperationRunning, OperationAmbiguous,
	)
	if err != nil {
		return fmt.Errorf("insert release: %w", err)
	}

	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return errConcurrentStart
	}
	return nil
}

func insertReleasePlatforms(ctx context.Context, tx *sql.Tx, release *Release) error {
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
	return nil
}

// One release has at most one operation. Leave old releases visible and
// withhold operation links if the owner profile disagrees.
const releaseSelect = `
	SELECT r.id, r.profile_id, r.deployment_id, r.profile_version, r.git_commit_hash,
	       r.artifact_digest, r.candidate_id, r.destination_revision_id, r.authorization_epoch,
	       r.idempotency_key, r.readiness_review_key, r.release_version, r.channel, r.status,
	       r.release_notes, r.released_by, r.promoted_from_release_id, r.readiness_goal_ref,
	       r.approved_at_commit, r.verification_evidence, r.created_at, r.published_at,
	       r.updated_at, COALESCE(o.id, '')
	FROM releases r
	LEFT JOIN release_operations o ON o.release_id = r.id AND o.profile_id = r.profile_id
`

// Get fetches a release plus its platform rows.
func (r *SQLRepository) Get(ctx context.Context, releaseID string) (*Release, error) {
	row := r.db.QueryRowContext(ctx, releaseSelect+`
		WHERE r.id = $1
	`, releaseID)

	rel, err := r.releaseWithPlatforms(ctx, row)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("release not found")
	}
	return rel, err
}

func (r *SQLRepository) releaseWithPlatforms(ctx context.Context, row *sql.Row) (*Release, error) {
	rel, err := scanReleaseFields(row)
	if err != nil {
		return nil, err
	}

	platforms, err := r.listPlatforms(ctx, rel.ID)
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
	row := r.db.QueryRowContext(ctx, releaseSelect+`
		WHERE r.profile_id = $1 AND r.idempotency_key = $2
		LIMIT 1
	`, profileID, key)
	rel, err := r.releaseWithPlatforms(ctx, row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return rel, err
}

// ListByProfile returns recent releases for a profile (newest first).
func (r *SQLRepository) ListByProfile(ctx context.Context, profileID string, limit int) ([]*Release, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, releaseSelect+`
		WHERE r.profile_id = $1
		ORDER BY r.created_at DESC, r.id DESC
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

// MarkSuperseded only retires prior publications on the same deployment.
func (r *SQLRepository) MarkSuperseded(ctx context.Context, profileID, channel, exceptReleaseID string) error {
	if err := ReleaseStatus(StatusPublished).ValidateTransition(ReleaseStatus(StatusSuperseded)); err != nil {
		return err
	}
	query := `WITH ` + ledger.DeploymentScopes + `
		UPDATE releases SET status = $4, updated_at = CURRENT_TIMESTAMP
		WHERE profile_id = $1 AND channel = $2 AND id <> $3 AND status = $5 AND id IN (
			SELECT s.id FROM release_scopes s JOIN release_scopes current ON current.scope=s.scope
			JOIN releases winner ON winner.id=current.id
			WHERE current.id=$3 AND winner.profile_id=$1 AND winner.channel=$2 AND winner.status=$5)`
	args := []any{profileID, channel, exceptReleaseID, StatusSuperseded, StatusPublished}
	if lease, ok := operationLeaseFromContext(ctx); ok {
		query += ` AND EXISTS (
			SELECT 1 FROM release_operations o
			JOIN release_operation_leases l ON l.operation_id = o.id
			WHERE o.release_id = $3 AND l.operation_id = $6 AND l.owner = $7 AND l.fence = $8 AND l.lease_until > CURRENT_TIMESTAMP
		)`
		args = append(args, lease.OperationID, lease.Owner, lease.Fence)
	}
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// AcquireProfileLock serializes synchronous compatibility calls in this
// repository only. Durable launches use InsertWithOperation across processes.
func (r *SQLRepository) AcquireProfileLock(_ context.Context, profileID string) (bool, func(), error) {
	owner := new(byte)
	if _, busy := r.inlineProfiles.LoadOrStore(profileID, owner); busy {
		return false, nil, nil
	}
	return true, func() { r.inlineProfiles.CompareAndDelete(profileID, owner) }, nil
}

type rowScanner interface {
	Scan(dest ...interface{}) error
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
		&rel.CreatedAt, &publishedAt, &rel.UpdatedAt, &rel.OperationID,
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
