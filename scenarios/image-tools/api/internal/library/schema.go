package library

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"
)

//go:embed schema.sql
var schema string

//go:embed asset.sql
var assetDDL string

//go:embed ingest.sql
var ingestDDL string

//go:embed gallery.sql
var galleryDDL string

func Schema() string {
	return assetDDL + schema + transferDDL + ingestDDL + galleryDDL + searchTriggers()
}

// Schema upgrades require a pinned connection for connection-scoped
// PRAGMAs and work with both the routed primary and a new test pool.
type schemaPool interface {
	sqlTransactor
	Conn(context.Context) (*sql.Conn, error)
}

// Upgrade performs non-additive changes before the schema verifier runs.
func Upgrade(ctx context.Context, db schemaPool) error {
	if err := UpgradeAssets(ctx, db); err != nil {
		return err
	}
	if err := upgradeTransfer(ctx, db); err != nil {
		return err
	}
	return upgradeIngest(ctx, db)
}

// UpgradeAssets widens the old image-only check and assigns a stable integer
// key for FTS. SQLite cannot change a CHECK in place. Use a single connection
// before serving requests, temporarily suppress cascades, and verify every
// relationship before committing the replacement table.
func UpgradeAssets(ctx context.Context, db schemaPool) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var ddl string
	err = conn.QueryRowContext(ctx, "SELECT sql FROM sqlite_master WHERE name='photo_asset' AND type='table'").Scan(&ddl)
	if errors.Is(err, sql.ErrNoRows) || strings.Contains(ddl, "seq INTEGER PRIMARY KEY") {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return err
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), "PRAGMA foreign_keys=ON")
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	const previous = "id,library_id,sha256,media_kind,media_type,format,width,height,exif_orientation,size_bytes,blob_ref,metadata_json,lifecycle_state,trashed_at,imported_at"
	_, err = tx.ExecContext(ctx, strings.Replace(assetDDL, "IF NOT EXISTS photo_asset", "photo_asset_upgrade", 1)+
		"INSERT INTO photo_asset_upgrade("+previous+") SELECT "+previous+" FROM photo_asset; DROP TABLE photo_asset; ALTER TABLE photo_asset_upgrade RENAME TO photo_asset;")
	if err != nil {
		return fmt.Errorf("upgrade media table: %w", err)
	}
	var broken int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_foreign_key_check").Scan(&broken); err != nil {
		return err
	}
	if broken != 0 {
		return fmt.Errorf("upgrade media table would break %d relationships", broken)
	}
	return tx.Commit()
}

// Maintain the search document in the mutation transaction, including updates
// from folder imports, local analysis, portable packages and manual edits.
func searchTriggers() string {
	var b strings.Builder
	for _, relation := range []struct{ name, ids string }{
		{"asset", "$.id"},
		{"asset_location", "$.asset_id"},
		{"asset_review", "$.asset_id"},
		{"asset_subject", "$.asset_id"},
		{"asset_tag", "$.asset_id"},
		{"asset_category_override", "$.asset_id"},
		{"category_suggestion", "$.asset_id"},
		{"album_asset", "$.asset_id"},
		{"subject", "SELECT asset_id FROM photo_asset_subject WHERE subject_id=$.id"},
		{"tag", "SELECT asset_id FROM photo_asset_tag WHERE tag_id=$.id"},
		{"album", "SELECT asset_id FROM photo_album_asset WHERE album_id=$.id"},
	} {
		for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
			ref := "NEW"
			if op == "DELETE" {
				ref = "OLD"
			}
			if relation.name == "asset" && op == "DELETE" {
				continue
			}
			ids := strings.ReplaceAll(relation.ids, "$", ref)
			if op == "UPDATE" && relation.name == "asset_location" {
				ids += ",OLD.asset_id"
			}
			fmt.Fprintf(&b, `
CREATE TRIGGER IF NOT EXISTS search_%[1]s_%[2]s AFTER %[2]s ON photo_%[1]s BEGIN
  DELETE FROM photo_search WHERE rowid IN (SELECT seq FROM photo_asset WHERE id IN (%[3]s));
  INSERT INTO photo_search(rowid,body)
  SELECT seq,body FROM photo_search_document WHERE id IN (%[3]s);
END;
`, relation.name, op, ids)
		}
	}
	return b.String()
}
