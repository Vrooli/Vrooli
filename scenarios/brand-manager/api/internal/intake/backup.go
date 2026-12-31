package intake

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"brand-manager/internal/workspace"
	"github.com/vrooli/api-core/schedule"
)

type maintenance struct {
	anchor, root string
	now          func() time.Time
}
type retention struct {
	Enabled bool   `json:"backup"`
	Days    string `json:"copies"`
	Bin     string `json:"bin"`
}
type copyInfo struct {
	Name  string    `json:"name"`
	Date  time.Time `json:"date"`
	Bytes int64     `json:"bytes"`
}

var backupName = regexp.MustCompile(`^(nightly|manual)-[0-9]{8}T[0-9]{6}\.[0-9]{9}Z\.zip$`)
var storageMu sync.Mutex
var backupFailure string

func current() (maintenance, error) {
	a, err := workspace.DefaultRoot()
	if err != nil {
		return maintenance{}, err
	}
	r, err := workspace.Root()
	return maintenance{a, r, schedule.System().Now}, err
}

func (m maintenance) folder() string { return filepath.Join(m.anchor, "library-control", "backups") }

func (m maintenance) list() ([]copyInfo, error) {
	out := []copyInfo{}
	entries, err := os.ReadDir(m.folder())
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || !backupName.MatchString(e.Name()) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			return nil, err
		}
		out = append(out, copyInfo{e.Name(), fi.ModTime(), fi.Size()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date.After(out[j].Date) })
	return out, nil
}

// Keep the SQLite snapshot separate from the running pool. The main folders
// own editor data, but legacy candidate metadata still needs a consistent copy.
func archive(root, staging string, dest io.Writer) error {
	if os.Getenv("ASSETS_PATH") != "" {
		return errors.New("external ASSETS_PATH requires a separate asset backup")
	}
	if err := workspace.ValidateSnapshot(root); err != nil {
		return fmt.Errorf("invalid library: %w", err)
	}
	src, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer src.Close()
	snapshot := filepath.Join(staging, "snapshot.db")
	if err = workspace.SnapshotIndex(root, snapshot); err != nil {
		return err
	}
	if err = checkIndex(snapshot); err != nil {
		return err
	}
	f, err := os.Open(snapshot)
	if err != nil {
		return err
	}
	defer f.Close()
	z := zip.NewWriter(dest)
	record, err := z.Create("snapshot.db")
	if err != nil {
		return err
	}
	if _, err = io.Copy(record, f); err != nil {
		return err
	}
	if err = collect(src.FS(), &storageInfo{Folders: map[string]int64{}}, z); err != nil {
		return err
	}
	return z.Close()
}

func (m maintenance) build(dir string) (string, error) {
	temp, err := os.MkdirTemp(dir, ".backup-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temp)
	f, err := os.CreateTemp(dir, ".packing-")
	if err != nil {
		return "", err
	}
	name := f.Name()
	err = workspace.WithSnapshot(func() error { return archive(m.root, temp, f) })
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = verifyZip(name)
	}
	if err != nil {
		os.Remove(name)
		return "", err
	}
	return name, nil
}

func verifyZip(file string) error {
	z, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, entry := range z.File {
		r, err := entry.Open()
		if err != nil {
			return err
		}
		_, err = io.Copy(io.Discard, r)
		r.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func (m maintenance) backup(kind string) error {
	dir := m.folder()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path, err := m.build(dir)
	if err != nil {
		return err
	}
	defer os.Remove(path)
	dest := filepath.Join(dir, kind+"-"+m.now().UTC().Format("20060102T150405.000000000Z")+".zip")
	return os.Link(path, dest)
}

func (m maintenance) nightly(policy retention) error {
	if !policy.Enabled {
		return nil
	}
	now := m.now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 2, 10, 0, 0, now.Location())
	if now.Before(start) {
		return nil
	}
	copies, err := m.list()
	if err != nil {
		return err
	}
	for _, entry := range copies {
		if strings.HasPrefix(entry.Name, "nightly-") && !entry.Date.Before(start) {
			return nil
		}
	}
	if err = m.backup("nightly"); err != nil {
		return err
	}
	return m.applyRetention(policy, now, copies)
}

func scheduled() error {
	storageMu.Lock()
	defer storageMu.Unlock()
	m, err := current()
	if err != nil {
		return err
	}
	data, err := workspace.Settings()
	if err != nil {
		return err
	}
	var policy retention
	if err = json.Unmarshal(data, &policy); err != nil {
		return err
	}
	if err = m.nightly(policy); err != nil {
		backupFailure = err.Error()
		return err
	}
	backupFailure = ""
	return nil
}

func StartBackups() func() {
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := schedule.System().NewTicker(15 * time.Minute)
		defer ticker.Stop()
		for {
			if err := scheduled(); err != nil {
				log.Printf("Brand library backup: %v", err)
			}
			select {
			case <-quit:
				return
			case <-ticker.C():
			}
		}
	}()
	return func() { close(quit); <-done }
}

func backups(w http.ResponseWriter, r *http.Request) {
	storageMu.Lock()
	defer storageMu.Unlock()
	m, err := current()
	if err != nil {
		failure(w, 500, "Storage unavailable")
		return
	}
	if r.Method == "POST" {
		if err = m.backup("manual"); err != nil {
			failure(w, 500, fmt.Sprintf("Could not save backup: %v", err))
			return
		}
	}
	list, err := m.list()
	if err != nil {
		failure(w, 500, "Cannot list saved backups")
		return
	}
	plan, err := m.pending()
	if err != nil {
		failure(w, 500, "Cannot read pending storage operation")
		return
	}
	send(w, map[string]any{"copies": list, "path": m.folder(), "pending": plan, "error": backupFailure})
}

func (m maintenance) applyRetention(policy retention, now time.Time, copies []copyInfo) error {
	days := map[string]int{"7": 7, "30": 30, "365": 365}[policy.Days]
	if days > 0 {
		for _, entry := range copies {
			if strings.HasPrefix(entry.Name, "nightly-") && entry.Date.Before(now.AddDate(0, 0, -days)) {
				if err := os.Remove(filepath.Join(m.folder(), entry.Name)); err != nil {
					return err
				}
			}
		}
	}
	if n := map[string]int{"30": 30, "90": 90}[policy.Bin]; n > 0 {
		return workspace.ExpireArchivedDrafts(m.root, now.AddDate(0, 0, -n))
	}
	return nil
}
