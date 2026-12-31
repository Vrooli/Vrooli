package intake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"brand-manager/internal/workspace"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/storage"
)

type change struct {
	Kind        string `json:"kind"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	ID          string `json:"id"`
	Digest      string `json:"digest,omitempty"`
	LastError   string `json:"error,omitempty"`
}

func (m maintenance) control() string { return filepath.Join(m.anchor, "library-control") }

func (m maintenance) requestFile() string { return filepath.Join(m.control(), "pending.json") }

func (m maintenance) pending() (*change, error) {
	b, err := os.ReadFile(m.requestFile())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p change
	if err = json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	if _, err = uuid.Parse(p.ID); err != nil {
		return nil, err
	}
	return &p, nil
}

func (m maintenance) save(p *change) error {
	f, err := os.CreateTemp(m.control(), ".request-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(p)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), m.requestFile())
}

func (m maintenance) staging(p *change) string { return filepath.Join(m.control(), "staged-"+p.ID) }

// The move targets a new folder. Keep destination creation and all copying
// inside the approved storage migration, using a disposable staging source.
func destination(path, source string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.ContainsAny(path, "?#") {
		return errors.New("enter an absolute path for a new folder")
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil || parent != filepath.Dir(path) {
		return errors.New("choose an existing parent directory without symlinks")
	}
	if _, err = os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return errors.New("choose a folder that does not exist yet")
	}
	if rel, err := filepath.Rel(source, path); err == nil && filepath.IsLocal(rel) {
		return errors.New("choose a folder outside the library")
	}
	return nil
}

func (m maintenance) queue(kind, target, archive string) (*change, error) {
	if os.Getenv("ASSETS_PATH") != "" {
		return nil, errors.New("external asset placement must be migrated separately")
	}
	if err := os.MkdirAll(m.control(), 0700); err != nil {
		return nil, err
	}
	if existing, err := m.pending(); err != nil {
		return nil, err
	} else if existing != nil {
		return nil, errors.New("cancel the existing operation first")
	}
	p := &change{ID: uuid.NewString(), Kind: kind, Source: m.root, Destination: target}
	if kind == "move" {
		if err := destination(target, m.root); err != nil {
			return nil, err
		}
	} else if kind == "restore" {
		if err := m.stageRestore(archive, p); err != nil {
			return nil, err
		}
	} else {
		return nil, fs.ErrInvalid
	}
	if err := m.save(p); err != nil {
		os.RemoveAll(m.staging(p))
		return nil, err
	}
	return p, nil
}

func (m maintenance) activate(p *change) error {
	if p.Source != m.root {
		return errors.New("active library changed since this operation was requested")
	}
	stage := m.staging(p)
	if p.Kind == "move" {
		if err := destination(p.Destination, m.root); err != nil {
			return err
		}
		file, err := m.build(m.control())
		if err != nil {
			return err
		}
		defer os.Remove(file)
		defer os.RemoveAll(stage)

		if err = extract(file, stage); err != nil {
			return err
		}
	} else if p.Kind == "restore" {
		digest, err := storage.TreeDigest(context.Background(), stage)
		if err != nil || fmt.Sprintf("%x", digest) != p.Digest {
			return errors.New("restore staging data changed")
		}
	} else {
		return fs.ErrInvalid
	}
	return m.install(p, stage)
}

func (m maintenance) install(p *change, stage string) error {
	// Spending commitments and review receipts belong to this installation.
	// Never reset them by restoring an older copy or trust imported receipts.
	if err := m.copyReceipts(stage); err != nil {
		return err
	}
	result, err := storage.MigrateVerified(p.ID, stage, p.Destination, true)
	if err != nil {
		return err
	}
	if !result.Verified {
		return errors.New("copy verification failed")
	}
	// Rebuild absolute blob paths only in the verified destination. The
	// previous library and its asset paths must remain independently usable.
	if err = rebaseIndex(p.Destination); err != nil {
		return err
	}
	return workspace.ActivatePlacement(m.anchor, p.Destination)
}

// ApplyPending runs before startup opens the index and asset pool. Failed
// requests stay visible in Settings and never redirect the active library.
func ApplyPending() error {
	m, err := current()
	if err != nil {
		return err
	}
	p, err := m.pending()
	if err != nil || p == nil {
		return err
	}
	if p.LastError != "" {
		return nil
	}
	if m.root != p.Destination {
		if err = m.activate(p); err != nil {
			p.LastError = err.Error()
			if saveErr := m.save(p); saveErr != nil {
				log.Printf("cannot record failed move: %v", saveErr)
			}
			return err
		}
	}
	return os.Remove(m.requestFile())
}

func changes(w http.ResponseWriter, r *http.Request) {
	storageMu.Lock()
	defer storageMu.Unlock()
	m, err := current()
	if err != nil {
		failure(w, 500, "Library unavailable")
		return
	}
	if r.Method == "DELETE" {
		m.cancelChange(w)
		return
	}
	var input struct {
		Kind, Destination, Backup string
		Confirmed                 bool
	}
	var file string
	if r.Header.Get("Content-Type") == "application/zip" {
		m.upload(w, r)
		return
	}
	if !decode(w, r, &input) {
		return
	}
	if input.Kind == "restore" {
		if !backupName.MatchString(input.Backup) {
			failure(w, 400, "Select a backup")
			return
		}
		file = filepath.Join(m.folder(), input.Backup)
	}
	if !input.Confirmed {
		failure(w, 400, "Confirm the library change first")
		return
	}
	m.submit(w, input.Kind, input.Destination, file)
}

func (m maintenance) stageRestore(archive string, p *change) error {
	p.Destination = filepath.Join(m.control(), "restored-"+p.ID)
	stage := m.staging(p)
	if err := extract(archive, stage); err != nil {
		os.RemoveAll(stage)
		return err
	}
	digest, err := storage.TreeDigest(context.Background(), stage)
	if err != nil {
		os.RemoveAll(stage)
		return err
	}
	p.Digest = fmt.Sprintf("%x", digest)
	return nil
}

func (m maintenance) copyReceipts(stage string) error {
	for _, leaf := range []string{"drawing", "reviews"} {
		source := filepath.Join(m.root, leaf)
		info, err := os.Lstat(source)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fs.ErrInvalid
		}
		if err = os.CopyFS(filepath.Join(stage, leaf), os.DirFS(source)); err != nil {
			return err
		}
	}
	return nil
}

func (m maintenance) cancelChange(w http.ResponseWriter) {
	p, err := m.pending()
	if err != nil || p == nil {
		failure(w, 409, "No pending operation")
		return
	}
	if err = os.Remove(m.requestFile()); err == nil {
		err = os.RemoveAll(m.staging(p))
	}
	if err != nil {
		failure(w, 500, "Could not cancel operation")
		return
	}
	send(w, map[string]bool{"cancelled": true})
}

func (m maintenance) upload(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Confirm-Restore") != "true" {
		failure(w, 400, "Confirm restore first")
		return
	}

	if err := os.MkdirAll(m.control(), 0700); err != nil {
		failure(w, 500, "Storage unavailable")
		return
	}
	tmp, err := os.CreateTemp(m.control(), ".upload-")
	if err != nil {
		failure(w, 500, "Staging unavailable")
		return
	}
	file := tmp.Name()
	defer os.Remove(file)
	_, err = io.Copy(tmp, http.MaxBytesReader(w, r.Body, 2<<30))
	if closeErr := tmp.Close(); err != nil || closeErr != nil {
		failure(w, 400, "Cannot stage that ZIP. Limit 2 GB.")
		return
	}
	m.submit(w, "restore", "", file)
}

func (m maintenance) submit(w http.ResponseWriter, kind, destination, file string) {
	p, err := m.queue(kind, destination, file)
	if err != nil {
		failure(w, 422, err.Error())
		return
	}
	send(w, p)
}
