package workspace

import (
	"brand-manager/internal/brands"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/schedule"
)

// Rebuild missing or stale Connect lookup rows from committed folders. Existing
// legacy rows retain their original facets until edited through the workspace.
func (s *store) rebuild() error {
	dirs, err := os.ReadDir(filepath.Join(s.root, "brands"))
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		if !dir.IsDir() || !validID.MatchString(dir.Name()) {
			continue
		}
		if err := s.resume(filepath.Join(s.root, "brands", dir.Name())); err != nil {
			return err
		}
		b, err := read(filepath.Join(s.root, "brands", dir.Name(), "brand.json"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if b["archived"] == true {
			continue
		}
		if err := s.rebuildBrand(filepath.Join(s.root, "brands", dir.Name()), b); err != nil {
			return err
		}
	}
	return nil
}

func (s *store) rebuildBrand(dir string, b doc) error {
	if err := repairImport(dir, b); err != nil {
		return err
	}
	var current int
	if err := s.db.QueryRow("SELECT count(*) FROM brands WHERE id=? AND version>=?", b["legacyId"], number(b["ver"])).Scan(&current); err != nil {
		return err
	}
	if current == 0 {
		return s.index(b)
	}
	return nil
}

func str(d doc, key string) string { v, _ := d[key].(string); return v }

func (s *store) index(b doc) error {
	ctx := context.Background()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id := str(b, "legacyId")
	if b["archived"] == true {
		if _, err = tx.Exec("DELETE FROM assignments WHERE brand_id=?", id); err != nil {
			return err
		}
		return tx.Commit()
	}
	repo := brands.NewSQLiteRepository(tx, schedule.System())
	row, err := repo.Get(ctx, id)
	var missing brands.ErrBrandNotFound
	if err != nil && !errors.As(err, &missing) {
		return err
	}
	now := time.Now().UTC()
	if row.ID == "" {
		row.ID = id
		row.CreatedAt = now
	}
	row.UpdatedAt = now
	projectIdentity(&row, b)
	if err := indexBrand(tx, row); err != nil {
		return err
	}
	if err := indexAssignments(tx, id, b, now); err != nil {
		return err
	}
	return tx.Commit()
}

func projectIdentity(row *brands.Brand, b doc) {
	row.Name = str(b, "name")
	row.Identity.DisplayName = row.Name
	row.Description = str(b, "line")
	row.Identity.Tagline = row.Description
	row.Version = number(b["ver"])
	if cols, ok := b["cols"].([]any); ok {
		row.Colors = indexColors(cols)
	}
	if voice, ok := b["voice"].(doc); ok {
		row.Voice.Style = str(voice, "say")
		row.Voice.Keywords = nil
		if keys, ok := voice["words"].([]any); ok {
			for _, k := range keys {
				if word, ok := k.(string); ok {
					row.Voice.Keywords = append(row.Voice.Keywords, word)
				}
			}
		}
	}
	if fonts, ok := b["type"].(doc); ok {
		row.Typography.HeadingFont = str(fonts, "h")
		row.Typography.BodyFont = str(fonts, "b")
		row.Typography.MonoFont = str(fonts, "m")
	}
}

func indexColors(cols []any) brands.Colors {
	var palette brands.Colors
	for i, entry := range cols {
		c, _ := entry.(doc)
		h := str(c, "h")
		if i == 0 {
			palette.Primary = h
		}
		switch str(c, "r") {
		case "Main", "Primary":
			palette.Primary = h
		case "Second", "Secondary":
			palette.Secondary = h
		case "Accent":
			palette.Accent = h
		case "Background":
			palette.Background = h
		case "Panels", "Surface":
			palette.Surface = h
		case "Text":
			palette.Text = h
		case "Error":
			palette.Error = h
		}
	}
	return palette
}

func indexBrand(tx *sql.Tx, row brands.Brand) error {
	id, now := row.ID, row.UpdatedAt
	snapshot, err := json.Marshal(row)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO brands(id,name,description,version,identity,colors,typography,voice,created_at,updated_at)
 VALUES(?,?,?,?,json_extract(?,'$.Identity'),json_extract(?,'$.Colors'),json_extract(?,'$.Typography'),json_extract(?,'$.Voice'),?,?)
 ON CONFLICT(id) DO UPDATE SET name=excluded.name,description=excluded.description,version=excluded.version,
 identity=excluded.identity,colors=excluded.colors,typography=excluded.typography,voice=excluded.voice,updated_at=excluded.updated_at`,
		id, row.Name, row.Description, row.Version, string(snapshot), string(snapshot), string(snapshot), string(snapshot), row.CreatedAt.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	if row.Version > 0 {
		_, err = tx.Exec(`INSERT INTO brand_versions(id,brand_id,version,snapshot,created_at) SELECT ?,?,?,?,? WHERE NOT EXISTS(SELECT 1 FROM brand_versions WHERE brand_id=? AND version=?)`, uuid.NewString(), id, row.Version, string(snapshot), now.Format(time.RFC3339Nano), id, row.Version)
		if err != nil {
			return err
		}
	}
	return nil
}

func indexAssignments(tx *sql.Tx, id string, b doc, now time.Time) error {
	if apps, ok := b["apps"].([]any); ok {
		placeList, err := json.Marshal(apps)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM assignments WHERE brand_id=? AND scenario_name NOT IN (SELECT value FROM json_each(?))", id, string(placeList)); err != nil {
			return err
		}
		versions, _ := b["applied"].(doc)
		for _, app := range apps {
			name, ok := app.(string)
			if !ok || !validID.MatchString(name) {
				return fs.ErrInvalid
			}
			applied := number(b["inApp"])
			if n := number(versions[name]); n > 0 {
				applied = n
			}
			if applied < 1 {
				continue
			}
			_, err = tx.Exec(`INSERT INTO assignments(id,brand_id,scenario_name,brand_version,elements,applied_at) VALUES(?,?,?,?, '["icons"]',?)
    ON CONFLICT(scenario_name) DO UPDATE SET brand_id=excluded.brand_id,brand_version=excluded.brand_version,applied_at=excluded.applied_at
    WHERE brand_id!=excluded.brand_id OR brand_version!=excluded.brand_version`, uuid.NewString(), id, app, applied, now.Format(time.RFC3339Nano))
			if err != nil {
				return err
			}
		}
	}
	return nil
}
