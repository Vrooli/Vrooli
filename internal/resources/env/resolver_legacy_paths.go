package env

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/buildinfo"

	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"

	runtimestorage "github.com/vrooli/vrooli/internal/resources/runtime/storage"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func isLegacyRepoDataPath(root, resourceName, source string) bool {
	normalized := filepath.ToSlash(strings.TrimSpace(source))
	if normalized == "" {
		return false
	}
	resourceName = strings.Trim(strings.TrimSpace(resourceName), `/\`)
	if matchesLegacyPathPrefix(normalized, []string{
		"./data",
		"data/",
		"../data",
		"${ROOT}/data",
		"${" + buildinfo.SourceRootFallbackEnvVar + "}/data",
		"./instances",
		"instances/",
		"${RESOURCE_ROOT}/instances",
	}) {
		return true
	}
	if resourceName != "" && matchesLegacyPathPrefix(normalized, []string{
		"resources/" + resourceName + "/instances",
		"${ROOT}/resources/" + resourceName + "/instances",
		"${" + buildinfo.SourceRootFallbackEnvVar + "}/resources/" + resourceName + "/instances",
	}) {
		return true
	}
	if strings.TrimSpace(root) == "" {
		return false
	}
	cleanSource := filepath.Clean(source)
	for _, legacyRoot := range []string{
		filepath.Join(root, "data"),
		filepath.Join(root, "resources", resourceName, "instances"),
	} {
		if strings.TrimSpace(legacyRoot) == "" {
			continue
		}
		rel, err := filepath.Rel(filepath.Clean(legacyRoot), cleanSource)
		if err != nil {
			continue
		}
		if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
			return true
		}
	}
	return false
}

// matchesLegacyPathPrefix separates exact legacy-root membership from the
// descendant prefix check: the exact half is slices.Contains, while the prefix
// half intentionally keeps its trailing-separator boundary.
func matchesLegacyPathPrefix(value string, prefixes []string) bool {
	if slices.Contains(prefixes, value) {
		return true
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(value, prefix+"/") {
			return true
		}
	}
	return false
}

func ValidateScenario(root, home, scenarioName string, manifest scenario.ServiceManifest) (ScenarioResolution, []string, error) {
	// Validation resolves against the canonical (live) namespace.
	resolution, err := ResolveScenario(root, home, scenarioName, "", manifest)
	if err != nil {
		return ScenarioResolution{}, nil, err
	}
	issues := []string{}
	for key := range manifest.Environment {
		if _, exists := resolution.Values[key]; exists {
			issues = append(issues, fmt.Sprintf("scenario environment key %s overrides a resource-provided value", key))
		}
	}
	return resolution, issues, nil
}

func loadHostPorts(root string, resourceManifest manifestpkg.ResourceManifest) (map[string]int, error) {
	hostPorts := map[string]int{}
	for _, port := range resourceManifest.Ports {
		if strings.TrimSpace(port.Name) == "" {
			continue
		}
		hostPort := port.Host
		if hostPort <= 0 {
			hostPort = port.Container
		}
		if hostPort > 0 {
			hostPorts[strings.TrimSpace(port.Name)] = hostPort
		}
	}

	return hostPorts, nil
}

// LoadResourcePorts reads the host port authority from resource manifests.
// This lookup keeps resource.json as the single production source of truth.
func LoadResourcePorts(root string) (map[string]int, error) {
	resourcesRoot := filepath.Join(root, "resources")
	entries, err := os.ReadDir(resourcesRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]int{}, nil
		}
		return nil, fmt.Errorf("read resources directory: %w", err)
	}
	ports := map[string]int{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		manifestPath := filepath.Join(resourcesRoot, entry.Name(), "resource.json")
		if _, err := os.Stat(manifestPath); os.IsNotExist(err) {
			// Resource discovery intentionally ignores manifest-less directories.
			// Keep port allocation aligned with that contract so resource-local
			// prototypes and documentation cannot make unrelated scenarios fail
			// during lifecycle startup.
			continue
		} else if err != nil {
			return nil, fmt.Errorf("inspect resource %s manifest for port allocation: %w", entry.Name(), err)
		}
		manifest, err := manifestpkg.LoadPortProjection(manifestPath, entry.Name())
		if err != nil {
			return nil, fmt.Errorf("load resource %s port reservation: %w", entry.Name(), err)
		}
		primary := false

		for _, port := range manifest.Ports {
			hostPort := port.Host
			if hostPort <= 0 {
				hostPort = port.Container
			}
			if hostPort > 0 {
				key := manifest.Name + "/" + port.Name
				if !primary {
					key = manifest.Name
					primary = true
				}
				ports[key] = hostPort
			}
		}
	}
	return ports, nil
}

func LoadPortRegistry(root string) (PortRegistry, error) {
	path := filepath.Join(root, filepath.FromSlash(testPortRegistryPath))
	data, err := os.ReadFile(path)
	if err != nil {
		return PortRegistry{}, fmt.Errorf("read %s: %w", path, err)
	}

	var registry PortRegistry
	if err := json.Unmarshal(data, &registry); err != nil {
		return PortRegistry{}, fmt.Errorf("parse %s: %w", path, err)
	}
	if registry.ResourcePorts == nil {
		registry.ResourcePorts = map[string]int{}
	}
	if registry.ReservedRanges == nil {
		registry.ReservedRanges = map[string]string{}
	}
	return registry, nil
}

func applyFallbackDefaults(resourceName string, values map[string]string, hostPorts map[string]int) {
	switch resourceName {
	case "postgres":
		if strings.TrimSpace(values["POSTGRES_HOST"]) == "" {
			values["POSTGRES_HOST"] = resolverLocalhost
		}
		if strings.TrimSpace(values["POSTGRES_SSLMODE"]) == "" {
			values["POSTGRES_SSLMODE"] = "disable"
		}
		if strings.TrimSpace(values["POSTGRES_PORT"]) == "" {
			if port, ok := hostPorts["postgresql"]; ok {
				values["POSTGRES_PORT"] = strconv.Itoa(port)
			}
		}
	case "redis":
		if strings.TrimSpace(values["REDIS_HOST"]) == "" {
			values["REDIS_HOST"] = resolverLocalhost
		}
	case "qdrant":
		if strings.TrimSpace(values["QDRANT_HOST"]) == "" {
			values["QDRANT_HOST"] = resolverLocalhost
		}
	case "ollama":
		if strings.TrimSpace(values["OLLAMA_HOST"]) == "" {
			values["OLLAMA_HOST"] = resolverLocalhost
		}
	}
}

func applyDependencyOverrides(resourceName string, opts ResolveOptions, values map[string]string) error {
	if resourceName != "postgres" {
		return nil
	}
	dbName := ""
	if len(opts.Dependency.Config) > 0 {
		var config map[string]json.RawMessage
		if err := json.Unmarshal(opts.Dependency.Config, &config); err != nil {
			return fmt.Errorf("decode dependency config: %w", err)
		}
		if rawDatabase, ok := config["database"]; ok {
			if err := json.Unmarshal(rawDatabase, &dbName); err != nil {
				return fmt.Errorf("decode dependency config.database: %w", err)
			}
			dbName = strings.TrimSpace(dbName)
		}
	}
	if dbName == "" && strings.TrimSpace(opts.ScenarioName) != "" {
		// SSOT: live ⇒ "vrooli_<scenario>" (unchanged); shadow ⇒
		// "vrooli_<scenario>_<variant>" so a shadow never writes live's database.
		dbName = scenarioruntime.InstanceKey{
			Scenario: opts.ScenarioName,
			Variant:  opts.Variant,
		}.Namespace().PostgresDB
	}
	if dbName != "" {
		values["POSTGRES_DB"] = dbName
	}
	return nil
}

func expandTemplateWithContext(value string, env map[string]string, extra map[string]string) string {
	expanded := value
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		expanded = strings.ReplaceAll(expanded, "${"+key+"}", env[key])
		expanded = strings.ReplaceAll(expanded, "$"+key, env[key])
	}
	extraKeys := make([]string, 0, len(extra))
	for key := range extra {
		if _, exists := env[key]; exists {
			continue
		}
		extraKeys = append(extraKeys, key)
	}
	slices.Sort(extraKeys)
	for _, key := range extraKeys {
		expanded = strings.ReplaceAll(expanded, "${"+key+"}", extra[key])
		expanded = strings.ReplaceAll(expanded, "$"+key, extra[key])
	}
	return expanded
}

func buildTemplateContext(root, home, resourceName string) map[string]string {
	dataRoot := strings.TrimSpace(os.Getenv("VROOLI_DATA"))
	if dataRoot == "" && home != "" {
		// Resource-env output var: the data root name comes from the runtime_home
		// authority, not a hard-coded literal.
		if resolved, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyData); err == nil {
			dataRoot = resolved
		}
	}

	context := map[string]string{
		"ROOT": filepath.Clean(root),
	}
	if home != "" {
		context["HOME"] = home
		if processes, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyProcesses); err == nil {
			context["RESOURCE_PROCESS_DIR"] = filepath.Join(processes, "resources", resourceName)
		}
	}
	if dataRoot != "" {
		context["VROOLI_DATA"] = dataRoot
	}
	if root != "" {
		context[buildinfo.SourceRootFallbackEnvVar] = filepath.Clean(root)
		context["RESOURCE_ROOT"] = filepath.Join(filepath.Clean(root), "resources", resourceName)
	}
	if paths, err := resolveResourceStoragePaths(home, resourceName); err == nil {
		context["RESOURCE_CONFIG_DIR"] = paths.ConfigDir
		context["RESOURCE_DATA_DIR"] = paths.DataDir
		context["RESOURCE_CREDENTIAL_DIR"] = paths.CredentialDir
		context["RESOURCE_CACHE_DIR"] = paths.CacheDir
		context["RESOURCE_LOGS_DIR"] = paths.LogsDir
		context["RESOURCE_STATE_DIR"] = paths.StateDir
	}
	return context
}

func resolveResourceStoragePaths(home, resourceName string) (runtimestorage.Paths, error) {
	cfg := runtimestorage.ResolverConfig{AppID: "vrooli"}
	if strings.TrimSpace(home) != "" {
		cfg.UserHomeDir = func() (string, error) { return home, nil }
		cfg.UserConfigDir = func() (string, error) { return filepath.Join(home, ".config"), nil }
		cfg.UserCacheDir = func() (string, error) { return filepath.Join(home, ".cache"), nil }
	}
	resolver, err := runtimestorage.NewResolver(cfg)
	if err != nil {
		return runtimestorage.Paths{}, err
	}
	return resolver.Resolve(runtimestorage.Options{ResourceID: resourceName})
}

func defaultPortLabel(port manifestpkg.ResourcePort) string {
	if strings.TrimSpace(port.Name) != "" {
		return port.Name
	}
	if port.Container > 0 {
		return strconv.Itoa(port.Container)
	}
	return "unnamed"
}

func mapsContainsKey(m map[string]manifestpkg.ResourceDerivedTemplate, key string) bool {
	_, ok := m[key]
	return ok
}

func isKnownTemplateContextVariable(root, resourceName, key string) bool {
	switch key {
	case "HOME", "ROOT", buildinfo.SourceRootFallbackEnvVar, "VROOLI_DATA", "RESOURCE_ROOT",
		"RESOURCE_CONFIG_DIR", "RESOURCE_DATA_DIR", "RESOURCE_CREDENTIAL_DIR", "RESOURCE_CACHE_DIR", "RESOURCE_LOGS_DIR", "RESOURCE_STATE_DIR", "RESOURCE_PROCESS_DIR":
		return true
	default:
		_, ok := buildTemplateContext(root, "", resourceName)[key]
		return ok
	}
}
