package release

import (
	"context"
	"encoding/json"
	"errors"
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
	if (len(commit) != 40 && len(commit) != 64) || strings.Trim(commit, "abcdefABCDEF0123456789") != "" {
		return nil, fmt.Errorf("pinned build requires a full hexadecimal source commit")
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
	manifest, err := pinnedManifest(clone, scenarioID)
	if err != nil {
		return nil, &PinnedSourceError{Manifest: true, Err: err}
	}
	moduleDir, err := resolvePinnedModuleDir(repoRoot, clone, nativeModuleDir)
	if err != nil {
		return nil, err
	}
	cleanup = false
	return &PinnedSource{Root: clone, NativeModuleDir: moduleDir, Manifest: manifest, cleanupRoot: clone}, nil
}

// resolvePinnedModuleDir maps the configured native CLI module directory into
// the isolated checkout and refuses anything that escapes it. An unconfigured
// build uses the repository root, which is the module `./cmd/vrooli` belongs
// to: defaulting to <repo>/cmd/vrooli instead left the package path
// `./cmd/vrooli` pointing at <clone>/cmd/vrooli/cmd/vrooli, so the only
// revision-pinned build path could not produce a release at all.
func resolvePinnedModuleDir(repoRoot, cloneRoot, configured string) (string, error) {
	repoRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return "", fmt.Errorf("resolve pinned repository root: %w", err)
	}
	if strings.TrimSpace(configured) == "" {
		configured = repoRoot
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

// A staging-only scenario can carry its source manifest in the deployment
// profile, before Compute Manager has assigned a server. Read the same pinned
// checkout as the rest of the build. Never fall back on malformed input.
func pinnedManifest(clone, scenarioID string) (domain.CloudManifest, error) {
	var manifest domain.CloudManifest
	root, err := os.OpenRoot(clone)
	if err != nil {
		return manifest, err
	}
	defer root.Close()
	dir := filepath.Join("scenarios", scenarioID)
	raw, err := root.ReadFile(filepath.Join(dir, "cloud-manifest.json"))
	if errors.Is(err, os.ErrNotExist) {
		raw, err = root.ReadFile(filepath.Join(dir, "api", "staging_profile.json"))
		if err != nil {
			return manifest, fmt.Errorf("read pinned scenario manifest: %w", err)
		}
		var profile struct {
			Schema      string               `json:"schema_version"`
			ID          string               `json:"id"`
			Scenario    string               `json:"scenario"`
			Environment string               `json:"environment"`
			Template    domain.CloudManifest `json:"cloud_manifest_template"`
		}
		if json.Unmarshal(raw, &profile) != nil || profile.Schema != "vrooli.deployment-profile/v1" || profile.ID != scenarioID+"/staging" || profile.Scenario != scenarioID || profile.Environment != "staging" || profile.Template.Environment != "staging" {
			return manifest, fmt.Errorf("invalid pinned staging profile")
		}
		manifest = profile.Template
	} else if err != nil {
		return manifest, fmt.Errorf("read pinned scenario manifest: %w", err)
	} else if err = json.Unmarshal(raw, &manifest); err != nil {
		return manifest, fmt.Errorf("decode pinned scenario manifest: %w", err)
	}
	if manifest.Scenario.ID != scenarioID {
		return manifest, fmt.Errorf("pinned cloud manifest scenario id does not match scenario_id")
	}
	return manifest, nil
}
