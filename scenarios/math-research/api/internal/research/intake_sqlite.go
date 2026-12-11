package research

import (
	"context"
	"encoding/json"
	"time"
)

func (s *SQLiteRepository) InsertCatalogSnapshot(ctx context.Context, snapshot CatalogSnapshot) (CatalogSnapshot, error) {
	body, err := json.Marshal(snapshot.Source)
	if err != nil {
		return CatalogSnapshot{}, err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO catalog_snapshots (id, sha256, source_json, captured_at)
		VALUES (?, ?, ?, ?) ON CONFLICT (id) DO NOTHING`,
		snapshot.ID, snapshot.SHA256, string(body), snapshot.CapturedAt.UnixNano())
	if err != nil {
		return CatalogSnapshot{}, err
	}
	return s.GetCatalogSnapshot(ctx, snapshot.ID)
}

func (s *SQLiteRepository) GetCatalogSnapshot(ctx context.Context, id string) (CatalogSnapshot, error) {
	var snapshot CatalogSnapshot
	var body string
	var capturedAt int64
	err := s.db.QueryRowContext(ctx, `
		SELECT id, sha256, source_json, captured_at FROM catalog_snapshots WHERE id = ?`, id).
		Scan(&snapshot.ID, &snapshot.SHA256, &body, &capturedAt)
	if err != nil {
		return CatalogSnapshot{}, notFound(err)
	}
	snapshot.CapturedAt = time.Unix(0, capturedAt).UTC()
	if err := json.Unmarshal([]byte(body), &snapshot.Source); err != nil {
		return CatalogSnapshot{}, err
	}
	if err := validateCatalogSnapshot(snapshot); err != nil {
		return CatalogSnapshot{}, err
	}
	return snapshot, nil
}

func (s *SQLiteRepository) InsertStatementReview(ctx context.Context, review StatementReview) (StatementReview, error) {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO statement_reviews (
			problem_id, source_snapshot_id, source_sha256, statement_sha256, target_sha256, reviewer, notes, reviewed_at
		) VALUES (?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?) ON CONFLICT (problem_id) DO NOTHING`,
		review.ProblemID, review.SourceSnapshotID, review.SourceSHA256, review.StatementSHA256, review.TargetSHA256,
		review.Reviewer, review.Notes, review.ReviewedAt.UnixNano())
	if err != nil {
		return StatementReview{}, err
	}
	p, err := s.GetProblem(ctx, review.ProblemID)
	if err != nil {
		return StatementReview{}, err
	}
	return *p.Review, nil
}
