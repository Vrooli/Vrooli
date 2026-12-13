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
	"sort"
	"strings"
)

// Missing matches can be valid for an inactive build-tagged source. The Go
// compiler remains responsible for rejecting them when that source is active.
var errUnmatchedEmbed = errors.New("embed pattern has no usable matches")

// GoCompilerInputClosure is the compiler-resolved, target-specific package
// input set for one Go build invocation. Files are stable logical names with
// content digests; absolute checkout and module-cache paths are not persisted.
type GoCompilerInputClosure struct {
	Fingerprint string
	Targets     []string
	Files       []string
	// ResolvedFiles is sorted by LogicalName. SourcePath preserves the absolute
	// path selected by go list (or its overlay); ResolvedPath follows symlinks
	// when they exist. LogicalName is stable across checkout locations.
	ResolvedFiles []GoCompilerInputFile
	// Packages is sorted by ImportPath; each package's embed patterns are sorted.
	Packages []GoCompilerInputPackage
	// NativeIncludeRoots are the ordered include roots selected by the native
	// C/C++ driver for cgo packages. Resolved cgo headers use this order to map
	// them into an immutable native-input snapshot.
	NativeIncludeRoots []string
	// NativeLinkRoots are selected external library search roots in logical
	// closure order, used to rebind captured cgo link inputs.
	NativeLinkRoots []string
	// Authorities is sorted by module and kind. Paths may be absent on disk
	// (for example a not-yet-created go.sum); ResolvedPath is canonical if present.
	Authorities          []GoCompilerInputAuthority
	Overlays             []GoOverlayEntry
	OverlayDescriptors   []string
	AuthorityFingerprint string
	FileCount            int
}

type GoCompilerInputFile struct {
	LogicalName      string
	SourcePath       string
	ResolvedPath     string
	Digest           string
	Standard         bool
	LocalReplacement bool
}

type GoCompilerInputPackage struct {
	ImportPath        string
	Standard          bool
	Directory         string
	ResolvedDirectory string
	EmbedPatterns     []string
}

type GoCompilerInputAuthority struct {
	Module       string
	Kind         string
	Path         string
	ResolvedPath string
	Digest       string
}

// UncapturableGoOverlayError reports an overlay descriptor that cannot yet be
// rebound into the immutable compiler snapshot. Callers must stop before
// invoking the compiler so the published receipt cannot describe different
// overlay bytes from the build.
type UncapturableGoOverlayError struct {
	Descriptor string
}

func (e UncapturableGoOverlayError) Error() string {
	return fmt.Sprintf("Go overlay descriptor %s (module go-overlay) cannot be rebound into the compiler snapshot; remove the GOFLAGS overlay or use a supported captured overlay mapping", safeCompilerPathBase(e.Descriptor))
}

// UncapturableGoToolExecError reports a go build -toolexec helper that is not
// part of the immutable compiler snapshot. The compiler must not run while the
// receipt omits that executable's bytes.
type UncapturableGoToolExecError struct {
	Command string
}

func (e UncapturableGoToolExecError) Error() string {
	return fmt.Sprintf("Go -toolexec helper %s (module go-toolchain) cannot be captured as compiler input; remove -toolexec or use a supported compiler toolchain", safeCompilerPathBase(e.Command))
}

// UncapturableGoCompilerInputError identifies an input path class that cannot
// be rebound into an immutable compiler snapshot.
type UncapturableGoCompilerInputError struct {
	Class          string
	Module         string
	LogicalName    string
	ResolvedPath   string
	RequiredAction string
}

func (e UncapturableGoCompilerInputError) Error() string {
	input := strings.TrimSpace(e.LogicalName)
	if input == "" {
		input = "unknown compiler input"
	}
	message := fmt.Sprintf("compiler input %s cannot be captured immutably (%s)", input, e.Class)
	if e.Module != "" {
		message += " in module " + e.Module
	}
	if e.ResolvedPath != "" {
		message += " at " + e.ResolvedPath
	}
	if e.RequiredAction != "" {
		message += "; " + e.RequiredAction
	}
	return message
}

// UncapturableGoDriverError reports a selected Go driver that differs from the
// driver the immutable snapshot would execute. Snapshot builds use the copied
// GOROOT driver, so accepting another binary would receipt one compiler and
// execute another.
type UncapturableGoDriverError struct {
	SelectedDriver string
	GOROOTDriver   string
}

func (e UncapturableGoDriverError) Error() string {
	return fmt.Sprintf("selected Go driver %s differs from GOROOT driver %s; configure the selected driver and GOROOT to the same supported toolchain", safeCompilerPathBase(e.SelectedDriver), safeCompilerPathBase(e.GOROOTDriver))
}

func safeCompilerPathBase(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return "<unknown>"
	}
	base := filepath.Base(path)
	if base == "." || base == string(filepath.Separator) {
		return "<external>"
	}
	return filepath.ToSlash(filepath.Join("<external>", base))
}

// GoCompilerInputOptions describes the package selection portion of a Go
// compiler invocation. BuildFlags and Environment must be the same values used
// by the corresponding go build command. Overlay mappings are passed as a
// generated -overlay file and are also resolved when hashing selected files.
type GoCompilerInputOptions struct {
	Context   context.Context
	Root      string
	GoCommand string
	// GoCommandAuthorityPath names the wrapper bytes that selected GoCommand.
	// Snapshot builds set this to the immutable captured launcher copy while
	// executing the captured GOROOT driver directly.
	GoCommandAuthorityPath string
	Environment            []string
	// ExactEnvironment makes Environment the complete child environment. The
	// default preserves the historical behavior of overlaying it on os.Environ.
	ExactEnvironment bool
	// IncludeRuntimeHomeAuthority binds the canonical structural snapshot that
	// RuntimeHomeBuildFlag embeds in native Vrooli executables.
	IncludeRuntimeHomeAuthority bool
	// EffectiveGoSettings is the exact `go env -json` result already resolved
	// by ResolveGoBuildContext. Direct closure callers may omit it.
	EffectiveGoSettings map[string]string
	// PackageListJSON lets callers that already obtained go list output feed it
	// through the same authoritative decoder and fingerprint path.
	PackageListJSON []byte
	ReadFile        func(string) ([]byte, error)
	Target          string
	BuildFlags      []string
	Overlays        []GoOverlayEntry
}

func manifestFileNames(files []closureFile) []string {
	names := make([]string, 0, len(files))
	for _, file := range files {
		names = append(names, file.Name)
	}
	return names
}

func compilerPackageFiles(pkg goListPackage) []string {
	var files []string
	for _, group := range [][]string{pkg.GoFiles, pkg.CgoFiles, pkg.CFiles, pkg.CXXFiles, pkg.MFiles, pkg.HFiles, pkg.FFiles, pkg.SFiles, pkg.SwigFiles, pkg.SwigCXX, pkg.SysoFiles, pkg.EmbedFiles} {
		files = append(files, group...)
	}
	slices.Sort(files)
	return slices.Compact(files)
}

func addGoToolchainInputs(goCommand string, settings map[string]string, files map[string]string, details map[string]GoCompilerInputFile, authorities map[string]GoCompilerInputAuthority, readFile func(string) ([]byte, error)) error {
	tools := []struct{ logical, path, kind string }{{logical: "go-toolchain/bin/go", path: goCommand, kind: "driver"}}
	goRoot := strings.TrimSpace(settings["GOROOT"])
	if goRoot == "" {
		return errors.New("Go compiler settings omit GOROOT; selected toolchain driver cannot be proven")
	}
	hostExtension := ""
	if runtime.GOOS == "windows" {
		hostExtension = ".exe"
	}
	tools = append(tools, struct{ logical, path, kind string }{
		logical: "go-toolchain/goroot/bin/go" + hostExtension,
		path:    filepath.Join(goRoot, "bin", "go"+hostExtension),
		kind:    "selected-driver",
	})
	toolDir := strings.TrimSpace(settings["GOTOOLDIR"])
	if toolDir == "" {
		return errors.New("Go compiler settings omit GOTOOLDIR; selected compiler binaries cannot be proven")
	}
	toolNames := []string{"compile", "link", "asm"}
	if settings["CGO_ENABLED"] == "1" {
		toolNames = append(toolNames, "cgo")
	}
	toolExtension := ""
	if runtime.GOOS == "windows" {
		toolExtension = ".exe"
	}
	for _, name := range toolNames {
		tools = append(tools, struct{ logical, path, kind string }{
			logical: "go-toolchain/tool/" + name + toolExtension,
			path:    filepath.Join(toolDir, name+toolExtension),
			kind:    "tool:" + name,
		})
	}
	versionFile := filepath.Join(goRoot, "VERSION")
	versionData, err := readFile(versionFile)
	if err != nil {
		return fmt.Errorf("read selected Go toolchain VERSION file %s: %w", versionFile, err)
	}
	versionSum := sha256.Sum256(versionData)
	versionDigest := hex.EncodeToString(versionSum[:])
	versionAbs, err := filepath.Abs(versionFile)
	if err != nil {
		return err
	}
	versionResolved := resolveExistingSymlinkPath(versionAbs)
	versionLogical := "go-toolchain/VERSION"
	files[versionLogical] = versionDigest
	details[versionLogical] = GoCompilerInputFile{LogicalName: versionLogical, SourcePath: filepath.Clean(versionAbs), ResolvedPath: versionResolved, Digest: versionDigest}
	authorities["go-toolchain\x00version-file"] = GoCompilerInputAuthority{Module: "go-toolchain", Kind: "version-file", Path: filepath.Clean(versionAbs), ResolvedPath: versionResolved, Digest: versionDigest}
	for _, tool := range tools {
		path, err := filepath.Abs(tool.path)
		if err != nil {
			return fmt.Errorf("resolve Go %s binary: %w", tool.kind, err)
		}
		data, err := readFile(path)
		if err != nil {
			return fmt.Errorf("read selected Go %s binary %s: %w", tool.kind, path, err)
		}
		sum := sha256.Sum256(data)
		digest := hex.EncodeToString(sum[:])
		resolved := resolveExistingSymlinkPath(path)
		files[tool.logical] = digest
		details[tool.logical] = GoCompilerInputFile{LogicalName: tool.logical, SourcePath: filepath.Clean(path), ResolvedPath: resolved, Digest: digest}
		authorities["go-toolchain\x00"+tool.kind] = GoCompilerInputAuthority{Module: "go-toolchain", Kind: tool.kind, Path: filepath.Clean(path), ResolvedPath: resolved, Digest: digest}
	}
	return nil
}

func compilerEnvironment(environment []string, exact bool) []string {
	if exact {
		return mergeEnvironment(nil, environment)
	}
	return mergeEnvironment(os.Environ(), environment)
}

func resolveExistingSymlinkPath(name string) string {
	clean, err := filepath.Abs(name)
	if err != nil {
		return filepath.Clean(name)
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		if absolute, err := filepath.Abs(resolved); err == nil {
			return filepath.Clean(absolute)
		}
	}
	return filepath.Clean(clean)
}

func sortedUnique(values []string) []string {
	result := append([]string(nil), values...)
	sort.Strings(result)
	return slices.Compact(result)
}

func sortedCompilerFiles(values map[string]GoCompilerInputFile) []GoCompilerInputFile {
	result := make([]GoCompilerInputFile, 0, len(values))
	for _, value := range values {
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].LogicalName < result[j].LogicalName })
	return result
}

func sortedCompilerPackages(values map[string]GoCompilerInputPackage) []GoCompilerInputPackage {
	result := make([]GoCompilerInputPackage, 0, len(values))
	for _, value := range values {
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ImportPath < result[j].ImportPath })
	return result
}

func sortedCompilerAuthorities(values map[string]GoCompilerInputAuthority) []GoCompilerInputAuthority {
	result := make([]GoCompilerInputAuthority, 0, len(values))
	for _, value := range values {
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Module != result[j].Module {
			return result[i].Module < result[j].Module
		}
		return result[i].Kind < result[j].Kind
	})
	return result
}
