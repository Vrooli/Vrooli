package deployments

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	internalEvidence "deployment-manager/internal/evidence"
	"deployment-manager/internal/evidence/conformance"
	"deployment-manager/readiness"
	"deployment-manager/releases"
	"deployment-manager/shared"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

// ApprovalsRepository persists deployment approval records.
type ApprovalsRepository interface {
	Create(ctx context.Context, approval *DeploymentApproval) error
	Get(ctx context.Context, id string) (*DeploymentApproval, error)
	ListByCommit(ctx context.Context, profileID, commitHash string) ([]*DeploymentApproval, error)
	ListByProfile(ctx context.Context, profileID string, limit int) ([]*DeploymentApproval, error)
	UpdateDecision(ctx context.Context, id, decision, reviewer, notes string) error
	MarkStale(ctx context.Context, profileID, platform, exceptCommit string) error
	GetRequiredPlatforms(ctx context.Context, profileID string) ([]string, error)
	SetRequiredPlatforms(ctx context.Context, profileID string, platforms []string) error
	CheckReleaseGate(ctx context.Context, profileID, commitHash string) (*ReleaseGateStatus, error)
	GetRequiredTargets(ctx context.Context, profileID string) ([]RequiredTarget, error)
	SetRequiredTargets(ctx context.Context, profileID string, targets []RequiredTarget) error
}

// SQLApprovalsRepository implements ApprovalsRepository with PostgreSQL.
type SQLApprovalsRepository struct {
	conn          shared.DBTX       // used for regular queries (may be *sql.DB or *sql.Tx)
	db            shared.RoutedDBTX // retained for schema compatibility and transactional configuration
	evidenceRepo  internalEvidence.Repository
	candidate     candidateLookup
	currentReview func(context.Context, string, string) (*releases.ReadinessApproval, error)
	readinessRepo interface {
		GetReadinessByProfileCommit(context.Context, string, string) (*releases.ReadinessRecord, error)
	}
}

// NewSQLApprovalsRepository creates a new SQL-backed approvals repository.
func NewSQLApprovalsRepository(db shared.RoutedDBTX) *SQLApprovalsRepository {
	return &SQLApprovalsRepository{conn: db, db: db}
}

func (r *SQLApprovalsRepository) WithEvidenceRepository(repo internalEvidence.Repository) *SQLApprovalsRepository {
	r.evidenceRepo = repo
	return r
}

// WithReadinessRepository enables the release readiness input without adding
// readiness columns or semantics to the approval repository interface.
func (r *SQLApprovalsRepository) WithReadinessRepository(repo interface {
	GetReadinessByProfileCommit(context.Context, string, string) (*releases.ReadinessRecord, error)
}) *SQLApprovalsRepository {
	r.readinessRepo = repo
	return r
}

// WithTx returns a new repository instance backed by the given transaction.
// Operations that start their own transactions (SetRequiredTargets)
// are not available on the returned instance.
func (r *SQLApprovalsRepository) WithTx(tx *sql.Tx) *SQLApprovalsRepository {
	return &SQLApprovalsRepository{conn: tx, db: nil}
}

func (r *SQLApprovalsRepository) Create(ctx context.Context, approval *DeploymentApproval) error {
	// A duplicate or concurrent request must not stale another revision if
	// the unique insert fails. Both changes belong to one transaction.
	if r.db != nil {
		tx, err := r.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if err := r.WithTx(tx).Create(ctx, approval); err != nil {
			return err
		}
		return tx.Commit()
	}
	if err := r.MarkStale(ctx, approval.ProfileID, approval.Platform, approval.GitCommitHash); err != nil {
		return fmt.Errorf("mark stale: %w", err)
	}

	if approval.Platform == "desktop" {
		if approval.ValidationID == "" {
			return fmt.Errorf("desktop approval requires an exact validation ID")
		}
		if _, err := r.conn.ExecContext(ctx, `UPDATE deployment_approvals SET status='stale',updated_at=CURRENT_TIMESTAMP
			WHERE profile_id=$1 AND platform=$2 AND git_commit_hash=$3 AND COALESCE(validation_id,'')!=$4 AND status NOT IN ('stale','rejected')`,
			approval.ProfileID, approval.Platform, approval.GitCommitHash, approval.ValidationID); err != nil {
			return fmt.Errorf("stale previous validation: %w", err)
		}
	}
	_, err := r.conn.ExecContext(ctx,
		`INSERT INTO deployment_approvals
			(id, profile_id, git_commit_hash, platform, status, validation_id, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $7)`,
		approval.ID, approval.ProfileID, approval.GitCommitHash,
		approval.Platform, approval.Status, nullString(approval.ValidationID),
		approval.CreatedAt,
	)
	return err
}

func (r *SQLApprovalsRepository) Get(ctx context.Context, id string) (*DeploymentApproval, error) {
	row := r.conn.QueryRowContext(ctx,
		`SELECT id, profile_id, git_commit_hash, platform, status,
		        approved_by, approved_at, notes, validation_id, created_at, updated_at
		 FROM deployment_approvals WHERE id = $1`, id)
	return scanApproval(row)
}

func (r *SQLApprovalsRepository) ListByCommit(ctx context.Context, profileID, commitHash string) ([]*DeploymentApproval, error) {
	rows, err := r.conn.QueryContext(ctx,
		`SELECT id, profile_id, git_commit_hash, platform, status,
		        approved_by, approved_at, notes, validation_id, created_at, updated_at
		 FROM deployment_approvals
		 WHERE profile_id = $1 AND git_commit_hash = $2
		 ORDER BY platform, created_at, id`, profileID, commitHash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanApprovals(rows)
}

func (r *SQLApprovalsRepository) ListByProfile(ctx context.Context, profileID string, limit int) ([]*DeploymentApproval, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.conn.QueryContext(ctx,
		`SELECT id, profile_id, git_commit_hash, platform, status,
		        approved_by, approved_at, notes, validation_id, created_at, updated_at
		 FROM deployment_approvals
		 WHERE profile_id = $1
		 ORDER BY created_at DESC
		 LIMIT $2`, profileID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanApprovals(rows)
}

var ErrApprovalChanged = errors.New("approval is no longer pending")

func (r *SQLApprovalsRepository) UpdateDecision(ctx context.Context, id, decision, reviewer, notes string) error {
	now := time.Now()
	result, err := r.conn.ExecContext(ctx,
		`UPDATE deployment_approvals
		 SET status = $2, approved_by = $3, approved_at = $4, notes = $5, updated_at = $4
		 WHERE id = $1 AND status = 'pending'`,
		id, decision, reviewer, now, notes)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return ErrApprovalChanged
	}
	return err
}

func (r *SQLApprovalsRepository) MarkStale(ctx context.Context, profileID, platform, exceptCommit string) error {
	_, err := r.conn.ExecContext(ctx,
		`UPDATE deployment_approvals
		 SET status = 'stale', updated_at = CURRENT_TIMESTAMP
		 WHERE profile_id = $1 AND platform = $2
		   AND git_commit_hash != $3
		   AND status NOT IN ('stale', 'rejected')`,
		profileID, platform, exceptCommit)
	return err
}

func (r *SQLApprovalsRepository) GetRequiredPlatforms(ctx context.Context, profileID string) ([]string, error) {
	rows, err := r.conn.QueryContext(ctx,
		`SELECT platform FROM profile_required_platforms WHERE profile_id = $1 ORDER BY platform`,
		profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var platforms []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		platforms = append(platforms, p)
	}
	return platforms, rows.Err()
}

func (r *SQLApprovalsRepository) SetRequiredPlatforms(ctx context.Context, profileID string, platforms []string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // rollback is best-effort after the transaction has completed

	if _, err := tx.ExecContext(ctx, `DELETE FROM profile_required_platforms WHERE profile_id = $1`, profileID); err != nil {
		return err
	}

	for _, p := range platforms {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO profile_required_platforms (profile_id, platform) VALUES ($1, $2)`,
			profileID, p); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (r *SQLApprovalsRepository) CheckReleaseGate(ctx context.Context, profileID, commitHash string) (*ReleaseGateStatus, error) {
	// The legacy repository-only seam remains usable by isolated callers and
	// older clients. Production wiring always supplies the evidence repository,
	// which activates the contract-backed gate below.
	if r.evidenceRepo == nil {
		return r.checkLegacyReleaseGate(ctx, profileID, commitHash)
	}
	required, err := r.GetRequiredTargets(ctx, profileID)
	if err != nil {
		return nil, err
	}
	// Preserve the old platform configuration as a compatibility adapter while
	// profiles migrate. It is projected into explicit host targets.
	if len(required) == 0 {
		platforms, legacyErr := r.GetRequiredPlatforms(ctx, profileID)
		if legacyErr != nil {
			return nil, legacyErr
		}
		for _, platform := range platforms {
			required = append(required, RequiredTarget{Ramp: "release", Platform: platform, OS: platform, DeviceKind: commonv1.DeviceKind_DEVICE_KIND_HOST})
		}
	}

	approvals, err := r.ListByCommit(ctx, profileID, commitHash)
	if err != nil {
		return nil, err
	}

	// Build lookup of approval status by platform
	approvalByPlatform := make(map[string]*DeploymentApproval, len(approvals))
	for _, a := range approvals {
		if existing := approvalByPlatform[a.Platform]; existing != nil && a.Status == ApprovalStatusStale {
			continue
		}
		approvalByPlatform[a.Platform] = a
	}

	gate := &ReleaseGateStatus{
		ProfileID:     profileID,
		GitCommitHash: commitHash,
		Ready:         len(required) > 0,
		Reason:        "",
		Platforms:     make([]PlatformGateStatus, 0, len(required)),
		Targets:       make([]TargetGateStatus, 0, len(required)),
	}
	if len(required) == 0 {
		gate.Reason = "no_required_targets_configured"
	}
	readinessBlocked := false
	if r.readinessRepo != nil {
		record, readinessErr := r.readinessRepo.GetReadinessByProfileCommit(ctx, profileID, commitHash)
		if readinessErr != nil {
			return nil, readinessErr
		}
		if readinessErr := readiness.CheckReleaseReadiness(commitHash, toReadinessRecord(record)); readinessErr != nil {
			gate.Ready = false
			gate.Reason = readinessErr.Error()
			readinessBlocked = true
		}
	}

	var verdicts []*commonv1.TargetVerdict
	if len(required) > 0 {
		verdicts, err = r.evidenceRepo.List(ctx, profileID, commitHash, 1000)
		if err != nil {
			return nil, err
		}
	}
	coverage, err := r.desktopCoverage(ctx, profileID, commitHash, required, verdicts)
	if err != nil {
		return nil, err
	}
	if coverage.candidate != nil {
		gate.CandidateID = coverage.candidate.ID
		gate.ArtifactManifestDigest = coverage.candidate.ArtifactManifestDigest
	}
	for _, target := range required {
		var status TargetGateStatus
		if target.Ramp == internalEvidence.DesktopRamp {
			status = coverage.assess(target, approvalByPlatform[target.Platform])
		} else {
			status = assessTarget(target, approvalByPlatform[target.Platform], verdicts)
		}
		status.Reason = evidenceReason(status)
		if status.Reason == "" {
			switch status.ApprovalStatus {
			case ApprovalStatusApproved:
			case ApprovalStatusStale:
				status.Reason = "approval_stale"
			default:
				status.Reason = "approval_missing"
			}
		}
		if status.Reason != "" {
			gate.Ready = false
			if !readinessBlocked && (gate.Reason == "" || gate.Reason == "approval_missing" || gate.Reason == "approval_stale") {
				gate.Reason = status.Reason
			}
		}
		gate.Targets = append(gate.Targets, status)
		gate.Platforms = append(gate.Platforms, PlatformGateStatus{Platform: target.Platform, Required: true, Status: status.ApprovalStatus})
	}

	r.checkCurrentWindowsReview(ctx, gate)
	return gate, nil
}

func assessTarget(target RequiredTarget, approval *DeploymentApproval, verdicts []*commonv1.TargetVerdict) TargetGateStatus {
	status := TargetGateStatus{Target: target, ApprovalStatus: "missing", EvidenceDisposition: "missing"}
	if target.Ramp == internalEvidence.DesktopRamp {
		status.Reason = "candidate_lookup_unavailable"
		return status
	}
	if approval != nil {
		status.ApprovalStatus = approval.Status
	}
	// List returns the newest verdict first. Never fall back to an older pass.
	for _, verdict := range verdicts {
		if verdict.GetTarget() == nil || !sameTarget(target, verdict.Target) {
			continue
		}
		status.EvidenceRunID = verdict.RunId
		status.EvidenceDisposition = verdict.Disposition.String()
		if verdict.Disposition == commonv1.Disposition_DISPOSITION_PASSED &&
			(len(conformance.Validate(verdict)) > 0 || !conformance.ReleaseClass(verdict)) {
			status.EvidenceDisposition = "invalid"
		}
		// Multiple builds of one commit have different plugin package IDs.
		if target.Ramp == "scenario-to-plugin" && approval != nil && approval.ValidationID != verdict.RunId {
			status.ApprovalStatus = ApprovalStatusStale
		}
		break
	}
	return status
}

func toReadinessRecord(record *releases.ReadinessRecord) *readiness.ReleaseRecord {
	if record == nil {
		return nil
	}
	result := &readiness.ReleaseRecord{
		VerdictPresent:   record.VerdictPresent,
		ApprovedAtCommit: record.ApprovedAtCommit,
		GoalRef:          record.ReadinessGoalRef,
		GoalClosed:       record.GoalClosed,
	}
	if record.Waiver != nil {
		result.Waiver = &readiness.Waiver{Reason: record.Waiver.Reason, Actor: record.Waiver.Actor, Commit: record.Waiver.Commit, At: record.Waiver.At}
	}
	return result
}

func (r *SQLApprovalsRepository) checkLegacyReleaseGate(ctx context.Context, profileID, commitHash string) (*ReleaseGateStatus, error) {
	required, err := r.GetRequiredPlatforms(ctx, profileID)
	if err != nil {
		return nil, err
	}
	approvals, err := r.ListByCommit(ctx, profileID, commitHash)
	if err != nil {
		return nil, err
	}
	byPlatform := make(map[string]string, len(approvals))
	for _, approval := range approvals {
		byPlatform[approval.Platform] = approval.Status
	}
	gate := &ReleaseGateStatus{ProfileID: profileID, GitCommitHash: commitHash, Ready: len(required) > 0, Reason: "", Platforms: make([]PlatformGateStatus, 0, len(required)), Targets: make([]TargetGateStatus, 0, len(required))}
	if len(required) == 0 {
		gate.Reason = "no_required_platforms_configured"
	}
	for _, platform := range required {
		status := byPlatform[platform]
		if status == "" {
			status = "missing"
		}
		gate.Platforms = append(gate.Platforms, PlatformGateStatus{Platform: platform, Required: true, Status: status})
		if status != ApprovalStatusApproved {
			gate.Ready = false
			gate.Reason = "platforms_not_approved"
		}
	}
	return gate, nil
}

func sameTarget(required RequiredTarget, actual *commonv1.EvidenceTarget) bool {
	return required.Matches(actual)
}

func (r *SQLApprovalsRepository) GetRequiredTargets(ctx context.Context, profileID string) ([]RequiredTarget, error) {
	rows, err := r.conn.QueryContext(ctx, `SELECT ramp, platform, os, device_kind, delivery_target_id, architecture, artifact_format, installation_scope FROM profile_required_targets
		WHERE profile_id=$1 ORDER BY ramp, platform, os, device_kind, delivery_target_id, installation_scope`, profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []RequiredTarget
	for rows.Next() {
		var target RequiredTarget
		var kind int32
		if err := rows.Scan(&target.Ramp, &target.Platform, &target.OS, &kind, &target.DeliveryTargetID, &target.Architecture, &target.Format, &target.InstallationScope); err != nil {
			return nil, err
		}
		target.DeviceKind = commonv1.DeviceKind(kind)
		result = append(result, target)
	}
	return result, rows.Err()
}

var errTargetReduction = errors.New("existing desktop requirements must be preserved")

func (r *SQLApprovalsRepository) SetRequiredTargets(ctx context.Context, profileID string, targets []RequiredTarget) error {
	for _, target := range targets {
		if err := target.Validate(); err != nil {
			return err
		}
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The desktop branch of SetRequiredPlatforms adds exact requirements.
	// Preserve other ramps and any previously effective legacy defaults.
	if desktopRequirements(targets) {
		current := &SQLApprovalsRepository{conn: tx}
		rows, err := current.GetRequiredTargets(ctx, profileID)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			legacy, err := current.GetRequiredPlatforms(ctx, profileID)
			if err != nil {
				return err
			}
			for _, p := range legacy {
				rows = append(rows, RequiredTarget{Ramp: "release", Platform: p, OS: p, DeviceKind: commonv1.DeviceKind_DEVICE_KIND_HOST})
			}
		}
		targets = slices.Clone(targets)
		for _, prior := range rows {
			if prior.Ramp != internalEvidence.DesktopRamp {
				targets = append(targets, prior)
			} else if !slices.Contains(targets, prior) {
				return errTargetReduction
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM profile_required_targets WHERE profile_id = $1`, profileID); err != nil {
		return err
	}
	for _, target := range targets {
		if _, err := tx.ExecContext(ctx, `INSERT INTO profile_required_targets
			(profile_id,ramp,platform,os,device_kind,delivery_target_id,architecture,artifact_format,installation_scope)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, profileID, target.Ramp, target.Platform, target.OS, int32(target.DeviceKind),
			target.DeliveryTargetID, target.Architecture, target.Format, target.InstallationScope); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// nullString converts an empty string to sql.NullString.
func nullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

// scanApproval scans a single row into a DeploymentApproval.
func scanApproval(row *sql.Row) (*DeploymentApproval, error) {
	a := &DeploymentApproval{}
	var approvedBy, notes, validationID sql.NullString
	var approvedAt sql.NullTime

	err := row.Scan(
		&a.ID, &a.ProfileID, &a.GitCommitHash, &a.Platform, &a.Status,
		&approvedBy, &approvedAt, &notes, &validationID,
		&a.CreatedAt, &a.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("approval not found")
	}
	if err != nil {
		return nil, err
	}

	a.ApprovedBy = approvedBy.String
	a.Notes = notes.String
	a.ValidationID = validationID.String
	if approvedAt.Valid {
		a.ApprovedAt = &approvedAt.Time
	}
	return a, nil
}

// scanApprovals scans multiple rows into DeploymentApproval slices.
func scanApprovals(rows *sql.Rows) ([]*DeploymentApproval, error) {
	var result []*DeploymentApproval
	for rows.Next() {
		a := &DeploymentApproval{}
		var approvedBy, notes, validationID sql.NullString
		var approvedAt sql.NullTime

		if err := rows.Scan(
			&a.ID, &a.ProfileID, &a.GitCommitHash, &a.Platform, &a.Status,
			&approvedBy, &approvedAt, &notes, &validationID,
			&a.CreatedAt, &a.UpdatedAt,
		); err != nil {
			return nil, err
		}

		a.ApprovedBy = approvedBy.String
		a.Notes = notes.String
		a.ValidationID = validationID.String
		if approvedAt.Valid {
			a.ApprovedAt = &approvedAt.Time
		}
		result = append(result, a)
	}
	return result, rows.Err()
}
