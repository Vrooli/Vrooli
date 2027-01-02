package deployment

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/portspec"
	scenariomodel "github.com/vrooli/vrooli/internal/scenario"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/scenarios/scenario-dependency-analyzer/api/internal/config"
	types "github.com/vrooli/vrooli/scenarios/scenario-dependency-analyzer/api/internal/types"
	runtimeManifest "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
)

// BuildBundleManifest generates a manifest of all files and dependencies needed
// to package the scenario for deployment.
func BuildBundleManifest(scenarioName, scenarioPath string, generatedAt time.Time, nodes []types.DeploymentDependencyNode, cfg *types.Manifest) types.BundleManifest {
	return buildBundleManifest(scenarioName, scenarioPath, generatedAt, nodes, cfg, nodeChildren)
}

// BuildFreshBundleManifest reads the current declaration graph once per owner.
// A bundle query does not need aggregate diagnostics or a persisted report.
func BuildFreshBundleManifest(ctx context.Context, scenarioName, scenarioPath, scenariosDir string, cfg *types.Manifest) (*types.BundleManifest, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	graph := &bundleDependencyGraph{ctx: ctx, children: make(map[string][]types.DeploymentDependencyNode)}
	visited := map[string]struct{}{config.NormalizeName(scenarioName): {}}
	nodes := BuildDependencyNodeListWithOptions(scenariosDir, scenarioName, cfg, visited, DependencyBuildOptions{bundleGraph: graph})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	manifest := buildBundleManifest(scenarioName, scenarioPath, time.Now().UTC(), nodes, cfg, graph.childrenOf)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &manifest, nil
}

type bundleChildren func(types.DeploymentDependencyNode) []types.DeploymentDependencyNode

func nodeChildren(node types.DeploymentDependencyNode) []types.DeploymentDependencyNode {
	return node.Children
}

func buildBundleManifest(scenarioName, scenarioPath string, generatedAt time.Time, nodes []types.DeploymentDependencyNode, cfg *types.Manifest, children bundleChildren) types.BundleManifest {
	skeleton := buildDesktopBundleSkeletonWithChildren(scenarioName, scenarioPath, cfg, nodes, children)
	manifest := types.BundleManifest{
		Scenario:     scenarioName,
		GeneratedAt:  generatedAt,
		Files:        discoverBundleFilesWithChildren(scenarioName, scenarioPath, cfg, nodes, children),
		Dependencies: flattenBundleDependencies(nodes),
		Skeleton:     skeleton,
	}
	manifest.Dependencies = includeDeclaredResources(manifest.Dependencies, cfg)
	return manifest
}

// discoverBundleFiles derives package inputs from the declared component graph.
func discoverBundleFiles(scenarioName, scenarioPath string, cfg *types.Manifest, nested ...[]types.DeploymentDependencyNode) []types.BundleFileEntry {
	var nodes []types.DeploymentDependencyNode
	if len(nested) > 0 {
		nodes = nested[0]
	}
	return discoverBundleFilesWithChildren(scenarioName, scenarioPath, cfg, nodes, nodeChildren)
}

func discoverBundleFilesWithChildren(scenarioName, scenarioPath string, cfg *types.Manifest, nodes []types.DeploymentDependencyNode, children bundleChildren) []types.BundleFileEntry {
	entries := make([]types.BundleFileEntry, 0)

	// Always include service config
	serviceConfigPath := filepath.Join(".vrooli", "service.json")
	configAbsolute := filepath.Join(scenarioPath, serviceConfigPath)
	_, configErr := os.Stat(configAbsolute)
	entries = append(entries, types.BundleFileEntry{
		Path:   filepath.ToSlash(serviceConfigPath),
		Type:   "service-config",
		Exists: configErr == nil,
	})

	cfg = desktopBundleProfile(cfg)
	if cfg == nil {
		return entries
	}
	names := make([]string, 0, len(cfg.Components))
	for name := range cfg.Components {
		names = append(names, name)
	}
	sort.Strings(names)
	seenSources := map[string]struct{}{}
	for _, name := range names {
		component := cfg.Components[name]
		if dir := filepath.ToSlash(strings.TrimSpace(component.Build.Dir)); dir != "" {
			if _, seen := seenSources[dir]; !seen {
				_, statErr := os.Stat(filepath.Join(scenarioPath, filepath.FromSlash(dir)))
				entries = append(entries, types.BundleFileEntry{Path: dir, Type: name + "-source", Exists: statErr == nil})
				seenSources[dir] = struct{}{}
			}
		}
		if component.Build.Reuse != "" {
			continue
		}
		output := strings.TrimSpace(component.Build.Output)
		if output == "" {
			switch component.Build.Kind {
			case "go_module":
				output = filepath.Join(component.Build.Dir, scenarioName+"-api")
			case "pnpm_vite":
				output = filepath.Join(component.Build.Dir, "dist", "index.html")
			}
		}
		if output == "" {
			continue
		}
		output = filepath.ToSlash(output)
		_, statErr := os.Stat(filepath.Join(scenarioPath, filepath.FromSlash(output)))
		entryType := name + "-artifact"
		if component.Role == "ui" {
			entryType = "ui-bundle"
		}
		entries = append(entries, types.BundleFileEntry{Path: output, Type: entryType, Exists: statErr == nil, Notes: "Declared component output"})
	}
	appendEmbeddedPeerFiles(&entries, cfg, nodes, filepath.Dir(scenarioPath), map[string]bool{}, children)

	return entries
}

func appendEmbeddedPeerFiles(entries *[]types.BundleFileEntry, cfg *types.Manifest, nodes []types.DeploymentDependencyNode, scenariosRoot string, includeUIByPeer map[string]bool, children bundleChildren) {
	if cfg == nil {
		return
	}
	peerNames := make([]string, 0, len(cfg.Dependencies.Scenarios))
	for name, dependency := range cfg.Dependencies.Scenarios {
		if dependency.BundlePolicy == "embed" || dependency.BundlePolicy == "either" {
			peerNames = append(peerNames, name)
		}
	}
	sort.Strings(peerNames)
	for _, name := range peerNames {
		dependency := cfg.Dependencies.Scenarios[name]
		if hasUI, duplicate := includeUIByPeer[name]; duplicate {
			if dependency.IncludeUI && !hasUI {
				if node, ok := findDirectScenarioNode(nodes, name); ok && node.Path != "" {
					if peerConfig, err := config.LoadServiceConfig(node.Path); err == nil {
						appendPeerUIFiles(entries, name, desktopBundleProfile(peerConfig), filepath.Join(scenariosRoot, name))
						includeUIByPeer[name] = true
					}
				}
			}
			continue
		}
		node, ok := findDirectScenarioNode(nodes, name)
		if !ok || node.Path == "" {
			if dependency.BundlePolicy == "embed" {
				path := filepath.ToSlash(filepath.Join("peers", name, ".vrooli", "service.json"))
				*entries = append(*entries, types.BundleFileEntry{Path: path, Type: "peer-service-config", Exists: false, Notes: "Required embedded peer could not be resolved"})
			}
			continue
		}
		peerConfig, err := config.LoadServiceConfig(node.Path)
		if err != nil {
			if dependency.BundlePolicy == "embed" {
				path := filepath.ToSlash(filepath.Join("peers", name, ".vrooli", "service.json"))
				*entries = append(*entries, types.BundleFileEntry{Path: path, Type: "peer-service-config", Exists: false, Notes: "Required embedded peer configuration is unavailable"})
			}
			continue
		}
		peerConfig = desktopBundleProfile(peerConfig)
		if peerConfig == nil {
			continue
		}
		includeUIByPeer[name] = dependency.IncludeUI
		localPeerRoot := filepath.Join(scenariosRoot, name)
		peerConfigPath := filepath.ToSlash(filepath.Join("peers", name, ".vrooli", "service.json"))
		_, configErr := os.Stat(filepath.Join(localPeerRoot, ".vrooli", "service.json"))
		*entries = append(*entries, types.BundleFileEntry{Path: peerConfigPath, Type: "peer-service-config", Exists: configErr == nil})
		componentNames := make([]string, 0, len(peerConfig.Components))
		for componentName := range peerConfig.Components {
			componentNames = append(componentNames, componentName)
		}
		sort.Strings(componentNames)
		for _, componentName := range componentNames {
			component := peerConfig.Components[componentName]
			if component.Role == "ui" && !dependency.IncludeUI {
				continue
			}
			if dir := strings.TrimSpace(component.Build.Dir); dir != "" {
				path := filepath.ToSlash(filepath.Join("peers", name, dir))
				_, statErr := os.Stat(filepath.Join(localPeerRoot, dir))
				*entries = append(*entries, types.BundleFileEntry{Path: path, Type: componentName + "-source", Exists: statErr == nil})
			}
			if component.Role == "ui" && component.Build.Dir != "" {
				path := filepath.ToSlash(filepath.Join("peers", name, component.Build.Dir, "dist", "index.html"))
				_, statErr := os.Stat(filepath.Join(localPeerRoot, component.Build.Dir, "dist", "index.html"))
				*entries = append(*entries, types.BundleFileEntry{Path: path, Type: "ui-bundle", Exists: statErr == nil, Notes: "Declared peer UI output"})
			}
		}
		appendEmbeddedPeerFiles(entries, peerConfig, children(node), scenariosRoot, includeUIByPeer, children)
	}
}

func appendPeerUIFiles(entries *[]types.BundleFileEntry, peerName string, peerConfig *types.Manifest, localPeerRoot string) {
	if peerConfig == nil {
		return
	}
	componentNames := make([]string, 0, len(peerConfig.Components))
	for name := range peerConfig.Components {
		componentNames = append(componentNames, name)
	}
	sort.Strings(componentNames)
	for _, componentName := range componentNames {
		component := peerConfig.Components[componentName]
		if component.Role != "ui" {
			continue
		}
		if dir := strings.TrimSpace(component.Build.Dir); dir != "" {
			path := filepath.ToSlash(filepath.Join("peers", peerName, dir))
			_, statErr := os.Stat(filepath.Join(localPeerRoot, dir))
			*entries = append(*entries, types.BundleFileEntry{Path: path, Type: componentName + "-source", Exists: statErr == nil})
		}
		if component.Build.Dir != "" {
			path := filepath.ToSlash(filepath.Join("peers", peerName, component.Build.Dir, "dist", "index.html"))
			_, statErr := os.Stat(filepath.Join(localPeerRoot, component.Build.Dir, "dist", "index.html"))
			*entries = append(*entries, types.BundleFileEntry{Path: path, Type: "ui-bundle", Exists: statErr == nil, Notes: "Declared peer UI output"})
		}
	}
}

// flattenBundleDependencies walks the entire dependency tree and returns a flat,
// deduplicated list of all resource and scenario dependencies.
func flattenBundleDependencies(nodes []types.DeploymentDependencyNode) []types.BundleDependencyEntry {
	seen := map[string]types.BundleDependencyEntry{}
	var walk func(types.DeploymentDependencyNode)
	walk = func(node types.DeploymentDependencyNode) {
		key := fmt.Sprintf("%s:%s", node.Type, node.Name)
		if _, exists := seen[key]; !exists {
			seen[key] = types.BundleDependencyEntry{
				Name:         node.Name,
				Type:         node.Type,
				ResourceType: node.ResourceType,
				TierSupport:  node.TierSupport,
				Alternatives: dedupeStrings(node.Alternatives),
			}
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	for _, node := range nodes {
		walk(node)
	}
	entries := make([]types.BundleDependencyEntry, 0, len(seen))
	for _, entry := range seen {
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Type == entries[j].Type {
			return entries[i].Name < entries[j].Name
		}
		return entries[i].Type < entries[j].Type
	})
	return entries
}

func includeDeclaredResources(entries []types.BundleDependencyEntry, cfg *types.Manifest) []types.BundleDependencyEntry {
	if cfg == nil {
		return entries
	}
	resources := config.ResolvedResourceMap(cfg)
	if len(resources) == 0 {
		return entries
	}
	seen := map[string]struct{}{}
	for _, entry := range entries {
		if entry.Type == "resource" {
			seen[fmt.Sprintf("resource:%s", entry.Name)] = struct{}{}
		}
	}
	for name, resource := range resources {
		if !(resource.Required || resource.Enabled) {
			continue
		}
		key := fmt.Sprintf("resource:%s", name)
		if _, exists := seen[key]; exists {
			continue
		}
		entries = append(entries, types.BundleDependencyEntry{
			Name:         name,
			Type:         "resource",
			ResourceType: resource.Type,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Type == entries[j].Type {
			return entries[i].Name < entries[j].Name
		}
		return entries[i].Type < entries[j].Type
	})
	return entries
}

func buildDesktopBundleSkeleton(scenarioName, scenarioPath string, cfg *types.Manifest, nodes []types.DeploymentDependencyNode) *types.DesktopBundleSkeleton {
	return buildDesktopBundleSkeletonWithChildren(scenarioName, scenarioPath, cfg, nodes, nodeChildren)
}

func buildDesktopBundleSkeletonWithChildren(scenarioName, scenarioPath string, cfg *types.Manifest, nodes []types.DeploymentDependencyNode, children bundleChildren) *types.DesktopBundleSkeleton {
	if cfg == nil {
		return nil
	}

	appName := cfg.Service.DisplayName
	if appName == "" {
		appName = cfg.Service.Name
	}
	if appName == "" {
		appName = scenarioName
	}

	// Resolve version similarly
	version := cfg.Service.Version
	if version == "" {
		version = "0.1.0"
	}

	description := cfg.Service.Description

	skeleton := &types.DesktopBundleSkeleton{
		SchemaVersion: "v0.1",
		Target:        "desktop",
		App: types.BundleSkeletonApp{
			Name:        appName,
			Version:     version,
			Description: description,
			Scenario:    scenarioName,
		},
		IPC: types.BundleSkeletonIPC{
			Mode:          "loopback-http",
			Host:          "127.0.0.1",
			Port:          0,
			AuthTokenPath: filepath.ToSlash(filepath.Join("runtime", "auth_token")),
		},
		Telemetry: types.BundleSkeletonTelemetry{
			File: filepath.ToSlash(filepath.Join("telemetry", "deployment-telemetry.jsonl")),
		},
		Ports: types.BundleSkeletonPorts{
			DefaultRange: types.BundleSkeletonPortRange{Min: 20000, Max: 24000},
		},
	}

	// Personal-local identity has no deployment-specific provider values to
	// select. Preserve that declared default in the generated runtime contract.
	// Network modes still require explicit endpoint/lease configuration.
	if profile := cfg.Authentication; profile != nil && profile.DefaultMode == "personal_local" {
		skeleton.Authentication = &runtimeManifest.AuthenticationProfile{
			Version: 1, Mode: "personal_local", Resource: profile.Resource,
			HumanSignIn: profile.HumanSignIn, Offline: true,
			PublicRoutes:    append([]string(nil), profile.PublicRoutes...),
			ProtectedRoutes: append([]string(nil), profile.ProtectedRoutes...),
		}
		if skeleton.Authentication.HumanSignIn == "" {
			skeleton.Authentication.HumanSignIn = "optional"
		}
	}
	skeleton.Swaps = deriveSwaps(nodes)
	skeleton.ProgramBindingPeers = deriveProgramBindingPeers(cfg, nodes)
	// Peer policy precedence follows the first discovery traversal, as before.
	// Only embedding needs to revisit an owner found on a discovered-only path.
	skeleton.Peers = derivePeers(cfg, nodes, children)
	if len(skeleton.ProgramBindingPeers) > 0 {
		programPeerNames := make(map[string]struct{}, len(skeleton.ProgramBindingPeers))
		for _, peer := range skeleton.ProgramBindingPeers {
			programPeerNames[peer.Scenario] = struct{}{}
		}
		filtered := skeleton.Peers[:0]
		for _, peer := range skeleton.Peers {
			if _, programPeer := programPeerNames[peer.Scenario]; !programPeer {
				filtered = append(filtered, peer)
			}
		}
		skeleton.Peers = filtered
	}
	// Root and embedded owner exports remain separate scopes.
	skeleton.Features = readOwnerFeatures(scenarioPath, "")
	skeleton.Services = buildSkeletonServices(cfg)
	skeleton.Services = embedPeerServicesWithChildren(skeleton.Services, cfg, nodes, children)

	return skeleton
}

// readOwnerFeatures projects explicit owner metadata to the owner's staged service IDs.
// A missing or malformed declaration grants no capability.
func readOwnerFeatures(scenarioPath, servicePrefix string) map[string]runtimeManifest.FeatureExport {
	featurePath := filepath.Join(scenarioPath, ".vrooli", "desktop-features.json")
	data, err := os.ReadFile(featurePath)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("cannot read owner feature declarations from %s: %v", featurePath, err)
		}
		return nil
	}
	var features map[string]runtimeManifest.FeatureExport
	if err := json.Unmarshal(data, &features); err != nil {
		log.Printf("cannot read owner feature declarations from %s: %v", featurePath, err)
		return nil
	}
	for id, feature := range features {
		feature.Service = servicePrefix + feature.Service
		features[id] = feature
	}
	return features
}

func deriveProgramBindingPeers(cfg *types.Manifest, nodes []types.DeploymentDependencyNode) []types.BundleSkeletonPeer {
	if cfg == nil {
		return nil
	}
	seen := map[string]struct{}{}
	peers := make([]types.BundleSkeletonPeer, 0)
	var walk func([]types.DeploymentDependencyNode)
	walk = func(current []types.DeploymentDependencyNode) {
		for _, node := range current {
			if node.Type == "scenario" && (node.Source == "program-binding" || node.Metadata["program_bindings"] != nil) {
				name := node.Name
				if _, ok := seen[name]; !ok {
					seen[name] = struct{}{}
					dependency := cfg.Dependencies.Scenarios[name]
					bundlePolicy := dependency.BundlePolicy
					if bundlePolicy == "" {
						bundlePolicy = "discover"
					}
					peer := types.BundleSkeletonPeer{Scenario: name, BundlePolicy: bundlePolicy, StartupPolicy: dependency.StartupPolicy, DegradedBehavior: dependency.DegradedBehavior, VersionRange: dependency.VersionRange}
					if (bundlePolicy == "embed" || bundlePolicy == "either") && node.Path != "" {
						peer.Features = readOwnerFeatures(node.Path, name+"--")
						if owner, err := config.LoadServiceConfig(node.Path); err == nil {
							peer.EmbeddedVersion = owner.Service.Version
						}
					}
					peers = append(peers, peer)
				}
			}
			walk(node.Children)
		}
	}
	walk(nodes)
	sort.Slice(peers, func(i, j int) bool { return peers[i].Scenario < peers[j].Scenario })
	return peers
}

func embedPeerServices(root []types.BundleSkeletonService, cfg *types.Manifest, nodes []types.DeploymentDependencyNode) []types.BundleSkeletonService {
	return embedPeerServicesWithChildren(root, cfg, nodes, nodeChildren)
}

func embedPeerServicesWithChildren(root []types.BundleSkeletonService, cfg *types.Manifest, nodes []types.DeploymentDependencyNode, childrenOf bundleChildren) []types.BundleSkeletonService {
	type embeddedPeer struct {
		name      string
		manifest  *types.Manifest
		includeUI bool
	}
	var peers []embeddedPeer
	peerIndexes := make(map[string]int)
	var walk func(*types.Manifest, []types.DeploymentDependencyNode)
	walk = func(parent *types.Manifest, children []types.DeploymentDependencyNode) {
		if parent == nil {
			return
		}
		names := make([]string, 0, len(parent.Dependencies.Scenarios))
		for name := range parent.Dependencies.Scenarios {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, peerName := range names {
			dependency := parent.Dependencies.Scenarios[peerName]
			if dependency.BundlePolicy != "embed" && dependency.BundlePolicy != "either" {
				continue
			}
			node, ok := findDirectScenarioNode(children, peerName)
			if !ok || node.Path == "" {
				if dependency.BundlePolicy == "embed" {
					log.Printf("cannot embed declared peer %s: dependency DAG has no scenario path", peerName)
				}
				continue
			}
			if index, found := peerIndexes[peerName]; found {
				peers[index].includeUI = peers[index].includeUI || dependency.IncludeUI
				continue
			}
			peerConfig, err := config.LoadServiceConfig(node.Path)
			if err != nil {
				if dependency.BundlePolicy == "embed" {
					log.Printf("cannot embed declared peer %s from %s: %v", peerName, node.Path, err)
				}
				continue
			}
			peerIndexes[peerName] = len(peers)
			peers = append(peers, embeddedPeer{name: peerName, manifest: peerConfig, includeUI: dependency.IncludeUI})
			walk(peerConfig, childrenOf(node))
		}
	}
	walk(cfg, nodes)
	for _, peer := range peers {
		root = append(root, prefixPeerServices(peer.name, peer.manifest, peer.includeUI)...)
	}
	return root
}

func prefixPeerServices(peerName string, peerConfig *types.Manifest, includeUI bool) []types.BundleSkeletonService {
	peerServices := buildDeclaredComponentServices(peerConfig, includeUI)
	raw, err := json.Marshal(peerServices)
	if err == nil {
		raw, err = component.ProjectServices(peerName, raw)
	}
	if err == nil {
		err = json.Unmarshal(raw, &peerServices)
	}
	if err != nil {
		// The runtime manifest gate refuses an embed peer with no services.
		// Never publish a partially projected or path-escaping service graph.
		log.Printf("cannot project embedded peer %s: %v", peerName, err)
		return nil
	}
	return peerServices
}

func findScenarioNode(nodes []types.DeploymentDependencyNode, name string) (types.DeploymentDependencyNode, bool) {
	for _, node := range nodes {
		if node.Type == "scenario" && node.Name == name {
			return node, true
		}
		if found, ok := findScenarioNode(node.Children, name); ok {
			return found, true
		}
	}
	return types.DeploymentDependencyNode{}, false
}

func findDirectScenarioNode(nodes []types.DeploymentDependencyNode, name string) (types.DeploymentDependencyNode, bool) {
	for _, node := range nodes {
		if node.Type == "scenario" && node.Name == name {
			return node, true
		}
	}
	return types.DeploymentDependencyNode{}, false
}

func peerPolicyRank(policy string) int {
	switch policy {
	case "embed":
		return 3
	case "either":
		return 2
	case "":
		return 0
	default:
		return 1
	}
}

func derivePeers(cfg *types.Manifest, nodes []types.DeploymentDependencyNode, children bundleChildren) []types.BundleSkeletonPeer {
	dependencies := make(map[string]scenariomodel.Dependency)
	versions := make(map[string]string)
	features := make(map[string]map[string]runtimeManifest.FeatureExport)
	var collect func(*types.Manifest, []types.DeploymentDependencyNode)
	seen := make(map[string]struct{})
	collect = func(parent *types.Manifest, nodes []types.DeploymentDependencyNode) {
		if parent == nil {
			return
		}
		dependencyNames := make([]string, 0, len(parent.Dependencies.Scenarios))
		for name := range parent.Dependencies.Scenarios {
			dependencyNames = append(dependencyNames, name)
		}
		sort.Strings(dependencyNames)
		for _, name := range dependencyNames {
			if name == cfg.Service.Name {
				continue
			}
			dependency := parent.Dependencies.Scenarios[name]
			if dependency.BundlePolicy != "" {
				// Services are staged if any bundled owner embeds this peer.
				// Keep the strongest policy, preserving the root's settings on ties.
				if peerPolicyRank(dependency.BundlePolicy) > peerPolicyRank(dependencies[name].BundlePolicy) {
					dependencies[name] = dependency
				}
				if node, ok := findDirectScenarioNode(nodes, name); ok && node.Path != "" {
					if peerConfig, err := config.LoadServiceConfig(node.Path); err == nil {
						versions[name] = peerConfig.Service.Version
						if dependency.BundlePolicy == "embed" || dependency.BundlePolicy == "either" {
							features[name] = readOwnerFeatures(node.Path, name+"--")
						}
					}
				}
			}
		}
		for _, node := range nodes {
			if node.Type != "scenario" || node.Path == "" {
				continue
			}
			dependency, declared := parent.Dependencies.Scenarios[node.Name]
			if !declared || (dependency.BundlePolicy != "embed" && dependency.BundlePolicy != "either") {
				// Only an embedded owner's dependency graph is part of this
				// bundle's peer surface. A discovered or policy-free owner
				// resolves its own dependencies at runtime; flattening those
				// descendants here can publish features for services that were
				// never staged into the root bundle.
				continue
			}
			if _, visited := seen[node.Name]; visited {
				continue
			}
			seen[node.Name] = struct{}{}
			peerConfig, err := config.LoadServiceConfig(node.Path)
			if err == nil {
				collect(peerConfig, children(node))
			}
		}
	}
	collect(cfg, nodes)
	names := make([]string, 0, len(dependencies))
	for name := range dependencies {
		names = append(names, name)
	}
	sort.Strings(names)
	peers := make([]types.BundleSkeletonPeer, 0, len(names))
	for _, name := range names {
		dependency := dependencies[name]
		peer := types.BundleSkeletonPeer{
			Scenario:         name,
			BundlePolicy:     dependency.BundlePolicy,
			StartupPolicy:    dependency.StartupPolicy,
			DegradedBehavior: dependency.DegradedBehavior,
			VersionRange:     dependency.VersionRange,
			EmbeddedVersion:  versions[name],
			Features:         features[name],
		}
		peers = append(peers, peer)
	}
	return peers
}

func deriveSwaps(nodes []types.DeploymentDependencyNode) []types.BundleSkeletonSwap {
	swaps := make([]types.BundleSkeletonSwap, 0)
	seen := map[string]struct{}{}
	var walk func(types.DeploymentDependencyNode)
	walk = func(node types.DeploymentDependencyNode) {
		if len(node.Alternatives) > 0 && node.Type == "resource" {
			if _, exists := seen[node.Name]; !exists {
				seen[node.Name] = struct{}{}
				swaps = append(swaps, types.BundleSkeletonSwap{
					Original:    node.Name,
					Replacement: node.Alternatives[0],
					Reason:      "Recommended bundle-safe alternative from dependency metadata",
				})
			}
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	for _, node := range nodes {
		walk(node)
	}
	sort.Slice(swaps, func(i, j int) bool {
		return swaps[i].Original < swaps[j].Original
	})
	return swaps
}

func buildSkeletonServices(cfg *types.Manifest) []types.BundleSkeletonService {
	return buildDeclaredComponentServices(cfg, true)
}

// Desktop bundles ship the same production components as a canonical live instance.
func desktopBundleProfile(cfg *types.Manifest) *types.Manifest {
	if cfg == nil || len(cfg.Profiles) == 0 {
		return cfg
	}
	instance := scenariomodel.Scenario{Slug: cfg.Service.Name, Manifest: *cfg}
	selected, err := instance.SelectProfile("live")
	if err != nil {
		log.Printf("cannot select desktop bundle profile: %v", err)
		return nil
	}
	return &selected.Manifest
}

var desktopPlatforms = []string{"darwin-x64", "linux-x64", "win-x64"}

func buildDeclaredComponentServices(cfg *types.Manifest, includeUI bool) []types.BundleSkeletonService {
	cfg = desktopBundleProfile(cfg)
	if cfg == nil {
		return []types.BundleSkeletonService{}
	}
	names := make([]string, 0, len(cfg.Components))
	for name, component := range cfg.Components {
		if includeUI || component.Role != "ui" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	portOwners := map[string]string{}
	for _, name := range names {
		if port := cfg.Components[name].Run.Port; port != "" {
			portOwners[port] = name
		}
	}

	// Auxiliary listeners (for example the browser driver's metrics port)
	// have no run.port. Allocate the declared port once on its first consumer.
	auxiliary := auxiliaryPorts(cfg, names, portOwners)
	services := make([]types.BundleSkeletonService, 0, len(names))
	for _, name := range names {
		component := cfg.Components[name]
		service := types.BundleSkeletonService{
			ID:          name,
			Type:        desktopServiceType(component.Role),
			Description: fmt.Sprintf("Declared %s component", component.Role),
			Binaries:    declaredComponentBinaries(name, component, cfg.Components),
			Build:       declaredComponentBuild(name, component),
			Env:         projectedComponentEnv(name, component, cfg.Ports, portOwners),
			DataDirs:    append([]string(nil), component.Run.DataDirs...),
			LogDir:      component.Run.LogDir,
			Critical:    ptrBool(true),
		}

		if component.Run.Port != "" {
			service.Ports = &types.BundleSkeletonServicePorts{Requested: []types.BundleSkeletonRequestedPort{{
				Name:  component.Run.Port,
				Range: desktopPortRange(cfg.Ports[component.Run.Port]),
			}}}
		}
		for _, key := range auxiliary[name] {
			if service.Ports == nil {
				service.Ports = &types.BundleSkeletonServicePorts{}
			}
			service.Ports.Requested = append(service.Ports.Requested, types.BundleSkeletonRequestedPort{Name: key, Range: desktopPortRange(cfg.Ports[key])})
		}
		projectStandaloneScripts(service.Env, cfg.Components)
		if component.Role == "ui" {
			index := desktopUIEntry(component)
			service.DistRoot = filepath.ToSlash(filepath.Dir(index))
			service.Assets = []types.BundleSkeletonAsset{{Path: index, SHA256: "pending"}}
		}
		service.Env["VROOLI_LIFECYCLE_MANAGED"] = "true"
		service.Health = declaredComponentHealth(name, component, cfg)
		service.Readiness = declaredComponentReadiness(component)
		for _, dependency := range component.Run.DependsOn {
			service.Dependencies = append(service.Dependencies, dependency.Component)
		}
		if component.Run.SupervisedBy != "" {
			service.Dependencies = append(service.Dependencies, component.Run.SupervisedBy)
		}
		service.Dependencies = dedupeStrings(service.Dependencies)
		services = append(services, service)
	}
	return services
}

func desktopServiceType(role string) string {
	switch role {
	case "api":
		return "api-binary"
	case "ui":
		return "ui-bundle"
	case "worker", "sidecar":
		return "worker"
	default:
		return "resource"
	}
}

// The standalone Vite build has a single distribution directory. A live
// lifecycle variant is not an input to the desktop build. Keep explicit
// static paths, and use the same entry for build, staging and rendering.
func desktopUIEntry(component scenariomodel.Component) string {
	output := strings.TrimSpace(component.Build.Output)
	if output == "" || strings.Contains(output, "{variant}") {
		return filepath.ToSlash(filepath.Join(component.Build.Dir, "dist", "index.html"))
	}
	return filepath.ToSlash(output)
}

func declaredComponentBuild(name string, component scenariomodel.Component) *types.BundleSkeletonBuildConfig {
	if component.Build.Reuse != "" {
		return nil
	}
	kind := ""
	switch component.Build.Kind {
	case "go_module":
		kind = "go"
	case "pnpm_vite", "node_bundle":
		kind = "npm"
	default:
		kind = component.Build.Kind
	}
	if kind == "" {
		return nil
	}
	output := filepath.ToSlash(filepath.Join("bin", component.Role, "{{platform}}", name+"{{ext}}"))
	if component.Role == "ui" {
		output = desktopUIEntry(component)
	}
	return &types.BundleSkeletonBuildConfig{
		Type:          kind,
		SourceDir:     component.Build.Dir,
		EntryPoint:    component.Build.Entry,
		OutputPattern: output,
	}
}

func auxiliaryPorts(cfg *types.Manifest, names []string, owners map[string]string) map[string][]string {
	ports := map[string][]string{}
	// A service omitted by this bundle profile still owns its primary port.
	primary := map[string]bool{}
	for _, component := range cfg.Components {
		primary[component.Run.Port] = true
	}
	for key, port := range cfg.Ports {
		if primary[key] || port.EnvVar == "" {
			continue
		}
		token := "${" + port.EnvVar + "}"
		for _, name := range names {
			if usesPort(cfg.Components[name].Run.Env, token) {
				owners[key] = name
				ports[name] = append(ports[name], key)
				break
			}
		}
	}
	for name := range ports {
		sort.Strings(ports[name])
	}
	return ports
}

func usesPort(env map[string]string, token string) bool {
	for _, v := range env {
		if strings.Contains(v, token) {
			return true
		}
	}
	return false
}

// The standalone node build writes directly to dist. Resolve references
// to that exact declared output without rewriting unrelated variables.
func projectStandaloneScripts(env map[string]string, components map[string]scenariomodel.Component) {
	for _, sidecar := range components {
		b := sidecar.Build
		if b.Kind != "node_bundle" || !strings.Contains(b.Output, "/{variant}/") {
			continue
		}
		relative := strings.TrimPrefix(b.Output, strings.TrimSuffix(b.Dir, "/")+"/")
		source := strings.ReplaceAll(relative, "{variant}", "${VROOLI_VARIANT}")
		for k, v := range env {
			if v == source {
				env[k] = strings.ReplaceAll(relative, "/{variant}/", "/")
			}
		}
	}
}

func projectedComponentEnv(name string, component scenariomodel.Component, ports map[string]scenariomodel.Port, owners map[string]string) map[string]string {
	result := copyStringMap(component.Run.Env)
	for portName, port := range ports {
		owner, ok := owners[portName]
		if !ok || port.EnvVar == "" {
			continue
		}
		if component.Run.Port == portName {
			owner = name
		}
		placeholder := fmt.Sprintf("${%s.%s}", owner, portName)
		result[port.EnvVar] = placeholder
		for key, value := range result {
			result[key] = strings.ReplaceAll(value, "${"+port.EnvVar+"}", placeholder)
		}
	}
	return result
}

func declaredComponentBinaries(name string, component scenariomodel.Component, components map[string]scenariomodel.Component) map[string]types.BundleSkeletonServiceBinary {
	result := make(map[string]types.BundleSkeletonServiceBinary, len(desktopPlatforms))
	if component.Role == "ui" {
		entryPath := desktopUIEntry(component)
		for _, platform := range desktopPlatforms {
			result[platform] = types.BundleSkeletonServiceBinary{
				Path: entryPath,
			}
		}
		return result
	}
	for _, platform := range desktopPlatforms {
		argv := expandDesktopArgv(component.Run.Argv, platform, components)
		path := desktopComponentBinaryPath(name, component.Role, platform)
		args := []string(nil)
		if len(argv) > 0 {
			path = argv[0]
			args = append(args, argv[1:]...)
		}
		result[platform] = types.BundleSkeletonServiceBinary{
			Path: path,
			Args: args,
		}
	}
	return result
}

func expandDesktopArgv(argv []string, platform string, components map[string]scenariomodel.Component) []string {
	ext := ""
	if strings.HasPrefix(platform, "win-") {
		ext = ".exe"
	}
	result := make([]string, len(argv))
	for index, value := range argv {
		value = strings.ReplaceAll(value, "{{ext}}", ext)
		for {
			start := strings.Index(value, "{{bin.")
			if start < 0 {
				break
			}
			end := strings.Index(value[start:], "}}")
			if end < 0 {
				break
			}
			componentName := value[start+len("{{bin.") : start+end]
			target, ok := components[componentName]
			if !ok {
				break
			}
			replacement := desktopComponentBinaryPath(componentName, target.Role, platform)
			value = value[:start] + replacement + value[start+end+2:]
		}
		result[index] = value
	}
	return result
}

func desktopComponentBinaryPath(name, role, platform string) string {
	ext := ""
	if strings.HasPrefix(platform, "win-") {
		ext = ".exe"
	}
	return filepath.ToSlash(filepath.Join("bin", role, platform, name+ext))
}

func desktopPortRange(port scenariomodel.Port) types.BundleSkeletonPortRange {
	parts := strings.SplitN(strings.TrimSpace(port.Range), "-", 2)
	if len(parts) == 2 {
		minimum, minimumErr := strconv.Atoi(strings.TrimSpace(parts[0]))
		maximum, maximumErr := strconv.Atoi(strings.TrimSpace(parts[1]))
		if minimumErr == nil && maximumErr == nil && minimum > 0 && maximum >= minimum {
			return types.BundleSkeletonPortRange{Min: minimum, Max: maximum}
		}
	}
	if port.Port != nil && *port.Port > 0 {
		minimum, maximum := portspec.DesktopBandForFixedPort(port.EnvVar, "", *port.Port)
		return types.BundleSkeletonPortRange{Min: minimum, Max: maximum}
	}
	return types.BundleSkeletonPortRange{Min: 20000, Max: 24000}
}

func declaredComponentHealth(_ string, component scenariomodel.Component, cfg *types.Manifest) types.BundleSkeletonHealth {
	health := types.BundleSkeletonHealth{Type: "command", Command: []string{"true"}, Interval: 2000, Timeout: 2000, Retries: 5}
	if component.Run.Port == "" {
		return health
	}
	health = types.BundleSkeletonHealth{Type: "tcp", PortName: component.Run.Port, Interval: 2000, Timeout: 2000, Retries: 5}
	if cfg.Lifecycle.Health == nil {
		return health
	}
	envVar := cfg.Ports[component.Run.Port].EnvVar
	for _, check := range cfg.Lifecycle.Health.Checks {
		if check.Type != "http" || (envVar != "" && !strings.Contains(check.Target, "${"+envVar+"}")) {
			continue
		}
		path := desktopHealthPath(check.Target)
		health = types.BundleSkeletonHealth{Type: "http", Path: path, PortName: component.Run.Port, Interval: check.Interval, Timeout: check.Timeout, Retries: 5}
		if health.Interval == 0 {
			health.Interval = 2000
		}
		if health.Timeout == 0 {
			health.Timeout = 2000
		}
		return health
	}
	return health
}

func desktopHealthPath(target string) string {
	if parsed, err := url.Parse(target); err == nil && parsed.Path != "" {
		return parsed.Path
	}
	if marker := strings.Index(target, "}"); marker >= 0 {
		if suffix := target[marker+1:]; strings.HasPrefix(suffix, "/") {
			return suffix
		}
	}
	return "/"
}

func declaredComponentReadiness(component scenariomodel.Component) types.BundleSkeletonReadiness {
	readiness := types.BundleSkeletonReadiness{Type: "health_success", Timeout: 30000}
	if component.Run.Readiness != nil {
		readiness.Timeout = component.Run.Readiness.TimeoutMS
		if readiness.Timeout == 0 {
			readiness.Timeout = 30000
		}
		switch component.Run.Readiness.Type {
		case "port_open":
			readiness.Type = "port_open"
		case "http":
			readiness.Type = "health_success"
		}
	}
	readiness.PortName = component.Run.Port
	return readiness
}

func copyStringMap(input map[string]string) map[string]string {
	result := make(map[string]string, len(input)+1)
	for key, value := range input {
		result[key] = value
	}
	return result
}

func ptrBool(v bool) *bool {
	return &v
}
