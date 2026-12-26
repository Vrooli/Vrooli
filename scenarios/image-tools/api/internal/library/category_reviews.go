package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"image-tools/internal/photocategories"
)

const suggestionFields = `id,library_id,asset_id,category,evidence_labels_json,confidence,model_id,model_version,
 artifact_identity_status,artifact_id,artifact_revision,artifact_digest_kind,artifact_digest,source_job_id,review_state,created_at`

func scanSuggestion(row rowScanner) (CategorySuggestion, error) {
	var item CategorySuggestion
	var evidence, created string
	err := row.Scan(&item.ID, &item.LibraryID, &item.AssetID, &item.Category, &evidence, &item.Confidence, &item.ModelID, &item.ModelVersion,
		&item.ArtifactIdentityStatus, &item.ArtifactID, &item.ArtifactRevision, &item.ArtifactDigestKind, &item.ArtifactDigest, &item.SourceJobID, &item.ReviewState, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return item, ErrNotFound
	}
	if err != nil {
		return item, err
	}
	if err := json.Unmarshal([]byte(evidence), &item.EvidenceLabels); err != nil {
		return item, err
	}
	item.CreatedAt, err = time.Parse(timestampFormat, created)
	return item, err
}

func (r *SQLRepository) ListCategorySuggestions(ctx context.Context, owner, library, asset string) ([]CategorySuggestion, error) {
	if err := r.requireOwnedAsset(ctx, owner, library, asset); err != nil {
		return nil, err
	}
	return categorySuggestions(ctx, r.read, library, asset)
}

func categorySuggestions(ctx context.Context, db SQLReader, library, asset string) ([]CategorySuggestion, error) {
	return libraryRows(ctx, db, scanSuggestion, `SELECT `+suggestionFields+` FROM photo_category_suggestion
 WHERE library_id=? AND asset_id=? ORDER BY category,created_at DESC,id DESC`, library, asset)
}

func (r *SQLRepository) ListCategoryReviewAggregates(ctx context.Context, ownerKey, libraryID string, limit int) ([]CategoryReviewAggregate, error) {
	if limit < 1 || limit > 501 {
		return nil, ErrInvalid
	}
	if err := r.requireOwnedLibrary(ctx, ownerKey, libraryID); err != nil {
		return nil, err
	}
	return libraryRows(ctx, r.read, scanCategoryCounts, `SELECT category,model_id,model_version,artifact_identity_status,artifact_id,artifact_revision,artifact_digest_kind,artifact_digest,
COUNT(*) FILTER (WHERE review_state='suggested'),
COUNT(*) FILTER (WHERE review_state='accepted'),
COUNT(*) FILTER (WHERE review_state='rejected'),COUNT(*)
FROM photo_category_suggestion WHERE library_id=?
GROUP BY category,model_id,model_version,artifact_identity_status,artifact_id,artifact_revision,artifact_digest_kind,artifact_digest
ORDER BY category,model_id,model_version,artifact_identity_status,artifact_id,artifact_revision,artifact_digest_kind,artifact_digest LIMIT ?`, libraryID, limit)
}

func scanCategoryCounts(row rowScanner) (CategoryReviewAggregate, error) {
	var item CategoryReviewAggregate
	err := row.Scan(&item.Category, &item.ModelID, &item.ModelVersion, &item.ArtifactIdentityStatus,
		&item.ArtifactID, &item.ArtifactRevision, &item.ArtifactDigestKind, &item.ArtifactDigest,
		&item.SuggestedCount, &item.AcceptedCount, &item.RejectedCount, &item.TotalCount)
	return item, err
}

// A rerun may refresh pending evidence. It must never replace the evidence
// or job attribution that a person already accepted or rejected.
const saveSuggestion = `INSERT INTO photo_category_suggestion(` + suggestionFields + `)
 VALUES(?,?,?,?,?,0,?,?,?,?,?,?,?,?,'suggested',?)
 ON CONFLICT(asset_id,category,model_id,model_version) DO UPDATE SET
  evidence_labels_json=excluded.evidence_labels_json,artifact_identity_status=excluded.artifact_identity_status,
  artifact_id=excluded.artifact_id,artifact_revision=excluded.artifact_revision,
  artifact_digest_kind=excluded.artifact_digest_kind,artifact_digest=excluded.artifact_digest,
  source_job_id=excluded.source_job_id,created_at=excluded.created_at
 WHERE photo_category_suggestion.review_state='suggested'`

func (r *SQLRepository) SaveCategorySuggestions(ctx context.Context, owner, library, asset, model, job string, p CategoryJobProvenance, evidence map[string][]string) ([]CategorySuggestion, error) {
	model = strings.TrimSpace(model)
	job = strings.TrimSpace(job)
	p.ModelVersion = strings.TrimSpace(p.ModelVersion)
	if _, err := uuid.Parse(job); err != nil || model == "" || len(model) > 120 || !p.validProvenance() || !validCategoryEvidence(evidence) {
		return nil, ErrInvalid
	}
	return withCatalogPhotos(ctx, r, owner, library, onePhoto(asset), func(tx *sql.Tx, _ string) ([]CategorySuggestion, error) {
		now := time.Now().UTC().Format(timestampFormat)
		for _, category := range slices.Sorted(maps.Keys(evidence)) {
			labels, err := json.Marshal(evidence[category])
			if err != nil {
				return nil, err
			}
			_, err = tx.ExecContext(ctx, saveSuggestion, uuid.NewString(), library, asset, category, string(labels), model, p.ModelVersion,
				p.ArtifactIdentityStatus, p.ArtifactID, p.ArtifactRevision, p.ArtifactDigestKind, p.ArtifactDigest, job, now)
			if err != nil {
				return nil, fmt.Errorf("photo library: save category suggestion: %w", err)
			}
		}
		return categorySuggestions(ctx, tx, library, asset)
	})
}

func (r *SQLRepository) ReviewCategorySuggestion(ctx context.Context, owner, library, asset, suggestion, state string) (CategorySuggestion, error) {
	if asset == "" || suggestion == "" || (state != "accepted" && state != "rejected") {
		return CategorySuggestion{}, ErrInvalid
	}
	return withLibraryTx(ctx, r, owner, library, func(tx *sql.Tx) (CategorySuggestion, error) {
		item, err := scanSuggestion(tx.QueryRowContext(ctx, `UPDATE photo_category_suggestion SET review_state=?
   WHERE id=? AND library_id=? AND asset_id=? RETURNING `+suggestionFields, state, suggestion, library, asset))
		if err != nil {
			return CategorySuggestion{}, err
		}
		return item, recordLibraryAudit(ctx, tx, library, "category_suggestion_reviewed", suggestion, asset, 1, state)
	})
}

func (r *SQLRepository) GetCategoryOverride(ctx context.Context, ownerKey, libraryID, assetID string) (CategoryOverride, error) {
	if err := r.requireOwnedAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return CategoryOverride{}, err
	}
	override := CategoryOverride{LibraryID: libraryID, AssetID: assetID, Categories: []string{}}
	var categoriesJSON, updatedAt string
	err := r.db.QueryRowContext(ctx, `SELECT categories_json,updated_at FROM photo_asset_category_override WHERE library_id=? AND asset_id=?`, libraryID, assetID).Scan(&categoriesJSON, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return override, nil
	}
	if err != nil {
		return CategoryOverride{}, fmt.Errorf("photo library: read category override: %w", err)
	}
	if err := json.Unmarshal([]byte(categoriesJSON), &override.Categories); err != nil {
		return CategoryOverride{}, fmt.Errorf("photo library: decode category override: %w", err)
	}
	if override.Categories == nil {
		override.Categories = []string{}
	}
	override.OverrideSet = true
	parsedUpdatedAt, err := time.Parse(timestampFormat, updatedAt)
	if err != nil {
		return CategoryOverride{}, fmt.Errorf("photo library: parse category override time: %w", err)
	}
	override.UpdatedAt = &parsedUpdatedAt
	return override, nil
}

func normalizeCategoryOverride(categories []string) ([]string, []byte, error) {
	if len(categories) > photocategories.Count() {
		return nil, nil, ErrInvalid
	}
	seen := make(map[string]struct{}, len(categories))
	for _, category := range categories {
		if !photocategories.IsKnown(category) {
			return nil, nil, ErrInvalid
		}
		if _, exists := seen[category]; exists {
			return nil, nil, ErrInvalid
		}
		seen[category] = struct{}{}
	}
	normalized := append([]string{}, categories...)
	slices.Sort(normalized)
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return nil, nil, fmt.Errorf("photo library: encode category override: %w", err)
	}
	return normalized, encoded, nil
}

func (r *SQLRepository) SetCategoryOverride(ctx context.Context, owner, library, asset string, categories []string) (CategoryOverride, error) {
	return r.saveOverrides(ctx, owner, library, onePhoto(asset), categories)
}

func (r *SQLRepository) BatchSetCategoryOverrides(ctx context.Context, owner, library string, assets, categories []string) (int, error) {
	if _, err := r.saveOverrides(ctx, owner, library, photoBatch(assets), categories); err != nil {
		return 0, err
	}
	return len(assets), nil
}

// An explicit empty list is a real override. Only clearing the override
// returns a photo to model suggestions.
func (r *SQLRepository) saveOverrides(ctx context.Context, owner, library string, photos catalogPhotos, categories []string) (CategoryOverride, error) {
	categories, encoded, err := normalizeCategoryOverride(categories)
	if err != nil {
		return CategoryOverride{}, err
	}
	return withCatalogPhotos(ctx, r, owner, library, photos, func(tx *sql.Tx, ids string) (CategoryOverride, error) {
		now := time.Now().UTC()
		_, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_category_override(library_id,asset_id,categories_json,updated_at)
   SELECT ?,value,?,? FROM json_each(?) WHERE true
   ON CONFLICT(library_id,asset_id) DO UPDATE SET categories_json=excluded.categories_json,updated_at=excluded.updated_at`,
			library, string(encoded), now.Format(timestampFormat), ids)
		if err != nil {
			return CategoryOverride{}, fmt.Errorf("photo library: save category overrides: %w", err)
		}
		event, quantity := "asset_category_overrides_set", len(photos.ids)
		if photos.target != "" {
			event, quantity = "asset_category_override_set", len(categories)
		}
		item := CategoryOverride{LibraryID: library, AssetID: photos.target, Categories: categories, UpdatedAt: &now, OverrideSet: true}
		return item, recordLibraryAudit(ctx, tx, library, event, photos.target, "", quantity, "user")
	})
}

func (r *SQLRepository) ClearCategoryOverride(ctx context.Context, owner, library, asset string) error {
	_, err := r.clearOverrides(ctx, owner, library, onePhoto(asset))
	return err
}

func (r *SQLRepository) BatchClearCategoryOverrides(ctx context.Context, owner, library string, assets []string) (int, error) {
	return r.clearOverrides(ctx, owner, library, photoBatch(assets))
}

func (r *SQLRepository) clearOverrides(ctx context.Context, owner, library string, photos catalogPhotos) (int, error) {
	return withCatalogPhotos(ctx, r, owner, library, photos, func(tx *sql.Tx, ids string) (int, error) {
		count, err := changedRows(tx.ExecContext(ctx, `DELETE FROM photo_asset_category_override
    WHERE library_id=? AND asset_id IN (SELECT value FROM json_each(?))`, library, ids))
		if err != nil || count == 0 {
			return 0, err
		}
		event := "asset_category_overrides_cleared"
		if photos.target != "" {
			event = "asset_category_override_cleared"
		}
		return count, recordLibraryAudit(ctx, tx, library, event, photos.target, "", count, "model_suggestions_restored")
	})
}
