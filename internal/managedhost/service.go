package managedhost

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/hostsession"
	"github.com/vrooli/vrooli/internal/operatorstate"
)

// Config connects the managed host owner to the real seams. Support is
// explicit so a packaged minimal desktop or a Windows minimal profile reports
// typed unsupported evidence before any seam is touched.
type Config struct {
	Target     Target
	Principal  string
	StateDir   string
	Support    *Support
	Host       Host
	Supervisor Supervisor
	Now        func() time.Time
	BootID     func() string
}

// Service owns review, enrollment, health and revert for local managed host
// continuity. It never starts or signals a process itself.
type Service struct {
	cfg Config
}

// New returns a service. Defaults come from the current account and host
// session; tests supply an isolated state directory and seams.
func New(cfg Config) *Service {
	if cfg.Target.OS == "" {
		cfg.Target = Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	if cfg.BootID == nil {
		cfg.BootID = hostsession.CurrentBootID
	}
	return &Service{cfg: cfg}
}

func (s *Service) now() string    { return s.cfg.Now().UTC().Format(time.RFC3339) }
func (s *Service) bootID() string { return strings.TrimSpace(s.cfg.BootID()) }

// PlatformSupport returns the typed profile/platform refusal that is knowable
// without owner effects. It never claims Windows or any other OS is supported
// by itself: full support requires concrete installed facts and the real
// runtime supervisor owner's readiness through SupportFor.
func PlatformSupport(target Target, minimal bool) *Unsupported {
	target = normalizeTarget(target)
	if minimal {
		return &Unsupported{
			Code: "minimal_desktop_profile_not_supported", Platform: target,
			Reason:   "This private desktop uses the minimal look-only profile, which has on-demand apps and no full per-user background runtime supervisor or full app ownership.",
			Action:   "Keep apps on demand. A plain one-app installation stays independent of background services; use a full local Vrooli installation for managed host continuity.",
			Evidence: []string{"profile: minimal", "managed_host_service: absent", "elevation_required: false"},
		}
	}
	if target.OS != "linux" && target.OS != "darwin" && target.OS != "windows" {
		return &Unsupported{
			Code: "platform_supervisor_unsupported", Platform: target,
			Reason:   "This platform has no supported local account runtime supervisor owner for managed host continuity.",
			Action:   "Keep apps on demand; no background service or machine change was made.",
			Evidence: []string{"platform: " + target.OS, "runtime_supervisor_owner: absent"},
		}
	}
	if target.OS == "windows" && target.Arch != "amd64" {
		return &Unsupported{
			Code: "platform_supervisor_unsupported", Platform: target,
			Reason:   "The Windows local account supervisor owner is built and reviewed for x64 only.",
			Action:   "Keep apps on demand; no background service or machine change was made.",
			Evidence: []string{"platform: windows", "arch: " + target.Arch, "runtime_supervisor_owner: unsupported-architecture"},
		}
	}
	return nil
}

// SupportFor combines installed facts with the real supervisor owner's
// read-only readiness. It is the single wiring decision before any owner is
// touched; a missing fact or unavailable owner returns typed evidence and
// never falls back to an elevated task.
func SupportFor(ctx context.Context, target Target, installed InstalledHost, supervisor Supervisor) *Support {
	target = normalizeTarget(target)
	minimal := installed.Profile == ProfileMinimal || installed.ReleaseProfile == ProfileMinimal
	if unsupported := PlatformSupport(target, minimal); unsupported != nil {
		return &Support{Supported: false, Unsupported: unsupported}
	}
	if !installed.FullLocal() {
		evidence := []string{"profile: " + installed.Profile}
		if installed.ReleaseProfile != "" {
			evidence = append(evidence, "release_profile: "+installed.ReleaseProfile)
		}
		if installed.SourceRoot == "" {
			evidence = append(evidence, "source_root: absent")
		}
		if installed.CatalogRoot == "" || installed.ScenarioManifests <= 0 {
			evidence = append(evidence, "full_catalog: absent")
		}
		if installed.CanonicalExecutable == "" {
			evidence = append(evidence, "canonical_cli: absent")
		}
		return &Support{Supported: false, Unsupported: &Unsupported{
			Code: "full_local_install_required", Platform: target,
			Reason:   "This computer does not have a proven full local installation (source, full catalog, canonical Vrooli command and a non-minimal release profile).",
			Action:   "Keep apps on demand. Signed minimal media and packaged minimal desktops do not include full host ownership; use a full local installation for managed host continuity.",
			Evidence: evidence,
		}}
	}
	if target.OS == "windows" {
		if unsupported := windowsOwnerRequirement(target); unsupported != nil {
			return &Support{Supported: false, Unsupported: unsupported}
		}
	}
	if supervisor == nil {
		return &Support{Supported: false, Unsupported: &Unsupported{
			Code: "supervisor_owner_unavailable", Platform: target,
			Reason:   "No local account runtime supervisor owner is available on this computer.",
			Action:   "Keep apps on demand; no background service or machine change was made.",
			Evidence: []string{"runtime_supervisor_owner: absent"},
		}}
	}
	plan, err := supervisor.Describe(ctx)
	if err != nil {
		return &Support{Supported: false, Unsupported: &Unsupported{
			Code: "supervisor_owner_not_ready", Platform: target,
			Reason:   "The local account runtime supervisor owner is not ready: " + err.Error(),
			Action:   "Keep apps on demand; no background service or machine change was made.",
			Evidence: []string{"runtime_supervisor_owner: not-ready"},
		}}
	}
	if unsupported := validateSupervisorPlan(target, plan); unsupported != nil {
		return &Support{Supported: false, Unsupported: unsupported}
	}
	return &Support{Supported: true}
}

func windowsOwnerRequirement(target Target) *Unsupported {
	if target.OS != "windows" {
		return nil
	}
	if !platformSupportsNativeOperatorTask() {
		return &Unsupported{
			Code: "windows_local_supervisor_owner_unavailable", Platform: target,
			Reason:   "Windows Task Scheduler is unavailable for the reviewed local account boot task.",
			Action:   "Keep apps on demand; no background service or machine change was made.",
			Evidence: []string{"platform: windows", "task_scheduler: unavailable", "elevation_required: true"},
		}
	}
	return nil
}

// platformSupportsNativeOperatorTask is a seam so isolated tests can describe
// owner readiness without touching Task Scheduler. Production asks the
// existing native service owner whether its machine-scoped boot task exists.
var platformSupportsNativeOperatorTask = func() bool {
	return platform.SupportsService(false)
}

func validateSupervisorPlan(target Target, supervisor SupervisorPlan) *Unsupported {
	if supervisor.UnitName == "" || !validDigest(supervisor.ExecutableSHA256) || !supervisor.StartsAtLogin {
		return &Unsupported{
			Code: "supervisor_owner_not_ready", Platform: target,
			Reason:   "The runtime supervisor owner did not describe a starts-at-login supervisor with a verifiable executable.",
			Action:   "Keep apps on demand; no background service was installed.",
			Evidence: []string{"unit: " + supervisor.UnitName, "starts_at_login: " + fmt.Sprint(supervisor.StartsAtLogin)},
		}
	}
	switch supervisor.OwnerKind {
	case OwnerKindUserService:
		if supervisor.Scope != "user" || supervisor.ElevationRequired {
			return &Unsupported{
				Code: "supervisor_not_local_account_owner", Platform: target,
				Reason:   "The per-user runtime supervisor owner is not a no-elevation user-scoped service.",
				Action:   "Keep apps on demand; no background service was installed.",
				Evidence: []string{"scope: " + supervisor.Scope, "elevation_required: " + fmt.Sprint(supervisor.ElevationRequired)},
			}
		}
	case OwnerKindWindowsOperatorBootTask:
		if target.OS != "windows" || supervisor.Scope != "machine" || !supervisor.ElevationRequired {
			return &Unsupported{
				Code: "supervisor_not_local_account_owner", Platform: target,
				Reason:   "The Windows local account boot task must be an explicit elevated machine boot task that runs as this account, never a silent fallback.",
				Action:   "Keep apps on demand; no background service was installed.",
				Evidence: []string{"platform: " + target.OS, "scope: " + supervisor.Scope, "elevation_required: " + fmt.Sprint(supervisor.ElevationRequired)},
			}
		}
	default:
		return &Unsupported{
			Code: "supervisor_not_local_account_owner", Platform: target,
			Reason:   "The runtime supervisor owner is not a reviewed local account owner.",
			Action:   "Keep apps on demand; no background service was installed.",
			Evidence: []string{"owner_kind: " + supervisor.OwnerKind, "scope: " + supervisor.Scope},
		}
	}
	return nil
}

func normalizeTarget(target Target) Target {
	if target.OS == "" {
		target.OS = runtime.GOOS
	}
	if target.Arch == "" {
		target.Arch = runtime.GOARCH
	}
	return target
}

func (s *Service) target() Target { return normalizeTarget(s.cfg.Target) }

func (s *Service) unsupported() *Unsupported {
	if s.cfg.Support != nil {
		if s.cfg.Support.Supported {
			return nil
		}
		if s.cfg.Support.Unsupported != nil {
			return s.cfg.Support.Unsupported
		}
		return &Unsupported{
			Code: "managed_host_unsupported", Platform: s.target(),
			Reason: "This computer has no supported managed host supervisor or data owner.",
			Action: "Keep apps on demand; no background service was installed.",
		}
	}
	return PlatformSupport(s.target(), false)
}

func (s *Service) ready() error {
	if strings.TrimSpace(s.cfg.StateDir) == "" || strings.TrimSpace(s.cfg.Principal) == "" || s.cfg.Host == nil || s.cfg.Supervisor == nil {
		return errors.New("managed host is not configured for this computer")
	}
	return nil
}

func validRequest(req Request) error {
	if req.Desired != DesiredRunning && req.Desired != DesiredOnDemand {
		return fmt.Errorf("%q is not a managed host choice; use %s or %s", req.Desired, DesiredRunning, DesiredOnDemand)
	}
	return nil
}

func validDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// statusFromRecord returns the summary status fields for a missing or
// reverted record.
func (s *Service) baseStatus(record *Enrollment) Status {
	status := Status{Supported: true, State: StateOnDemand, Health: HealthOK}
	if record != nil {
		status.Revision = record.Revision
		status.Enrollment = record
	}
	return status
}

func (s *Service) unsupportedStatus(u *Unsupported) Status {
	return Status{
		Supported: false, Unsupported: u, State: StateOnDemand, Health: HealthUnsupported,
		Detail: u.Reason, Remediation: u.Action,
	}
}

// Status is read-only. It reports health, divergence from the durable data
// ownership contract, pending interrupted changes and boot recovery need.
func (s *Service) Status(ctx context.Context) (Status, error) {
	if u := s.unsupported(); u != nil {
		return s.unsupportedStatus(u), nil
	}
	if err := s.ready(); err != nil {
		return Status{}, err
	}
	pending, hasPending, err := readPending(s.cfg.StateDir)
	if err != nil {
		return Status{}, err
	}
	record, found, err := readEnrollment(s.cfg.StateDir)
	if err != nil {
		return Status{}, err
	}
	if hasPending {
		status := s.baseStatus(record)
		status.State, status.Health, status.Pending = StatePending, HealthDegraded, true
		status.Detail = "An earlier managed host change was interrupted before it finished."
		status.Remediation = "Review the same change and confirm it again, or return to private operation."
		if record == nil {
			status.CurrentState = pending.Plan.CurrentState
		}
		return status, nil
	}
	if !found {
		status := Status{Supported: true, State: StateOnDemand, Health: HealthOK}
		status.Detail = "This computer runs apps only when you open them."
		return status, nil
	}
	if record.State == StateReverted {
		status := s.baseStatus(record)
		status.Detail = "This computer returned to private operation. Apps and saved data are unchanged."
		return status, nil
	}
	status := s.baseStatus(record)
	if record.Principal != s.cfg.Principal {
		status.State, status.Health = StateDiverged, HealthDegraded
		status.Detail = "This managed host enrollment belongs to another account."
		status.Remediation = "Return to private operation from the account that enrolled it, or review the managed host again."
		return status, nil
	}
	if record.Target != s.target() || !validDigest(record.ReviewSHA256) {
		status.State, status.Health = StateDiverged, HealthDegraded
		status.Detail = "The saved managed host receipt no longer matches this computer or its reviewed plan."
		status.Remediation = "Review the managed host again or return to private operation. Saved data is not touched."
		return status, nil
	}
	currentSupervisor, describeErr := s.cfg.Supervisor.Describe(ctx)
	if describeErr != nil || !sameSupervisorPlan(record.Supervisor, currentSupervisor) {
		status.State, status.Health = StateDiverged, HealthDegraded
		status.Detail = "The installed runtime supervisor or Vrooli binary changed after it was reviewed and enrolled."
		status.Remediation = "Review the managed host again or return to private operation. The saved data and app modes are not changed."
		return status, nil
	}
	boot := s.bootID()
	status.BootChanged = boot != "" && record.BootID != "" && boot != record.BootID
	apps, err := s.cfg.Host.Apps(ctx)
	if err != nil {
		return Status{}, fmt.Errorf("inspect apps for managed host status: %w", err)
	}
	byID := make(map[string]App, len(apps))
	for _, app := range apps {
		byID[app.ID] = app
	}
	for _, enrolled := range record.Apps {
		owner, err := s.cfg.Host.Data(ctx, enrolled.App)
		if err != nil || !sameOwner(enrolled, owner) {
			status.State, status.Health = StateDiverged, HealthDegraded
			status.Detail = fmt.Sprintf("Saved data ownership for %s changed after it was selected.", enrolled.App)
			status.Remediation = "Review the managed host again or return to private operation. Saved data is not touched."
			return status, nil
		}
		app, ok := byID[enrolled.App]
		if !ok {
			status.State, status.Health = StateDiverged, HealthDegraded
			status.Detail = fmt.Sprintf("%s is no longer installed for this managed host.", enrolled.App)
			status.Remediation = "Review the managed host to update the selected apps or return to private operation."
			return status, nil
		}
		if !status.BootChanged && !app.Locked && app.Mode != operatorstate.ModeAlwaysOn {
			status.State, status.Health = StateDiverged, HealthDegraded
			status.Detail = fmt.Sprintf("%s is no longer set to stay on.", enrolled.App)
			status.Remediation = "Set it to stay on again, review the managed host, or return to private operation."
			return status, nil
		}
	}
	health, err := s.cfg.Supervisor.Status(ctx)
	if err != nil {
		status.State, status.Health = StateStopped, HealthDegraded
		status.Detail = "The per-user background runtime status could not be read: " + err.Error()
		status.Remediation = "Reconcile the managed host or return to private operation."
		return status, nil
	}
	status.Supervisor = health
	if health.State != "running" {
		status.State, status.Health = StateStopped, HealthDegraded
		if status.BootChanged {
			status.Detail = "The computer restarted and the per-user background runtime is not running yet."
		} else if strings.TrimSpace(health.Detail) != "" {
			status.Detail = health.Detail
		} else {
			status.Detail = "The per-user background runtime is not running."
		}
		status.Remediation = "Reconcile the managed host to restore the background runtime, or return to private operation."
		return status, nil
	}
	if status.BootChanged {
		status.State, status.Health = StateStopped, HealthDegraded
		status.Detail = "The computer restarted; the managed host has not yet verified the selected apps."
		status.Remediation = "Reconcile the managed host to restore the selected apps."
		return status, nil
	}
	status.State, status.Health = StateRunning, HealthOK
	status.Detail = fmt.Sprintf("Watching %d selected app(s) in the background as this account.", len(record.Apps))
	return status, nil
}

func sameOwner(enrolled EnrolledApp, owner DataOwner) bool {
	return enrolled.OwnerKind == owner.Kind && enrolled.Binding == owner.Binding && enrolled.Publisher == owner.Publisher
}

// Review computes a read-only immutable plan. It mutates no installation or
// enrollment state. An unsupported target returns typed Unsupported evidence.
func (s *Service) Review(ctx context.Context, req Request) (Plan, error) {
	if err := validRequest(req); err != nil {
		return Plan{}, err
	}
	if u := s.unsupported(); u != nil {
		plan := Plan{
			SchemaVersion: SchemaVersion, Action: ActionNone, Desired: req.Desired,
			Supported: false, Unsupported: u, Target: s.target(), Principal: s.cfg.Principal,
		}
		return sealPlan(plan), u
	}
	if err := s.ready(); err != nil {
		return Plan{}, err
	}
	pending, found, err := readPending(s.cfg.StateDir)
	if err != nil {
		return Plan{}, err
	}
	if found && pending.Request == req {
		if err := s.verifyPending(ctx, *pending); err != nil {
			return Plan{}, err
		}
		return pending.Plan, nil
	}
	return s.derive(ctx, req)
}

func (s *Service) currentRecord() (*Enrollment, uint64, string, error) {
	record, found, err := readEnrollment(s.cfg.StateDir)
	if err != nil {
		return nil, 0, "", err
	}
	if !found {
		return nil, 0, StateOnDemand, nil
	}
	state := StateOnDemand
	if record.State == StateRunning {
		state = StateRunning
	}
	return record, record.Revision, state, nil
}

func (s *Service) verifyPending(ctx context.Context, pending pendingRecord) error {
	_, revision, state, err := s.currentRecord()
	if err != nil {
		return err
	}
	plan := pending.Plan
	if plan.Principal != s.cfg.Principal || plan.Target != s.target() || plan.CurrentRevision != revision || plan.CurrentState != state {
		return ErrStaleReview
	}
	supervisor, err := s.cfg.Supervisor.Describe(ctx)
	if err != nil || !sameSupervisorPlan(plan.Supervisor, supervisor) {
		return ErrStaleReview
	}
	apps, err := s.cfg.Host.Apps(ctx)
	if err != nil {
		return err
	}
	byID := make(map[string]App, len(apps))
	for _, app := range apps {
		byID[app.ID] = app
	}
	for _, app := range plan.Apps {
		if _, ok := byID[app.App]; !ok {
			return ErrStaleReview
		}
		owner, err := s.cfg.Host.Data(ctx, app.App)
		if err != nil || owner.Kind != app.OwnerKind || owner.Binding != app.Binding || owner.Publisher != app.Publisher {
			return ErrStaleReview
		}
	}
	if plan.Action == ActionEnable || plan.Action == ActionUpdate {
		allowed := make(map[string]bool, len(plan.Apps)+len(plan.RemovedApps))
		for _, app := range plan.Apps {
			allowed[app.App] = true
		}
		for _, app := range plan.RemovedApps {
			allowed[app] = true
		}
		for _, app := range apps {
			if !app.Locked && app.Mode == operatorstate.ModeAlwaysOn && !allowed[app.ID] {
				return ErrStaleReview
			}
		}
	}
	return nil
}

func sameSupervisorPlan(a, b SupervisorPlan) bool {
	return a.UnitName == b.UnitName && a.UnitPath == b.UnitPath && a.Scope == b.Scope && a.OwnerKind == b.OwnerKind &&
		a.Executable == b.Executable && a.ExecutableSHA256 == b.ExecutableSHA256 &&
		a.ExecutableBytes == b.ExecutableBytes && a.LogPath == b.LogPath &&
		a.StartsAtLogin == b.StartsAtLogin && a.Restart == b.Restart &&
		a.MemoryReserve == b.MemoryReserve && a.ElevationRequired == b.ElevationRequired
}

func (s *Service) derive(ctx context.Context, req Request) (Plan, error) {
	record, revision, currentState, err := s.currentRecord()
	if err != nil {
		return Plan{}, err
	}
	plan := Plan{
		SchemaVersion: SchemaVersion, Desired: req.Desired, Supported: true,
		Target: s.target(), Principal: s.cfg.Principal, CurrentRevision: revision, CurrentState: currentState,
	}
	if req.Desired == DesiredOnDemand {
		if record == nil || record.State != StateRunning {
			plan.Action = ActionNone
			plan.Controls = controlsFor(DesiredOnDemand, SupervisorPlan{OwnerKind: OwnerKindUserService})
			return sealPlan(plan), nil
		}
		plan.Action = ActionRevert
		plan.Supervisor = record.Supervisor
		plan.Apps = make([]PlanApp, 0, len(record.Apps))
		var bytes uint64
		for _, enrolled := range record.Apps {
			app := PlanApp{App: enrolled.App, Mode: enrolled.Mode, OwnerKind: enrolled.OwnerKind, Binding: enrolled.Binding, Publisher: enrolled.Publisher}
			if owner, err := s.cfg.Host.Data(ctx, enrolled.App); err == nil {
				app.DataBytes = owner.DataBytes
				bytes += owner.DataBytes
			}
			plan.Apps = append(plan.Apps, app)
		}
		slices.SortFunc(plan.Apps, func(a, b PlanApp) int { return strings.Compare(a.App, b.App) })
		plan.Costs = Costs{
			Scope: record.Supervisor.Scope, ElevationRequired: record.Supervisor.ElevationRequired, SelectedApps: 0, SavedDataBytes: bytes,
			SupervisorExecutableBytes: record.Supervisor.ExecutableBytes, SupervisorLogPath: record.Supervisor.LogPath,
		}
		plan.Controls = controlsFor(DesiredOnDemand, record.Supervisor)
		return sealPlan(plan), nil
	}

	apps, err := s.cfg.Host.Apps(ctx)
	if err != nil {
		return Plan{}, fmt.Errorf("inspect apps for managed host review: %w", err)
	}
	selected := make([]App, 0, len(apps))
	for _, app := range apps {
		if !app.Locked && app.Mode == operatorstate.ModeAlwaysOn {
			selected = append(selected, app)
		}
	}
	slices.SortFunc(selected, func(a, b App) int { return strings.Compare(a.ID, b.ID) })
	planApps := make([]PlanApp, 0, len(selected))
	var dataBytes uint64
	for _, app := range selected {
		owner, err := s.cfg.Host.Data(ctx, app.ID)
		if err != nil {
			var unsupported *Unsupported
			if errors.As(err, &unsupported) {
				return Plan{}, unsupported
			}
			return Plan{}, fmt.Errorf("verify saved data owner for %s: %w", app.ID, err)
		}
		if !validDigest(owner.Binding) || owner.Kind == "" {
			return Plan{}, &Unsupported{
				Code: "no_supported_data_owner", Platform: s.target(),
				Reason:   fmt.Sprintf("Saved data for %s has no supported durable owner.", app.ID),
				Action:   "Keep this app on demand or repair its data owner before enabling the background host.",
				Evidence: []string{"app: " + app.ID, "data_owner: missing"},
			}
		}
		planApps = append(planApps, PlanApp{
			App: app.ID, Mode: string(operatorstate.ModeAlwaysOn), OwnerKind: owner.Kind,
			Binding: owner.Binding, Publisher: owner.Publisher, DataBytes: owner.DataBytes,
		})
		dataBytes += owner.DataBytes
	}
	plan.Apps = planApps
	supervisor, err := s.cfg.Supervisor.Describe(ctx)
	if err != nil {
		return Plan{}, fmt.Errorf("describe per-user runtime supervisor: %w", err)
	}
	if unsupported := validateSupervisorPlan(s.target(), supervisor); unsupported != nil {
		return Plan{}, unsupported
	}
	plan.Supervisor = supervisor
	plan.Costs = Costs{
		BackgroundProcesses: 1, StartsAtLogin: supervisor.StartsAtLogin, ElevationRequired: supervisor.ElevationRequired,
		NetworkAccess: false, Pairing: false, Scope: supervisor.Scope, SelectedApps: len(planApps),
		SavedDataBytes: dataBytes, SupervisorExecutableBytes: supervisor.ExecutableBytes,
		SupervisorLogPath: supervisor.LogPath,
	}
	plan.Controls = controlsFor(DesiredRunning, supervisor)
	if record != nil && record.State == StateRunning {
		if sameEnrollment(record, plan.Apps, plan.Supervisor) {
			plan.Action = ActionNone
		} else {
			plan.Action = ActionUpdate
			selectedIDs := make(map[string]bool, len(plan.Apps))
			for _, app := range plan.Apps {
				selectedIDs[app.App] = true
			}
			for _, enrolled := range record.Apps {
				if !selectedIDs[enrolled.App] {
					plan.RemovedApps = append(plan.RemovedApps, enrolled.App)
				}
			}
			slices.Sort(plan.RemovedApps)
		}
	} else {
		plan.Action = ActionEnable
	}
	return sealPlan(plan), nil
}

func sameEnrollment(record *Enrollment, apps []PlanApp, supervisor SupervisorPlan) bool {
	if len(record.Apps) != len(apps) || !sameSupervisorPlan(record.Supervisor, supervisor) {
		return false
	}
	for i := range apps {
		if record.Apps[i].App != apps[i].App || record.Apps[i].OwnerKind != apps[i].OwnerKind ||
			record.Apps[i].Binding != apps[i].Binding || record.Apps[i].Publisher != apps[i].Publisher {
			return false
		}
	}
	return true
}

func controlsFor(desired string, supervisor SupervisorPlan) []Control {
	elevated := supervisor.ElevationRequired && supervisor.OwnerKind == OwnerKindWindowsOperatorBootTask
	if desired == DesiredOnDemand {
		remove := Control{ID: "remove_user_service", Label: "Only the per-user background process is removed", Detail: "The current account's per-user runtime service is removed; no machine task, administrator right or network change is made."}
		if elevated {
			remove = Control{ID: "remove_user_service", Label: "Only the reviewed account boot task is removed", Detail: "The reviewed Windows local account boot task is removed after administrator approval; no system service, app or network change is made."}
		}
		return []Control{
			{ID: "keep_apps", Label: "Apps stay installed", Detail: "Apps open when you need them; nothing is uninstalled."},
			{ID: "keep_data", Label: "Saved data stays", Detail: "Every app keeps its saved data in its existing owner; nothing is copied, moved or deleted."},
			remove,
		}
	}
	controls := []Control{
		{ID: "revert", Label: "Return to private operation", Detail: "Stop watching apps and remove only the per-user background process; apps and saved data stay."},
		{ID: "data_owner", Label: "Saved data keeps its owner", Detail: "Selected apps keep their saved data in their existing durable owner; nothing is copied or moved."},
		{ID: "no_network", Label: "No pairing or network access", Detail: "Distinct from Bridge/network enrollment: no controller, invite, pairing or network exposure is created."},
		{ID: "restart", Label: "Survives sleep and restart", Detail: "Starts with this computer and the existing runtime supervisor restores the selected always-on apps after a restart."},
	}
	if elevated {
		controls = append(controls[:2], append([]Control{{ID: "elevated_boot_task", Label: "Runs as you after one administrator approval", Detail: "Registers one per-computer Windows boot task for this account after an explicit administrator approval. The task uses least privilege and stores no password; it never runs as SYSTEM."}}, controls[2:]...)...)
	} else {
		controls = append(controls, Control{ID: "no_elevation", Label: "Runs as you", Detail: "Runs only in your account. No administrator rights, machine task or system service is requested."})
	}
	return controls
}

func sealPlan(plan Plan) Plan {
	copyPlan := plan
	copyPlan.ReviewSHA256 = ""
	copyPlan.Costs.SavedDataBytes = 0
	if copyPlan.Apps == nil {
		copyPlan.Apps = []PlanApp{}
	}
	apps := make([]PlanApp, len(copyPlan.Apps))
	copy(apps, copyPlan.Apps)
	for i := range apps {
		apps[i].DataBytes = 0
	}
	copyPlan.Apps = apps
	raw, _ := json.Marshal(copyPlan)
	sum := sha256.Sum256(raw)
	plan.ReviewSHA256 = hex.EncodeToString(sum[:])
	return plan
}

// Confirm executes only the exact reviewed plan. It refuses stale digests and
// writes a durable pending marker before effects so an interruption can resume
// the same plan without reinterpreting changed state.
func (s *Service) Confirm(ctx context.Context, req ConfirmRequest) (Outcome, error) {
	if err := validRequest(req.Request); err != nil {
		return Outcome{}, err
	}
	if u := s.unsupported(); u != nil {
		return Outcome{Action: ActionNone, Status: s.unsupportedStatus(u)}, u
	}
	if err := s.ready(); err != nil {
		return Outcome{}, err
	}
	if !validDigest(req.ReviewSHA256) {
		return Outcome{}, ErrStaleReview
	}
	var outcome Outcome
	err := withStateLock(ctx, s.cfg.StateDir, func() error {
		pending, hasPending, err := readPending(s.cfg.StateDir)
		if err != nil {
			return err
		}
		var plan Plan
		if hasPending {
			if pending.Request != req.Request || pending.Plan.ReviewSHA256 != req.ReviewSHA256 {
				return ErrStaleReview
			}
			if err := s.verifyPending(ctx, *pending); err != nil {
				return err
			}
			plan = pending.Plan
		} else {
			plan, err = s.derive(ctx, req.Request)
			if err != nil {
				return err
			}
			if plan.ReviewSHA256 != req.ReviewSHA256 {
				return ErrStaleReview
			}
		}
		if plan.Action == ActionNone {
			status, err := s.Status(ctx)
			if err != nil {
				return err
			}
			outcome = Outcome{Unchanged: true, Action: plan.Action, Status: status}
			return nil
		}
		if !hasPending {
			if err := writePending(s.cfg.StateDir, pendingRecord{SchemaVersion: SchemaVersion, Request: req.Request, Plan: plan}); err != nil {
				return err
			}
		}
		if err := s.apply(ctx, plan); err != nil {
			return err
		}
		record, err := s.recordFor(ctx, plan)
		if err != nil {
			return err
		}
		if err := writeEnrollment(s.cfg.StateDir, record); err != nil {
			return err
		}
		if err := removePending(s.cfg.StateDir); err != nil {
			return err
		}
		status, err := s.Status(ctx)
		if err != nil {
			return err
		}
		outcome = Outcome{Action: plan.Action, Enrollment: record, Status: status}
		return nil
	})
	return outcome, err
}

func (s *Service) apply(ctx context.Context, plan Plan) error {
	switch plan.Action {
	case ActionEnable, ActionUpdate:
		health, err := s.cfg.Supervisor.Install(ctx, plan.Supervisor)
		if err != nil {
			return fmt.Errorf("install per-user runtime supervisor: %w", err)
		}
		if health.State != "running" {
			return fmt.Errorf("the per-user runtime supervisor did not start: %s", health.Detail)
		}
		for _, app := range plan.Apps {
			if err := s.cfg.Host.SetMode(ctx, app.App, operatorstate.ModeAlwaysOn); err != nil {
				return fmt.Errorf("set %s to stay on: %w", app.App, err)
			}
		}
		for _, id := range plan.RemovedApps {
			app, err := s.findApp(ctx, id)
			if err != nil {
				return err
			}
			if app != nil && !app.Locked && app.Mode == operatorstate.ModeAlwaysOn {
				if err := s.cfg.Host.SetMode(ctx, id, operatorstate.ModeWhenNeeded); err != nil {
					return fmt.Errorf("return %s to on demand: %w", id, err)
				}
			}
		}
	case ActionRevert:
		if _, err := s.cfg.Supervisor.Uninstall(ctx, plan.Supervisor); err != nil {
			return fmt.Errorf("remove per-user runtime supervisor: %w", err)
		}
		apps, err := s.cfg.Host.Apps(ctx)
		if err != nil {
			return fmt.Errorf("inspect apps before returning to private operation: %w", err)
		}
		byID := make(map[string]App, len(apps))
		for _, app := range apps {
			byID[app.ID] = app
		}
		for _, app := range plan.Apps {
			current, ok := byID[app.App]
			if ok && !current.Locked && current.Mode == operatorstate.ModeAlwaysOn {
				if err := s.cfg.Host.SetMode(ctx, app.App, operatorstate.ModeWhenNeeded); err != nil {
					return fmt.Errorf("return %s to on demand: %w", app.App, err)
				}
			}
		}
	default:
		return fmt.Errorf("unsupported managed host action %q", plan.Action)
	}
	return nil
}

func (s *Service) findApp(ctx context.Context, id string) (*App, error) {
	apps, err := s.cfg.Host.Apps(ctx)
	if err != nil {
		return nil, err
	}
	for _, app := range apps {
		if app.ID == id {
			copyApp := app
			return &copyApp, nil
		}
	}
	return nil, nil
}

func (s *Service) recordFor(ctx context.Context, plan Plan) (*Enrollment, error) {
	previous, found, err := readEnrollment(s.cfg.StateDir)
	if err != nil {
		return nil, err
	}
	now := s.now()
	record := &Enrollment{
		SchemaVersion: SchemaVersion, Kind: Kind, Target: s.target(), Principal: s.cfg.Principal,
		Supervisor: plan.Supervisor, ReviewSHA256: plan.ReviewSHA256, UpdatedAt: now, BootID: s.bootID(),
	}
	if found {
		record.Revision = previous.Revision + 1
		record.CreatedAt = previous.CreatedAt
		record.ConfirmedAt = previous.ConfirmedAt
		record.RecoveryCount = previous.RecoveryCount
	} else {
		record.Revision = 1
		record.CreatedAt = now
	}
	if plan.Action == ActionRevert {
		record.State = StateReverted
		record.RevertedAt = now
		if found {
			record.Apps = append([]EnrolledApp(nil), previous.Apps...)
		}
	} else {
		record.State = StateRunning
		record.ConfirmedAt = now
		record.Apps = make([]EnrolledApp, 0, len(plan.Apps))
		for _, app := range plan.Apps {
			record.Apps = append(record.Apps, EnrolledApp{
				App: app.App, Mode: app.Mode, OwnerKind: app.OwnerKind, Binding: app.Binding, Publisher: app.Publisher,
			})
		}
	}
	return record, nil
}

// Reconcile restores continuity after a computer restart or dead background
// runtime. It verifies that the account and every selected app's data owner
// still match the enrollment; any divergence is refused without mutation.
func (s *Service) Reconcile(ctx context.Context) (Recovery, error) {
	if u := s.unsupported(); u != nil {
		return Recovery{Status: s.unsupportedStatus(u)}, u
	}
	if err := s.ready(); err != nil {
		return Recovery{}, err
	}
	// A plain installation with no enrollment or pending change must not get a
	// state directory, lock or supervisor lookup on startup.
	if _, found, err := readEnrollment(s.cfg.StateDir); err != nil {
		return Recovery{}, err
	} else if !found {
		if _, pending, err := readPending(s.cfg.StateDir); err != nil {
			return Recovery{}, err
		} else if !pending {
			status, err := s.Status(ctx)
			return Recovery{Status: status}, err
		}
	}
	var recovery Recovery
	err := withStateLock(ctx, s.cfg.StateDir, func() error {
		if _, hasPending, err := readPending(s.cfg.StateDir); err != nil {
			return err
		} else if hasPending {
			status, err := s.Status(ctx)
			if err != nil {
				return err
			}
			recovery.Status = status
			return nil
		}
		record, found, err := readEnrollment(s.cfg.StateDir)
		if err != nil {
			return err
		}
		if !found || record.State != StateRunning {
			status, err := s.Status(ctx)
			if err != nil {
				return err
			}
			recovery.Status = status
			return nil
		}
		if record.Principal != s.cfg.Principal || record.Target != s.target() || !validDigest(record.ReviewSHA256) {
			status, err := s.Status(ctx)
			if err != nil {
				return err
			}
			recovery.Status = status
			return nil
		}
		currentSupervisor, describeErr := s.cfg.Supervisor.Describe(ctx)
		if describeErr != nil || !sameSupervisorPlan(record.Supervisor, currentSupervisor) {
			status, err := s.Status(ctx)
			if err != nil {
				return err
			}
			recovery.Status = status
			return nil
		}
		for _, enrolled := range record.Apps {
			owner, err := s.cfg.Host.Data(ctx, enrolled.App)
			if err != nil || !sameOwner(enrolled, owner) {
				status, err := s.Status(ctx)
				if err != nil {
					return err
				}
				recovery.Status = status
				return nil
			}
		}
		boot := s.bootID()
		bootChanged := boot != "" && record.BootID != "" && boot != record.BootID
		health, healthErr := s.cfg.Supervisor.Status(ctx)
		needsRestart := bootChanged || healthErr != nil || health.State != "running"
		if !needsRestart {
			recovery.Status, err = s.Status(ctx)
			return err
		}
		if _, err := s.cfg.Supervisor.Install(ctx, record.Supervisor); err != nil {
			return fmt.Errorf("restore per-user runtime supervisor: %w", err)
		}
		apps, err := s.cfg.Host.Apps(ctx)
		if err != nil {
			return fmt.Errorf("inspect apps during managed host recovery: %w", err)
		}
		byID := make(map[string]App, len(apps))
		for _, app := range apps {
			byID[app.ID] = app
		}
		for _, enrolled := range record.Apps {
			app, ok := byID[enrolled.App]
			if !ok {
				continue
			}
			if !app.Locked && app.Mode != operatorstate.ModeAlwaysOn {
				if err := s.cfg.Host.SetMode(ctx, enrolled.App, operatorstate.ModeAlwaysOn); err != nil {
					return fmt.Errorf("restore %s to stay on: %w", enrolled.App, err)
				}
				recovery.RestoredApps = append(recovery.RestoredApps, enrolled.App)
			}
		}
		record.BootID = boot
		record.Revision++
		record.RecoveryCount++
		record.LastRecoveredAt = s.now()
		record.UpdatedAt = record.LastRecoveredAt
		if err := writeEnrollment(s.cfg.StateDir, record); err != nil {
			return err
		}
		status, err := s.Status(ctx)
		if err != nil {
			return err
		}
		recovery.Recovered = true
		recovery.Reinstalled = true
		recovery.BootID = boot
		recovery.Status = status
		return nil
	})
	return recovery, err
}
