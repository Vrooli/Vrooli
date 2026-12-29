package scenario

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/credentialspec"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/operatorcapability"
	"github.com/vrooli/vrooli/internal/repocontractmeta"
)

var ErrNotFound = errors.New("scenario not found")

const defaultScenarioServiceRelPath = repocontractmeta.ServiceManifestPathname

func ProjectServicePath(root string) string {
	return filepath.Join(filepath.Clean(root), filepath.FromSlash(defaultScenarioServiceRelPath))
}

func ServicePath(root, name string) string {
	scenarioPath := contractPaths.ScenarioRootPath(root, name)
	return contractPaths.ScenarioServicePath(root, name, scenarioPath)
}

type SandboxEnv struct {
	ID     string
	Merged string
	Scope  string
}

func SandboxEnvFromEnv() SandboxEnv {
	return SandboxEnv{
		ID:     strings.TrimSpace(os.Getenv("VROOLI_SANDBOX_ID")),
		Merged: strings.TrimSpace(os.Getenv("VROOLI_SANDBOX_MERGED")),
		Scope:  strings.TrimSpace(os.Getenv("VROOLI_SANDBOX_SCOPE")),
	}
}

func (env SandboxEnv) Enabled() bool {
	return env.Merged != ""
}

type Scenario struct {
	Slug        string
	Path        string
	ServicePath string
	Redirected  bool
	// Origin says where this copy came from: with Vrooli, added as a signed
	// package, or made here.
	Origin repocontract.AppOrigin
	// Release is the added package's release folder. Empty for other origins.
	Release string
	// Shadowed is the copy that came with Vrooli when an added one runs instead.
	Shadowed string
	// Packaged means this tree carries its own builds. It is started as it is:
	// there is no source here to build, and nothing on this computer may try.
	Packaged bool
	Manifest ServiceManifest
	// Variant names which instance of the scenario this descriptor addresses.
	// Empty means the canonical "live" instance, so every pre-variant caller is
	// a backward-compatible no-op. The lifecycle sets it from the parsed
	// InstanceKey at the Start/Stop/Restart entry points; downstream registry,
	// lock, port, and storage-namespace derivations all read it (normalized
	// through scenarioruntime.InstanceKey). See the Baseline Modes plan, §1a.
	Variant string
	// Profile is the owner-declared component profile selected for this
	// instance. Empty means the service has no profile contract.
	Profile string
	// ProfileComponents retains the complete owner-declared component catalog
	// after selection so build identity can exclude outputs from inactive profiles.
	ProfileComponents map[string]Component
	// SourceDir is the directory this instance builds and runs from when it
	// differs from Path. Path stays the manifest origin — the working tree —
	// because data directories, locks, and records are keyed to it; only build
	// inputs, build outputs, and process working directories move. Empty means
	// "the same as Path", so every caller that never sets it is unchanged.
	// The lifecycle sets it from its engagement layout policy (engagement.go).
	SourceDir string
	// RetainedReleaseID and RetainedBuildIdentity are populated only by the
	// lifecycle's verified artifact resolver. They are runtime descriptors,
	// not authored manifest settings or claims that data was rolled back.
	RetainedReleaseID             string
	RetainedBuildIdentity         string
	RetainedArtifactBuildIdentity string
	RetainedSelectionOperationID  string
}

// SourcePath returns the directory this instance builds and runs from: its
// SourceDir when the layout routed it elsewhere, and its manifest Path
// otherwise.
func (s Scenario) SourcePath() string {
	if strings.TrimSpace(s.SourceDir) != "" {
		return s.SourceDir
	}
	return s.Path
}

// Locked reports whether Vrooli cannot run without this app. Only an app that
// came with Vrooli can say so of itself.
func (s Scenario) Locked() bool {
	return s.Origin == repocontract.AppBundled && s.Manifest.Service.SystemRequired
}

type ServiceManifest struct {
	Schema          string                                 `json:"$schema,omitempty"`
	Version         string                                 `json:"version,omitempty"`
	Service         ServiceMetadata                        `json:"service"`
	Generation      *GenerationMetadata                    `json:"generation,omitempty"`
	CLI             *CLIConfig                             `json:"cli,omitempty"`
	Ports           map[string]Port                        `json:"ports,omitempty"`
	Components      map[string]Component                   `json:"components,omitempty"`
	Profiles        map[string]ComponentProfile            `json:"profiles,omitempty"`
	BuildIdentity   BuildIdentityPolicy                    `json:"build_identity,omitempty,omitzero"`
	Lifecycle       Lifecycle                              `json:"lifecycle,omitempty,omitzero"`
	Runtime         ScenarioRuntime                        `json:"runtime,omitempty,omitzero"`
	Health          *HealthConfig                          `json:"health,omitempty"`
	Dependencies    Dependencies                           `json:"dependencies,omitempty"`
	Credentials     credentialspec.Declaration             `json:"credentials,omitempty"`
	Capabilities    []operatorcapability.ManifestReference `json:"operator_capabilities,omitempty"`
	TrustSigning    *TrustSigningConfig                    `json:"trust_signing,omitempty"`
	Authentication  *AuthenticationProfile                 `json:"authentication,omitempty"`
	Environment     map[string]string                      `json:"environment,omitempty"`
	HostTools       []hostreqspec.Declaration              `json:"hostTools,omitempty"`
	HostSafeguards  []hostreqspec.Declaration              `json:"hostSafeguards,omitempty"`
	TierFeasibility *TierFeasibility                       `json:"tier_feasibility,omitempty"`
	// Branding names the brand-manager brand and target profiles this scenario
	// ships. Absent means the scenario declares no branding; brand-manager apply
	// and the declared-icon-targets rule then skip it.
	Branding *Branding `json:"branding,omitempty"`
}

// ScenarioRuntime declares language runtimes used by lifecycle-managed
// components. Empty selectors inherit the host development toolchain.
type ScenarioRuntime struct {
	Kind string      `json:"kind,omitempty"`
	Node NodeRuntime `json:"node,omitempty,omitzero"`
}

// NodeRuntime pins an exact Node.js release for this scenario's lifecycle
// commands. The lifecycle resolves the release from its checksum-pinned
// supported catalog and shares the resulting installation across scenarios.
type NodeRuntime struct {
	Version string `json:"version,omitempty"`
}

// BuildIdentityPolicy declares runtime documentation that is served as part of
// a running scenario build, plus authored paths that do not identify it.
type BuildIdentityPolicy struct {
	RuntimeDocs  []string `json:"runtime_docs,omitempty"`
	ExcludePaths []string `json:"exclude_paths,omitempty"`
}

// Branding is the scenario's brand declaration.
type Branding struct {
	Brand   string   `json:"brand"`
	Targets []string `json:"targets"`
}

// AuthenticationProfile is the non-secret identity-provider contract for a
// scenario UI. The lifecycle resolves its closed ${NAME}/$NAME placeholders
// from the operator environment and injects the resulting runtime variables.
// It intentionally contains no credentials or provider-management settings.
type AuthenticationProfile struct {
	Version               int                        `json:"version,omitempty"`
	Profile               string                     `json:"profile"`
	DefaultMode           string                     `json:"default_mode,omitempty"`
	SupportedModes        []string                   `json:"supported_modes,omitempty"`
	HumanSignIn           string                     `json:"human_sign_in,omitempty"`
	Provider              string                     `json:"provider,omitempty"`
	Resource              string                     `json:"resource,omitempty"`
	Hostname              string                     `json:"hostname,omitempty"`
	TeamDomain            string                     `json:"team_domain,omitempty"`
	Audience              string                     `json:"audience,omitempty"`
	ScenarioAudience      string                     `json:"scenario_audience,omitempty"`
	Offline               bool                       `json:"offline,omitempty"`
	PublicRoutes          []string                   `json:"public_routes,omitempty"`
	ProtectedRoutes       []string                   `json:"protected_routes,omitempty"`
	Capabilities          []AuthenticationCapability `json:"capabilities,omitempty"`
	Entitlement           *AuthenticationEntitlement `json:"entitlement,omitempty"`
	RequiresAuthenticator bool                       `json:"requires_authenticator,omitempty"`
	PolicyMode            string                     `json:"policy_mode,omitempty"`
	PublicAssetPath       string                     `json:"public_asset_path,omitempty"`
	Owner                 string                     `json:"owner,omitempty"`
	RecoveryURL           string                     `json:"recovery_url,omitempty"`
}

type AuthenticationCapability struct {
	ID            string `json:"id"`
	Effect        string `json:"effect"`
	AgentEligible bool   `json:"agent_eligible"`
}

type AuthenticationEntitlement struct {
	Provider    string   `json:"provider"`
	RequiredFor []string `json:"required_for,omitempty"`
}

// AuthenticationBinding is the non-secret runtime result supplied by the
// control plane for a gated authentication profile.
type AuthenticationBinding struct {
	TeamDomain  string
	Audience    string
	RecoveryURL string
}

// TrustSigningConfig is a declarative lifecycle contract for a scenario that
// signs protected evidence. It identifies a provider and workload credential
// file; it never embeds a secret or signing key.
type TrustSigningConfig struct {
	Provider                string   `json:"provider"`
	Resource                string   `json:"resource"`
	Address                 string   `json:"address,omitempty"`
	KeyName                 string   `json:"key_name,omitempty"`
	CredentialFile          string   `json:"credential_file,omitempty"`
	OperatorCredentialFile  string   `json:"operator_credential_file,omitempty"`
	OperatorSubjects        []string `json:"operator_subjects,omitempty"`
	OperatorTLSCertFile     string   `json:"operator_tls_cert_file,omitempty"`
	OperatorTLSKeyFile      string   `json:"operator_tls_key_file,omitempty"`
	OperatorTLSClientCAFile string   `json:"operator_tls_client_ca_file,omitempty"`
}

func (config TrustSigningConfig) Validate(dependencies Dependencies) error {
	switch strings.TrimSpace(config.Provider) {
	case "development":
		return nil
	case "vault-transit":
		if strings.TrimSpace(config.Resource) != "vault" {
			return fmt.Errorf("trust_signing vault-transit provider requires resource=vault")
		}
		if _, ok := dependencies.Resources["vault"]; !ok {
			return fmt.Errorf("trust_signing vault-transit provider requires a declared vault resource dependency")
		}
		if !strings.HasPrefix(strings.TrimSpace(config.Address), "https://") {
			return fmt.Errorf("trust_signing vault-transit address must use https")
		}
		if strings.TrimSpace(config.KeyName) == "" || strings.TrimSpace(config.CredentialFile) == "" {
			return fmt.Errorf("trust_signing vault-transit requires key_name and credential_file")
		}
		if config.OperatorCredentialFile != "" && len(config.OperatorSubjects) == 0 {
			return fmt.Errorf("trust_signing operator_credential_file requires operator_subjects")
		}
		if config.OperatorCredentialFile != "" && (strings.TrimSpace(config.OperatorTLSCertFile) == "" || strings.TrimSpace(config.OperatorTLSKeyFile) == "" || strings.TrimSpace(config.OperatorTLSClientCAFile) == "") {
			return fmt.Errorf("trust_signing operator rotation requires operator_tls_cert_file, operator_tls_key_file, and operator_tls_client_ca_file")
		}
		return nil
	default:
		return fmt.Errorf("trust_signing provider must be development or vault-transit")
	}
}

type GenerationMetadata struct {
	Template    GenerationTemplate `json:"template,omitempty"`
	GeneratedAt string             `json:"generated_at,omitempty"`
	Design      GenerationDesign   `json:"design,omitempty"`
	ManifestSha string             `json:"manifest_sha,omitempty"`
	ContentSha  string             `json:"content_sha,omitempty"`
}

type GenerationTemplate struct {
	ID      string `json:"id,omitempty"`
	Version string `json:"version,omitempty"`
}

type GenerationDesign struct {
	ID      string `json:"id,omitempty"`
	Version string `json:"version,omitempty"`
	Adapter string `json:"adapter,omitempty"`
}

type ServiceMetadata struct {
	Parent      string   `json:"parent,omitempty"`
	Name        string   `json:"name,omitempty"`
	DisplayName string   `json:"displayName,omitempty"`
	Description string   `json:"description,omitempty"`
	Version     string   `json:"version,omitempty"`
	License     string   `json:"license,omitempty"`
	Type        string   `json:"type,omitempty"`
	Category    string   `json:"category,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	// SystemRequired says Vrooli cannot run without this app. It counts only in
	// Vrooli's own files, so ask Scenario.Locked.
	SystemRequired bool `json:"system_required,omitempty"`
	// RestoreFirst says this app comes back before the others.
	RestoreFirst bool `json:"restore_first,omitempty"`
	// ChecksOthers says this app connects to others only to see how they are,
	// so its connections do not mean that somebody uses them.
	ChecksOthers bool `json:"checks_others,omitempty"`
}

type CLIConfig struct {
	Enabled   bool               `json:"enabled"`
	Command   string             `json:"command,omitempty"`
	Adapter   CLIAdapterConfig   `json:"adapter,omitempty"`
	Artifacts CLIArtifactsConfig `json:"artifacts,omitempty"`
	// Distribution is the release artifact consumed by deployment packaging.
	// Install remains a source/developer workflow, not a target requirement.
	Distribution *CLIDistributionConfig `json:"distribution,omitempty"`
	// SourceBuild declares how a source checkout builds this CLI for developer
	// workflows. Deployment must use Distribution artifacts instead; it never
	// builds source on the target device.
	SourceBuild *CLISourceBuildConfig `json:"source_build,omitempty"`
	Invoke      CLIInvokeConfig       `json:"invoke,omitempty"`
	Freshness   *CLIFreshnessCheck    `json:"freshness,omitempty"`
}

type CLIDistributionConfig struct {
	Kind         string `json:"kind,omitempty"`
	ArtifactName string `json:"artifact_name,omitempty"`
}

type CLISourceBuildConfig struct {
	Kind string `json:"kind,omitempty"`
}

type CLIArtifactsConfig struct {
	Manifest      CLIArtifactConfig `json:"manifest,omitempty"`
	BuildMetadata CLIArtifactConfig `json:"build_metadata,omitempty"`
}

type CLIArtifactConfig struct {
	Location string `json:"location,omitempty"`
}

type CLIAdapterConfig struct {
	Kind      string `json:"kind,omitempty"`
	ModuleDir string `json:"module_dir,omitempty"`
}

type CLIInvokeConfig struct {
	Kind    string `json:"kind,omitempty"`
	Command string `json:"command,omitempty"`
}

type CLIFreshnessCheck struct {
	Inputs       []string `json:"inputs,omitempty"`
	MetadataFile string   `json:"metadata_file,omitempty"`
}

// CLI contract vocabulary a manifest declares and the root stores with it.
const (
	CLIArtifactLocationSibling      = "sibling"
	CLIKindGoModule                 = "go_module"
	CLIInvokeInstalledCommand       = "installed_command"
	CLIDistributionPrebuiltArtifact = "prebuilt_artifact"
)

type Port struct {
	EnvVar      string `json:"env_var,omitempty"`
	Description string `json:"description,omitempty"`
	Range       string `json:"range,omitempty"`
	Port        *int   `json:"port,omitempty"`
}

type Lifecycle struct {
	Version    string        `json:"version,omitempty"`
	Defaults   PhaseDefaults `json:"defaults,omitempty,omitzero"`
	Health     *HealthConfig `json:"health,omitempty"`
	Setup      Phase         `json:"setup,omitempty,omitzero"`
	Develop    Phase         `json:"develop,omitempty,omitzero"`
	Build      Phase         `json:"build,omitempty,omitzero"`
	Deploy     Phase         `json:"deploy,omitempty,omitzero"`
	Clean      Phase         `json:"clean,omitempty,omitzero"`
	Backup     Phase         `json:"backup,omitempty,omitzero"`
	Restore    Phase         `json:"restore,omitempty,omitzero"`
	Production Phase         `json:"production,omitempty,omitzero"`
	Stop       Phase         `json:"stop,omitempty,omitzero"`
}

type PhaseDefaults struct {
	Error string `json:"error,omitempty"`
}

type Phase struct {
	Description string      `json:"description,omitempty"`
	Steps       []PhaseStep `json:"steps,omitempty"`
}

type PhaseStep struct {
	Name string   `json:"name,omitempty"`
	Exec []string `json:"exec,omitempty"`
	CWD  string   `json:"cwd,omitempty"`
	// InternalAbsoluteCWD is set only by lifecycle-generated steps that execute
	// from an immutable captured worktree outside the scenario source directory.
	InternalAbsoluteCWD bool              `json:"-"`
	Env                 map[string]string `json:"env,omitempty"`
	OnError             string            `json:"on_error,omitempty"`
	Retry               *RetryPolicy      `json:"retry,omitempty"`
	Timeout             int               `json:"timeout,omitempty"`
	Description         string            `json:"description,omitempty"`
	Background          bool              `json:"background,omitempty"`
	Error               string            `json:"error,omitempty"`
	Environment         map[string]string `json:"environment,omitempty"`
	Condition           *Condition        `json:"condition,omitempty"`
}

type RetryPolicy struct {
	MaxAttempts int    `json:"max_attempts,omitempty"`
	Delay       int    `json:"delay,omitempty"`
	Backoff     string `json:"backoff,omitempty"`
}

type Condition struct {
	FileExists      string           `json:"file_exists,omitempty"`
	FileNotExists   string           `json:"file_not_exists,omitempty"`
	DirectoryExists string           `json:"directory_exists,omitempty"`
	JSONPathExists  string           `json:"json_path_exists,omitempty"`
	ResourceEnabled string           `json:"resource_enabled,omitempty"`
	CommandExists   string           `json:"command_exists,omitempty"`
	BinaryExists    string           `json:"binary_exists,omitempty"`
	EnvVarSet       string           `json:"env_var_set,omitempty"`
	EnvSet          string           `json:"env_set,omitempty"`
	EnvNotSet       string           `json:"env_not_set,omitempty"`
	Always          string           `json:"always,omitempty"`
	Checks          []ConditionCheck `json:"checks,omitempty"`
}

type ConditionCheck struct {
	Type                  string   `json:"type,omitempty"`
	Name                  string   `json:"name,omitempty"`
	Command               string   `json:"command,omitempty"`
	BundlePath            string   `json:"bundle_path,omitempty"`
	SourceDir             string   `json:"source_dir,omitempty"`
	Targets               []string `json:"targets,omitempty"`
	Paths                 []string `json:"paths,omitempty"`
	Path                  string   `json:"path,omitempty"`
	Resources             []string `json:"resources,omitempty"`
	Populated             bool     `json:"populated,omitempty"`
	WatchFileDependencies *bool    `json:"watch_file_dependencies,omitempty"`
	DependencyExcludes    []string `json:"dependency_excludes,omitempty"`
}

type HealthConfig struct {
	Description        string          `json:"description,omitempty"`
	Endpoints          HealthEndpoints `json:"endpoints,omitempty"`
	Checks             []HealthCheck   `json:"checks,omitempty"`
	StartupGracePeriod int             `json:"startup_grace_period,omitempty"`
	Timeout            int             `json:"timeout,omitempty"`
	Interval           int             `json:"interval,omitempty"`
}

type HealthEndpoints struct {
	API string `json:"api,omitempty"`
	UI  string `json:"ui,omitempty"`
}

type HealthCheck struct {
	Name     string `json:"name,omitempty"`
	Type     string `json:"type,omitempty"`
	Target   string `json:"target,omitempty"`
	Critical bool   `json:"critical,omitempty"`
	Timeout  int    `json:"timeout,omitempty"`
	Interval int    `json:"interval,omitempty"`
}

type PhaseSummary struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Steps       int    `json:"steps"`
	Defined     bool   `json:"defined"`
}

type PortSummary struct {
	Name        string `json:"name"`
	EnvVar      string `json:"env_var"`
	Description string `json:"description,omitempty"`
	Range       string `json:"range,omitempty"`
	FixedPort   *int   `json:"fixed_port,omitempty"`
}
