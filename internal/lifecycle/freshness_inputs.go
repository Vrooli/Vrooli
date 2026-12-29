package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/fsx"
	"github.com/vrooli/vrooli/internal/packagegov"
)

func binariesFreshnessInputsContext(ctx context.Context, binaryDir, repoRoot string, deps hostProbeDeps) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	invocation, err := legacyGoBuildInvocation(repoRoot, binaryDir, binaryDir)
	if err != nil {
		return nil, err
	}
	projection, err := goListFreshnessProjectionForInvocationContext(ctx, invocation, repoRoot, deps)
	if err != nil {
		return nil, fmt.Errorf("legacy Go closure unavailable: %w", err)
	}
	return projection.RepositoryFiles, nil
}

func legacyGoBuildInvocation(repoRoot, binaryDir, target string) (goBuildInvocation, error) {
	argv, err := goModuleBuildArgvForRoot(repoRoot)
	if err != nil {
		return goBuildInvocation{}, fmt.Errorf("load legacy Go build flags: %w", err)
	}
	return goBuildInvocation{
		Dir:       binaryDir,
		Package:   ".",
		Target:    target,
		BuildArgv: argv,
		Env:       lifecycleStepEnv(phasesSetup, map[string]string{"GOWORK": "off"}),
	}, nil
}

// goListFreshnessInputs is the compatibility wrapper for older callers. New
// component builders pass a goBuildInvocation so package, flags, environment,
// and target identity all match the build that produced the artifact.
func goListFreshnessInputs(binaryDir, repoRoot string, deps hostProbeDeps) ([]string, bool) {
	return goListFreshnessInputsContext(context.Background(), binaryDir, repoRoot, deps)
}

func goListFreshnessInputsContext(ctx context.Context, binaryDir, repoRoot string, deps hostProbeDeps) ([]string, bool) {
	invocation := goBuildInvocation{
		Dir:       binaryDir,
		Package:   ".",
		BuildArgv: goModuleBuildArgv(),
		Env:       lifecycleStepEnv(phasesSetup, map[string]string{"GOWORK": "off"}),
	}
	projection, err := goListFreshnessProjectionForInvocationContext(ctx, invocation, repoRoot, deps)
	return projection.AllFiles, err == nil
}

func goListFreshnessInputsForInvocationContext(ctx context.Context, invocation goBuildInvocation, repoRoot string, deps hostProbeDeps) ([]string, error) {
	projection, err := goListFreshnessProjectionForInvocationContext(ctx, invocation, repoRoot, deps)
	if err != nil {
		return nil, err
	}
	return projection.AllFiles, nil
}

// goCompilerFreshnessProjection separates repository source inputs from
// external compiler inputs. External module sources remain bound by the Go
// compiler closure fingerprint and are cache watches; they are not reported as
// paths escaping the repository.
type goCompilerFreshnessProjection struct {
	InvocationFingerprint string
	AllFiles              []string
	RepositoryFiles       []string
	ExternalInputs        []goExternalCompilerInput
	ClosureFingerprint    string
	AuthorityFingerprint  string
	CompilerFiles         []buildinfo.GoCompilerInputFile
	Packages              []buildinfo.GoCompilerInputPackage
	Authorities           []buildinfo.GoCompilerInputAuthority
	NativeIncludeRoots    []string
	NativeLinkRoots       []string
	Overlays              []buildinfo.GoOverlayEntry
	OverlayDescriptors    []string
}

// goCompilerClosureError gives freshness callers an actionable failure class
// while retaining the underlying resolver error for diagnosis.
type goCompilerClosureError struct {
	Target  string
	Package string
	Cause   error
}

func (e *goCompilerClosureError) Error() string {
	return fmt.Sprintf("resolve Go compiler closure for target %q package %q: %v", e.Target, e.Package, e.Cause)
}

func (e *goCompilerClosureError) Unwrap() error { return e.Cause }

func goListFreshnessProjectionForInvocationContext(ctx context.Context, invocation goBuildInvocation, repoRoot string, deps hostProbeDeps) (goCompilerFreshnessProjection, error) {
	return resolveGoProjection(ctx, invocation, repoRoot, deps, nil)
}

func resolveGoProjection(ctx context.Context, invocation goBuildInvocation, repoRoot string, deps hostProbeDeps, watches *closureFingerprinter) (goCompilerFreshnessProjection, error) {
	if err := ctx.Err(); err != nil {
		return goCompilerFreshnessProjection{}, err
	}
	if strings.TrimSpace(repoRoot) == "" {
		return goCompilerFreshnessProjection{}, errors.New("Go import closure requires a context root")
	}
	lookPath := deps.lookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	goBin, err := goDriverForInvocation(invocation, lookPath)
	if err != nil {
		return goCompilerFreshnessProjection{}, fmt.Errorf("Go toolchain unavailable for import closure: %w", err)
	}
	invocation = invocation.normalized()
	toolDeps := deps
	toolDeps.lookPath = lookPath
	toolchain := hostGoToolchain(toolDeps)
	cachePath := invocation.closureCachePath()
	readFile := deps.read
	invocationIdentity := goBuildInvocationFingerprint(invocation, deps)
	cacheIdentity := invocation.closureCacheIdentity(goBin, invocationIdentity)
	if !deps.disableClosureCache {
		if cached, ok := readClosureCache(cachePath, toolchain, readFile); ok && cached.Invocation == cacheIdentity && closureCacheInputsRepresentable(cached.Inputs) {
			if cached.Key == resolvedClosureCacheKey(invocation.Dir, repoRoot, toolchain, cached, deps, watches) {
				return goCompilerFreshnessProjection{InvocationFingerprint: invocationIdentity, AllFiles: cached.Files, RepositoryFiles: cached.RepositoryFiles, ExternalInputs: cached.ExternalInputs, ClosureFingerprint: cached.Closure, AuthorityFingerprint: cached.Authority}, nil
			}
		}
	}
	flags, err := invocation.goCompilerBuildFlags()
	if err != nil {
		return goCompilerFreshnessProjection{}, err
	}
	options := buildinfo.GoCompilerInputOptions{Context: ctx, Root: invocation.Dir, GoCommand: goBin, Environment: invocation.Env, ExactEnvironment: true, Target: invocation.Package, BuildFlags: flags, ReadFile: readFile}
	if deps.goListInvocation != nil || deps.goListJSONContext != nil || deps.goListJSON != nil {
		raw, err := runGoListInvocationContext(ctx, invocation, deps)
		if err != nil {
			return goCompilerFreshnessProjection{}, &goCompilerClosureError{Target: invocation.Target, Package: invocation.Package, Cause: err}
		}
		options.PackageListJSON = raw
	}
	resolver := deps.resolveCompilerInputClosure
	if resolver == nil {
		resolver = buildinfo.ResolveGoCompilerInputClosure
	}
	closure, err := resolver(options)
	if err != nil {
		return goCompilerFreshnessProjection{}, &goCompilerClosureError{Target: invocation.Target, Package: invocation.Package, Cause: err}
	}
	if err := ctx.Err(); err != nil {
		return goCompilerFreshnessProjection{}, err
	}
	cleanRepo := filepath.Clean(repoRoot)
	relativeWatchPath := func(path string) string { return relUnderWith(cleanRepo, path, deps.relativePath) }
	repoSeen, allSeen, watchSeen := map[string]struct{}{}, map[string]struct{}{}, map[string]struct{}{}
	var repositoryFiles, allFiles, watchInputs, embedWatches []string
	var externalInputs []goExternalCompilerInput
	addWatch := func(abs string) {
		if strings.TrimSpace(abs) == "" {
			return
		}
		for _, alias := range []string{filepath.Clean(abs), canonicalGoSourcePath(cleanRepo, abs)} {
			rel := relativeWatchPath(alias)
			if _, ok := watchSeen[rel]; ok {
				continue
			}
			watchSeen[rel] = struct{}{}
			watchInputs = append(watchInputs, rel)
		}
	}
	addFile := func(abs, logical, digest string, standard bool) {
		if strings.TrimSpace(abs) == "" {
			return
		}
		addWatch(abs)
		if standard {
			return
		}
		canonical := canonicalGoSourcePath(cleanRepo, abs)
		rel := relativeWatchPath(canonical)
		if _, ok := allSeen[rel]; !ok {
			allSeen[rel] = struct{}{}
			allFiles = append(allFiles, rel)
		}
		if pathUnderRoot(cleanRepo, canonical) {
			if _, ok := repoSeen[rel]; !ok {
				repoSeen[rel] = struct{}{}
				repositoryFiles = append(repositoryFiles, rel)
			}
			return
		}
		externalInputs = append(externalInputs, goExternalCompilerInput{LogicalName: logical, Path: filepath.Clean(abs), Digest: digest})
	}
	standardPackages := make(map[string]bool)
	for _, pkg := range closure.Packages {
		if pkg.Standard {
			standardPackages[pkg.ImportPath] = true
		}
		addWatch(pkg.Directory)
		addWatch(pkg.ResolvedDirectory)
		for _, pattern := range pkg.EmbedPatterns {
			pattern = strings.TrimPrefix(pattern, "all:")
			embedWatches = append(embedWatches, filepath.Join(pkg.ResolvedDirectory, filepath.FromSlash(pattern)))
		}
	}
	for _, file := range closure.ResolvedFiles {
		// Toolchain files participate in the shared closure fingerprint and are
		// watched through typed go-toolchain authorities below. They are not
		// scenario source inputs and must never be projected as repo-relative
		// files.
		if strings.HasPrefix(file.LogicalName, "go-toolchain/") {
			continue
		}
		standard := false
		for packagePath := range standardPackages {
			if strings.HasPrefix(file.LogicalName, packagePath+"/") {
				standard = true
				break
			}
		}
		addFile(file.SourcePath, file.LogicalName, file.Digest, standard)
		if file.ResolvedPath != file.SourcePath {
			addWatch(file.ResolvedPath)
		}
	}
	for _, authority := range closure.Authorities {
		// Persistent compiler settings are watched like the compiler itself.
		// They are never repository source, and "off" is not a path.
		if authority.Module == "go-environment" && authority.Digest == "disabled" {
			continue
		}
		if authority.Digest == "absent" || authority.Module == "go-environment" || authority.Module == "go-toolchain" {
			addWatch(authority.Path)
			addWatch(authority.ResolvedPath)
			continue
		}
		addFile(authority.Path, authority.Module+"/"+authority.Kind, authority.Digest, false)
		if authority.ResolvedPath != authority.Path {
			addWatch(authority.ResolvedPath)
		}
	}
	for _, descriptor := range closure.OverlayDescriptors {
		addWatch(descriptor)
	}
	if len(repositoryFiles) == 0 && len(externalInputs) == 0 {
		return goCompilerFreshnessProjection{}, errors.New("go list resolved no non-standard compiler inputs")
	}
	slices.Sort(allFiles)
	slices.Sort(repositoryFiles)
	slices.Sort(watchInputs)
	slices.Sort(embedWatches)
	slices.SortFunc(externalInputs, func(a, b goExternalCompilerInput) int { return strings.Compare(a.LogicalName, b.LogicalName) })
	// Cache writes are best-effort. A read-only or interrupted build directory
	// must still fall back to the in-process result without making freshness
	// itself fail.
	cached := closureCache{Version: closureCacheVersion, Inputs: watchInputs, Files: allFiles, RepositoryFiles: repositoryFiles, ExternalInputs: externalInputs, EmbedWatches: embedWatches, Toolchain: toolchain, Invocation: cacheIdentity, Closure: closure.Fingerprint, Authority: closure.AuthorityFingerprint}
	if !deps.disableClosureCache && closureCacheInputsRepresentable(cached.Inputs) {
		cached.Key = resolvedClosureCacheKey(invocation.Dir, repoRoot, toolchain, cached, deps, nil)
		_ = writeClosureCache(cachePath, cached)
	}
	return goCompilerFreshnessProjection{InvocationFingerprint: invocationIdentity, AllFiles: allFiles, RepositoryFiles: repositoryFiles, ExternalInputs: externalInputs, ClosureFingerprint: closure.Fingerprint, AuthorityFingerprint: closure.AuthorityFingerprint, CompilerFiles: closure.ResolvedFiles, Packages: closure.Packages, Authorities: closure.Authorities, NativeIncludeRoots: closure.NativeIncludeRoots, NativeLinkRoots: closure.NativeLinkRoots, Overlays: closure.Overlays, OverlayDescriptors: closure.OverlayDescriptors}, nil
}

func moduleSumPath(goMod string) string {
	if strings.TrimSpace(goMod) == "" {
		return ""
	}
	base := filepath.Base(goMod)
	if strings.HasSuffix(base, ".mod") && base != "go.mod" {
		return strings.TrimSuffix(goMod, ".mod") + ".sum"
	}
	return filepath.Join(filepath.Dir(goMod), "go.sum")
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

func runGoListInvocationContext(ctx context.Context, invocation goBuildInvocation, deps hostProbeDeps) ([]byte, error) {
	if deps.goListInvocation != nil {
		return deps.goListInvocation(ctx, invocation)
	}
	return runGoListJSONContext(ctx, invocation.Dir, deps)
}

// pathUnderRoot reports whether target is root itself or lives beneath it.
func pathUnderRoot(root, target string) bool {
	contained, err := fsx.Within(root, target)
	return err == nil && contained
}

func canonicalGoSourcePath(repoRoot, path string) string {
	path = filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return filepath.Clean(resolved)
	}
	return repoCanonicalPath(repoRoot, path)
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
		data, readErr := deps.read(path)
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
		data, err := deps.read(current)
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
	data, err := deps.read(filepath.Join(dependencyRoot, "package.json"))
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
	needsWatchUpgrade bool
	Target            string
	Stale             bool
	Cause             string // e.g. "content changed", "source newer", "missing artifact"
	File              string // offending input rel-path, when known
	HumanReason       string // the human-facing reason string (cause + file)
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
		return artifactVerdict{Target: art.Target, needsWatchUpgrade: !manifest.WatchRecorded && len(manifest.Files) > 0}, nil
	}

	return artifactVerdict{Target: art.Target, Stale: true, Cause: "no manifest", File: art.ManifestPath, HumanReason: fmt.Sprintf("%s stale (no manifest)", art.Target)}, nil
}
