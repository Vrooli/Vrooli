package intake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"

	"brand-manager/internal/workspace"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/storage"
)

var (
	errInvalidArchive = errors.New("invalid library archive")
	errInvalidPlan    = errors.New("the pending storage record is incomplete")
	errPending        = errors.New("cancel the existing operation first")
	errExternal       = errors.New("external asset placement must be migrated separately")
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
		return nil, errInvalidPlan
	}
	id, err := uuid.Parse(p.ID)
	if err != nil || id.String() != p.ID || !filepath.IsAbs(p.Source) || !filepath.IsAbs(p.Destination) || p.Source == p.Destination {
		return nil, errInvalidPlan
	}
	switch p.Kind {
	case "restore":
		if p.Destination != m.restored(&p) || len(p.Digest) != 64 {
			return nil, errInvalidPlan
		}
	case "move":
		if p.Digest != "" {
			return nil, errInvalidPlan
		}
	default:
		return nil, errInvalidPlan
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

func (m maintenance) restored(p *change) string { return filepath.Join(m.control(), "restored-"+p.ID) }

func (m maintenance) staging(p *change) string { return filepath.Join(m.control(), "staged-"+p.ID) }

// The move targets a new folder. Keep destination creation and all copying
// inside the approved storage migration, using a disposable staging source.
type invalidDestination string

func (e invalidDestination) Error() string { return string(e) }

func (m maintenance) destination(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.ContainsAny(path, "?#") {
		return invalidDestination("enter an absolute path for a new folder")
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil || parent != filepath.Dir(path) {
		return invalidDestination("choose an existing parent directory without symlinks")
	}
	if _, err = os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return invalidDestination("choose a folder that does not exist yet")
	}
	for _, source := range []string{m.root, m.anchor} {
		if rel, err := filepath.Rel(source, path); err == nil && filepath.IsLocal(rel) {
			return invalidDestination("choose a folder outside the library and its storage controls")
		}
	}
	return nil
}

func (m maintenance) queue(ctx context.Context, kind, target, archive string) (*change, error) {
	if os.Getenv("ASSETS_PATH") != "" {
		return nil, errExternal
	}
	if err := os.MkdirAll(m.control(), 0700); err != nil {
		return nil, err
	}
	if existing, err := m.pending(); err != nil {
		return nil, err
	} else if existing != nil {
		return nil, errPending
	}
	p := &change{ID: uuid.NewString(), Kind: kind, Source: m.root, Destination: target}
	if kind == "move" {
		if err := m.destination(target); err != nil {
			return nil, err
		}
	} else if kind == "restore" {
		if err := m.stageRestore(ctx, archive, p); err != nil {
			return nil, err
		}
	} else {
		return nil, fs.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		if kind == "restore" {
			os.RemoveAll(m.staging(p))
		}
		return nil, err
	}
	if err := m.save(p); err != nil {
		os.RemoveAll(m.staging(p))
		return nil, err
	}
	return p, nil
}

func (m maintenance) activate(p *change) error {
	if os.Getenv("ASSETS_PATH") != "" {
		return errExternal
	}
	if p.Source != m.root {
		return errors.New("active library changed since this operation was requested")
	}
	stage := m.staging(p)
	if p.Kind == "move" {
		if err := m.destination(p.Destination); err != nil {
			return err
		}
		file, err := m.pack(m.control())
		if err != nil {
			return err
		}
		defer os.Remove(file)
		if err = extract(file, stage); err != nil {
			return err
		}
		defer os.RemoveAll(stage)
	} else if p.Kind == "restore" {
		if _, err := os.Lstat(p.Destination); !errors.Is(err, fs.ErrNotExist) {
			return errors.New("restore destination already exists or cannot be inspected after an interruption")
		}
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
	storageMu.Lock()
	defer storageMu.Unlock()
	m, err := current()
	if err != nil {
		return err
	}
	p, err := m.pending()
	if err != nil || p == nil {
		return err
	}
	if m.root != p.Destination {
		if p.LastError != "" {
			return nil
		}
		if err = m.activate(p); err != nil {
			p.LastError = activationMessage(err)
			if saveErr := m.save(p); saveErr != nil {
				log.Printf("cannot record failed library change: %v", saveErr)
			}
			return err
		}
	}
	return os.Remove(m.requestFile())
}

func (m maintenance) stageRestore(ctx context.Context, archive string, p *change) error {
	p.Destination = m.restored(p)
	stage := m.staging(p)
	if err := extract(archive, stage); err != nil {
		var pathErr *os.PathError
		if errors.As(err, &pathErr) && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrExist) {
			return err
		}
		return fmt.Errorf("%w: %w", errInvalidArchive, err)
	}
	digest, err := storage.TreeDigest(ctx, stage)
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

func activationMessage(err error) string {
	var invalid invalidDestination
	switch {
	case errors.As(err, &invalid):
		return invalid.Error() + ". Cancel the move and choose another folder."
	case errors.Is(err, errExternal):
		return "External assets must be migrated separately. Keep the original library and external assets together."
	default:
		return "The previous library is still active. Check startup logs and preserve both folders before cancelling this request."
	}
}
