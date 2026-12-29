// Package managedhost owns the optional, per-user local managed host
// enrollment for a private desktop that chooses local operation. It is not a
// network controller or Bridge worker enrollment: it never pairs a computer,
// opens network access, grants remote trust or elevates. All effects delegate
// to existing owners: the runtime supervisor owns the per-user service, the
// control plane owns app modes, and appdata owns durable app data ownership.
package managedhost

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/operatorstate"
)

const (
	SchemaVersion = 1
	Kind          = "local_managed_host"

	StateOnDemand = "on_demand"
	StateRunning  = "running"
	StateStopped  = "stopped"
	StatePending  = "pending"
	StateDiverged = "diverged"
	StateReverted = "reverted"

	HealthOK          = "ok"
	HealthDegraded    = "degraded"
	HealthStopped     = "stopped"
	HealthUnsupported = "unsupported"

	DesiredRunning  = "running"
	DesiredOnDemand = "on_demand"

	ActionEnable = "enable"
	ActionUpdate = "update"
	ActionRevert = "revert"
	ActionNone   = "none"

	OwnerLocalAppFolder = "local-app-folder"
	OwnerDesktopStore   = "desktop-owner"
)

var (
	ErrStaleReview = errors.New("the reviewed managed host plan changed, so nothing was changed. Review it again")
	ErrUnsupported = errors.New("managed host is not supported on this computer")
	ErrNothingToDo = errors.New("nothing would change")
)

// Target identifies the computer type a plan or enrollment belongs to.
type Target struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
}

// Unsupported is actionable typed evidence that no supported supervisor or
// data owner exists on this target/profile. It implements error so callers
// cannot confuse a refusal with a temporary failure.
type Unsupported struct {
	Code     string   `json:"code"`
	Platform Target   `json:"platform"`
	Reason   string   `json:"reason"`
	Action   string   `json:"action"`
	Evidence []string `json:"evidence,omitempty"`
}

func (u *Unsupported) Error() string {
	if u == nil {
		return ErrUnsupported.Error()
	}
	if strings.TrimSpace(u.Action) == "" {
		return u.Reason
	}
	return u.Reason + " " + u.Action
}

// Support is a typed support decision made from installed facts and the real
// runtime supervisor owner's readiness.
type Support struct {
	Supported   bool
	Unsupported *Unsupported
}

const (
	ProfileFull    = "full"
	ProfileMinimal = "minimal"

	OwnerKindUserService             = "user-service"
	OwnerKindWindowsOperatorBootTask = "windows-operator-boot-task"
)

// InstalledHost records concrete facts about the local installation that a
// full managed host needs. A single Boolean, the CLI path or the OS alone is
// never enough: the source tree, full catalog manifests, release receipt
// profile, canonical installed CLI and real owner readiness must all agree.
type InstalledHost struct {
	Profile             string `json:"profile"`
	SourceRoot          string `json:"source_root,omitempty"`
	CatalogRoot         string `json:"catalog_root,omitempty"`
	ScenarioManifests   int    `json:"scenario_manifests,omitempty"`
	CanonicalExecutable string `json:"canonical_executable,omitempty"`
	ReleaseProfile      string `json:"release_profile,omitempty"`
}

// FullLocal reports whether the installed facts prove a full local source
// installation rather than a signed minimal runtime or packaged desktop.
func (h InstalledHost) FullLocal() bool {
	if h.Profile != ProfileFull || h.ReleaseProfile == ProfileMinimal {
		return false
	}
	if h.ScenarioManifests <= 0 || !filepath.IsAbs(h.SourceRoot) || !filepath.IsAbs(h.CatalogRoot) || !filepath.IsAbs(h.CanonicalExecutable) {
		return false
	}
	return true
}

// App is one installed application as the existing control plane sees it.
type App struct {
	ID     string
	Mode   operatorstate.Mode
	Locked bool
	State  string
}

// DataOwner is the durable identity of an app's saved data. Binding is a
// lower-case SHA-256 hex digest from the existing appdata owner contract or
// from the local app folder identity. DataBytes is measured for review only
// and is deliberately excluded from the immutable review digest because live
// app data changes while an app runs.
type DataOwner struct {
	Kind      string `json:"kind"`
	Binding   string `json:"binding_sha256"`
	Publisher string `json:"publisher,omitempty"`
	DataBytes uint64 `json:"data_bytes"`
}

// Host is the existing control-plane and appdata seam used by managed host.
type Host interface {
	Apps(ctx context.Context) ([]App, error)
	SetMode(ctx context.Context, app string, mode operatorstate.Mode) error
	Data(ctx context.Context, app string) (DataOwner, error)
}

// SupervisorPlan describes the exact per-user background owner that would be
// installed or kept. It carries no credentials or arbitrary commands.
type SupervisorPlan struct {
	UnitName          string `json:"unit_name"`
	UnitPath          string `json:"unit_path"`
	Scope             string `json:"scope"`
	OwnerKind         string `json:"owner_kind"`
	Executable        string `json:"executable,omitempty"`
	ExecutableSHA256  string `json:"executable_sha256"`
	ExecutableBytes   uint64 `json:"executable_bytes"`
	LogPath           string `json:"log_path,omitempty"`
	StartsAtLogin     bool   `json:"starts_at_login"`
	Restart           string `json:"restart"`
	MemoryReserve     string `json:"memory_reserve,omitempty"`
	ElevationRequired bool   `json:"elevation_required"`
}

// SupervisorHealth is the last observed state of the per-user supervisor.
type SupervisorHealth struct {
	State               string `json:"state"`
	Detail              string `json:"detail,omitempty"`
	LastHeartbeatAt     string `json:"last_heartbeat_at,omitempty"`
	HeartbeatDeadlineAt string `json:"heartbeat_deadline_at,omitempty"`
}

// Supervisor is the runtime supervisor owner seam. Install and Uninstall are
// idempotent. A local account owner is either a per-user service or, on a full
// Windows local installation, the explicitly reviewed operator boot task that
// the native platform owner registers for this account. There is no silent
// fallback between them.
type Supervisor interface {
	Describe(ctx context.Context) (SupervisorPlan, error)
	Install(ctx context.Context, plan SupervisorPlan) (SupervisorHealth, error)
	Uninstall(ctx context.Context, plan SupervisorPlan) (SupervisorHealth, error)
	Status(ctx context.Context) (SupervisorHealth, error)
}

// PlanApp is one selected app and the durable owner of its saved data.
type PlanApp struct {
	App       string `json:"app"`
	Mode      string `json:"mode"`
	OwnerKind string `json:"owner_kind"`
	Binding   string `json:"binding_sha256"`
	Publisher string `json:"publisher,omitempty"`
	DataBytes uint64 `json:"data_bytes"`
}

// Costs is the measured background footprint and effect of a plan.
type Costs struct {
	BackgroundProcesses       int    `json:"background_processes"`
	StartsAtLogin             bool   `json:"starts_at_login"`
	ElevationRequired         bool   `json:"elevation_required"`
	NetworkAccess             bool   `json:"network_access"`
	Pairing                   bool   `json:"pairing"`
	Scope                     string `json:"scope"`
	SelectedApps              int    `json:"selected_apps"`
	SavedDataBytes            uint64 `json:"saved_data_bytes"`
	SupervisorExecutableBytes uint64 `json:"supervisor_executable_bytes"`
	SupervisorLogPath         string `json:"supervisor_log_path,omitempty"`
}

// Control is one reviewed control or guarantee.
type Control struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

// Request asks for one reviewed transition. Only running and on_demand are
// valid; names, paths and commands never come from a caller.
type Request struct {
	Desired string `json:"desired"`
}

// ConfirmRequest carries the exact reviewed plan digest.
type ConfirmRequest struct {
	Request
	ReviewSHA256 string `json:"review_sha256"`
}

// Plan is the immutable review of one managed host transition.
type Plan struct {
	SchemaVersion   int            `json:"schema_version"`
	Action          string         `json:"action"`
	Desired         string         `json:"desired"`
	Supported       bool           `json:"supported"`
	Unsupported     *Unsupported   `json:"unsupported,omitempty"`
	Target          Target         `json:"target"`
	Principal       string         `json:"principal"`
	CurrentRevision uint64         `json:"current_revision"`
	CurrentState    string         `json:"current_state"`
	Supervisor      SupervisorPlan `json:"supervisor"`
	Apps            []PlanApp      `json:"apps"`
	RemovedApps     []string       `json:"removed_apps,omitempty"`
	Costs           Costs          `json:"costs"`
	Controls        []Control      `json:"controls"`
	ReviewSHA256    string         `json:"review_sha256"`
}

// Sentence is the reviewed human sentence used by the onboarding rule.
func (p Plan) Sentence() string {
	owner := "per-user background runtime"
	permission := "asks for no administrator rights"
	remove := "per-user background process"
	if p.Supervisor.ElevationRequired {
		owner = "local account background runtime boot task"
		permission = "asks for administrator approval once to register a per-computer boot task that runs as you with least privilege"
		remove = "reviewed boot task"
	}
	switch p.Action {
	case ActionEnable:
		apps := "no apps yet"
		if len(p.Apps) > 0 {
			names := make([]string, 0, len(p.Apps))
			for _, app := range p.Apps {
				names = append(names, app.App)
			}
			apps = strings.Join(names, ", ")
		}
		return fmt.Sprintf("Vrooli will watch %s in the background and bring them back after a restart. It adds the %s %s (%s, %s), starts with this computer, %s, and does not pair or open network access. Their saved data (%s) stays in its current owner. You can return to private operation at any time.", apps, owner, p.Supervisor.UnitName, shortDigest(p.Supervisor.ExecutableSHA256), size(p.Supervisor.ExecutableBytes), permission, size(p.Costs.SavedDataBytes))
	case ActionUpdate:
		return fmt.Sprintf("Vrooli will update the apps watched in the background to %d selected app(s) for runtime %s (%s). Their saved data stays in its current owner; returning to private operation removes only the %s.", len(p.Apps), p.Supervisor.UnitName, shortDigest(p.Supervisor.ExecutableSHA256), remove)
	case ActionRevert:
		if p.Supervisor.ElevationRequired {
			return "Vrooli will stop watching apps in the background and remove its reviewed local account boot task. Apps open when you need them; their saved data and ownership stay on this computer."
		}
		return "Vrooli will stop watching apps in the background and remove its per-user background process. Apps open when you need them; their saved data and ownership stay on this computer."
	default:
		if p.Desired == DesiredOnDemand {
			return "Vrooli already runs apps only when you open them."
		}
		return "Vrooli already watches your apps in the background."
	}
}

func shortDigest(value string) string {
	if len(value) > 12 {
		return value[:12]
	}
	return value
}

func size(bytes uint64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := uint64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

// EnrolledApp is the durable ownership reference kept with an active
// enrollment. It is secret-free and contains no personal path.
type EnrolledApp struct {
	App       string `json:"app"`
	Mode      string `json:"mode"`
	OwnerKind string `json:"owner_kind"`
	Binding   string `json:"binding_sha256"`
	Publisher string `json:"publisher,omitempty"`
}

// Enrollment is the private durable record in the runtime home. A reverted
// record is kept only as a local receipt; it grants no supervision.
type Enrollment struct {
	SchemaVersion   int            `json:"schema_version"`
	Kind            string         `json:"kind"`
	Revision        uint64         `json:"revision"`
	State           string         `json:"state"`
	Target          Target         `json:"target"`
	Principal       string         `json:"principal"`
	Supervisor      SupervisorPlan `json:"supervisor"`
	Apps            []EnrolledApp  `json:"apps"`
	ReviewSHA256    string         `json:"review_sha256"`
	CreatedAt       string         `json:"created_at"`
	UpdatedAt       string         `json:"updated_at"`
	ConfirmedAt     string         `json:"confirmed_at,omitempty"`
	RevertedAt      string         `json:"reverted_at,omitempty"`
	BootID          string         `json:"boot_id,omitempty"`
	LastRecoveredAt string         `json:"last_recovered_at,omitempty"`
	RecoveryCount   int            `json:"recovery_count,omitempty"`
}

// Status is the read-only answer used by onboarding and health readers.
type Status struct {
	Supported    bool             `json:"supported"`
	Unsupported  *Unsupported     `json:"unsupported,omitempty"`
	State        string           `json:"state"`
	Health       string           `json:"health"`
	Detail       string           `json:"detail,omitempty"`
	Remediation  string           `json:"remediation,omitempty"`
	Revision     uint64           `json:"revision,omitempty"`
	CurrentState string           `json:"current_state,omitempty"`
	BootChanged  bool             `json:"boot_changed,omitempty"`
	Pending      bool             `json:"pending,omitempty"`
	Enrollment   *Enrollment      `json:"enrollment,omitempty"`
	Supervisor   SupervisorHealth `json:"supervisor,omitempty"`
}

// Outcome is the durable result of Confirm.
type Outcome struct {
	Unchanged  bool        `json:"unchanged,omitempty"`
	Action     string      `json:"action"`
	Enrollment *Enrollment `json:"enrollment,omitempty"`
	Status     Status      `json:"status"`
}

// Recovery reports what Reconcile did.
type Recovery struct {
	Recovered    bool     `json:"recovered"`
	BootID       string   `json:"boot_id,omitempty"`
	Reinstalled  bool     `json:"reinstalled,omitempty"`
	RestoredApps []string `json:"restored_apps,omitempty"`
	Status       Status   `json:"status"`
}
