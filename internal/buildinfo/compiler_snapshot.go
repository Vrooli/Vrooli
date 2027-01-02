package buildinfo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/inputcapture"
	"github.com/vrooli/vrooli/internal/values"
)

// CapturedModuleCacheDir is the in-snapshot location used for selected Go
// module-cache files. Builders compiling from a snapshot must set GOMODCACHE
// to this directory, and compile with SnapshotCompileEnvironment.
const CapturedModuleCacheDir = ".module-cache"

// CapturedGoRootDir is the in-snapshot Go root containing the selected driver,
// compiler tools, and standard-library source files.
const CapturedGoRootDir = ".go-toolchain"

// CapturedGoLauncherPath returns the snapshot path used to bind a selected
// Vrooli Go launcher without executing its mutable shell wrapper.
func CapturedGoLauncherPath(snapshotRoot string) string {
	return filepath.Join(snapshotRoot, ".go-launcher", "go")
}

// CompilerSnapshotGoCommand returns the pinned Go driver inside a captured
// compiler snapshot.
func CompilerSnapshotGoCommand(snapshotRoot string) string {
	extension := ""
	if runtime.GOOS == "windows" {
		extension = ".exe"
	}
	return filepath.Join(snapshotRoot, CapturedGoRootDir, "bin", "go"+extension)
}

// CaptureExecutableCompilerInputSnapshot captures the legacy source input set
// and every selected compiler input that lives in the repository. The source
// target set preserves `.fp` compatibility; the resolved closure adds package
// files outside that broad list (for example local replacement modules).
func CaptureExecutableCompilerInputSnapshot(ctx context.Context, root, executable string, options GoCompilerInputOptions, parentDir string, sourceTargets ...string) (*inputcapture.Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if options.Context == nil {
		options.Context = ctx
	}
	root, err := filepath.Abs(strings.TrimSpace(root))
	if err != nil || root == "." {
		return nil, fmt.Errorf("resolve compiler snapshot root: %w", err)
	}
	options.Root = root
	invocation, err := normalizeGoToolchainInvocation(options.GoCommand, options.Environment, options.ExactEnvironment, options.GoCommandAuthorityPath)
	if err != nil {
		return nil, fmt.Errorf("resolve Go compiler launcher: %w", err)
	}
	options.GoCommand = invocation.Command
	options.GoCommandAuthorityPath = invocation.AuthorityPath
	options.Environment = invocation.Environment
	options.ExactEnvironment = true
	settings, err := effectiveGoSettings(ctx, root, options.GoCommand, options.Environment, true)
	if err != nil {
		return nil, fmt.Errorf("resolve compiler snapshot environment: %w", err)
	}
	options.EffectiveGoSettings = settings
	closure, err := ResolveGoCompilerInputClosure(options)
	if err != nil {
		return nil, fmt.Errorf("resolve compiler inputs for snapshot: %w", err)
	}
	if len(sourceTargets) == 0 {
		sourceTargets = FingerprintTargetsForExecutable(executable)
	}
	return captureGoCompilerInputClosureSnapshot(ctx, root, options, closure, parentDir, sourceTargets, false, invocation.GOROOT, settings)
}

// CaptureGoCompilerInputClosureSnapshot captures an already-resolved closure
// without running another package-list command. This is used by lifecycle
// builds so the bytes used to construct the snapshot are the same typed
// closure used for the pre-build freshness identity.
func CaptureGoCompilerInputClosureSnapshot(ctx context.Context, root string, options GoCompilerInputOptions, closure GoCompilerInputClosure, parentDir string) (*inputcapture.Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if options.Context == nil {
		options.Context = ctx
	}
	root, err := filepath.Abs(strings.TrimSpace(root))
	if err != nil || root == "." {
		return nil, fmt.Errorf("resolve compiler snapshot root: %w", err)
	}
	options.Root = root
	invocation, err := normalizeGoToolchainInvocation(options.GoCommand, options.Environment, options.ExactEnvironment, options.GoCommandAuthorityPath)
	if err != nil {
		return nil, fmt.Errorf("resolve Go compiler launcher: %w", err)
	}
	options.GoCommand = invocation.Command
	options.GoCommandAuthorityPath = invocation.AuthorityPath
	options.Environment = invocation.Environment
	options.ExactEnvironment = true
	options.Overlays = append([]GoOverlayEntry(nil), closure.Overlays...)
	return captureGoCompilerInputClosureSnapshot(ctx, root, options, closure, parentDir, nil, true, invocation.GOROOT, options.EffectiveGoSettings)
}

func captureGoCompilerInputClosureSnapshot(ctx context.Context, root string, options GoCompilerInputOptions, closure GoCompilerInputClosure, parentDir string, sourceTargets []string, requireImmutable bool, launcherGOROOT string, effectiveSettings map[string]string) (*inputcapture.Snapshot, error) {
	if len(closure.OverlayDescriptors) > 0 {
		return nil, UncapturableGoOverlayError{Descriptor: closure.OverlayDescriptors[0]}
	}
	settings := effectiveSettings
	if settings == nil {
		var err error
		settings, err = effectiveGoSettings(ctx, root, options.GoCommand, options.Environment, options.ExactEnvironment)
		if err != nil {
			return nil, fmt.Errorf("resolve compiler snapshot environment: %w", err)
		}
	}
	if explicitWorkspace := explicitEnvironmentValue(options.Environment, options.ExactEnvironment, "GOWORK"); explicitWorkspace != "" && explicitWorkspace != "off" {
		return nil, compilerSnapshotPathError("external workspace", "go.work", "workspace", explicitWorkspace, "move go.work under the repository root or set GOWORK=off", root, "", "")
	}
	if workspace := strings.TrimSpace(settings["GOWORK"]); workspace != "" && workspace != "off" && !pathWithinRoot(root, workspace) {
		return nil, compilerSnapshotPathError("external workspace", "go.work", "workspace", workspace, "move go.work under the repository root or set GOWORK=off", root, "", "")
	}
	var paths []string
	var err error
	if len(sourceTargets) > 0 {
		paths, err = CompilerInputPaths(root, sourceTargets...)
		if err != nil {
			return nil, fmt.Errorf("resolve source inputs for snapshot: %w", err)
		}
	}
	moduleCacheRoot := strings.TrimSpace(settings["GOMODCACHE"])
	if moduleCacheRoot == "" {
		moduleCacheRoot = filepath.Join(settings["GOPATH"], "pkg", "mod")
	}
	toolchainMode := strings.TrimSpace(settings["GOTOOLCHAIN"])
	goRoot := strings.TrimSpace(settings["GOROOT"])
	if toolchainMode == "auto" || strings.HasSuffix(toolchainMode, "+auto") {
		if selectedRoot := selectedGoToolchainRoot(closure); selectedRoot != "" {
			goRoot = selectedRoot
		}
	}
	if goRoot == "" {
		return nil, errors.New("compiler snapshot cannot resolve the selected GOROOT")
	}
	configuredGOROOT := strings.TrimSpace(launcherGOROOT)
	if configuredGOROOT == "" {
		configuredGOROOT = strings.TrimSpace(explicitEnvironmentValue(options.Environment, options.ExactEnvironment, "GOROOT"))
	}
	toolchainAuto := toolchainMode == "auto" || strings.HasSuffix(toolchainMode, "+auto")
	extension := ""
	if runtime.GOOS == "windows" {
		extension = ".exe"
	}
	selectedDriver := filepath.Join(goRoot, "bin", "go"+extension)
	if toolchainAuto && filepath.Clean(options.GoCommand) != filepath.Clean(selectedDriver) {
		// A supported Vrooli launcher selects its base GOROOT statically, while
		// GOTOOLCHAIN=auto may switch to a newer driver selected by go.mod. The
		// immutable snapshot must execute that effective driver directly; using
		// the launcher's base driver with the newer GOROOT creates an incomplete
		// or internally inconsistent toolchain snapshot.
		options.Environment = rebaseGoToolchainEnvironment(options.Environment, configuredGOROOT, goRoot)
		options.Environment = values.SetEnv(options.Environment, "GOROOT", goRoot)
		options.GoCommand = selectedDriver
	}
	if err := validateSnapshotGoDriver(options.GoCommand, goRoot, options.ReadFile); err != nil {
		return nil, err
	}
	moduleFiles := make([]inputcapture.Input, 0)
	// Go's own defaults, such as GOTOOLCHAIN, are in this file. Without it the
	// captured Go answers differently from the one that was asked before.
	if _, err := os.Stat(filepath.Join(goRoot, "go.env")); err == nil {
		moduleFiles = append(moduleFiles, inputcapture.Input{SourceRoot: goRoot, RelativePath: "go.env", DestinationPath: filepath.Join(CapturedGoRootDir, "go.env")})
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read Go's defaults: %w", err)
	}
	var nativeIncludeDirs []string
	addCompilerInput := func(path, logical, module string) error {
		if strings.TrimSpace(path) == "" {
			return nil
		}
		if module == "go-environment" {
			if path == "off" {
				return nil
			}
			absolute, err := filepath.Abs(path)
			if err != nil {
				return fmt.Errorf("resolve selected GOENV file: %w", err)
			}
			moduleFiles = append(moduleFiles, inputcapture.Input{SourceRoot: filepath.Dir(absolute), RelativePath: filepath.Base(absolute), DestinationPath: filepath.Join(".go-env", "go.env")})
			return nil
		}
		// Native inputs are keyed by their cgo logical names even when the
		// selected SDK root happens to live inside the repository. Route them
		// through the same .native-sdk destination used for external SDK roots
		// before the general repository snapshot path can claim them.
		if strings.HasPrefix(logical, "cgo/") {
			if includeIndex, relative, ok := nativeIncludeInput(logical, path, closure.NativeIncludeRoots); ok {
				includeRoot, found := nativeIncludeRootForPath(includeIndex, relative, path, closure.NativeIncludeRoots)
				if !found {
					return compilerSnapshotPathError("native compiler or SDK input", logical, "native toolchain", path, "ensure the selected SDK include root can be copied into the immutable build snapshot", root, goRoot, moduleCacheRoot)
				}
				destination := filepath.Join(".native-sdk", fmt.Sprintf("include-%03d", includeIndex), relative)
				moduleFiles = append(moduleFiles, inputcapture.Input{SourceRoot: includeRoot, RelativePath: relative, DestinationPath: destination})
				if err := appendNativeIncludeSourceTreePath(root, goRoot, moduleCacheRoot, path, &paths, &moduleFiles); err != nil {
					return err
				}
				capturedDir := filepath.Join(".native-sdk", fmt.Sprintf("include-%03d", includeIndex))
				if !slices.Contains(nativeIncludeDirs, capturedDir) {
					nativeIncludeDirs = append(nativeIncludeDirs, capturedDir)
				}
				return nil
			}
			if linkIndex, relative, ok := nativeLinkInput(logical, path, closure.NativeLinkRoots); ok {
				linkRoot, found := nativeInputRootForPath(linkIndex, path, closure.NativeLinkRoots)
				if !found {
					return compilerSnapshotPathError("native compiler or SDK link input", logical, "native toolchain", path, "ensure the selected native library root can be copied into the immutable build snapshot", root, goRoot, moduleCacheRoot)
				}
				destination := filepath.Join(".native-sdk", fmt.Sprintf("link-%03d", linkIndex), relative)
				moduleFiles = append(moduleFiles, inputcapture.Input{SourceRoot: linkRoot, RelativePath: relative, DestinationPath: destination})
				return nil
			}
		}
		if pathWithinRoot(root, path) {
			return appendLocalSnapshotPath(root, path, &paths)
		}
		if pathWithinRoot(goRoot, path) {
			relative, err := filepath.Rel(goRoot, path)
			if err != nil || !filepath.IsLocal(relative) {
				return fmt.Errorf("Go toolchain input path %s is not local to %s", path, goRoot)
			}
			moduleFiles = append(moduleFiles, inputcapture.Input{
				SourceRoot: goRoot, RelativePath: relative,
				DestinationPath: filepath.Join(CapturedGoRootDir, relative),
			})
			return nil
		}
		if pathWithinRoot(moduleCacheRoot, path) {
			relative, err := filepath.Rel(moduleCacheRoot, path)
			if err != nil || !filepath.IsLocal(relative) {
				return fmt.Errorf("module-cache input path %s is not local to %s", path, moduleCacheRoot)
			}
			moduleFiles = append(moduleFiles, inputcapture.Input{
				SourceRoot: moduleCacheRoot, RelativePath: relative,
				DestinationPath: filepath.Join(CapturedModuleCacheDir, relative),
			})
			return nil
		}
		if strings.HasPrefix(logical, "cgo/") && !requireImmutable {
			return nil // Native compiler/SDK inputs remain external content authorities.
		}
		class := "external compiler input"
		action := "place this input under the repository or selected module cache so the build can capture it"
		if strings.HasPrefix(logical, "cgo/") {
			class = "native compiler or SDK input"
			module = "native toolchain"
			action = "use a capturable native toolchain and SDK, or disable cgo for this target"
		}
		if module == "go-toolchain" || strings.HasPrefix(logical, "go-toolchain/") {
			class = "Go toolchain authority"
			module = "go-toolchain"
			action = "configure a complete, capturable GOROOT for this build"
		}
		if module == "go-module-cache" || strings.HasPrefix(logical, "module-cache/") {
			class = "Go module cache authority"
			module = "go-module-cache"
			action = "configure GOMODCACHE to a complete, capturable module cache"
		}
		if module != "" && class == "external compiler input" {
			class = "external module authority"
			action = "move the module under the repository or configured module cache so the compiler can capture it"
		}
		return compilerSnapshotPathError(class, logical, module, path, action, root, goRoot, moduleCacheRoot)
	}
	for _, input := range closure.ResolvedFiles {
		if input.LogicalName == "go-toolchain/bin/go" {
			// The selected command may be a thin launcher outside GOROOT (for
			// example ~/.vrooli/bin/go). Snapshots execute the selected GOROOT
			// driver directly, which is captured below as go-toolchain/goroot/bin/go.
			// Keep the launcher in the closure fingerprint, but do not try to copy
			// it into the immutable compiler snapshot.
			continue
		}
		if input.LocalReplacement && !pathWithinRoot(root, input.SourcePath) {
			module := compilerModuleForPath(closure, input.SourcePath)
			return nil, compilerSnapshotPathError("external local replacement", input.LogicalName, module, input.SourcePath, "move the replacement under the repository root or provide a snapshot-capable module authority", root, goRoot, moduleCacheRoot)
		}
		if err := addCompilerInput(input.SourcePath, input.LogicalName, compilerModuleForPath(closure, input.SourcePath)); err != nil {
			return nil, fmt.Errorf("capture selected compiler input %s: %w", input.LogicalName, err)
		}
	}
	for _, authority := range closure.Authorities {
		if authority.Module == "go-toolchain" && (authority.Kind == "driver" || authority.Kind == "launcher") {
			// The selected launcher is separately captured under .go-launcher;
			// the compiler snapshot executes the selected GOROOT driver directly.
			continue
		}
		if authority.Module == "cgo-toolchain" {
			// The native compiler family is selected by path and content digest
			// in the typed closure. GCC/Clang drivers depend on installation-relative
			// toolchains and cannot be relocated by copying one executable into the
			// package snapshot; retain the selected external toolchain authority.
			// Native headers and link operands are separately captured below.
			continue
		}
		for _, path := range []string{authority.Path, authority.ResolvedPath} {
			if path == "" {
				continue
			}
			if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
				continue // Missing authority files are represented explicitly by the receipt.
			} else if err != nil {
				return nil, fmt.Errorf("inspect module authority %s/%s: %w", authority.Module, authority.Kind, err)
			}
			if err := addCompilerInput(path, authority.Module+"/"+authority.Kind, authority.Module); err != nil {
				return nil, fmt.Errorf("capture module authority %s/%s: %w", authority.Module, authority.Kind, err)
			}
		}
	}
	if authorityPath := strings.TrimSpace(options.GoCommandAuthorityPath); authorityPath != "" {
		absolute, err := filepath.Abs(authorityPath)
		if err != nil {
			return nil, fmt.Errorf("resolve Go launcher authority: %w", err)
		}
		if info, err := os.Stat(absolute); err != nil {
			return nil, fmt.Errorf("inspect Go launcher authority %s: %w", absolute, err)
		} else if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("Go launcher authority %s is not a regular file", absolute)
		}
		moduleFiles = append(moduleFiles, inputcapture.Input{
			SourceRoot: filepath.Dir(absolute), RelativePath: filepath.Base(absolute),
			DestinationPath: filepath.Join(".go-launcher", "go"),
		})
	}
	for _, name := range []string{"go.work", "go.work.sum"} {
		if _, err := os.Lstat(filepath.Join(root, name)); err == nil {
			paths = append(paths, name)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("inspect module workspace authority %s: %w", name, err)
		}
	}
	if err := addGoToolchainIncludeInputs(goRoot, &moduleFiles); err != nil {
		return nil, fmt.Errorf("capture Go toolchain include files: %w", err)
	}
	for _, overlay := range options.Overlays {
		for _, path := range []string{overlay.ReplacedPath, overlay.ReplacementPath} {
			if path != "" && !pathWithinRoot(root, path) {
				return nil, fmt.Errorf("compiler overlay path %s is outside the repository snapshot", path)
			}
		}
		if err := appendLocalSnapshotPath(root, overlay.ReplacedPath, &paths); err != nil {
			return nil, fmt.Errorf("capture overlay source: %w", err)
		}
		if !overlay.Deleted {
			if err := appendLocalSnapshotPath(root, overlay.ReplacementPath, &paths); err != nil {
				return nil, fmt.Errorf("capture overlay replacement: %w", err)
			}
		}
	}
	archiveSums, err := moduleArchiveSums(moduleCacheRoot, moduleFiles)
	if err != nil {
		return nil, err
	}
	moduleFiles = append(moduleFiles, archiveSums...)
	snapshot, err := inputcapture.Capture(ctx, inputcapture.Options{Root: root, Paths: sortedUnique(paths), Files: moduleFiles, ParentDir: parentDir})
	if err != nil {
		return nil, err
	}
	if launcherPath := strings.TrimSpace(options.GoCommandAuthorityPath); launcherPath != "" {
		var expected string
		for _, authority := range closure.Authorities {
			if authority.Module == "go-toolchain" && authority.Kind == "launcher" {
				expected = authority.Digest
				break
			}
		}
		if expected != "" {
			data, err := os.ReadFile(CapturedGoLauncherPath(snapshot.Dir))
			if err != nil {
				_ = snapshot.Remove(context.WithoutCancel(ctx))
				return nil, fmt.Errorf("verify captured Go launcher authority: %w", err)
			}
			sum := sha256.Sum256(data)
			if hex.EncodeToString(sum[:]) != expected {
				_ = snapshot.Remove(context.WithoutCancel(ctx))
				return nil, errors.New("Go launcher changed while compiler inputs were captured")
			}
		}
	}
	if err := os.MkdirAll(filepath.Join(snapshot.Dir, CapturedModuleCacheDir), 0o755); err != nil {
		_ = snapshot.Remove(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("prepare captured Go module cache: %w", err)
	}
	if requireImmutable {
		for _, input := range closure.ResolvedFiles {
			if input.LogicalName == "go-toolchain/bin/go" {
				continue
			}
			destination, ok := capturedCompilerClosureFileDestination(root, goRoot, moduleCacheRoot, input, closure.NativeIncludeRoots, closure.NativeLinkRoots)
			if !ok {
				_ = snapshot.Remove(context.WithoutCancel(ctx))
				return nil, compilerSnapshotPathError("external compiler authority", input.LogicalName, compilerModuleForPath(closure, input.SourcePath), input.SourcePath, "select a repository, GOROOT, or GOMODCACHE input with a supported snapshot destination", root, goRoot, moduleCacheRoot)
			}
			if err := verifyCompilerInputDigest(filepath.Join(snapshot.Dir, destination), input.Digest, input.LogicalName); err != nil {
				_ = snapshot.Remove(context.WithoutCancel(ctx))
				return nil, err
			}
		}
		for _, authority := range closure.Authorities {
			if authority.Digest == "absent" || authority.Module == "go-toolchain" && (authority.Kind == "driver" || authority.Kind == "launcher") || authority.Module == "cgo-toolchain" {
				continue
			}
			for _, path := range []string{authority.Path, authority.ResolvedPath} {
				if path == "" {
					continue
				}
				if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
					continue
				} else if statErr != nil {
					_ = snapshot.Remove(context.WithoutCancel(ctx))
					return nil, fmt.Errorf("inspect captured module authority %s/%s: %w", authority.Module, authority.Kind, statErr)
				}
				destination, ok := capturedCompilerAuthorityDestination(root, goRoot, moduleCacheRoot, authority, path)
				if !ok {
					_ = snapshot.Remove(context.WithoutCancel(ctx))
					class := "external module authority"
					action := "move the module authority under the repository or configured module cache"
					if authority.Module == "go-toolchain" {
						class = "Go toolchain authority"
						action = "configure a complete, capturable GOROOT for this build"
					} else if strings.Contains(authority.Module, "cache") {
						class = "Go module cache authority"
						action = "configure GOMODCACHE to a complete, capturable module cache"
					}
					return nil, compilerSnapshotPathError(class, authority.Kind, authority.Module, path, action, root, goRoot, moduleCacheRoot)
				}
				if err := verifyCompilerInputDigest(filepath.Join(snapshot.Dir, destination), authority.Digest, authority.Module+"/"+authority.Kind); err != nil {
					_ = snapshot.Remove(context.WithoutCancel(ctx))
					return nil, err
				}
			}
		}
	}
	return snapshot, nil
}
