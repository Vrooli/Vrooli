package computers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/vrooli/api-core/storage"
	platform "github.com/vrooli/platform-go"
)

// file is one small document of this package. A change is one read, edit and
// write, and a cut-off write leaves the old document.
type file[T any] struct {
	dir  func(context.Context) (string, error)
	name string
	mu   sync.Mutex
}

func (f *file[T]) read(ctx context.Context) (T, error) {
	var doc T
	dir, err := f.dir(ctx)
	if err != nil {
		return doc, fmt.Errorf("find %s: %w", f.name, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "computers", f.name))
	if errors.Is(err, os.ErrNotExist) {
		return doc, nil
	}
	if err != nil {
		return doc, fmt.Errorf("read %s: %w", f.name, err)
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return doc, fmt.Errorf("read %s: %w", f.name, err)
	}
	return doc, nil
}

func (f *file[T]) change(ctx context.Context, edit func(*T) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	dir, err := f.dir(ctx)
	if err != nil {
		return fmt.Errorf("find %s: %w", f.name, err)
	}
	dir = filepath.Join(dir, "computers")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("keep %s: %w", f.name, err)
	}
	release, err := platform.AcquireFileLockContext(ctx, filepath.Join(dir, "."+f.name+".lock"))
	if err != nil {
		return fmt.Errorf("keep %s: %w", f.name, err)
	}
	defer release()
	doc, err := f.read(ctx)
	if err != nil {
		return err
	}
	if err := edit(&doc); err != nil {
		return err
	}
	data, err := json.MarshalIndent(doc, "", " ")
	if err != nil {
		return err
	}
	if err := storage.WriteFileAtomic(filepath.Join(dir, f.name), data, 0o600); err != nil {
		return fmt.Errorf("keep %s: %w", f.name, err)
	}
	return nil
}
