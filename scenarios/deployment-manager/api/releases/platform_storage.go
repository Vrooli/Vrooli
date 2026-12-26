package releases

import (
	"context"
	"database/sql"
)

// MarkPlatformPublished stamps the artifact id and flips the platform to published.
func (r *SQLRepository) MarkPlatformPublished(ctx context.Context, releaseID, platform string, artifactID int64) error {
	if lease, ok := operationLeaseFromContext(ctx); ok {
		_, err := r.db.ExecContext(ctx, `
			UPDATE release_platforms
			SET status = $3, lpbs_artifact_id = $4, published_at = CURRENT_TIMESTAMP, error = NULL
			WHERE release_id = $1 AND platform = $2 AND EXISTS (
				SELECT 1 FROM release_operations o
				JOIN release_operation_leases l ON l.operation_id = o.id
				WHERE o.release_id = release_platforms.release_id AND l.operation_id = $5 AND l.owner = $6 AND l.fence = $7 AND l.lease_until > CURRENT_TIMESTAMP
			)
		`, releaseID, platform, PlatformStatusPublished, artifactID, lease.OperationID, lease.Owner, lease.Fence)
		return err
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE release_platforms
		SET status = $3, lpbs_artifact_id = $4, published_at = CURRENT_TIMESTAMP, error = NULL
		WHERE release_id = $1 AND platform = $2
	`, releaseID, platform, PlatformStatusPublished, artifactID)
	return err
}

// MarkPlatformStatus updates status and optional error for a platform row.
func (r *SQLRepository) MarkPlatformStatus(ctx context.Context, releaseID, platform, status, errMsg string) error {
	if lease, ok := operationLeaseFromContext(ctx); ok {
		verifiedAt := ""
		if status == PlatformStatusPublished {
			verifiedAt = ", verified_at = CURRENT_TIMESTAMP"
		}
		_, err := r.db.ExecContext(ctx, `
			UPDATE release_platforms
			SET status = $3, error = $4`+verifiedAt+`
			WHERE release_id = $1 AND platform = $2 AND EXISTS (
				SELECT 1 FROM release_operations o
				JOIN release_operation_leases l ON l.operation_id = o.id
				WHERE o.release_id = release_platforms.release_id AND l.operation_id = $5 AND l.owner = $6 AND l.fence = $7 AND l.lease_until > CURRENT_TIMESTAMP
			)
		`, releaseID, platform, status, nullString(errMsg), lease.OperationID, lease.Owner, lease.Fence)
		return err
	}
	if status == PlatformStatusPublished {
		_, err := r.db.ExecContext(ctx, `
			UPDATE release_platforms
			SET status = $3, verified_at = CURRENT_TIMESTAMP, error = $4
			WHERE release_id = $1 AND platform = $2
		`, releaseID, platform, status, nullString(errMsg))
		return err
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE release_platforms
		SET status = $3, error = $4
		WHERE release_id = $1 AND platform = $2
	`, releaseID, platform, status, nullString(errMsg))
	return err
}

func (r *SQLRepository) listPlatforms(ctx context.Context, releaseID string) ([]ReleasePlatform, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT release_id, platform, status, approval_id, lpbs_artifact_id,
		       published_at, verified_at, error
		FROM release_platforms
		WHERE release_id = $1
		ORDER BY platform
	`, releaseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ReleasePlatform
	for rows.Next() {
		var p ReleasePlatform
		var approvalID, errMsg sql.NullString
		var artifactID sql.NullInt64
		var publishedAt, verifiedAt sql.NullTime
		if err := rows.Scan(&p.ReleaseID, &p.Platform, &p.Status,
			&approvalID, &artifactID, &publishedAt, &verifiedAt, &errMsg,
		); err != nil {
			return nil, err
		}
		p.ApprovalID = approvalID.String
		p.Error = errMsg.String
		if artifactID.Valid {
			p.LPBSArtifactID = artifactID.Int64
		}
		if publishedAt.Valid {
			t := publishedAt.Time
			p.PublishedAt = &t
		}
		if verifiedAt.Valid {
			t := verifiedAt.Time
			p.VerifiedAt = &t
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
