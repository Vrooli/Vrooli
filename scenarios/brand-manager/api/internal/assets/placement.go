package assets

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// RebasePaths updates the asset index before activation or after offline recovery.
// The archive may have come from a different machine, so derive each local
// path from the same identity as Put instead of trusting a saved prefix.
func RebasePaths(db *sql.DB, base string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query("SELECT id,brand_id,filename,file_path FROM assets")
	if err != nil {
		return err
	}
	defer rows.Close()
	var root *os.Root
	edits := map[string]string{}
	valid := func(s string) bool { return filepath.IsLocal(s) && s != "." && !strings.ContainsAny(s, "/\\:") }
	for rows.Next() {
		var id, brand, name, original string
		if err = rows.Scan(&id, &brand, &name, &original); err != nil {
			return err
		}
		if !valid(brand) || !valid(name) {
			return fmt.Errorf("invalid location for asset %q", id)
		}
		if root == nil {
			root, err = os.OpenRoot(base)
			if err != nil {
				return err
			}
			defer root.Close()
		}
		rel := filepath.Join(brand, name)
		info, err := root.Lstat(rel)
		if err != nil {
			return fmt.Errorf("locate asset %q: %w", id, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unexpected file type for asset %q", id)
		}
		if path := filepath.Join(base, rel); path != original {
			edits[id] = path
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	for id, path := range edits {
		if _, err = tx.Exec("UPDATE assets SET file_path=? WHERE id=?", path, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
