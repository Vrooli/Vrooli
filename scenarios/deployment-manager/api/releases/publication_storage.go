package releases

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

func (r *SQLRepository) RecordClientUpdateReceipt(ctx context.Context, releaseID string, receipt ClientUpdateReceipt) error {
	if !receipt.TrustedUpdate() || receipt.Producer != "scenario-to-desktop" || receipt.TargetID != strings.TrimSpace(receipt.TargetID) {
		return fmt.Errorf("client update receipt is incomplete or not successful")
	}
	if strings.TrimSpace(releaseID) == "" {
		return fmt.Errorf("release id is required for client update receipt")
	}
	if err := r.validateReleaseReceiptIdentity(ctx, releaseID, receipt.CandidateID, "", receipt.TargetID); err != nil {
		return err
	}
	var readback any
	if windowsTarget(receipt.TargetID) || receipt.Windows != nil {
		if err := r.verifyWindowsReceipt(ctx, releaseID, receipt); err != nil {
			return err
		}
		raw, err := json.Marshal(receipt.Windows)
		if err != nil {
			return err
		}
		readback = string(raw)
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO release_client_update_receipts
			(receipt_id, release_id, candidate_id, predecessor_ref, successor_digest, target_id,
			 verified_version, outcome, producer, external_receipt, observed_at, windows_readback_json)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT (release_id, target_id, external_receipt) DO NOTHING
	`, fmt.Sprintf("update-%s-%s-%s", releaseID, receipt.TargetID, receipt.ExternalReceipt), releaseID,
		receipt.CandidateID, receipt.PredecessorRef, receipt.SuccessorDigest, receipt.TargetID,
		receipt.VerifiedVersion, receipt.Outcome, receipt.Producer, receipt.ExternalReceipt, receipt.ObservedAt, readback)
	if err != nil {
		return err
	}
	stored, err := scanUpdateReceipt(r.db.QueryRowContext(ctx, `
		SELECT candidate_id, predecessor_ref, successor_digest, target_id, verified_version,
		       outcome, producer, external_receipt, observed_at, windows_readback_json
		FROM release_client_update_receipts
		WHERE release_id = $1 AND target_id = $2 AND external_receipt = $3
	`, releaseID, receipt.TargetID, receipt.ExternalReceipt))
	if err != nil {
		return fmt.Errorf("load stored client update receipt: %w", err)
	}
	if sameClientUpdateReceipt(stored, receipt) {
		return nil
	}
	return fmt.Errorf("conflicting client update receipt for release %q target %q external receipt %q", releaseID, receipt.TargetID, receipt.ExternalReceipt)
}

func (r *SQLRepository) ListClientUpdateReceipts(ctx context.Context, releaseID string) ([]ClientUpdateReceipt, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT candidate_id, predecessor_ref, successor_digest, target_id, verified_version,
		       outcome, producer, external_receipt, observed_at, windows_readback_json
		FROM release_client_update_receipts
		WHERE release_id = $1 ORDER BY observed_at, target_id
	`, releaseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var receipts []ClientUpdateReceipt
	for rows.Next() {
		receipt, err := scanUpdateReceipt(rows)
		if err != nil {
			return nil, err
		}
		receipts = append(receipts, receipt)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Finish the cursor before reading either release through the same workspace.
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range receipts {
		receipt := &receipts[i]
		if receipt.Windows != nil && r.verifyWindowsReceipt(ctx, releaseID, *receipt) == nil {
			snapshot := *receipt
			proof := *receipt.Windows
			snapshot.Windows = &proof
			receipt.windowsVerified = &verifiedWindowsUpdate{releaseID: releaseID, receipt: snapshot}
		}
	}
	return receipts, nil
}

func scanUpdateReceipt(row interface{ Scan(...any) error }) (ClientUpdateReceipt, error) {
	var receipt ClientUpdateReceipt
	var readback sql.NullString
	err := row.Scan(&receipt.CandidateID, &receipt.PredecessorRef, &receipt.SuccessorDigest, &receipt.TargetID,
		&receipt.VerifiedVersion, &receipt.Outcome, &receipt.Producer, &receipt.ExternalReceipt, &receipt.ObservedAt, &readback)
	if err == nil && readback.Valid {
		err = json.Unmarshal([]byte(readback.String), &receipt.Windows)
	}
	return receipt, err
}

func (r *SQLRepository) RecordPublicationReceipt(ctx context.Context, releaseID string, receipt PublicationReceipt) error {
	if !receipt.TrustedPublication() {
		return fmt.Errorf("publication receipt is incomplete or not successful")
	}
	if strings.TrimSpace(releaseID) == "" {
		return fmt.Errorf("release id is required for publication receipt")
	}
	if err := r.validatePublicationIdentity(ctx, releaseID, receipt); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO release_publication_receipts
			(receipt_id, release_id, candidate_id, destination_revision_id, target_id, artifact_digest,
			 destination_object, producer, external_receipt, outcome, observed_at,
			 review_key, predecessor_artifact_digest, evidence_ref)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		ON CONFLICT (receipt_id) DO NOTHING
	`, fmt.Sprintf("pub-%s-%s-%s", releaseID, receipt.TargetID, receipt.ExternalReceipt), releaseID,
		receipt.CandidateID, receipt.DestinationRevisionID, receipt.TargetID, receipt.ArtifactDigest,
		receipt.DestinationObject, receipt.Producer, receipt.ExternalReceipt, receipt.Outcome, receipt.ObservedAt,
		nullableReceiptString(receipt.ReviewKey), nullableReceiptString(receipt.PredecessorArtifactDigest), nullableReceiptString(receipt.EvidenceRef))
	if err != nil {
		return err
	}
	var stored PublicationReceipt
	var reviewKey, predecessor, evidenceRef sql.NullString
	err = r.db.QueryRowContext(ctx, `
		SELECT candidate_id, destination_revision_id, target_id, artifact_digest,
		       destination_object, producer, external_receipt, outcome, observed_at,
		       review_key, predecessor_artifact_digest, evidence_ref
		FROM release_publication_receipts
		WHERE release_id = $1 AND target_id = $2 AND external_receipt = $3
	`, releaseID, receipt.TargetID, receipt.ExternalReceipt).Scan(
		&stored.CandidateID, &stored.DestinationRevisionID, &stored.TargetID, &stored.ArtifactDigest,
		&stored.DestinationObject, &stored.Producer, &stored.ExternalReceipt, &stored.Outcome, &stored.ObservedAt,
		&reviewKey, &predecessor, &evidenceRef)
	stored.ReviewKey, stored.PredecessorArtifactDigest, stored.EvidenceRef = reviewKey.String, predecessor.String, evidenceRef.String
	if err != nil {
		return fmt.Errorf("load stored publication receipt: %w", err)
	}
	if samePublicationReceipt(stored, receipt) {
		return nil
	}
	return fmt.Errorf("conflicting publication receipt for release %q target %q external receipt %q", releaseID, receipt.TargetID, receipt.ExternalReceipt)
}

// A cloud receipt names the deployed scenario, while release_platforms holds
// the signed qualification inputs. Never accept a target prefix on its own.
func (r *SQLRepository) validatePublicationIdentity(ctx context.Context, releaseID string, receipt PublicationReceipt) error {
	if receipt.Producer != "scenario-to-cloud" && !strings.HasPrefix(receipt.TargetID, "cloud:") {
		return r.validateReleaseReceiptIdentity(ctx, releaseID, receipt.CandidateID, receipt.DestinationRevisionID, receipt.TargetID)
	}
	release, err := r.Get(ctx, releaseID)
	if err != nil {
		return err
	}
	publication, err := loadCloudPublication(ctx, r, release)
	if err != nil {
		return err
	}
	if !publication.matches(release, receipt) {
		return fmt.Errorf("cloud publication does not match the saved owner receipt for release %q", releaseID)
	}
	return nil
}

func sameClientUpdateReceipt(left, right ClientUpdateReceipt) bool {
	if (left.Windows == nil) != (right.Windows == nil) || left.Windows != nil && *left.Windows != *right.Windows {
		return false
	}
	return left.CandidateID == right.CandidateID && left.PredecessorRef == right.PredecessorRef &&
		left.SuccessorDigest == right.SuccessorDigest && left.TargetID == right.TargetID &&
		left.VerifiedVersion == right.VerifiedVersion && left.Outcome == right.Outcome &&
		left.Producer == right.Producer && left.ExternalReceipt == right.ExternalReceipt &&
		left.ObservedAt.Equal(right.ObservedAt)
}

func samePublicationReceipt(left, right PublicationReceipt) bool {
	return left.CandidateID == right.CandidateID && left.DestinationRevisionID == right.DestinationRevisionID &&
		left.TargetID == right.TargetID && left.ArtifactDigest == right.ArtifactDigest &&
		left.DestinationObject == right.DestinationObject && left.Producer == right.Producer &&
		left.ReviewKey == right.ReviewKey && left.PredecessorArtifactDigest == right.PredecessorArtifactDigest && left.EvidenceRef == right.EvidenceRef &&
		left.ExternalReceipt == right.ExternalReceipt && left.Outcome == right.Outcome &&
		left.ObservedAt.Equal(right.ObservedAt)
}

// validateReleaseReceiptIdentity binds producer evidence to the immutable
// identities recorded when the release was created. Receipt completeness is
// not sufficient: a valid receipt for another candidate or destination must
// never be accepted for this release.
func (r *SQLRepository) validateReleaseReceiptIdentity(ctx context.Context, releaseID, candidateID, destinationRevisionID, targetID string) error {
	var storedCandidateID, storedDestinationRevisionID sql.NullString
	err := r.db.QueryRowContext(ctx, `
		SELECT candidate_id, destination_revision_id
		FROM releases WHERE id = $1
	`, strings.TrimSpace(releaseID)).Scan(&storedCandidateID, &storedDestinationRevisionID)
	if err != nil {
		return fmt.Errorf("load release %q for receipt identity: %w", releaseID, err)
	}
	if !storedCandidateID.Valid || strings.TrimSpace(storedCandidateID.String) == "" {
		return fmt.Errorf("release %q has no registered candidate identity", releaseID)
	}
	if strings.TrimSpace(candidateID) != strings.TrimSpace(storedCandidateID.String) {
		return fmt.Errorf("receipt candidate %q does not match release %q candidate %q", candidateID, releaseID, storedCandidateID.String)
	}
	if destinationRevisionID != "" {
		if !storedDestinationRevisionID.Valid || strings.TrimSpace(storedDestinationRevisionID.String) == "" {
			return fmt.Errorf("release %q has no registered destination identity", releaseID)
		}
		if strings.TrimSpace(destinationRevisionID) != strings.TrimSpace(storedDestinationRevisionID.String) {
			return fmt.Errorf("receipt destination %q does not match release %q destination %q", destinationRevisionID, releaseID, storedDestinationRevisionID.String)
		}
	}
	return r.validateReceiptTarget(ctx, releaseID, targetID)
}

func (r *SQLRepository) validateReceiptTarget(ctx context.Context, releaseID, targetID string) error {
	if strings.TrimSpace(targetID) != "" {
		var targetCount int
		if err := r.db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM release_platforms
			WHERE release_id = $1 AND platform = $2
		`, strings.TrimSpace(releaseID), strings.TrimSpace(targetID)).Scan(&targetCount); err != nil {
			return fmt.Errorf("load release target %q for receipt identity: %w", targetID, err)
		}
		if targetCount != 1 {
			return fmt.Errorf("receipt target %q is not part of release %q", targetID, releaseID)
		}
	}
	return nil
}

func (r *SQLRepository) ListPublicationReceipts(ctx context.Context, releaseID string) ([]PublicationReceipt, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT candidate_id, destination_revision_id, target_id, artifact_digest,
		       destination_object, producer, external_receipt, outcome, observed_at,
		       review_key, predecessor_artifact_digest, evidence_ref
		FROM release_publication_receipts
		WHERE release_id = $1 ORDER BY target_id
	`, releaseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var receipts []PublicationReceipt
	for rows.Next() {
		var receipt PublicationReceipt
		var reviewKey, predecessor, evidenceRef sql.NullString
		if err := rows.Scan(&receipt.CandidateID, &receipt.DestinationRevisionID, &receipt.TargetID, &receipt.ArtifactDigest, &receipt.DestinationObject, &receipt.Producer, &receipt.ExternalReceipt, &receipt.Outcome, &receipt.ObservedAt, &reviewKey, &predecessor, &evidenceRef); err != nil {
			return nil, err
		}
		receipt.ReviewKey, receipt.PredecessorArtifactDigest, receipt.EvidenceRef = reviewKey.String, predecessor.String, evidenceRef.String
		receipts = append(receipts, receipt)
	}
	return receipts, rows.Err()
}

func nullableReceiptString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}
