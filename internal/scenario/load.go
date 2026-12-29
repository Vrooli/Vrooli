package scenario

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostreqspec"
)

// Load reads one app as it runs on this computer, for the person whose home the
// environment names. See LoadFrom.
func Load(root, name string, env SandboxEnv) (Scenario, error) {
	return LoadFrom(root, environmentHome(), name, env)
}

// LoadFrom reads one app from the two places apps live: Vrooli's own files at
// root, and the apps folder under home. repocontract.LocateApp owns which copy
// wins. A sandboxed source tree is a developer's explicit choice and comes first.
func LoadFrom(root, home, name string, env SandboxEnv) (Scenario, error) {
	if !repocontract.IsScenarioSlug(strings.TrimSpace(name)) {
		return Scenario{}, ErrNotFound
	}

	scenarioPath, redirected := ResolveScenarioPath(root, name, env)
	servicePath := scenarioServicePath(root, name, scenarioPath)
	item := Scenario{Slug: name, Path: scenarioPath, ServicePath: servicePath, Redirected: redirected, Origin: repocontract.AppBundled}
	if !redirected {
		location, err := repocontract.LocateApp(root, home, name)
		switch {
		case err == nil && location.Origin != repocontract.AppBundled:
			item.Path = location.Path
			item.ServicePath = filepath.Join(location.Path, filepath.FromSlash(defaultScenarioServiceRelPath))
			item.Origin, item.Release, item.Shadowed = location.Origin, location.Release, location.Shadowed
		case err != nil && !errors.Is(err, fs.ErrNotExist) && !fileExists(servicePath):
			return Scenario{}, err
		}
	}
	manifest, err := ReadService(item.ServicePath)
	if err != nil {
		if os.IsNotExist(err) {
			return Scenario{}, ErrNotFound
		}
		return Scenario{}, err
	}
	if manifest.Service.Name == "" {
		manifest.Service.Name = name
	}
	item.Manifest = manifest
	item.Packaged = repocontract.IsAppPackage(item.Path)
	return item, nil
}

func environmentHome() string {
	home, err := config.HomeDir()
	if err != nil {
		return ""
	}
	return home
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func Discover(root string, env SandboxEnv) ([]Scenario, error) {
	return DiscoverFrom(root, environmentHome(), env)
}

// DiscoverFrom is Discover for an explicit home.
func DiscoverFrom(root, home string, env SandboxEnv) ([]Scenario, error) {
	report, err := DiscoverReportFrom(root, home, env)
	if err != nil {
		return nil, err
	}
	if len(report.Failures) > 0 {
		failure := report.Failures[0]
		return nil, fmt.Errorf("load scenario %s: %s", failure.Name, failure.Error)
	}
	return report.Items, nil
}

// DiscoverReport lists every app on this computer once, whichever folder it is
// in, for the person whose home the environment names. One app that cannot be
// read costs one row.
func DiscoverReport(root string, env SandboxEnv) (Report[Scenario], error) {
	return DiscoverReportFrom(root, environmentHome(), env)
}

// DiscoverReportFrom is DiscoverReport for an explicit home.
func DiscoverReportFrom(root, home string, env SandboxEnv) (Report[Scenario], error) {
	ordered, err := Names(root, home, env)
	if err != nil {
		return Report[Scenario]{}, err
	}

	report := Report[Scenario]{
		Items:    make([]Scenario, 0, len(ordered)),
		Failures: make([]Failure, 0),
	}
	for _, name := range ordered {
		scenario, err := LoadFrom(root, home, name, env)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			report.Failures = append(report.Failures, Failure{
				Kind:  "scenario",
				Name:  name,
				Path:  ServicePath(root, name),
				Stage: "load",
				Error: err.Error(),
			})
			continue
		}
		report.Items = append(report.Items, scenario)
	}

	return report, nil
}

// Names lists every folder an app could be in, sorted and once each, without
// reading any of them.
func Names(root, home string, env SandboxEnv) ([]string, error) {
	names := make(map[string]struct{})

	canonicalNames, err := scanScenarioNames(scenarioBaseDir(root))
	if err != nil {
		return nil, err
	}
	for _, name := range canonicalNames {
		names[name] = struct{}{}
	}

	sandboxNames, err := scanSandboxScenarioNames(root, env)
	if err != nil {
		return nil, err
	}
	for _, name := range sandboxNames {
		names[name] = struct{}{}
	}

	if contract, contractErr := repocontract.LoadDefault(root); contractErr == nil {
		added, err := contract.AppFolderNames(home)
		if err != nil {
			return nil, err
		}
		for _, name := range added {
			names[name] = struct{}{}
		}
	}

	ordered := make([]string, 0, len(names))
	for name := range names {
		ordered = append(ordered, name)
	}
	slices.Sort(ordered)
	return ordered, nil
}

// LoadServiceManifest reads the shared typed service-manifest shape without
// applying runtime validation or defaults. Consumers that only need declared
// fields use this path so newer, unknown fields remain forward-compatible.
func LoadServiceManifest(path string) (ServiceManifest, error) {
	_, manifest, err := loadServiceManifest(path)
	return manifest, err
}

func loadServiceManifest(path string) ([]byte, ServiceManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, ServiceManifest{}, err
	}
	var manifest ServiceManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, ServiceManifest{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return data, manifest, nil
}

func ReadService(path string) (ServiceManifest, error) {
	data, manifest, err := loadServiceManifest(path)
	if err != nil {
		return ServiceManifest{}, err
	}
	if err := repocontract.ValidateCredentialDescriptorUniqueness(data, path); err != nil {
		return ServiceManifest{}, fmt.Errorf("validate credentials in %s: %w", path, err)
	}
	if manifest.Lifecycle.Health == nil && manifest.Health != nil {
		manifest.Lifecycle.Health = manifest.Health
	}
	if manifest.CLI != nil {
		manifest.CLI.applyDefaults()
		if err := manifest.CLI.Validate(); err != nil {
			return ServiceManifest{}, fmt.Errorf("validate cli in %s: %w", path, err)
		}
	}
	if err := hostreqspec.ValidateDeclarations(hostreqspec.KindTool, manifest.HostTools); err != nil {
		return ServiceManifest{}, fmt.Errorf("validate hostTools in %s: %w", path, err)
	}
	if err := hostreqspec.ValidateDeclarations(hostreqspec.KindSafeguard, manifest.HostSafeguards); err != nil {
		return ServiceManifest{}, fmt.Errorf("validate hostSafeguards in %s: %w", path, err)
	}
	for _, capability := range manifest.Capabilities {
		if err := capability.Validate(); err != nil {
			return ServiceManifest{}, fmt.Errorf("validate operator capability %q: %w", capability.CapabilityID, err)
		}
	}
	if err := manifest.Dependencies.Validate(); err != nil {
		return ServiceManifest{}, fmt.Errorf("validate dependencies in %s: %w", path, err)
	}
	if manifest.TrustSigning != nil {
		if err := manifest.TrustSigning.Validate(manifest.Dependencies); err != nil {
			return ServiceManifest{}, fmt.Errorf("validate trust_signing in %s: %w", path, err)
		}
	}
	if manifest.Authentication != nil {
		if err := manifest.Authentication.Validate(); err != nil {
			return ServiceManifest{}, fmt.Errorf("validate authentication in %s: %w", path, err)
		}
		if manifest.Authentication.RequiresAuthenticator {
			dependency, ok := manifest.Dependencies.Scenarios["scenario-authenticator"]
			if !ok || !dependency.Enabled {
				return ServiceManifest{}, fmt.Errorf("validate authentication in %s: requires enabled scenario-authenticator dependency", path)
			}
		}
	}
	if err := manifest.ValidateProfiles(); err != nil {
		return ServiceManifest{}, fmt.Errorf("validate profiles in %s: %w", path, err)
	}

	return manifest, nil
}

// ValidateManifestPorts checks whether the manifest's declared ports sit
// inside the canonical bands and outside the host OS's live ephemeral range.
// Intended to be called from code paths that are about to allocate a port
// (Start), not from observation paths (Stop, List, Status).
//
// The check honors the VROOLI_PORT_VALIDATION=off env var escape hatch.
func ValidateManifestPorts(servicePath string, ports map[string]Port) error {
	return validateManifestPorts(servicePath, ports)
}

func (manifest ServiceManifest) CLIEnabled() bool {
	return manifest.CLI != nil && manifest.CLI.Enabled
}

func (manifest ServiceManifest) CLICommand() string {
	if manifest.CLI == nil {
		return ""
	}
	return strings.TrimSpace(manifest.CLI.Command)
}

const validationParameterA = 2

func ResolveScenarioPath(root, name string, env SandboxEnv) (string, bool) {
	defaultPath := scenarioRootPath(root, name)
	if !env.Enabled() || !ScenarioInScope(root, name, env.Scope) {
		return defaultPath, false
	}

	mergedPath := filepath.Clean(ResolveMergedPath(root, name, env.Scope, env.Merged))
	mergedServicePath := filepath.Join(mergedPath, filepath.FromSlash(defaultScenarioServiceRelPath))
	if info, err := os.Stat(mergedPath); err == nil && info.IsDir() {
		if _, err := os.Stat(mergedServicePath); err == nil {
			return mergedPath, true
		}
	}
	if _, err := os.Stat(mergedServicePath); err == nil {
		return mergedPath, true
	}

	return defaultPath, false
}

func ScenarioInScope(root, name, scope string) bool {
	scope = normalizeSandboxScope(scope)
	if contractPaths.IsFullRepoScope(root, scope) {
		return true
	}

	scenarioDir := strings.Trim(strings.TrimSpace(filepath.ToSlash(contractPaths.ScenarioDirName(root))), "/")
	if scope == scenarioDir {
		return true
	}

	prefix := strings.Trim(strings.TrimSpace(filepath.ToSlash(contractPaths.ScenarioScopePrefix(root))), "/")
	if prefix == "" {
		prefix = scenarioDir
	}
	if !strings.HasPrefix(scope, prefix+"/") {
		return false
	}

	scopedName := strings.TrimPrefix(scope, prefix+"/")
	scopedName = strings.SplitN(scopedName, "/", validationParameterA)[0]
	return name == scopedName
}

func ResolveMergedPath(root, name, scope, merged string) string {
	scope = normalizeSandboxScope(scope)
	merged = filepath.Clean(merged)
	scenarioRel := filepath.ToSlash(filepath.Join(contractPaths.ScenarioDirName(root), name))

	if contractPaths.IsFullRepoScope(root, scope) {
		return filepath.Join(merged, filepath.FromSlash(scenarioRel))
	}

	if scenarioRel == scope {
		return merged
	}

	if strings.HasPrefix(scenarioRel, scope+"/") {
		relative := strings.TrimPrefix(scenarioRel, scope+"/")
		return filepath.Join(merged, filepath.FromSlash(relative))
	}

	return filepath.Join(merged, filepath.FromSlash(scenarioRel))
}
