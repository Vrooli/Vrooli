package worker

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

// RuntimeBundleSchema identifies the digest-pinned runtime a worker installs
// before it claims a training job. The bundle describes the interpreter,
// packages, engines, and (optionally) a relocatable archive the coordinator
// publishes into its blob store.
const (
	RuntimeBundleSchema  = "model-variant-runtime-bundle/v1"
	RuntimeReceiptSchema = "model-variant-runtime-receipt/v1"
	// RuntimeLabelPrefix names the scheduler label a worker advertises after it
	// materializes a bundle: runtime:<sha256>.
	RuntimeLabelPrefix = "runtime:"

	// maxRuntimeExtractBytes bounds a decompressed runtime archive so a
	// malicious or corrupt bundle cannot fill the worker's disk.
	maxRuntimeExtractBytes = int64(16 << 30)
)

// RuntimeBundle is the portable description of a training/transform runtime.
// It is content-addressed: SHA256 covers every other field, so a worker can
// prove the coordinator did not swap an interpreter or a package list.
type RuntimeBundle struct {
	Schema    string                `json:"schema"`
	CreatedAt time.Time             `json:"created_at"`
	Platform  string                `json:"platform"`
	Python    RuntimePython         `json:"python"`
	Packages  []RuntimePackage      `json:"packages,omitempty"`
	Engines   []RuntimeEngine       `json:"engines,omitempty"`
	Archive   *modelvariant.FilePin `json:"archive,omitempty"`
	Env       map[string]string     `json:"env,omitempty"`
	Notes     []string              `json:"notes,omitempty"`
	SHA256    string                `json:"sha256,omitempty"`
}

// RuntimePython pins the interpreter a bundle provides. Executable is relative
// to the archive root when Archive is set, and an absolute path or PATH name
// otherwise.
type RuntimePython struct {
	Version    string `json:"version"`
	Executable string `json:"executable"`
}

// RuntimePackage is one pinned Python distribution.
type RuntimePackage struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// RuntimeEngine is one pinned model engine (torch, transformers, peft, ...).
type RuntimeEngine struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// RuntimeReceipt is the worker-local proof that a bundle was fetched, verified,
// extracted, and probed. It is safe to persist beside the job materialization.
type RuntimeReceipt struct {
	Schema          string            `json:"schema"`
	SourceSHA256    string            `json:"source_sha256"`
	Root            string            `json:"root"`
	Interpreter     string            `json:"interpreter"`
	ProbedPython    string            `json:"probed_python"`
	Environment     map[string]string `json:"environment"`
	Archive         *MaterializedFile `json:"archive,omitempty"`
	Packages        []string          `json:"packages,omitempty"`
	Engines         []string          `json:"engines,omitempty"`
	PackageVersions map[string]string `json:"package_versions,omitempty"`
	MaterializedAt  time.Time         `json:"materialized_at"`
}

// BuildRuntimeBundle validates a bundle and stamps its deterministic digest.
// The caller supplies CreatedAt through now so repeated builds are stable.
func BuildRuntimeBundle(bundle RuntimeBundle, now time.Time) (RuntimeBundle, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	bundle.Schema = RuntimeBundleSchema
	bundle.CreatedAt = now.UTC()
	bundle.SHA256 = ""
	if err := ValidateRuntimeBundle(bundle); err != nil {
		return RuntimeBundle{}, err
	}
	digest, err := runtimeBundleDigest(bundle)
	if err != nil {
		return RuntimeBundle{}, err
	}
	bundle.SHA256 = digest
	return bundle, nil
}

// ValidateRuntimeBundle checks the structural contract before any bytes move.
func ValidateRuntimeBundle(bundle RuntimeBundle) error {
	if bundle.Schema != RuntimeBundleSchema {
		return fmt.Errorf("runtime bundle schema %q is not %q", bundle.Schema, RuntimeBundleSchema)
	}
	if bundle.CreatedAt.IsZero() {
		return errors.New("runtime bundle created_at is required")
	}
	if strings.TrimSpace(bundle.Platform) == "" {
		return errors.New("runtime bundle platform is required")
	}
	if strings.TrimSpace(bundle.Python.Version) == "" || strings.TrimSpace(bundle.Python.Executable) == "" {
		return errors.New("runtime bundle python version and executable are required")
	}
	if bundle.Archive != nil {
		if strings.TrimSpace(bundle.Archive.Path) == "" || len(bundle.Archive.SHA256) != 64 || bundle.Archive.Bytes <= 0 {
			return errors.New("runtime bundle archive needs path, 64-hex sha256, and positive bytes")
		}
		if filepath.IsAbs(bundle.Python.Executable) || escapesArchive(bundle.Python.Executable) {
			return errors.New("runtime bundle python executable must be a relative path inside the archive")
		}
	}
	for _, pkg := range bundle.Packages {
		if strings.TrimSpace(pkg.Name) == "" || strings.TrimSpace(pkg.Version) == "" {
			return errors.New("runtime bundle packages need name and version")
		}
	}
	for _, engine := range bundle.Engines {
		if strings.TrimSpace(engine.Name) == "" || strings.TrimSpace(engine.Version) == "" {
			return errors.New("runtime bundle engines need name and version")
		}
	}
	for key := range bundle.Env {
		if strings.TrimSpace(key) == "" {
			return errors.New("runtime bundle env keys must be non-empty")
		}
	}
	return nil
}

// RuntimeBundleMatches reports whether a pinned bundle digest is the same one a
// worker advertises. It is the scheduler's label check.
func RuntimeBundleMatches(worker Worker, digest string) bool {
	digest = strings.TrimSpace(digest)
	if digest == "" {
		return true
	}
	if strings.TrimSpace(worker.Runtime) == digest {
		return true
	}
	label := RuntimeLabelPrefix + digest
	for _, value := range worker.Labels {
		if value == label {
			return true
		}
	}
	return false
}

// MaterializeRuntime fetches, verifies, extracts, and probes a runtime bundle.
// An archive is fetched by digest through the coordinator client; a bundle with
// no archive points at an already-provisioned host interpreter.
func MaterializeRuntime(ctx context.Context, fetcher ToolFetcher, bundle RuntimeBundle, runtimeRoot string) (RuntimeReceipt, error) {
	if err := validateRoot(runtimeRoot); err != nil {
		return RuntimeReceipt{}, fmt.Errorf("runtime root: %w", err)
	}
	if err := ValidateRuntimeBundle(bundle); err != nil {
		return RuntimeReceipt{}, err
	}
	if strings.TrimSpace(bundle.SHA256) == "" {
		return RuntimeReceipt{}, errors.New("runtime bundle sha256 is required; build the bundle with BuildRuntimeBundle")
	}
	digest, err := runtimeBundleDigest(bundle)
	if err != nil {
		return RuntimeReceipt{}, err
	}
	if digest != bundle.SHA256 {
		return RuntimeReceipt{}, fmt.Errorf("runtime bundle digest %s does not match declared %s", digest, bundle.SHA256)
	}
	if bundle.Archive != nil && fetcher == nil {
		return RuntimeReceipt{}, errors.New("runtime bundle has an archive but no fetcher is configured")
	}

	receipt := RuntimeReceipt{
		Schema:         RuntimeReceiptSchema,
		SourceSHA256:   bundle.SHA256,
		Root:           runtimeRoot,
		Environment:    RuntimeEnvironment(runtimeRoot),
		MaterializedAt: time.Now().UTC(),
	}
	if err := os.MkdirAll(runtimeRoot, 0o700); err != nil {
		return receipt, err
	}

	interpreter := ""
	if bundle.Archive != nil {
		archivePath := filepath.Join(runtimeRoot, "runtime.tar.gz")
		if err := fetcher.FetchTool(ctx, bundle.Archive.SHA256, bundle.Archive.Bytes, archivePath); err != nil {
			return receipt, fmt.Errorf("fetch runtime archive: %w", err)
		}
		if err := verifyRuntimeArchive(archivePath, bundle.Archive); err != nil {
			return receipt, err
		}
		if err := extractRuntimeArchive(archivePath, runtimeRoot); err != nil {
			return receipt, err
		}
		receipt.Archive = &MaterializedFile{
			Role: "runtime", SHA256: bundle.Archive.SHA256, Bytes: bundle.Archive.Bytes,
			SourcePath: bundle.Archive.Path, LocalPath: archivePath,
		}
		interpreter = filepath.Join(runtimeRoot, filepath.FromSlash(bundle.Python.Executable))
	} else {
		interpreter = strings.TrimSpace(bundle.Python.Executable)
		if !filepath.IsAbs(interpreter) {
			resolved, err := exec.LookPath(interpreter)
			if err != nil {
				return receipt, fmt.Errorf("resolve runtime interpreter %q: %w", interpreter, err)
			}
			interpreter = resolved
		}
	}
	info, err := os.Stat(interpreter)
	if err != nil {
		return receipt, fmt.Errorf("runtime interpreter %s: %w", interpreter, err)
	}
	if info.IsDir() {
		return receipt, fmt.Errorf("runtime interpreter %s is a directory", interpreter)
	}
	receipt.Interpreter = interpreter
	for key, value := range bundle.Env {
		receipt.Environment[key] = value
	}

	probed, err := ProbeRuntime(ctx, interpreter)
	if err != nil {
		return receipt, err
	}
	receipt.ProbedPython = probed
	if !runtimeVersionMatches(bundle.Python.Version, probed) {
		return receipt, fmt.Errorf("runtime python %s does not satisfy bundle requirement %s", probed, bundle.Python.Version)
	}
	names := runtimeDistributionNames(bundle)
	if len(names) > 0 {
		versions, err := ProbePackages(ctx, interpreter, names)
		if err != nil {
			return receipt, err
		}
		receipt.PackageVersions = versions
		for _, pkg := range bundle.Packages {
			if !runtimeVersionMatches(pkg.Version, versions[pkg.Name]) {
				return receipt, fmt.Errorf("runtime package %s is %q, bundle requires %s", pkg.Name, versions[pkg.Name], pkg.Version)
			}
			receipt.Packages = append(receipt.Packages, pkg.Name+"=="+versions[pkg.Name])
		}
		for _, engine := range bundle.Engines {
			if !runtimeVersionMatches(engine.Version, versions[engine.Name]) {
				return receipt, fmt.Errorf("runtime engine %s is %q, bundle requires %s", engine.Name, versions[engine.Name], engine.Version)
			}
			receipt.Engines = append(receipt.Engines, engine.Name+"=="+versions[engine.Name])
		}
	} else {
		for _, pkg := range bundle.Packages {
			receipt.Packages = append(receipt.Packages, pkg.Name+"=="+pkg.Version)
		}
		for _, engine := range bundle.Engines {
			receipt.Engines = append(receipt.Engines, engine.Name+"=="+engine.Version)
		}
	}
	return receipt, nil
}

// ProbePackages consults installed distribution metadata, not imports: a
// runtime may legitimately keep a package unimported until its engine starts,
// but the version it declares must still be present.
func ProbePackages(ctx context.Context, interpreter string, names []string) (map[string]string, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	const script = "import importlib.metadata as m, json, sys; print(json.dumps({n: m.version(n) for n in sys.argv[1:]}))"
	args := append([]string{"-c", script}, names...)
	// #nosec G204 -- interpreter is the verified runtime path; names are bundle metadata.
	command := exec.CommandContext(probeCtx, interpreter, args...)
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("probe runtime packages: %w", err)
	}
	var versions map[string]string
	if err := json.Unmarshal(output, &versions); err != nil {
		return nil, fmt.Errorf("decode runtime package probe: %w", err)
	}
	return versions, nil
}

func runtimeDistributionNames(bundle RuntimeBundle) []string {
	seen := map[string]bool{}
	names := make([]string, 0, len(bundle.Packages)+len(bundle.Engines))
	for _, pkg := range bundle.Packages {
		if name := strings.TrimSpace(pkg.Name); name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	for _, engine := range bundle.Engines {
		if name := strings.TrimSpace(engine.Name); name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// RuntimeEnvironment returns the worker environment that makes a materialized
// runtime the default interpreter for child jobs.
func RuntimeEnvironment(runtimeRoot string) map[string]string {
	env := map[string]string{
		"VIRTUAL_ENV":              runtimeRoot,
		"MODEL_FORGE_RUNTIME_ROOT": runtimeRoot,
		"PYTHONNOUSERSITE":         "1",
	}
	if path := os.Getenv("PATH"); path != "" {
		env["PATH"] = filepath.Join(runtimeRoot, "bin") + string(os.PathListSeparator) + path
	} else {
		env["PATH"] = filepath.Join(runtimeRoot, "bin")
	}
	return env
}

// MergeEnvironment overlays overrides onto a copy of base. Empty override
// values are preserved because an engine may intentionally clear a variable.
func MergeEnvironment(base, overrides map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(overrides))
	for key, value := range base {
		out[key] = value
	}
	for key, value := range overrides {
		out[key] = value
	}
	return out
}

// ProbeRuntime asks the interpreter for its exact version. It is the bundle's
// last-mile proof that extraction produced a runnable environment.
func ProbeRuntime(ctx context.Context, interpreter string) (string, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// #nosec G204 -- interpreter is the verified runtime path, not request input.
	command := exec.CommandContext(probeCtx, interpreter, "-c", "import sys; print(sys.version.split()[0])")
	output, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("probe runtime %s: %w", interpreter, err)
	}
	version := strings.TrimSpace(string(output))
	if version == "" {
		return "", fmt.Errorf("probe runtime %s returned an empty version", interpreter)
	}
	return version, nil
}

// RuntimeLabel is the scheduler label a worker advertises for a bundle digest.
func RuntimeLabel(digest string) string { return RuntimeLabelPrefix + strings.TrimSpace(digest) }

func runtimeBundleDigest(bundle RuntimeBundle) (string, error) {
	// The digest covers the environment, not when or where it was cataloged.
	// Two hosts that build the same interpreter/packages/engines/archive/env get
	// the same digest, so a plan's worker_runtime_sha256 is portable across
	// them. Local paths, notes, and declaration order are not identity.
	bundle.SHA256 = ""
	bundle.CreatedAt = time.Time{}
	bundle.Notes = nil
	if bundle.Archive != nil {
		archive := *bundle.Archive
		archive.Path = ""
		bundle.Archive = &archive
	}
	sort.Slice(bundle.Packages, func(i, j int) bool {
		if bundle.Packages[i].Name != bundle.Packages[j].Name {
			return bundle.Packages[i].Name < bundle.Packages[j].Name
		}
		return bundle.Packages[i].Version < bundle.Packages[j].Version
	})
	sort.Slice(bundle.Engines, func(i, j int) bool {
		if bundle.Engines[i].Name != bundle.Engines[j].Name {
			return bundle.Engines[i].Name < bundle.Engines[j].Name
		}
		return bundle.Engines[i].Version < bundle.Engines[j].Version
	})
	body, err := json.Marshal(bundle)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

func runtimeVersionMatches(required, observed string) bool {
	required = strings.TrimSpace(required)
	observed = strings.TrimSpace(observed)
	if required == "" || observed == "" {
		return false
	}
	return observed == required ||
		strings.HasPrefix(observed, required+".") ||
		strings.HasPrefix(observed, required+"+") ||
		strings.HasPrefix(observed, required+"-")
}

func verifyRuntimeArchive(path string, pin *modelvariant.FilePin) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("runtime archive: %w", err)
	}
	if info.Size() != pin.Bytes {
		return fmt.Errorf("runtime archive is %d bytes, expected %d", info.Size(), pin.Bytes)
	}
	handle, err := os.Open(path) // #nosec G304 -- path is runtimeRoot plus a fixed name.
	if err != nil {
		return err
	}
	defer handle.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, handle); err != nil {
		return err
	}
	got := hex.EncodeToString(sum.Sum(nil))
	if got != pin.SHA256 {
		return fmt.Errorf("runtime archive sha256 %s does not match %s", got, pin.SHA256)
	}
	return nil
}

// extractRuntimeArchive unpacks a relocatable .tar.gz under root. Absolute
// symlinks and paths that escape root are rejected: a runtime archive must be
// self-contained, and a malicious one must not write outside its root.
func extractRuntimeArchive(archivePath, root string) error {
	handle, err := os.Open(archivePath) // #nosec G304 -- fixed worker-controlled name.
	if err != nil {
		return err
	}
	defer handle.Close()
	gz, err := gzip.NewReader(handle)
	if err != nil {
		return fmt.Errorf("runtime archive is not gzip: %w", err)
	}
	defer gz.Close()
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	reader := tar.NewReader(gz)
	var extracted int64
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read runtime archive: %w", err)
		}
		name := filepath.Clean(header.Name)
		if name == "." {
			continue
		}
		if filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
			return fmt.Errorf("runtime archive entry %q escapes the runtime root", header.Name)
		}
		dest := filepath.Join(rootAbs, name)
		if rel, err := filepath.Rel(rootAbs, dest); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("runtime archive entry %q escapes the runtime root", header.Name)
		}
		mode := os.FileMode(header.Mode) & 0o777
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dest, mode|0o700); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
				return err
			}
			file, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode|0o600)
			if err != nil {
				return err
			}
			written, copyErr := io.Copy(file, reader)
			closeErr := file.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			extracted += written
			if extracted > maxRuntimeExtractBytes {
				return fmt.Errorf("runtime archive exceeds the %d-byte extraction limit", maxRuntimeExtractBytes)
			}
		case tar.TypeSymlink:
			if filepath.IsAbs(header.Linkname) {
				return fmt.Errorf("runtime archive symlink %q has an absolute target", header.Name)
			}
			target := filepath.Join(filepath.Dir(dest), header.Linkname)
			if rel, err := filepath.Rel(rootAbs, target); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return fmt.Errorf("runtime archive symlink %q escapes the runtime root", header.Name)
			}
			if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
				return err
			}
			_ = os.Remove(dest)
			if err := os.Symlink(header.Linkname, dest); err != nil {
				return err
			}
		case tar.TypeLink:
			linkName := filepath.Clean(header.Linkname)
			if filepath.IsAbs(linkName) || linkName == ".." || strings.HasPrefix(linkName, ".."+string(filepath.Separator)) {
				return fmt.Errorf("runtime archive hardlink %q escapes the runtime root", header.Name)
			}
			target := filepath.Join(rootAbs, linkName)
			if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
				return err
			}
			_ = os.Remove(dest)
			if err := os.Link(target, dest); err != nil {
				return err
			}
		}
	}
}

func escapesArchive(path string) bool {
	clean := filepath.Clean(path)
	return clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator))
}

// RuntimeEngineNames returns the sorted engine names for compact receipts.
func RuntimeEngineNames(engines []RuntimeEngine) []string {
	names := make([]string, 0, len(engines))
	for _, engine := range engines {
		names = append(names, engine.Name)
	}
	sort.Strings(names)
	return names
}

// RuntimeCatalogDir is the managed catalog of runtime bundles. publish writes
// here so an operator can see every runtime the coordinator can hand out.
func RuntimeCatalogDir(root string) string { return filepath.Join(root, "runtimes") }

// SaveRuntimeBundle writes a validated bundle into the managed catalog by
// digest. The file name is the digest, so a bundle cannot be replaced by a
// different environment under the same name.
func SaveRuntimeBundle(root string, bundle RuntimeBundle) (string, error) {
	if err := ValidateRuntimeBundle(bundle); err != nil {
		return "", err
	}
	if strings.TrimSpace(bundle.SHA256) == "" {
		return "", errors.New("runtime bundle sha256 is required")
	}
	digest, err := runtimeBundleDigest(bundle)
	if err != nil {
		return "", err
	}
	if digest != bundle.SHA256 {
		return "", fmt.Errorf("runtime bundle digest %s does not match declared %s", digest, bundle.SHA256)
	}
	dir := RuntimeCatalogDir(root)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	body, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return "", err
	}
	body = append(body, '\n')
	path := filepath.Join(dir, bundle.SHA256+".json")
	temp, err := os.CreateTemp(dir, ".runtime-*.tmp")
	if err != nil {
		return "", err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if _, err := temp.Write(body); err != nil {
		_ = temp.Close()
		return "", err
	}
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return "", err
	}
	if err := temp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tempPath, path); err != nil {
		return "", err
	}
	return path, nil
}

// ListRuntimeBundles returns the managed catalog, newest first. A malformed
// entry is skipped rather than failing the whole operator report; callers that
// need strictness can validate the individual file.
func ListRuntimeBundles(root string) ([]RuntimeBundle, error) {
	dir := RuntimeCatalogDir(root)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	bundles := make([]RuntimeBundle, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, entry.Name())) // #nosec G304 -- managed catalog entry.
		if err != nil {
			continue
		}
		var bundle RuntimeBundle
		if json.Unmarshal(body, &bundle) != nil || ValidateRuntimeBundle(bundle) != nil {
			continue
		}
		bundles = append(bundles, bundle)
	}
	sort.Slice(bundles, func(i, j int) bool {
		if bundles[i].CreatedAt.Equal(bundles[j].CreatedAt) {
			return bundles[i].SHA256 < bundles[j].SHA256
		}
		return bundles[i].CreatedAt.After(bundles[j].CreatedAt)
	})
	return bundles, nil
}
