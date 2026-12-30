package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/vrooli/api-core/retention"
	"github.com/vrooli/api-core/storage"
	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

// Keep the API's open image, not its lifecycle-managed pathname. A server can
// accept work after setup has removed or replaced that path. Each version has
// its own executable, so an older Windows runner can still be using its file.
type runnerImage struct {
	source    *os.File
	dir       string
	directory os.FileInfo
	size      int64
	digest    string
}

var preparedRunner struct {
	sync.RWMutex
	image *runnerImage
}

const runnerPrefix = "vrooli-onboarding-api-runner-"

func runnerFileName(digest string) string {
	name := runnerPrefix + digest
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

// PrepareRunner accounts for the private runner before an app's space review.
// A missing image and a full disk must not strand already installed apps. Spawn
// retries the same verified publication before allowing any new work.
func PrepareRunner() error {
	source, err := runningImage()
	if err != nil {
		return fmt.Errorf("open apply runner source: %w", err)
	}
	return prepareRunnerFrom(source)
}

// prepareRunnerFrom takes ownership of source even on failure.
func prepareRunnerFrom(source *os.File) error {
	preparedRunner.Lock()
	defer preparedRunner.Unlock()
	if preparedRunner.image != nil {
		_ = preparedRunner.image.source.Close()
		preparedRunner.image = nil
	}
	image, err := newRunnerImage(source)
	if err == nil {
		err = image.withExecutable(context.Background(), nil)
		if isRunnerDiskFull(err) {
			slog.Warn("Insufficient disk space for the apply runner. Installed apps remain available. The next change will retry.")
			err = nil
		}
	}
	if err != nil {
		_ = source.Close()
		return err
	}
	preparedRunner.image = image
	return nil
}

func runnerDirectory(name string) (string, error) {
	path, err := installation.SettingsPath()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(filepath.Dir(path), name)
	// Refuse a redirected account before creating anything in it, even
	// when the directory itself has not been created yet.
	for p := dir; p != filepath.Dir(p); p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("apply runner state directory is redirected")
		}
	}
	return dir, nil
}

func newRunnerImage(source *os.File) (*runnerImage, error) {
	info, err := source.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, errors.New("apply runner source is not an executable image")
	}
	// The journal and logs predate private executable storage. A Windows
	// upgrade can inherit their ACLs, so keep executable policy separate.
	dir, err := runnerDirectory("apply-runner")
	if err != nil {
		return nil, err
	}
	if err := storage.EnsurePrivateDirectory(dir); err != nil {
		return nil, fmt.Errorf("prepare private apply directory: %w", err)
	}
	directory, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if err := checkRunnerOwner(directory); err != nil {
		return nil, err
	}
	digest, err := digestRunner(source)
	if err != nil {
		return nil, fmt.Errorf("read apply runner source: %w", err)
	}
	return &runnerImage{source: source, dir: dir, directory: directory, size: info.Size(), digest: digest}, nil
}

func digestRunner(f *os.File) (string, error) {
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, 1<<63-1)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Publication, verification and child creation share this account's lock.
// No child inherits it. A process dying during a copy leaves only an unused
// staging file that the next holder can safely discard.
func (r *runnerImage) withExecutable(ctx context.Context, start func(*os.File) error) error {
	dir, err := runnerDirectory("apply-runner")
	if err != nil {
		return err
	}
	if dir != r.dir {
		return errors.New("apply runner belongs to a different state directory")
	}
	if err := storage.VerifyPrivateDirectory(dir, r.directory); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	lockPath := filepath.Join(dir, ".runner.lock")
	unlock, err := config.AcquirePrivateFileLock(ctx, lockPath, config.PrivatePathPolicy{})
	if err != nil {
		return err
	}
	defer unlock()
	if err := storage.VerifyPrivateDirectory(dir, r.directory); err != nil {
		return err
	}
	staging := filepath.Join(dir, ".runner.partial")
	if previous, err := openRunnerFile(staging); err == nil {
		_ = previous.Close()
		if err := os.Remove(staging); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	path := filepath.Join(dir, runnerFileName(r.digest))
	file, err := r.verified(path)
	needsCopy := os.IsNotExist(err) || errors.Is(err, errChangedRunner)
	if needsCopy {
		if err := r.publish(staging, path); err != nil {
			if isRunnerDiskFull(err) {
				return fmt.Errorf("make at least %d MiB available to prepare this change and try again: %w", (r.size+(1<<20)-1)>>20, syscall.ENOSPC)
			}
			return fmt.Errorf("prepare apply runner image: %w", err)
		}
		file, err = r.verified(path)
	}
	if err != nil {
		return fmt.Errorf("verify apply runner image: %w", err)
	}
	defer file.Close()
	if err := storage.VerifyPrivateDirectory(dir, r.directory); err != nil {
		return err
	}
	if start == nil || needsCopy {
		r.retireOldImages()
	}
	if start == nil {
		return nil
	}
	return start(file)
}

var errChangedRunner = errors.New("apply runner image does not match this API")

func (r *runnerImage) verified(path string) (*os.File, error) {
	f, err := openRunnerFile(path)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if info.Size() != r.size {
		_ = f.Close()
		return nil, errChangedRunner
	}
	digest, err := digestRunner(f)
	if err != nil || digest != r.digest {
		_ = f.Close()
		if err != nil {
			return nil, err
		}
		return nil, errChangedRunner
	}
	if err := platform.VerifyLockFile(f, path); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// Only replace ordinary, private, single-link files. In particular never
// truncate a prior writer's staging path, which might be a link.
func openRunnerFile(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("apply runner path must be an ordinary file")
	}
	f, err := openRunnerReadOnly(path)
	if err != nil {
		return nil, err
	}
	if err := platform.VerifyLockFile(f, path); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func (r *runnerImage) publish(staging, path string) error {
	if free, err := retention.FreeSpace(r.dir); err == nil && free < r.size {
		return syscall.ENOSPC
	}
	output, err := createRunnerFile(staging)
	if err != nil {
		return err
	}
	defer os.Remove(staging)
	h := sha256.New()
	n, writeErr := io.Copy(io.MultiWriter(output, h), io.NewSectionReader(r.source, 0, r.size))
	if writeErr == nil {
		writeErr = output.Sync()
	}
	if err := errors.Join(writeErr, output.Close()); err != nil {
		return err
	}
	if n != r.size || hex.EncodeToString(h.Sum(nil)) != r.digest {
		return errChangedRunner
	}
	return os.Rename(staging, path)
}

// Retire only complete images previously published under their exact hash.
// A locked Windows executable remains in place until a later server start.
func (r *runnerImage) retireOldImages() {
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, runnerPrefix) || len(name) != len(runnerFileName(r.digest)) || name == runnerFileName(r.digest) {
			continue
		}
		path := filepath.Join(r.dir, name)
		file, err := openRunnerFile(path)
		if err != nil {
			continue
		}
		digest, err := digestRunner(file)
		_ = file.Close()
		if err == nil && name == runnerFileName(digest) {
			_ = os.Remove(path)
		}
	}
}
