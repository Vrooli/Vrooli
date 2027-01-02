package scenario

import (
	"encoding/json"
)

type Dependencies struct {
	Resources map[string]Dependency `json:"resources,omitempty"`
	Scenarios map[string]Dependency `json:"scenarios,omitempty"`
}

type Dependency struct {
	Type                  string `json:"type,omitempty"`
	Enabled               bool   `json:"enabled,omitempty"`
	Required              bool   `json:"required,omitempty"`
	StartupPolicy         string `json:"startup_policy,omitempty"`
	SupervisionPrecedence string `json:"supervision_precedence,omitempty"`
	FreshnessPolicy       string `json:"freshness_policy,omitempty"`
	DegradedBehavior      string `json:"degraded_behavior,omitempty"`
	Purpose               string `json:"purpose,omitempty"`
	Description           string `json:"description,omitempty"`
	VersionRange          string `json:"versionRange,omitempty"`
	RuntimeOnly           bool   `json:"runtime_only,omitempty"`
	RuntimeOnlyRationale  string `json:"runtime_only_rationale,omitempty"`
	BundlePolicy          string `json:"bundle_policy,omitempty"`
	// IncludeUI opts a dependency's user interface into a deployment. APIs,
	// workers, and other runtime components remain included by the dependency
	// edge; dependency UIs are otherwise omitted.
	IncludeUI bool `json:"include_ui,omitempty"`

	// Config holds dependency-specific configuration, including resource inputs
	// such as Postgres's database name.
	// The declaring scenario and the dependency own the config schema together.
	// Always a JSON object when non-empty.
	Config json.RawMessage `json:"config,omitempty"`
}

// TierFeasibility is authored evidence about where a scenario can run. It is
// an input to deployment analysis, never a persisted analyzer verdict.
type TierFeasibility struct {
	MetadataVersion  int                           `json:"metadata_version,omitempty"`
	Tiers            map[string]DeploymentTier     `json:"tiers,omitempty"`
	Dependencies     DeploymentDependencyCatalog   `json:"dependencies,omitempty"`
	Overrides        []DeploymentOverride          `json:"overrides,omitempty"`
	SupportedTiers   []int                         `json:"supported_tiers,omitempty"`
	Platforms        []string                      `json:"platforms,omitempty"`
	DesktopReady     bool                          `json:"desktop_ready,omitempty"`
	MinimalResources []string                      `json:"minimal_resources,omitempty"`
	BuildConfigs     map[string]ServiceBuildConfig `json:"build_configs,omitempty"`
}

type ServiceBuildConfig struct {
	Type          string `json:"type,omitempty"`
	SourceDir     string `json:"source_dir,omitempty"`
	EntryPoint    string `json:"entry_point,omitempty"`
	OutputPattern string `json:"output_pattern,omitempty"`
}

type DeploymentDependencyCatalog struct {
	Resources map[string]DeploymentDependency `json:"resources,omitempty"`
	Scenarios map[string]DeploymentDependency `json:"scenarios,omitempty"`
}

type DeploymentDependency struct {
	ResourceType    string                           `json:"resource_type,omitempty"`
	Footprint       *DeploymentRequirements          `json:"footprint,omitempty"`
	PlatformSupport map[string]DependencyTierSupport `json:"platform_support,omitempty"`
	SwappableWith   []DependencySwap                 `json:"swappable_with,omitempty"`
	PackagingHints  []string                         `json:"packaging_hints,omitempty"`
}

type DeploymentRequirements struct {
	Class            string   `json:"class,omitempty"`
	Weight           *float64 `json:"weight,omitempty"`
	RAMMB            *float64 `json:"ram_mb,omitempty"`
	DiskMB           *float64 `json:"disk_mb,omitempty"`
	CPUCores         *float64 `json:"cpu_cores,omitempty"`
	GPU              *bool    `json:"gpu,omitempty"`
	Network          string   `json:"network,omitempty"`
	StorageMBPerUser *float64 `json:"storage_mb_per_user,omitempty"`
	StartupTimeMS    *float64 `json:"startup_time_ms,omitempty"`
	Bucket           string   `json:"bucket,omitempty"`
	Source           string   `json:"source,omitempty"`
	Confidence       string   `json:"confidence,omitempty"`
}

type DependencyTierSupport struct {
	Supported    *bool                   `json:"supported,omitempty"`
	FitnessScore *float64                `json:"fitness_score,omitempty"`
	Reason       string                  `json:"reason,omitempty"`
	Requirements *DeploymentRequirements `json:"requirements,omitempty"`
	Alternatives []string                `json:"alternatives,omitempty"`
	Notes        string                  `json:"notes,omitempty"`
}

type DependencySwap struct {
	ID           string `json:"id,omitempty"`
	Relationship string `json:"relationship,omitempty"`
	Notes        string `json:"notes,omitempty"`
}

type DeploymentTier struct {
	Requirements *DeploymentRequirements `json:"requirements,omitempty"`
	Adaptations  []DeploymentAdaptation  `json:"adaptations,omitempty"`
	Artifacts    []DeploymentArtifact    `json:"artifacts,omitempty"`
	Notes        string                  `json:"notes,omitempty"`
}

type DeploymentAdaptation struct {
	Dependency string  `json:"dependency,omitempty"`
	Swap       string  `json:"swap,omitempty"`
	Impact     string  `json:"impact,omitempty"`
	EffortDays float64 `json:"effort_days,omitempty"`
	Notes      string  `json:"notes,omitempty"`
}

type DeploymentArtifact struct {
	Type     string `json:"type,omitempty"`
	Producer string `json:"producer,omitempty"`
	Status   string `json:"status,omitempty"`
	Notes    string `json:"notes,omitempty"`
}

type DeploymentOverride struct {
	Tier      string      `json:"tier,omitempty"`
	Field     string      `json:"field,omitempty"`
	Value     interface{} `json:"value,omitempty"`
	Reason    string      `json:"reason,omitempty"`
	ExpiresAt string      `json:"expires_at,omitempty"`
}

const (
	DependencyStartupPolicyMustStart = "must_start"
	DependencyStartupPolicyTryStart  = "try_start"
	DependencyStartupPolicyIgnore    = "ignore"

	DependencySupervisionPrecedenceRequired      = "required"
	DependencySupervisionPrecedenceStartupPolicy = "startup_policy"
)

// Freshness policy governs whether a running, healthy dependency whose sources
// have changed (stale) is disrupted. It is orthogonal to startup_policy
// (availability): startup_policy decides whether to start a dependency at all,
// freshness_policy decides how aggressively to react when a started one is
// stale. Restart requires an explicit declaration.
const (
	// DependencyFreshnessPolicyRestartWhenStale permits replacement on
	// confirmed drift, subject to shared consumers and owner admission.
	DependencyFreshnessPolicyRestartWhenStale = "restart_when_stale"
	// DependencyFreshnessPolicyReuseRunning keeps the running process even when
	// stale (a warning is emitted); no rebuild, no restart.
	DependencyFreshnessPolicyReuseRunning = "reuse_running"
	// DependencyFreshnessPolicyRebuildOnly rebuilds the artifact when stale but
	// never restarts the running process. When arbitration reduces a requested
	// restart for a shared execution owner, an owner-maintenance refusal or a
	// busy lifecycle lock reduces this policy again to reuse_running so the
	// healthy serving process is not disrupted.
	DependencyFreshnessPolicyRebuildOnly = "rebuild_only"
)

type rawDependencies struct {
	Resources json.RawMessage `json:"resources,omitempty"`
	Scenarios json.RawMessage `json:"scenarios,omitempty"`
}
