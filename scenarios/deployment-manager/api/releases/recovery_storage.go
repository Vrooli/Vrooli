package releases

import (
	"context"
	"database/sql"
	"fmt"
)

func (r *SQLRepository) RecordRecoveryReceipt(ctx context.Context, receipt RecoveryReceipt) error {
	if !receipt.Valid() {
		return fmt.Errorf("recovery receipt is incomplete")
	}
	if err := r.validateReleaseReceiptIdentity(ctx, receipt.ReleaseID, receipt.CandidateID, receipt.DestinationRevisionID, ""); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO release_recovery_receipts
			(receipt_id, release_id, candidate_id, destination_revision_id, deployment_id, action, outcome, health, bundle_sha256, release_digest, external_receipt, observed_at, dry_run)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		ON CONFLICT (release_id, external_receipt) DO NOTHING
	`, receipt.ReceiptID, receipt.ReleaseID, receipt.CandidateID, receipt.DestinationRevisionID, receipt.DeploymentID, receipt.Action, receipt.Outcome, receipt.Health, nullString(receipt.BundleSHA256), nullString(receipt.ReleaseDigest), receipt.ExternalReceipt, receipt.ObservedAt, receipt.DryRun)
	if err != nil {
		return err
	}
	var stored RecoveryReceipt
	var bundleSHA, releaseDigest sql.NullString
	err = r.db.QueryRowContext(ctx, `
		SELECT receipt_id, release_id, candidate_id, destination_revision_id, deployment_id,
		       action, outcome, health, bundle_sha256, release_digest, external_receipt, observed_at, dry_run
		FROM release_recovery_receipts
		WHERE release_id = $1 AND external_receipt = $2
	`, receipt.ReleaseID, receipt.ExternalReceipt).Scan(
		&stored.ReceiptID, &stored.ReleaseID, &stored.CandidateID, &stored.DestinationRevisionID,
		&stored.DeploymentID, &stored.Action, &stored.Outcome, &stored.Health, &bundleSHA, &releaseDigest,
		&stored.ExternalReceipt, &stored.ObservedAt, &stored.DryRun)
	if err != nil {
		return fmt.Errorf("load stored recovery receipt: %w", err)
	}
	stored.BundleSHA256 = bundleSHA.String
	stored.ReleaseDigest = releaseDigest.String
	if sameRecoveryReceipt(stored, receipt) {
		return nil
	}
	return fmt.Errorf("conflicting recovery receipt for release %q external receipt %q", receipt.ReleaseID, receipt.ExternalReceipt)
}

func sameRecoveryReceipt(left, right RecoveryReceipt) bool {
	if !left.ObservedAt.Equal(right.ObservedAt) {
		return false
	}
	// Preview references are transient and never stored in the ledger.
	left.PreviewRef, right.PreviewRef = "", ""
	left.ObservedAt = right.ObservedAt
	return left == right
}

func (r *SQLRepository) ListRecoveryReceipts(ctx context.Context, releaseID string) ([]RecoveryReceipt, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT receipt_id, release_id, candidate_id, destination_revision_id, deployment_id, action, outcome, health, bundle_sha256, release_digest, external_receipt, observed_at, dry_run
		FROM release_recovery_receipts WHERE release_id = $1 ORDER BY observed_at
	`, releaseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RecoveryReceipt
	for rows.Next() {
		var receipt RecoveryReceipt
		var bundleSHA, releaseDigest sql.NullString
		if err := rows.Scan(&receipt.ReceiptID, &receipt.ReleaseID, &receipt.CandidateID, &receipt.DestinationRevisionID, &receipt.DeploymentID, &receipt.Action, &receipt.Outcome, &receipt.Health, &bundleSHA, &releaseDigest, &receipt.ExternalReceipt, &receipt.ObservedAt, &receipt.DryRun); err != nil {
			return nil, err
		}
		receipt.BundleSHA256 = bundleSHA.String
		receipt.ReleaseDigest = releaseDigest.String
		out = append(out, receipt)
	}
	return out, rows.Err()
}
