package restores

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/storage"
	platform "github.com/vrooli/platform-go"
)

const (
	verifyScratchPrefix       = "dbm-verify-"
	verifyScratchLock         = ".worker.lock"
	verifyScratchReady        = ".cleanup-ready"
	verifyScratchPayload      = "dbm-verify-snapshot"
	verifyScratchMaterialized = "dbm-materialized-workspace"
)

type verifyScratch struct {
	dir     string
	payload string
	release func()
}

// Verified extraction is kept below a unique, restore-owned envelope. The
// lock and cleanup proof stay outside the artifact read by Kopia and checksum.
func (s *service) newVerifyScratch(ctx context.Context, id string) (verifyScratch, error) {
	parsed, err := uuid.Parse(id)
	if err != nil || parsed.String() != id {
		return verifyScratch{}, fmt.Errorf("verify scratch requires a canonical restore ID")
	}
	base, releaseMount, err := s.verificationScratchRoot(ctx, true)
	if err != nil {
		return verifyScratch{}, err
	}
	ready := false
	defer func() {
		if !ready {
			releaseMount()
		}
	}()
	if base == "" {
		base = os.TempDir()
	}
	if s.deps.OpenScratch == nil {
		if err := os.MkdirAll(base, 0o700); err != nil {
			return verifyScratch{}, err
		}
	}
	if err := requireVerifyScratchDir(base); err != nil {
		return verifyScratch{}, err
	}
	dir := filepath.Join(base, verifyScratchPrefix+id)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return verifyScratch{}, err
	}
	release, err := lockVerifyScratch(dir)
	if err != nil {
		_ = os.Remove(dir)
		return verifyScratch{}, err
	}
	payload := filepath.Join(dir, verifyScratchPayload)
	if err := os.Mkdir(payload, 0o700); err != nil {
		release()
		_ = s.removeVerifyScratch(dir)
		return verifyScratch{}, err
	}
	ready = true
	return verifyScratch{dir: dir, payload: payload, release: func() {
		defer releaseMount()
		release()
	}}, nil
}

func (s *service) verificationScratchRoot(ctx context.Context, create bool) (string, func(), error) {
	if s.deps.OpenScratch != nil {
		return s.deps.OpenScratch(ctx, "verify", create)
	}
	if s.deps.VerifyScratchRoot != "" {
		return s.deps.VerifyScratchRoot, func() {}, nil
	}
	return s.deps.ScratchRoot, func() {}, nil
}

// markCleanupReady is a one-way transition. The worker only calls it after
// the last subprocess that can access scratch has returned. A crashed API
// process releases its lock, but an unfinished child can outlive that API.
func (s verifyScratch) markCleanupReady(id string) error {
	return storage.WriteFileAtomic(filepath.Join(s.dir, verifyScratchReady), []byte(id+"\n"), 0o600)
}

func requireVerifyScratchDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("verify scratch path must be a real directory")
	}
	return nil
}

func lockVerifyScratch(dir string) (func(), error) {
	if err := requireVerifyScratchDir(dir); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, verifyScratchLock)
	file, err := platform.OpenLockFile(path, 0o600)
	if err != nil {
		return nil, err
	}
	release, err := platform.LockFile(file, true)
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	closeLease := func() {
		release()
		_ = file.Close()
	}
	if err := platform.VerifyLockFile(file, path); err != nil {
		closeLease()
		return nil, err
	}
	return closeLease, nil
}

// reconcileVerifyScratch scans only the injected scenario-owned root. A
// persisted verify record, an exclusive lease, and a cleanup-ready marker
// from the original worker are all required before removing any contents.
func (s *service) reconcileVerifyScratch(ctx context.Context) (map[string]bool, error) {
	active := make(map[string]bool)
	base, release, err := s.verificationScratchRoot(ctx, false)
	if err != nil {
		return nil, err
	}
	defer release()
	if base == "" {
		return active, nil
	}
	if err := requireVerifyScratchDir(base); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return active, nil
		}
		return nil, err
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		id, ok := strings.CutPrefix(entry.Name(), verifyScratchPrefix)
		parsed, parseErr := uuid.Parse(id)
		if !entry.IsDir() || !ok || parseErr != nil || parsed.String() != id {
			continue
		}
		rec, err := s.deps.Repo.GetRestore(ctx, id)
		if err != nil {
			var missing ErrRestoreNotFound
			if errors.As(err, &missing) {
				continue
			}
			return nil, err
		}
		if rec.Mode != ModeVerify {
			continue
		}
		dir := filepath.Join(base, entry.Name())
		release, err := lockVerifyScratch(dir)
		if err != nil {
			active[id] = true
			if !errors.Is(err, platform.ErrLockUnavailable) && !errors.Is(err, os.ErrNotExist) {
				s.logf("verify scratch %s lease unavailable: %v", id, err)
			}
			continue
		}
		err = s.cleanReadyVerifyScratch(dir, id)
		release()
		if err != nil {
			s.logf("verify scratch %s retained: %v", id, err)
		}
	}
	return active, nil
}

func (s *service) cleanReadyVerifyScratch(dir, id string) error {
	marker := filepath.Join(dir, verifyScratchReady)
	info, err := os.Lstat(marker)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no durable proof that the scratch writer completed")
	}
	if err != nil {
		return err
	}
	want := id + "\n"
	if !info.Mode().IsRegular() || info.Size() != int64(len(want)) {
		return fmt.Errorf("invalid scratch cleanup proof")
	}
	body, err := os.ReadFile(marker)
	if err != nil {
		return err
	}
	if string(body) != want {
		return fmt.Errorf("scratch cleanup proof does not match the restore ID")
	}
	return s.removeVerifyScratch(dir)
}

func (s *service) removeVerifyScratch(dir string) error {
	// Remove the large payloads before their ownership evidence. On a partial
	// failure the next startup can still prove which files belong to this job.
	for _, name := range []string{verifyScratchPayload, verifyScratchMaterialized} {
		if err := s.deps.RemoveAll(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return s.deps.RemoveAll(dir)
}
