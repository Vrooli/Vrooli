package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"scenario-to-cloud/apierrors"
	"scenario-to-cloud/domain"
)

// A release is deployed in artifact mode: the target extracts the immutable
// bundle and starts the compiled UI binary, which serves the frontend from the
// output directory beside it. That directory is never committed (it is
// gitignored), so a clean checkout has none, and a revision-pinned release of
// a UI scenario used to deploy a storefront that answered
//
//	404 Application not built. Run build command first.
//
// while the API stayed healthy (WS-52 §3d). The release build therefore
// compiles the frontend from the release's own source, exactly as it compiles
// the Go components, and ships the result inside the bundle. A pinned release
// is then complete: `source dirty: false` and a working storefront are no
// longer mutually exclusive.

// frontendPnpmBinary is the package manager the frontend asset build runs. It
// mirrors the lifecycle's registered pnpm_vite builder.
var frontendPnpmBinary = "pnpm"

// The registered pnpm_vite lifecycle builder installs with a frozen lockfile
// and builds through the package's own build script. A release build must run
// exactly those commands from the release's own source, or the bundle ships
// frontend assets that do not belong to the release.
var (
	frontendInstallArgv = []string{"install", "--frozen-lockfile", "--ignore-workspace"}
	frontendBuildArgv   = []string{"run", "build"}
)

// frontendAssetComponent is one frontend asset component of one runtime
// scenario that the release must build and ship.
type frontendAssetComponent struct {
	Scenario     string
	Component    string
	BuildDir     string // absolute directory the build runs in
	BuildDirRel  string // repository-relative build directory
	OutputDir    string // absolute directory the build produces
	OutputDirRel string // scenario-relative output directory
}

// frontendAssetResult is everything the bundle assembly needs from the
// frontend build: the produced files, the excludes that keep the archive from
// carrying a stale output directory beside them, and the audit record.
type frontendAssetResult struct {
	Files    map[string][]byte
	Modes    map[string]int64
	Excludes []string
	Records  []domain.ReleaseFrontendAsset
}

// releaseFrontendAssets builds every frontend asset component of every
// scenario that runs from the release, in the release source, and returns the
// produced files for injection into the bundle. It builds the shared governed
// packages the frontend consumes first: a clean checkout carries their source
// but not their built outputs.
func releaseFrontendAssets(ctx context.Context, in BuildInputs) (frontendAssetResult, error) {
	result := frontendAssetResult{Files: map[string][]byte{}, Modes: map[string]int64{}}
	scenarios, err := runtimeScenarioIDs(in)
	if err != nil {
		return result, err
	}
	// Two components may declare the same build directory (an asset component
	// and the UI component of one frontend, for example). The directory is the
	// unit of work, so it is built once.
	built := map[string]bool{}
	for _, scenarioID := range scenarios {
		components, err := frontendAssetComponentsForScenario(in, scenarioID)
		if err != nil {
			return result, err
		}
		for _, component := range components {
			if built[component.BuildDir] {
				continue
			}
			built[component.BuildDir] = true
			if err := buildFrontendAssetComponent(ctx, in, component); err != nil {
				return result, err
			}
			record, files, modes, err := collectFrontendAssetOutput(component)
			if err != nil {
				return result, err
			}
			for path, contents := range files {
				result.Files[path] = contents
				result.Modes[path] = modes[path]
			}
			// The archive carries the freshly built output directory and
			// nothing else under it: a stale working-tree build must not
			// survive beside the assets this release actually produced.
			result.Excludes = append(result.Excludes, component.bundleExclude())
			result.Records = append(result.Records, record)
		}
	}
	sort.Slice(result.Records, func(i, j int) bool {
		if result.Records[i].Scenario != result.Records[j].Scenario {
			return result.Records[i].Scenario < result.Records[j].Scenario
		}
		return result.Records[i].Component < result.Records[j].Component
	})
	return result, nil
}

// frontendAssetComponentsForScenario resolves the frontend asset components of
// one scenario that ship in the release. Dependency UIs stay excluded from
// mini bundles unless the manifest selects them, exactly as for the Go
// components.
func frontendAssetComponentsForScenario(in BuildInputs, scenarioID string) ([]frontendAssetComponent, error) {
	manifest, err := readServiceComponents(filepath.Join(in.RepoRoot, "scenarios", scenarioID))
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(manifest.Components))
	for name := range manifest.Components {
		names = append(names, name)
	}
	sort.Strings(names)
	components := make([]frontendAssetComponent, 0, len(names))
	for _, name := range names {
		component := manifest.Components[name]
		if strings.TrimSpace(component.Build.Kind) != "pnpm_vite" {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(component.Role), "ui") && scenarioID != in.Manifest.Scenario.ID && !containsString(in.Manifest.Bundle.UIScenarios, scenarioID) {
			continue
		}
		buildDirRel, err := frontendAssetBuildDir(scenarioID, component)
		if err != nil {
			return nil, err
		}
		outputDirRel, err := frontendAssetOutputDir(scenarioID, component)
		if err != nil {
			return nil, err
		}
		components = append(components, frontendAssetComponent{
			Scenario:     scenarioID,
			Component:    name,
			BuildDir:     filepath.Join(in.RepoRoot, filepath.FromSlash(buildDirRel)),
			BuildDirRel:  buildDirRel,
			OutputDir:    filepath.Join(in.RepoRoot, filepath.FromSlash(outputDirRel)),
			OutputDirRel: strings.TrimPrefix(outputDirRel, "scenarios/"+scenarioID+"/"),
		})
	}
	return components, nil
}

// frontendAssetBuildDir resolves the repository-relative directory a
// pnpm_vite component builds in.
func frontendAssetBuildDir(scenarioID string, component serviceComponent) (string, error) {
	dir := filepath.Clean(filepath.FromSlash(strings.TrimSpace(component.Build.Dir)))
	if dir == "" || dir == "." || strings.HasPrefix(dir, "..") || filepath.IsAbs(dir) {
		return "", apierrors.Newf(apierrors.CodeManifestInvalid, "scenario %s frontend asset component declares no build directory inside the scenario", scenarioID)
	}
	return filepath.ToSlash(filepath.Join("scenarios", scenarioID, dir)), nil
}

// frontendAssetOutputDir resolves the scenario-relative directory a pnpm_vite
// component builds into. An undeclared output is the lifecycle default
// {dir}/dist/index.html.
func frontendAssetOutputDir(scenarioID string, component serviceComponent) (string, error) {
	buildDir, err := frontendAssetBuildDir(scenarioID, component)
	if err != nil {
		return "", err
	}
	output := strings.TrimSpace(component.Build.Output)
	if output == "" {
		return filepath.ToSlash(filepath.Join(buildDir, "dist")), nil
	}
	resolved, err := scenarioComponentOutput("", scenarioID, "ui", component)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(filepath.Join("scenarios", scenarioID, filepath.Dir(resolved))), nil
}

// bundleExclude is the archive pattern that keeps the walked source tree from
// carrying the component's output directory beside the freshly built files.
func (c frontendAssetComponent) bundleExclude() string {
	return filepath.ToSlash(filepath.Join("scenarios", c.Scenario, c.OutputDirRel)) + "/**"
}

// buildFrontendAssetComponent builds the shared governed packages the frontend
// consumes and then the frontend itself, in the release source.
func buildFrontendAssetComponent(ctx context.Context, in BuildInputs, component frontendAssetComponent) error {
	if err := buildSharedPackageOutputs(ctx, in, component); err != nil {
		return err
	}
	return runFrontendBuild(ctx, in, component)
}

// runFrontendBuild installs and builds one frontend asset component in place,
// through the commands the registered pnpm_vite builder declares. The declared
// output directory is removed first, so what the release carries is exactly
// what this build produced: a leftover file from an earlier build beside the
// fresh assets would ship a storefront that does not match its source.
func runFrontendBuild(ctx context.Context, in BuildInputs, component frontendAssetComponent) error {
	if err := os.RemoveAll(component.OutputDir); err != nil {
		return apierrors.Internal("clear the frontend output directory", err)
	}
	env := append(os.Environ(), "NODE_ENV=production")
	if out, err := runFrontendCommand(ctx, component.BuildDir, env, frontendPnpmBinary, frontendInstallArgv); err != nil {
		return apierrors.Newf(apierrors.CodeInternal, "install frontend assets for scenario %s component %s: %v", component.Scenario, component.Component, err).
			WithDetail("output", out)
	}
	if out, err := runFrontendCommand(ctx, component.BuildDir, env, frontendPnpmBinary, frontendBuildArgv); err != nil {
		return apierrors.Newf(apierrors.CodeInternal, "build frontend assets for scenario %s component %s: %v", component.Scenario, component.Component, err).
			WithDetail("output", out)
	}
	return nil
}

func runFrontendCommand(ctx context.Context, dir string, env []string, binary string, argv []string) (string, error) {
	cmd := exec.CommandContext(ctx, binary, argv...)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// collectFrontendAssetOutput reads every regular file the component produced
// and returns them under their bundle paths, with the audit record.
func collectFrontendAssetOutput(component frontendAssetComponent) (domain.ReleaseFrontendAsset, map[string][]byte, map[string]int64, error) {
	record := domain.ReleaseFrontendAsset{
		Scenario: component.Scenario, Component: component.Component,
		Directory: component.BuildDirRel, OutputDir: component.OutputDirRel,
		Path:      filepath.ToSlash(filepath.Join("scenarios", component.Scenario, component.OutputDirRel)),
		BuildArgv: append([]string{"pnpm"}, frontendBuildArgv...),
	}
	files := map[string][]byte{}
	modes := map[string]int64{}
	lines := make([]string, 0)
	var size int64
	if info, err := os.Stat(component.OutputDir); err != nil || !info.IsDir() {
		// The storefront failure this closes: the release would ship a UI
		// binary with no assets, which answers 404 Application not built.
		return record, nil, nil, apierrors.Newf(apierrors.CodeInternal, "frontend build for scenario %s component %s produced no files under %s", component.Scenario, component.Component, component.OutputDirRel).
			WithDetail("output_dir", component.OutputDirRel)
	}
	err := filepath.WalkDir(component.OutputDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("frontend asset %s is not a regular file", path)
		}
		relative, err := filepath.Rel(component.OutputDir, path)
		if err != nil {
			return err
		}
		contents, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		bundlePath := filepath.ToSlash(filepath.Join("scenarios", component.Scenario, component.OutputDirRel, filepath.FromSlash(relative)))
		sum := sha256.Sum256(contents)
		files[bundlePath] = contents
		modes[bundlePath] = 0o644
		lines = append(lines, bundlePath+"\t"+hex.EncodeToString(sum[:])+"\n")
		size += int64(len(contents))
		return nil
	})
	if err != nil {
		return record, nil, nil, apierrors.Newf(apierrors.CodeInternal, "read built frontend assets for scenario %s component %s: %v", component.Scenario, component.Component, err).
			WithDetail("output_dir", component.OutputDirRel)
	}
	if len(lines) == 0 {
		// The storefront failure this closes: the release would ship a UI
		// binary with no assets, which answers 404 Application not built.
		return record, nil, nil, apierrors.Newf(apierrors.CodeInternal, "frontend build for scenario %s component %s produced no files under %s", component.Scenario, component.Component, component.OutputDirRel).
			WithDetail("output_dir", component.OutputDirRel)
	}
	sort.Strings(lines)
	total := sha256.Sum256([]byte(strings.Join(lines, "")))
	record.FileCount = len(lines)
	record.SHA256 = hex.EncodeToString(total[:])
	record.SizeBytes = size
	return record, files, modes, nil
}

// governedPackage is one shared package a frontend build consumes, with the
// build lifecycle its own manifest declares and the peers it requires.
type governedPackage struct {
	Name     string
	Dir      string
	Commands []governedCommand
	Requires []string
}

// governedPackageManifest is the part of a package's .vrooli/package.json a
// release build reads. Only the build lifecycle is used: generation belongs to
// scenario setup, and its outputs are committed.
type governedPackageManifest struct {
	Package struct {
		Name      string `json:"name"`
		Lifecycle struct {
			Build    []governedCommand `json:"build"`
			Requires []string          `json:"requires"`
		} `json:"lifecycle"`
	} `json:"package"`
}

type governedCommand struct {
	Name    string   `json:"name"`
	Run     []string `json:"run"`
	Outputs []string `json:"outputs"`
}

// buildSharedPackageOutputs builds every governed shared package the frontend
// consumes that does not already hold the outputs its build declares, in
// dependency order. A pinned checkout holds none of them (they are gitignored),
// so a pinned release always builds them from its own source.
func buildSharedPackageOutputs(ctx context.Context, in BuildInputs, component frontendAssetComponent) error {
	packages, err := sharedPackageClosure(in.RepoRoot, component.BuildDir)
	if err != nil {
		return err
	}
	for _, pkg := range packages {
		if governedOutputsPresent(pkg) {
			continue
		}
		for _, command := range pkg.Commands {
			argv := substituteScenarioArgv(command.Run, component.Scenario)
			if len(argv) == 0 {
				continue
			}
			if out, err := runFrontendCommand(ctx, pkg.Dir, append(os.Environ(), "NODE_ENV=production"), argv[0], argv[1:]); err != nil {
				return apierrors.Newf(apierrors.CodeInternal, "build shared package %s for scenario %s: %v", pkg.Name, component.Scenario, err).
					WithDetail("command", strings.Join(argv, " ")).
					WithDetail("output", out)
			}
		}
	}
	return nil
}

// sharedPackageClosure resolves the shared packages a frontend build consumes:
// every `file:` dependency of the frontend's package.json, transitively, plus
// the governed `requires` closure of each. Dependency order is preserved so a
// package is built after everything it needs. Anything that resolves outside
// the release source is refused.
func sharedPackageClosure(repoRoot, buildDir string) ([]governedPackage, error) {
	root, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, apierrors.Internal("resolve release source root", err)
	}
	visited := map[string]bool{}
	packages := make([]governedPackage, 0)
	var visit func(dir string) error
	visit = func(dir string) error {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return apierrors.Internal("resolve shared package directory", err)
		}
		if !withinRoot(root, abs) {
			return apierrors.Newf(apierrors.CodeManifestInvalid, "shared package %s resolves outside the release source", dir)
		}
		if visited[abs] {
			return nil
		}
		visited[abs] = true
		dependencies, err := fileDependencyDirs(abs)
		if err != nil {
			return err
		}
		for _, dependency := range dependencies {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		pkg, governed, err := loadGovernedPackage(abs)
		if err != nil {
			return err
		}
		if !governed {
			return nil
		}
		for _, required := range pkg.Requires {
			if err := visit(filepath.Join(root, "packages", required)); err != nil {
				return err
			}
		}
		if len(pkg.Commands) > 0 {
			packages = append(packages, pkg)
		}
		return nil
	}
	if err := visit(buildDir); err != nil {
		return nil, err
	}
	return packages, nil
}

// fileDependencyDirs lists the `file:` dependency directories of one
// package.json.
func fileDependencyDirs(packageDir string) ([]string, error) {
	raw, err := os.ReadFile(filepath.Join(packageDir, "package.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, apierrors.Internal("read package.json", err)
	}
	var document struct {
		Dependencies         map[string]string `json:"dependencies"`
		DevDependencies      map[string]string `json:"devDependencies"`
		OptionalDependencies map[string]string `json:"optionalDependencies"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, apierrors.Internal("parse package.json", err)
	}
	dirs := make([]string, 0)
	for _, group := range []map[string]string{document.Dependencies, document.DevDependencies, document.OptionalDependencies} {
		names := make([]string, 0, len(group))
		for name := range group {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			spec := strings.TrimSpace(group[name])
			if !strings.HasPrefix(spec, "file:") {
				continue
			}
			dirs = append(dirs, filepath.Join(packageDir, filepath.FromSlash(strings.TrimPrefix(spec, "file:"))))
		}
	}
	return dirs, nil
}

// loadGovernedPackage reads a package's governed build lifecycle. A package
// without a .vrooli/package.json (a generated tree such as the committed
// proto types) has nothing for a release build to run.
func loadGovernedPackage(dir string) (governedPackage, bool, error) {
	raw, err := os.ReadFile(filepath.Join(dir, ".vrooli", "package.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return governedPackage{}, false, nil
		}
		return governedPackage{}, false, apierrors.Internal("read governed package manifest", err)
	}
	var document governedPackageManifest
	if err := json.Unmarshal(raw, &document); err != nil {
		return governedPackage{}, false, apierrors.Internal("parse governed package manifest", err)
	}
	pkg := governedPackage{
		Name:     document.Package.Name,
		Dir:      dir,
		Commands: document.Package.Lifecycle.Build,
		Requires: document.Package.Lifecycle.Requires,
	}
	if pkg.Name == "" {
		pkg.Name = filepath.Base(dir)
	}
	return pkg, true, nil
}

// governedOutputsPresent reports whether every output the package's build
// declares already exists. A working tree that has already built the shared
// packages is not rebuilt; a pinned checkout never has them.
func governedOutputsPresent(pkg governedPackage) bool {
	for _, command := range pkg.Commands {
		for _, output := range command.Outputs {
			prefix := governedOutputPrefix(output)
			if prefix == "" {
				continue
			}
			if _, err := os.Stat(filepath.Join(pkg.Dir, filepath.FromSlash(prefix))); err != nil {
				return false
			}
		}
	}
	return true
}

// governedOutputPrefix turns a declared output glob into the path that must
// exist for the output to count as present.
func governedOutputPrefix(output string) string {
	prefix := strings.TrimSpace(filepath.ToSlash(output))
	if index := strings.IndexAny(prefix, "*?["); index >= 0 {
		prefix = prefix[:index]
	}
	return strings.TrimSuffix(prefix, "/")
}

// substituteScenarioArgv expands the {scenario} placeholder the governed
// package lifecycle uses to select the consumer a runtime artifact is built
// for, exactly as the package governance runner does.
func substituteScenarioArgv(argv []string, scenarioID string) []string {
	out := make([]string, 0, len(argv))
	for _, arg := range argv {
		out = append(out, strings.ReplaceAll(arg, "{scenario}", scenarioID))
	}
	return out
}

func withinRoot(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// readServiceComponents reads a scenario's declared components.
func readServiceComponents(scenarioRoot string) (serviceComponentManifest, error) {
	raw, err := os.ReadFile(filepath.Join(scenarioRoot, ".vrooli", "service.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return serviceComponentManifest{}, nil
		}
		return serviceComponentManifest{}, apierrors.Internal("read scenario service manifest", err)
	}
	var manifest serviceComponentManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return serviceComponentManifest{}, apierrors.Internal("parse scenario service manifest", err)
	}
	return manifest, nil
}
