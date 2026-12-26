package fetch

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/envkit-go"

	"image-tools/internal/modelenv"
)

// RepoSpec describes one pinned, multi-file Hugging Face repository.
type RepoSpec struct {
	// RepoID is the HuggingFace repo (e.g. "Qwen/Qwen-Image-Edit-2509").
	RepoID string `json:"repo_id"`
	// Revision pins an IMMUTABLE commit SHA (never a moving branch/tag) so the
	// fetched tree — and thus the tree-manifest checksum — is reproducible.
	Revision string `json:"revision"`
	// AllowPatterns optionally restricts which files are fetched (e.g. skip the
	// original/ fp32 mirror). Empty fetches the whole repo.
	AllowPatterns []string `json:"allow_patterns,omitempty"`
	// SnapshotBytes is the total size of the files selected by AllowPatterns
	// at Revision. Zero leaves sizing to the catalog estimate or probe.
	SnapshotBytes int64 `json:"snapshot_bytes,omitempty"`
	// FileSHA256 pins selected high-value files independently of the computed
	// installed-tree receipt. Paths are relative to the repository root.
	FileSHA256 map[string]string `json:"file_sha256,omitempty"`
}

// ValidateSnapshotSize checks whether the declared size has an immutable source.
func (r RepoSpec) ValidateSnapshotSize() error {
	if r.SnapshotBytes < 0 || (r.SnapshotBytes > 0 && (strings.TrimSpace(r.RepoID) == "" || !commitSHA.MatchString(r.Revision))) {
		return fmt.Errorf("snapshot_bytes requires a nonnegative size and a repo pinned to a full commit SHA")
	}
	return nil
}

// RepoFetcher downloads one pinned snapshot into the staging tree.
type RepoFetcher interface {
	Snapshot(ctx context.Context, repo RepoSpec, destDir string, emit func(done, total int64)) error
}

type ObservedRepoFetcher interface {
	SnapshotObserved(ctx context.Context, repo RepoSpec, destDir string, observe func(done, total int64) error) error
}

// HFSnapshotFetcher runs the scenario's resumable huggingface_hub client.
type HFSnapshotFetcher struct {
	// Python is the interpreter to invoke (defaults to "python3").
	Python string
	// Env, when set, replaces the child environment (else os.Environ is used).
	// Lets callers pin HF_HOME / HF_HUB_OFFLINE in tests or sandboxed runs.
	Env []string
}

// A model goes in a local staging tree. A companion uses the layout that
// from_pretrained resolves by repo id in the managed Hub cache.
const snapshotScript = `import sys
from huggingface_hub import snapshot_download
repo, revision, dest, layout = sys.argv[1:5]
snapshot_download(repo_id=repo, revision=revision, allow_patterns=sys.argv[5:] or None, **{layout: dest})
`

func (f *HFSnapshotFetcher) Companion(ctx context.Context, repo RepoSpec, hubCache string) error {
	return f.run(ctx, repo, hubCache, "cache_dir", nil)
}

func (f *HFSnapshotFetcher) Snapshot(ctx context.Context, repo RepoSpec, destDir string, emit func(int64, int64)) error {
	return f.SnapshotObserved(ctx, repo, destDir, func(done, total int64) error {
		if emit != nil {
			emit(done, total)
		}
		return nil
	})
}

func (f *HFSnapshotFetcher) SnapshotObserved(ctx context.Context, repo RepoSpec, destDir string, observe func(int64, int64) error) error {
	return f.run(ctx, repo, destDir, "local_dir", observe)
}

func (f *HFSnapshotFetcher) run(ctx context.Context, repo RepoSpec, dest, layout string, observe func(int64, int64) error) error {
	if strings.TrimSpace(repo.RepoID) == "" || strings.TrimSpace(repo.Revision) == "" {
		return ErrRepoRevisionUnpinned
	}
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	args := append([]string{"-c", snapshotScript, repo.RepoID, repo.Revision, dest, layout}, repo.AllowPatterns...)
	cmd := exec.CommandContext(work, cmp.Or(f.Python, "python3"), args...)
	env := f.Env
	if env == nil {
		env = envkit.WithOverlay(envkit.Env(os.Environ()), envkit.SameScenario, nil)
	}
	cmd.Env = modelenv.Apply(env, modelenv.ModeAcquisition)
	output := &boundedCommandOutput{limit: 1 << 20}
	cmd.Stdout, cmd.Stderr = output, output
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := waitForSnapshot(cmd, cancel, dest, observe); err != nil {
		return fmt.Errorf("hf snapshot_download %s@%s: %w: %s", repo.RepoID, ShortRev(repo.Revision), err, strings.TrimSpace(output.String()))
	}
	return nil
}

// Always reap the interpreter, including on a refused lease extension.
// A short-lived process can finish between ticks, so measure again on exit.
func waitForSnapshot(cmd *exec.Cmd, cancel context.CancelFunc, dir string, observe func(int64, int64) error) error {
	if observe == nil {
		return cmd.Wait()
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			if err != nil {
				return err
			}
			return reportDirectory(dir, true, observe)
		case <-ticker.C:
			if err := reportDirectory(dir, false, observe); err != nil {
				cancel()
				<-done
				return fmt.Errorf("disk progress observer: %w", err)
			}
		}
	}
}

func reportDirectory(dir string, final bool, observe func(int64, int64) error) error {
	size, err := directoryBytes(dir)
	if err != nil {
		return err
	}
	if final {
		return observe(size, size)
	}
	return observe(size, -1)
}

type boundedCommandOutput struct {
	mu     sync.Mutex
	buffer bytes.Buffer
	limit  int
}

func (w *boundedCommandOutput) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	if w.limit <= 0 {
		return n, nil
	}
	if len(p) >= w.limit {
		w.buffer.Reset()
		p = p[len(p)-w.limit:]
	} else if excess := w.buffer.Len() + len(p) - w.limit; excess > 0 {
		w.buffer.Next(excess)
	}
	_, _ = w.buffer.Write(p)
	return n, nil
}

func (w *boundedCommandOutput) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buffer.String()
}

func directoryBytes(root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			info, err = os.Stat(path) // HF local_dir can point at cache blobs with file symlinks.
			if err != nil {
				return err
			}
		}
		if info.Mode().IsRegular() {
			if total > math.MaxInt64-info.Size() {
				return fmt.Errorf("snapshot size overflow")
			}
			total += info.Size()
		}
		return nil
	})
	if os.IsNotExist(err) {
		return 0, nil
	}
	return total, err
}

// ShortRev truncates a commit SHA for human-readable progress messages.
func ShortRev(rev string) string {
	if len(rev) > 12 {
		return rev[:12]
	}
	return rev
}
