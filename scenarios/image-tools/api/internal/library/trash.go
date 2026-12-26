package library

import (
	"context"
	"database/sql"
	"fmt"

	"image-tools/internal/access"
	"image-tools/internal/steps"
)

// Step declarations can refer to another picture's original. Restored
// selections live alongside originals outside the job cache. Follow the same
// ref fields as the backup reader and include every saved revision and tool.
// With a library argument, limit this to pictures about to be deleted.
const stepMedia = `
WITH revisions AS MATERIALIZED (
 SELECT r.id,r.definition FROM step_revision r JOIN step_picture p ON p.id=r.picture_id
 WHERE p.owner_key=?1 AND (?2='' OR (p.kind<>'tool' AND p.photo_id IN
    (SELECT id FROM photo_asset WHERE library_id=?2 AND lifecycle_state='trashed')))
)
SELECT result_ref AS ref FROM step_run WHERE revision_id IN (SELECT id FROM revisions)
UNION
SELECT r.ref FROM step_pick p JOIN step_result r ON r.owner_key=p.owner_key AND r.recipe=p.recipe
WHERE p.owner_key=?1 AND p.revision_id IN (SELECT id FROM revisions)
UNION
SELECT j.atom FROM revisions r,json_tree(r.definition) j WHERE j.type='text' AND (j.key='ref' OR j.key GLOB '*_ref')
UNION
SELECT j.atom FROM step_binding b,json_tree(b.choices) j WHERE b.revision_id IN (SELECT id FROM revisions)
 AND j.type='text' AND (j.key='ref' OR j.key GLOB '*_ref')`

// EmptyTrash removes catalog rows atomically. Original and cache file erasure
// is a durable, idempotent second phase. An import and erasure cannot race.
func (h *HTTPHandler) EmptyTrash(ctx context.Context, owner, library string) (int64, error) {
	h.files.Lock()
	defer h.files.Unlock()
	n, err := withLibraryTx(ctx, h.repository, owner, library, func(tx *sql.Tx) (int64, error) {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO photo_erasure(owner_key,sha256,blob_ref)
SELECT ?,sha256,blob_ref FROM photo_asset WHERE library_id=? AND lifecycle_state='trashed'`, owner, library); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM photo_data_export_run WHERE library_id=? AND id IN
(SELECT x.run_id FROM photo_data_export_item x JOIN photo_asset a ON a.id=x.asset_id WHERE a.library_id=? AND a.lifecycle_state='trashed')`, library, library); err != nil {
			return 0, err
		}
		if err := retireRevisions(ctx, tx, owner, library); err != nil {
			return 0, err
		}
		n, err := changedRows(tx.ExecContext(ctx, "DELETE FROM photo_asset WHERE library_id=? AND lifecycle_state='trashed'", library))
		if err != nil {
			return 0, err
		}
		return int64(n), recordLibraryAudit(ctx, tx, library, "trash_emptied", "", "", n, "")
	})
	if err != nil {
		return 0, err
	}
	return n, h.finishErasure(ctx, owner)
}

func scanString(row rowScanner) (string, error) {
	var text string
	err := row.Scan(&text)
	return text, err
}

// Retire the photo's saved revisions and claims atomically. Shared
// recipes and independently saved tools remain under their own owner.
func retireRevisions(ctx context.Context, tx *sql.Tx, owner, library string) error {
	edited, err := libraryRows(ctx, tx, scanString, `SELECT DISTINCT p.photo_id FROM step_picture p JOIN photo_asset a ON p.photo_id=a.id
WHERE p.owner_key=? AND a.library_id=? AND a.lifecycle_state='trashed' AND p.kind<>'tool'`, owner, library)
	if err != nil || len(edited) == 0 {
		return err
	}

	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO photo_erasure(owner_key,sha256,blob_ref)
SELECT ?1,substr(ref,-64),ref FROM (`+stepMedia+`) WHERE (ref GLOB 'library/steps/*' OR ref GLOB 'library/??/*')
 AND length(ref)>=64 AND substr(ref,-64) NOT GLOB '*[^0-9a-f]*'`, owner, library); err != nil {
		return err
	}
	for _, id := range edited {
		if err = steps.DeletePhoto(ctx, tx, owner, id); err != nil {
			return err
		}
	}
	return nil
}

func (h *HTTPHandler) finishErasure(ctx context.Context, owner string) error {
	db := h.repository.db
	// Apply the live reference check again on restart. Another library or
	// saved tool may have acquired the same bytes while erasure was pending.
	if _, err := db.ExecContext(ctx, `DELETE FROM photo_erasure WHERE owner_key=?1 AND blob_ref IN (`+stepMedia+`)`, owner, ""); err != nil {
		return err
	}
	for {
		var sha, key string
		var retained, referenced bool
		err := db.QueryRowContext(ctx, `SELECT sha256,blob_ref,EXISTS(SELECT 1 FROM photo_asset a JOIN photo_library l ON l.id=a.library_id WHERE a.sha256=e.sha256 AND l.owner_key=e.owner_key),
EXISTS(SELECT 1 FROM photo_asset a JOIN photo_library l ON l.id=a.library_id WHERE a.sha256=e.sha256 AND a.blob_ref=e.blob_ref AND l.owner_key=e.owner_key)
FROM photo_erasure e WHERE owner_key=? LIMIT 1`, owner).Scan(&sha, &key, &retained, &referenced)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		if err := h.erase(ctx, sha, key, referenced, retained); err != nil {
			return err
		}
		if err := releaseErasure(ctx, db, owner, key); err != nil {
			return err
		}
	}
}

func (h *HTTPHandler) erase(ctx context.Context, sha, key string, referenced, retained bool) error {
	if !validFileDigest(sha) {
		return ErrInvalid
	}
	if !referenced && (key == originalKey(sha) || key == "library/steps/"+sha) {
		if err := h.blobs.Delete(ctx, key); err != nil {
			return fmt.Errorf("original erasure pending: %w", err)
		}
	}
	if !retained {
		for _, preview := range []string{photoThumbnailKey(sha), tinyKey(sha), "out/photo-thumbnails/v1/" + sha + ".jpg"} {
			if err := h.blobs.Delete(ctx, preview); err != nil {
				return fmt.Errorf("preview erasure pending: %w", err)
			}
		}
	}
	return nil
}

func queueErasure(ctx context.Context, db SQLExecutor, owner, sha, key string) error {
	_, err := db.ExecContext(ctx, "INSERT OR IGNORE INTO photo_erasure(owner_key,sha256,blob_ref) VALUES(?,?,?)", owner, sha, key)
	return err
}

func releaseErasure(ctx context.Context, db SQLExecutor, owner, key string) error {
	_, err := db.ExecContext(ctx, "DELETE FROM photo_erasure WHERE owner_key=? AND blob_ref=?", owner, key)
	return err
}

func (h *HTTPHandler) retryErasure(ctx context.Context) error {
	h.files.Lock()
	defer h.files.Unlock()
	owners, err := libraryRows(ctx, h.repository.read, scanString, "SELECT DISTINCT owner_key FROM photo_erasure")
	if err != nil {
		return err
	}
	for _, owner := range owners {
		if err = h.finishErasure(access.WithOwner(ctx, owner), owner); err != nil {
			return err
		}
	}
	return nil
}
