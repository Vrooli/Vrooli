// Package bundles provides bundle validation, assembly, and secret merging.
package bundles

import (
	"deployment-manager/codesigning"

	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
	runtimeManifest "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
)

// Manifest mirrors the v0.1 desktop bundle schema enough for
// lightweight validation without pulling in external schema validators.
type Manifest struct {
	Features            map[string]runtimeManifest.FeatureExport `json:"features,omitempty"`
	Components          *runtimeManifest.ComponentsSource        `json:"components,omitempty"`
	Peers               []runtimeManifest.Peer                   `json:"peers,omitempty"`
	ProgramBindingPeers []runtimeManifest.Peer                   `json:"program_binding_peers,omitempty"`
	ToolProfiles        []resourcedeployment.ToolProfilePackage  `json:"tool_profiles,omitempty"`
	CatalogRequirements []string                                 `json:"catalog_requirements,omitempty"`
	SchemaVersion       string                                   `json:"schema_version"`
	Distribution        string                                   `json:"distribution,omitempty"`
	Target              string                                   `json:"target"`
	App                 ManifestApp                              `json:"app"`
	IPC                 ManifestIPC                              `json:"ipc"`
	Telemetry           ManifestTelemetry                        `json:"telemetry"`
	Authentication      *AuthenticationProfile                   `json:"authentication,omitempty"`
	Ports               *ManifestPorts                           `json:"ports,omitempty"`
	Swaps               []ManifestSwap                           `json:"swaps,omitempty"`
	Secrets             []ManifestSecret                         `json:"secrets,omitempty"`
	Services            []ServiceEntry                           `json:"services"`
	CodeSigning         *codesigning.SigningConfig               `json:"code_signing,omitempty"`
}

// AuthenticationProfile declares the explicit desktop identity mode without
// carrying credentials or provider-managed secrets.
type AuthenticationProfile struct {
	Version               int                                  `json:"version"`
	Mode                  string                               `json:"mode"`
	ModeProfiles          map[string]AuthenticationModeProfile `json:"mode_profiles,omitempty"`
	Provider              string                               `json:"provider,omitempty"`
	Resource              string                               `json:"resource,omitempty"`
	Audience              string                               `json:"audience,omitempty"`
	ProviderEndpoint      string                               `json:"provider_endpoint,omitempty"`
	ProviderServiceID     string                               `json:"provider_service_id,omitempty"`
	HumanSignIn           string                               `json:"human_sign_in"`
	Offline               bool                                 `json:"offline"`
	PublicRoutes          []string                             `json:"public_routes,omitempty"`
	ProtectedRoutes       []string                             `json:"protected_routes,omitempty"`
	LeasePath             string                               `json:"lease_path,omitempty"`
	RecoveryURL           string                               `json:"recovery_url,omitempty"`
	RequiresAuthenticator bool                                 `json:"requires_authenticator"`
}

// AuthenticationModeProfile declares the non-secret configuration for an
// alternate mode an operator may select after installation. Credentials and
// leases remain owned by their declared providers and are never exported in a
// bundle manifest.
type AuthenticationModeProfile struct {
	Provider              string   `json:"provider,omitempty"`
	Resource              string   `json:"resource,omitempty"`
	Audience              string   `json:"audience,omitempty"`
	ProviderEndpoint      string   `json:"provider_endpoint,omitempty"`
	ProviderServiceID     string   `json:"provider_service_id,omitempty"`
	HumanSignIn           string   `json:"human_sign_in"`
	Offline               bool     `json:"offline"`
	PublicRoutes          []string `json:"public_routes,omitempty"`
	ProtectedRoutes       []string `json:"protected_routes,omitempty"`
	LeasePath             string   `json:"lease_path,omitempty"`
	RecoveryURL           string   `json:"recovery_url,omitempty"`
	RequiresAuthenticator bool     `json:"requires_authenticator"`
}

// ManifestApp holds application metadata.
type ManifestApp = runtimeManifest.App

// ManifestIPC holds IPC configuration.
type ManifestIPC struct {
	Mode          string `json:"mode"`
	Host          string `json:"host"`
	Port          int    `json:"port"`
	AuthTokenPath string `json:"auth_token_path"`
}

// ManifestTelemetry holds telemetry configuration.
type ManifestTelemetry struct {
	File      string `json:"file"`
	UploadURL string `json:"upload_url"`
}

// ManifestPorts holds port allocation configuration.
type ManifestPorts struct {
	DefaultRange PortRange `json:"default_range"`
	Reserved     []int     `json:"reserved"`
}

// PortRange defines a port range.
type PortRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// ManifestSwap defines a resource swap.
type ManifestSwap struct {
	Original    string `json:"original"`
	Replacement string `json:"replacement"`
	Reason      string `json:"reason"`
	Limitations string `json:"limitations"`
}

// ManifestSecret defines a secret in the manifest.
type ManifestSecret struct {
	ID          string                 `json:"id"`
	LogicalID   string                 `json:"logical_id"`
	Field       string                 `json:"field"`
	Class       string                 `json:"class"`
	Description string                 `json:"description"`
	Format      string                 `json:"format"`
	Required    *bool                  `json:"required"`
	Prompt      *SecretPrompt          `json:"prompt,omitempty"`
	Generator   map[string]interface{} `json:"generator,omitempty"`
	Target      SecretTarget           `json:"target"`
}

// SecretPrompt defines user prompt for a secret.
type SecretPrompt struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

// SecretTarget defines how a secret is injected.
type SecretTarget struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

// ServiceEntry defines a service in the bundle.
type ServiceEntry struct {
	DistRoot     string                   `json:"dist_root,omitempty"`
	AssetDirs    []string                 `json:"asset_dirs,omitempty"`
	ID           string                   `json:"id"`
	Type         string                   `json:"type"`
	Description  string                   `json:"description"`
	Binaries     map[string]ServiceBinary `json:"binaries,omitempty"`
	Build        *BuildConfig             `json:"build,omitempty"`
	Env          map[string]string        `json:"env,omitempty"`
	Secrets      []string                 `json:"secrets,omitempty"`
	DataDirs     []string                 `json:"data_dirs,omitempty"`
	LogDir       string                   `json:"log_dir,omitempty"`
	Ports        *ServicePorts            `json:"ports,omitempty"`
	Health       HealthCheck              `json:"health"`
	Readiness    ReadinessCheck           `json:"readiness"`
	Dependencies []string                 `json:"dependencies,omitempty"`
	Migrations   []Migration              `json:"migrations,omitempty"`
	Assets       []Asset                  `json:"assets,omitempty"`
	GPU          *GPUConfig               `json:"gpu,omitempty"`
	Critical     *bool                    `json:"critical,omitempty"`
	Metadata     map[string]interface{}   `json:"metadata,omitempty"`
}

// BuildConfig specifies how to compile a service binary when not pre-built.
// This enables automatic cross-compilation during bundle packaging.
type BuildConfig struct {
	// Type is the build system: "go", "rust", "npm", "python", or "custom"
	Type string `json:"type"`
	// SourceDir is the relative path to the source code directory
	SourceDir string `json:"source_dir"`
	// EntryPoint is the build entry point (e.g., "./cmd/api" for Go, "src/main.rs" for Rust)
	EntryPoint string `json:"entry_point,omitempty"`
	// OutputPattern is the output path pattern with {{platform}} and {{ext}} placeholders
	// e.g., "bin/{{platform}}/api{{ext}}" -> "bin/linux-x64/api" or "bin/win-x64/api.exe"
	OutputPattern string `json:"output_pattern,omitempty"`
	// Args are additional build arguments
	Args []string `json:"args,omitempty"`
	// Env are additional environment variables for the build
	Env map[string]string `json:"env,omitempty"`
}

// ServiceBinary defines a platform-specific binary.
type ServiceBinary struct {
	Path string            `json:"path"`
	Args []string          `json:"args,omitempty"`
	Env  map[string]string `json:"env,omitempty"`
	Cwd  string            `json:"cwd,omitempty"`
}

// ServicePorts defines service port configuration.
type ServicePorts struct {
	Requested []RequestedPort `json:"requested"`
}

// RequestedPort defines a requested port.
type RequestedPort struct {
	Name           string    `json:"name"`
	EnvVar         string    `json:"env_var,omitempty"` // Environment variable name (e.g., "API_PORT")
	Range          PortRange `json:"range"`
	RequiresSocket bool      `json:"requires_socket"`
}

// HealthCheck defines health check configuration.
type HealthCheck struct {
	Type     string   `json:"type"`
	Path     string   `json:"path"`
	PortName string   `json:"port_name"`
	Command  []string `json:"command,omitempty"`
	Interval int      `json:"interval_ms"`
	Timeout  int      `json:"timeout_ms"`
	Retries  int      `json:"retries"`
}

// ReadinessCheck defines readiness check configuration.
type ReadinessCheck struct {
	Type     string `json:"type"`
	PortName string `json:"port_name"`
	Pattern  string `json:"pattern"`
	Timeout  int    `json:"timeout_ms"`
}

// Migration defines a database migration.
type Migration struct {
	Version string            `json:"version"`
	Command []string          `json:"command"`
	Env     map[string]string `json:"env,omitempty"`
	RunOn   string            `json:"run_on"`
}

// Asset defines a bundled asset.
type Asset struct {
	Path      string `json:"path"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
}

// GPUConfig defines GPU requirements.
type GPUConfig struct {
	Requirement string `json:"requirement"`
}
