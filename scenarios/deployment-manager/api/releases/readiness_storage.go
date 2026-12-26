package releases

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// SetReadinessApproval records the goal and exact commit that cleared
// readiness. It is intentionally separate from platform approval state.
func (r *SQLRepository) SetReadinessApproval(ctx context.Context, releaseID, goalRef, approvedCommit string) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE releases
		SET readiness_goal_ref = $2, approved_at_commit = $3, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1
	`, releaseID, nullString(goalRef), nullString(approvedCommit))
	return err
}

// GetReadinessByProfileCommit returns the latest release-side readiness
// projection for the exact commit being evaluated.
func (r *SQLRepository) GetReadinessByProfileCommit(ctx context.Context, profileID, commit string) (*ReadinessRecord, error) {
	var goalRef, approvedCommit sql.NullString
	err := r.db.QueryRowContext(ctx, `
		SELECT readiness_goal_ref, approved_at_commit
		FROM releases
		WHERE profile_id = $1 AND git_commit_hash = $2
		ORDER BY created_at DESC LIMIT 1
	`, profileID, commit).Scan(&goalRef, &approvedCommit)
	if err == sql.ErrNoRows {
		return &ReadinessRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	record := &ReadinessRecord{
		VerdictPresent:   approvedCommit.Valid,
		ReadinessGoalRef: goalRef.String,
		ApprovedAtCommit: approvedCommit.String,
		// The approval commit is written by RecordApproval only after
		// swarm-manager reports the readiness goal closed. Release publication
		// is a separate lifecycle transition and must not stand in for goal
		// closure.
		GoalClosed: approvedCommit.Valid,
	}
	var waiver ReadinessWaiver
	err = r.db.QueryRowContext(ctx, `
		SELECT reason, actor, git_commit_hash, created_at FROM readiness_waivers
		WHERE profile_id = $1 AND git_commit_hash = $2
	`, profileID, commit).Scan(&waiver.Reason, &waiver.Actor, &waiver.Commit, &waiver.At)
	if err == nil {
		record.Waiver = &waiver
	} else if err != sql.ErrNoRows {
		return nil, err
	}
	return record, nil
}

// GetLatestReadiness returns the newest release-side readiness projection for
// a profile, for read-only surfaces such as the Offer Desk ladder.
func (r *SQLRepository) GetLatestReadiness(ctx context.Context, profileID string) (*ReadinessRecord, error) {
	var goalRef, approvedCommit sql.NullString
	var observedAt time.Time
	err := r.db.QueryRowContext(ctx, `
		SELECT readiness_goal_ref, approved_at_commit, updated_at FROM releases
		WHERE profile_id = $1 ORDER BY created_at DESC LIMIT 1
	`, profileID).Scan(&goalRef, &approvedCommit, &observedAt)
	if err == sql.ErrNoRows {
		return &ReadinessRecord{ObservedAt: time.Now().UTC()}, nil
	}
	if err != nil {
		return nil, err
	}
	return &ReadinessRecord{VerdictPresent: approvedCommit.Valid, ReadinessGoalRef: goalRef.String, ApprovedAtCommit: approvedCommit.String, GoalClosed: approvedCommit.Valid, ObservedAt: observedAt.UTC()}, nil
}

// RecordReadinessWaiver records a reasoned, actor-bound exception for exactly
// one commit. The primary key makes repeated recording idempotent.
func (r *SQLRepository) RecordReadinessWaiver(ctx context.Context, profileID, commit, reason, actor string) error {
	if strings.TrimSpace(profileID) == "" || strings.TrimSpace(commit) == "" || strings.TrimSpace(reason) == "" || strings.TrimSpace(actor) == "" {
		return fmt.Errorf("profile, commit, reason, and actor are required")
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO readiness_waivers (profile_id, git_commit_hash, reason, actor)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (profile_id, git_commit_hash) DO UPDATE SET reason = EXCLUDED.reason, actor = EXCLUDED.actor
	`, profileID, commit, reason, actor)
	return err
}
