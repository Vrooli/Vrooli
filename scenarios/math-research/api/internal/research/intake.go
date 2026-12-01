package research

import (
	"context"
	"encoding/hex"
	"fmt"
	"time"
)

type StatementReview struct {
	ProblemID        string    `json:"problem_id"`
	SourceSnapshotID string    `json:"source_snapshot_id,omitempty"`
	SourceSHA256     string    `json:"source_sha256,omitempty"`
	StatementSHA256  string    `json:"statement_sha256"`
	TargetSHA256     string    `json:"target_sha256"`
	Reviewer         string    `json:"reviewer"`
	Notes            string    `json:"notes"`
	ReviewedAt       time.Time `json:"reviewed_at"`
}

// PreviewCatalogEntry captures the publisher inputs used for the snapshot hash.
func (s *Service) PreviewCatalogEntry(ctx context.Context, catalog, externalID string, definitions []int32) (CatalogSnapshot, error) {
	source, err := s.catalog.lookup(ctx, catalog, externalID, definitions)
	if err != nil {
		return CatalogSnapshot{}, err
	}
	return newCatalogSnapshot(source, s.clock.Now())
}

func (s *Service) PreviewCatalogEntryWithPriority(ctx context.Context, catalog, externalID string, definitions []int32, additionalQueries []string) (CatalogSnapshot, CatalogPriorityChecks, error) {
	queries, err := parsePriorityQueries(additionalQueries)
	if err != nil {
		return CatalogSnapshot{}, CatalogPriorityChecks{}, err
	}
	snapshot, err := s.PreviewCatalogEntry(ctx, catalog, externalID, definitions)
	if err != nil {
		return CatalogSnapshot{}, CatalogPriorityChecks{}, err
	}
	return snapshot, s.searchCatalogPriority(ctx, snapshot.Source, queries, nil), nil
}

// SearchCatalogPriority uses the publisher evidence the caller actually pinned.
// The snapshot itself is read offline even when a publisher has changed.
func (s *Service) SearchCatalogPriority(ctx context.Context, snapshotID string, publicQueries []string) (CatalogSnapshot, CatalogPriorityChecks, error) {
	queries, err := parsePriorityQueries(publicQueries)
	if err != nil {
		return CatalogSnapshot{}, CatalogPriorityChecks{}, err
	}
	snapshot, err := s.GetCatalogSnapshot(ctx, snapshotID)
	if err != nil {
		return CatalogSnapshot{}, CatalogPriorityChecks{}, err
	}
	return snapshot, s.searchCatalogPriority(ctx, snapshot.Source, queries, githubVenueQueries(snapshot.Source, queries.palomar)), nil
}

func (s *Service) searchCatalogPriority(ctx context.Context, source CatalogSource, queries additionalPriorityQueries, venueQueries []githubSearchQuery) CatalogPriorityChecks {
	githubDone := make(chan CatalogPriorityCheck, 1)
	go func() {
		check := s.catalog.collectGitHubPriority(ctx, source, venueQueries, queries.githubFiles, queries.githubPulls)
		check.CheckedAt = s.clock.Now().UTC()
		githubDone <- check
	}()
	palomar := s.catalog.checkPriority(ctx, source, queries.palomar)
	palomar.CheckedAt = s.clock.Now().UTC()
	return CatalogPriorityChecks{Palomar: palomar, GitHub: <-githubDone}
}

func (s *Service) ImportCatalogEntry(ctx context.Context, catalog, externalID string, definitions []int32, expectedSHA256 string) (CatalogSnapshot, error) {
	if err := requireDigest("catalog snapshot SHA-256", expectedSHA256); err != nil {
		return CatalogSnapshot{}, err
	}
	snapshot, err := s.PreviewCatalogEntry(ctx, catalog, externalID, definitions)
	if err != nil {
		return CatalogSnapshot{}, err
	}
	if snapshot.SHA256 != expectedSHA256 {
		return CatalogSnapshot{}, fmt.Errorf("%w: the catalog contents changed; inspect the record again (current SHA-256 %s)", ErrPrecondition, snapshot.SHA256)
	}
	return s.repo.InsertCatalogSnapshot(ctx, snapshot)
}

func (s *Service) GetCatalogSnapshot(ctx context.Context, id string) (CatalogSnapshot, error) {
	if err := requireID("catalog snapshot ID", id); err != nil {
		return CatalogSnapshot{}, err
	}
	return s.repo.GetCatalogSnapshot(ctx, id)
}

// RecordStatementReview records the caller's attestation about the exact
// registered statement and Lean target. Catalog intake alone makes no such claim.
func (s *Service) RecordStatementReview(ctx context.Context, review StatementReview) (StatementReview, error) {
	if err := requireDigest("statement SHA-256", review.StatementSHA256); err != nil {
		return StatementReview{}, err
	}
	if err := requireDigest("target SHA-256", review.TargetSHA256); err != nil {
		return StatementReview{}, err
	}
	if err := requireText("reviewer", review.Reviewer); err != nil {
		return StatementReview{}, err
	}
	if len(review.Reviewer) > 256 {
		return StatementReview{}, fmt.Errorf("%w: reviewer must be at most 256 bytes", ErrInvalid)
	}
	if err := requireText("review notes", review.Notes); err != nil {
		return StatementReview{}, err
	}
	p, err := s.GetProblem(ctx, review.ProblemID)
	if err != nil {
		return StatementReview{}, err
	}
	if p.StatementSHA256 != review.StatementSHA256 || p.TargetSHA256 != review.TargetSHA256 {
		return StatementReview{}, fmt.Errorf("%w: review hashes differ from the registered statement or target", ErrPrecondition)
	}
	review.SourceSHA256 = ""
	if review.SourceSnapshotID != "" {
		snapshot, err := s.GetCatalogSnapshot(ctx, review.SourceSnapshotID)
		if err != nil {
			return StatementReview{}, err
		}
		source := snapshot.Source
		if !source.matchesURL(p.SourceURL) {
			return StatementReview{}, fmt.Errorf("%w: registered source URL differs from the catalog snapshot", ErrPrecondition)
		}
		review.SourceSHA256 = snapshot.SHA256
	}
	review.ReviewedAt = s.clock.Now().UTC()
	saved, err := s.repo.InsertStatementReview(ctx, review)
	if err != nil {
		return StatementReview{}, err
	}
	review.ReviewedAt = saved.ReviewedAt
	if saved != review {
		return StatementReview{}, fmt.Errorf("%w: problem %q has a different statement review", ErrConflict, review.ProblemID)
	}
	return saved, nil
}

func requireDigest(label, value string) error {
	if len(value) != 64 {
		return fmt.Errorf("%w: %s must be a lowercase hexadecimal SHA-256 digest", ErrInvalid, label)
	}
	bytes, err := hex.DecodeString(value)
	if err != nil || hex.EncodeToString(bytes) != value {
		return fmt.Errorf("%w: %s must be a lowercase hexadecimal SHA-256 digest", ErrInvalid, label)
	}
	return nil
}
