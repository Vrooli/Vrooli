package hostreqkit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/hostreqspec"
)

var ErrUnsupportedPlatform = errors.New("unsupported platform")

type (
	SupportClass   string
	ExecutionState string
)

const (
	SupportSupported     SupportClass = "supported"
	SupportUnsupported   SupportClass = "unsupported"
	SupportNotApplicable SupportClass = "not_applicable"
	SupportManualOnly    SupportClass = "manual_only"
)

const (
	ExecutionPending              ExecutionState = "pending"
	ExecutionAlreadyPresent       ExecutionState = "already_present"
	ExecutionWouldInstall         ExecutionState = "would_install"
	ExecutionWouldApply           ExecutionState = "would_apply"
	ExecutionInstalled            ExecutionState = "installed"
	ExecutionApplied              ExecutionState = "applied"
	ExecutionRebootRequired       ExecutionState = "reboot_required"
	ExecutionManualActionRequired ExecutionState = "manual_action_required"
	ExecutionUnsupported          ExecutionState = "unsupported"
	ExecutionNotApplicable        ExecutionState = "not_applicable"
	ExecutionFailed               ExecutionState = "failed"
)

type Host struct {
	OS              string   `json:"os"`
	PackageManager  string   `json:"package_manager,omitempty"`
	SupportsSetup   bool     `json:"supports_setup"`
	SupportsDevelop bool     `json:"supports_develop"`
	SupportsSysctl  bool     `json:"supports_sysctl"`
	SupportsSystemd bool     `json:"supports_systemd"`
	Notes           []string `json:"notes,omitempty"`
}

type EnsureOptions struct {
	Context context.Context
	// SetupPrivilegeSession is present only during the main setup flow. It
	// routes selected Linux setup operations through the same typed sudo worker.
	SetupPrivilegeSession SetupPrivilegeSession
	Environment           string
	SudoMode              string
	DryRun                bool
	AutoInstall           bool
	// IncludeOptional tells the runtime to also call Apply on optional
	// (Required=false) items that come back Pending from Inspect. By default
	// optionals are skipped — their Pending state is shown to the operator
	// but no automatic install is attempted. Operators opt in via
	// `vrooli setup --include-optional`.
	IncludeOptional bool
	// MaintenanceWindow acknowledges that a safeguard may interrupt an active
	// graphical or remote-desktop session while applying host state.
	MaintenanceWindow bool
	Stdout            io.Writer
	Stderr            io.Writer
	// OnOperation receives a safe semantic label for long-running work. It is
	// observational only; callback failures or panics must never affect host
	// requirement semantics.
	OnOperation func(string)
}

type SetupPrivilegeSession interface {
	InstallPackage(manager, packageName string) error
	InstallAptRepository(repository string, keyData []byte, sourceLine string) error
	InstallOnboardingApplyGrant(tools, safeguards []string) error
	InstallAppArmorProfile(profileID string) error
}

// DNSResolutionSetupPrivilegeSession is the closed DNS safeguard operation
// available to main setup's persistent Linux privilege worker.
type DNSResolutionSetupPrivilegeSession interface {
	ApplyDNSResolution(context.Context) (string, error)
}

// ClockSyncMethod is one fixed command owned by the clock safeguard. It is an
// enum for the setup worker protocol, not a command or argument passthrough.
type ClockSyncMethod string

const (
	ClockSyncHwclock     ClockSyncMethod = "hwclock"
	ClockSyncNtpdate     ClockSyncMethod = "ntpdate"
	ClockSyncTimedatectl ClockSyncMethod = "timedatectl"
)

// Valid reports whether m names a clock method approved by the safeguard.
func (m ClockSyncMethod) Valid() bool {
	switch m {
	case ClockSyncHwclock, ClockSyncNtpdate, ClockSyncTimedatectl:
		return true
	default:
		return false
	}
}

// ClockSetupPrivilegeSession runs one allowlisted clock synchronization
// method through the persistent setup worker.
type ClockSetupPrivilegeSession interface {
	SyncClock(context.Context, ClockSyncMethod) error
}

// NATProtectionSetupPrivilegeSession applies the selected NAT safeguard inside
// main setup's persistent Linux privilege worker.
type NATProtectionSetupPrivilegeSession interface {
	ApplyNATProtection(context.Context) error
}

// LogVolumeBoundsSettings are the bounded operator choices accepted by the
// setup worker for the log-volume safeguard. They contain no paths or content.
type LogVolumeBoundsSettings struct {
	MaxSize             string `json:"max_size"`
	EmergencyMultiplier int    `json:"emergency_multiplier"`
	RateLimitInterval   int    `json:"rate_limit_interval_seconds"`
	RateLimitBurst      int    `json:"rate_limit_burst"`
}

// LogVolumeBoundsSetupPrivilegeSession applies the safeguard's fixed host
// policy through main setup's persistent worker.
type LogVolumeBoundsSetupPrivilegeSession interface {
	ApplyLogVolumeBounds(context.Context, LogVolumeBoundsSettings) error
}

// HostHardeningPolicy contains the closed operator choices accepted by setup's
// privileged host-hardening operation. Paths and rendered content stay owned
// by the safeguard.
type HostHardeningPolicy struct {
	OopsPolicy       string `json:"oops_policy"`
	SoftlockupPolicy string `json:"softlockup_policy"`
	HungTaskTimeout  int    `json:"hung_task_timeout_secs"`
}

// BlockingReason categorises *why* an item is not yet satisfied. It is
// orthogonal to ExecutionState — a `failed` item with reason `needs_sudo`
// renders very differently from a generic failure, even though the underlying
// state is the same. Empty value means "no specific blocker" (renderer falls
// back to the default Pending / Failed framing).
type BlockingReason string

const (
	// BlockingNone is the zero value. The renderer treats it as "no specific
	// reason recorded" and uses default group placement.
	BlockingNone BlockingReason = ""
	// BlockingNeedsSudo: an Apply call returned ErrSudoSkipped /
	// ErrSudoUnavailable. Re-running with sudo (or --sudo-mode=ask) unblocks.
	BlockingNeedsSudo BlockingReason = "needs_sudo"
	// BlockingOptionalSkipped: optional item still Pending after Inspect; the
	// runtime did not attempt Apply because IncludeOptional=false. Operator
	// opts in via --include-optional.
	BlockingOptionalSkipped BlockingReason = "optional_skipped"
	// BlockingOperatorChoiceMissing means an optional item is pending because
	// no durable operator choice has been recorded yet.
	BlockingOperatorChoiceMissing BlockingReason = "operator_choice_missing"
	// BlockingOperatorDeclined means the operator explicitly declined the
	// optional host change in operator-state.json.
	BlockingOperatorDeclined BlockingReason = "operator_declined"
	// BlockingInvalidParameter means declared safeguard config failed its
	// manifest schema and was not passed to the handler.
	BlockingInvalidParameter BlockingReason = "invalid_parameter"
	// BlockingNeedsEnv: handler reported it is waiting on an env var or other
	// operator-supplied configuration (e.g. netconsole target).
	BlockingNeedsEnv BlockingReason = "needs_env"
	// BlockingNeedsReboot: install/apply succeeded but the machine must be
	// rebooted before the change takes effect.
	BlockingNeedsReboot BlockingReason = "needs_reboot"
	// BlockingPrerequisiteMissing: the item is well-formed and supported, but
	// another host requirement it depends on is not satisfied yet. Applying it
	// now would be worse than leaving it pending — the canonical case is a
	// panic-on-oops policy without an armed crash-dump capture, which converts
	// survivable oopses into reboots that produce no diagnostics.
	BlockingPrerequisiteMissing BlockingReason = "prerequisite_missing"
	// BlockingManual: handler is manual-only; operator must run the
	// documented procedure.
	BlockingManual BlockingReason = "manual"
	// BlockingNeedsMaintenanceWindow marks a deliberately withheld live change
	// while a remote desktop server is active.
	// BlockingProbeFailed means the tool is present but its version probe could
	// not execute, so the pinned release can be neither confirmed nor refuted.
	// The blocker is the host environment the probe ran in, not the tool, and
	// no install or reinstall changes it.
	BlockingProbeFailed                 BlockingReason = "probe_failed"
	BlockingNeedsMaintenanceWindow      BlockingReason = "maintenance_window"
	BlockingUndeterminedNeedsConsent    BlockingReason = "undetermined_needs_consent"
	BlockingCredentialStoreLocked       BlockingReason = "credential_store_locked"
	BlockingCredentialStoreUnresponsive BlockingReason = "credential_store_unresponsive"
	BlockingCredentialStoreUnavailable  BlockingReason = "credential_store_unavailable"
	BlockingCredentialStoreEmpty        BlockingReason = "credential_store_empty"
)

type ItemStatus struct {
	Name                 string                     `json:"name"`
	Kind                 hostreqspec.Kind           `json:"kind"`
	Command              string                     `json:"command,omitempty"`
	Version              string                     `json:"version,omitempty"`
	MinVersion           string                     `json:"min_version,omitempty"`
	Installed            bool                       `json:"installed"`
	Applied              bool                       `json:"applied,omitempty"`
	Required             bool                       `json:"required"`
	OperatorChoice       hostreqspec.OperatorChoice `json:"operator_choice"`
	Config               map[string]any             `json:"config,omitempty"`
	ConfigNonDefault     bool                       `json:"config_non_default,omitempty"`
	SelectedProvider     string                     `json:"selected_provider,omitempty"`
	ObservedProvider     string                     `json:"observed_provider,omitempty"`
	ObservedMode         string                     `json:"observed_mode,omitempty"`
	ObservedLive         bool                       `json:"observed_live,omitempty"`
	ObservedActive       bool                       `json:"observed_active,omitempty"`
	CredentialStoreState string                     `json:"credential_store_state,omitempty"`
	InstallSupported     bool                       `json:"install_supported"`
	PackageName          string                     `json:"package_name,omitempty"`
	SupportClass         SupportClass               `json:"support_class"`
	ExecutionState       ExecutionState             `json:"execution_state"`
	BlockingReason       BlockingReason             `json:"blocking_reason,omitempty"`
	Manual               bool                       `json:"manual"`
	Reasons              []string                   `json:"reasons,omitempty"`
	Notes                []string                   `json:"notes,omitempty"`
	// Evidence carries machine-readable proof a handler collected while
	// inspecting or applying, keyed by what it proves (for example
	// "validator_verdict" holds the native validator's platformgo.Verdict for
	// a rendered unit). Readiness inspections read it back from
	// `vrooli setup status --json`.
	Evidence   map[string]any           `json:"evidence,omitempty"`
	Provenance []hostreqspec.Provenance `json:"provenance,omitempty"`
}

// ObservedSafeguard is the read-only boundary consumed by platform coverage.
// It records what an inspection observed without implying that the safeguard
// was applied. An empty/unknown observation is represented explicitly rather
// than as a synthetic success.
type ObservedSafeguard struct {
	Name           string         `json:"name"`
	Capability     string         `json:"capability,omitempty"`
	CapabilityRole string         `json:"capability_role,omitempty"`
	Platforms      []string       `json:"platforms,omitempty"`
	SupportClass   SupportClass   `json:"support_class"`
	ExecutionState ExecutionState `json:"execution_state"`
	Notes          []string       `json:"notes,omitempty"`
	ObservedAt     time.Time      `json:"observed_at"`
}

func ObservedSafeguardFromStatus(status ItemStatus, observedAt time.Time) ObservedSafeguard {
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
	}
	return ObservedSafeguard{Name: status.Name, SupportClass: status.SupportClass, ExecutionState: status.ExecutionState, Notes: append([]string(nil), status.Notes...), ObservedAt: observedAt.UTC()}
}

func (h Host) ValidateSetup() error {
	if h.SupportsSetup {
		return nil
	}
	return h.unsupportedError("setup")
}

func (h Host) ValidateDevelop() error {
	if h.SupportsDevelop {
		return nil
	}
	return h.unsupportedError("develop")
}

func (h Host) unsupportedError(command string) error {
	os := strings.TrimSpace(h.OS)
	if os == "" {
		os = "this platform"
	}
	if len(h.Notes) == 0 {
		return fmt.Errorf("%w: vrooli %s is not supported on %s", ErrUnsupportedPlatform, command, os)
	}
	return fmt.Errorf("%w: vrooli %s is not supported on %s (%s)", ErrUnsupportedPlatform, command, os, strings.Join(h.Notes, "; "))
}

type (
	ToolStatus      = ItemStatus
	SafeguardStatus = ItemStatus
)

type Report struct {
	Environment     string            `json:"environment"`
	Host            Host              `json:"host"`
	Tools           []ToolStatus      `json:"tools"`
	Safeguards      []SafeguardStatus `json:"safeguards,omitempty"`
	MissingRequired []string          `json:"missing_required,omitempty"`
	MissingOptional []string          `json:"missing_optional,omitempty"`
}
