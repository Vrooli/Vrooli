package manifest

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/safeguards"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/tools"
)

func validateDeploymentEvidence(profile, platform string, target *ResourceDeploymentTarget) error {
	if len(target.Architectures) == 0 {
		return fmt.Errorf("deployment.profiles.%s.%s.architectures is required", profile, platform)
	}
	for _, arch := range target.Architectures {
		if !slices.Contains(AllowedDeploymentArchs, arch) {
			return fmt.Errorf("deployment.profiles.%s.%s.architectures contains invalid arch %q", profile, platform, arch)
		}
	}
	if len(target.Evidence) == 0 {
		return fmt.Errorf("deployment.profiles.%s.%s.evidence is required for %s targets", profile, platform, target.Support)
	}
	if len(target.Limitations) == 0 {
		return fmt.Errorf("deployment.profiles.%s.%s.limitations is required for %s targets", profile, platform, target.Support)
	}
	if target.Support == "supported" {
		for _, required := range []string{"manifest-validation", "artifact-checksum", "target-smoke"} {
			if !slices.Contains(target.Evidence, required) {
				return fmt.Errorf("deployment.profiles.%s.%s.supported requires %q evidence", profile, platform, required)
			}
		}
	}
	return nil
}

func validateBundledServiceArtifacts(manifest ResourceManifest, profile, platform string, architectures []string, candidate bool) error {
	if manifest.ManagedService == nil {
		return fmt.Errorf("deployment.profiles.%s.%s bundled-service requires managed_service", profile, platform)
	}
	for _, arch := range architectures {
		if candidate {
			if _, err := manifest.ManagedService.Artifact.BundleArtifactForPlatform(platform, arch); err != nil {
				return fmt.Errorf("deployment.profiles.%s.%s bundled-service artifact: %w", profile, platform, err)
			}
			continue
		}
		if _, err := manifest.ManagedService.Artifact.ForPlatform(platform, arch); err != nil {
			return fmt.Errorf("deployment.profiles.%s.%s bundled-service artifact: %w", profile, platform, err)
		}
		if _, err := manifest.ManagedService.Artifact.BundleArtifactForPlatform(platform, arch); err != nil {
			return fmt.Errorf("deployment.profiles.%s.%s bundled-service artifact: %w", profile, platform, err)
		}
	}
	return nil
}

// registeredRequirementNames provides the authoritative vocabulary for a
// resource deployment target's requires list. These names are intentionally
// sourced from the embedded catalogs rather than duplicated in a schema enum:
// the catalog is the registry that owns install and bundle semantics.
func registeredRequirementNames() (map[string]struct{}, error) {
	names := make(map[string]struct{})
	for _, catalog := range []struct {
		fs       fs.FS
		filename string
	}{
		{fs: tools.Manifests, filename: "tool.json"},
		{fs: safeguards.Manifests, filename: "safeguard.json"},
	} {
		err := fs.WalkDir(catalog.fs, ".", func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || entry.Name() != catalog.filename {
				return nil
			}
			data, readErr := fs.ReadFile(catalog.fs, path)
			if readErr != nil {
				return readErr
			}
			var item struct {
				Name string `json:"name"`
			}
			if decodeErr := json.Unmarshal(data, &item); decodeErr != nil {
				return fmt.Errorf("decode %s: %w", path, decodeErr)
			}
			name := strings.TrimSpace(item.Name)
			if name == "" {
				return fmt.Errorf("catalog manifest %s has no name", path)
			}
			if _, exists := names[name]; exists {
				return fmt.Errorf("host requirement catalog name %q is ambiguous", name)
			}
			names[name] = struct{}{}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("load host requirement catalog: %w", err)
		}
	}
	return names, nil
}

func validateTargetRequirements(profile, platform string, requirements []string, registered map[string]struct{}) error {
	seen := make(map[string]struct{}, len(requirements))
	for _, raw := range requirements {
		name := strings.TrimSpace(raw)
		if name == "" {
			return fmt.Errorf("deployment.profiles.%s.%s.requires contains an empty name", profile, platform)
		}
		if _, exists := registered[name]; !exists {
			return fmt.Errorf("deployment.profiles.%s.%s.requires names unknown registered tool or safeguard %q", profile, platform, name)
		}
		if _, duplicate := seen[name]; duplicate {
			return fmt.Errorf("deployment.profiles.%s.%s.requires contains duplicate %q", profile, platform, name)
		}
		seen[name] = struct{}{}
	}
	return nil
}

// deploymentModeAllowedForDriver encodes the archetype baseline as a feasible
// envelope, not a promise. A resource still has to supply target evidence and
// artifact/host requirements before its individual profile is accepted.
func deploymentModeAllowedForDriver(driver, mode string) bool {
	allowed := map[string][]string{
		"cloud-api":       {"bundled-client", "remote-service"},
		manifestNativeCli: {"native-host-tool", "bundled-client", "manual"},
		DriverExternalCLI: {"native-host-tool", "bundled-client", "manual"},
		"managed-service": {"bundled-service", "remote-service", "manual"},
	}
	return slices.Contains(allowed[driver], mode)
}

// validateDurableData enforces the durable_data block: only host-filesystem
// drivers may declare it, the base (if any) uses a permitted home token, and
// every entry is a relative slash path with a valid kind/format. It never reads
// the host filesystem — it validates the declaration shape only.
func validateDurableData(driver string, dd *ResourceDurableData) error {
	if dd == nil {
		return nil
	}
	switch strings.TrimSpace(driver) {
	case DriverExternalCLI, manifestNativeCli, DriverManagedService:
		// Host-filesystem-bearing drivers may declare durable host data.
	default:
		return fmt.Errorf("durable_data is only valid for host-filesystem drivers (external-cli, native-cli, managed-service), not %q", driver)
	}
	if dd.HostOnly != nil && !*dd.HostOnly {
		return fmt.Errorf("durable_data.host_only must be true (host-filesystem state only)")
	}
	if base := strings.TrimSpace(dd.Base); base != "" {
		if err := validateDurableDataBase(base); err != nil {
			return err
		}
	}
	if len(dd.Entries) == 0 {
		return fmt.Errorf("durable_data.entries must not be empty")
	}
	seenPaths := map[string]struct{}{}
	for key, entry := range dd.Entries {
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("durable_data.entries has an empty key")
		}
		field := "durable_data.entries." + key
		if err := validateDurableDataEntry(field, entry); err != nil {
			return err
		}
		clean := strings.TrimSpace(entry.Path)
		if _, dup := seenPaths[clean]; dup {
			return fmt.Errorf("%s duplicates path %q", field, clean)
		}
		seenPaths[clean] = struct{}{}
	}
	return nil
}

func validateDurableDataBase(base string) error {
	if strings.Contains(base, "\\") {
		return fmt.Errorf("durable_data.base must be slash-normalized (no backslashes): %q", base)
	}
	rest, matched := "", false
	for _, tok := range durableDataBaseTokens {
		if base == tok {
			matched = true
			break
		}
		if strings.HasPrefix(base, tok+"/") {
			rest, matched = strings.TrimPrefix(base, tok+"/"), true
			break
		}
	}
	if !matched {
		return fmt.Errorf("durable_data.base must start with $HOME, ~, or %%USERPROFILE%%: %q", base)
	}
	for _, part := range strings.Split(rest, "/") {
		if part == ".." {
			return fmt.Errorf("durable_data.base must not contain parent traversal: %q", base)
		}
	}
	return nil
}

func validateDurableDataEntry(field string, e DurableDataEntry) error {
	path := strings.TrimSpace(e.Path)
	if path == "" {
		return fmt.Errorf("%s.path must not be empty", field)
	}
	if strings.Contains(path, "\\") {
		return fmt.Errorf("%s.path must be slash-normalized (no backslashes): %q", field, path)
	}
	if strings.HasPrefix(path, "/") {
		return fmt.Errorf("%s.path must be relative to base (no leading slash): %q", field, path)
	}
	for _, part := range strings.Split(path, "/") {
		if part == ".." {
			return fmt.Errorf("%s.path must not contain parent traversal: %q", field, path)
		}
	}
	if e.Kind != DurableDataDir && e.Kind != DurableDataFile {
		return fmt.Errorf("%s.kind must be \"dir\" or \"file\": %q", field, e.Kind)
	}
	if e.Format != "" && e.Format != DurableDataSQLite && e.Format != DurableDataJSON {
		return fmt.Errorf("%s.format must be \"sqlite\" or \"json\": %q", field, e.Format)
	}
	return nil
}

func normalizeCLIConfig(cfg *scenario.CLIConfig) {
	if cfg == nil {
		return
	}
	cfg.ApplyDefaultsForManifest()
}

func validateDependencySchema(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("dependency_schema must be valid JSON: %w", err)
	}
	if len(payload) == 0 {
		return nil
	}
	if got, _ := payload["type"].(string); strings.TrimSpace(got) != "" && got != "object" {
		return fmt.Errorf("dependency_schema.type must be \"object\" when specified")
	}
	properties, ok := payload["properties"]
	if !ok {
		return nil
	}
	propertyMap, ok := properties.(map[string]any)
	if !ok {
		return fmt.Errorf("dependency_schema.properties must be an object")
	}
	baseKeys := map[string]struct{}{
		"$schema":                {},
		"$profile":               {},
		"type":                   {},
		"enabled":                {},
		"required":               {},
		"startup_policy":         {},
		"supervision_precedence": {},
		"freshness_policy":       {},
		"version":                {},
		"purpose":                {},
		"description":            {},
		"degraded_behavior":      {},
		"startup_order":          {},
		"baseUrl":                {},
		"apiKey":                 {},
		"healthCheck":            {},
		"connection":             {},
		"security":               {},
		"labels":                 {},
		"annotations":            {},
	}
	for key := range propertyMap {
		if _, exists := baseKeys[key]; exists {
			return fmt.Errorf("dependency_schema.properties[%q] duplicates a base resource dependency key", key)
		}
	}
	return nil
}

func validateOrchestration(orchestration ResourceOrchestration) error {
	if orchestration.StartupOrder < 0 ||
		orchestration.StartupTimeoutSeconds < 0 ||
		orchestration.RecoveryAttempts < 0 ||
		orchestration.RecoveryWaitSeconds < 0 ||
		orchestration.RecoveryDelaySeconds < 0 ||
		orchestration.HealthCheckRetries < 0 ||
		orchestration.HealthCheckDelaySeconds < 0 {
		return fmt.Errorf("orchestration values must be non-negative")
	}
	return nil
}

func validateEnvironmentExports(manifest ResourceManifest) error {
	exported := map[string]string{}
	for key := range manifest.EnvironmentExports.Static {
		name := strings.TrimSpace(key)
		if name == "" {
			return fmt.Errorf("environment_exports.static contains an empty key")
		}
		exported[name] = "static"
	}
	for key, portName := range manifest.EnvironmentExports.FromPorts {
		name := strings.TrimSpace(key)
		if name == "" {
			return fmt.Errorf("environment_exports.from_ports contains an empty key")
		}
		if previous, exists := exported[name]; exists {
			return fmt.Errorf("environment_exports key %q is declared multiple times (%s and from_ports)", name, previous)
		}
		if strings.TrimSpace(portName) == "" {
			return fmt.Errorf("environment_exports.from_ports[%q] must reference a port name", name)
		}
		exported[name] = "from_ports"
	}
	for _, key := range manifest.EnvironmentExports.FromRuntimeEnv {
		name := strings.TrimSpace(key)
		if name == "" {
			return fmt.Errorf("environment_exports.from_runtime_env contains an empty key")
		}
		if previous, exists := exported[name]; exists {
			return fmt.Errorf("environment_exports key %q is declared multiple times (%s and from_runtime_env)", name, previous)
		}
		exported[name] = "from_runtime_env"
	}
	for key, derived := range manifest.EnvironmentExports.Derived {
		name := strings.TrimSpace(key)
		if name == "" {
			return fmt.Errorf("environment_exports.derived contains an empty key")
		}
		if previous, exists := exported[name]; exists {
			return fmt.Errorf("environment_exports key %q is declared multiple times (%s and derived)", name, previous)
		}
		if strings.TrimSpace(derived.Template) == "" {
			return fmt.Errorf("environment_exports.derived[%q].template is required", name)
		}
		exported[name] = "derived"
	}
	return nil
}

func CurrentPlatform() string {
	if platform := hostreqspec.PlatformFromGOOS(runtime.GOOS); platform != "" {
		return string(platform)
	}
	return runtime.GOOS
}

func (platforms ResourcePlatforms) SupportForCurrentPlatform() string {
	switch CurrentPlatform() {
	case string(hostreqspec.PlatformLinux):
		return strings.TrimSpace(platforms.Linux)
	case string(hostreqspec.PlatformMacOS):
		return strings.TrimSpace(platforms.MacOS)
	case string(hostreqspec.PlatformWindows):
		return strings.TrimSpace(platforms.Windows)
	default:
		return ""
	}
}

func validatePlatforms(platforms ResourcePlatforms) error {
	values := []string{platforms.Linux, platforms.MacOS, platforms.Windows}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if !slices.Contains(AllowedPlatformSupportStates, value) {
			return fmt.Errorf("platform support value %q is invalid", value)
		}
	}
	return nil
}

// validateAcceleration validates a resource's accelerator declaration.
func validateAcceleration(manifest ResourceManifest) error {
	if manifest.Acceleration == nil {
		return nil
	}
	return manifest.Acceleration.Validate()
}

var (
	runtimeMemoryLimitPattern = regexp.MustCompile(`^[1-9][0-9]*[bBkKmMgG]?$`)
	envNamePattern            = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

func validateRuntimeMemoryLimit(value string) error {
	v := strings.TrimSpace(value)
	if v == "" {
		return nil
	}
	if !runtimeMemoryLimitPattern.MatchString(v) {
		return fmt.Errorf("runtime.memory_limit %q is invalid (expected positive integer optionally suffixed with b/k/m/g)", value)
	}
	return nil
}

func validateHealthCheck(check ResourceHealthCheck) error {
	switch strings.TrimSpace(check.Type) {
	case HealthCheckTCP, HealthCheckHTTP, HealthCheckPostgreSQL, HealthCheckRedis, HealthCheckOpenRGBV6:
		if strings.TrimSpace(check.Target) == "" {
			return fmt.Errorf("health check target is required for %s checks", check.Type)
		}
	case HealthCheckCommand:
		if len(check.Command) == 0 {
			return fmt.Errorf("health check command is required for command checks")
		}
	default:
		return fmt.Errorf("health check type %q is invalid", check.Type)
	}
	if kind := strings.TrimSpace(check.Kind); kind != "" && !slices.Contains(AllowedHealthCheckKinds, kind) {
		return fmt.Errorf("health check kind %q is invalid", check.Kind)
	}
	return nil
}

// ValidatePinnedImageRef enforces the Pinned Runtime Principle
// (docs/resources/deployment-contract.md): a container image must be an
// immutable reference — a version tag or digest — so install/pull can never
// silently change the running engine. Used for managed-service runtime.image
// at manifest validation and by fleet checks over runtime declarations.
func ValidatePinnedImageRef(image string) error {
	ref := strings.TrimSpace(image)
	if at := strings.Index(ref, "@"); at >= 0 {
		if strings.TrimSpace(ref[at+1:]) == "" {
			return fmt.Errorf("runtime.image %q has an empty digest", image)
		}
		return nil
	}
	slash := strings.LastIndex(ref, "/")
	colon := strings.LastIndex(ref, ":")
	if colon <= slash {
		return fmt.Errorf("runtime.image %q must pin a version tag or digest", image)
	}
	tag := ref[colon+1:]
	if tag == "" || tag == "latest" || tag == "stable" || strings.HasPrefix(tag, "latest-") {
		return fmt.Errorf("runtime.image %q must pin a version tag or digest, not a floating tag", image)
	}
	return nil
}
