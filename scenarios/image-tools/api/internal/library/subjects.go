package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

func subjectInLibrary(ctx context.Context, tx *sql.Tx, library, id string) (Subject, error) {
	return scanSubject(tx.QueryRowContext(ctx, `SELECT id,library_id,kind,label,created_at
 FROM photo_subject WHERE library_id=? AND id=?`, library, id))
}

func insertSubject(ctx context.Context, tx *sql.Tx, library, kind string, name catalogLabel) (Subject, error) {
	item, err := scanSubject(tx.QueryRowContext(ctx, `INSERT INTO photo_subject(id,library_id,kind,label,normalized_label,created_at)
 VALUES(?,?,?,?,?,?) ON CONFLICT(library_id,kind,normalized_label) DO NOTHING
 RETURNING id,library_id,kind,label,created_at`, uuid.NewString(), library, kind, name.text, name.key, time.Now().UTC().Format(timestampFormat)))
	if errors.Is(err, ErrNotFound) {
		return Subject{}, ErrAlreadyExists
	}
	return item, err
}

func (r *SQLRepository) CreateSubject(ctx context.Context, owner, library, kind, label string) (Subject, error) {
	name, err := parseCatalogLabel(label)
	if err != nil || (kind != "person" && kind != "pet") {
		return Subject{}, ErrInvalid
	}
	return withLibraryTx(ctx, r, strings.TrimSpace(owner), library, func(tx *sql.Tx) (Subject, error) {
		item, err := insertSubject(ctx, tx, library, kind, name)
		if errors.Is(err, ErrAlreadyExists) {
			return scanSubject(tx.QueryRowContext(ctx, `SELECT id,library_id,kind,label,created_at
    FROM photo_subject WHERE library_id=? AND kind=? AND normalized_label=?`, library, kind, name.key))
		}
		if err != nil {
			return Subject{}, err
		}
		return item, recordLibraryAudit(ctx, tx, library, "subject_created", item.ID, "", 0, kind)
	})
}

// Only the table name varies. Both relations store the asset ID beside the
// detected region and enforce that association with a composite foreign key.
func subjectRegions(kind string) string {
	if kind == petRegions.subject {
		return petRegions.links
	}
	return faceRegions.links
}

// Copy the memberships and retain their creation dates. A membership key is
// also the parent of a pinned crop and any owner agreements. Delete old keys
// rather than moving those dependent records to another identity.
func moveSubjectPhotos(ctx context.Context, tx *sql.Tx, from Subject, to string, selected any) (int, int, error) {
	const match = ` WHERE library_id=? AND subject_id=? AND (? IS NULL OR asset_id IN (SELECT value FROM json_each(?)))`
	args := []any{to, from.LibraryID, from.ID, selected, selected}
	photos, err := changedRows(tx.ExecContext(ctx, `INSERT INTO photo_asset_subject(library_id,asset_id,subject_id,assignment_source,created_at)
 SELECT library_id,asset_id,?,assignment_source,created_at FROM photo_asset_subject`+match+`
 ON CONFLICT(asset_id,subject_id) DO NOTHING`, args...))
	if err != nil {
		return 0, 0, fmt.Errorf("photo library: copy subject assignments: %w", err)
	}
	regions, err := changedRows(tx.ExecContext(ctx, `UPDATE `+subjectRegions(from.Kind)+` SET subject_id=?`+match, args...))
	if err != nil {
		return 0, 0, fmt.Errorf("photo library: move region assignments: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM photo_asset_subject`+match, args[1:]...); err != nil {
		return 0, 0, err
	}
	return photos, regions, nil
}

// Merging two groups is a union. Photos already in the target stay there.
func (r *SQLRepository) MergeSubjects(ctx context.Context, owner, library, sourceID, targetID string) (Subject, error) {
	if sourceID == "" || targetID == "" || sourceID == targetID {
		return Subject{}, ErrInvalid
	}
	return withLibraryTx(ctx, r, strings.TrimSpace(owner), library, func(tx *sql.Tx) (Subject, error) {
		source, err := subjectInLibrary(ctx, tx, library, sourceID)
		if err != nil {
			return Subject{}, err
		}
		target, err := subjectInLibrary(ctx, tx, library, targetID)
		if err != nil {
			return Subject{}, err
		}
		if source.Kind != target.Kind {
			return Subject{}, ErrInvalid
		}
		if _, _, err := moveSubjectPhotos(ctx, tx, source, targetID, nil); err != nil {
			return Subject{}, err
		}
		if err := requireChange(tx.ExecContext(ctx, `DELETE FROM photo_subject WHERE library_id=? AND id=?`, library, sourceID)); err != nil {
			return Subject{}, err
		}
		return target, recordLibraryAudit(ctx, tx, library, "subject_merged", sourceID, targetID, 0, source.Kind)
	})
}

// A split always creates a new group. A photo linked only by its region must
// still appear in that group's gallery, once even if several regions moved.
func (r *SQLRepository) SplitSubject(ctx context.Context, owner, library, sourceID, label string, assets []string) (SubjectSplitResult, error) {
	name, err := parseCatalogLabel(label)
	if err != nil || sourceID == "" {
		return SubjectSplitResult{}, ErrInvalid
	}
	return withCatalogPhotos(ctx, r, strings.TrimSpace(owner), library, photoBatch(assets), func(tx *sql.Tx, ids string) (SubjectSplitResult, error) {
		source, err := subjectInLibrary(ctx, tx, library, sourceID)
		if err != nil {
			return SubjectSplitResult{}, err
		}
		target, err := insertSubject(ctx, tx, library, source.Kind, name)
		if err != nil {
			return SubjectSplitResult{}, err
		}
		photos, regions, err := moveSubjectPhotos(ctx, tx, source, target.ID, ids)
		if err != nil {
			return SubjectSplitResult{}, err
		}
		if photos+regions == 0 {
			return SubjectSplitResult{}, ErrNotFound
		}
		added, err := changedRows(tx.ExecContext(ctx, `INSERT INTO photo_asset_subject(library_id,asset_id,subject_id,assignment_source,created_at)
   SELECT library_id,asset_id,subject_id,'user',? FROM `+subjectRegions(source.Kind)+` WHERE library_id=? AND subject_id=?
   ON CONFLICT(asset_id,subject_id) DO NOTHING`, target.CreatedAt.Format(timestampFormat), library, target.ID))
		if err != nil {
			return SubjectSplitResult{}, err
		}
		result := SubjectSplitResult{Subject: target, MovedPhotoCount: photos + added, MovedRegionCount: regions}
		return result, recordLibraryAudit(ctx, tx, library, "subject_split", sourceID, target.ID, result.MovedPhotoCount, source.Kind)
	})
}

func (r *SQLRepository) DeleteSubject(ctx context.Context, owner, library, id string) error {
	if id == "" {
		return ErrInvalid
	}
	return r.writeLibrary(ctx, owner, library, func(tx *sql.Tx) error {
		if err := eraseSubjectData(ctx, tx, owner, library, id); err != nil {
			return err
		}
		// Deleting a subject cascades through saved searches, assignments and covers.
		if err := requireChange(tx.ExecContext(ctx, `DELETE FROM photo_subject WHERE library_id=? AND id=?`, library, id)); err != nil {
			return err
		}
		return recordLibraryAudit(ctx, tx, library, "subject_deleted", id, "", 0, "")
	})
}

func (r *SQLRepository) ListAssetSubjects(ctx context.Context, ownerKey, libraryID, assetID string) ([]Subject, error) {
	if err := r.requireOwnedAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return nil, err
	}
	return libraryRows(ctx, r.read, func(row rowScanner) (Subject, error) { return scanSubject(row) }, `SELECT s.id,s.library_id,s.kind,s.label,s.created_at
FROM photo_asset_subject a JOIN photo_subject s ON s.id=a.subject_id AND s.library_id=a.library_id
WHERE a.library_id=? AND a.asset_id=? ORDER BY s.kind,s.normalized_label,s.id`, libraryID, assetID)
}
