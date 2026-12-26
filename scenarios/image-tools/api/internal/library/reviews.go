package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
)

func assetLifecycle(trashed bool) string {
	if trashed {
		return "trashed"
	}
	return "active"
}

func (r *SQLRepository) SetAssetTrash(ctx context.Context, owner, library, asset string, trashed bool) error {
	_, err := r.setTrash(ctx, owner, library, onePhoto(asset), trashed)
	return err
}

func (r *SQLRepository) SetAssetsTrash(ctx context.Context, owner, library string, ids []string, trashed bool) (int, error) {
	return r.setTrash(ctx, owner, library, photoBatch(ids), trashed)
}

func (r *SQLRepository) setTrash(ctx context.Context, owner, library string, photos catalogPhotos, trashed bool) (int, error) {
	return withCatalogPhotos(ctx, r, owner, library, photos, func(tx *sql.Tx, ids string) (int, error) {
		state := assetLifecycle(trashed)
		timestamp, action := "", "restored"
		if trashed {
			timestamp, action = time.Now().UTC().Format(timestampFormat), "trashed"
		}
		count, err := changedRows(tx.ExecContext(ctx, `UPDATE photo_asset SET lifecycle_state=?,trashed_at=?
   WHERE library_id=? AND id IN (SELECT value FROM json_each(?)) AND lifecycle_state<>?`, state, timestamp, library, ids, state))
		if err != nil || count == 0 {
			return 0, err
		}
		event := "assets_" + action
		if photos.target != "" {
			event = "asset_" + action
		}
		return count, recordLibraryAudit(ctx, tx, library, event, photos.target, "", count, "")
	})
}

func (r *SQLRepository) GetAssetReview(ctx context.Context, ownerKey, libraryID, assetID string) (AssetReview, error) {
	if _, err := r.GetAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return AssetReview{}, err
	}
	item := AssetReview{LibraryID: libraryID, AssetID: assetID, ReviewState: "unreviewed"}
	var favorite int
	var updatedAt string
	err := r.db.QueryRowContext(ctx, `SELECT rating,favorite,review_state,note,updated_at
FROM photo_asset_review WHERE library_id=? AND asset_id=?`, libraryID, assetID).Scan(
		&item.Rating, &favorite, &item.ReviewState, &item.Note, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return item, nil
	}
	if err != nil {
		return AssetReview{}, fmt.Errorf("photo library: get asset review: %w", err)
	}
	item.Favorite = favorite != 0
	parsed, err := time.Parse(timestampFormat, updatedAt)
	if err != nil {
		return AssetReview{}, fmt.Errorf("photo library: parse asset review time: %w", err)
	}
	item.UpdatedAt = &parsed
	return item, nil
}

func (r *SQLRepository) SaveAssetReview(ctx context.Context, owner, library, asset string, review AssetReview) (AssetReview, error) {
	return r.saveReviews(ctx, owner, library, onePhoto(asset), review)
}

func (r *SQLRepository) BatchSaveAssetReview(ctx context.Context, owner, library string, ids []string, review AssetReview) (int, error) {
	if _, err := r.saveReviews(ctx, owner, library, photoBatch(ids), review); err != nil {
		return 0, err
	}
	return len(ids), nil
}

func (r *SQLRepository) saveReviews(ctx context.Context, owner, library string, photos catalogPhotos, review AssetReview) (AssetReview, error) {
	if err := validateAssetReview(review); err != nil {
		return AssetReview{}, err
	}
	return withCatalogPhotos(ctx, r, owner, library, photos, func(tx *sql.Tx, ids string) (AssetReview, error) {
		now := time.Now().UTC()
		_, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_review(library_id,asset_id,rating,favorite,review_state,note,updated_at)
   SELECT ?,value,?,?,?,?,? FROM json_each(?) WHERE true
   ON CONFLICT(library_id,asset_id) DO UPDATE SET rating=excluded.rating,favorite=excluded.favorite,
   review_state=excluded.review_state,note=excluded.note,updated_at=excluded.updated_at`,
			library, review.Rating, review.Favorite, review.ReviewState, review.Note, now.Format(timestampFormat), ids)
		if err != nil {
			return AssetReview{}, fmt.Errorf("photo library: save reviews: %w", err)
		}
		event := "asset_reviews_changed"
		if photos.target != "" {
			event = "asset_review_changed"
		}
		review.LibraryID, review.AssetID, review.UpdatedAt = library, photos.target, &now
		return review, recordLibraryAudit(ctx, tx, library, event, photos.target, "", len(photos.ids), review.ReviewState)
	})
}

func validateAssetReview(review AssetReview) error {
	if review.Rating < 0 || review.Rating > 5 || !validReviewState(review.ReviewState) || utf8.RuneCountInString(review.Note) > 2000 {
		return ErrInvalid
	}
	return nil
}
