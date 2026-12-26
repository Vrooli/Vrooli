package steps

import (
	"context"
	"database/sql"
)

// DeletePhoto is part of permanently emptying Trash. A cached result remains
// available to every other picture that chose it. Releasing its last claim
// returns it to normal retention, unless the owner explicitly kept the file.
func DeletePhoto(ctx context.Context, tx *sql.Tx, owner, photoID string) error {
	if owner == "" || photoID == "" {
		return ErrNotFound
	}
	var installed, legacy bool
	err := tx.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='step_picture'),
		EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='photo_recipe')`).Scan(&installed, &legacy)
	if err != nil || !installed {
		return err
	}
	const pictures = "SELECT id FROM step_picture WHERE owner_key=? AND photo_id=? AND kind<>'tool'"
	const revisions = "SELECT id FROM step_revision WHERE picture_id IN (" + pictures + ")"
	var running bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM step_run WHERE revision_id IN ("+revisions+") AND status='running')", owner, photoID).Scan(&running); err != nil {
		return err
	}
	if running {
		return ErrConflict
	}
	if legacy {
		// Imported receipts share their picture id. Remove the old row, too,
		// so recovery cannot recreate a deliberately erased picture.
		if _, err := tx.ExecContext(ctx, "DELETE FROM photo_recipe WHERE id IN ("+pictures+")", owner, photoID); err != nil {
			return err
		}
	}
	for _, table := range []string{"step_binding", "step_annotation", "step_run", "step_request", "step_attempt", "step_pick", "output_claim"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE revision_id IN ("+revisions+")", owner, photoID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM step_result WHERE owner_key=? AND NOT EXISTS
	(SELECT 1 FROM step_pick k WHERE k.owner_key=step_result.owner_key AND k.recipe=step_result.recipe)`, owner); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM step_revision WHERE picture_id IN ("+pictures+")", owner, photoID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM step_picture WHERE id IN ("+pictures+")", owner, photoID)
	return err
}
