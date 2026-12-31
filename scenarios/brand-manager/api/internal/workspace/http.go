package workspace

import (
	"brand-manager/internal/assets"
	"brand-manager/internal/generation"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func Register(mux *http.ServeMux, db *sql.DB) error {
	root, err := Root()
	if err != nil {
		return err
	}
	s := &store{root: root, db: db}
	if err = s.migrate(); err != nil {
		return err
	}
	// A library can also arrive via offline recovery. Keep the editor usable
	// for repairs if an external asset volume is incomplete.
	if err = assets.RebasePaths(db, s.assetRoot()); err != nil {
		log.Printf("Library assets could not be rebased: %v", err)
	}
	s.routes(mux)
	return nil
}

type endpoint func(http.ResponseWriter, *http.Request) error

func (s *store) routes(mux *http.ServeMux) {
	mount := func(method, path string, h endpoint) {
		registerEndpoint(mux, method, path, h)
	}
	mount("GET", "", s.get)
	mount("GET", "/drawing", s.drawing)
	mount("GET", "/brands/{id}", func(w http.ResponseWriter, r *http.Request) error {
		b, err := read(filepath.Join(s.root, "brands", r.PathValue("id"), "brand.json"))
		if err != nil {
			return err
		}
		if b["archived"] == true {
			return fs.ErrNotExist
		}
		setRevision(w, b)
		return json.NewEncoder(w).Encode(b)
	})
	mount("PUT", "/brands/{id}", s.put)
	mount("POST", "/brands/{id}/review", s.review(generation.NewOllamaProvider("")))
	mount("PUT", "/settings", s.put)
	mount("DELETE", "/brands/{id}", s.archive)
	mount("GET", "/assets/{id}", s.asset)
	mount("GET", "/brands/{id}/versions/{n}", func(w http.ResponseWriter, r *http.Request) error {
		n, err := strconv.Atoi(r.PathValue("n"))
		if err != nil || n <= 0 {
			return fs.ErrInvalid
		}
		data, err := approved(s.root, r.PathValue("id"), n)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	})
}

func (s *store) get(w http.ResponseWriter, r *http.Request) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	result, err := s.metadata()
	if err != nil {
		return err
	}
	revisions := map[string]string{"$settings": revision(result["settings"].(doc))}
	all := []doc{}
	dirs, err := os.ReadDir(filepath.Join(s.root, "brands"))
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		if !dir.IsDir() || !validID.MatchString(dir.Name()) {
			continue
		}
		b, err := read(filepath.Join(s.root, "brands", dir.Name(), "brand.json"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if b["archived"] != true {
			revisions[dir.Name()] = revision(b)
			all = append(all, b)
		}
	}
	result["brands"] = all
	result["revisions"] = revisions
	return json.NewEncoder(w).Encode(result)
}

func (s *store) put(w http.ResponseWriter, r *http.Request) error {
	var b doc
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
	if err != nil || json.Unmarshal(data, &b) != nil || b == nil {
		return fs.ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	if id == "" {
		path := filepath.Join(s.root, "settings.json")
		current, e := read(path)
		if errors.Is(e, fs.ErrNotExist) {
			// The workspace exposes empty settings even before the first save.
			if r.Header.Get("If-Match") != "" {
				current = doc{}
			}
		} else if e != nil {
			return e
		}
		if e = checkRevision(r.Header, current); e != nil {
			return e
		}
		err = save(path, b, false)
	} else {
		err = s.putBrand(id, b, r.Header)
	}
	if err != nil {
		return err
	}
	setRevision(w, b)
	return json.NewEncoder(w).Encode(doc{"saved": true})
}

func (s *store) putBrand(id string, b doc, h http.Header) error {
	name, _ := b["name"].(string)
	ver := number(b["ver"])
	if b["id"] != id || strings.TrimSpace(name) == "" || ver < 0 {
		return fs.ErrInvalid
	}
	if err := normalize(b); err != nil {
		return err
	}
	dir := filepath.Join(s.root, "brands", id)
	old, err := s.previousBrand(dir, h)
	if err != nil {
		return err
	}
	approve, err := s.prepareVersion(dir, id, b, old)
	if err != nil {
		return err
	}
	return s.commit(dir, b, approve)
}

func (s *store) previousBrand(dir string, h http.Header) (doc, error) {
	if err := s.resume(dir); err != nil {
		return nil, err
	}
	old, err := read(filepath.Join(dir, "brand.json"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := checkRevision(h, old); err != nil {
		return nil, err
	}
	return old, nil
}

func (s *store) prepareVersion(dir, id string, b, old doc) (bool, error) {
	ver := number(b["ver"])
	last := 0
	if old != nil {
		last = number(old["ver"])
	}
	if ver < last || ver > last+1 {
		return false, fs.ErrExist
	}
	delete(b, "archived")
	delete(b, "archivedAt")
	b["legacyId"] = id
	if old["legacyId"] != nil {
		b["legacyId"] = old["legacyId"]
	}
	if ver > last {
		return true, s.requireReview(b)
	}
	if ver == 0 {
		return false, nil
	}
	return false, preserveApproval(dir, ver, b)
}

func preserveApproval(dir string, ver int, b doc) error {
	// A stale editor may save a draft but cannot change an approval.
	snap, err := read(versionFile(dir, ver))
	if err != nil {
		return err
	}
	for _, key := range []string{"pub", "approvedIcon", "approvedDark", "secondReview"} {
		if value, ok := snap[key]; ok {
			b[key] = value
		} else {
			delete(b, key)
		}
	}
	return nil
}

func (s *store) archive(w http.ResponseWriter, r *http.Request) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := filepath.Join(s.root, "brands", r.PathValue("id"), "brand.json")
	if err := s.resume(filepath.Dir(path)); err != nil {
		return err
	}
	b, err := read(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if e := checkRevision(r.Header, b); e != nil {
		return e
	}
	if err != nil {
		return err
	}
	b["archived"] = true
	b["archivedAt"] = time.Now().UTC()
	if err = s.commit(filepath.Dir(path), b, false); err != nil {
		return err
	}
	setRevision(w, b)
	return json.NewEncoder(w).Encode(doc{"archived": true})
}

func (s *store) assetRoot() string {
	if base := strings.TrimSpace(os.Getenv("ASSETS_PATH")); base != "" {
		return base
	}
	return filepath.Join(s.root, "assets")
}

func (s *store) asset(w http.ResponseWriter, r *http.Request) error {
	var brand, name, mime string
	if err := s.db.QueryRowContext(r.Context(), "SELECT brand_id,filename,mime_type FROM assets WHERE id=?", r.PathValue("id")).Scan(&brand, &name, &mime); err != nil {
		return err
	}
	if !validID.MatchString(brand) || filepath.Base(name) != name || !strings.HasPrefix(mime, "image/") {
		return fs.ErrInvalid
	}
	base := s.assetRoot()
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", mime)
	http.ServeFile(w, r, filepath.Join(base, brand, name))
	return nil
}

// Fill editor defaults for command-line clients. Reject malformed collections
// before writing anything, since a broken document can prevent library startup.
func normalize(b doc) error {
	if err := normalizeCollections(b); err != nil {
		return err
	}
	if b["st"] == nil {
		b["st"] = "draft"
	}
	switch b["st"] {
	case "live", "approved", "review", "draft", "found", "none", "name":
	default:
		return fs.ErrInvalid
	}
	for key, defaults := range map[string]doc{
		"voice": {"say": "", "words": []any{}},
		"type":  {"h": "Ui", "b": "Ui"},
		"lock":  {},
		"wd":    {"lay": "side", "font": "Ui", "w": 640, "track": -2, "gap": .3, "up": false},
	} {
		if b[key] == nil {
			b[key] = defaults
			continue
		}
		shape, ok := b[key].(doc)
		if !ok {
			return fs.ErrInvalid
		}
		for k, v := range defaults {
			if shape[k] == nil {
				shape[k] = v
			}
		}
	}
	if _, ok := b["voice"].(doc)["words"].([]any); !ok {
		return fs.ErrInvalid
	}
	return nil
}

func registerEndpoint(mux *http.ServeMux, method, path string, h endpoint) {
	mux.HandleFunc(method+" /api/v1/workspace"+path, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		if path != "" && path != "/settings" && path != "/drawing" && !validID.MatchString(r.PathValue("id")) {
			http.Error(w, "Invalid identifier", 400)
			return
		}
		if r.Header.Get("X-Vrooli-Test-Mode") == "1" {
			http.Error(w, "Workspace unavailable in routed test mode", 403)
			return
		}
		if r.Method != http.MethodGet {
			writes.RLock()
			defer writes.RUnlock()
		}
		if err := h(w, r); err != nil {
			log.Printf("workspace %s %s: %v", method, path, err)
			writeFailure(w, err)
		}
	})
}

func writeFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errChanged):
		http.Error(w, err.Error(), http.StatusPreconditionFailed)
	case errors.Is(err, errReviewRequired):
		http.Error(w, err.Error(), 409)
	case errors.Is(err, errReviewOffline):
		http.Error(w, err.Error(), 503)
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, sql.ErrNoRows):
		http.Error(w, "Record not found", 404)
	case errors.Is(err, fs.ErrExist):
		http.Error(w, "Version already approved. Refresh to load changes.", 409)
	case errors.Is(err, fs.ErrInvalid):
		http.Error(w, "Invalid workspace document", 400)
	default:
		http.Error(w, "Workspace operation failed", 500)
	}
}

func (s *store) metadata() (doc, error) {
	var result = doc{"settings": doc{}, "studies": doc{}}
	for _, key := range []string{"settings", "studies"} {
		d, err := read(filepath.Join(s.root, key+".json"))
		if err == nil {
			result[key] = d
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	return result, nil
}

func normalizeCollections(b doc) error {
	for _, key := range []string{"apps", "cols", "hist", "att"} {
		if b[key] == nil {
			b[key] = []any{}
		}
		entries, ok := b[key].([]any)
		if !ok {
			return fs.ErrInvalid
		}
		for _, entry := range entries {
			if key == "apps" {
				name, ok := entry.(string)
				if !ok || !validID.MatchString(name) {
					return fs.ErrInvalid
				}
			} else if _, ok := entry.(doc); !ok {
				return fs.ErrInvalid
			}
		}
	}
	return nil
}
