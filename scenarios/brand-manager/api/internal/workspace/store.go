// Package workspace persists the Manual editor's documents. brand.json is the
// commit point. Its adjacent projections are disposable, versions are immutable.
package workspace

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"
)

type doc = map[string]any
type store struct {
	root string
	db   *sql.DB
	mu   sync.Mutex
}

var validID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

func Root() (string, error) {
	anchor, err := DefaultRoot()
	if err != nil {
		return "", err
	}
	return placedRoot(anchor)
}

func DefaultRoot() (string, error) {
	r, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		return "", err
	}
	ns, err := storage.ScenarioNamespace("brand-manager")
	if err != nil {
		return "", err
	}
	a, err := r.Path(storage.Options{ScenarioID: ns}, storage.ClassData, "brands")
	if err != nil {
		return "", err
	}
	return filepath.Dir(a), nil
}

// IndexDSN takes an online snapshot of the original scenario-local database
// exactly once. Other instances (including shadow variants) start isolated.
func IndexDSN() (string, error) {
	root, err := Root()
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	dst := filepath.Join(root, "index.db")
	if err := importLegacyIndex(root, dst); err != nil {
		return "", err
	}
	return storage.SQLiteDSNAt(dst, storage.SQLiteTuning{})
}

func bootstrap(src, dst string) error {
	source := url.URL{Scheme: "file", Path: filepath.ToSlash(src), RawQuery: "mode=ro"}
	db, err := database.Open(context.Background(), database.Config{
		Driver: database.DriverSQLite, Scenario: "brand-manager", DSN: source.String(), MaxOpenConns: 1, MaxIdleConns: 1,
	})
	if err != nil {
		return err
	}
	defer db.Close()
	temp, err := os.MkdirTemp(filepath.Dir(dst), ".import-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	file := filepath.Join(temp, "snapshot.db")
	if _, err = db.Primary().Exec("VACUUM INTO ?", file); err != nil {
		return err
	}
	return os.Link(file, dst)
}

func write(path string, b []byte, immutable bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".saving-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if immutable {
		return os.Link(f.Name(), path)
	}
	return os.Rename(f.Name(), path)
}

func save(path string, v any, immutable bool) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return write(path, b, immutable)
}

func read(path string) (doc, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var d doc
	if err = json.Unmarshal(b, &d); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if d == nil {
		return nil, fmt.Errorf("read %s: expected an object", path)
	}
	return d, nil
}

// Only a direct lookup can establish absence. A missing folder or snapshot
// during a save is a storage failure and needs a different recovery action.
func recordError(err error) error {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, sql.ErrNoRows) {
		return errRecordNotFound
	}
	return err
}

func Settings() ([]byte, error) {
	root, err := Root()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(root, "settings.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return []byte("{}"), nil
	}
	return data, err
}

func Approved(id string, version int) ([]byte, error) {
	root, err := Root()
	if err != nil {
		return nil, err
	}
	return approved(root, id, version)
}

func approved(root, id string, version int) ([]byte, error) {
	if !validID.MatchString(id) || version < 0 {
		return nil, fs.ErrInvalid
	}
	dir, err := brandDir(root, id)
	if err != nil {
		return nil, err
	}
	if version == 0 {
		b, err := read(filepath.Join(dir, "brand.json"))
		if err != nil {
			return nil, err
		}
		version = number(b["ver"])
	}
	return os.ReadFile(versionFile(dir, version))
}

func versionFile(dir string, v int) string {
	return filepath.Join(dir, "versions", strconv.Itoa(v), "brand.json")
}

func number(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case float64:
		if n >= 0 && n < 1e9 && float64(int(n)) == n {
			return int(n)
		}
	}
	return -1
}

func project(dir string, b doc) error {
	model, _ := b["m"].(doc)
	for key, value := range map[string]any{"work/model": model, "work/layers": model["layers"], "places": b["apps"], "directions/candidates": b["att"]} {
		if err := save(filepath.Join(dir, key+".json"), value, false); err != nil {
			return err
		}
	}
	return save(filepath.Join(dir, "brand.json"), b, false)
}

var errSaveUnconfirmed = errors.New("The save may have reached the library. Keep a copy of your edits and check the saved version before retrying.")

// A crash between publishing an approval and updating the Connect index must
// not strand a version number. Replay only an identical pending document.
func (s *store) commit(dir string, b doc, approve bool, baseRevision string) error {
	// Only resume may replay an existing approval. Never leave a new pending
	// record that would conflict with an immutable snapshot on every restart.
	if approve {
		if _, err := os.Lstat(versionFile(dir, number(b["ver"]))); err == nil {
			return errVersionConflict
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if err := save(filepath.Join(dir, "pending.json"), doc{"brand": b, "approve": approve, "baseRevision": baseRevision}, true); err != nil {
		return err
	}
	if err := s.finish(dir, b, approve); err != nil {
		return fmt.Errorf("%w: %w", errSaveUnconfirmed, err)
	}
	return nil
}

func (s *store) resume(dir string) error {
	b, approve, err := pendingChange(dir)
	if err != nil || b == nil {
		return err
	}
	return s.finish(dir, b, approve)
}

func (s *store) finish(dir string, b doc, approve bool) error {
	if approve {
		path := versionFile(dir, number(b["ver"]))
		data, err := json.Marshal(b)
		if err != nil {
			return err
		}
		if err = write(path, data, true); errors.Is(err, fs.ErrExist) {
			existing, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if !bytes.Equal(existing, data) {
				return errVersionConflict
			}
		} else if err != nil {
			return err
		}
	}
	if err := project(dir, b); err != nil {
		return err
	}
	if err := s.index(b); err != nil {
		return err
	}
	return os.Remove(filepath.Join(dir, "pending.json"))
}

func importLegacyIndex(root, dst string) error {
	_, err := os.Stat(dst)
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	repo := os.Getenv("VROOLI_ROOT")
	if repo == "" || filepath.Base(root) != "brand-manager" {
		return nil
	}
	src := filepath.Join(repo, "scenarios", "brand-manager", "data", "brand-manager.db")
	if _, err = os.Stat(src); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return bootstrap(src, dst)
}

func brandDir(root, id string) (string, error) {
	dir := filepath.Join(root, "brands", id)
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		dirs, err := os.ReadDir(filepath.Join(root, "brands"))
		if err != nil {
			return "", err
		}
		for _, entry := range dirs {
			if !entry.IsDir() {
				continue
			}
			candidate := filepath.Join(root, "brands", entry.Name())
			// Pre-workspace service manifests use the imported brand slug.
			// Resolve from the immutable import metadata so display name edits
			// cannot silently change the target of a deployed reference.
			original, err := read(filepath.Join(candidate, "directions", "original.json"))
			if err == nil && (original["Slug"] == id || original["ID"] == id) {
				dir = candidate
				break
			}
		}
	}
	return dir, nil
}
