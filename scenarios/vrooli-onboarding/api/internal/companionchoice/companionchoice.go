// Package companionchoice owns the separate, per-account choice to make this
// computer available for desktop sessions. It is off by default, never grants
// access, and only reconciles an existing user-scoped Bridge agent service when
// a matching verified companion and the existing permission model allow it.
package companionchoice

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/config"
)

const (
	StateOff         = "off"
	StateAvailable   = "available"
	StateBlocked     = "blocked"
	StateUnsupported = "unsupported"

	ActionEnable   = "enable"
	ActionDisable  = "disable"
	ActionNoChange = "no_change"
	ActionBlocked  = "blocked"

	BlockerUnsupportedPlatform    = "unsupported_platform"
	BlockerPolicyUnreadable       = "policy_unreadable"
	BlockerPolicyAccountMismatch  = "policy_account_mismatch"
	BlockerRuntimeUnreadable      = "runtime_unreadable"
	BlockerManagedLookOnly        = "managed_connection_look_only"
	BlockerCompanionNotVerified   = "companion_not_verified"
	BlockerCompanionNotInstalled  = "companion_not_installed"
	BlockerCompanionNotAvailable  = "companion_not_available"
	BlockerCompanionChanged       = "companion_changed"
	BlockerAgentServiceMissing    = "agent_service_missing"
	BlockerAgentServiceNotUser    = "agent_service_not_user_scoped"
	BlockerAgentServiceAttention  = "agent_service_needs_attention"
	BlockerAgentServiceNotApplied = "agent_service_not_opted_in"
	BlockerAgentServiceStillOn    = "agent_service_still_opted_in"

	policySchemaVersion = 1
)

// Blocker says exactly why availability cannot be enabled and which supported
// setup path remains. It never names a workaround.
type Blocker struct {
	Code      string
	Detail    string
	SetupPath string
	Retryable bool
}

// Companion is the matching verified companion identity.
type Companion struct {
	Verified       bool
	Version        string
	SHA256         string
	ReleaseVersion string
	BlockerCode    string
	Detail         string
	SetupPath      string
}

// RuntimeObservation is what the local release authority proves read-only.
type RuntimeObservation struct {
	Managed        bool
	ReleaseVersion string
	Companion      Companion
}

// Runtime inspects the current account's installed release and companion.
type Runtime interface {
	Inspect(ctx context.Context, home string) (RuntimeObservation, error)
}

// AgentService is the observed state of the existing user-scoped Bridge agent
// service. It is never a general command or launch surface.
type AgentService struct {
	Name       string
	Installed  bool
	Configured bool
	Running    bool
	OptedIn    bool
	UserScoped bool
	Detail     string
}

// ServiceOwner observes and reconciles only the existing user-scoped agent
// service through its own fixed service path.
type ServiceOwner interface {
	Inspect(ctx context.Context, home, stateDir string) (AgentService, error)
	Reconcile(ctx context.Context, home, stateDir string, enabled bool) (AgentService, error)
}

// Platform is the target computer type.
type Platform struct {
	OS   string
	Arch string
}

// Config connects the choice to the current account and its read-only owners.
type Config struct {
	Platform  Platform
	Home      func() (string, error)
	StateDir  func() (string, error)
	Runtime   Runtime
	Agent     ServiceOwner
	Authorize func(context.Context) error
	Now       func() time.Time
}

// Status is the complete read-only UI status for this choice.
type Status struct {
	Supported                bool
	State                    string
	Selected                 bool
	PolicyRevision           string
	CompanionVerified        bool
	CompanionVersion         string
	CompanionSHA256          string
	ReleaseVersion           string
	AgentServiceInstalled    bool
	AgentServiceRunning      bool
	AgentServiceOptedIn      bool
	AgentServiceName         string
	ManagedConnection        bool
	Blockers                 []Blocker
	CanEnable                bool
	CanDisable               bool
	RequiresLocalOwnerPrompt bool
	GrantsAccess             bool
	Detail                   string
}

// Plan is the immutable review of one choice transition.
type Plan struct {
	Available                bool
	Action                   string
	Summary                  string
	State                    string
	Blockers                 []Blocker
	ReviewSHA256             string
	RestartsAgentService     bool
	RequiresLocalOwnerPrompt bool
	GrantsAccess             bool
	CompanionVerified        bool
	CompanionSHA256          string
	CompanionVersion         string
	PolicyRevision           string
}

type InvalidError struct{ Message string }

func (e *InvalidError) Error() string { return e.Message }

type RefusedError struct {
	Message string
	Cause   error
}

func (e *RefusedError) Error() string { return e.Message }
func (e *RefusedError) Unwrap() error { return e.Cause }

type Service struct {
	cfg Config
}

func New(cfg Config) *Service {
	if cfg.Platform.OS == "" {
		cfg.Platform.OS = runtime.GOOS
	}
	if cfg.Platform.Arch == "" {
		cfg.Platform.Arch = runtime.GOARCH
	}
	if cfg.Home == nil {
		cfg.Home = config.HomeDir
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Service{cfg: cfg}
}

func (s *Service) supported() bool {
	return s.cfg.Platform.OS == "windows" && s.cfg.Platform.Arch == "amd64"
}

func (s *Service) home() (string, error) {
	home, err := s.cfg.Home()
	if err != nil {
		return "", err
	}
	home = filepath.Clean(strings.TrimSpace(home))
	if !filepath.IsAbs(home) {
		return "", errors.New("this account has no absolute home folder")
	}
	return home, nil
}

func (s *Service) stateDir() (string, error) {
	if s.cfg.StateDir == nil {
		return "", errors.New("the Bridge agent state folder is not available")
	}
	raw, err := s.cfg.StateDir()
	if err != nil {
		return "", errors.New("the Bridge agent state folder is not available")
	}
	dir := filepath.Clean(strings.TrimSpace(raw))
	if !filepath.IsAbs(dir) {
		return "", errors.New("the Bridge agent state folder is not available")
	}
	return dir, nil
}

func policyPath(home string) string {
	return filepath.Join(nodestate.RuntimeDir(home), "companion-choice.json")
}

type policyRecord struct {
	SchemaVersion    int    `json:"schema_version"`
	Account          string `json:"account"`
	Available        bool   `json:"available"`
	Revision         string `json:"revision"`
	CompanionSHA256  string `json:"companion_sha256,omitempty"`
	CompanionVersion string `json:"companion_version,omitempty"`
	ReleaseVersion   string `json:"release_version,omitempty"`
	UpdatedAt        string `json:"updated_at"`
}

func currentAccount() (string, error) {
	return config.CurrentPrivatePrincipal()
}

func readPolicy(_ context.Context, home string) (policyRecord, bool, error) {
	// Private durable writes are atomic; a read must not create a lock file or
	// any state directory merely because status was requested.
	return readPolicyUnlocked(home)
}

func readPolicyUnlocked(home string) (policyRecord, bool, error) {
	path := policyPath(home)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return policyRecord{}, false, nil
	}
	if err != nil {
		return policyRecord{}, false, err
	}
	if err := config.VerifyPrivatePath(path, info, config.PrivatePathPolicy{}); err != nil {
		return policyRecord{}, false, err
	}
	raw, err := os.ReadFile(path) // #nosec G304 -- this account's private policy file.
	if err != nil {
		return policyRecord{}, false, err
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	var record policyRecord
	if err := decoder.Decode(&record); err != nil {
		return policyRecord{}, false, errors.New("the desktop availability policy is unreadable")
	}
	if record.SchemaVersion != policySchemaVersion {
		return policyRecord{}, false, errors.New("the desktop availability policy has an unsupported version")
	}
	if record.Account == "" {
		return policyRecord{}, false, errors.New("the desktop availability policy has no account binding")
	}
	return record, true, nil
}

func writePolicyUnlocked(home string, record policyRecord) error {
	raw, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return config.WritePrivateFileDurable(policyPath(home), raw, 0o600, config.PrivatePathPolicy{})
}

func removePolicyUnlocked(home string) error {
	return config.RemovePrivateFileDurable(policyPath(home), config.PrivatePathPolicy{})
}

func newRevision() (string, error) {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return "companion-" + hex.EncodeToString(raw), nil
}

type observed struct {
	status    Status
	policy    policyRecord
	hasPolicy bool
	agent     AgentService
}

func (s *Service) observe(ctx context.Context) (observed, error) {
	result := observed{status: Status{
		Supported:                s.supported(),
		State:                    StateOff,
		RequiresLocalOwnerPrompt: true,
		GrantsAccess:             false,
		Detail:                   "Desktop sessions are off for this account. Enrollment alone never makes this computer available.",
	}}
	if !result.status.Supported {
		result.status.State = StateUnsupported
		path := "Use a supported Windows x64 release to change this setting in Onboarding."
		switch s.cfg.Platform.OS {
		case "linux":
			path = "On GNOME or KDE Wayland, run Vrooli setup with Device Control in your desktop login. For X11, use Device Control’s Linux companion setup."
		case "darwin":
			path = "Choose the desktop companion when connecting this Mac through Bridge. Review Screen Recording and Accessibility in System Settings."
		}
		result.status.Detail = "This Onboarding switch is only for Windows x64."
		result.status.Blockers = append(result.status.Blockers, Blocker{
			Code: BlockerUnsupportedPlatform, Detail: result.status.Detail, SetupPath: path,
		})
		return result, nil
	}
	home, err := s.home()
	if err != nil {
		return result, err
	}
	account, err := currentAccount()
	if err != nil {
		return result, err
	}
	record, found, policyErr := readPolicy(ctx, home)
	if policyErr != nil {
		result.status.Blockers = append(result.status.Blockers, Blocker{
			Code: BlockerPolicyUnreadable, Detail: policyErr.Error(),
			SetupPath: "Repair or remove only the unreadable companion-choice.json for this account, then review again.",
			Retryable: true,
		})
	} else if found && record.Account != account {
		result.status.Blockers = append(result.status.Blockers, Blocker{
			Code: BlockerPolicyAccountMismatch, Detail: "The desktop availability policy belongs to another account.",
			SetupPath: "Keep each account's policy separate; sign in as the policy's account or review again.",
		})
	} else {
		result.policy, result.hasPolicy = record, found
		result.status.PolicyRevision = record.Revision
		if found && record.Available {
			result.status.Selected = true
			result.status.State = StateBlocked
			result.status.Detail = "This account chose to make the computer available, but it is waiting for conditions to be met."
		}
	}
	var runtimeObs RuntimeObservation
	if s.cfg.Runtime == nil {
		result.status.Blockers = append(result.status.Blockers, Blocker{Code: BlockerRuntimeUnreadable, Detail: "The installed release could not be checked.", Retryable: true})
	} else {
		runtimeObs, err = s.cfg.Runtime.Inspect(ctx, home)
		if err != nil {
			result.status.Blockers = append(result.status.Blockers, Blocker{Code: BlockerRuntimeUnreadable, Detail: "The installed release could not be checked.", Retryable: true})
		}
	}
	result.status.ManagedConnection = runtimeObs.Managed
	result.status.ReleaseVersion = runtimeObs.ReleaseVersion
	result.status.CompanionVerified = runtimeObs.Companion.Verified
	result.status.CompanionVersion = runtimeObs.Companion.Version
	result.status.CompanionSHA256 = runtimeObs.Companion.SHA256
	if runtimeObs.Managed {
		result.status.Blockers = append(result.status.Blockers, Blocker{
			Code:      BlockerManagedLookOnly,
			Detail:    "This account uses the minimal look-only managed connection. Its existing permission model does not allow the desktop companion opt-in.",
			SetupPath: "Use a full local Windows Vrooli installation with the desktop companion option. The look-only managed connection stays look-only.",
		})
	}
	if !runtimeObs.Companion.Verified {
		code := runtimeObs.Companion.BlockerCode
		if code == "" {
			code = BlockerCompanionNotVerified
		}
		detail := runtimeObs.Companion.Detail
		if detail == "" {
			detail = "No matching verified Windows desktop companion was found for this account."
		}
		setup := runtimeObs.Companion.SetupPath
		if setup == "" {
			setup = "Finish the supported Windows installation with the matching signed companion, then review this choice again."
		}
		result.status.Blockers = append(result.status.Blockers, Blocker{Code: code, Detail: detail, SetupPath: setup, Retryable: true})
	}
	if found && record.Available && record.CompanionSHA256 != "" && runtimeObs.Companion.Verified {
		if record.CompanionSHA256 != runtimeObs.Companion.SHA256 ||
			record.CompanionVersion != runtimeObs.Companion.Version ||
			(record.ReleaseVersion != "" && runtimeObs.ReleaseVersion != "" && record.ReleaseVersion != runtimeObs.ReleaseVersion) {
			result.status.Blockers = append(result.status.Blockers, Blocker{
				Code: BlockerCompanionChanged, Detail: "The verified companion or release changed since this account chose availability.",
				SetupPath: "Review the new matching companion and confirm the choice again. Nothing was granted automatically.",
				Retryable: true,
			})
		}
	}
	if !runtimeObs.Managed {
		if err := s.inspectAgent(ctx, home, &result); err != nil {
			return result, err
		}
	} else if result.status.AgentServiceName == "" {
		result.status.AgentServiceName = nodestate.AgentServiceName
	}
	return s.finishStatus(result), nil
}

func (s *Service) inspectAgent(ctx context.Context, home string, result *observed) error {
	stateDir, err := s.stateDir()
	if err != nil {
		result.status.Blockers = append(result.status.Blockers, Blocker{Code: BlockerAgentServiceMissing, Detail: err.Error(), SetupPath: "Sign in to the current account and finish its Bridge setup.", Retryable: true})
		return nil
	}
	if s.cfg.Agent == nil {
		result.status.Blockers = append(result.status.Blockers, Blocker{Code: BlockerAgentServiceAttention, Detail: "The existing user-scoped Bridge agent service could not be checked.", Retryable: true})
		return nil
	}
	agent, err := s.cfg.Agent.Inspect(ctx, home, stateDir)
	if err != nil {
		result.status.Blockers = append(result.status.Blockers, Blocker{
			Code: BlockerAgentServiceAttention, Detail: "The existing user-scoped Bridge agent service could not be checked.",
			SetupPath: "Finish or repair the current account's Bridge setup, then review again.", Retryable: true,
		})
		return nil
	}
	result.agent = agent
	result.status.AgentServiceName = agent.Name
	if result.status.AgentServiceName == "" {
		result.status.AgentServiceName = nodestate.AgentServiceName
	}
	result.status.AgentServiceInstalled = agent.Installed
	result.status.AgentServiceRunning = agent.Running
	result.status.AgentServiceOptedIn = agent.OptedIn
	if !agent.Installed {
		result.status.Blockers = append(result.status.Blockers, Blocker{
			Code: BlockerAgentServiceMissing, Detail: "No existing user-scoped Bridge agent service was found for this account.",
			SetupPath: "Finish the supported current-account Bridge setup first. Activation never creates a new service or elevates.",
		})
		return nil
	}
	if !agent.UserScoped {
		result.status.Blockers = append(result.status.Blockers, Blocker{
			Code: BlockerAgentServiceNotUser, Detail: "The existing Bridge agent service is not bound to this user account.",
			SetupPath: "Use an existing user-scoped Bridge agent service for this account; machine-wide services are not used.",
		})
	}
	if !agent.Configured || !agent.Running {
		result.status.Blockers = append(result.status.Blockers, Blocker{
			Code: BlockerAgentServiceAttention, Detail: "The existing Bridge agent service is not running with its reviewed configuration.",
			SetupPath: "Repair the existing user-scoped Bridge agent service from its supported setup path, then review again.",
			Retryable: true,
		})
	}
	return nil
}

func (s *Service) finishStatus(result observed) observed {
	hasBlockers := len(result.status.Blockers) > 0
	residualOptIn := !(result.hasPolicy && result.policy.Available) && result.agent.Installed && result.agent.OptedIn && !result.status.ManagedConnection
	if residualOptIn {
		result.status.Blockers = append(result.status.Blockers, Blocker{
			Code:      BlockerAgentServiceStillOn,
			Detail:    "Desktop availability is off for this account, but the existing user-scoped Bridge agent service still has the desktop companion opt-in. This status does not claim active desktop access stopped.",
			SetupPath: "Repair the existing user-scoped Bridge agent service, or review turning availability off again to remove the opt-in.",
			Retryable: true,
		})
		hasBlockers = true
	}
	if result.hasPolicy && result.policy.Available {
		result.status.Selected = true
		if !hasBlockers && !result.agent.OptedIn && !result.status.ManagedConnection {
			result.status.Blockers = append(result.status.Blockers, Blocker{
				Code: BlockerAgentServiceNotApplied, Detail: "The existing Bridge agent service does not yet have the chosen desktop companion opt-in.",
				SetupPath: "Review and confirm availability again to reconcile the existing user-scoped service.",
				Retryable: true,
			})
			hasBlockers = true
		}
		if hasBlockers {
			result.status.State = StateBlocked
			result.status.Detail = "Desktop availability is not active because something in the way is not met. The policy is on but not active."
		} else {
			result.status.State = StateAvailable
			result.status.Detail = "This computer is available for desktop sessions. The companion checks local permission for this pairing. You can allow one session or remember this pairing."
		}
	} else {
		result.status.Selected = false
		if residualOptIn {
			result.status.State = StateOff
			result.status.Detail = "Desktop availability is off for this account, but the existing Bridge agent service still has the companion opt-in. Turning this setting off did not stop active desktop access."
		} else if !result.hasPolicy && hasBlockers {
			result.status.State = StateOff
			result.status.Detail = "Desktop availability is off for this account, and this computer cannot be made available yet."
		} else if result.hasPolicy && result.status.State != StateUnsupported {
			result.status.State = StateOff
			result.status.Detail = "Desktop availability is off for this account. Turning it off does not stop any desktop session that is already active."
		}
	}
	result.status.CanEnable = s.supported() && !hasBlockers && !result.status.Selected
	if result.hasPolicy && result.policy.Available && hasBlockers {
		// Re-applying can repair only the applied-service observation.
		result.status.CanEnable = len(result.status.Blockers) == 1 && result.status.Blockers[0].Code == BlockerAgentServiceNotApplied
	}
	if result.hasPolicy && result.policy.Available && !hasBlockers && !result.agent.OptedIn && !result.status.ManagedConnection {
		result.status.CanEnable = true
	}
	result.status.CanDisable = (result.hasPolicy && result.policy.Available) || residualOptIn
	result.status.RequiresLocalOwnerPrompt = true
	result.status.GrantsAccess = false
	return result
}

func (s *Service) Status(ctx context.Context) (Status, error) {
	result, err := s.observe(ctx)
	if err != nil {
		return Status{}, err
	}
	return result.status, nil
}

func (s *Service) planFor(status Status, available bool) (Plan, error) {
	plan := Plan{
		Available: available, State: status.State, Blockers: append([]Blocker(nil), status.Blockers...),
		RequiresLocalOwnerPrompt: true, GrantsAccess: false,
		CompanionVerified: status.CompanionVerified, CompanionSHA256: status.CompanionSHA256,
		CompanionVersion: status.CompanionVersion, PolicyRevision: status.PolicyRevision,
	}
	switch {
	case !status.Supported:
		plan.Action = ActionBlocked
		plan.State = StateUnsupported
		plan.Summary = "This computer cannot make itself available for desktop sessions."
	case available && status.Selected && !status.CanEnable && status.State == StateAvailable:
		plan.Action = ActionNoChange
		plan.Summary = "This computer is already available for desktop sessions."
	case !available && !status.Selected && status.AgentServiceInstalled && status.AgentServiceOptedIn && !status.ManagedConnection:
		plan.Action = ActionDisable
		plan.State = StateOff
		plan.RestartsAgentService = true
		plan.Summary = "The desktop availability setting is already off. Retry removing the companion opt-in from the existing user-scoped Bridge agent service; this does not stop any active desktop access."
	case !available && !status.Selected:
		if len(status.Blockers) > 0 && status.State == StateUnsupported {
			plan.Action = ActionBlocked
			plan.Summary = "This computer has no supported desktop availability choice."
		} else {
			plan.Action = ActionNoChange
			plan.Summary = "Desktop sessions are already off for this account."
		}
	case available:
		if status.CanEnable {
			plan.Action = ActionEnable
			plan.State = StateAvailable
			plan.RestartsAgentService = true
			plan.Summary = "Make this computer available for desktop sessions by opting in the existing user-scoped Bridge agent service. The companion checks local permission separately. You can allow one session or remember this pairing."
		} else {
			plan.Action = ActionBlocked
			plan.State = StateBlocked
			plan.Summary = "This computer cannot be made available for desktop sessions yet. Review the blockers and their supported setup paths."
		}
	case status.Selected:
		plan.Action = ActionDisable
		plan.State = StateOff
		plan.RestartsAgentService = status.AgentServiceInstalled
		plan.Summary = "Turn desktop availability off for this account and reconcile the existing user-scoped Bridge agent service without the companion opt-in. This changes the setting only and does not stop any active desktop access."
	}
	raw, err := json.Marshal(struct {
		Available bool
		Action    string
		State     string
		Blockers  []Blocker
		Status    Status
	}{plan.Available, plan.Action, plan.State, plan.Blockers, status})
	if err != nil {
		return Plan{}, err
	}
	sum := sha256.Sum256(raw)
	plan.ReviewSHA256 = hex.EncodeToString(sum[:])
	return plan, nil
}

func (s *Service) Review(ctx context.Context, available bool) (Plan, error) {
	result, err := s.observe(ctx)
	if err != nil {
		return Plan{}, err
	}
	return s.planFor(result.status, available)
}

func (s *Service) authorize(ctx context.Context) error {
	if s.cfg.Authorize == nil {
		return &RefusedError{Message: "Making this computer available for desktop sessions needs the person at this computer."}
	}
	if err := s.cfg.Authorize(ctx); err != nil {
		return err
	}
	return nil
}

func (s *Service) Confirm(ctx context.Context, available bool, review string) (Plan, Status, bool, error) {
	if err := s.authorize(ctx); err != nil {
		return Plan{}, Status{}, false, err
	}
	review = strings.TrimSpace(review)
	if len(review) != 64 {
		return Plan{}, Status{}, false, &InvalidError{Message: "Review this desktop availability choice before confirming it."}
	}
	result, err := s.observe(ctx)
	if err != nil {
		return Plan{}, Status{}, false, err
	}
	plan, err := s.planFor(result.status, available)
	if err != nil {
		return Plan{}, Status{}, false, err
	}
	if plan.ReviewSHA256 != review {
		return Plan{}, Status{}, false, &RefusedError{Message: "The reviewed desktop availability choice or this computer changed. Review it again."}
	}
	switch plan.Action {
	case ActionBlocked:
		return plan, result.status, false, &RefusedError{Message: plan.Summary}
	case ActionNoChange:
		return plan, result.status, false, nil
	case ActionEnable:
		return s.confirmEnable(ctx, result, plan)
	case ActionDisable:
		return s.confirmDisable(ctx, result, plan)
	default:
		return plan, result.status, false, &RefusedError{Message: "This desktop availability choice cannot be applied."}
	}
}

func (s *Service) confirmEnable(ctx context.Context, result observed, plan Plan) (Plan, Status, bool, error) {
	if !result.status.CanEnable || result.status.ManagedConnection {
		return plan, result.status, false, &RefusedError{Message: "This computer cannot be made available for desktop sessions yet."}
	}
	home, err := s.home()
	if err != nil {
		return plan, result.status, false, err
	}
	if err := s.revalidateCompanion(ctx, home, result.status); err != nil {
		return plan, result.status, false, &RefusedError{Message: err.Error(), Cause: err}
	}
	stateDir, err := s.stateDir()
	if err != nil {
		return plan, result.status, false, err
	}
	account, err := currentAccount()
	if err != nil {
		return plan, result.status, false, err
	}
	revision, err := newRevision()
	if err != nil {
		return plan, result.status, false, err
	}
	record := policyRecord{
		SchemaVersion: policySchemaVersion, Account: account, Available: true, Revision: revision,
		CompanionSHA256: result.status.CompanionSHA256, CompanionVersion: result.status.CompanionVersion,
		ReleaseVersion: result.status.ReleaseVersion, UpdatedAt: s.now(),
	}
	previous, hadPrevious := result.policy, result.hasPolicy
	if err := s.writePolicy(ctx, home, record); err != nil {
		return plan, result.status, false, &RefusedError{Message: "The desktop availability choice could not be saved. Nothing was changed.", Cause: err}
	}
	agent, agentErr := s.cfg.Agent.Reconcile(ctx, home, stateDir, true)
	if agentErr != nil || !agent.Installed || !agent.Running || !agent.OptedIn {
		_ = s.restorePolicy(ctx, home, previous, hadPrevious)
		if agentErr != nil {
			return plan, result.status, false, &RefusedError{Message: "The existing user-scoped Bridge agent service could not apply the desktop companion opt-in. Nothing was granted.", Cause: agentErr}
		}
		return plan, result.status, false, &RefusedError{Message: "The existing Bridge agent service did not confirm the desktop companion opt-in. Nothing was granted."}
	}
	after, err := s.observe(ctx)
	if err != nil {
		return plan, result.status, false, err
	}
	if after.status.State != StateAvailable {
		_ = s.restorePolicy(ctx, home, previous, hadPrevious)
		_, _ = s.cfg.Agent.Reconcile(ctx, home, stateDir, false)
		failed, planErr := s.planFor(after.status, true)
		if planErr != nil {
			return Plan{}, Status{}, false, planErr
		}
		return failed, after.status, false, &RefusedError{Message: "The desktop availability choice did not take effect. Nothing was granted."}
	}
	updated, err := s.planFor(after.status, true)
	if err != nil {
		return Plan{}, Status{}, false, err
	}
	updated.Action, updated.Summary, updated.RestartsAgentService = ActionEnable, plan.Summary, true
	return updated, after.status, true, nil
}

func (s *Service) revalidateCompanion(ctx context.Context, home string, expected Status) error {
	if s.cfg.Runtime == nil {
		return errors.New("the verified companion could not be rechecked before applying this choice")
	}
	observation, err := s.cfg.Runtime.Inspect(ctx, home)
	if err != nil || observation.Managed || !observation.Companion.Verified ||
		observation.Companion.SHA256 != expected.CompanionSHA256 ||
		observation.Companion.Version != expected.CompanionVersion ||
		(expected.ReleaseVersion != "" && observation.ReleaseVersion != "" && observation.ReleaseVersion != expected.ReleaseVersion) {
		return errors.New("the verified companion changed or no longer matches the signed release. Review this choice again before changing anything")
	}
	return nil
}

func (s *Service) confirmDisable(ctx context.Context, result observed, plan Plan) (Plan, Status, bool, error) {
	home, err := s.home()
	if err != nil {
		return plan, result.status, false, err
	}
	account, err := currentAccount()
	if err != nil {
		return plan, result.status, false, err
	}
	record := policyRecord{SchemaVersion: policySchemaVersion, Account: account, Available: false, Revision: mustRevision(), UpdatedAt: s.now()}
	if err := s.writePolicy(ctx, home, record); err != nil {
		return plan, result.status, false, &RefusedError{Message: "Desktop availability could not be turned off safely. Nothing was changed.", Cause: err}
	}
	var reconcileErr error
	if result.status.AgentServiceInstalled {
		if s.cfg.Agent == nil {
			reconcileErr = errors.New("the existing user-scoped Bridge agent service owner is unavailable")
		} else if stateDir, dirErr := s.stateDir(); dirErr != nil {
			reconcileErr = dirErr
		} else if agent, err := s.cfg.Agent.Reconcile(ctx, home, stateDir, false); err != nil {
			reconcileErr = err
		} else if agent.OptedIn {
			reconcileErr = errors.New("the existing Bridge agent service still reports the desktop companion opt-in")
		}
	}
	after, err := s.observe(ctx)
	if err != nil {
		return plan, result.status, true, err
	}
	updated, err := s.planFor(after.status, false)
	if err != nil {
		return Plan{}, Status{}, true, err
	}
	updated.Action = ActionDisable
	switch {
	case reconcileErr != nil || after.status.AgentServiceOptedIn:
		updated.Summary = "Desktop availability is off for this account. The existing user-scoped Bridge agent service could not remove its desktop companion opt-in, so active desktop access may continue until that service is repaired or restarted."
	case after.status.AgentServiceInstalled:
		updated.Summary = "Desktop availability is off for this account and the existing user-scoped Bridge agent service no longer has the desktop companion opt-in. This setting change does not stop any desktop session that is already active."
	default:
		updated.Summary = "Desktop availability is off for this account. No existing user-scoped Bridge agent service was found to reconcile. This setting change does not stop any desktop session that is already active."
	}
	return updated, after.status, true, nil
}

func mustRevision() string {
	revision, err := newRevision()
	if err != nil {
		return "companion-off"
	}
	return revision
}

func (s *Service) now() string {
	return s.cfg.Now().UTC().Format(time.RFC3339)
}

func (s *Service) writePolicy(ctx context.Context, home string, record policyRecord) error {
	unlock, err := config.AcquirePrivateFileLock(ctx, policyPath(home)+".lock", config.PrivatePathPolicy{})
	if err != nil {
		return err
	}
	defer unlock()
	return writePolicyUnlocked(home, record)
}

func (s *Service) restorePolicy(ctx context.Context, home string, previous policyRecord, hadPrevious bool) error {
	unlock, err := config.AcquirePrivateFileLock(ctx, policyPath(home)+".lock", config.PrivatePathPolicy{})
	if err != nil {
		return err
	}
	defer unlock()
	if !hadPrevious {
		return removePolicyUnlocked(home)
	}
	return writePolicyUnlocked(home, previous)
}

// PolicyPath documents the per-account policy file for diagnostics and tests.
func PolicyPath(home string) string { return policyPath(home) }
