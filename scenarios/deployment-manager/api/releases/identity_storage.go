package releases

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// CandidateRecord is the immutable candidate projection used by release
// authorization. The canonical JSON is retained so a future reader can
// reconstruct the exact identity without trusting display columns.
type CandidateRecord struct {
	ID                     string    `json:"candidate_id"`
	Candidate              Candidate `json:"candidate"`
	ArtifactManifestDigest string    `json:"artifact_manifest_digest"`
	CreatedAt              time.Time `json:"created_at"`
}

// DestinationRevisionRecord is the immutable, non-secret destination
// projection used by release authorization.
type DestinationRevisionRecord struct {
	ID        string              `json:"destination_revision_id"`
	Revision  DestinationRevision `json:"revision"`
	CreatedAt time.Time           `json:"created_at"`
}

// ReviewRecord adds lifecycle state to the immutable ReviewBinding identity.
// Revocation is represented explicitly and never inferred from a missing row.
type ReviewRecord struct {
	ID         string        `json:"review_id"`
	Binding    ReviewBinding `json:"binding"`
	Status     string        `json:"status"`
	ApprovedAt *time.Time    `json:"approved_at,omitempty"`
	RevokedAt  *time.Time    `json:"revoked_at,omitempty"`
	CreatedAt  time.Time     `json:"created_at"`
}

// IdentityRepository is the durable identity lookup seam required before a
// release can be started. Registration methods are intentionally separate
// from Handler so producers can publish immutable records before review.
type IdentityRepository interface {
	RegisterCandidate(context.Context, Candidate) (*CandidateRecord, error)
	GetCandidate(context.Context, string) (*CandidateRecord, error)
	RegisterDestinationRevision(context.Context, DestinationRevision) (*DestinationRevisionRecord, error)
	GetDestinationRevision(context.Context, string) (*DestinationRevisionRecord, error)
	RegisterReview(context.Context, string, ReviewBinding, string, *time.Time) (*ReviewRecord, error)
	GetReview(context.Context, string) (*ReviewRecord, error)
}

// CandidateIntentRepository persists the DM-issued identity used before S2D
// materializes desktop bytes. It is separate from Candidate registration so
// this pre-build record cannot be mistaken for a finalized release candidate.
type CandidateIntentRepository interface {
	RegisterCandidateIntent(context.Context, CandidateIntent) (*CandidateIntentRecord, error)
	GetCandidateIntent(context.Context, string) (*CandidateIntentRecord, error)
	BindCandidateIntent(context.Context, string, string) error
	CandidateIntentCandidate(context.Context, string) (string, error)
	CandidateIntentForCandidate(context.Context, string) (string, error)
}

// CandidateIntentSourceDigestRepository exposes indexed discovery for recovery
// reconciliation without widening the interface used by ordinary intent flows.
type CandidateIntentSourceDigestRepository interface {
	CandidateIntentsBySourceReleaseDigest(context.Context, string) ([]FinalizedCandidateIntent, error)
}

// FinalizedCandidateIntent is an intent matched by its S2C source release
// digest together with the candidate explicitly finalized from that intent.
type FinalizedCandidateIntent struct {
	Intent    *CandidateIntentRecord `json:"intent"`
	Candidate *CandidateRecord       `json:"candidate"`
}

// PublicationReceiptRepository stores producer-attributed external effects
// independently of the mutable release standing. A successful status never
// replaces these receipts.
type PublicationReceiptRepository interface {
	RecordPublicationReceipt(context.Context, string, PublicationReceipt) error
	ListPublicationReceipts(context.Context, string) ([]PublicationReceipt, error)
}

func (r *SQLRepository) RegisterCandidate(ctx context.Context, candidate Candidate) (*CandidateRecord, error) {
	canonical, err := candidate.Canonical()
	if err != nil {
		return nil, err
	}
	id, err := canonical.Identity()
	if err != nil {
		return nil, err
	}
	manifestDigest, err := canonical.ArtifactManifestDigest()
	if err != nil {
		return nil, err
	}
	payload, err := canonical.CanonicalJSON()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if _, err := r.db.ExecContext(ctx, `
		INSERT INTO release_candidates
			(candidate_id, canonical_json, artifact_manifest_digest, created_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (candidate_id) DO NOTHING
	`, id, string(payload), manifestDigest, now); err != nil {
		return nil, fmt.Errorf("register candidate: %w", err)
	}
	stored, err := r.GetCandidate(ctx, id)
	if err != nil {
		return nil, err
	}
	if stored.ArtifactManifestDigest != manifestDigest {
		return nil, fmt.Errorf("candidate %q has conflicting artifact manifest", id)
	}
	return stored, nil
}

func (r *SQLRepository) GetCandidate(ctx context.Context, id string) (*CandidateRecord, error) {
	var raw string
	var record CandidateRecord
	err := r.db.QueryRowContext(ctx, `
		SELECT candidate_id, canonical_json, artifact_manifest_digest, created_at
		FROM release_candidates WHERE candidate_id = $1
	`, strings.TrimSpace(id)).Scan(&record.ID, &raw, &record.ArtifactManifestDigest, &record.CreatedAt)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(raw), &record.Candidate); err != nil {
		return nil, fmt.Errorf("decode candidate %q: %w", id, err)
	}
	canonical, err := record.Candidate.Canonical()
	if err != nil {
		return nil, fmt.Errorf("stored candidate %q is invalid: %w", id, err)
	}
	computedID, err := canonical.Identity()
	if err != nil || computedID != record.ID {
		return nil, fmt.Errorf("stored candidate %q failed identity verification", id)
	}
	computedDigest, err := canonical.ArtifactManifestDigest()
	if err != nil || computedDigest != record.ArtifactManifestDigest {
		return nil, fmt.Errorf("stored candidate %q failed artifact verification", id)
	}
	record.Candidate = canonical
	return &record, nil
}

func (r *SQLRepository) RegisterCandidateIntent(ctx context.Context, intent CandidateIntent) (*CandidateIntentRecord, error) {
	canonical, err := intent.Canonical()
	if err != nil {
		return nil, err
	}
	destination, err := r.GetDestinationRevision(ctx, canonical.DestinationRevisionID)
	if err != nil || destination == nil {
		return nil, fmt.Errorf("candidate intent destination revision %q is not registered", canonical.DestinationRevisionID)
	}
	kind := canonicalDestinationKind(destination.Revision.Kind)
	if canonical.ExpectedSignerRef != "" && kind != "lpbs" {
		return nil, fmt.Errorf("a desktop package requires a matching website destination")
	}
	if canonical.Scenario == "web-console" {
		legacy := canonical.ProfileID == CloudA2ProfileID
		if legacy && kind == "lpbs" || !legacy && kind != "lpbs" {
			return nil, fmt.Errorf("Web Console desktop downloads require a website destination and a desktop profile")
		}
	}
	if kind == "cloud-provision" {
		if canonical.Scenario != "web-console" || canonical.ProfileID != CloudA2ProfileID || canonical.Channel != "staging" {
			return nil, fmt.Errorf("only Web Console staging may qualify a new cloud server")
		}
	} else if kind != "lpbs" && kind != "cloud" {
		return nil, fmt.Errorf("candidate intent destination revision %q is not a supported LPBS or cloud destination", canonical.DestinationRevisionID)
	}
	if destination.Revision.Channel != canonical.Channel {
		return nil, fmt.Errorf("candidate intent channel does not match destination revision %q", canonical.DestinationRevisionID)
	}
	id, err := canonical.ID()
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(canonical)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if _, err := r.db.ExecContext(ctx, `
		INSERT INTO release_candidate_intents (candidate_intent_id, canonical_json, created_at)
		VALUES ($1, $2, $3) ON CONFLICT (candidate_intent_id) DO NOTHING
	`, id, string(payload), now); err != nil {
		return nil, fmt.Errorf("register candidate intent: %w", err)
	}
	return r.GetCandidateIntent(ctx, id)
}

func (r *SQLRepository) GetCandidateIntent(ctx context.Context, id string) (*CandidateIntentRecord, error) {
	var raw string
	var record CandidateIntentRecord
	err := r.db.QueryRowContext(ctx, `
		SELECT candidate_intent_id, canonical_json, created_at
		FROM release_candidate_intents WHERE candidate_intent_id = $1
	`, strings.TrimSpace(id)).Scan(&record.ID, &raw, &record.CreatedAt)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(raw), &record.CandidateIntent); err != nil {
		return nil, fmt.Errorf("decode candidate intent %q: %w", id, err)
	}
	canonical, err := record.CandidateIntent.Canonical()
	if err != nil {
		return nil, fmt.Errorf("stored candidate intent %q is invalid: %w", id, err)
	}
	computedID, err := canonical.ID()
	if err != nil || computedID != record.ID {
		return nil, fmt.Errorf("stored candidate intent %q failed identity verification", id)
	}
	record.CandidateIntent = canonical
	return &record, nil
}

// BindCandidateIntent durably records which finalized candidate came from an
// S2D materialization of this exact pre-build intent. The binding is immutable.
func (r *SQLRepository) BindCandidateIntent(ctx context.Context, intentID, candidateID string) error {
	intentID, candidateID = strings.TrimSpace(intentID), strings.TrimSpace(candidateID)
	if intentID == "" || candidateID == "" {
		return fmt.Errorf("candidate intent and candidate IDs are required")
	}
	intent, err := r.GetCandidateIntent(ctx, intentID)
	if err != nil {
		return fmt.Errorf("load candidate intent: %w", err)
	}
	candidate, err := r.GetCandidate(ctx, candidateID)
	if err != nil {
		return fmt.Errorf("load finalized candidate: %w", err)
	}
	if intent.ExpectedSignerRef != "" {
		if err := intent.ValidateFinalArtifact(candidate.Candidate); err != nil {
			return fmt.Errorf("bind signed package: %w", err)
		}
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO release_candidate_intent_finalizations (candidate_intent_id, candidate_id) VALUES ($1, $2) ON CONFLICT (candidate_intent_id) DO NOTHING`, intentID, candidateID)
	if err != nil {
		return fmt.Errorf("bind finalized candidate to intent: %w", err)
	}
	stored, err := r.CandidateIntentCandidate(ctx, intentID)
	if err != nil {
		return err
	}
	if stored != candidateID {
		return fmt.Errorf("candidate intent %q is already finalized as candidate %q", intentID, stored)
	}
	return nil
}

func (r *SQLRepository) CandidateIntentCandidate(ctx context.Context, intentID string) (string, error) {
	var candidateID string
	err := r.db.QueryRowContext(ctx, `SELECT candidate_id FROM release_candidate_intent_finalizations WHERE candidate_intent_id = $1`, strings.TrimSpace(intentID)).Scan(&candidateID)
	if err != nil {
		return "", err
	}
	return candidateID, nil
}

// CandidateIntentForCandidate returns the single immutable intent finalized
// into candidateID. The finalization table is the authoritative join; callers
// must not infer this relationship from matching commits or digests.
func (r *SQLRepository) CandidateIntentForCandidate(ctx context.Context, candidateID string) (string, error) {
	var intentID string
	err := r.db.QueryRowContext(ctx, `SELECT candidate_intent_id FROM release_candidate_intent_finalizations WHERE candidate_id = $1`, strings.TrimSpace(candidateID)).Scan(&intentID)
	if err != nil {
		return "", err
	}
	return intentID, nil
}

// CandidateIntentsBySourceReleaseDigest returns every finalized intent whose
// canonical source digest matches. Digest lookup is only a discovery key: the
// finalization table and verified candidate record establish provenance.
func (r *SQLRepository) CandidateIntentsBySourceReleaseDigest(ctx context.Context, digest string) ([]FinalizedCandidateIntent, error) {
	digest = strings.ToLower(strings.TrimSpace(digest))
	if len(digest) != 64 {
		return nil, fmt.Errorf("source release digest must be a bare SHA256")
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return nil, fmt.Errorf("source release digest must be a bare SHA256")
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT candidate_intent_id FROM release_candidate_intents
		WHERE json_extract(canonical_json, '$.source_release_digest') = $1
		ORDER BY candidate_intent_id
	`, digest)
	if err != nil {
		return nil, fmt.Errorf("find candidate intents by source release digest: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return r.finalizedIntents(ctx, ids)
}

func (r *SQLRepository) finalizedIntents(ctx context.Context, ids []string) ([]FinalizedCandidateIntent, error) {
	results := make([]FinalizedCandidateIntent, 0, len(ids))
	for _, id := range ids {
		intent, err := r.GetCandidateIntent(ctx, id)
		if err != nil {
			return nil, err
		}
		candidateID, err := r.CandidateIntentCandidate(ctx, id)
		if err != nil {
			if err == sql.ErrNoRows {
				continue
			}
			return nil, fmt.Errorf("load finalization for candidate intent %q: %w", id, err)
		}
		boundIntentID, err := r.CandidateIntentForCandidate(ctx, candidateID)
		if err != nil || boundIntentID != id {
			return nil, fmt.Errorf("candidate intent %q finalization is not reciprocal", id)
		}
		candidate, err := r.GetCandidate(ctx, candidateID)
		if err != nil {
			return nil, fmt.Errorf("load finalized candidate %q: %w", candidateID, err)
		}
		results = append(results, FinalizedCandidateIntent{Intent: intent, Candidate: candidate})
	}
	return results, nil
}

func (r *SQLRepository) RegisterDestinationRevision(ctx context.Context, revision DestinationRevision) (*DestinationRevisionRecord, error) {
	canonical, err := revision.Canonical()
	if err != nil {
		return nil, err
	}
	id, err := canonical.Identity()
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(canonical)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if _, err := r.db.ExecContext(ctx, `
		INSERT INTO release_destination_revisions
			(destination_revision_id, canonical_json, created_at)
		VALUES ($1, $2, $3)
		ON CONFLICT (destination_revision_id) DO NOTHING
	`, id, string(payload), now); err != nil {
		return nil, fmt.Errorf("register destination revision: %w", err)
	}
	return r.GetDestinationRevision(ctx, id)
}

func (r *SQLRepository) GetDestinationRevision(ctx context.Context, id string) (*DestinationRevisionRecord, error) {
	var raw string
	var record DestinationRevisionRecord
	err := r.db.QueryRowContext(ctx, `
		SELECT destination_revision_id, canonical_json, created_at
		FROM release_destination_revisions WHERE destination_revision_id = $1
	`, strings.TrimSpace(id)).Scan(&record.ID, &raw, &record.CreatedAt)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(raw), &record.Revision); err != nil {
		return nil, fmt.Errorf("decode destination revision %q: %w", id, err)
	}
	canonical, err := record.Revision.Canonical()
	if err != nil {
		return nil, fmt.Errorf("stored destination revision %q is invalid: %w", id, err)
	}
	computedID, err := canonical.Identity()
	if err != nil || computedID != record.ID {
		return nil, fmt.Errorf("stored destination revision %q failed identity verification", id)
	}
	record.Revision = canonical
	return &record, nil
}

func (r *SQLRepository) RegisterReview(ctx context.Context, id string, binding ReviewBinding, status string, approvedAt *time.Time) (*ReviewRecord, error) {
	binding, err := binding.Canonical()
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	status = strings.TrimSpace(status)
	if id == "" || status == "" {
		return nil, fmt.Errorf("review id and status are required")
	}
	if _, err := r.GetCandidate(ctx, binding.CandidateID); err != nil {
		return nil, fmt.Errorf("register review candidate: %w", err)
	}
	if _, err := r.GetDestinationRevision(ctx, binding.DestinationRevisionID); err != nil {
		return nil, fmt.Errorf("register review destination: %w", err)
	}
	payload, err := json.Marshal(binding)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if _, err := r.db.ExecContext(ctx, `
		INSERT INTO release_review_bindings
			(review_id, canonical_json, candidate_id, destination_revision_id, status, approved_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (review_id) DO NOTHING
	`, id, string(payload), binding.CandidateID, binding.DestinationRevisionID, status, approvedAt, now); err != nil {
		return nil, fmt.Errorf("register review: %w", err)
	}
	return r.matchStoredReview(ctx, id, binding, status, approvedAt)
}

func (r *SQLRepository) matchStoredReview(ctx context.Context, id string, binding ReviewBinding, status string, approvedAt *time.Time) (*ReviewRecord, error) {
	stored, err := r.GetReview(ctx, id)
	if err != nil {
		return nil, err
	}
	storedBindingID, err := stored.Binding.Identity()
	if err != nil {
		return nil, fmt.Errorf("derive stored review binding identity: %w", err)
	}
	bindingID, err := binding.Identity()
	if err != nil {
		return nil, fmt.Errorf("derive review binding identity: %w", err)
	}
	if storedBindingID != bindingID || stored.Status != status || !sameApprovalTime(stored.ApprovedAt, approvedAt) {
		return nil, fmt.Errorf("review %q already exists with a different immutable binding or lifecycle state", id)
	}
	return stored, nil
}

func sameApprovalTime(left, right *time.Time) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return left.Equal(*right)
}

func (r *SQLRepository) GetReview(ctx context.Context, id string) (*ReviewRecord, error) {
	var raw, status string
	var approvedAt, revokedAt sql.NullTime
	var record ReviewRecord
	err := r.db.QueryRowContext(ctx, `
		SELECT review_id, canonical_json, status, approved_at, revoked_at, created_at
		FROM release_review_bindings WHERE review_id = $1
	`, strings.TrimSpace(id)).Scan(&record.ID, &raw, &status, &approvedAt, &revokedAt, &record.CreatedAt)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(raw), &record.Binding); err != nil {
		return nil, fmt.Errorf("decode review %q: %w", id, err)
	}
	binding, err := record.Binding.Canonical()
	if err != nil {
		return nil, fmt.Errorf("stored review %q is invalid: %w", id, err)
	}
	record.Binding, record.Status = binding, status
	if approvedAt.Valid {
		value := approvedAt.Time
		record.ApprovedAt = &value
	}
	if revokedAt.Valid {
		value := revokedAt.Time
		record.RevokedAt = &value
	}
	return &record, nil
}
