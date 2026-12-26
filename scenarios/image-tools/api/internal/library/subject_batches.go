package library

import (
	"context"
	"database/sql"
	"time"
)

func (r *SQLRepository) AssignSubject(ctx context.Context, owner, library, subject, asset string) error {
	_, err := r.changeSubjectMembership(ctx, owner, library, subject, onePhoto(asset), false)
	return err
}

func (r *SQLRepository) RemoveSubjectAssignment(ctx context.Context, owner, library, subject, asset string) error {
	_, err := r.changeSubjectMembership(ctx, owner, library, subject, onePhoto(asset), true)
	return err
}

func (r *SQLRepository) BatchAssignSubject(ctx context.Context, owner, library, subject string, ids []string) (int, error) {
	return r.changeSubjectMembership(ctx, owner, library, subject, photoBatch(ids), false)
}

func (r *SQLRepository) BatchRemoveSubject(ctx context.Context, owner, library, subject string, ids []string) (int, error) {
	return r.changeSubjectMembership(ctx, owner, library, subject, photoBatch(ids), true)
}

func (r *SQLRepository) changeSubjectMembership(ctx context.Context, owner, library, subject string, photos catalogPhotos, remove bool) (int, error) {
	if subject == "" {
		return 0, ErrInvalid
	}
	return withCatalogPhotos(ctx, r, owner, library, photos, func(tx *sql.Tx, ids string) (int, error) {
		if _, err := subjectInLibrary(ctx, tx, library, subject); err != nil {
			return 0, err
		}
		action := "assigned"
		var count int
		var err error
		if remove {
			action = "removed"
			count, err = changedRows(tx.ExecContext(ctx, `DELETE FROM photo_asset_subject
    WHERE library_id=? AND subject_id=? AND asset_id IN (SELECT value FROM json_each(?))`, library, subject, ids))
		} else {
			count, err = changedRows(tx.ExecContext(ctx, `INSERT INTO photo_asset_subject(library_id,asset_id,subject_id,assignment_source,created_at)
    SELECT ?,value,?,'user',? FROM json_each(?) WHERE true ON CONFLICT(asset_id,subject_id) DO NOTHING`,
				library, subject, time.Now().UTC().Format(timestampFormat), ids))
		}
		if err != nil {
			return 0, err
		}
		if count == 0 {
			if remove && photos.target != "" {
				return 0, ErrNotFound
			}
			return 0, nil
		}
		if photos.target != "" {
			return count, recordLibraryAudit(ctx, tx, library, "subject_asset_"+action, photos.target, subject, 0, "")
		}
		return count, recordLibraryAudit(ctx, tx, library, "subject_assets_"+action, subject, "", count, "")
	})
}
