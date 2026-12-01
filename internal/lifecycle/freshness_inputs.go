package lifecycle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/fsx"
	"github.com/vrooli/vrooli/internal/packagegov"
)

func binariesFreshnessInputsContext(ctx context.Context, binaryDir, repoRoot string, deps hostProbeDeps) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if inputs, ok := goListFreshnessInputsContext(ctx, binaryDir, repoRoot, deps); ok {
		return inputs, nil
	}
	return binariesFreshnessFallbackInputsContext(ctx, binaryDir, repoRoot)
}

func binariesFreshnessFallbackInputsContext(ctx context.Context, binaryDir, repoRoot string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	inputs := []string{relUnder(repoRoot, binaryDir)}
	replacePaths, err := localReplaceDirs(filepath.Join(binaryDir, "go.mod"))
	if err != nil {
		return nil, err
	}
	for _, replacePath := range replacePaths {
		resolved := filepath.Clean(filepath.Join(binaryDir, replacePath))
		if filepath.Clean(repoRoot) == resolved {
			continue // repo-root replace: excluded here; the go list adapter handles it precisely
		}
		inputs = append(inputs, relUnder(repoRoot, resolved))
	}
	return inputs, nil
}

// goListPackage is the subset of `go list -json` output the freshness adapter
// consumes: compiled sources, embedded assets, and the local module contract.
type goListPackage struct {
	Dir                                                                                                                                string `json:"Dir"`
	GoFiles, CgoFiles, CFiles, CXXFiles, MFiles, HFiles, FFiles, SFiles, SwigFiles, SwigCXXFiles, SysoFiles, EmbedFiles, EmbedPatterns []string
	Standard                                                                                                                           bool `json:"Standard"`
	Module                                                                                                                             *struct {
		Dir   string `json:"Dir"`
		GoMod string `json:"GoMod"`
	} `json:"Module"`
}

// goListFreshnessInputs derives the precise input set from the binary's import
// closure via the goListJSON seam. It returns (inputs, true) only when the seam
// is wired, the toolchain is present, the command succeeds, and at least one
// repo-local package is found; otherwise (nil, false) so the caller falls back to
// the static walk. Inputs are repo-relative: each imported repo-local package
// compiled source and embedded asset (excluding unrelated documentation), plus the
// go.mod/go.sum of every repo-local module in the closure (so a dependency bump
// marks the binary stale). Standard-library and module-cache packages live outside
// the repo root and are dropped by the under-repo filter.
func goListFreshnessInputs(binaryDir, repoRoot string, deps hostProbeDeps) ([]string, bool) {
	return goListFreshnessInputsContext(context.Background(), binaryDir, repoRoot, deps)
}

func goListFreshnessInputsContext(ctx context.Context, binaryDir, repoRoot string, deps hostProbeDeps) ([]string, bool) {
	if err := ctx.Err(); err != nil {
		return nil, false
	}
	if deps.goListJSON == nil || strings.TrimSpace(repoRoot) == "" {
		return nil, false
	}
	if _, err := deps.lookPath("go"); err != nil {
		return nil, false
	}
	toolchain := hostGoToolchain(deps)
	cachePath := closureCachePath(binaryDir)
	readFile := deps.readFile
	if readFile == nil {
		readFile = os.ReadFile
	}
	if cached, ok := readClosureCache(cachePath, toolchain, readFile); ok {
		if cached.Key == resolvedClosureCacheKey(binaryDir, repoRoot, toolchain, cached, deps) {
			return cached.Files, true
		}
	}
	// A durable miss can be caused by a dependency package, outside binaryDir.
	// Do not reuse a raw go-list entry keyed only by the main module.
	raw, err := runGoListJSONContext(ctx, binaryDir, deps)
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil, false
	}
	if err := ctx.Err(); err != nil {
		return nil, false
	}

	cleanRepo := filepath.Clean(repoRoot)
	seen := map[string]struct{}{}
	var inputs []string
	var watchDirs, embedWatches []string
	add := func(abs string) {
		if strings.TrimSpace(abs) == "" {
			return
		}
		clean := repoCanonicalPath(cleanRepo, filepath.Clean(abs))
		// --path and serving copies may place the component outside the
		// repository. Its own sources still belong to the build closure;
		// continue excluding unrelated module-cache packages outside both.
		if !pathUnderRoot(cleanRepo, clean) && !pathUnderRoot(filepath.Clean(binaryDir), clean) {
			return
		}
		rel := relUnder(cleanRepo, clean)
		if _, ok := seen[rel]; ok {
			return
		}
		seen[rel] = struct{}{}
		inputs = append(inputs, rel)
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	for dec.More() {
		var pkg goListPackage
		if err := dec.Decode(&pkg); err != nil {
			return nil, false // malformed stream: distrust the whole result, fall back
		}
		if pkg.Standard {
			continue
		}

		// Keep package directories as graph-cache watches, not build inputs. A new
		// source file must refresh the closure; an unrelated README must not rebuild.
		cleanDir := repoCanonicalPath(cleanRepo, filepath.Clean(pkg.Dir))
		if pathUnderRoot(cleanRepo, cleanDir) || pathUnderRoot(filepath.Clean(binaryDir), cleanDir) {
			watchDirs = append(watchDirs, relUnder(cleanRepo, cleanDir))
			compiled := slices.Concat(pkg.GoFiles, pkg.CgoFiles, pkg.CFiles, pkg.CXXFiles, pkg.MFiles, pkg.HFiles, pkg.FFiles, pkg.SFiles, pkg.SwigFiles, pkg.SwigCXXFiles, pkg.SysoFiles, pkg.EmbedFiles)
			if len(compiled) == 0 {
				// Incomplete owner data is conservative, never an empty build closure.
				add(pkg.Dir)
			} else {
				for _, name := range compiled {
					add(filepath.Join(pkg.Dir, name))
				}
			}
			for _, pattern := range pkg.EmbedPatterns {
				pattern = strings.TrimPrefix(pattern, "all:")
				embedWatches = append(embedWatches, filepath.Join(cleanDir, filepath.FromSlash(pattern)))
			}
		}
		if pkg.Module != nil && strings.TrimSpace(pkg.Module.GoMod) != "" {
			add(pkg.Module.GoMod)
			add(filepath.Join(filepath.Dir(pkg.Module.GoMod), "go.sum"))
		}
	}

	if len(inputs) == 0 {
		return nil, false
	}
	slices.Sort(inputs)
	// Cache writes are best-effort. A read-only or interrupted build directory
	// must still fall back to the in-process result without making freshness
	// itself fail.
	cached := closureCache{Version: closureCacheVersion, Inputs: slices.Concat(inputs, watchDirs), Files: inputs, EmbedWatches: embedWatches, Toolchain: toolchain}
	cached.Key = resolvedClosureCacheKey(binaryDir, repoRoot, toolchain, cached, deps)
	_ = writeClosureCache(cachePath, cached)
	return inputs, true
}

func runGoListJSONContext(ctx context.Context, dir string, deps hostProbeDeps) ([]byte, error) {
	if deps.goListJSONContext != nil {
		return deps.goListJSONContext(ctx, dir)
	}
	if deps.goListJSON != nil {
		return deps.goListJSON(dir)
	}
	return nil, errors.New("go list adapter is unavailable")
}

// pathUnderRoot reports whether target is root itself or lives beneath it.
func pathUnderRoot(root, target string) bool {
	contained, err := fsx.Within(root, target)
	return err == nil && contained
}

// sharedPackageFreshnessKeyInputs adds the digest of each governed package's
// declared lifecycle outputs to the consuming UI's freshness contract. A
// file: dependency is copied by pnpm, so the package source directory alone is
// not a sufficient identity for the installed consumer.
func sharedPackageFreshnessKeyInputs(repoRoot, uiDir string, deps *hostProbeDeps) map[string]string {
	inputs := make(map[string]string)
	dependencies, err := sharedPackageDependencies(repoRoot, filepath.Join(uiDir, "package.json"))
	if err != nil {
		return inputs
	}
	for _, dependency := range dependencies {
		if len(dependency.Package.Manifest.Package.GeneratedOutputs) > 0 && deps != nil {
			if digest, ok := generatedPackageConsumerDigest(repoRoot, uiDir, dependency, *deps); ok {
				inputs["shared_package:"+dependency.Name+":consumed"] = digest
				continue
			}
		}
		commands := append(append([]packagegov.CommandSpec{}, dependency.Generation...), dependency.Build...)
		for index, command := range commands {
			digest, err := sharedPackageConsumedDigest(dependency.Root, command.Name, command.Outputs, deps)
			if err != nil {
				digest = "error"
			}
			name := command.Name
			if strings.TrimSpace(name) == "" {
				name = fmt.Sprintf("lifecycle-%d", index)
			}
			inputs["shared_package:"+dependency.Name+":"+name] = digest
		}
	}
	return inputs
}

func uiFileDependencyFreshnessInputsContext(ctx context.Context, repoRoot, sourceDir, dependencyName, dependencyRoot string, deps hostProbeDeps) ([]string, error) {
	pkg, _, governed, err := loadGovernedPackage(repoRoot, dependencyRoot)
	if err != nil {
		return nil, err
	}
	if governed && len(pkg.Manifest.Package.GeneratedOutputs) > 0 {
		if inputs, ok := generatedPackageFreshnessInputsContext(ctx, repoRoot, sourceDir, dependencyName, dependencyRoot, deps); ok {
			return inputs, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []string{relUnder(repoRoot, dependencyRoot)}, nil
}

var tsImportSourceRE = regexp.MustCompile(`\bfrom\s+["']([^"']+)["']|import\s*\(\s*["']([^"']+)["']\s*\)`)

//nolint:gocyclo // freshness inputs merge generated files, dependency paths, and probe availability states.
func generatedPackageFreshnessInputsContext(ctx context.Context, repoRoot, sourceDir, dependencyName, dependencyRoot string, deps hostProbeDeps) ([]string, bool) {
	seen := map[string]struct{}{}
	queue := []string{}
	add := func(path string) {
		path = filepath.Clean(path)
		if _, ok := seen[path]; ok {
			return
		}
		seen[path] = struct{}{}
		queue = append(queue, path)
	}

	ok := true
	if err := deps.walkDir(sourceDir, func(path string, d fs.DirEntry, err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == freshnessNodeModules || name == freshnessDist || name == ".vite" {
				return filepath.SkipDir
			}
			return nil
		}
		if !isTypeScriptSource(path) {
			return nil
		}
		data, readErr := deps.readFile(path)
		if readErr != nil {
			return readErr
		}
		for _, source := range importSources(string(data)) {
			if !strings.HasPrefix(source, dependencyName+"/") {
				continue
			}
			resolved, resolvedOK := resolveGeneratedPackageImport(dependencyRoot, dependencyName, path, source, deps)
			if !resolvedOK {
				ok = false
				return errStopWalk
			}
			add(resolved)
		}
		return nil
	}); err != nil && !errors.Is(err, errStopWalk) {
		return nil, false
	}
	if !ok || len(queue) == 0 {
		return nil, false
	}

	for idx := 0; idx < len(queue); idx++ {
		if err := ctx.Err(); err != nil {
			return nil, false
		}
		current := queue[idx]
		data, err := deps.readFile(current)
		if err != nil {
			return nil, false
		}
		for _, source := range importSources(string(data)) {
			if !strings.HasPrefix(source, ".") && !strings.HasPrefix(source, dependencyName+"/") {
				continue
			}
			resolved, resolvedOK := resolveGeneratedPackageImport(dependencyRoot, dependencyName, current, source, deps)
			if !resolvedOK {
				return nil, false
			}
			add(resolved)
		}
	}

	inputs := make([]string, 0, len(seen))
	for path := range seen {
		inputs = append(inputs, relUnder(repoRoot, path))
	}
	slices.Sort(inputs)
	return inputs, true
}

func importSources(source string) []string {
	matches := tsImportSourceRE.FindAllStringSubmatch(source, -1)
	out := make([]string, 0, len(matches))
	for _, match := range matches {
		for _, candidate := range match[1:] {
			if candidate != "" {
				out = append(out, candidate)
				break
			}
		}
	}
	return out
}

func resolveGeneratedPackageImport(dependencyRoot, dependencyName, importerPath, source string, deps hostProbeDeps) (string, bool) {
	switch {
	case strings.HasPrefix(source, dependencyName+"/"):
		rel := strings.TrimPrefix(source, dependencyName+"/")
		if resolved, ok := resolveGeneratedPackageExport(dependencyRoot, "./"+rel, deps); ok {
			return resolved, true
		}
		return resolveGeneratedTypeScriptModule(filepath.Join(dependencyRoot, filepath.FromSlash(rel)), deps)
	case strings.HasPrefix(source, "."):
		return resolveGeneratedTypeScriptModule(filepath.Join(filepath.Dir(importerPath), filepath.FromSlash(source)), deps)
	default:
		return "", false
	}
}

// resolveGeneratedPackageExport follows a package's public exports map instead
// of assuming that a generated package exposes files at its repository root.
// Shared TypeScript packages commonly publish dist/exports while consumers
// import stable versioned subpaths such as "@vrooli/.../Button/2". Returning
// false keeps the legacy filesystem fallback for packages without exports.
func resolveGeneratedPackageExport(dependencyRoot, subpath string, deps hostProbeDeps) (string, bool) {
	readFile := deps.readFile
	if readFile == nil {
		readFile = os.ReadFile
	}
	data, err := readFile(filepath.Join(dependencyRoot, "package.json"))
	if err != nil {
		return "", false
	}
	var manifest struct {
		Exports map[string]json.RawMessage `json:"exports"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return "", false
	}
	raw, ok := manifest.Exports[subpath]
	if !ok {
		return "", false
	}
	target, ok := generatedPackageExportTarget(raw)
	if !ok || !strings.HasPrefix(target, "./") {
		return "", false
	}
	targetPath := filepath.Clean(filepath.Join(dependencyRoot, filepath.FromSlash(strings.TrimPrefix(target, "./"))))
	if !pathUnderRoot(dependencyRoot, targetPath) {
		return "", false
	}
	return resolveGeneratedTypeScriptModule(targetPath, deps)
}

func generatedPackageExportTarget(raw json.RawMessage) (string, bool) {
	var target string
	if json.Unmarshal(raw, &target) == nil {
		return target, strings.TrimSpace(target) != ""
	}
	var conditions map[string]json.RawMessage
	if json.Unmarshal(raw, &conditions) != nil {
		return "", false
	}
	for _, condition := range []string{"import", "default", "types", "node", "require"} {
		if nested, ok := conditions[condition]; ok {
			if target, ok := generatedPackageExportTarget(nested); ok {
				return target, true
			}
		}
	}
	return "", false
}

func resolveGeneratedTypeScriptModule(base string, deps hostProbeDeps) (string, bool) {
	for _, candidate := range []string{base, base + ".ts", base + ".js", filepath.Join(base, "index.ts"), filepath.Join(base, "index.js")} {
		info, err := deps.stat(candidate)
		if err == nil && !info.IsDir() {
			return filepath.Clean(candidate), true
		}
	}
	return "", false
}

func isTypeScriptSource(path string) bool {
	switch filepath.Ext(path) {
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs":
		return true
	default:
		return false
	}
}

// artifactVerdict is the structured freshness result for one artifact: whether
// it is stale, the machine cause, the offending input (when known), and a
// preformatted human reason for logs/back-compat callers.
type artifactVerdict struct {
	Target      string
	Stale       bool
	Cause       string // e.g. "content changed", "source newer", "missing artifact"
	File        string // offending input rel-path, when known
	HumanReason string // the human-facing reason string (cause + file)
}

// evaluateArtifactFreshness returns the structured freshness verdict for an
// artifact. A missing/non-runnable artifact is always stale. When a recorded
// manifest is present it is authoritative (stat-cache compare). When absent,
// the artifact is stale once so a successful build can write the manifest.
func (r *Runner) evaluateArtifactFreshness(art artifactFreshness, deps hostProbeDeps) (artifactVerdict, error) {
	return r.evaluateArtifactFreshnessContext(context.Background(), art, deps)
}

func (r *Runner) evaluateArtifactFreshnessContext(ctx context.Context, art artifactFreshness, deps hostProbeDeps) (artifactVerdict, error) {
	if err := ctx.Err(); err != nil {
		return artifactVerdict{}, err
	}
	info, err := deps.stat(art.ArtifactPath)
	if err != nil || !isRunnableArtifact(art.CheckType, art.ArtifactPath, info, deps.artifactRecognizer()) {
		return artifactVerdict{Target: art.Target, Stale: true, Cause: "missing artifact", File: art.Target, HumanReason: "Missing artifact: " + art.Target}, nil
	}

	manifest, ok, err := cliutil.ReadFreshnessManifest(art.ManifestPath)
	if err != nil {
		// A corrupt manifest must not wedge startup: fall back to bootstrap.
		r.logDebug("Freshness manifest unreadable; bootstrapping", "artifact", art.ArtifactPath, "error", err.Error())
		ok = false
	}
	if ok {
		// A manifest for a different artifact kind cannot establish that this
		// artifact was built under its current freshness contract.
		if manifest.CheckType != art.CheckType {
			return artifactVerdict{Target: art.Target, Stale: true, Cause: "manifest check type mismatch", File: art.ManifestPath, HumanReason: fmt.Sprintf("%s stale (manifest check type mismatch)", art.Target)}, nil
		}
		if err := ctx.Err(); err != nil {
			return artifactVerdict{}, err
		}
		verdict, err := cliutil.EvaluateFreshness(art.Spec, manifest, art.KeyInputs)
		if err != nil {
			return artifactVerdict{}, err
		}
		if verdict.Stale {
			return artifactVerdict{Target: art.Target, Stale: true, Cause: verdict.Reason, File: verdict.File, HumanReason: freshnessReason(art.Target, verdict)}, nil
		}
		return artifactVerdict{Target: art.Target}, nil
	}

	return artifactVerdict{Target: art.Target, Stale: true, Cause: "no manifest", File: art.ManifestPath, HumanReason: fmt.Sprintf("%s stale (no manifest)", art.Target)}, nil
}
