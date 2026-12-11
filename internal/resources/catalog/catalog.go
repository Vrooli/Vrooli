package catalog

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/repocontractmeta"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/scenario"
)

const ResourceConfigPath = repocontractmeta.ServiceManifestPathname

type ConfigEntry struct {
	Enabled     bool   `json:"enabled,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Description string `json:"description,omitempty"`
}

type Resource struct {
	Name                        string               `json:"name"`
	Path                        string               `json:"path"`
	Exists                      bool                 `json:"exists"`
	Registered                  bool                 `json:"registered"`
	Enabled                     bool                 `json:"enabled"`
	Required                    bool                 `json:"required"`
	DeclaresCLI                 bool                 `json:"declares_cli"`
	CLIInstalled                bool                 `json:"cli_installed"`
	CLIStateReason              string               `json:"cli_state_reason,omitempty"`
	Config                      ConfigEntry          `json:"config"`
	ControlMode                 string               `json:"control_mode,omitempty"`
	Driver                      string               `json:"driver,omitempty"`
	ManifestPath                string               `json:"manifest_path,omitempty"`
	DisabledDependencyConsumers []DependencyConsumer `json:"disabled_dependency_consumers,omitempty"`
}

// DependencyConsumer identifies a scenario declaration that names a
// resource the operator has explicitly disabled. It is exposed so status
// callers can explain why a dependency was not started.
type DependencyConsumer struct {
	Scenario      string `json:"scenario"`
	StartupPolicy string `json:"startup_policy"`
}

type DiscoverOptions struct {
	DeprecatedNames map[string]struct{}
	ResolveCLIPath  func(name string) (string, bool)
}

type Service struct {
	Root  string
	state *operatorstate.Document
}

func New(root string) *Service {
	return &Service{Root: filepath.Clean(root)}
}

// NewWithState resolves resource defaults and consumers against the caller's
// already-loaded operator snapshot.
func NewWithState(root string, state operatorstate.Document) *Service {
	return &Service{Root: filepath.Clean(root), state: &state}
}

type scenarioResourceDeclaration struct {
	name       string
	dependency scenario.Dependency
}

type scenarioResourceInventory struct {
	byResource map[string][]scenarioResourceDeclaration
	failures   []scenario.Failure
}

func (s *Service) Discover(opts DiscoverOptions) ([]Resource, error) {
	report, err := s.DiscoverReport(opts)
	if err != nil {
		return nil, err
	}
	if len(report.Failures) > 0 {
		failure := report.Failures[0]
		return nil, fmt.Errorf("load resource %s: %s", failure.Name, failure.Error)
	}
	return report.Items, nil
}

func (s *Service) DiscoverReport(opts DiscoverOptions) (scenario.Report[Resource], error) {
	declarations := s.scenarioResourceInventory()
	configEntries, err := s.readConfigEntries(nil, declarations)
	if err != nil {
		return scenario.Report[Resource]{}, err
	}

	manifestNames, err := s.ManifestNames()
	if err != nil {
		return scenario.Report[Resource]{}, err
	}

	namesMap := make(map[string]struct{}, len(manifestNames))
	for _, name := range manifestNames {
		namesMap[name] = struct{}{}
	}

	names := make([]string, 0, len(namesMap))
	for name := range namesMap {
		if _, hidden := opts.DeprecatedNames[name]; hidden {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)

	report := scenario.Report[Resource]{
		Items:    make([]Resource, 0, len(names)),
		Failures: append([]scenario.Failure(nil), declarations.failures...),
	}
	for _, name := range names {
		configEntry, registered := configEntries[name]
		path := filepath.Join(s.Root, "resources", name)
		_, statErr := os.Stat(path)
		exists := statErr == nil
		cliPath := ""
		hasCLI := false
		if opts.ResolveCLIPath != nil {
			cliPath, hasCLI = opts.ResolveCLIPath(name)
		}
		manifestPath := manifestpkg.DefaultPath(s.Root, name)
		manifest := manifestpkg.ResourceManifest{}
		hasManifest := false
		if _, err := os.Stat(manifestPath); err == nil {
			loaded, err := manifestpkg.Load(manifestPath)
			if err != nil {
				report.Failures = append(report.Failures, scenario.Failure{
					Kind:  "resource",
					Name:  name,
					Path:  manifestPath,
					Stage: "load_manifest",
					Error: err.Error(),
				})
				continue
			}
			manifest = loaded
			hasManifest = true
		}

		item := Resource{
			Name:           name,
			Path:           path,
			Exists:         exists,
			Registered:     registered,
			Enabled:        configEntry.Enabled,
			Required:       configEntry.Required,
			DeclaresCLI:    hasManifest && manifest.CLI != nil && manifest.CLI.Enabled,
			CLIInstalled:   hasCLI && cliPath != "",
			CLIStateReason: censusReason(registered, configEntry.Enabled, hasManifest && manifest.CLI != nil && manifest.CLI.Enabled, hasCLI && cliPath != ""),
			Config:         configEntry,
		}
		if hasManifest {
			item.Driver = manifest.Driver
			item.ManifestPath = manifestPath
			item.ControlMode = "manifest-native"
		}
		item.DisabledDependencyConsumers = declarations.disabledConsumers(name, configEntries)
		report.Items = append(report.Items, item)
	}

	return report, nil
}

func (s *Service) DiscoverOne(name string, opts DiscoverOptions) (*Resource, error) {
	declarations := s.scenarioResourceInventory()
	configEntries, err := s.readConfigEntries(nil, declarations)
	if err != nil {
		return nil, err
	}
	if _, hidden := opts.DeprecatedNames[name]; hidden {
		return nil, nil
	}
	path := filepath.Join(s.Root, "resources", name)
	_, statErr := os.Stat(path)
	exists := statErr == nil
	manifestPath := manifestpkg.DefaultPath(s.Root, name)
	_, manifestErr := os.Stat(manifestPath)
	if os.IsNotExist(statErr) && os.IsNotExist(manifestErr) {
		return nil, nil
	}
	configEntry, registered := configEntries[name]
	cliPath := ""
	hasCLI := false
	if opts.ResolveCLIPath != nil {
		cliPath, hasCLI = opts.ResolveCLIPath(name)
	}
	item := &Resource{
		Name:         name,
		Path:         path,
		Exists:       exists,
		Registered:   registered,
		Enabled:      configEntry.Enabled,
		Required:     configEntry.Required,
		DeclaresCLI:  false,
		CLIInstalled: hasCLI && cliPath != "",
		Config:       configEntry,
	}
	if manifestErr == nil {
		manifest, err := manifestpkg.Load(manifestPath)
		if err != nil {
			return nil, err
		}
		item.Driver = manifest.Driver
		item.DeclaresCLI = manifest.CLI != nil && manifest.CLI.Enabled
		item.CLIStateReason = censusReason(registered, configEntry.Enabled, item.DeclaresCLI, item.CLIInstalled)
		item.ManifestPath = manifestPath
		item.ControlMode = "manifest-native"
	}
	item.DisabledDependencyConsumers = declarations.disabledConsumers(name, configEntries)
	return item, nil
}

func (s *Service) ReadConfigEntries() (map[string]ConfigEntry, error) {
	return s.readConfigEntries(nil, s.scenarioResourceInventory())
}

// ReadConfigEntriesWithState uses the caller's already-loaded operator state
// while resolving project and scenario resource defaults.
func (s *Service) ReadConfigEntriesWithState(state operatorstate.Document) (map[string]ConfigEntry, error) {
	return s.readConfigEntries(&state, s.scenarioResourceInventory())
}

func (s *Service) readConfigEntries(state *operatorstate.Document, declarations scenarioResourceInventory) (map[string]ConfigEntry, error) {
	configPath := filepath.Join(s.Root, filepath.FromSlash(ResourceConfigPath))
	manifest, err := scenario.LoadServiceManifest(configPath)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}

	entries := make(map[string]ConfigEntry, len(manifest.Dependencies.Resources))
	for name, dependency := range manifest.Dependencies.Resources {
		entries[name] = ConfigEntry{
			Enabled:     dependency.Enabled,
			Required:    dependency.Required,
			Description: dependency.Description,
		}
	}
	// A scenario declaration supplies the default enablement when the project
	// has no entry for that resource. An explicit project entry remains the
	// authority, including enabled=false.
	for name, dependencies := range declarations.byResource {
		if _, declaredByProject := entries[name]; declaredByProject {
			continue
		}
		for _, declaration := range dependencies {
			dependency := declaration.dependency
			if !dependency.Enabled {
				continue
			}
			entries[name] = ConfigEntry{Enabled: true, Required: dependency.Required, Description: dependency.Description}
		}
	}

	// The project manifest supplies defaults. Per-install operator choices are
	// authoritative once present, so resource enable/disable changes are
	// visible to every catalog consumer, including `vrooli resource status`.
	if state == nil {
		if s.state != nil {
			state = s.state
		} else {
			loaded, err := operatorstate.New(operatorstate.Config{RepoRoot: s.Root}).Effective(context.Background())
			if err != nil {
				return nil, fmt.Errorf("read operator state: %w", err)
			}
			state = &loaded
		}
	}
	for name, choice := range state.Resources {
		if choice.Enabled == nil {
			continue
		}
		entry := entries[name]
		entry.Enabled = *choice.Enabled
		entries[name] = entry
	}
	return entries, nil
}

func (s *Service) scenarioResourceInventory() scenarioResourceInventory {
	inventory := scenarioResourceInventory{byResource: make(map[string][]scenarioResourceDeclaration)}
	for _, base := range []string{"scenarios", "apps"} {
		basePath := filepath.Join(s.Root, base)
		entries, err := os.ReadDir(basePath)
		if err != nil {
			if !os.IsNotExist(err) {
				inventory.failures = append(inventory.failures, scenario.Failure{
					Kind: "scenario", Name: base, Path: basePath,
					Stage: "discover_resource_dependencies", Error: err.Error(),
				})
			}
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			manifestPath := filepath.Join(basePath, entry.Name(), ".vrooli", "service.json")
			if _, err := os.Stat(manifestPath); os.IsNotExist(err) {
				continue
			} else if err != nil {
				inventory.failures = append(inventory.failures, scenario.Failure{
					Kind: "scenario", Name: entry.Name(), Path: manifestPath,
					Stage: "stat_resource_dependencies", Error: err.Error(),
				})
				continue
			}
			manifest, err := scenario.LoadServiceManifest(manifestPath)
			if err != nil {
				inventory.failures = append(inventory.failures, scenario.Failure{
					Kind: "scenario", Name: entry.Name(), Path: manifestPath,
					Stage: "load_resource_dependencies", Error: err.Error(),
				})
				continue
			}
			for name, dependency := range manifest.Dependencies.Resources {
				inventory.byResource[name] = append(inventory.byResource[name], scenarioResourceDeclaration{
					name: entry.Name(), dependency: dependency,
				})
			}
		}
	}
	return inventory
}

func (inventory scenarioResourceInventory) disabledConsumers(resourceName string, entries map[string]ConfigEntry) []DependencyConsumer {
	config, exists := entries[resourceName]
	if !exists || config.Enabled {
		return nil
	}
	consumers := make([]DependencyConsumer, 0)
	for _, declaration := range inventory.byResource[resourceName] {
		policy := declaration.dependency.NormalizedStartupPolicy()
		if policy != scenario.DependencyStartupPolicyIgnore {
			consumers = append(consumers, DependencyConsumer{Scenario: declaration.name, StartupPolicy: policy})
		}
	}
	slices.SortFunc(consumers, func(a, b DependencyConsumer) int {
		if a.Scenario != b.Scenario {
			return strings.Compare(a.Scenario, b.Scenario)
		}
		return strings.Compare(a.StartupPolicy, b.StartupPolicy)
	})
	return consumers
}

func (s *Service) FilesystemNames() ([]string, error) {
	resourceDir := filepath.Join(s.Root, "resources")
	entries, err := os.ReadDir(resourceDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)
	return names, nil
}

func (s *Service) ManifestNames() ([]string, error) {
	filesystemNames, err := s.FilesystemNames()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(filesystemNames))
	for _, name := range filesystemNames {
		manifestPath := manifestpkg.DefaultPath(s.Root, name)
		if _, err := os.Stat(manifestPath); err == nil {
			names = append(names, name)
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	return names, nil
}
