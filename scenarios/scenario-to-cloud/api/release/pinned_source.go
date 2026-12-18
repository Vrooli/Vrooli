package release

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"scenario-to-cloud/domain"
)

// PinnedSource is an isolated, clean checkout of one immutable source commit.
// Close removes the temporary checkout.
type PinnedSource struct {
	Root            string
	NativeModuleDir string
	Manifest        domain.CloudManifest
	cleanupRoot     string
}

// PinnedSourceError identifies the failure class while keeping transport
// error codes outside the release owner.
type PinnedSourceError struct {
	Manifest bool
	Err      error
}

func (e *PinnedSourceError) Error() string { return e.Err.Error() }
func (e *PinnedSourceError) Unwrap() error { return e.Err }

func (s *PinnedSource) Close() error {
	if s == nil || s.cleanupRoot == "" {
		return nil
	}
	return os.RemoveAll(s.cleanupRoot)
}

// CheckoutPinnedSource resolves a requested commit in an isolated clone and
// returns its scenario manifest and native CLI module directory. Source
// checkout, cleanliness, and containment belong to release provenance.
func CheckoutPinnedSource(ctx context.Context, repoRoot, commit, scenarioID, nativeModuleDir string) (*PinnedSource, error) {
	repoRoot = strings.TrimSpace(repoRoot)
	commit = strings.TrimSpace(commit)
	if repoRoot == "" || commit == "" {
		return nil, fmt.Errorf("repository root and source commit are required")
	}
	if scenarioID == "" || scenarioID == "." || scenarioID == ".." || filepath.Base(scenarioID) != scenarioID || strings.ContainsAny(scenarioID, `/\\`) {
		return nil, fmt.Errorf("pinned build requires a simple scenario_id")
	}
	clone, err := os.MkdirTemp("", "s2c-pinned-source-")
	if err != nil {
		return nil, fmt.Errorf("create pinned source directory: %w", err)
	}
	if err := os.Remove(clone); err != nil {
		_ = os.RemoveAll(clone)
		return nil, fmt.Errorf("prepare pinned source directory: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(clone)
		}
	}()
	if err := runPinnedGit(ctx, "clone", "--no-hardlinks", "--no-checkout", repoRoot, clone); err != nil {
		return nil, fmt.Errorf("clone source repository: %w", err)
	}
	if err := runPinnedGit(ctx, "-C", clone, "checkout", "--detach", commit); err != nil {
		return nil, fmt.Errorf("checkout requested source commit: %w", err)
	}
	head, err := pinnedGitOutput(ctx, clone, "rev-parse", "HEAD")
	if err != nil || !strings.EqualFold(strings.TrimSpace(head), commit) {
		return nil, fmt.Errorf("requested source commit does not resolve to the checked out commit")
	}
	status, err := pinnedGitOutput(ctx, clone, "status", "--porcelain", "--untracked-files=all")
	if err != nil || strings.TrimSpace(status) != "" {
		return nil, fmt.Errorf("pinned source checkout is not clean")
	}
	manifestPath := filepath.Join(clone, "scenarios", scenarioID, "cloud-manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, &PinnedSourceError{Manifest: true, Err: fmt.Errorf("read pinned scenario manifest: %w", err)}
	}
	var manifest domain.CloudManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, &PinnedSourceError{Manifest: true, Err: fmt.Errorf("decode pinned scenario manifest: %w", err)}
	}
	if manifest.Scenario.ID != scenarioID {
		return nil, &PinnedSourceError{Manifest: true, Err: fmt.Errorf("pinned cloud manifest scenario id does not match scenario_id")}
	}
	moduleDir, err := resolvePinnedModuleDir(repoRoot, clone, nativeModuleDir)
	if err != nil {
		return nil, err
	}
	cleanup = false
	return &PinnedSource{Root: clone, NativeModuleDir: moduleDir, Manifest: manifest, cleanupRoot: clone}, nil
}

func resolvePinnedModuleDir(repoRoot, cloneRoot, configured string) (string, error) {
	repoRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return "", fmt.Errorf("resolve pinned repository root: %w", err)
	}
	if strings.TrimSpace(configured) == "" {
		configured = filepath.Join(repoRoot, "cmd", "vrooli")
	} else if !filepath.IsAbs(configured) {
		configured = filepath.Join(repoRoot, configured)
	}
	configured, err = filepath.Abs(configured)
	if err != nil {
		return "", fmt.Errorf("resolve native CLI module directory: %w", err)
	}
	rel, err := filepath.Rel(repoRoot, configured)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("pinned build rejects native CLI module directories outside RepoRoot")
	}
	resolved := filepath.Join(cloneRoot, rel)
	physical, err := filepath.EvalSymlinks(resolved)
	if err != nil {
		return "", fmt.Errorf("resolve native CLI module directory in pinned checkout: %w", err)
	}
	physical, err = filepath.Abs(physical)
	if err != nil {
		return "", fmt.Errorf("resolve native CLI module directory in pinned checkout: %w", err)
	}
	cloneAbs, err := filepath.Abs(cloneRoot)
	if err != nil {
		return "", fmt.Errorf("resolve pinned checkout root: %w", err)
	}
	physicalRel, err := filepath.Rel(cloneAbs, physical)
	if err != nil || physicalRel == ".." || strings.HasPrefix(physicalRel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("pinned build rejects native CLI module symlinks outside the isolated checkout")
	}
	return physical, nil
}

func runPinnedGit(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func pinnedGitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.Output()
	return string(out), err
}
