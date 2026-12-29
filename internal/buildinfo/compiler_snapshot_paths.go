package buildinfo

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"

	"github.com/vrooli/vrooli/internal/inputcapture"
	"github.com/vrooli/vrooli/internal/values"
)

// SnapshotCompileEnvironment is env for compiling from a compiler snapshot. The
// snapshot holds everything the build needs, so Go may not fetch anything: a
// file that is missing fails the build here instead of being replaced by a
// download. It belongs to the compile alone. The recorded build context names
// the module source of this computer, and that didn't change.
func SnapshotCompileEnvironment(env []string) []string {
	return values.SetEnv(env, "GOPROXY", "off")
}

// moduleArchiveSums returns the recorded archive sum of every module that files
// come from. Go takes an unpacked module for whole only with this sum beside
// it, and otherwise downloads the module again. Go checks it against go.sum in
// every build, so it needs no place of its own in the closure's identity.
func moduleArchiveSums(moduleCacheRoot string, files []inputcapture.Input) ([]inputcapture.Input, error) {
	var sums []inputcapture.Input
	seen := map[string]bool{}
	for _, file := range files {
		if file.SourceRoot != moduleCacheRoot {
			continue
		}
		relative := moduleArchiveSumPath(file.RelativePath)
		if relative == "" || seen[relative] {
			continue
		}
		seen[relative] = true
		if _, err := os.Stat(filepath.Join(moduleCacheRoot, relative)); errors.Is(err, os.ErrNotExist) {
			continue // Go says which module it lacks.
		} else if err != nil {
			return nil, fmt.Errorf("inspect the recorded sum of a module: %w", err)
		}
		sums = append(sums, inputcapture.Input{SourceRoot: moduleCacheRoot, RelativePath: relative, DestinationPath: filepath.Join(CapturedModuleCacheDir, relative)})
	}
	return sums, nil
}

// moduleArchiveSumPath turns <module>@<version>/<file> into the place of that
// module's sum. Both spell the module and the version the same way.
func moduleArchiveSumPath(relative string) string {
	parts := strings.Split(filepath.ToSlash(relative), "/")
	for index, part := range parts {
		if name, version, ok := strings.Cut(part, "@"); ok && name != "" {
			module := append(slices.Clone(parts[:index]), name)
			return filepath.Join("cache", "download", filepath.Join(module...), "@v", version+".ziphash")
		}
	}
	return ""
}

func selectedGoToolchainRoot(closure GoCompilerInputClosure) string {
	for _, authority := range closure.Authorities {
		if authority.Module != "go-toolchain" || authority.Kind != "selected-driver" {
			continue
		}
		selectedDriver := strings.TrimSpace(authority.Path)
		if selectedDriver == "" {
			selectedDriver = strings.TrimSpace(authority.ResolvedPath)
		}
		if selectedDriver == "" {
			continue
		}
		return filepath.Dir(filepath.Dir(selectedDriver))
	}
	return ""
}

// appendNativeIncludeSourceTreePath preserves package-relative quoted include
// paths for selected headers that originate in a source tree. The .native-sdk
// copy supports SDK-root include lookup; this second, exact-file copy keeps
// includes such as "libsecp256k1/include/secp256k1.h" resolvable relative to
// their Go package directory without adding unselected files to the snapshot.
func appendNativeIncludeSourceTreePath(root, goRoot, moduleCacheRoot, path string, paths *[]string, files *[]inputcapture.Input) error {
	if pathWithinRoot(root, path) {
		return appendLocalSnapshotPath(root, path, paths)
	}
	for _, boundary := range []struct {
		root        string
		destination string
	}{
		{root: goRoot, destination: CapturedGoRootDir},
		{root: moduleCacheRoot, destination: CapturedModuleCacheDir},
	} {
		if boundary.root == "" || !pathWithinRoot(boundary.root, path) {
			continue
		}
		relative, err := filepath.Rel(boundary.root, path)
		if err != nil || !filepath.IsLocal(relative) {
			return fmt.Errorf("native include input path is not local to its selected source tree")
		}
		*files = append(*files, inputcapture.Input{
			SourceRoot: boundary.root, RelativePath: relative,
			DestinationPath: filepath.Join(boundary.destination, relative),
		})
		return nil
	}
	return nil
}

func capturedCompilerAuthorityDestination(root, goRoot, moduleCacheRoot string, authority GoCompilerInputAuthority, path string) (string, bool) {
	if authority.Module == "go-environment" && authority.Kind == "goenv" {
		return filepath.Join(".go-env", "go.env"), true
	}
	return capturedCompilerInputDestination(root, goRoot, moduleCacheRoot, path)
}

func nativeIncludeInput(logical, _ string, roots []string) (int, string, bool) {
	parts := strings.Split(filepath.ToSlash(logical), "/")
	if len(parts) < 4 || parts[0] != "cgo" || !strings.HasPrefix(parts[2], "include-") {
		return 0, "", false
	}
	index, err := strconv.Atoi(strings.TrimPrefix(parts[2], "include-"))
	if err != nil || index < 0 {
		return 0, "", false
	}
	_ = roots // The stable logical index may outlive a filtered platform include-root list.
	relative := filepath.FromSlash(strings.Join(parts[3:], "/"))
	if !filepath.IsLocal(relative) || relative == "." {
		return 0, "", false
	}
	return index, relative, true
}

func nativeIncludeRootForPath(index int, relative, selected string, roots []string) (string, bool) {
	if index < 0 || index >= len(roots) {
		return "", false
	}
	root := filepath.Clean(roots[index])
	selectedPath := filepath.Join(root, relative)
	info, err := os.Stat(selectedPath)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	// Compiler dependency output may canonicalize a header through a symlink.
	// Accept that alias only when it resolves to the exact file beneath the
	// selected include root; never infer a new SDK root from an arbitrary path.
	if resolveExistingSymlinkPath(selectedPath) != resolveExistingSymlinkPath(selected) {
		return "", false
	}
	return root, true
}

func addGoEnvironmentAuthority(root, selected string, authorities map[string]GoCompilerInputAuthority, readFile func(string) ([]byte, error)) error {
	selected = strings.TrimSpace(selected)
	key := "go-environment\x00goenv"
	if selected == "" || selected == "off" {
		authorities[key] = GoCompilerInputAuthority{Module: "go-environment", Kind: "goenv", Path: "off", Digest: "disabled"}
		return nil
	}
	if !filepath.IsAbs(selected) {
		selected = filepath.Join(root, selected)
	}
	absolute, err := filepath.Abs(selected)
	if err != nil {
		return fmt.Errorf("resolve selected GOENV path: %w", err)
	}
	data, err := readFile(absolute)
	if errors.Is(err, os.ErrNotExist) {
		authorities[key] = GoCompilerInputAuthority{Module: "go-environment", Kind: "goenv", Path: filepath.Clean(absolute), ResolvedPath: filepath.Clean(absolute), Digest: "absent"}
		return nil
	}
	if err != nil {
		return fmt.Errorf("read selected GOENV file: %w", err)
	}
	sum := sha256.Sum256(data)
	authorities[key] = GoCompilerInputAuthority{Module: "go-environment", Kind: "goenv", Path: filepath.Clean(absolute), ResolvedPath: resolveExistingSymlinkPath(absolute), Digest: hex.EncodeToString(sum[:])}
	return nil
}

func capturedCompilerClosureFileDestination(root, goRoot, moduleCacheRoot string, input GoCompilerInputFile, nativeIncludeRoots, nativeLinkRoots []string) (string, bool) {
	if index, relative, ok := nativeIncludeInput(input.LogicalName, input.SourcePath, nativeIncludeRoots); ok {
		return filepath.Join(".native-sdk", fmt.Sprintf("include-%03d", index), relative), true
	}
	if index, relative, ok := nativeLinkInput(input.LogicalName, input.SourcePath, nativeLinkRoots); ok {
		return filepath.Join(".native-sdk", fmt.Sprintf("link-%03d", index), relative), true
	}
	return capturedCompilerInputDestination(root, goRoot, moduleCacheRoot, input.SourcePath)
}

func nativeLinkInput(logical, sourcePath string, roots []string) (int, string, bool) {
	parts := strings.Split(filepath.ToSlash(logical), "/")
	if len(parts) < 5 || parts[0] != "cgo" || parts[2] != "link" {
		return 0, "", false
	}
	return nativeInputRootIndex(sourcePath, roots)
}

// NativeLinkInputForSnapshot returns the stable native-library-root index and
// relative filename used when rebinding one resolved link input into a closure
// snapshot. The index follows NativeLinkRoots ordering.
func NativeLinkInputForSnapshot(logical, sourcePath string, roots []string) (int, string, bool) {
	return nativeLinkInput(logical, sourcePath, roots)
}

func nativeInputRootIndex(sourcePath string, roots []string) (int, string, bool) {
	absolute, err := filepath.Abs(sourcePath)
	if err != nil {
		return 0, "", false
	}
	for index, root := range roots {
		if filepath.Clean(filepath.Dir(absolute)) == filepath.Clean(root) {
			return index, filepath.Base(absolute), true
		}
	}
	return 0, "", false
}

func nativeInputRootForPath(index int, sourcePath string, roots []string) (string, bool) {
	if index < 0 || index >= len(roots) {
		return "", false
	}
	root := filepath.Clean(roots[index])
	if filepath.Clean(filepath.Dir(sourcePath)) != root {
		return "", false
	}
	return root, true
}

func capturedCompilerInputDestination(root, goRoot, moduleCacheRoot, path string) (string, bool) {
	for _, boundary := range []struct{ root, destination string }{
		{root: root},
		{root: goRoot, destination: CapturedGoRootDir},
		{root: moduleCacheRoot, destination: CapturedModuleCacheDir},
	} {
		if boundary.root == "" || !pathWithinRoot(boundary.root, path) {
			continue
		}
		relative, err := filepath.Rel(boundary.root, path)
		if err != nil || !filepath.IsLocal(relative) {
			return "", false
		}
		if boundary.destination != "" {
			relative = filepath.Join(boundary.destination, relative)
		}
		return relative, true
	}
	return "", false
}

func compilerSnapshotPathError(class, logical, module, path, action, root, goRoot, moduleCache string) error {
	return UncapturableGoCompilerInputError{
		Class:          class,
		Module:         module,
		LogicalName:    logical,
		ResolvedPath:   compilerSnapshotPathLabel(path, root, goRoot, moduleCache),
		RequiredAction: action,
	}
}

func compilerSnapshotPathLabel(path, root, goRoot, moduleCache string) string {
	for _, boundary := range []struct{ root, label string }{
		{root: root},
		{root: goRoot, label: "$GOROOT"},
		{root: moduleCache, label: "$GOMODCACHE"},
	} {
		if boundary.root == "" || !pathWithinRoot(boundary.root, path) {
			continue
		}
		relative, err := filepath.Rel(boundary.root, filepath.Clean(path))
		if err == nil && filepath.IsLocal(relative) {
			if boundary.label == "" {
				return filepath.ToSlash(relative)
			}
			return filepath.ToSlash(filepath.Join(boundary.label, relative))
		}
	}
	base := filepath.Base(filepath.Clean(path))
	if base == "." || base == string(filepath.Separator) {
		return "<external>"
	}
	return filepath.ToSlash(filepath.Join("<external>", base))
}

func compilerModuleForPath(closure GoCompilerInputClosure, path string) string {
	bestModule := ""
	bestLength := -1
	for _, pkg := range closure.Packages {
		for _, directory := range []string{pkg.Directory, pkg.ResolvedDirectory} {
			if directory == "" || !pathWithinRoot(directory, path) {
				continue
			}
			if len(directory) > bestLength {
				bestModule = pkg.ImportPath
				bestLength = len(directory)
			}
		}
	}
	if bestModule != "" {
		return bestModule
	}
	for _, authority := range closure.Authorities {
		if authority.Kind != "go.mod" || authority.Module == "" || authority.Path == "" {
			continue
		}
		moduleRoot := filepath.Dir(authority.Path)
		if !pathWithinRoot(moduleRoot, path) {
			continue
		}
		if len(moduleRoot) > bestLength {
			bestModule = authority.Module
			bestLength = len(moduleRoot)
		}
	}
	return bestModule
}

func verifyCompilerInputDigest(path, expected, logical string) error {
	if logical == "vrooli-runtime/runtime-home-snapshot" {
		// The authority digest describes the contract's canonical runtime-home
		// projection, while the captured file is the full repo contract. Verify
		// the projection from that captured contract instead of comparing the
		// full file bytes to a digest of the projection.
		root := filepath.Dir(filepath.Dir(path))
		contract, err := repocontract.LoadDefault(root)
		if err != nil {
			return fmt.Errorf("load captured runtime-home contract %s: %w", path, err)
		}
		snapshot, err := contract.RuntimeHomeSnapshot()
		if err != nil {
			return fmt.Errorf("resolve captured runtime-home snapshot %s: %w", path, err)
		}
		sum := sha256.Sum256(snapshot)
		if hex.EncodeToString(sum[:]) != expected {
			return fmt.Errorf("compiler input %s changed while its immutable snapshot was captured", logical)
		}
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read immutable compiler input %s: %w", logical, err)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != expected {
		return fmt.Errorf("compiler input %s changed while its immutable snapshot was captured", logical)
	}
	return nil
}

func validateSnapshotGoDriver(selectedDriver, goRoot string, readFile func(string) ([]byte, error)) error {
	if readFile == nil {
		readFile = os.ReadFile
	}
	extension := ""
	if runtime.GOOS == "windows" {
		extension = ".exe"
	}
	goRootDriver := filepath.Join(goRoot, "bin", "go"+extension)
	selectedBytes, err := readFile(selectedDriver)
	if err != nil {
		return fmt.Errorf("read selected Go driver %s: %w", selectedDriver, err)
	}
	goRootBytes, err := readFile(goRootDriver)
	if err != nil {
		return fmt.Errorf("read GOROOT Go driver %s: %w", goRootDriver, err)
	}
	if !bytes.Equal(selectedBytes, goRootBytes) {
		return UncapturableGoDriverError{SelectedDriver: selectedDriver, GOROOTDriver: goRootDriver}
	}
	return nil
}

func explicitEnvironmentValue(environment []string, exact bool, key string) string {
	for i := len(environment) - 1; i >= 0; i-- {
		name, value, ok := strings.Cut(environment[i], "=")
		if ok && name == key {
			return value
		}
	}
	if exact {
		return ""
	}
	return os.Getenv(key)
}

func appendLocalSnapshotPath(root, path string, paths *[]string) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	absolute := path
	if !filepath.IsAbs(absolute) {
		absolute = filepath.Join(root, absolute)
	}
	absolute, err := filepath.Abs(absolute)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(root, absolute)
	if err != nil {
		return err
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || relative == "." {
		return nil // External toolchain inputs are represented by their resolved authority.
	}
	*paths = append(*paths, filepath.ToSlash(relative))
	return nil
}

func pathWithinRoot(root, path string) bool {
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	relative, err := filepath.Rel(root, filepath.Clean(path))
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func addGoToolchainIncludeInputs(goRoot string, files *[]inputcapture.Input) error {
	includeRoot := filepath.Join(goRoot, "pkg", "include")
	if err := filepath.WalkDir(includeRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(goRoot, path)
		if err != nil {
			return err
		}
		*files = append(*files, inputcapture.Input{
			SourceRoot: goRoot, RelativePath: relative,
			DestinationPath: filepath.Join(CapturedGoRootDir, relative),
		})
		return nil
	}); err != nil {
		return err
	}

	// The Go assembler resolves runtime's cgo ABI headers from pkg/include/cgo
	// when rebuilding the standard library. Release archives keep these source
	// files under src/runtime/cgo instead of pkg/include, so copy their bytes to
	// the include location the compiler consumes in an isolated GOROOT snapshot.
	runtimeCGORoot := filepath.Join(goRoot, "src", "runtime", "cgo")
	return filepath.WalkDir(runtimeCGORoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".h" {
			return nil
		}
		relative, err := filepath.Rel(goRoot, path)
		if err != nil {
			return err
		}
		*files = append(*files, inputcapture.Input{
			SourceRoot: goRoot, RelativePath: relative,
			DestinationPath: filepath.Join(CapturedGoRootDir, "pkg", "include", "cgo", entry.Name()),
		})
		return nil
	})
}
