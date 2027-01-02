package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/packagegov"
	"github.com/vrooli/vrooli/internal/repocontractmeta"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/tuning"
)

// ProtoArtifactStampPath is the repo-relative identity stamp of the Proto
// artifact installed as the compatibility view under packages/proto/gen.
const ProtoArtifactStampPath = "packages/proto/gen/.vrooli-proto-artifact.json"

// resolveSharedGoCompilerClosure is the single compiler-closure seam for
// shared-source discovery. Production calls use the buildinfo resolver; tests
// can prove exact invocation and cancellation behavior without parsing go list.
var resolveSharedGoCompilerClosure = buildinfo.ResolveGoCompilerInputClosure

// SharedSourceRoot is one repo-relative path (directory or file) a scenario
// build reads outside the scenario directory, with the reference requiring it.
type SharedSourceRoot struct {
	Path        string
	Reason      string
	KeepOutputs []string
}

// SharedSourceRoots lists the repository sources a scenario's declared
// component builds reach outside the scenario directory. It is the single
// resolver the baseline freeze copies into an engagement:
//
//   - go_module components: the shared compiler-resolved closure of every
//     typed target invocation, including its selected entry, flags and env.
//     A package of a separately versioned module freezes the module's first
//     two directory levels below its root (packages/proto/gen/go), and a
//     package of the repository module its top two levels (internal/tuning).
//     Every module's go.mod and go.sum in the closure is frozen, the
//     repository's included: a scenario that replaces the whole repository
//     module (../../..) compiles against its go.mod.
//   - builders that follow workspace file dependencies (pnpm_vite,
//     node_bundle): each `file:` dependency, transitively, plus the governed
//     `requires` closure. A governed dependency must already hold the outputs
//     its lifecycle builds (dist/), because a frozen root is never rebuilt.
//   - bundler and compiler configuration (vite.config.*, vitest*.config.*,
//     tsconfig*.json) of those builders: literal relative paths that leave
//     the scenario (aliases, tsconfig paths and extends).
//
// When Proto's generated outputs are frozen, the artifact identity stamp is
// frozen with them. Roots nested in another root are dropped. An unresolvable
// reference is an error: a freeze that silently misses a root would let the
// serving build read the moving working tree.
func SharedSourceRoots(ctx context.Context, repoRoot string, item scenario.Scenario) ([]SharedSourceRoot, error) {
	return SharedSourceRootsWithBuildEnvironment(ctx, repoRoot, item, nil)
}

// SharedSourceRootsWithBuildEnvironment resolves the source roots for the
// exact expanded component environment passed to lifecycle builds. In
// particular, manifest GOFLAGS, GOROOT and compiler variables can affect which
// package graph a frozen source tree must contain.
func SharedSourceRootsWithBuildEnvironment(ctx context.Context, repoRoot string, item scenario.Scenario, buildEnv map[string]string) ([]SharedSourceRoot, error) {
	repo, err := filepath.Abs(filepath.Clean(repoRoot))
	if err != nil {
		return nil, err
	}
	scenarioDir, err := filepath.Abs(filepath.Clean(item.SourcePath()))
	if err != nil {
		return nil, err
	}
	collector := sharedRootCollector{repo: repo, scenarioDir: scenarioDir, roots: map[string]string{}}
	for _, name := range orderedComponentNames(item.Manifest.Components) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		component := item.Manifest.Components[name]
		spec, ok := builderRegistry[strings.TrimSpace(component.Build.Kind)]
		if !ok || spec.Reserved {
			continue
		}
		buildDir, err := componentWorkingDir(scenarioDir, component.Build.Dir)
		if err != nil {
			return nil, fmt.Errorf("component %s: %w", name, err)
		}
		provider, err := spec.provider()
		if err != nil {
			return nil, err
		}
		request := buildRequest{root: repo, dir: buildDir, name: name, item: item, component: component, spec: spec, env: buildEnv}
		if err := provider.sharedSources(ctx, request, &collector); err != nil {
			return nil, err
		}
	}
	for root := range collector.roots {
		if root == path.Dir(ProtoArtifactStampPath) || strings.HasPrefix(root, path.Dir(ProtoArtifactStampPath)+"/") {
			if _, err := os.Stat(filepath.Join(repo, filepath.FromSlash(ProtoArtifactStampPath))); err == nil {
				collector.add(ProtoArtifactStampPath, "proto:artifact identity")
			}
			break
		}
	}
	return collector.compact(), nil
}

// CaptureExcludePatterns returns gitignore-syntax patterns, anchored at the
// scenario directory, for the scenario's declared build outputs and runtime
// data directories. A restore point is a code undo; these are regenerated by
// the next build or owned by the running instance.
func CaptureExcludePatterns(item scenario.Scenario) []string {
	scenarioDir := item.SourcePath()
	var patterns []string
	add := func(abs string, dir bool) {
		rel, err := filepath.Rel(scenarioDir, abs)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return
		}
		pattern := "/" + filepath.ToSlash(rel)
		if dir {
			pattern += "/"
		}
		patterns = append(patterns, pattern)
	}
	for _, name := range orderedComponentNames(item.Manifest.Components) {
		component := item.Manifest.Components[name]
		spec, ok := builderRegistry[strings.TrimSpace(component.Build.Kind)]
		if ok && !spec.Reserved {
			if targets, err := componentBuildTargets(name, scenarioDir, item.Slug, component, spec, runtimeGOOS(), item.Variant); err == nil {
				for _, target := range targets {
					if spec.StageDirectory {
						add(filepath.Dir(target.Output), true)
					} else {
						add(target.Output, false)
					}
				}
			}
		}
		for _, relative := range append(append([]string(nil), component.Run.DataDirs...), component.Run.LogDir) {
			if strings.TrimSpace(relative) == "" {
				continue
			}
			if dir, err := componentWorkingDir(scenarioDir, relative); err == nil {
				add(dir, true)
			}
		}
	}
	sort.Strings(patterns)
	return patterns
}

// ScenarioAt loads the scenario descriptor whose manifest lives in dir (a
// working tree or a capture source).
func ScenarioAt(name, dir string) (scenario.Scenario, error) {
	servicePath := filepath.Join(dir, repocontractmeta.ProjectConfigDir, "service.json")
	manifest, err := scenario.ReadService(servicePath)
	if err != nil {
		return scenario.Scenario{}, err
	}
	return scenario.Scenario{Slug: name, Path: dir, ServicePath: servicePath, Manifest: manifest}, nil
}

type sharedRootCollector struct {
	repo        string
	scenarioDir string
	roots       map[string]string
	keepOutputs map[string]struct{}
}

// add records a repo-relative root unless it lies inside the scenario (which
// the restore point already holds).
func (c *sharedRootCollector) add(rel, reason string) {
	rel = path.Clean(filepath.ToSlash(rel))
	if rel == "." || rel == "" || strings.HasPrefix(rel, "../") || rel == ".." {
		return
	}
	abs := filepath.Join(c.repo, filepath.FromSlash(rel))
	if pathUnderRoot(c.scenarioDir, abs) || pathUnderRoot(abs, c.scenarioDir) {
		return
	}
	if _, exists := c.roots[rel]; !exists {
		c.roots[rel] = reason
	}
}

// repoRel maps an absolute path into the repository; ok is false outside it.
func (c *sharedRootCollector) repoRel(abs string) (string, bool) {
	clean := repoCanonicalPath(c.repo, filepath.Clean(abs))
	if !pathUnderRoot(c.repo, clean) {
		return "", false
	}
	return relUnder(c.repo, clean), true
}

func (c *sharedRootCollector) addGoClosure(ctx context.Context, component string, invocation goBuildInvocation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	goBin, err := goDriverForInvocation(invocation, exec.LookPath)
	if err != nil {
		return fmt.Errorf("component %s target %s: locate Go toolchain: %w", component, invocation.Package, err)
	}
	flags, err := invocation.goCompilerBuildFlags()
	if err != nil {
		return fmt.Errorf("component %s target %s: %w", component, invocation.Package, err)
	}
	closureCtx, cancel := context.WithTimeout(ctx, tuning.LifecycleOperationTimeout())
	defer cancel()
	closure, err := resolveSharedGoCompilerClosure(buildinfo.GoCompilerInputOptions{
		Root: invocation.Dir, GoCommand: goBin, Environment: invocation.Env, ExactEnvironment: true,
		Target: invocation.Package, BuildFlags: flags, Context: closureCtx,
	})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("component %s target %s Go compiler closure in %s: %w", component, invocation.Package, invocation.Dir, err)
	}
	moduleRoots := moduleRootsFromAuthorities(closure.Authorities)
	for _, pkg := range closure.Packages {
		if pkg.Standard || strings.TrimSpace(pkg.Directory) == "" {
			continue
		}
		packageDir := pkg.ResolvedDirectory
		if strings.TrimSpace(packageDir) == "" {
			packageDir = pkg.Directory
		}
		dirRel, inRepo := c.repoRel(packageDir)
		if !inRepo {
			if packageUsesLocalReplacement(pkg, closure.ResolvedFiles) {
				return fmt.Errorf("component %s target %s package %s uses a local replacement outside the repository (%s); shared source capture cannot freeze it", component, invocation.Package, pkg.ImportPath, packageDir)
			}
			continue // immutable module-cache dependencies are not repository roots.
		}
		moduleDir := nearestModuleRoot(packageDir, moduleRoots)
		if moduleDir == "" {
			return fmt.Errorf("component %s target %s package %s has no resolved go.mod authority for %s", component, invocation.Package, pkg.ImportPath, packageDir)
		}
		moduleRel, moduleInRepo := c.repoRel(moduleDir)
		if !moduleInRepo {
			if packageUsesLocalReplacement(pkg, closure.ResolvedFiles) {
				return fmt.Errorf("component %s target %s package %s is under an external local replacement module (%s)", component, invocation.Package, pkg.ImportPath, moduleDir)
			}
			continue
		}
		within := dirRel
		if moduleRel != "" && moduleRel != "." {
			within = strings.TrimPrefix(strings.TrimPrefix(dirRel, moduleRel), "/")
		}
		root := path.Join(moduleRel, firstSegments(within, 2))
		c.add(root, "go:"+component+":"+invocation.Package)
	}
	for _, authority := range closure.Authorities {
		if authority.Module == "go-toolchain" || strings.TrimSpace(authority.Path) == "" {
			continue
		}
		base := filepath.Base(authority.Path)
		isGoMod := authority.Kind == "go.mod" || strings.Contains(authority.Kind, "modfile") || strings.HasSuffix(base, ".mod")
		isGoSum := strings.Contains(authority.Kind, "sum") || strings.HasSuffix(base, ".sum")
		if !isGoMod && !isGoSum {
			continue
		}
		if _, err := os.Stat(authority.Path); err != nil {
			continue
		}
		if goMod, ok := c.repoRel(authority.Path); ok {
			c.add(goMod, "go:module "+path.Dir(goMod))
		}
	}
	return nil
}

func moduleRootsFromAuthorities(authorities []buildinfo.GoCompilerInputAuthority) []string {
	seen := map[string]struct{}{}
	roots := make([]string, 0)
	for _, authority := range authorities {
		if authority.Module == "go-toolchain" || authority.Kind != "go.mod" || authority.Digest == "absent" || strings.TrimSpace(authority.Path) == "" {
			continue
		}
		root := filepath.Clean(filepath.Dir(authority.ResolvedPath))
		if root == "." || root == "" {
			root = filepath.Clean(filepath.Dir(authority.Path))
		}
		if _, exists := seen[root]; exists {
			continue
		}
		seen[root] = struct{}{}
		roots = append(roots, root)
	}
	sort.Slice(roots, func(i, j int) bool { return len(roots[i]) > len(roots[j]) })
	return roots
}

func nearestModuleRoot(packageDir string, roots []string) string {
	for _, root := range roots {
		if pathUnderRoot(root, packageDir) {
			return root
		}
	}
	return ""
}

func packageUsesLocalReplacement(pkg buildinfo.GoCompilerInputPackage, files []buildinfo.GoCompilerInputFile) bool {
	prefix := pkg.ImportPath + "/"
	for _, file := range files {
		if strings.HasPrefix(file.LogicalName, prefix) && file.LocalReplacement {
			return true
		}
	}
	return false
}

func firstSegments(rel string, n int) string {
	if rel == "" || rel == "." {
		return ""
	}
	parts := strings.Split(rel, "/")
	if len(parts) > n {
		parts = parts[:n]
	}
	return strings.Join(parts, "/")
}

// addFileDependencies adds each file: dependency of packageJSON, its own
// file: dependencies, and the governed requires closure.
func (c *sharedRootCollector) addFileDependencies(component, packageJSON string, seen map[string]struct{}) error {
	specs, err := fileDependenciesWithDeps(packageJSON, defaultHostProbeDeps())
	if err != nil {
		return fmt.Errorf("component %s: read %s: %w", component, packageJSON, err)
	}
	for _, spec := range specs {
		target := resolveCheckPath(filepath.Dir(packageJSON), strings.TrimPrefix(spec.Spec, "file:"))
		if err := c.addPackageRoot(component, target, "file:"+spec.Name, seen); err != nil {
			return err
		}
	}
	return nil
}

func (c *sharedRootCollector) addPackageRoot(component, target, reason string, seen map[string]struct{}) error {
	if pathUnderRoot(c.scenarioDir, target) {
		return nil
	}
	rel, ok := c.repoRel(target)
	if !ok {
		return fmt.Errorf("component %s: %s resolves outside the repository (%s)", component, reason, target)
	}
	if _, done := seen[rel]; done {
		return nil
	}
	seen[rel] = struct{}{}
	info, err := os.Stat(target)
	if err != nil {
		return fmt.Errorf("component %s: %s: %w", component, reason, err)
	}
	c.add(rel, reason)
	if !info.IsDir() {
		return nil
	}
	pkg, pkgRoot, governed, err := loadGovernedPackage(c.repo, target)
	if err != nil {
		return fmt.Errorf("component %s: %s: %w", component, reason, err)
	}
	if governed && filepath.Clean(pkgRoot) == filepath.Clean(target) {
		if err := requireBuiltOutputs(pkg, target); err != nil {
			return fmt.Errorf("component %s: %s: %w", component, reason, err)
		}
		if c.keepOutputs == nil {
			c.keepOutputs = map[string]struct{}{}
		}
		for _, command := range append(append([]packagegov.CommandSpec{}, pkg.Manifest.Package.Lifecycle.Generate...), pkg.Manifest.Package.Lifecycle.Build...) {
			for _, output := range command.Outputs {
				if prefix := sharedOutputPrefix(output); prefix != "" {
					c.keepOutputs[path.Join(rel, prefix)] = struct{}{}
				}
			}
		}
		for _, required := range pkg.Manifest.Package.Lifecycle.Requires {
			requiredRoot := filepath.Join(c.repo, "packages", strings.TrimSpace(required))
			if err := c.addPackageRoot(component, requiredRoot, "requires:"+required, seen); err != nil {
				return err
			}
		}
	}
	if _, err := os.Stat(filepath.Join(target, "package.json")); err == nil {
		return c.addFileDependencies(component, filepath.Join(target, "package.json"), seen)
	}
	return nil
}

// requireBuiltOutputs fails when a governed package lacks the outputs its
// lifecycle build declares. Installed dependencies (node_modules) are not
// frozen and are skipped.
func requireBuiltOutputs(pkg packagegov.Package, root string) error {
	for _, command := range append(append([]packagegov.CommandSpec{}, pkg.Manifest.Package.Lifecycle.Generate...), pkg.Manifest.Package.Lifecycle.Build...) {
		for _, output := range command.Outputs {
			prefix := sharedOutputPrefix(output)
			if prefix == "" {
				continue
			}
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(prefix))); err != nil {
				return fmt.Errorf("declared output %s of %q is missing; build the package before capturing (vrooli scenario setup)", output, command.Name)
			}
		}
	}
	return nil
}

func sharedOutputPrefix(output string) string {
	prefix := strings.TrimSpace(filepath.ToSlash(output))
	if index := strings.IndexAny(prefix, "*?["); index >= 0 {
		prefix = prefix[:index]
	}
	prefix = strings.TrimSuffix(prefix, "/")
	if prefix == "" || prefix == "node_modules" || strings.HasPrefix(prefix, "node_modules/") {
		return ""
	}
	return prefix
}

var configRelativePathRE = regexp.MustCompile(`["'](\.\.?/[^"'\s]*)["']`)

// addConfigReferences scans bundler and compiler configuration for literal
// relative paths that leave the scenario: Vite/Vitest aliases, tsconfig paths
// and extends. It only adds roots; a literal that does not exist is ignored.
func (c *sharedRootCollector) addConfigReferences(component, buildDir string) error {
	entries, err := os.ReadDir(buildDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !isBuildConfigFile(name) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(buildDir, name))
		if err != nil {
			return fmt.Errorf("component %s: read %s: %w", component, name, err)
		}
		configRel, _ := filepath.Rel(c.scenarioDir, filepath.Join(buildDir, name))
		for _, match := range configRelativePathRE.FindAllStringSubmatch(string(data), -1) {
			literal := stripGlobSuffix(match[1])
			if literal == "" {
				continue
			}
			target := filepath.Join(buildDir, filepath.FromSlash(literal))
			if pathUnderRoot(c.scenarioDir, target) {
				continue
			}
			if _, err := os.Stat(target); err != nil {
				continue
			}
			rel, ok := c.repoRel(target)
			if !ok || rel == "." {
				continue
			}
			c.add(rel, "alias:"+filepath.ToSlash(configRel))
		}
	}
	return nil
}

func isBuildConfigFile(name string) bool {
	switch {
	case strings.HasPrefix(name, "vite.config."), strings.HasPrefix(name, "vitest") && strings.Contains(name, ".config."):
		return true
	case strings.HasPrefix(name, "tsconfig") && strings.HasSuffix(name, ".json"):
		return true
	}
	return false
}

// stripGlobSuffix removes a trailing wildcard path (tsconfig "paths" use
// dir/*) so the directory itself is frozen.
func stripGlobSuffix(literal string) string {
	parts := strings.Split(literal, "/")
	for len(parts) > 0 && strings.ContainsAny(parts[len(parts)-1], "*?") {
		parts = parts[:len(parts)-1]
	}
	return strings.Join(parts, "/")
}

// compact returns sorted roots, dropping any root nested inside another.
func (c *sharedRootCollector) compact() []SharedSourceRoot {
	paths := make([]string, 0, len(c.roots))
	for rel := range c.roots {
		paths = append(paths, rel)
	}
	sort.Strings(paths)
	out := make([]SharedSourceRoot, 0, len(paths))
	for _, rel := range paths {
		nested := false
		for _, kept := range out {
			if strings.HasPrefix(rel, kept.Path+"/") {
				nested = true
				break
			}
		}
		if !nested {
			out = append(out, SharedSourceRoot{Path: rel, Reason: c.roots[rel]})
		}
	}
	for i := range out {
		for output := range c.keepOutputs {
			if strings.HasPrefix(output, out[i].Path+"/") {
				out[i].KeepOutputs = append(out[i].KeepOutputs, strings.TrimPrefix(output, out[i].Path+"/"))
			}
		}
		sort.Strings(out[i].KeepOutputs)
	}
	return out
}
