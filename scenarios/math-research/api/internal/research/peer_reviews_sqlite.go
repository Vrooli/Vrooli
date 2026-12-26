package research

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const peerReviewCurrent = `NOT EXISTS (
    SELECT 1 FROM peer_reviews AS successor WHERE successor.supersedes_review_id = review.id
)`

const peerReviewSelect = `
    SELECT review.id, review.claim_id, review.input_json, review.recorded_at,
           review.target_sha256, review.draft_sha256, COALESCE(review.supersedes_review_id, ''), ` + peerReviewCurrent + `
    FROM peer_reviews AS review`

func (s *SQLiteRepository) InsertPeerReview(ctx context.Context, input PeerReviewInput, recordedAt time.Time) (PeerReview, error) {
	id, payload, err := claimRecordPayload("peer-review", input)
	if err != nil {
		return PeerReview{}, err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO peer_reviews (id, claim_id, target_sha256, draft_sha256, input_json, recorded_at, supersedes_review_id)
		VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, '')) ON CONFLICT DO NOTHING`,
		id, input.ClaimID, input.TargetSHA256, input.DraftSHA256, payload, recordedAt.UnixNano(), input.SupersedesReviewID)
	if err != nil {
		return PeerReview{}, err
	}
	review, err := s.GetPeerReview(ctx, id)
	if errors.Is(err, ErrNotFound) && input.SupersedesReviewID != "" {
		return PeerReview{}, fmt.Errorf("%w: peer review %q has already been superseded", ErrPrecondition, input.SupersedesReviewID)
	}
	return review, err
}

func (s *SQLiteRepository) GetPeerReview(ctx context.Context, id string) (PeerReview, error) {
	return scanPeerReview(s.db.QueryRowContext(ctx, peerReviewSelect+` WHERE review.id = ?`, id))
}

func (s *SQLiteRepository) ListPeerReviews(ctx context.Context, revision PeerReviewRevision, afterID string, limit int) ([]PeerReview, []PeerReviewDisposition, error) {
	tx, err := s.db.Reader().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	scope := peerReviewSelect + ` WHERE review.claim_id = ?`
	args := []any{revision.ClaimID}
	if revision.TargetSHA256 != "" {
		scope += ` AND review.target_sha256 = ? AND review.draft_sha256 = ?`
		args = append(args, revision.TargetSHA256, revision.DraftSHA256)
	}
	reviews, err := queryPeerReviewPage(ctx, tx, scope+` AND review.id > ? ORDER BY review.id LIMIT ?`, append(args, afterID, limit)...)
	if err != nil {
		return nil, nil, err
	}
	var dispositions []PeerReviewDisposition
	if revision.TargetSHA256 != "" {
		dispositions, err = queryPeerReviewDispositions(ctx, tx, scope+` AND `+peerReviewCurrent, args...)
		if err != nil {
			return nil, nil, err
		}
	}
	return reviews, dispositions, tx.Commit()
}

func queryPeerReviewPage(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]PeerReview, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var reviews []PeerReview
	for rows.Next() {
		review, err := scanPeerReview(rows)
		if err != nil {
			return nil, err
		}
		reviews = append(reviews, review)
	}
	return reviews, rows.Err()
}

func queryPeerReviewDispositions(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]PeerReviewDisposition, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byKind := make(map[PeerReviewEvidenceKind]PeerReviewVerdict)
	for rows.Next() {
		review, err := scanPeerReview(rows)
		if err != nil {
			return nil, err
		}
		kind := review.Input.EvidenceKind
		byKind[kind] = mergePeerReviewVerdicts(byKind[kind], review.Input.Verdict)
	}
	var dispositions []PeerReviewDisposition
	for _, kind := range peerReviewEvidenceKinds {
		if verdict, ok := byKind[kind]; ok {
			dispositions = append(dispositions, PeerReviewDisposition{EvidenceKind: kind, Verdict: verdict})
		}
	}
	return dispositions, rows.Err()
}

func scanPeerReview(row claimRow) (PeerReview, error) {
	var review PeerReview
	var revision PeerReviewRevision
	var supersedesID string
	claimID, err := scanClaimRecord(row, "peer-review", &review.Input, &review.ID, &review.RecordedAt,
		&revision.TargetSHA256, &revision.DraftSHA256, &supersedesID, &review.Current)
	if err != nil {
		return PeerReview{}, err
	}
	revision.ClaimID = claimID
	if revision != review.Input.PeerReviewRevision || supersedesID != review.Input.SupersedesReviewID {
		return PeerReview{}, fmt.Errorf("stored peer review %q has inconsistent revision or supersession", review.ID)
	}
	if err := validatePeerReview(review.Input); err != nil {
		return PeerReview{}, fmt.Errorf("stored peer review %q failed validation: %v", review.ID, err)
	}
	return review, nil
}
