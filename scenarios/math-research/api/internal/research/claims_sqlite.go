package research

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

func (s *SQLiteRepository) InsertReviewedClaim(ctx context.Context, input ReviewedClaimInput, recordedAt time.Time) (ReviewedClaim, error) {
	id, payload, err := claimRecordPayload("claim", input)
	if err != nil {
		return ReviewedClaim{}, err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO reviewed_claims (id, snapshot_id, input_json, recorded_at)
		VALUES (?, ?, ?, ?) ON CONFLICT (id) DO NOTHING`,
		id, input.CatalogSnapshotID, payload, recordedAt.UnixNano())
	if err != nil {
		return ReviewedClaim{}, err
	}
	return s.GetReviewedClaim(ctx, id)
}

func (s *SQLiteRepository) GetReviewedClaim(ctx context.Context, id string) (ReviewedClaim, error) {
	return scanReviewedClaim(s.db.QueryRowContext(ctx, `
		SELECT id, snapshot_id, input_json, recorded_at FROM reviewed_claims WHERE id = ?`, id))
}

func (s *SQLiteRepository) ListReviewedClaims(ctx context.Context, snapshotID, afterID string, limit int) ([]ReviewedClaim, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, snapshot_id, input_json, recorded_at FROM reviewed_claims
		WHERE snapshot_id = ? AND id > ? ORDER BY id LIMIT ?`, snapshotID, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var claims []ReviewedClaim
	for rows.Next() {
		claim, err := scanReviewedClaim(rows)
		if err != nil {
			return nil, err
		}
		claims = append(claims, claim)
	}
	return claims, rows.Err()
}

func (s *SQLiteRepository) InsertResearchReplay(ctx context.Context, input ResearchReplayInput, recordedAt time.Time) (ResearchReplay, error) {
	id, payload, err := claimRecordPayload("replay", input)
	if err != nil {
		return ResearchReplay{}, err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO research_replays (claim_id, id, input_json, recorded_at)
		VALUES (?, ?, ?, ?) ON CONFLICT (claim_id, id) DO NOTHING`,
		input.ClaimID, id, payload, recordedAt.UnixNano())
	if err != nil {
		return ResearchReplay{}, err
	}
	return s.GetResearchReplay(ctx, input.ClaimID, id)
}

func (s *SQLiteRepository) GetResearchReplay(ctx context.Context, claimID, id string) (ResearchReplay, error) {
	return scanResearchReplay(s.db.QueryRowContext(ctx, `
		SELECT id, claim_id, input_json, recorded_at FROM research_replays
		WHERE claim_id = ? AND id = ?`, claimID, id))
}

func (s *SQLiteRepository) ListResearchReplays(ctx context.Context, claimID, afterID string, limit int) ([]ResearchReplay, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, claim_id, input_json, recorded_at FROM research_replays
		WHERE claim_id = ? AND id > ? ORDER BY id LIMIT ?`, claimID, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var replays []ResearchReplay
	for rows.Next() {
		replay, err := scanResearchReplay(rows)
		if err != nil {
			return nil, err
		}
		replays = append(replays, replay)
	}
	return replays, rows.Err()
}

type claimRow interface {
	Scan(...any) error
}

func scanReviewedClaim(row claimRow) (ReviewedClaim, error) {
	var claim ReviewedClaim
	snapshotID, err := scanClaimRecord(row, "claim", &claim.Input, &claim.ID, &claim.RecordedAt)
	if err == nil && snapshotID != claim.Input.CatalogSnapshotID {
		err = fmt.Errorf("stored claim %q has a different snapshot ID", claim.ID)
	}
	return claim, err
}

func scanResearchReplay(row claimRow) (ResearchReplay, error) {
	var replay ResearchReplay
	claimID, err := scanClaimRecord(row, "replay", &replay.Input, &replay.ID, &replay.RecordedAt)
	if err == nil && claimID != replay.Input.ClaimID {
		err = fmt.Errorf("stored replay %q has a different claim ID", replay.ID)
	}
	return replay, err
}

func scanClaimRecord(row claimRow, kind string, input any, id *string, recordedAt *time.Time, additional ...any) (string, error) {
	var relationID, payload string
	var nanos int64
	if err := row.Scan(append([]any{id, &relationID, &payload, &nanos}, additional...)...); err != nil {
		return "", notFound(err)
	}
	if err := json.Unmarshal([]byte(payload), input); err != nil {
		return "", err
	}
	canonicalID, canonicalPayload, err := claimRecordPayload(kind, input)
	if err != nil {
		return "", err
	}
	if *id != canonicalID || payload != canonicalPayload {
		return "", fmt.Errorf("stored %s %q has inconsistent contents", kind, *id)
	}
	*recordedAt = time.Unix(0, nanos).UTC()
	return relationID, nil
}
