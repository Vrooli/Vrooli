package manifest

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/hostreqspec"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// Parse validates an already-read immutable manifest snapshot with the same
// strict contract as Load, without reopening the path during admission.
func Parse(path string, data []byte) (ResourceManifest, error) {
	manifest, err := parseManifest(path, data)
	if err != nil {
		return ResourceManifest{}, err
	}
	return validateLoadedManifest(path, manifest, false)
}

// ParseForComposeCandidate permits only missing composed output digests. Its
// caller owns safe bounded acquisition of these exact bytes; it never reopens
// the manifest path or grants install authority.
func ParseForComposeCandidate(path string, data []byte) (ResourceManifest, error) {
	manifest, err := parseManifest(path, data)
	if err != nil {
		return ResourceManifest{}, err
	}
	return validateLoadedManifest(path, manifest, true)
}

func validateLoadedManifest(path string, manifest ResourceManifest, candidate bool) (ResourceManifest, error) {
	if err := validateManifest(manifest, candidate); err != nil {
		return ResourceManifest{}, fmt.Errorf("validate resource manifest %s: %w", path, err)
	}
	if err := validateMaterializedPolicySteps(path, manifest); err != nil {
		return ResourceManifest{}, fmt.Errorf("validate resource manifest %s: %w", path, err)
	}
	return manifest, nil
}

func Validate(manifest ResourceManifest) error { return validateManifest(manifest, false) }

// InvalidDriverError identifies a resource manifest driver outside the
// registered driver set. Consumers can preserve a typed validation result
// without reparsing the manifest or depending on error-string matching.
type InvalidDriverError struct {
	Driver string
}

func (e InvalidDriverError) Error() string {
	return fmt.Sprintf("driver %q is invalid", e.Driver)
}

func validateManifest(manifest ResourceManifest, candidate bool) error {
	if err := validateManifestContract(manifest); err != nil {
		return err
	}
	if err := validateManifestFeatures(manifest, candidate); err != nil {
		return err
	}
	if err := validateProviderPolicy(manifest); err != nil {
		return err
	}
	if strings.TrimSpace(manifest.Runtime.Image) != "" {
		if err := ValidatePinnedImageRef(manifest.Runtime.Image); err != nil {
			return fmt.Errorf("runtime.image: %w", err)
		}
	}
	return validateDriverConfigurationForCandidate(manifest, candidate)
}

func validateManifestContract(manifest ResourceManifest) error {
	if strings.TrimSpace(manifest.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if manifest.CLI == nil {
		return fmt.Errorf("cli is required")
	}
	normalizeCLIConfig(manifest.CLI)
	if err := manifest.CLI.Validate(); err != nil {
		return fmt.Errorf("cli: %w", err)
	}
	if strings.TrimSpace(manifest.Driver) == "" {
		return fmt.Errorf("driver is required")
	}
	if !slices.Contains(AllowedDrivers, strings.TrimSpace(manifest.Driver)) {
		return InvalidDriverError{Driver: manifest.Driver}
	}
	if err := validatePlatforms(manifest.Platforms); err != nil {
		return err
	}
	for _, port := range manifest.Ports {
		if port.Container < 0 || port.Host < 0 {
			return fmt.Errorf("ports must be non-negative")
		}
	}
	if err := validateEngineWords(manifest); err != nil {
		return err
	}
	if err := validateActivityNetwork(manifest); err != nil {
		return err
	}
	if err := validateDependencySchema(manifest.DependencySchema); err != nil {
		return err
	}
	if err := validateOrchestration(manifest.Orchestration); err != nil {
		return err
	}
	return validateEnvironmentExports(manifest)
}

func validateActivityNetwork(manifest ResourceManifest) error {
	if manifest.ActivityNetwork == nil {
		return nil
	}
	network := manifest.ActivityNetwork
	if manifest.Driver != DriverManagedService || manifest.ManagedService == nil {
		return fmt.Errorf("activity_network requires a managed-service resource")
	}
	if manifest.Platforms.Linux != PlatformSupportSupported {
		return fmt.Errorf("activity_network currently requires Linux support")
	}
	ports := make(map[string]ResourcePort, len(manifest.Ports))
	for _, port := range manifest.Ports {
		if name := strings.TrimSpace(port.Name); name != "" {
			ports[name] = port
		}
	}
	edge, ok := ports[strings.TrimSpace(network.EdgePortName)]
	if !ok || edge.Host < 1 {
		return fmt.Errorf("activity_network.edge_port must name a declared host port")
	}
	upstream, ok := ports[strings.TrimSpace(network.UpstreamPortName)]
	if !ok || upstream.Container < 1 || upstream.Host != 0 {
		return fmt.Errorf("activity_network.upstream_port must name a declared private upstream port")
	}
	hasEdge := false
	hasBridge := false
	for _, companion := range manifest.Companions {
		if companion.Name == ActivityEdgeCompanionName && companion.Required {
			hasEdge = true
		}
		if companion.Name == UpstreamBridgeCompanionName && companion.Required {
			hasBridge = true
		}
	}
	if !hasEdge {
		return fmt.Errorf("activity_network requires a required activity-edge companion")
	}
	if !hasBridge {
		return fmt.Errorf("activity_network requires a required upstream-bridge companion")
	}
	return nil
}

func validateManifestFeatures(manifest ResourceManifest, candidate bool) error {
	if err := validateManagedServiceUpdateReadiness(manifest); err != nil {
		return err
	}
	if group := manifest.Lifecycle.ExclusiveGroup; group != "" {
		if manifest.Driver != DriverManagedService || !regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`).MatchString(group) {
			return fmt.Errorf("lifecycle.exclusive_group requires a managed-service and a lowercase group identifier (1..64 characters)")
		}
	}
	for _, capability := range manifest.OperatorCapabilities {
		if err := capability.Validate(); err != nil {
			return fmt.Errorf("validate operator capability %q: %w", capability.CapabilityID, err)
		}
	}
	if manifest.Driver == DriverManagedService {
		if err := validateManagedServiceHealthContract(manifest.HealthChecks, manifest.ManagedService != nil && manifest.ManagedService.TaskScopedContainer); err != nil {
			return err
		}
	}
	for _, check := range manifest.HealthChecks {
		if err := validateHealthCheck(check); err != nil {
			return err
		}
	}
	if err := hostreqspec.ValidateDeclarations(hostreqspec.KindTool, manifest.HostTools); err != nil {
		return err
	}
	if err := hostreqspec.ValidateDeclarations(hostreqspec.KindSafeguard, manifest.HostSafeguards); err != nil {
		return err
	}
	if err := validateAcceleration(manifest); err != nil {
		return err
	}
	if err := validateRuntimeMemoryLimit(manifest.Runtime.MemoryLimit); err != nil {
		return err
	}
	if err := validateDurableData(manifest.Driver, manifest.DurableData); err != nil {
		return err
	}
	if err := validateDeployment(manifest, candidate); err != nil {
		return err
	}
	return nil
}

func validateManagedServiceHealthContract(checks []ResourceHealthCheck, taskScopedContainer bool) error {
	if taskScopedContainer {
		if len(checks) != 0 {
			return fmt.Errorf("task-scoped managed-service health is owned by its runtime API; generic health_checks must be omitted")
		}
		return nil
	}
	seen := map[string]bool{}
	for _, check := range checks {
		kind := strings.TrimSpace(check.Kind)
		if kind == HealthCheckReadiness || kind == HealthCheckLiveness {
			seen[kind] = true
			if check.IntervalSeconds <= 0 || check.TimeoutSeconds <= 0 {
				return fmt.Errorf("managed-service %s health check requires positive interval_seconds and timeout_seconds", kind)
			}
		}
	}
	for _, kind := range []string{HealthCheckReadiness, HealthCheckLiveness} {
		if !seen[kind] {
			return fmt.Errorf("managed-service requires a %s health check", kind)
		}
	}
	return nil
}

func validateProviderPolicy(manifest ResourceManifest) error {
	if manifest.ProviderPolicy != nil {
		if manifest.Driver != DriverExternalCLI && manifest.Driver != manifestNativeCli {
			return fmt.Errorf("provider_policy is only supported by external-cli and native-cli resources")
		}
		if _, err := manifest.ProviderPolicy.ResolveProvider(resourcedeployment.ProviderRequest{}); err != nil {
			return fmt.Errorf("provider_policy: %w", err)
		}
		if manifest.ProviderPolicy.DefaultMode != resourcedeployment.ProviderManagedDiscovered {
			return fmt.Errorf("non-service provider_policy default_mode must be managed-discovered")
		}
	}
	return nil
}

func validateDriverConfiguration(manifest ResourceManifest) error {
	return validateDriverConfigurationForCandidate(manifest, false)
}

func validateDriverConfigurationForCandidate(manifest ResourceManifest, candidate bool) error {
	if candidate && manifest.Driver != DriverManagedService {
		return fmt.Errorf("compose candidate requires managed-service resource")
	}
	if err := validateAcquisitionAuthReferences(manifest); err != nil {
		return err
	}
	switch manifest.Driver {
	case DriverExternalCLI, manifestNativeCli:
		if strings.TrimSpace(manifest.Binary) == "" {
			return fmt.Errorf("binary is required for %s resources", manifest.Driver)
		}
	case manifestCloudAPI:
		if strings.TrimSpace(manifest.Endpoint) == "" {
			return fmt.Errorf("endpoint is required for cloud-api resources")
		}
	case DriverManagedService:
		return validateManagedServiceForCandidate(manifest, candidate)
	}
	if manifest.Acquisition != nil {
		if err := manifest.Acquisition.Validate(); err != nil {
			return fmt.Errorf("acquisition: %w", err)
		}
	}
	return nil
}

func validateManagedServiceForCandidate(manifest ResourceManifest, candidate bool) error {
	service := manifest.ManagedService
	if service == nil {
		return fmt.Errorf("managed_service is required for managed-service resources")
	}
	if err := service.ProviderPolicy.ValidateManagedServiceTargets(); err != nil {
		return fmt.Errorf("managed_service.provider_policy: %w", err)
	}
	if slices.Contains(service.ProviderPolicy.AllowedModes, resourcedeployment.ProviderAttachOnly) {
		if err := service.ValidateAttachHealthPath(); err != nil {
			return err
		}
	}
	if service.TaskScopedContainer {
		if strings.TrimSpace(manifest.Runtime.Image) == "" {
			return fmt.Errorf("managed_service.task_scoped_container requires runtime.image pinned by digest")
		}
		if service.UpdatePolicy != nil || service.Acquisition != nil || service.Artifact.Path != "" {
			return fmt.Errorf("managed_service.task_scoped_container cannot declare a host-process artifact, acquisition, or update_policy")
		}
	} else {
		artifactErr := service.Artifact.Validate()
		if candidate {
			artifactErr = service.Artifact.ValidateForComposeCandidate()
		}
		if artifactErr != nil {
			return fmt.Errorf("managed_service.artifact: %w", artifactErr)
		}
	}
	if service.SourceSelectionRequired || service.HostToolExecutable != "" || service.HostToolVersion != "" {
		if service.Acquisition == nil || strings.TrimSpace(service.HostToolExecutable) == "" || strings.TrimSpace(service.HostToolVersion) == "" {
			return fmt.Errorf("managed_service source selection requires acquisition plus host_tool_executable and host_tool_version")
		}
		if filepath.Base(service.HostToolExecutable) != service.HostToolExecutable || strings.ContainsAny(service.HostToolExecutable, `/\\`) {
			return fmt.Errorf("managed_service.host_tool_executable must be a command name")
		}
	}
	if candidate && service.Acquisition == nil {
		return fmt.Errorf("compose candidate requires acquisition")
	}
	if service.Acquisition != nil {
		acquisitionErr := service.Acquisition.Validate()
		if candidate {
			acquisitionErr = service.Acquisition.ValidateForComposeCandidate()
		}
		if acquisitionErr != nil {
			return fmt.Errorf("managed_service.acquisition: %w", acquisitionErr)
		}
	}
	if err := service.ValidateUpdatePolicy(); err != nil {
		return fmt.Errorf("managed_service.update_policy: %w", err)
	}
	if err := service.ValidateDataArtifacts(); err != nil {
		return fmt.Errorf("managed_service.data_artifacts: %w", err)
	}
	if err := service.ValidateCredentialFiles(); err != nil {
		return fmt.Errorf("managed_service.credential_files: %w", err)
	}
	if err := validateManagedServiceOptions(service); err != nil {
		return err
	}
	if err := validateManagedServiceEnvironment(service); err != nil {
		return err
	}
	return validateManagedServicePortReferences(manifest)
}

func validateManagedServiceOptions(service *ResourceManagedService) error {
	if service.WorkingDirectory != "" && service.WorkingDirectory != "config" {
		return fmt.Errorf("managed_service.working_directory must be config when set")
	}
	if service.WorkingDirectory == "config" && (service.Config == nil || service.UpdatePolicy != nil || service.TaskScopedContainer || strings.EqualFold(strings.TrimSpace(service.Artifact.Layout), "dir")) {
		return fmt.Errorf("managed_service.working_directory=config requires a config, a file artifact, and a standard managed process without an update policy")
	}
	if service.Config != nil {
		if err := service.Config.Validate(); err != nil {
			return fmt.Errorf("managed_service.config: %w", err)
		}
	}
	if service.Bootstrap != nil {
		if err := service.Bootstrap.Validate(); err != nil {
			return fmt.Errorf("managed_service.bootstrap: %w", err)
		}
	}
	if service.ProcessLimits != nil {
		if err := service.ProcessLimits.Validate(); err != nil {
			return fmt.Errorf("managed_service.process_limits: %w", err)
		}
	}
	if service.Shutdown != nil {
		if err := service.Shutdown.Validate(); err != nil {
			return fmt.Errorf("managed_service.shutdown: %w", err)
		}
	}
	return nil
}

func validateManagedServiceEnvironment(service *ResourceManagedService) error {
	for key, value := range service.Environment {
		if !envNamePattern.MatchString(key) {
			return fmt.Errorf("managed_service.environment key %q is invalid", key)
		}
		if strings.ContainsRune(value, '\x00') {
			return fmt.Errorf("managed_service.environment value for %q contains NUL", key)
		}
	}
	if path := strings.TrimSpace(service.EnvironmentFile); path != "" {
		clean := filepath.Clean(path)
		if filepath.IsAbs(path) || clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return fmt.Errorf("managed_service.environment_file must be a non-empty relative path under RESOURCE_DATA_DIR")
		}
	}
	return nil
}

var (
	AllowedDeploymentSupports = []string{"supported", "conditional", "degraded", manifestUnsupported}
	AllowedDeploymentModes    = []string{"bundled-client", "bundled-service", "native-host-tool", "docker-desktop", "remote-service", "manual"}
	AllowedDeploymentArchs    = []string{"amd64", "arm64"}
)

func validateDeployment(manifest ResourceManifest, candidate bool) error {
	requirementNames, err := registeredRequirementNames()
	if err != nil {
		return err
	}
	platformSupport := map[string]string{
		string(hostreqspec.PlatformLinux):   strings.TrimSpace(manifest.Platforms.Linux),
		"macos":                             strings.TrimSpace(manifest.Platforms.MacOS),
		string(hostreqspec.PlatformWindows): strings.TrimSpace(manifest.Platforms.Windows),
	}
	for profileName, profile := range manifest.Deployment.Profiles {
		if strings.TrimSpace(profileName) == "" {
			return fmt.Errorf("deployment profile name must not be empty")
		}
		for platform, target := range map[string]*ResourceDeploymentTarget{string(hostreqspec.PlatformLinux): profile.Linux, string(hostreqspec.PlatformMacOS): profile.MacOS, string(hostreqspec.PlatformWindows): profile.Windows} {
			validator := deploymentTargetValidator{manifest: manifest, requirementNames: requirementNames, platformSupport: platformSupport, candidate: candidate}
			if err := validator.validate(profileName, platform, target); err != nil {
				return err
			}
		}
	}
	return nil
}

type deploymentTargetValidator struct {
	manifest         ResourceManifest
	requirementNames map[string]struct{}
	platformSupport  map[string]string
	candidate        bool
}

func (v deploymentTargetValidator) validate(profile, platform string, target *ResourceDeploymentTarget) error {
	if target == nil {
		return fmt.Errorf("deployment.profiles.%s.%s is required", profile, platform)
	}
	if v.platformSupport[platform] == manifestUnsupported && target.Support != manifestUnsupported {
		return fmt.Errorf("deployment.profiles.%s.%s.support %q contradicts platforms.%s \"unsupported\"", profile, platform, target.Support, platform)
	}
	if !slices.Contains(AllowedDeploymentSupports, target.Support) {
		return fmt.Errorf("deployment.profiles.%s.%s.support %q is invalid", profile, platform, target.Support)
	}
	if !slices.Contains(AllowedDeploymentModes, target.Mode) {
		return fmt.Errorf("deployment.profiles.%s.%s.mode %q is invalid", profile, platform, target.Mode)
	}
	if !deploymentModeAllowedForDriver(v.manifest.Driver, target.Mode) {
		return fmt.Errorf("deployment.profiles.%s.%s.mode %q is not permitted for %s", profile, platform, target.Mode, v.manifest.Driver)
	}
	if target.Support == manifestUnsupported {
		if strings.TrimSpace(target.Reason) == "" {
			return fmt.Errorf("deployment.profiles.%s.%s.reason is required for unsupported targets", profile, platform)
		}
		return nil
	}
	if err := validateTargetRequirements(profile, platform, target.Requires, v.requirementNames); err != nil {
		return err
	}
	if err := validateDeploymentEvidence(profile, platform, target); err != nil {
		return err
	}
	if strings.HasPrefix(target.Mode, "bundled-") && (v.manifest.CLI == nil || v.manifest.CLI.Adapter.Kind != "go_module" || v.manifest.CLI.Distribution == nil || v.manifest.CLI.Distribution.Kind != "prebuilt_artifact") {
		return fmt.Errorf("deployment.profiles.%s.%s bundled mode requires cli.adapter.kind=go_module and cli.distribution.kind=prebuilt_artifact", profile, platform)
	}
	if target.Mode == "bundled-service" {
		return validateBundledServiceArtifacts(v.manifest, profile, platform, target.Architectures, v.candidate)
	}
	return nil
}
