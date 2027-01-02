package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
)

// Only called in an owner-checked transaction after matching the committed asset.
func (b transferBatch) apply(ctx context.Context, asset string, p portableRecord) (string, error) {
	switch v := p.value.(type) {
	case *locationLine:
		return b.location(ctx, asset, v)
	case *subjectLine:
		return b.subject(ctx, asset, v)
	case *albumLine:
		return b.album(ctx, asset, v)
	case *reviewLine:
		return b.review(ctx, asset, v.PhotoDataImportReviewValue)
	case *overrideLine:
		return b.override(ctx, asset, v.Categories)
	case *tagLine:
		if p.origin == "" && v.userTag() {
			return b.tag(ctx, asset, v)
		}
	}
	return b.storeEvidence(ctx, asset, p)
}
func sameAssignment(equal bool) (string, error) {
	if equal {
		return "already_applied", nil
	}
	return "destination_conflict", nil
}
func (b transferBatch) audit(ctx context.Context, action, asset, related string, count int, detail string) (string, error) {
	return "applied", recordLibraryAudit(ctx, b.tx, b.library, action, asset, related, count, detail)
}
func (b transferBatch) location(ctx context.Context, asset string, v *locationLine) (string, error) {
	var folder string
	err := b.tx.QueryRowContext(ctx, `SELECT destination_folder_id FROM photo_data_import_folder_map WHERE run_id=? AND library_id=? AND source_folder_label=?`, b.run, b.library, v.FolderLabel).Scan(&folder)
	if errors.Is(err, sql.ErrNoRows) {
		return "unsupported_kind", nil
	}
	if err != nil {
		return "", err
	}
	var existing, modified, imported string
	err = b.tx.QueryRowContext(ctx, `SELECT asset_id,source_modified_at,imported_at FROM photo_asset_location
 WHERE library_id=? AND source_folder_id=? AND relative_path=?`, b.library, folder, v.RelativePath).Scan(&existing, &modified, &imported)
	if err == nil {
		return sameAssignment(existing == asset && modified == v.SourceModifiedAt && imported == v.ImportedAt)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	result, err := b.tx.ExecContext(ctx, `INSERT INTO photo_asset_location(id,library_id,source_folder_id,asset_id,relative_path,source_modified_at,imported_at)
 SELECT ?,library_id,id,?,?,?,? FROM photo_source_folder WHERE id=? AND library_id=? AND removed_at IS NULL`, uuid.NewString(), asset, v.RelativePath, v.SourceModifiedAt, v.ImportedAt, folder, b.library)
	if err != nil {
		return "", err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return "destination_conflict", err
	}
	return b.audit(ctx, "package_import_location_added", asset, folder, 1, "package_import")
}

func (b transferBatch) album(ctx context.Context, asset string, v *albumLine) (string, error) {
	_, err := b.tx.ExecContext(ctx, `INSERT INTO photo_album(id,library_id,label,label_key,created_at,updated_at)
 VALUES(?,?,?,?,?,?) ON CONFLICT(library_id,label_key) DO NOTHING`, uuid.NewString(), b.library, norm.NFC.String(v.Label), v.NormalizedLabel, b.stamp, b.stamp)
	if err != nil {
		return "", err
	}
	stamp := v.AddedAt
	if stamp == "" {
		stamp = b.stamp
	}
	var album string
	err = b.tx.QueryRowContext(ctx, `INSERT INTO photo_album_asset(album_id,library_id,asset_id,added_at)
 SELECT id,library_id,?,? FROM photo_album WHERE library_id=? AND label_key=?
 ON CONFLICT(album_id,asset_id) DO NOTHING RETURNING album_id`, asset, stamp, b.library, v.NormalizedLabel).Scan(&album)
	if errors.Is(err, sql.ErrNoRows) {
		return "already_applied", nil
	}
	if err != nil {
		return "", err
	}
	return b.audit(ctx, "album_membership_added", asset, album, 1, "package_import")
}
func (b transferBatch) subject(ctx context.Context, asset string, v *subjectLine) (string, error) {
	var subject string
	err := b.tx.QueryRowContext(ctx, `INSERT INTO photo_subject(id,library_id,kind,label,normalized_label,created_at)
 VALUES(?,?,?,?,?,?) ON CONFLICT(library_id,kind,normalized_label) DO NOTHING RETURNING id`,
		uuid.NewString(), b.library, v.Kind, norm.NFC.String(v.Label), v.NormalizedLabel, b.stamp).Scan(&subject)
	if errors.Is(err, sql.ErrNoRows) {
		err = b.tx.QueryRowContext(ctx, "SELECT id FROM photo_subject WHERE library_id=? AND kind=? AND normalized_label=?", b.library, v.Kind, v.NormalizedLabel).Scan(&subject)
	} else if err == nil {
		err = recordLibraryAudit(ctx, b.tx, b.library, "subject_created", subject, "", 0, v.Kind)
	}
	if err != nil {
		return "", err
	}
	var assigned string
	err = b.tx.QueryRowContext(ctx, `SELECT created_at FROM photo_asset_subject WHERE library_id=? AND asset_id=? AND subject_id=?`, b.library, asset, subject).Scan(&assigned)
	if err == nil {
		return sameAssignment(assigned == v.AssignedAt)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	_, err = b.tx.ExecContext(ctx, `INSERT INTO photo_asset_subject(library_id,asset_id,subject_id,assignment_source,created_at) VALUES(?,?,?,'user',?)`, b.library, asset, subject, v.AssignedAt)
	if err != nil {
		return "", err
	}
	return b.audit(ctx, "subject_asset_assigned", asset, subject, 0, "package_import")
}
func (b transferBatch) tag(ctx context.Context, asset string, v *tagLine) (string, error) {
	_, err := b.tx.ExecContext(ctx, `INSERT INTO photo_tag(id,library_id,label,normalized_label,created_at)
 VALUES(?,?,?,?,?) ON CONFLICT(library_id,normalized_label) DO NOTHING`, uuid.NewString(), b.library, norm.NFC.String(v.Label), v.NormalizedLabel, b.stamp)
	if err != nil {
		return "", err
	}
	var tag string
	err = b.tx.QueryRowContext(ctx, "SELECT id FROM photo_tag WHERE library_id=? AND normalized_label=?", b.library, v.NormalizedLabel).Scan(&tag)
	if err != nil {
		return "", err
	}
	var same bool
	err = b.tx.QueryRowContext(ctx, `SELECT confidence=1 AND model_id='' AND review_state='accepted' AND removed_at IS NULL AND created_at=?
 FROM photo_asset_tag WHERE library_id=? AND asset_id=? AND tag_id=? AND assignment_source='user'`, v.CreatedAt, b.library, asset, tag).Scan(&same)
	if err == nil {
		return sameAssignment(same)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	_, err = b.tx.ExecContext(ctx, `INSERT INTO photo_asset_tag(library_id,asset_id,tag_id,assignment_source,confidence,model_id,review_state,created_at)
 VALUES(?,?,?,'user',1.0,'','accepted',?)`, b.library, asset, tag, v.CreatedAt)
	if err != nil {
		return "", err
	}
	return b.audit(ctx, "user_tag_assigned", asset, tag, 1, "package_import")
}

// Preview and application compare against the destination independently.
// An earlier preview never authorizes overwriting a later change.
func compareReview(ctx context.Context, q SQLExecutor, library, asset string, v PhotoDataImportReviewValue) (string, error) {
	var dest PhotoDataImportReviewValue
	err := q.QueryRowContext(ctx, `SELECT rating,favorite,review_state,note FROM photo_asset_review WHERE library_id=? AND asset_id=?`, library, asset).
		Scan(&dest.Rating, &dest.Favorite, &dest.ReviewState, &dest.Note)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if photoImportReviewIsEmpty(v) {
			return "source_review_empty", nil
		}
		return "will_apply_to_empty_destination", nil
	case err != nil:
		return "", err
	case photoImportReviewIsEmpty(v):
		return "source_review_empty_destination_preserved", nil
	case dest == v:
		return "already_equal", nil
	case photoImportReviewIsEmpty(dest):
		return "will_apply_to_empty_destination", nil
	default:
		return "conflict_owner_choice_required", nil
	}
}
func compareOverride(ctx context.Context, q SQLExecutor, library, asset string, source []byte) (string, error) {
	var raw string
	err := q.QueryRowContext(ctx, `SELECT categories_json FROM photo_asset_category_override WHERE library_id=? AND asset_id=?`, library, asset).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "will_apply_to_unset_destination", nil
	}
	if err != nil {
		return "", err
	}
	var categories []string
	if err = json.Unmarshal([]byte(raw), &categories); err != nil {
		return "", err
	}
	_, dest, err := normalizeCategoryOverride(categories)
	if err != nil {
		return "", err
	}
	if string(dest) == string(source) {
		return "already_equal", nil
	}
	return "conflict_owner_choice_required", nil
}
func preservedOutcome(comparison, policy string) string {
	switch comparison {
	case "source_review_empty", "source_review_empty_destination_preserved":
		return "source_empty"
	case "already_equal":
		return "already_applied"
	case "conflict_owner_choice_required":
		if policy != "replace" {
			return "destination_conflict"
		}
	}
	return ""
}
func (b transferBatch) review(ctx context.Context, asset string, v PhotoDataImportReviewValue) (string, error) {
	comparison, err := compareReview(ctx, b.tx, b.library, asset, v)
	if outcome := preservedOutcome(comparison, b.reviewPolicy); err != nil || outcome != "" {
		return outcome, err
	}
	_, err = b.tx.ExecContext(ctx, `INSERT INTO photo_asset_review(library_id,asset_id,rating,favorite,review_state,note,updated_at) VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(library_id,asset_id) DO UPDATE SET rating=excluded.rating,favorite=excluded.favorite,review_state=excluded.review_state,note=excluded.note,updated_at=excluded.updated_at`,
		b.library, asset, v.Rating, v.Favorite, v.ReviewState, v.Note, b.stamp)
	if err != nil {
		return "", err
	}
	return b.audit(ctx, "asset_review_changed", asset, "", 1, v.ReviewState)
}
func (b transferBatch) override(ctx context.Context, asset string, categories []string) (string, error) {
	_, source, err := normalizeCategoryOverride(categories)
	if err != nil {
		return "", err
	}
	comparison, err := compareOverride(ctx, b.tx, b.library, asset, source)
	if outcome := preservedOutcome(comparison, b.overridePolicy); err != nil || outcome != "" {
		return outcome, err
	}
	_, err = b.tx.ExecContext(ctx, `INSERT INTO photo_asset_category_override(library_id,asset_id,categories_json,updated_at) VALUES(?,?,?,?)
 ON CONFLICT(library_id,asset_id) DO UPDATE SET categories_json=excluded.categories_json,updated_at=excluded.updated_at`, b.library, asset, string(source), b.stamp)
	if err != nil {
		return "", err
	}
	return b.audit(ctx, "asset_category_override_set", asset, "", len(categories), "user")
}
