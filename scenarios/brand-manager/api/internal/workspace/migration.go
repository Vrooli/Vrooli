package workspace

import (
	"brand-manager/internal/brands"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/vrooli/api-core/schedule"
)

type report struct {
	Brands     int   `json:"brands"`
	Candidates int   `json:"candidates"`
	Versions   int   `json:"versions"`
	Files      int   `json:"files"`
	Bytes      int64 `json:"bytes"`
}

func (s *store) migrate() error {
	if err := os.MkdirAll(filepath.Join(s.root, "brands"), 0700); err != nil {
		return err
	}
	summary := filepath.Join(s.root, "studies.json")
	if _, err := os.Stat(summary); err == nil {
		return s.rebuild()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var totals report
	if err := s.importStudies(&totals); err != nil {
		return err
	}
	ctx := context.Background()
	records, err := brands.NewSQLiteRepository(s.db, schedule.System()).List(ctx, brands.ListFilter{})
	if err != nil {
		return err
	}
	for _, record := range records {
		if err = s.importBrand(ctx, record, &totals); err != nil {
			return fmt.Errorf("migrate brand %s: %w", record.ID, err)
		}
	}
	return save(summary, totals, false)
}

func (s *store) importStudies(totals *report) error {
	if repo := os.Getenv("VROOLI_ROOT"); repo != "" && filepath.Base(s.root) == "brand-manager" {
		src := filepath.Join(repo, ".vrooli", "work", "brand-manager-redesign", "logo-studies")
		if _, err := os.Stat(src); err == nil {
			if err = copyStudies(src, filepath.Join(s.root, "studies"), totals); err != nil {
				return err
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

type study struct {
	name     string
	size     int64
	checksum string
	err      error
}

func listStudies(src string) ([]study, error) {
	var files []study
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unexpected study file %s", path)
		}
		name, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		files = append(files, study{name: name})
		return nil
	})
	return files, err
}

// Verify each file after writing. Retain the source names and hashes, including
// unused attempts, to make the import auditable even after an idea is edited.
func copyStudies(src, dst string, t *report) error {
	files, err := listStudies(src)
	if err != nil {
		return err
	}

	// The lifecycle includes the migration in its readiness deadline. Overlap
	// independent file syncs, and only verify files from a previous attempt.
	var workers sync.WaitGroup
	for n := range 8 {
		workers.Go(func() {
			for i := n; i < len(files); i += 8 {
				f := &files[i]
				f.size, f.checksum, f.err = copyStudy(src, dst, f.name)
				if f.err != nil {
					return
				}
			}
		})
	}
	workers.Wait()
	sums := make(map[string]string, len(files))
	for _, f := range files {
		if f.err != nil {
			return f.err
		}
		t.Files++
		t.Bytes += f.size
		sums[filepath.ToSlash(f.name)] = f.checksum
	}
	return save(filepath.Join(dst, "checksums.json"), sums, false)
}

func (s *store) importBrand(ctx context.Context, b brands.Brand, t *report) error {
	apps, inApp, err := s.importAssignments(b.ID)
	if err != nil {
		return err
	}
	id, err := s.importID(b.ID, apps)
	if err != nil {
		return err
	}
	dir := filepath.Join(s.root, "brands", id)
	att, err := s.attempts(b.ID)
	if err != nil {
		return err
	}
	base := doc{"id": id, "legacyId": b.ID, "apps": apps, "att": att, "lock": doc{}, "hist": []doc{}, "st": "approved", "wd": doc{"lay": "side", "font": "Ui", "w": 640, "track": -2, "gap": .3, "up": false}}
	if len(apps) > 0 {
		base["inApp"] = inApp
		base["st"] = "live"
	}
	count, err := s.importVersions(ctx, b.ID, dir, base)
	if err != nil {
		return err
	}
	if err = s.fill(base, b); err != nil {
		return err
	}
	if b.MarkAssetID == "" {
		base["st"] = "name"
	}
	if err = save(filepath.Join(dir, "directions", "original.json"), b, false); err != nil {
		return err
	}
	if err = project(dir, base); err != nil {
		return err
	}
	t.Brands++
	t.Candidates += len(att)
	t.Versions += count
	return nil
}

func (s *store) importAssignments(brandID string) ([]string, int, error) {
	apps := []string{}
	rows, err := s.db.Query("SELECT scenario_name,brand_version FROM assignments WHERE brand_id=? ORDER BY applied_at DESC", brandID)
	if err != nil {
		return nil, 0, err
	}
	inApp := 0
	for rows.Next() {
		var app string
		var v int
		if err = rows.Scan(&app, &v); err != nil {
			rows.Close()
			return nil, 0, err
		}
		if len(apps) == 0 {
			inApp = v
		}
		apps = append(apps, app)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, 0, err
	}
	return apps, inApp, nil
}

func (s *store) importID(brandID string, apps []string) (string, error) {
	id := brandID
	if len(apps) > 0 && validID.MatchString(apps[0]) {
		id = apps[0]
	}
	if !validID.MatchString(id) || !validID.MatchString(brandID) {
		return "", fs.ErrInvalid
	}
	dir := filepath.Join(s.root, "brands", id)
	if existing, err := read(filepath.Join(dir, "brand.json")); err == nil && existing["legacyId"] != brandID {
		id = brandID
	}
	return id, nil
}

func (s *store) importVersions(ctx context.Context, brandID, dir string, base doc) (int, error) {
	versions, err := brands.NewSQLiteVersionRepository(s.db, schedule.System()).ListVersions(ctx, brandID)
	if err != nil {
		return 0, err
	}
	slices.Reverse(versions)
	hist := []doc{}
	for _, v := range versions {
		var snap brands.Brand
		if err = json.Unmarshal([]byte(v.Snapshot), &snap); err != nil {
			return 0, err
		}
		hist = append(hist, doc{"v": v.Version, "d": v.CreatedAt.Format("2006-01-02"), "w": "Imported from brand history"})
		base["hist"] = hist
		if err = s.fill(base, snap); err != nil {
			return 0, err
		}
		if err = save(versionFile(dir, v.Version), base, true); err != nil && !errors.Is(err, fs.ErrExist) {
			return 0, err
		}
	}
	return len(versions), nil
}

const assetPrefix = "api/v1/workspace/assets/"

func (s *store) attempts(id string) ([]doc, error) {
	rows, err := s.db.Query(`SELECT id,asset_id,media_type,concept,prompt,role,model,seed,origin,parent_id,status,note,generation_ref,created_at FROM logo_candidates WHERE brand_id=? ORDER BY created_at,id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []doc{}
	for rows.Next() {
		var key, asset, mime, concept, prompt, role, model, origin, parent, status, note, ref, date string
		var seed int64
		if err = rows.Scan(&key, &asset, &mime, &concept, &prompt, &role, &model, &seed, &origin, &parent, &status, &note, &ref, &date); err != nil {
			return nil, err
		}
		code := map[string]string{"REJECTED": "R", "SUPERSEDED": "S", "PICKED": "P", "PROPOSED": "N"}[status]
		list = append(list, doc{"i": key, "k": key, "assetId": asset, "src": assetPrefix + asset, "c": concept, "s": code, "v": mime == "image/svg+xml", "t": strings.Split(date, "T")[0], "prompt": prompt, "role": role, "model": model, "origin": origin, "parent": parent, "seed": fmt.Sprint(seed), "note": note, "generationRef": ref, "createdAt": date, "mediaType": mime})
	}
	return list, rows.Err()
}

func (s *store) fill(d doc, b brands.Brand) error {
	name := b.Identity.DisplayName
	if name == "" {
		name = b.Name
	}
	line := b.Identity.Tagline
	if line == "" {
		line = b.Description
	}
	d["name"] = name
	d["line"] = line
	d["ver"] = b.Version
	c := b.Colors
	cols := []doc{}
	for _, pair := range [][2]string{{c.Primary, "Main"}, {c.Secondary, "Second"}, {c.Accent, "Accent"}, {c.Background, "Background"}, {c.Surface, "Panels"}, {c.Text, "Text"}, {c.Error, "Error"}} {
		if pair[0] != "" {
			cols = append(cols, doc{"h": pair[0], "n": pair[1], "r": pair[1]})
		}
	}
	d["cols"] = cols
	d["voice"] = doc{"say": strings.TrimSpace(b.Voice.Tone + " " + b.Voice.Style), "words": append([]string{}, b.Voice.Keywords...)}
	d["type"] = doc{"h": "Ui", "b": "Ui", "m": "Jet"}
	delete(d, "fam")
	if b.ProductLineID != "" {
		var lineName string
		if err := s.db.QueryRow("SELECT name FROM product_lines WHERE id=?", b.ProductLineID).Scan(&lineName); err == nil {
			d["fam"] = strings.ToLower(strings.TrimSuffix(lineName, " line"))
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	return s.importArtwork(d, b)
}

func (s *store) importArtwork(d doc, b brands.Brand) error {
	d["m"] = nil
	switch {
	case b.MarkAssetID == "":
	case b.ContainerStyleID == "":
		// Finished icons already include their background.
		d["m"] = doc{"whole": 1, "src": assetPrefix + b.MarkAssetID}
	default:
		a, z, kind := "#ffffff", "#ffffff", "none"
		scale, round, glow := .7, .2237, 0.

		var mode string
		err := s.db.QueryRow(`SELECT background_top,background_bottom,background_kind,mark_scale,corner_ratio,coalesce(json_extract(glow,'$[0].opacity'),0) FROM container_styles WHERE id=?`, b.ContainerStyleID).Scan(&a, &z, &mode, &scale, &round, &glow)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if mode == "gradient" {
			kind = "linear"
		} else if mode == "solid" {
			kind = "solid"
		}
		d["m"] = doc{"src": assetPrefix + b.MarkAssetID, "bg": doc{"kind": kind, "a": a, "b": z, "ang": 180}, "size": scale, "x": 0, "y": 0, "rot": 0, "round": round, "glow": glow, "small": 0}
	}
	d["pub"] = d["m"]
	return nil
}

func copyStudy(src, dst, name string) (int64, string, error) {
	b, err := os.ReadFile(filepath.Join(src, name))
	if err != nil {
		return 0, "", err
	}
	target := filepath.Join(dst, name)
	after, err := os.ReadFile(target)
	if errors.Is(err, fs.ErrNotExist) {
		if err = write(target, b, true); err != nil && !errors.Is(err, fs.ErrExist) {
			return 0, "", err
		}
		after, err = os.ReadFile(target)
	}
	if err != nil {
		return 0, "", err
	}
	sum := sha256.Sum256(b)
	if sum != sha256.Sum256(after) {
		return 0, "", fmt.Errorf("study checksum mismatch: %s", name)
	}
	return int64(len(b)), fmt.Sprintf("%x", sum), nil
}

// Repair only untouched imports made before finished icons were distinguished
// from transparent symbols. Leave approval snapshots and edited drafts intact.
func repairImport(dir string, b doc) error {
	original, err := read(filepath.Join(dir, "directions", "original.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if original["Version"] != b["ver"] || original["ContainerStyleID"] != "" || b["house"] != nil {
		return nil
	}
	return repairArtwork(dir, b, str(original, "MarkAssetID"))
}

func repairArtwork(dir string, b doc, src string) error {
	if src == "" {
		if b["m"] != nil || (b["st"] != "live" && b["st"] != "approved") {
			return nil
		}
		b["st"] = "name"
	} else {
		legacy := doc{"src": assetPrefix + src, "bg": doc{"a": "#ffffff", "b": "#ffffff", "ang": 180, "kind": "none"}, "size": .7, "x": 0, "y": 0, "rot": 0, "round": .2237, "glow": 0, "small": 0}
		before, _ := json.Marshal(legacy)
		current, _ := json.Marshal(b["m"])
		if string(current) != string(before) {
			return nil
		}
		b["m"] = doc{"whole": 1, "src": assetPrefix + src}
		b["pub"] = b["m"]
	}
	return project(dir, b)
}
