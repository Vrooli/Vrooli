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

// An omitted field keeps that photo's current value. A supplied false, zero
// or empty note is an intentional edit. Existing PUT and POST callers replace
// the entire review, including those zero values.
type reviewFields struct {
	Rating      *int    `json:"rating"`
	Favorite    *bool   `json:"favorite"`
	ReviewState *string `json:"review_state"`
	Note        *string `json:"note"`
}

func fullReview(v AssetReview) reviewFields {
	return reviewFields{Rating: &v.Rating, Favorite: &v.Favorite, ReviewState: &v.ReviewState, Note: &v.Note}
}

func (f reviewFields) validate() error {
	if f == (reviewFields{}) {
		return ErrInvalid
	}
	v := AssetReview{ReviewState: "unreviewed"}
	if f.Rating != nil {
		v.Rating = *f.Rating
	}
	if f.ReviewState != nil {
		v.ReviewState = *f.ReviewState
	}
	if f.Note != nil {
		v.Note = *f.Note
	}
	return validateAssetReview(v)
}

func (r *SQLRepository) SaveAssetReview(ctx context.Context, owner, library, asset string, review AssetReview) (AssetReview, error) {
	at, err := r.writeReviews(ctx, owner, library, onePhoto(asset), fullReview(review))
	if err != nil {
		return AssetReview{}, err
	}
	review.LibraryID, review.AssetID, review.UpdatedAt = library, asset, &at
	return review, nil
}

func (r *SQLRepository) BatchSaveAssetReview(ctx context.Context, owner, library string, ids []string, review AssetReview) (int, error) {
	if _, err := r.writeReviews(ctx, owner, library, photoBatch(ids), fullReview(review)); err != nil {
		return 0, err
	}
	return len(ids), nil
}

func (r *SQLRepository) writeReviews(ctx context.Context, owner, library string, photos catalogPhotos, f reviewFields) (time.Time, error) {
	if err := f.validate(); err != nil {
		return time.Time{}, err
	}
	return withCatalogPhotos(ctx, r, owner, library, photos, func(tx *sql.Tx, ids string) (time.Time, error) {
		now := time.Now().UTC()
		// Resolve missing fields inside the write. A phone setting a favourite
		// cannot overwrite a note just saved from another device.
		_, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_review(library_id,asset_id,rating,favorite,review_state,note,updated_at)
 SELECT ?1,value,COALESCE(?2,0),COALESCE(?3,0),COALESCE(?4,'unreviewed'),COALESCE(?5,''),?6 FROM json_each(?7) WHERE true
 ON CONFLICT(library_id,asset_id) DO UPDATE SET rating=COALESCE(?2,rating),favorite=COALESCE(?3,favorite),
 review_state=COALESCE(?4,review_state),note=COALESCE(?5,note),updated_at=excluded.updated_at`,
			library, f.Rating, f.Favorite, f.ReviewState, f.Note, now.Format(timestampFormat), ids)
		if err != nil {
			return time.Time{}, fmt.Errorf("photo library: save reviews: %w", err)
		}
		event, outcome := "asset_reviews_changed", ""
		if photos.target != "" {
			event = "asset_review_changed"
		}
		if f.ReviewState != nil {
			outcome = *f.ReviewState
		}
		return now, recordLibraryAudit(ctx, tx, library, event, photos.target, "", len(photos.ids), outcome)
	})
}

func validateAssetReview(review AssetReview) error {
	if review.Rating < 0 || review.Rating > 5 || !validReviewState(review.ReviewState) || utf8.RuneCountInString(review.Note) > 2000 {
		return ErrInvalid
	}
	return nil
}
