package catalog

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// The catalog is the product, so its content is versioned data rather than a Go
// literal. A single head snapshot keeps upgrades simple: rows are upserted by
// id, and their content hash avoids rewriting unchanged records.
//
//go:embed catalog.json
var catalogFile []byte

// seedFile is the shipped catalog snapshot.
type seedFile struct {
	Version  int       `json:"version"`
	Note     string    `json:"note"`
	Surfaces []Surface `json:"surfaces"`
	Styles   []Style   `json:"styles"`
}

// Origins a row can carry. Seed rows are ours to upgrade; operator rows are
// never overwritten and never deleted, because losing an operator's authored
// style to a routine upgrade is the worst failure this table can have.
const (
	OriginSeed     = "seed"
	OriginOperator = "operator"
)

func loadCatalog() (seedFile, error) {
	var file seedFile
	if err := json.Unmarshal(catalogFile, &file); err != nil {
		return seedFile{}, fmt.Errorf("catalog: parse catalog.json: %w", err)
	}
	if file.Version <= 0 {
		return seedFile{}, fmt.Errorf("catalog: catalog.json declares no version")
	}
	if len(file.Styles) == 0 && len(file.Surfaces) == 0 {
		return seedFile{}, fmt.Errorf("catalog: catalog.json is empty")
	}
	return file, nil
}

// Seed reconciles shipped rows against the head snapshot. Operator rows are
// left exactly as authored, and absent catalog rows are never deleted.
func (s *Store) Seed(ctx context.Context) error {
	if err := s.migrate(ctx); err != nil {
		return err
	}
	catalog, err := loadCatalog()
	if err != nil {
		return err
	}
	for _, surface := range catalog.Surfaces {
		if err := s.upsertSurface(ctx, surface, catalog.Version); err != nil {
			return fmt.Errorf("catalog: seed v%d surface %q: %w", catalog.Version, surface.ID, err)
		}
	}
	for _, style := range catalog.Styles {
		if err := s.upsertStyle(ctx, style, catalog.Version); err != nil {
			return fmt.Errorf("catalog: seed v%d style %q: %w", catalog.Version, style.ID, err)
		}
	}
	if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO backdrop_seed_versions(version, applied_on) VALUES(?, datetime('now'))`, catalog.Version); err != nil {
		return fmt.Errorf("catalog: record seed version %d: %w", catalog.Version, err)
	}
	// The settled catalog, not each version it passed through, is what anyone
	// renders from — so subject coherence is judged here, over the final rows.
	// A style whose subject no generator depicts and which no later seed
	// version corrected would substitute a different picture under the
	// requested name, which is the failure this check exists to make impossible.
	styles, err := s.ListStyles(ctx, "", "", "", "", "")
	if err != nil {
		return fmt.Errorf("catalog: read back seeded styles: %w", err)
	}
	for _, style := range styles {
		if style.Origin == OriginOperator {
			// An operator's row was validated when they wrote it, and refusing
			// to start over one they can no longer reach would be worse than
			// carrying it.
			continue
		}
		if err := ValidateSubjectCoherence(style); err != nil {
			return fmt.Errorf("catalog: head catalog is not coherent: %w", err)
		}
		if err := ValidateTierCoherence(style); err != nil {
			return fmt.Errorf("catalog: head catalog is not coherent: %w", err)
		}
	}
	return nil
}

// migrate brings an older install's schema up to what the current seed needs.
// Every statement is additive and idempotent: this runs on every start, and a
// column that already exists must not be an error.
func (s *Store) migrate(ctx context.Context) error {
	// An install without origin tracking can contain both shipped rows and
	// operator edits made in place. Guessing `seed` from the row's ID destroys
	// authored work on the next Seed call. Preserve legacy rows by default and
	// promote only rows whose complete pre-origin representation matches a
	// shipped seed version.
	stylesHadOrigin, err := s.hasColumn(ctx, "backdrop_styles", "origin")
	if err != nil {
		return fmt.Errorf("catalog: inspect style origin column: %w", err)
	}
	surfacesHadOrigin, err := s.hasColumn(ctx, "backdrop_surfaces", "origin")
	if err != nil {
		return fmt.Errorf("catalog: inspect surface origin column: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS backdrop_seed_versions (version INTEGER PRIMARY KEY, applied_on TEXT NOT NULL)`); err != nil {
		return fmt.Errorf("catalog: create seed version table: %w", err)
	}
	// SQLite has no ADD COLUMN IF NOT EXISTS, and a duplicate-column error here
	// is the expected steady state rather than a failure.
	for _, stmt := range []string{
		`ALTER TABLE backdrop_styles ADD COLUMN parent_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE backdrop_styles ADD COLUMN treatment_params TEXT NOT NULL DEFAULT '{}'`,
		`ALTER TABLE backdrop_styles ADD COLUMN quality TEXT NOT NULL DEFAULT 'null'`,
		`ALTER TABLE backdrop_styles ADD COLUMN inks TEXT NOT NULL DEFAULT '{}'`,
		// The default is the honest answer for every row that predates the
		// column: each one was drawn in-process by a generator, which is
		// exactly what the procedural tier means. Backfilling it as unknown
		// would make the router refuse styles that have always worked.
		`ALTER TABLE backdrop_styles ADD COLUMN quality_tier TEXT NOT NULL DEFAULT 'procedural'`,
		// An empty spec is the honest answer for every row that predates the
		// column: it drew one plate carrying the whole picture, which is what
		// EffectivePlateSpec materialises from an absent declaration.
		`ALTER TABLE backdrop_styles ADD COLUMN plate_spec TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE backdrop_styles ADD COLUMN origin TEXT NOT NULL DEFAULT 'operator'`,
		`ALTER TABLE backdrop_styles ADD COLUMN seed_version INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE backdrop_surfaces ADD COLUMN origin TEXT NOT NULL DEFAULT 'operator'`,
		`ALTER TABLE backdrop_surfaces ADD COLUMN seed_version INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE backdrop_styles ADD COLUMN content_hash TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE backdrop_surfaces ADD COLUMN content_hash TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE backdrop_surfaces ADD COLUMN safe_zones TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE backdrop_surfaces ADD COLUMN formats TEXT NOT NULL DEFAULT '["image/png"]'`,
		`ALTER TABLE backdrop_surfaces ADD COLUMN alpha_allowed INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE backdrop_surfaces ADD COLUMN dpi INTEGER NOT NULL DEFAULT 72`,
	} {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil && !isDuplicateColumn(err) {
			return fmt.Errorf("catalog: migrate schema: %w", err)
		}
	}
	if !stylesHadOrigin {
		if err := s.promoteUnmodifiedLegacySeedStyles(ctx); err != nil {
			return fmt.Errorf("catalog: classify pre-origin styles: %w", err)
		}
	}
	if !surfacesHadOrigin {
		if err := s.promoteUnmodifiedLegacySeedSurfaces(ctx); err != nil {
			return fmt.Errorf("catalog: classify pre-origin surfaces: %w", err)
		}
	}
	// `payload` was a whole-style JSON copy written beside the columns it
	// duplicated. Nothing ever read it back — ListStyles reconstructs a style
	// from the typed columns — so it was a second authority for the same fact,
	// silently drifting from the first. It is dropped rather than maintained.
	//
	// This is not cosmetic: the column is NOT NULL with no default, so an
	// install created before this migration rejects every seed insert until it
	// goes. A fresh install never had it, which is exactly why the unit suite
	// could not see the failure and a real upgrade could.
	if _, err := s.db.ExecContext(ctx, `ALTER TABLE backdrop_styles DROP COLUMN payload`); err != nil && !isMissingColumn(err) {
		return fmt.Errorf("catalog: drop legacy payload column: %w", err)
	}
	return nil
}

func (s *Store) hasColumn(ctx context.Context, table, column string) (bool, error) {
	rows, err := s.db.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var cid, notnull, pk int
		var name, kind string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &kind, &notnull, &defaultValue, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

// promoteUnmodifiedLegacySeedStyles classifies legacy rows by their recorded
// content, never by ID alone. The legacy payload column is intentionally not
// trusted: it was a duplicate copy and could drift from the typed columns.
func (s *Store) promoteUnmodifiedLegacySeedStyles(ctx context.Context) error {
	catalog, err := loadCatalog()
	if err != nil {
		return err
	}
	known := map[string][]Style{}
	for _, style := range catalog.Styles {
		known[style.ID] = append(known[style.ID], style)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,version,role,subject,lineage,strategy,treatments,placements,regions,contrast_threshold,scaffold,generation,parent_id,treatment_params FROM backdrop_styles`)
	if err != nil {
		return err
	}
	type legacyStyle struct {
		ID, Name, Role, Subject, Lineage, Strategy                                       string
		Version                                                                          int
		Treatments, Placements, Regions, Scaffold, Generation, ParentID, TreatmentParams string
		ContrastThreshold                                                                float64
	}
	var candidates []string
	for rows.Next() {
		var raw legacyStyle
		if err := rows.Scan(&raw.ID, &raw.Name, &raw.Version, &raw.Role, &raw.Subject, &raw.Lineage, &raw.Strategy, &raw.Treatments, &raw.Placements, &raw.Regions, &raw.ContrastThreshold, &raw.Scaffold, &raw.Generation, &raw.ParentID, &raw.TreatmentParams); err != nil {
			_ = rows.Close()
			return err
		}
		var stored Style
		stored.ID, stored.Name, stored.Version, stored.Role = raw.ID, raw.Name, raw.Version, raw.Role
		stored.Subject, stored.Lineage, stored.Strategy = raw.Subject, raw.Lineage, raw.Strategy
		stored.ContrastThreshold, stored.ParentID = raw.ContrastThreshold, raw.ParentID
		if err := json.Unmarshal([]byte(raw.Treatments), &stored.Treatments); err != nil {
			continue
		}
		if err := json.Unmarshal([]byte(raw.Placements), &stored.Placements); err != nil {
			continue
		}
		if err := json.Unmarshal([]byte(raw.Regions), &stored.Regions); err != nil {
			continue
		}
		if strings.TrimSpace(raw.Scaffold) != "" && raw.Scaffold != "null" {
			var v ScaffoldBinding
			if json.Unmarshal([]byte(raw.Scaffold), &v) != nil {
				continue
			}
			stored.Scaffold = &v
		}
		if strings.TrimSpace(raw.Generation) != "" && raw.Generation != "null" {
			var v GenerationBlock
			if json.Unmarshal([]byte(raw.Generation), &v) != nil {
				continue
			}
			stored.Generation = &v
		}
		if err := json.Unmarshal([]byte(raw.TreatmentParams), &stored.TreatmentParams); err != nil {
			continue
		}
		for _, seed := range known[raw.ID] {
			if sameLegacyStyle(stored, seed) {
				candidates = append(candidates, raw.ID)
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, id := range candidates {
		if _, err := s.db.ExecContext(ctx, `UPDATE backdrop_styles SET origin=? WHERE id=?`, OriginSeed, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) promoteUnmodifiedLegacySeedSurfaces(ctx context.Context) error {
	catalog, err := loadCatalog()
	if err != nil {
		return err
	}
	known := map[string][]Surface{}
	for _, surface := range catalog.Surfaces {
		known[surface.ID] = append(known[surface.ID], surface)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,kind,width,height,placements,authority,confirmed_on FROM backdrop_surfaces`)
	if err != nil {
		return err
	}
	var candidates []string
	for rows.Next() {
		var stored Surface
		var placements string
		if err := rows.Scan(&stored.ID, &stored.Name, &stored.Kind, &stored.Width, &stored.Height, &placements, &stored.Authority, &stored.ConfirmedOn); err != nil {
			_ = rows.Close()
			return err
		}
		if err := json.Unmarshal([]byte(placements), &stored.Placements); err != nil {
			continue
		}
		for _, seed := range known[stored.ID] {
			if stored.ID == seed.ID && stored.Name == seed.Name && stored.Kind == seed.Kind && stored.Width == seed.Width &&
				stored.Height == seed.Height && reflectJSONEqual(stored.Placements, seed.Placements) && stored.Authority == seed.Authority && stored.ConfirmedOn == seed.ConfirmedOn {
				candidates = append(candidates, stored.ID)
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, id := range candidates {
		if _, err := s.db.ExecContext(ctx, `UPDATE backdrop_surfaces SET origin=? WHERE id=?`, OriginSeed, id); err != nil {
			return err
		}
	}
	return nil
}

func sameLegacyStyle(stored, seed Style) bool {
	return stored.ID == seed.ID && stored.Name == seed.Name && stored.Version == seed.Version &&
		stored.Role == seed.Role && stored.Subject == seed.Subject && stored.Lineage == seed.Lineage &&
		stored.Strategy == seed.Strategy && stored.ParentID == seed.ParentID &&
		reflectJSONEqual(stored.Treatments, seed.Treatments) && reflectJSONEqual(stored.Placements, seed.Placements) &&
		reflectJSONEqual(stored.Regions, seed.Regions) && stored.ContrastThreshold == seed.ContrastThreshold &&
		reflectJSONEqual(stored.Scaffold, seed.Scaffold) && reflectJSONEqual(stored.Generation, seed.Generation) &&
		reflectJSONEqual(stored.TreatmentParams, seed.TreatmentParams)
}

func reflectJSONEqual(a, b any) bool {
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	return err == nil && string(left) == string(right)
}

func isDuplicateColumn(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "duplicate column name")
}

func isMissingColumn(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "no such column") || strings.Contains(text, "cannot drop")
}

// upsertStyle writes one seed row, refusing to disturb operator-authored work.
func (s *Store) upsertStyle(ctx context.Context, v Style, version int) error {
	if err := validateStyle(&v); err != nil {
		return err
	}
	hash, err := contentHash(v)
	if err != nil {
		return err
	}
	var origin string
	var currentHash string
	err = s.db.QueryRowContext(ctx, `SELECT origin,content_hash FROM backdrop_styles WHERE id=?`, v.ID).Scan(&origin, &currentHash)
	switch {
	case err == sql.ErrNoRows:
		return s.insertStyle(ctx, v, OriginSeed, version, hash)
	case err != nil:
		return err
	case origin == OriginOperator:
		// The operator owns this id now. Upgrading it would silently discard
		// their art direction, which is a worse outcome than a stale row.
		return nil
	case currentHash == hash:
		return nil
	}
	_, err = s.db.ExecContext(ctx, `UPDATE backdrop_styles SET name=?,version=?,role=?,subject=?,lineage=?,strategy=?,treatments=?,placements=?,regions=?,contrast_threshold=?,scaffold=?,generation=?,parent_id=?,treatment_params=?,inks=?,quality=?,quality_tier=?,plate_spec=?,seed_version=?,content_hash=? WHERE id=? AND origin=?`,
		v.Name, styleVersion(v), v.Role, v.Subject, v.Lineage, v.Strategy, mustJSON(v.Treatments), mustJSON(v.Placements), mustJSON(v.Regions), v.ContrastThreshold, mustJSON(v.Scaffold), mustJSON(v.Generation), v.ParentID, mustJSON(v.TreatmentParams), mustJSON(v.Inks), mustJSON(v.Quality), v.EffectiveQualityTier(), mustJSON(v.PlateSpec), version, hash, v.ID, OriginSeed)
	return err
}

func (s *Store) upsertSurface(ctx context.Context, v Surface, version int) error {
	if err := validateSurface(v); err != nil {
		return err
	}
	hash, err := contentHash(v)
	if err != nil {
		return err
	}
	var origin string
	var currentHash string
	err = s.db.QueryRowContext(ctx, `SELECT origin,content_hash FROM backdrop_surfaces WHERE id=?`, v.ID).Scan(&origin, &currentHash)
	switch {
	case err == sql.ErrNoRows:
		return s.insertSurface(ctx, v, OriginSeed, version, hash)
	case err != nil:
		return err
	case origin == OriginOperator:
		return nil
	case currentHash == hash:
		return nil
	}
	_, err = s.db.ExecContext(ctx, `UPDATE backdrop_surfaces SET name=?,kind=?,width=?,height=?,placements=?,authority=?,confirmed_on=?,safe_zones=?,formats=?,alpha_allowed=?,dpi=?,seed_version=?,content_hash=? WHERE id=? AND origin=?`,
		v.Name, v.Kind, v.Width, v.Height, mustJSON(v.Placements), v.Authority, v.ConfirmedOn, mustJSON(v.SafeZones), mustJSON(v.Formats), v.AlphaAllowed, v.DPI, version, hash, v.ID, OriginSeed)
	return err
}

func contentHash(v any) (string, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:]), nil
}

// SeedVersion reports the highest seed version this binary carries. `status`
// prints it so an operator can tell an install that is behind from one that is
// current without reading the database.
func SeedVersion() (int, error) {
	catalog, err := loadCatalog()
	if err != nil {
		return 0, err
	}
	return catalog.Version, nil
}

// AppliedSeedVersion reports the highest seed version this install has applied.
func (s *Store) AppliedSeedVersion(ctx context.Context) (int, error) {
	var v sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(version) FROM backdrop_seed_versions`).Scan(&v); err != nil {
		return 0, err
	}
	if !v.Valid {
		return 0, nil
	}
	return int(v.Int64), nil
}
