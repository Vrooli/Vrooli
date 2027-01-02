package providers

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"sort"

	"github.com/vrooli/vrooli/packages/artifactledger"

	"storage-manager/internal/cleanup"
)

type Registry struct {
	byID map[string]cleanup.Provider
}

func NewRegistry(providers ...cleanup.Provider) (*Registry, error) {
	registry := &Registry{byID: make(map[string]cleanup.Provider, len(providers))}
	for _, provider := range providers {
		if err := registry.Register(provider); err != nil {
			return nil, err
		}
	}
	return registry, nil
}

func (r *Registry) Register(provider cleanup.Provider) error {
	if r == nil {
		return fmt.Errorf("provider registry is nil")
	}
	if err := cleanup.ValidateProvider(provider); err != nil {
		return err
	}
	meta := provider.Metadata()
	if _, exists := r.byID[meta.ID]; exists {
		return fmt.Errorf("provider %q already registered", meta.ID)
	}
	r.byID[meta.ID] = provider
	return nil
}

func (r *Registry) Get(id string) (cleanup.Provider, bool) {
	if r == nil {
		return nil, false
	}
	provider, ok := r.byID[id]
	return provider, ok
}

func (r *Registry) List() []cleanup.ProviderMetadata {
	if r == nil {
		return nil
	}
	ids := make([]string, 0, len(r.byID))
	for id := range r.byID {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	out := make([]cleanup.ProviderMetadata, 0, len(ids))
	for _, id := range ids {
		out = append(out, r.byID[id].Metadata())
	}
	return out
}

func ConservativeBuiltIns(deps BuiltInDeps) ([]cleanup.Provider, error) {
	providers := []cleanup.Provider{
		NewUndeclaredWorkloadProvider(deps.ProcessRunner, UndeclaredWorkloadProviderConfig{HistoricalNames: map[string]string{"airbyte-abctl-control-plane": "agent-experiments/airbyte-abctl-control-plane absent manifest"}, Posture: "vrooli_only"}),
		NewScenarioBinariesProvider(deps.FileSystem, deps.ProcessLiveness, deps.Clock, ScenarioBinariesProviderConfig{Root: deps.ScenarioBinariesRoot, Ledger: deps.RemovalLedger}),
		NewTrashProvider(deps.FileSystem, deps.Clock, FileProviderConfig{
			ID:          "trash",
			Name:        "Trash",
			Roots:       deps.TrashRoots,
			Description: "Remove aged trash entries",
			// A trashed item is a unit: its payload and its metadata record
			// are deleted together or not at all.
			TopLevelEntries: true,
		}),
		NewTmpProvider(deps.FileSystem, deps.Clock, FileProviderConfig{
			ID:          "tmp",
			Name:        "Temporary files",
			Roots:       deps.TmpRoots,
			Description: "Remove aged temporary entries below configured roots",
			// A temp staging directory is a unit. Deleting the files inside it
			// individually would reclaim the bytes but leave the directory
			// behind, and would age each file separately — which can strand a
			// half-deleted fragment of an otherwise coherent directory.
			TopLevelEntries:  true,
			ProtectActive:    true,
			LeaseCheck:       "temporary",
			ActivityObserver: deps.TemporaryActivity,
		}),
		NewScratchProvider(deps.FileSystem, deps.Clock, FileProviderConfig{
			ID:          "agent-scratch",
			Name:        "Agent scratch",
			Roots:       deps.ScratchRoots,
			Description: "Remove aged entries from the repository scratch directory",
			// A plan's scratch directory is a unit, for the same reason a temp
			// staging directory is: aging its files independently can leave a
			// half-deleted fragment that is worse than either keeping or
			// removing the whole capture.
			TopLevelEntries: true,
		}),
		NewDockerProvider(deps.Docker, deps.Broker),
		NewJournalProvider(deps.Journal, deps.Broker),
		NewLogVolumeProvider(deps.FileSystem, deps.Broker),
		NewDockerUnusedVolumesProvider(deps.Docker, deps.Broker),
		NewCommandMetadataProvider(CommandProviderConfig{
			ID:                 "apt-metadata",
			Name:               "APT metadata",
			SafetyTier:         cleanup.SafetyTierConditional,
			DefaultMode:        cleanup.ProviderModeDisabled,
			DefaultApproval:    cleanup.ApprovalModeOperator,
			RequiredPrivileges: []string{"privilege-broker"},
			TestSubstitute:     "fake-process-runner",
			EstimateCommand:    cleanup.ProcessCommand{Name: "apt-cache", Args: []string{"stats"}},
			PreviewAction:      "apt-metadata-clean",
		}, deps.ProcessRunner),
	}
	if deps.HarnessResourceRoot != "" {
		providers = append(providers, NewHarnessLifecycleProvider(deps.FileSystem, deps.Clock, deps.HarnessResourceRoot))
	}
	if deps.DockerImageLedger != nil {
		providers = append(providers, NewDockerUnusedImagesProvider(deps.Docker, deps.DockerImageLedger, deps.Broker))
	}
	if deps.ModelStoreProvider != nil {
		providers = append(providers, deps.ModelStoreProvider)
	}
	providers = append(providers, OwnerScenarioProviders(deps.OwnerProviderConfigs, deps.OwnerScenarioClient)...)
	for _, cfg := range deps.GovernedRootProviders {
		providers = append(providers, NewCacheProvider(deps.FileSystem, deps.Clock, cfg))
	}
	for _, spec := range deps.GovernedRootSpecs {
		provider, err := NewSpecProvider(deps.FileSystem, deps.Clock, spec, FileProviderConfig{})
		if err != nil {
			return nil, err
		}
		providers = append(providers, provider)
	}
	// Tool-pruned roots reclaim through the owning tool's own prune command
	// rather than a file walk, registered alongside the declarative file roots
	// they complement.
	for _, cfg := range deps.ToolPruneSpecs {
		provider, err := NewToolPruneProvider(deps.FileSystem, deps.ProcessRunner, deps.Clock, cfg)
		if err != nil {
			return nil, err
		}
		providers = append(providers, provider)
	}
	// Owner-reclaimed roots delegate removal to the tool that owns them. The
	// Go build cache reclaims only this way: its owner pins every output a
	// live build holds and audits the host's go commands before deleting.
	for _, cfg := range deps.OwnerReclaimSpecs {
		provider, err := NewOwnerReclaimProvider(deps.ProcessRunner, deps.Clock, cfg)
		if err != nil {
			return nil, err
		}
		providers = append(providers, provider)
	}
	if deps.OrphanedDatabaseProvider != nil {
		providers = append(providers, deps.OrphanedDatabaseProvider)
	}
	// Non-live instance storage is only discoverable with the scenario
	// inventory and a liveness source. Without either, registering the provider
	// would put a detector in the catalog that can never prove an orphan.
	if deps.InstanceLiveness != nil && len(deps.InstanceNamespaceRoots) > 0 && len(deps.KnownScenarios) > 0 {
		providers = append(providers, NewOrphanedInstanceStorageProvider(deps.FileSystem, deps.InstanceLiveness, deps.Clock, OrphanedInstanceStorageProviderConfig{
			NamespaceRoots: deps.InstanceNamespaceRoots,
			KnownScenarios: deps.KnownScenarios,
			Quarantine:     deps.InstanceStorageQuarantine,
		}))
	}

	// Last, so that every provider with a folder of its own is known.
	covered := ownedElsewhere(providers, deps.GovernedRoots)
	for _, cfg := range deps.RuntimeHomeProviders {
		if !slices.ContainsFunc(cfg.Roots, func(root string) bool { return covered[filepath.Clean(root)] }) {
			providers = append(providers, NewRuntimeHomeProvider(deps.FileSystem, deps.Clock, cfg))
		}
	}

	excludeNestedGovernedRoots(providers, deps.GovernedRoots)

	for _, provider := range providers {
		if err := cleanup.ValidateProvider(provider); err != nil {
			return nil, err
		}
	}
	return providers, nil
}

// governedRootReporter is implemented by providers that own filesystem roots.
type governedRootReporter interface{ GovernedRoots() []string }

// governedRootExcluder is implemented by providers whose cleanup units could
// otherwise contain another owner's root.
type governedRootExcluder interface{ ExcludeGovernedRoots([]string) }

// ownedElsewhere is every folder that has an owner of its own: a root some
// provider cleans, or a declared storage location, whoever cleans that. The
// general runtime-home provider is not offered one of these a second time, so a
// folder has one owner and one set of safety rules.
func ownedElsewhere(providers []cleanup.Provider, declared []string) map[string]bool {
	owned := map[string]bool{}
	for _, root := range declared {
		owned[filepath.Clean(root)] = true
	}
	for _, provider := range providers {
		if reporter, ok := provider.(governedRootReporter); ok {
			for _, root := range reporter.GovernedRoots() {
				owned[filepath.Clean(root)] = true
			}
		}
	}
	return owned
}

// excludeNestedGovernedRoots hands every provider the full registry of governed
// roots: each provider's own roots plus the declared owner storage locations.
// The registry, not a list of names, is what says a directory belongs to
// someone else, so a newly declared root is protected from every ancestor
// provider the moment it is declared.
func excludeNestedGovernedRoots(providers []cleanup.Provider, declared []string) {
	governed := append([]string(nil), declared...)
	for _, provider := range providers {
		if reporter, ok := provider.(governedRootReporter); ok {
			governed = append(governed, reporter.GovernedRoots()...)
		}
	}
	for _, provider := range providers {
		if excluder, ok := provider.(governedRootExcluder); ok {
			excluder.ExcludeGovernedRoots(governed)
		}
	}
}

func OwnerScenarioProviders(configs []OwnerProviderConfig, client cleanup.ScenarioProviderClient) []cleanup.Provider {
	out := make([]cleanup.Provider, 0, len(configs))
	for _, cfg := range configs {
		out = append(out, NewOwnerScenarioProvider(cfg, client))
	}
	return out
}

type BuiltInDeps struct {
	TemporaryActivity     cleanup.TemporaryActivityObserver
	FileSystem            cleanup.FileSystem
	ProcessLiveness       cleanup.ProcessLiveness
	ProcessRunner         cleanup.ProcessRunner
	Docker                cleanup.DockerClient
	DockerImageLedger     imageUsageLedger
	ModelStoreProvider    cleanup.Provider
	Journal               cleanup.JournalClient
	Broker                cleanup.BrokerActionClient
	OwnerScenarioClient   cleanup.ScenarioProviderClient
	OwnerProviderConfigs  []OwnerProviderConfig
	Clock                 cleanup.Clock
	TrashRoots            []string
	TmpRoots              []string
	ScratchRoots          []string
	PlaywrightCacheRoots  []string
	ScenarioBinariesRoot  string
	RuntimeHomeProviders  []FileProviderConfig
	GovernedRootProviders []FileProviderConfig
	GovernedRootSpecs     []RootSpec
	// ToolPruneSpecs are declarative roots reclaimed by invoking the owning
	// tool's prune command through the ProcessRunner seam.
	ToolPruneSpecs []ToolPruneProviderConfig
	// OwnerReclaimSpecs are declarative roots whose owning tool plans and
	// performs reclaim under the owner-reclaim/v1 contract.
	OwnerReclaimSpecs        []OwnerReclaimProviderConfig
	OrphanedDatabaseProvider cleanup.Provider
	// GovernedRoots are absolute storage locations declared by owners (scenario,
	// resource, and control-plane storage entries). No provider may remove one
	// as part of a larger unit; see excludeNestedGovernedRoots.
	GovernedRoots []string
	// InstanceLiveness, InstanceNamespaceRoots, and KnownScenarios together
	// enable the orphaned non-live instance storage provider.
	InstanceLiveness          InstanceLiveness
	InstanceNamespaceRoots    []InstanceNamespaceRoot
	KnownScenarios            []string
	InstanceStorageQuarantine string
	HarnessResourceRoot       string
	Saturated                 func(context.Context) (bool, error)
	// RemovalLedger makes reclamations attributable. A built-in that deletes
	// install-root artifacts refuses to run without it.
	RemovalLedger *artifactledger.Ledger
}
