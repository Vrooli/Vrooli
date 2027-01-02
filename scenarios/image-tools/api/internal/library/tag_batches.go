package library

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

func (r *SQLRepository) AssignUserTag(ctx context.Context, owner, library, asset, label string) (Tag, error) {
	return r.assignUserTag(ctx, owner, library, onePhoto(asset), label)
}

func (r *SQLRepository) BatchAssignUserTag(ctx context.Context, owner, library string, ids []string, label string) (int, error) {
	if _, err := r.assignUserTag(ctx, owner, library, photoBatch(ids), label); err != nil {
		return 0, err
	}
	return len(ids), nil
}

func (r *SQLRepository) assignUserTag(ctx context.Context, owner, library string, photos catalogPhotos, label string) (Tag, error) {
	name, err := parseCatalogLabel(label)
	if err != nil {
		return Tag{}, err
	}
	return withCatalogPhotos(ctx, r, owner, library, photos, func(tx *sql.Tx, ids string) (Tag, error) {
		now := time.Now().UTC()
		id, err := upsertUserTag(ctx, tx, library, ids, name, now.Format(timestampFormat))
		if err != nil {
			return Tag{}, err
		}
		event := "user_tags_assigned"
		if photos.target != "" {
			event = "user_tag_assigned"
		}
		item := Tag{ID: id, LibraryID: library, Label: name.text, AssignmentSource: "user", ReviewState: "accepted", Confidence: 1, CreatedAt: now}
		return item, recordLibraryAudit(ctx, tx, library, event, photos.target, id, len(photos.ids), "")
	})
}

func (r *SQLRepository) RemoveUserTag(ctx context.Context, owner, library, asset, tag string) error {
	return r.setTagRemoved(ctx, owner, library, asset, tag, true)
}

func (r *SQLRepository) RestoreUserTag(ctx context.Context, owner, library, asset, tag string) error {
	return r.setTagRemoved(ctx, owner, library, asset, tag, false)
}

func (r *SQLRepository) setTagRemoved(ctx context.Context, owner, library, asset, tag string, removed bool) error {
	if tag == "" {
		return ErrInvalid
	}
	_, err := withCatalogPhotos(ctx, r, owner, library, onePhoto(asset), func(tx *sql.Tx, ids string) (int, error) {
		return updateTagAssignments(ctx, tx, library, tag, asset, ids, removed)
	})
	return err
}

func (r *SQLRepository) BatchRemoveUserTag(ctx context.Context, owner, library string, ids []string, label string) (int, error) {
	return r.setBatchTagRemoved(ctx, owner, library, ids, label, true)
}

func (r *SQLRepository) BatchRestoreUserTag(ctx context.Context, owner, library string, ids []string, label string) (int, error) {
	return r.setBatchTagRemoved(ctx, owner, library, ids, label, false)
}

func (r *SQLRepository) setBatchTagRemoved(ctx context.Context, owner, library string, assets []string, label string, removed bool) (int, error) {
	name, err := parseCatalogLabel(label)
	if err != nil {
		return 0, err
	}
	return withCatalogPhotos(ctx, r, owner, library, photoBatch(assets), func(tx *sql.Tx, ids string) (int, error) {
		tag, err := tagIDByLabel(ctx, tx, library, name.key)
		if errors.Is(err, ErrNotFound) {
			return 0, nil
		}
		if err != nil {
			return 0, err
		}
		return updateTagAssignments(ctx, tx, library, tag, "", ids, removed)
	})
}

func (r *SQLRepository) RemoveUserTagAcrossLibrary(ctx context.Context, owner, library, label string) (int, error) {
	return r.setUserTagRemovedAcrossLibrary(ctx, owner, library, label, true)
}

func (r *SQLRepository) RestoreUserTagAcrossLibrary(ctx context.Context, owner, library, label string) (int, error) {
	return r.setUserTagRemovedAcrossLibrary(ctx, owner, library, label, false)
}

func (r *SQLRepository) setUserTagRemovedAcrossLibrary(ctx context.Context, owner, library, label string, removed bool) (int, error) {
	name, err := parseCatalogLabel(label)
	if err != nil {
		return 0, err
	}
	return withLibraryTx(ctx, r, strings.TrimSpace(owner), library, func(tx *sql.Tx) (int, error) {
		tag, err := tagIDByLabel(ctx, tx, library, name.key)
		if err != nil {
			return 0, err
		}
		return updateTagAssignments(ctx, tx, library, tag, "", nil, removed)
	})
}

// Only the explicit whole-library operations pass a null selection. A batch
// with no changes succeeds with count zero. A missing single assignment or
// an already completed whole-library change retains its not-found response.
func updateTagAssignments(ctx context.Context, tx *sql.Tx, library, tag, target string, ids any, removed bool) (int, error) {
	action := "restored"
	var timestamp any
	if removed {
		action = "removed"
		timestamp = time.Now().UTC().Format(timestampFormat)
	}
	count, err := changedRows(tx.ExecContext(ctx, `UPDATE photo_asset_tag SET removed_at=?
  WHERE library_id=? AND tag_id=? AND assignment_source='user' AND (removed_at IS NULL)=?
  AND (? IS NULL OR asset_id IN (SELECT value FROM json_each(?)))`, timestamp, library, tag, removed, ids, ids))
	if err != nil {
		return 0, err
	}
	if count == 0 {
		if target != "" || ids == nil {
			return 0, ErrNotFound
		}
		return 0, nil
	}
	event, outcome := "user_tags_"+action, ""
	if target != "" {
		event = "user_tag_" + action
	}
	if ids == nil {
		outcome = "collection"
	}
	return count, recordLibraryAudit(ctx, tx, library, event, target, tag, count, outcome)
}
