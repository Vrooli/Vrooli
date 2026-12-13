package lifecycle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/vrooli/api-core/retention"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/inputcapture"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/values"
)

type goBuildInputSnapshot struct {
	Dir               string
	WorkDir           string
	GoRootDir         string
	ModuleCacheDir    string
	NativeIncludeDirs []string
	NativeLinkDirs    []string
	GoEnvConfigPath   string
	inner             *inputcapture.Snapshot
	manifest          map[string]string
}

func (snapshot *goBuildInputSnapshot) Remove(ctx context.Context) error {
	if snapshot == nil || snapshot.inner == nil {
		return nil
	}
	writableErr := makeSnapshotWritable(snapshot.Dir)
	removeErr := snapshot.inner.Remove(ctx)
	return errors.Join(writableErr, removeErr)
}

func pinGoBuildInvocationEnvironment(ctx context.Context, root string, invocation goBuildInvocation) (goBuildInvocation, string, error) {
	command, err := goDriverForInvocation(invocation, nil)
	if err != nil {
		return goBuildInvocation{}, "", err
	}
	directory, err := os.MkdirTemp("", "vrooli-goenv-snapshot-")
	if err != nil {
		return goBuildInvocation{}, "", fmt.Errorf("create pinned Go environment directory: %w", err)
	}
	pinned, err := buildinfo.PinGoEnvironmentConfig(ctx, root, command, directory, invocation.Env)
	if err != nil {
		_ = os.RemoveAll(directory)
		return goBuildInvocation{}, "", err
	}
	// PinGoEnvironmentConfig disables lookup for a missing file. The
	// closure distinguishes "absent" from explicitly disabled, so preserve
	// absence at a private path until the snapshot takes over.
	if values.EnvValue(pinned, "GOENV") == "off" && values.EnvValue(invocation.Env, "GOENV") != "off" {
		pinned = values.SetEnv(pinned, "GOENV", filepath.Join(directory, "absent.env"))
	}
	invocation.Env = pinned
	return invocation, directory, nil
}

// A bare restore point owns only its own files. Materialized generations
// reproduce the exact scenario-relative layout of the checkout, even when
// the scenario and its dependencies are independent modules (no root go.mod).
func compilerSnapshotRootForItem(repoRoot string, item scenario.Scenario, buildDir string) string {
	source := filepath.Clean(item.SourcePath())
	if source == "." || !pathUnderRoot(source, buildDir) {
		return repoRoot
	}
	if item.SourceDir == "" || source == filepath.Clean(item.Path) {
		// An explicit custom workspace outside the runner checkout grants
		// authority over the scenario only, never its parent or siblings.
		if !pathUnderRoot(repoRoot, source) {
			return source
		}
		return repoRoot
	}
	if source == filepath.Join(repoRoot, "scenarios", item.Slug) {
		return repoRoot
	}
	relative, err := filepath.Rel(repoRoot, item.Path)
	if err != nil || !filepath.IsLocal(relative) || relative != filepath.Join("scenarios", item.Slug) {
		return source
	}
	root := filepath.Dir(filepath.Dir(source))
	if filepath.Join(root, relative) != source {
		return source
	}
	return root
}

// A serving tree can link non-frozen siblings to the checkout. Only a
// recorded unfrozen capture may follow those links, and only at their exact
// repository-relative paths. Copy the lexical path into the immutable snapshot
// once. buildinfo verifies its content against the original closure digest.
func bindServingCompilerInputs(root, checkout, source string, allowUnfrozen bool, p *goCompilerFreshnessProjection) error {
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	var resolvedCheckout string
	if allowUnfrozen {
		resolvedCheckout, err = filepath.EvalSymlinks(checkout)
		if err != nil {
			return err
		}
	}
	check := func(path, resolved string) error {
		if resolved == "" || path == resolved || !pathUnderRoot(root, path) || pathUnderRoot(resolvedRoot, resolved) {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if allowUnfrozen && !pathUnderRoot(source, path) && err == nil && filepath.IsLocal(relative) && filepath.Join(resolvedCheckout, relative) == resolved {
			return nil
		}
		return fmt.Errorf("compiler input %q resolves outside the serving capture", path)
	}
	for _, file := range p.CompilerFiles {
		if err := check(file.SourcePath, file.ResolvedPath); err != nil {
			return err
		}
	}
	for i := range p.Authorities {
		a := &p.Authorities[i]
		if a.Digest == "absent" || !pathUnderRoot(root, a.Path) {
			continue
		}
		if err := check(a.Path, a.ResolvedPath); err != nil {
			return err
		}
		a.ResolvedPath = a.Path
	}
	return nil
}

// captureGoBuildInputs materializes the exact resolved compiler closure as a
// narrow immutable worktree. Only selected package inputs are present in each
// package directory, so concurrent additions cannot change build selection.
func captureGoBuildInputs(ctx context.Context, repoRoot string, invocation goBuildInvocation, projection goCompilerFreshnessProjection) (*goBuildInputSnapshot, error) {
	var err error
	repoRoot, err = filepath.Abs(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve compiler snapshot repository root: %w", err)
	}
	invocation.Dir, err = filepath.Abs(invocation.Dir)
	if err != nil {
		return nil, fmt.Errorf("resolve compiler snapshot build directory: %w", err)
	}
	flags, err := invocation.goCompilerBuildFlags()
	if err != nil {
		return nil, fmt.Errorf("resolve compiler flags for immutable build snapshot: %w", err)
	}
	goBin, err := goDriverForInvocation(invocation, nil)
	if err != nil {
		return nil, fmt.Errorf("resolve Go driver for immutable build snapshot: %w", err)
	}
	closure := buildinfo.GoCompilerInputClosure{
		Fingerprint:          projection.ClosureFingerprint,
		AuthorityFingerprint: projection.AuthorityFingerprint,
		ResolvedFiles:        append([]buildinfo.GoCompilerInputFile(nil), projection.CompilerFiles...),
		Packages:             append([]buildinfo.GoCompilerInputPackage(nil), projection.Packages...),
		Authorities:          append([]buildinfo.GoCompilerInputAuthority(nil), projection.Authorities...),
		NativeIncludeRoots:   append([]string(nil), projection.NativeIncludeRoots...),
		NativeLinkRoots:      append([]string(nil), projection.NativeLinkRoots...),
		Overlays:             append([]buildinfo.GoOverlayEntry(nil), projection.Overlays...),
		OverlayDescriptors:   append([]string(nil), projection.OverlayDescriptors...),
	}
	captured, err := buildinfo.CaptureGoCompilerInputClosureSnapshot(ctx, repoRoot, buildinfo.GoCompilerInputOptions{
		Context:          ctx,
		Root:             repoRoot,
		GoCommand:        goBin,
		Environment:      invocation.Env,
		ExactEnvironment: true,
		Target:           invocation.Package,
		BuildFlags:       flags,
		Overlays:         closure.Overlays,
	}, closure, filepath.Dir(invocation.Dir))
	if err != nil {
		return nil, fmt.Errorf("capture exact Go compiler closure: %w", err)
	}
	capturedDriver := buildinfo.CompilerSnapshotGoCommand(captured.Dir)
	if info, statErr := os.Stat(capturedDriver); statErr != nil {
		_ = captured.Remove(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("captured Go compiler driver is unavailable at %s: %w", capturedDriver, statErr)
	} else if info.Mode()&0o111 == 0 {
		_ = captured.Remove(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("captured Go compiler driver is not executable at %s (mode %s)", capturedDriver, info.Mode())
	}
	if err := os.MkdirAll(filepath.Join(captured.Dir, buildinfo.CapturedModuleCacheDir, "cache", "download"), 0o700); err != nil {
		_ = captured.Remove(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("prepare Go module download metadata cache: %w", err)
	}
	relativeWorkDir, err := filepath.Rel(repoRoot, invocation.Dir)
	if err != nil || !filepath.IsLocal(relativeWorkDir) {
		_ = captured.Remove(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("component build directory %s is outside compiler snapshot root %s", invocation.Dir, repoRoot)
	}
	snapshot := &goBuildInputSnapshot{
		Dir:               captured.Dir,
		WorkDir:           filepath.Join(captured.Dir, relativeWorkDir),
		GoRootDir:         filepath.Join(captured.Dir, buildinfo.CapturedGoRootDir),
		ModuleCacheDir:    filepath.Join(captured.Dir, buildinfo.CapturedModuleCacheDir),
		NativeIncludeDirs: capturedNativeIncludeDirs(captured.Dir, closure),
		NativeLinkDirs:    capturedNativeLinkDirs(captured.Dir, closure),
		GoEnvConfigPath:   capturedGoEnvConfigPath(captured.Dir, closure),
		inner:             captured,
	}
	manifest, err := compilerSnapshotManifest(snapshot.Dir)
	if err != nil {
		_ = snapshot.Remove(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("record immutable compiler snapshot contents: %w", err)
	}
	snapshot.manifest = manifest
	if err := freezeCompilerSnapshot(snapshot.Dir); err != nil {
		_ = snapshot.Remove(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("make compiler snapshot read-only: %w", err)
	}
	if err := makeGoModuleDownloadCacheWritable(filepath.Join(snapshot.Dir, buildinfo.CapturedModuleCacheDir)); err != nil {
		_ = snapshot.Remove(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("prepare writable module download metadata cache: %w", err)
	}
	return snapshot, nil
}

func makeGoModuleDownloadCacheWritable(moduleCache string) error {
	cache := filepath.Join(moduleCache, "cache")
	if err := os.MkdirAll(filepath.Join(cache, "download"), 0o700); err != nil {
		return err
	}
	return filepath.WalkDir(cache, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return os.Chmod(path, 0o700)
		}
		return nil
	})
}

func capturedNativeLinkDirs(snapshotDir string, closure buildinfo.GoCompilerInputClosure) []string {
	var dirs []string
	for _, input := range closure.ResolvedFiles {
		index, _, ok := buildinfo.NativeLinkInputForSnapshot(input.LogicalName, input.SourcePath, closure.NativeLinkRoots)
		if !ok {
			continue
		}
		dir := filepath.Join(snapshotDir, ".native-sdk", fmt.Sprintf("link-%03d", index))
		if !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

func capturedGoEnvConfigPath(snapshotDir string, closure buildinfo.GoCompilerInputClosure) string {
	for _, authority := range closure.Authorities {
		if authority.Module == "go-environment" && authority.Kind == "goenv" && authority.Digest != "absent" && authority.Digest != "disabled" {
			return filepath.Join(snapshotDir, ".go-env", "go.env")
		}
	}
	return "off"
}

func (snapshot *goBuildInputSnapshot) Validate() error {
	if snapshot == nil {
		return fmt.Errorf("compiler snapshot is unavailable")
	}
	actual, err := compilerSnapshotManifest(snapshot.Dir)
	if err != nil {
		return err
	}
	if len(actual) != len(snapshot.manifest) {
		return fmt.Errorf("compiler snapshot membership changed during build")
	}
	for path, expected := range snapshot.manifest {
		if actual[path] != expected {
			return fmt.Errorf("compiler snapshot input %s changed during build", path)
		}
	}
	return nil
}

func compilerSnapshotManifest(root string) (map[string]string, error) {
	manifest := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if entry.Name() == retention.BuildSnapshotTemporaryMarker {
			return nil
		}
		moduleDownloadCache := filepath.Join(root, buildinfo.CapturedModuleCacheDir, "cache")
		if relative, relErr := filepath.Rel(moduleDownloadCache, path); relErr == nil && (relative == "." || filepath.IsLocal(relative)) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.IsDir() {
			manifest[filepath.ToSlash(relative)+"/"] = "dir"
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("compiler snapshot contains unsupported input %s", filepath.ToSlash(relative))
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(data)
		manifest[filepath.ToSlash(relative)] = hex.EncodeToString(digest[:])
		return nil
	})
	return manifest, err
}

func freezeCompilerSnapshot(root string) error {
	var directories []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			directories = append(directories, path)
			return nil
		}
		mode := fs.FileMode(0o444)
		if info, err := entry.Info(); err != nil {
			return err
		} else if info.Mode()&0o111 != 0 {
			mode = 0o555
		}
		return os.Chmod(path, mode)
	})
	if err != nil {
		return err
	}
	for index := len(directories) - 1; index >= 0; index-- {
		if err := os.Chmod(directories[index], 0o555); err != nil {
			return err
		}
	}
	return nil
}

func makeSnapshotWritable(root string) error {
	var directories []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			directories = append(directories, path)
			return os.Chmod(path, 0o700)
		}
		return os.Chmod(path, 0o600)
	})
	if err != nil {
		return err
	}
	for _, directory := range directories {
		if err := os.Chmod(directory, 0o700); err != nil {
			return err
		}
	}
	return nil
}

func capturedNativeIncludeDirs(snapshotDir string, closure buildinfo.GoCompilerInputClosure) []string {
	var dirs []string
	for _, input := range closure.ResolvedFiles {
		parts := strings.Split(filepath.ToSlash(input.LogicalName), "/")
		if len(parts) < 4 || parts[0] != "cgo" || !strings.HasPrefix(parts[2], "include-") {
			continue
		}
		index, err := strconv.Atoi(strings.TrimPrefix(parts[2], "include-"))
		if err != nil || index < 0 {
			continue
		}
		dir := filepath.Join(snapshotDir, ".native-sdk", fmt.Sprintf("include-%03d", index))
		if !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}
