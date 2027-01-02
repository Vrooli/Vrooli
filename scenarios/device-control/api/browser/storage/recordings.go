package storage

import (
	"context"
	"errors"
	"path/filepath"

	coredb "github.com/vrooli/api-core/database"
)

// RootProvider resolves the recording directory authorized for this request.
type RootProvider interface {
	Root(context.Context) (string, error)
	RecordWrite(context.Context)
}

// ExecutionObjects selects a backend before any attempt to access an object.
// A validation lease owns a disposable filesystem. Sending its evidence to an
// ordinary object store, even as a fallback, would escape that lease.
func ExecutionObjects(ctx context.Context, ordinary StorageInterface, recordings RootProvider) (StorageInterface, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !coredb.IsTestMode(ctx) {
		return ordinary, nil
	}
	if recordings == nil {
		return nil, errors.New("leased browser storage is unavailable")
	}
	root, err := recordings.Root(ctx)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(root) {
		return nil, errors.New("leased browser storage requires an absolute root")
	}
	return local(root, recordings), nil
}

// A long capture may outlive its authorization. Resolve again at the storage
// operation, including calls through a previously selected backend.
func (f *files) authorize(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.recordings == nil {
		return ordinary{}.authorize(ctx)
	}
	if !coredb.IsTestMode(ctx) {
		return errors.New("leased browser storage requires a test route")
	}
	root, err := f.recordings.Root(ctx)
	if err != nil {
		return err
	}
	if root != f.root {
		return errors.New("browser storage route changed")
	}
	return nil
}

// A test request must select its leased directory through ExecutionObjects.
// Even a previously obtained ordinary provider must refuse it.
type ordinary struct{}

func (ordinary) authorize(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if coredb.IsTestMode(ctx) {
		return errors.New("ordinary browser storage cannot serve a test route")
	}
	return nil
}
