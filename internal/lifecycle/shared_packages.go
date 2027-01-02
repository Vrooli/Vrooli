package lifecycle

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/internal/repocontractmeta"

	"github.com/vrooli/vrooli/internal/packagegov"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/packages/proto/protogen"
)

const (
	sharedPackagePatternSplitParts = 2
)

const sharedPackageProvisioningDisabledEnv = "VROOLI_DISABLE_SHARED_PACKAGE_PROVISIONING"

const (
	protoArtifactSelection = "@vrooli/proto-types"
	protoArtifactRootEnv   = "VROOLI_PROTO_ARTIFACT_ROOT"
	protoLockHeldEnv       = "VROOLI_PROTO_LOCK_HELD"
)

// SharedPackageProvisioningError identifies the package and declared command
// responsible for a provisioning failure. Keeping this error typed lets the
// lifecycle report the actual missing build contract instead of leaking a
// later, misleading TypeScript module-resolution error from pnpm or tsc.
type SharedPackageProvisioningError struct {
	PackageName string
	Command     string
	Reason      string
	Code        string
	Err         error
}

func (e *SharedPackageProvisioningError) Error() string {
	if e == nil {
		return ""
	}
	message := fmt.Sprintf("shared package %q provisioning command %q %s", e.PackageName, e.Command, e.Reason)
	if e.Code != "" {
		message = fmt.Sprintf("shared package %q provisioning command %q code=%q %s", e.PackageName, e.Command, e.Code, e.Reason)
	}
	if e.Err != nil {
		message += ": " + e.Err.Error()
	}
	return message
}

func (e *SharedPackageProvisioningError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

type sharedPackageDependency struct {
	Name string
	Root string
	// ConsumerRoot is the resolved file: package path used by the scenario.
	// It can be a generated projection beneath the governed package root.
	ConsumerRoot string
	Package      packagegov.Package
	Generation   []packagegov.CommandSpec
	Build        []packagegov.CommandSpec
}

type sharedPackageProvisionOptions struct {
	Context  context.Context
	Home     string
	Env      []string
	Stdin    io.Reader
	Scenario string
}

// sharedPackageRuntimeEvidenceWriter preserves the package command output and
// additionally promotes RCL's machine-readable runtime result into a stable
// lifecycle log event. The package owns the artifact decision; lifecycle owns
// the startup record that operators inspect when a dependency is degraded.
type sharedPackageRuntimeEvidenceWriter struct {
	writer      io.Writer
	logWriter   io.Writer
	packageName string
	line        []byte
	degraded    bool
}

func (w *sharedPackageRuntimeEvidenceWriter) Write(data []byte) (int, error) {
	n, err := w.writer.Write(data)
	if err != nil {
		return n, err
	}
	w.line = append(w.line, data[:n]...)
	for {
		index := bytes.IndexByte(w.line, '\n')
		if index < 0 {
			break
		}
		line := strings.TrimSpace(string(w.line[:index]))
		w.line = append([]byte(nil), w.line[index+1:]...)
		var evidence struct {
			Built         string `json:"built"`
			Status        string `json:"status"`
			Reason        string `json:"reason"`
			Candidate     string `json:"candidate"`
			Selected      string `json:"selectedArtifact"`
			Compatibility string `json:"compatibility"`
		}
		if json.Unmarshal([]byte(line), &evidence) != nil || evidence.Built != "@vrooli/react-component-library" || evidence.Status == "" {
			continue
		}
		w.degraded = w.degraded || evidence.Status == "degraded"
		_, _ = fmt.Fprintf(w.logWriter, "shared-package-runtime event=status package=%q status=%q candidate=%q selected_artifact=%q compatibility=%q reason=%q\n", w.packageName, evidence.Status, evidence.Candidate, evidence.Selected, evidence.Compatibility, evidence.Reason)
	}
	return n, nil
}

// ProvisionGeneratedPackages ensures repository-level, context-free generated
// packages are materialized before a project build imports their outputs.
// Unlike scenario setup, this path is driven by package manifests rather than
// a consumer UI package.json because the control plane itself imports
// packages/proto/gen. Scenario-scoped build artifacts stay in the scenario
// shared-package path, which has the requesting scenario needed to resolve
// their lifecycle arguments.
func ProvisionGeneratedPackages(repoRoot, home string, stdout, logWriter io.Writer) error {
	return provisionGeneratedPackages(repoRoot, home, stdout, logWriter, false)
}

// ProvisionControlPlanePackages prepares a host that has no UI to build.
// A future UI setup owns its file dependencies. Keep shared generators,
// ambiguous outputs and every dependency required by the remaining owners.
func ProvisionControlPlanePackages(repoRoot, home string, stdout, logWriter io.Writer) error {
	return provisionGeneratedPackages(repoRoot, home, stdout, logWriter, true)
}

func provisionGeneratedPackages(repoRoot, home string, stdout, logWriter io.Writer, deferUIFileDeps bool) error {
	if strings.TrimSpace(repoRoot) == "" {
		// Lightweight lifecycle unit callers may exercise phase execution with
		// no repository root. There is no owner tree to reconcile in that mode.
		return nil
	}
	packagesRoot := filepath.Join(repoRoot, "packages")
	entries, err := os.ReadDir(packagesRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	dependencies := make([]sharedPackageDependency, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		packageRoot := filepath.Join(packagesRoot, entry.Name())
		if _, err := os.Stat(filepath.Join(packageRoot, repocontractmeta.ProjectConfigDir, "package.json")); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		pkg, _, err := packagegov.LoadPackage(packageRoot)
		if err != nil {
			return err
		}
		if err := validateGeneratedOwnerContract(pkg); err != nil {
			return err
		}
		if deferUIFileDeps && generatedOutputsFollowWorkspaceFileDeps(pkg.Manifest.Package) {
			continue
		}
		// Repository preflight owns context-free generated projections. A
		// projection may be published by a dedicated generate command (Proto)
		// or by a build command (the component library); ordinary build-only
		// packages remain scenario-scoped unless they declare generated_outputs.
		if len(pkg.Manifest.Package.Lifecycle.Generate) == 0 && len(pkg.Manifest.Package.GeneratedOutputs) == 0 {
			continue
		}
		dependencies = append(dependencies, sharedPackageDependency{
			Name:       pkg.Manifest.Package.Name,
			Root:       packageRoot,
			Package:    pkg,
			Generation: pkg.Manifest.Package.Lifecycle.Generate,
			Build:      append([]packagegov.CommandSpec(nil), pkg.Manifest.Package.Lifecycle.Build...),
		})
	}
	ordered, err := withRequiredPackages(repoRoot, dependencies)
	if err != nil {
		return fmt.Errorf("order repository-generated packages: %w", err)
	}
	for _, dependency := range ordered {
		if err := provisionSharedPackageWithOptions(dependency, stdout, logWriter, sharedPackageProvisionOptions{
			Home:  home,
			Stdin: strings.NewReader(""),
			Env:   os.Environ(),
		}); err != nil {
			return err
		}
	}
	return nil
}

// Typed component setup provisions these file dependencies when a UI needs
// them. Proto also serves Go consumers, so generators stay in the shared pass.
func generatedOutputsFollowWorkspaceFileDeps(entry packagegov.ManifestEntry) bool {
	if len(entry.Lifecycle.Generate) != 0 || len(entry.GeneratedOutputs) == 0 ||
		len(entry.Adoption.AdoptionModes) != 1 || entry.Adoption.AdoptionModes[0] != packagegov.ModeFileDependency {
		return false
	}
	for _, output := range entry.GeneratedOutputs {
		if len(output.Consumers) == 0 {
			return false
		}
		for _, consumer := range output.Consumers {
			switch consumer {
			case packagegov.ConsumerScenarioUI, packagegov.ConsumerTemplateUI, packagegov.ConsumerScenarioTest:
			default:
				return false
			}
		}
	}
	return true
}

// provisionSharedPackages derives shared-package work from the declared
// builder contract. Builders that follow workspace file dependencies identify
// their own package manifest; the lifecycle does not assume a component named
// "ui" or a particular frontend layout.
// packageRepoRootFor resolves the repository tree that owns the scenario's
// shared packages. A release scenario lives at <release>/scenarios/<slug>, so
// its package inputs are the immutable release tree rather than the host's
// mutable VROOLI_ROOT checkout.
func packageRepoRootFor(r *Runner, item scenario.Scenario) string {
	if root := strings.TrimSpace(item.SourcePath()); root != "" {
		candidate := filepath.Clean(filepath.Join(root, "..", ".."))
		if _, err := os.Stat(filepath.Join(candidate, "packages")); err == nil {
			return candidate
		}
	}
	return r.Root
}

func (r *Runner) provisionSharedPackages(ctx context.Context, item scenario.Scenario, env map[string]string, logWriter, childWriter io.Writer) error {
	repoRoot := packageRepoRootFor(r, item)
	dependenciesByRoot := make(map[string]sharedPackageDependency)
	for _, name := range orderedComponentNames(item.Manifest.Components) {
		component := item.Manifest.Components[name]
		spec, ok := builderRegistry[component.Build.Kind]
		if !ok || !spec.FollowsWorkspaceFileDeps {
			continue
		}
		dir := component.Build.Dir
		if strings.TrimSpace(dir) == "" {
			dir = "."
		}
		packageJSON := filepath.Join(item.SourcePath(), dir, "package.json")
		resolved, err := sharedPackageDependencies(repoRoot, packageJSON)
		if err != nil {
			return fmt.Errorf("resolve shared packages for scenario %q component %q: %w", item.Slug, name, err)
		}
		for _, dependency := range resolved {
			dependenciesByRoot[dependency.Root] = dependency
		}
	}
	dependencies := make([]sharedPackageDependency, 0, len(dependenciesByRoot))
	for _, dependency := range dependenciesByRoot {
		dependencies = append(dependencies, dependency)
	}
	sort.Slice(dependencies, func(i, j int) bool { return dependencies[i].Name < dependencies[j].Name })
	if len(dependencies) == 0 {
		return nil
	}
	dependencies, err := withRequiredPackages(repoRoot, dependencies)
	if err != nil {
		return fmt.Errorf("resolve required shared packages for scenario %q: %w", item.Slug, err)
	}

	if provisioningDisabled(env) {
		dep := dependencies[0]
		command := firstProvisioningCommand(dep)
		return &SharedPackageProvisioningError{
			PackageName: dep.Name,
			Command:     command,
			Reason:      "provisioning is disabled",
		}
	}

	_, _ = fmt.Fprintf(logWriter, "provision-shared-packages: %d package(s) before install-ui-deps\n", len(dependencies))
	commandOptions := sharedPackageProvisionOptions{
		Context:  ctx,
		Home:     r.Home,
		Env:      lifecycleStepEnv("setup", env),
		Stdin:    strings.NewReader(""),
		Scenario: item.Slug,
	}
	for _, dependency := range dependencies {
		if err := provisionSharedPackageWithOptions(dependency, childWriter, logWriter, commandOptions); err != nil {
			return err
		}
	}
	return nil
}

// acquireProtoSetupLock holds the generator/lifecycle Proto lock across the
// whole setup phase, including the consumer build. Without the phase-sized
// lease, one scenario could switch the legacy compatibility view after a
// second scenario had resolved it but before the first build finished.
func (r *Runner) acquireProtoSetupLock(ctx context.Context, item scenario.Scenario, env map[string]string, logWriter io.Writer) (func(), error) {
	for _, name := range orderedComponentNames(item.Manifest.Components) {
		component := item.Manifest.Components[name]
		spec, ok := builderRegistry[component.Build.Kind]
		if !ok || !spec.FollowsWorkspaceFileDeps {
			continue
		}
		dir := component.Build.Dir
		if strings.TrimSpace(dir) == "" {
			dir = "."
		}
		dependencies, err := sharedPackageDependencies(r.Root, filepath.Join(item.SourcePath(), dir, "package.json"))
		if err != nil {
			return nil, err
		}
		for _, dependency := range dependencies {
			if !dependencyUsesProtoArtifact(dependency) || strings.TrimSpace(r.Home) == "" {
				continue
			}
			release, err := acquireSharedPackageLockContext(ctx, r.Home, "proto", dependency.Root, logWriter)
			if err != nil {
				return nil, &SharedPackageProvisioningError{PackageName: dependency.Name, Command: "proto shared lock", Reason: "could not acquire", Err: err}
			}
			env[protoLockHeldEnv] = "true"
			env[protoArtifactRootEnv] = protogen.DefaultArtifactRoot(r.Home)
			return release, nil
		}
	}
	return func() {}, nil
}

func provisioningDisabled(env map[string]string) bool {
	value := strings.TrimSpace(env[sharedPackageProvisioningDisabledEnv])
	if value == "" {
		value = strings.TrimSpace(os.Getenv(sharedPackageProvisioningDisabledEnv))
	}
	switch strings.ToLower(value) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func sharedPackageDependencies(repoRoot, uiPackageJSON string) ([]sharedPackageDependency, error) {
	specs, err := fileDependenciesWithDeps(uiPackageJSON, defaultHostProbeDeps())
	if err != nil {
		return nil, err
	}
	uiRoot := filepath.Dir(uiPackageJSON)
	result := make([]sharedPackageDependency, 0, len(specs))
	seen := make(map[string]struct{})
	for _, spec := range specs {
		dependencyRoot := resolveCheckPath(uiRoot, strings.TrimPrefix(spec.Spec, "file:"))
		pkg, packageRoot, ok, err := loadGovernedPackage(repoRoot, dependencyRoot)
		if err != nil {
			return nil, fmt.Errorf("dependency %q: %w", spec.Name, err)
		}
		if !ok || !declaresModuleIdentifier(pkg, spec.Name) {
			continue
		}
		if _, exists := seen[packageRoot]; exists {
			continue
		}
		seen[packageRoot] = struct{}{}
		result = append(result, sharedPackageDependency{
			Name:         spec.Name,
			Root:         packageRoot,
			ConsumerRoot: dependencyRoot,
			Package:      pkg,
			Generation:   append([]packagegov.CommandSpec(nil), pkg.Manifest.Package.Lifecycle.Generate...),
			Build:        append([]packagegov.CommandSpec(nil), pkg.Manifest.Package.Lifecycle.Build...),
		})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result, nil
}

// withRequiredPackages orders shared packages so every package named in a
// governed package's lifecycle `requires` is provisioned before it, adding
// requirements the scenario does not depend on directly. A build that consumes
// a sibling's gitignored outputs otherwise succeeds only on a machine that
// already has them: on 2026-09-15 every fresh checkout, including a
// re-onboarded Mac, failed the component library build on
// "Cannot find module '@vrooli/audio-capture-browser'".
func withRequiredPackages(repoRoot string, direct []sharedPackageDependency) ([]sharedPackageDependency, error) {
	ordered := make([]sharedPackageDependency, 0, len(direct))
	const visiting, done = 1, 2
	state := make(map[string]int, len(direct))
	var visit func(dependency sharedPackageDependency, chain []string) error
	visit = func(dependency sharedPackageDependency, chain []string) error {
		name := dependency.Package.Manifest.Package.Name
		switch state[dependency.Root] {
		case done:
			return nil
		case visiting:
			return fmt.Errorf("governed packages require each other: %s", strings.Join(append(chain, name), " -> "))
		}
		state[dependency.Root] = visiting
		for _, requiredName := range dependency.Package.Manifest.Package.Lifecycle.Requires {
			required, err := requiredSharedPackage(repoRoot, requiredName)
			if err != nil {
				return fmt.Errorf("%s requires %q: %w", dependency.Name, requiredName, err)
			}
			if err := visit(required, append(chain, name)); err != nil {
				return err
			}
		}
		state[dependency.Root] = done
		ordered = append(ordered, dependency)
		return nil
	}
	for _, dependency := range direct {
		if err := visit(dependency, nil); err != nil {
			return nil, err
		}
	}
	return ordered, nil
}

// requiredSharedPackage resolves a `requires` entry, which names a governed
// package by its manifest name at packages/<name>.
func requiredSharedPackage(repoRoot, name string) (sharedPackageDependency, error) {
	name = strings.TrimSpace(name)
	pkg, root, ok, err := loadGovernedPackage(repoRoot, filepath.Join(repoRoot, "packages", name))
	if err != nil {
		return sharedPackageDependency{}, err
	}
	if !ok || pkg.Manifest.Package.Name != name {
		return sharedPackageDependency{}, fmt.Errorf("no governed package named %q under packages/", name)
	}
	display := name
	if len(pkg.Manifest.Package.ModuleIdentifiers) > 0 {
		display = pkg.Manifest.Package.ModuleIdentifiers[0]
	}
	return sharedPackageDependency{
		Name:       display,
		Root:       root,
		Package:    pkg,
		Generation: append([]packagegov.CommandSpec(nil), pkg.Manifest.Package.Lifecycle.Generate...),
		Build:      append([]packagegov.CommandSpec(nil), pkg.Manifest.Package.Lifecycle.Build...),
	}, nil
}

// repoCanonicalPath maps a path that reaches repository content through
// symlinks onto its repository path. An engaged serving instance builds from a
// serving tree whose shared entries (packages/, internal/, ...) are symlinks
// into the repository, so its relative references arrive outside repoRoot.
// A path already under repoRoot, or one that does not resolve into it, is
// returned unchanged.
func repoCanonicalPath(repoRoot, path string) string {
	if strings.TrimSpace(repoRoot) == "" || pathUnderRoot(repoRoot, path) {
		return path
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || !pathUnderRoot(repoRoot, resolved) {
		return path
	}
	return resolved
}

func loadGovernedPackage(repoRoot, dependencyRoot string) (packagegov.Package, string, bool, error) {
	packagesRoot := filepath.Join(repoRoot, "packages")
	dependencyRoot = repoCanonicalPath(repoRoot, filepath.Clean(dependencyRoot))
	if !pathUnderRoot(packagesRoot, dependencyRoot) || dependencyRoot == packagesRoot {
		return packagegov.Package{}, "", false, nil
	}

	for candidate := dependencyRoot; pathUnderRoot(packagesRoot, candidate) && candidate != packagesRoot; candidate = filepath.Dir(candidate) {
		manifestPath := filepath.Join(candidate, repocontractmeta.ProjectConfigDir, "package.json")
		if _, err := os.Stat(manifestPath); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return packagegov.Package{}, "", false, err
		}
		pkg, _, err := packagegov.LoadPackage(candidate)
		if err != nil {
			return packagegov.Package{}, "", false, err
		}
		return pkg, candidate, true, nil
	}
	return packagegov.Package{}, "", false, nil
}

func declaresModuleIdentifier(pkg packagegov.Package, identifier string) bool {
	for _, candidate := range pkg.Manifest.Package.ModuleIdentifiers {
		if candidate == identifier {
			return true
		}
	}
	for _, output := range pkg.Manifest.Package.GeneratedOutputs {
		for _, candidate := range output.Identifiers {
			if candidate == identifier {
				return true
			}
		}
	}
	return false
}

func provisionSharedPackage(dependency sharedPackageDependency, stdout, logWriter io.Writer) error {
	return provisionSharedPackageWithOptions(dependency, stdout, logWriter, sharedPackageProvisionOptions{})
}
