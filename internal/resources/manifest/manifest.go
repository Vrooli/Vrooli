package manifest

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/vrooli/binaryfetch"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/credentialspec"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/operatorcapability"
	"github.com/vrooli/vrooli/internal/repocontractmeta"
	"github.com/vrooli/vrooli/internal/scenario"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

const (
	DriverExternalCLI    = "external-cli"
	DriverManagedService = "managed-service"
)

const (
	manifestNativeCli   = "native-cli"
	manifestUnsupported = "unsupported"
	manifestCloudAPI    = "cloud-api"
)

const (
	PlatformSupportSupported    = "supported"
	ActivityEdgeCompanionName   = "activity-edge"
	UpstreamBridgeCompanionName = "upstream-bridge"
)

// Manifest vocabulary the resource state stores and readers branch on.
const (
	HealthCheckReadiness  = "readiness"
	HealthCheckLiveness   = "liveness"
	HealthCheckHTTP       = "http"
	HealthCheckTCP        = "tcp"
	HealthCheckPostgreSQL = "postgresql"
	HealthCheckRedis      = "redis"
	HealthCheckCommand    = "command"
	HealthCheckOpenRGBV6  = "openrgb-sdk-v6"
	DurableDataDir        = "dir"
	DurableDataFile       = "file"
	DurableDataSQLite     = "sqlite"
	DurableDataJSON       = "json"
	TunableInteger        = "integer"
	TunableString         = "string"
	TunableBoolean        = "boolean"
)

const SchemaPath = ".vrooli/schemas/resource.schema.json"

var AllowedDrivers = []string{
	DriverExternalCLI,
	manifestCloudAPI,
	manifestNativeCli,
	DriverManagedService,
}

var (
	AllowedPlatformSupportStates = []string{PlatformSupportSupported, "build-verified", "unqualified", "partial", manifestUnsupported}
	AllowedHealthCheckKinds      = []string{HealthCheckReadiness, HealthCheckLiveness}
)

type ResourceManifest struct {
	Schema      string `json:"$schema,omitempty"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name,omitempty"`
	// PlainName is what a person who has never seen Vrooli reads: "Records",
	// not "PostgreSQL Database". Required for managed services.
	PlainName string `json:"plain_name,omitempty"`
	// Job is the one thing this engine is for. Required for managed services.
	Job EngineJob `json:"job,omitempty"`
	// SleepsWhenUnused promises that every use of this service is an open
	// connection to one of its ports, so quiet ports mean nobody needs it.
	// Leave it out for anything that works without being connected to.
	SleepsWhenUnused bool `json:"sleeps_when_unused,omitempty"`
	// RestoreFirst says this comes back before the others after a failure,
	// because a person needs it to reach or repair the rest.
	RestoreFirst           bool                                   `json:"restore_first,omitempty"`
	Description            string                                 `json:"description,omitempty"`
	CLI                    *scenario.CLIConfig                    `json:"cli"`
	LegacyRepoDataAllowed  bool                                   `json:"legacy_repo_data_allowed,omitempty"`
	Storage                *ResourceStorage                       `json:"storage,omitempty"`
	DurableData            *ResourceDurableData                   `json:"durable_data,omitempty"`
	Driver                 string                                 `json:"driver"`
	ComposeServiceOverride *ComposeServiceOverride                `json:"compose_service_override,omitempty"`
	ComposeFile            string                                 `json:"compose_file,omitempty"`
	Binary                 string                                 `json:"binary,omitempty"`
	VersionArgs            []string                               `json:"version_args,omitempty"`
	Endpoint               string                                 `json:"endpoint,omitempty"`
	Credentials            ResourceCredentials                    `json:"credentials,omitempty"`
	OperatorCapabilities   []operatorcapability.ManifestReference `json:"operator_capabilities,omitempty"`
	Privilege              hostreqspec.Privilege                  `json:"privilege"`
	Bundling               hostreqspec.Bundling                   `json:"bundling"`
	Category               string                                 `json:"category,omitempty"`
	Requirements           ResourceRequirements                   `json:"requirements"`
	Platforms              ResourcePlatforms                      `json:"platforms,omitempty"`
	Dependencies           []string                               `json:"dependencies,omitempty"`
	Ports                  []ResourcePort                         `json:"ports,omitempty"`
	ActivityNetwork        *ResourceActivityNetwork               `json:"activity_network,omitempty"`
	HealthChecks           []ResourceHealthCheck                  `json:"health_checks,omitempty"`
	Install                ResourceInstall                        `json:"install,omitempty"`
	Runtime                ResourceRuntime                        `json:"runtime,omitempty"`
	DependencySchema       json.RawMessage                        `json:"dependency_schema,omitempty"`
	EnvironmentExports     ResourceEnvironmentExports             `json:"environment_exports,omitempty"`
	Orchestration          ResourceOrchestration                  `json:"orchestration,omitempty"`
	Lifecycle              ResourceLifecycle                      `json:"lifecycle,omitempty"`
	Capabilities           ResourceManifestCapabilities           `json:"capabilities,omitempty"`
	TemplateVersion        string                                 `json:"template_version,omitempty"`
	HostTools              []hostreqspec.Declaration              `json:"hostTools,omitempty"`
	HostSafeguards         []hostreqspec.Declaration              `json:"hostSafeguards,omitempty"`
	// Acceleration is the resource's single accelerator declaration: which
	// backends it can run on, how strictly it needs one, and what it reserves.
	// It is the only accelerator surface; nothing else in the manifest says
	// anything about a device.
	Acceleration   *AccelerationSpec       `json:"acceleration,omitempty"`
	Deployment     ResourceDeployment      `json:"deployment,omitempty"`
	ManagedService *ResourceManagedService `json:"managed_service,omitempty"`
	// Acquisition is the source and verification contract for externally
	// installed host CLIs. It is separate from managed-service acquisition so
	// a user-owned executable does not need to pretend to be a daemon.
	Acquisition *binaryfetch.Acquisition `json:"acquisition,omitempty"`
	// ProviderPolicy declares verified reuse policy for non-service resources
	// such as host tools. It has no lifecycle authority and is intentionally
	// separate from managed_service.provider_policy.
	ProviderPolicy *resourcedeployment.ProviderPolicy `json:"provider_policy,omitempty"`
	// Companions are long-lived HOST-side processes a managed service
	// starts after the container(s) come up and stops when the resource stops.
	// They exist for resources whose container alone cannot do everything on the
	// host — e.g. whisper's activity edge (a reverse proxy that brackets each
	// /asr to report capacity activity). Absent (the default) => the driver is
	// byte-identical to no-companion behavior.
	Companions []ResourceCompanion `json:"companions,omitempty"`
	// RuntimeEnvCommand, when set, runs before every compose invocation
	// for this resource. Its stdout must be lines of `KEY=VALUE` pairs;
	// each pair is appended to the compose process environment. Use it
	// for dynamic env values the static fields cannot express — e.g.
	// hardware-aware model selection for whisper.
	RuntimeEnvCommand *ResourceRuntimeEnvCommand `json:"runtime_env_command,omitempty"`
}

// ComposeServiceOverride is a temporary, operator-owned exception to the
// closed resource managed-service policy. It must be explicit and dated; the
// deployability declaration gate validates those fields before a resource can
// claim the exception.
type ComposeServiceOverride struct {
	Reason   string `json:"reason"`
	ReviewBy string `json:"review_by"`
}

// ResourceRequirements is the authored resource footprint consumed by
// deployability resolution. It intentionally contains no readiness verdict.
type ResourceRequirements struct {
	Class            string  `json:"class"`
	Weight           float64 `json:"weight"`
	RAMMB            float64 `json:"ram_mb,omitempty"`
	DiskMB           float64 `json:"disk_mb,omitempty"`
	CPUCores         float64 `json:"cpu_cores,omitempty"`
	Network          string  `json:"network,omitempty"`
	StorageMBPerUser float64 `json:"storage_mb_per_user,omitempty"`
	StartupTimeMS    float64 `json:"startup_time_ms,omitempty"`
	Bucket           string  `json:"bucket,omitempty"`
	Source           string  `json:"source"`
	Confidence       string  `json:"confidence"`
}

// ResourceDeployment is the resource-owned, target-specific delivery claim.
// Scenarios may select a declared fallback, but cannot invent a portable route.
type (
	ResourceDeployment        = resourcedeployment.Deployment
	ResourceDeploymentProfile = resourcedeployment.Profile
	ResourceDeploymentTarget  = resourcedeployment.Target
	ResourceManagedService    = resourcedeployment.ManagedService
)

// ResourceRuntimeEnvCommand declares a CLI invocation the compose
// driver runs to harvest dynamic env variables. Stdout is parsed as
// KEY=VALUE lines (blank lines and `#` comments ignored). Stderr is
// surfaced on failure but does not block startup — the driver falls
// through with whatever static env was already built.
type ResourceRuntimeEnvCommand struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	// TimeoutSeconds caps the harvest. Default 5s.
	TimeoutSeconds int `json:"timeout_seconds,omitempty"`
}

// ResourceCompanion is one host-side companion process supervised alongside a
// managed-service resource. It is launched detached (its own session) so it
// survives the short-lived control CLI, tracked by a pidfile under the
// runtime-home processes dir, and signaled on stop. Start/stop is idempotent and
// best-effort: a companion that fails to start is a logged warning. Required
// companions make the resource unhealthy when down; optional companions are
// reported without changing the resource health verdict.
type ResourceCompanion struct {
	// Name is a stable identifier (the pidfile/logfile basename).
	Name string `json:"name"`
	// Command is the executable to run (resolved on PATH), e.g. "resource-whisper".
	Command string `json:"command"`
	// Args are the subcommand + flags, e.g. ["activity-proxy"].
	Args []string `json:"args,omitempty"`
	// Port is the host port the companion owns (informational; surfaced in the
	// process record so operators can see what binds it).
	Port int `json:"port,omitempty"`
	// Required makes companion liveness part of resource readiness. The zero
	// value is optional for backwards compatibility.
	Required bool `json:"required,omitempty"`
}

// ResourceStorage is the lifecycle-facing projection of the shared storage
// declaration. Retention and ownership services consume the complete storage
// surface; lifecycle only needs relocation anchors and regeneration policy
// when reconciling a legacy Docker mount with managed-service data.
type ResourceStorage struct {
	Entries map[string]ResourceStorageEntry `json:"entries,omitempty"`
}

type ResourceStorageEntry struct {
	Budget      *ResourceStorageBudget     `json:"budget,omitempty"`
	Reclaim     *ResourceStorageReclaim    `json:"reclaim,omitempty"`
	Kind        string                     `json:"kind,omitempty"`
	Class       string                     `json:"class,omitempty"`
	Regenerable bool                       `json:"regenerable,omitempty"`
	Subpath     string                     `json:"subpath,omitempty"`
	Relocation  *ResourceStorageRelocation `json:"relocation,omitempty"`
}

type ResourceStorageBudget struct {
	MaxAge string `json:"max_age,omitempty"`
}

type ResourceStorageReclaim struct {
	// GeneratedFiles names exact files, relative to the owned storage entry,
	// reconstructed by the custom owner beside acquired data. No globs.
	GeneratedFiles []string `json:"generated_files,omitempty"`
	// ArtifactNames selects exact on-demand managed-service data artifacts for
	// partial model-cache eviction. Empty preserves whole-entry eviction.
	ArtifactNames []string `json:"artifact_names,omitempty"`
	Pruner        string   `json:"pruner,omitempty"`
	Command       string   `json:"command,omitempty"`
}

type ResourceStorageRelocation struct {
	Key   string `json:"key,omitempty"`
	Scope string `json:"scope,omitempty"`
}

func (m ResourceManifest) StorageEntries() []ResourceStorageEntry {
	if m.Storage == nil || len(m.Storage.Entries) == 0 {
		return nil
	}
	entries := make([]ResourceStorageEntry, 0, len(m.Storage.Entries))
	for _, entry := range m.Storage.Entries {
		entries = append(entries, entry)
	}
	return entries
}

// ResourceDurableData declares durable host-filesystem state a resource
// accumulates that is worth backing up (e.g. an external-cli coding agent's
// conversation history). Host-filesystem only: container/compose resources
// store their durable data in Docker volumes that data-backup-manager captures
// via live source-kind connectors and MUST NOT declare it here. The block is
// consumed read-only by data-backup-manager discovery to surface one-click
// backup target suggestions.
type ResourceDurableData struct {
	// Base is the host directory entries are relative to. Supports a leading
	// $HOME, ~, or %USERPROFILE% token (resolved to the operator's home);
	// defaults to $HOME when empty. Slash-normalized.
	Base string `json:"base,omitempty"`
	// HostOnly is reserved; always true today. A pointer so an explicit false is
	// distinguishable and rejected.
	HostOnly *bool `json:"host_only,omitempty"`
	// Entries are durable locations under Base, keyed by stable logical name
	// (the key becomes the suggested backup-target name).
	Entries map[string]DurableDataEntry `json:"entries"`
}

// DurableDataEntry is one durable on-disk location. It mirrors the shared
// `durableDataEntry` schema definition in .vrooli/schemas/common.schema.json;
// data-backup-manager keeps its own local mirror for the same shape.
type DurableDataEntry struct {
	Path        string `json:"path"`
	Kind        string `json:"kind"`
	Regenerable bool   `json:"regenerable"`
	Format      string `json:"format,omitempty"`
	Sensitive   bool   `json:"sensitive,omitempty"`
	Rationale   string `json:"rationale,omitempty"`
}

// durableDataBaseTokens are the host-home tokens a durable_data base may start
// with; the resolver substitutes the operator's home for them.
var durableDataBaseTokens = []string{"$HOME", "~", "%USERPROFILE%"}

type ResourcePlatforms struct {
	Linux   string `json:"linux,omitempty"`
	MacOS   string `json:"macos,omitempty"`
	Windows string `json:"windows,omitempty"`
}

type ResourcePort struct {
	Name      string `json:"name,omitempty"`
	HostIP    string `json:"host_ip,omitempty"`
	Container int    `json:"container,omitempty"`
	Host      int    `json:"host,omitempty"`
	Protocol  string `json:"protocol,omitempty"`
}

// ResourceActivityNetwork keeps a managed native backend inside an owner
// private network namespace. The host activity edge reaches it through an
// owner-authorized Unix socket bridge; no backend TCP port is published. Port
// fields refer to declared ports so the control plane cannot accept an
// independently chosen listener or upstream.
type ResourceActivityNetwork struct {
	EdgePortName     string `json:"edge_port"`
	UpstreamPortName string `json:"upstream_port"`
}

// RuntimePortValue returns the port consumed inside the service process. For
// an activity-network upstream, Host is intentionally zero because no host
// socket is published; Container retains the private namespace port.
func RuntimePortValue(manifest ResourceManifest, port ResourcePort) int {
	if manifest.ActivityNetwork != nil && strings.TrimSpace(port.Name) == strings.TrimSpace(manifest.ActivityNetwork.UpstreamPortName) {
		return port.Container
	}
	return port.Host
}

type ResourceHealthCheck struct {
	Type    string   `json:"type"`
	Target  string   `json:"target,omitempty"`
	Command []string `json:"command,omitempty"`
	// Headers are rendered against the resource environment before an HTTP
	// check. This keeps authenticated readiness checks inside the generic
	// resource lifecycle instead of requiring a resource-specific probe.
	Headers map[string]string `json:"headers,omitempty"`
	// Kind declares the check's semantics, and the control plane executes both.
	//
	// "readiness" must fail until the resource can actually serve its primary
	// capability, including model and data load. A failing readiness check
	// means the resource is not serving: healthy and serving are both false.
	//
	// "liveness" asks whether a serving resource is meeting its contract — the
	// canonical case is "is this resource on the accelerator backend it
	// declared". A failing liveness check leaves serving true and makes healthy
	// false, which is the mode_drift status. Absent means readiness.
	Kind            string `json:"kind,omitempty"`
	ExpectedStatus  []int  `json:"expected_status,omitempty"`
	IntervalSeconds int    `json:"interval_seconds,omitempty"`
	TimeoutSeconds  int    `json:"timeout_seconds,omitempty"`
}

type ResourceInstall struct {
	Command   []string            `json:"command,omitempty"`
	Platforms map[string][]string `json:"platforms,omitempty"`
}

// The credential declaration shape is shared with scenario service manifests
// and therefore lives in credentialspec, which sits below both. These are
// aliases rather than distinct types on purpose: a scenario-declared
// credential and a resource-declared one must be the same thing to the store,
// the diagnosis, and the recovery bundle.
type (
	ResourceCredentials  = credentialspec.Declaration
	CredentialDescriptor = credentialspec.Descriptor
)

type ResourceRuntime struct {
	Image         string            `json:"image,omitempty"`
	ContainerName string            `json:"container_name,omitempty"`
	Env           map[string]string `json:"env,omitempty"`
	Volumes       []ResourceVolume  `json:"volumes,omitempty"`
	Command       []string          `json:"command,omitempty"`
	WorkingDir    string            `json:"working_dir,omitempty"`
	// MemoryLimit, when non-empty, is passed verbatim as `docker run --memory <value>`.
	// Format: a positive integer optionally followed by a unit suffix b/k/m/g (case-insensitive),
	// e.g. "12g", "8192m", "536870912". Only honored by managed services.
	MemoryLimit string `json:"memory_limit,omitempty"`
}

type ResourceEnvironmentExports struct {
	Static         map[string]string                  `json:"static,omitempty"`
	FromPorts      map[string]string                  `json:"from_ports,omitempty"`
	FromRuntimeEnv []string                           `json:"from_runtime_env,omitempty"`
	Derived        map[string]ResourceDerivedTemplate `json:"derived,omitempty"`
}

type ResourceOrchestration struct {
	StartupOrder            int                    `json:"startup_order,omitempty"`
	StartupTimeoutSeconds   int                    `json:"startup_timeout_seconds,omitempty"`
	StartupTimeEstimate     string                 `json:"startup_time_estimate,omitempty"`
	StartupBudget           *ResourceStartupBudget `json:"startup_budget,omitempty"`
	Dependencies            []string               `json:"dependencies,omitempty"`
	OptionalDependencies    []string               `json:"optional_dependencies,omitempty"`
	RecoveryAttempts        int                    `json:"recovery_attempts,omitempty"`
	RecoveryStrategy        string                 `json:"recovery_strategy,omitempty"`
	RecoveryWaitSeconds     int                    `json:"recovery_wait_seconds,omitempty"`
	RecoveryDelaySeconds    int                    `json:"recovery_delay_seconds,omitempty"`
	HealthCheckRetries      int                    `json:"health_check_retries,omitempty"`
	HealthCheckDelaySeconds int                    `json:"health_check_delay_seconds,omitempty"`
	Priority                string                 `json:"priority,omitempty"`
}

// ResourceStartupBudget describes an optional driver-owned readiness budget
// that grows with a measured unit count. The declared lifecycle timeout remains
// the floor; a driver may raise it when it can observe the unit count without
// guessing. Keeping this contract in the manifest lets resource authors state
// why a timeout grows while leaving the actual observation to the driver.
type ResourceStartupBudget struct {
	Kind           string `json:"kind,omitempty"`
	BaseSeconds    int    `json:"base_seconds,omitempty"`
	PerUnitSeconds int    `json:"per_unit_seconds,omitempty"`
	MaxSeconds     int    `json:"max_seconds,omitempty"`
}

type ResourceDerivedTemplate struct {
	Template string `json:"template,omitempty"`
}

type ResourceVolume struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

type ResourceLifecycle struct {
	ExclusiveGroup      string `json:"exclusive_group,omitempty"`
	StartTimeoutSeconds int    `json:"start_timeout_seconds,omitempty"`
	StopTimeoutSeconds  int    `json:"stop_timeout_seconds,omitempty"`
	Retries             int    `json:"retries,omitempty"`
}

type ResourceManifestCapabilities struct {
	SupportsLogs       bool `json:"supports_logs,omitempty"`
	SupportsContentOps bool `json:"supports_content_ops,omitempty"`

	// SupportsEnsure advertises that the resource CLI exposes an `ensure`
	// subcommand which accepts a scenario's resource-specific config (via
	// `--config-base64 <b64>`) and brings the resource into compliance
	// (e.g. pulling required models). The orchestrator calls this after
	// health check on any healthy resource whose declared dependency
	// includes extra config keys.
	SupportsEnsure bool `json:"supports_ensure,omitempty"`
}

func DefaultPath(root, name string) string {
	return repocontractmeta.ResourceManifestPath(root, name)
}

func readManifest(path string) (ResourceManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ResourceManifest{}, fmt.Errorf("read resource manifest %s: %w", path, err)
	}
	return parseManifest(path, data)
}

// parseManifest is shared by path-based runtime readers and preparation's
// guarded byte reader, so credential and wire parsing cannot diverge.
func parseManifest(path string, data []byte) (ResourceManifest, error) {
	if err := repocontract.ValidateCredentialDescriptorUniqueness(data, path); err != nil {
		return ResourceManifest{}, fmt.Errorf("validate credentials in %s: %w", path, err)
	}
	var manifest ResourceManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return ResourceManifest{}, fmt.Errorf("parse resource manifest %s: %w", path, err)
	}
	return manifest, nil
}

func Load(path string) (ResourceManifest, error) {
	manifest, err := readManifest(path)
	if err != nil {
		return ResourceManifest{}, err
	}
	return validateLoadedManifest(path, manifest, false)
}
