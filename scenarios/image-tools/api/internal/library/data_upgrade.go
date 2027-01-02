package library

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"strings"
)

//go:embed data_import_assets.sql
var transferDDL string

// Old inventories lacked privacy flags. Freeze the current restriction on
// matching originals. Missing sources remain unavailable for download.
func upgradeTransfer(ctx context.Context, db sqlTransactor) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exports, imports string
	err = tx.QueryRowContext(ctx, `SELECT
 COALESCE((SELECT sql FROM sqlite_master WHERE type='table' AND name='photo_data_export_item'),''),
 COALESCE((SELECT sql FROM sqlite_master WHERE type='table' AND name='photo_data_import_asset'),'')`).Scan(&exports, &imports)
	if err != nil {
		return err
	}
	if exports != "" && !strings.Contains(exports, "private INTEGER") {
		if _, err = tx.ExecContext(ctx, `ALTER TABLE photo_data_export_item ADD COLUMN private INTEGER NOT NULL DEFAULT 0 CHECK(private IN (0,1));
   UPDATE photo_data_export_item AS i SET private=COALESCE((SELECT MAX(a.private,photo_cover(a.facts_json,a.private))
   FROM photo_asset a WHERE a.library_id=i.library_id AND a.id=i.asset_id AND a.sha256=i.expected_sha256),1);`); err != nil {
			return fmt.Errorf("retain export privacy: %w", err)
		}
	}
	if imports != "" {
		if err = upgradeTransferInventory(ctx, tx, imports); err != nil {
			return fmt.Errorf("upgrade package media checkpoints: %w", err)
		}
	}
	return tx.Commit()
}

// This checkpoint table has no foreign key dependants. Widen its format
// CHECK in place while retaining the run, its lease and every saved outcome.
func upgradeTransferInventory(ctx context.Context, tx *sql.Tx, ddl string) error {
	if !strings.Contains(ddl, "private INTEGER") {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE photo_data_import_asset ADD COLUMN private INTEGER NOT NULL DEFAULT 0 CHECK(private IN (0,1))`); err != nil {
			return err
		}
	}
	if strings.Contains(ddl, "'webm'") {
		return nil
	}
	const fields = "run_id,library_id,asset_sequence,asset_key,sha256,size_bytes,format,state,outcome_code,destination_asset_id,updated_at,private"
	_, err := tx.ExecContext(ctx, `ALTER TABLE photo_data_import_asset RENAME TO previous_transfer_asset;
 DROP INDEX IF EXISTS idx_photo_data_import_asset_state;`+transferDDL+
		"INSERT INTO photo_data_import_asset("+fields+") SELECT "+fields+" FROM previous_transfer_asset; DROP TABLE previous_transfer_asset;")
	return err
}
