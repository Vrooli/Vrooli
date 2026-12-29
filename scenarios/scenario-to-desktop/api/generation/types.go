package generation

import (
	"fmt"
	"time"

	signingtypes "scenario-to-desktop-api/signing/types"
)

// DesktopConfig represents the configuration for generating a desktop application.
type DesktopConfig struct {
	// Application identity
	AppName        string `json:"app_name" validate:"required"`
	AppDisplayName string `json:"app_display_name" validate:"required"`
	// CustomerDisplayName is optional customer-facing branding. It never
	// replaces AppDisplayName, the stable internal product identity.
	CustomerDisplayName string             `json:"customer_display_name,omitempty"`
	AppDescription      string             `json:"app_description" validate:"required"`
	Version             string             `json:"version" validate:"required"`
	Author              string             `json:"author" validate:"required"`
	AuthorEmail         string             `json:"author_email"`
	Icon                string             `json:"icon,omitempty"`
	Homepage            string             `json:"homepage"`
	License             string             `json:"license"`
	LicenseText         string             `json:"license_text,omitempty"`
	LicenseProvenance   *LicenseProvenance `json:"license_provenance,omitempty"`
	AppID               string             `json:"app_id" validate:"required"`
	AppURL              string             `json:"app_url"`

	// Server configuration
	ServerType          string `json:"server_type" validate:"required,oneof=node static external executable"`
	ServerPort          int    `json:"server_port"`
	ServerPath          string `json:"server_path"`
	APIEndpoint         string `json:"api_endpoint" validate:"required,url"`
	ScenarioPath        string `json:"scenario_dist_path"`
	ScenarioName        string `json:"scenario_name"`
	AutoManageVrooli    bool   `json:"auto_manage_vrooli"`
	VrooliBinaryPath    string `json:"vrooli_binary_path"`
	DeploymentMode      string `json:"deployment_mode"`
	DistributionChannel string `json:"distribution_channel,omitempty"`
	ProxyURL            string `json:"proxy_url,omitempty"`
	ExternalServerURL   string `json:"external_server_url"`
	ExternalAPIURL      string `json:"external_api_url"`

	// Template configuration
	// Framework remains as a compatibility field for historical callers; new
	// selection is expressed through StrategyID and checked against the registry.
	Framework           string                       `json:"framework,omitempty"`
	StrategyID          string                       `json:"strategy_id,omitempty"`
	OptimizationProfile *ElectronOptimizationProfile `json:"optimization_profile,omitempty"`
	Selection           *PackagingSelectionRecord    `json:"selection,omitempty"`
	TemplateType        string                       `json:"template_type" validate:"required,oneof=basic advanced multi_window kiosk"`

	NativeExtension *NativeExtension `json:"native_extension,omitempty"`

	// Features
	Features map[string]interface{} `json:"features"`

	// Window configuration
	Window map[string]interface{} `json:"window"`

	// Platform targets
	Platforms []string `json:"platforms"`

	// Output configuration
	OutputPath   string `json:"output_path"`
	LocationMode string `json:"location_mode,omitempty"`

	// Styling
	Styling map[string]interface{} `json:"styling"`

	// Bundled runtime configuration
	BundleManifestPath       string           `json:"bundle_manifest_path,omitempty"`
	BundleRuntimeRoot        string           `json:"bundle_runtime_root,omitempty"`
	BundleIPC                *BundleIPCConfig `json:"bundle_ipc,omitempty"`
	BundleUISvcID            string           `json:"bundle_ui_service_id,omitempty"`
	BundleUIPortName         string           `json:"bundle_ui_port_name,omitempty"`
	BundleTelemetryUploadURL string           `json:"bundle_telemetry_upload_url,omitempty"`

	// Code signing configuration
	CodeSigning *signingtypes.SigningConfig `json:"code_signing,omitempty"`

	// Auto-update configuration
	UpdateConfig *UpdateConfig `json:"update_config,omitempty"`

	// Ports maps port keys to their configuration for template generation.
	// Used to inject all port env vars into the bundled runtime.
	Ports map[string]PortConfig `json:"ports,omitempty"`

	// Snapshot identity retained for build evidence without serializing local paths.
	desktopCustomizationDigest string
}

// ElectronOptimizationProfile makes every E3 optimization independently
// selectable and keeps the selected combination in the generated build record.
type ElectronOptimizationProfile struct {
	SharedRuntimeReadiness bool `json:"shared_runtime_readiness"`
	SecureCustomSchemeUI   bool `json:"secure_custom_scheme_ui"`
	V8SnapshotCodeCache    bool `json:"v8_snapshot_code_cache"`
	ElectronFuses          bool `json:"electron_fuses"`
}

func (p ElectronOptimizationProfile) Empty() bool {
	return !p.SharedRuntimeReadiness && !p.SecureCustomSchemeUI && !p.V8SnapshotCodeCache && !p.ElectronFuses
}

func (p ElectronOptimizationProfile) Identity() string {
	return fmt.Sprintf("readiness=%t;custom_scheme=%t;v8_cache=%t;fuses=%t", p.SharedRuntimeReadiness, p.SecureCustomSchemeUI, p.V8SnapshotCodeCache, p.ElectronFuses)
}

// UpdateConfig configures auto-updates for the desktop application.
type UpdateConfig struct {
	Channel   string               `json:"channel,omitempty"`
	Provider  string               `json:"provider,omitempty"`
	AutoCheck bool                 `json:"auto_check"`
	GitHub    *GitHubUpdateConfig  `json:"github,omitempty"`
	Generic   *GenericUpdateConfig `json:"generic,omitempty"`
}

// GitHubUpdateConfig configures GitHub Releases as the update provider.
type GitHubUpdateConfig struct {
	Owner   string `json:"owner"`
	Repo    string `json:"repo"`
	Private bool   `json:"private"`
}

// GenericUpdateConfig configures a self-hosted update server.
// This is the default update provider for scenario-to-desktop, enabling
// auto-updates without requiring external services like GitHub Releases.
type GenericUpdateConfig struct {
	// URL is the base URL for update manifest files.
	//
	// REQUIRED for auto-updates to work. If empty, a warning is logged
	// during generation and auto-updates are disabled at runtime.
	//
	// The URL should point to a directory where manifest files (latest.yml,
	// latest-mac.yml, latest-linux.yml) and artifact files are hosted.
	//
	// Examples:
	//   - https://updates.example.com/my-app
	//   - https://your-lpbs.com/api/v1/updates/{app_key}
	//   - https://my-bucket.s3.amazonaws.com/releases/my-app
	//
	// The final URL used by electron-updater will include the channel:
	//   {URL}/{channel}/latest.yml (e.g., https://updates.example.com/my-app/stable/latest.yml)
	URL string `json:"url"`

	// ChannelPath is an optional path template for channel-based URLs.
	// If set, overrides the default "/{channel}" suffix.
	// Use {channel} placeholder to insert the channel name.
	//
	// Example: "/{channel}/v1" produces URL like:
	//   https://updates.example.com/my-app/stable/v1/latest.yml
	ChannelPath string `json:"channel_path,omitempty"`
}

// BundleIPCConfig captures runtime control surface hints from bundle.json.
type BundleIPCConfig struct {
	Host         string `json:"host,omitempty"`
	Port         int    `json:"port,omitempty"`
	AuthTokenRel string `json:"auth_token_path,omitempty"`
}

// PortConfig represents a single port configuration from service.json.
// DOC: docs/internal/SEAMS.md#port-environment-seam-feb-2026
type PortConfig struct {
	EnvVar      string `json:"env_var"`     // e.g., "API_PORT"
	Port        int    `json:"port"`        // Default port number
	Description string `json:"description"` // Human-readable description
}

// ScenarioMetadata contains extracted information about a scenario.
type ScenarioMetadata struct {
	Name              string
	DisplayName       string
	Description       string
	Version           string
	Author            string
	License           string
	LicenseProvenance *LicenseProvenance `json:"license_provenance,omitempty"`
	AppID             string
	HasUI             bool
	UIDistPath        string
	ScenarioPath      string
	Category          string
	Tags              []string
	ServiceJSONPath   string
	PackageJSONPath   string

	// Ports maps port keys to their configuration.
	// Key is the port name (e.g., "api", "ui", "websocket").
	// Value includes env_var name and default port.
	Ports map[string]PortConfig `json:"ports,omitempty"`

	// RequiredResources lists external resources the scenario requires (e.g., "postgres", "redis").
	// Used to determine if the scenario can run in bundled mode.
	RequiredResources []string

	serviceLicense   string
	uiPackageLicense string
}

// BuildStatus represents the status of a desktop build.
type BuildStatus struct {
	BuildID     string
	Status      string // building, ready, failed
	OutputPath  string
	StartedAt   time.Time
	CompletedAt *time.Time
	BuildLog    []string
	ErrorLog    []string
	Artifacts   map[string]string
	Metadata    map[string]interface{}
}

// ConnectionConfig represents saved connection settings for a scenario.
type ConnectionConfig struct {
	ProxyURL           string `json:"proxy_url,omitempty"`
	ServerType         string `json:"server_type,omitempty"`
	AutoManageVrooli   bool   `json:"auto_manage_vrooli,omitempty"`
	VrooliBinaryPath   string `json:"vrooli_binary_path,omitempty"`
	DeploymentMode     string `json:"deployment_mode,omitempty"`
	BundleManifestPath string `json:"bundle_manifest_path,omitempty"`
	AppDisplayName     string `json:"app_display_name,omitempty"`
	AppDescription     string `json:"app_description,omitempty"`
	Icon               string `json:"icon,omitempty"`
}

// QuickGenerateRequest is the request for quick desktop generation.
type QuickGenerateRequest struct {
	ScenarioName        string   `json:"scenario_name"`
	TemplateType        string   `json:"template_type"`
	DeploymentMode      string   `json:"deployment_mode"`
	AutoManageVrooli    *bool    `json:"auto_manage_vrooli"`
	LegacyAutoManage    *bool    `json:"auto_manage_tier1"`
	ProxyURL            string   `json:"proxy_url"`
	LegacyServerURL     string   `json:"server_url"`
	LegacyAPIURL        string   `json:"api_url"`
	BundleManifest      string   `json:"bundle_manifest_path"`
	DistributionChannel string   `json:"distribution_channel,omitempty"`
	VrooliBinary        string   `json:"vrooli_binary_path"`
	Platforms           []string `json:"platforms"`
}

// GenerateResponse is the response from generation endpoints.
type GenerateResponse struct {
	// Deprecated: Use PipelineID instead. Will be removed in a future release.
	BuildID string `json:"build_id"`
	// PipelineID is the canonical identifier for tracking this build.
	// Use PipelineService.Get with PipelineID for status and task spawning.
	PipelineID          string            `json:"pipeline_id"`
	Status              string            `json:"status"`
	ScenarioName        string            `json:"scenario_name,omitempty"`
	DesktopPath         string            `json:"desktop_path"`
	DetectedMetadata    *ScenarioMetadata `json:"detected_metadata,omitempty"`
	InstallInstructions string            `json:"install_instructions"`
	TestCommand         string            `json:"test_command"`
	StatusURL           string            `json:"status_url"`
}
