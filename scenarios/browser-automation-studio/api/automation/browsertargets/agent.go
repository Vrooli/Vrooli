package browsertargets

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/browser-automation-studio/automation/contracts"
	"github.com/vrooli/browser-automation-studio/automation/driver"
	"github.com/vrooli/browser-automation-studio/internal/sessionpermission"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	execution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// AgentPolicy is the Agent Manager decision for this operation, authenticated
// with the appropriate run credential and grant. The target owner separately checks
// the current assignment and fences provider calls to its active turn.
type AgentPolicy struct {
	RunBinding
	ProfileID      string
	AllowedOrigins []string
	View           bool
	MaxActions     int64
	MaxBytes       int64
}

type scopedBrowser interface {
	SetWorkspaceScope(context.Context, uint64, *driver.WorkspaceScope) error
	Run(context.Context, contracts.CompiledInstruction) (contracts.StepOutcome, error)
	CaptureObservation(context.Context, string) (*driver.NavigationStateResponse, *driver.CaptureScreenshotResponse, error)
	ObserveAccessibilityTree(context.Context, string) (*driver.AccessibilityTreeResponse, error)
}

type agentTurn struct {
	policy         *driver.WorkspaceScope
	checkAuthority func(context.Context) (revoked bool, err error)
}

func (t *runtimeTarget) updateAgentScope(ctx context.Context, browser scopedBrowser, scope *driver.WorkspaceScope) error {
	t.scopeSequence = max(t.scopeSequence+1, uint64(time.Now().UnixMicro()))
	if err := browser.SetWorkspaceScope(ctx, t.scopeSequence, scope); err != nil {
		return t.providerError(ctx, err)
	}
	return nil
}

// AttachAgent issues the control epoch, never a driver session identifier.
// Only the owner-assigned run can attach, and each new turn has a new epoch.
func (s *Service) AttachAgent(ctx context.Context, policy AgentPolicy, checkAuthority func(context.Context) (revoked bool, err error)) (string, error) {
	var controlID string
	err := s.withReady(ctx, policy.Owner, policy.TargetID, func(target *runtimeTarget) error {
		if !target.matchesAgent(s.now(), policy.RunBinding, target.controlID) {
			return ErrLease
		}
		if policy.NativeOrigin != "" && (len(policy.AllowedOrigins) != 1 || policy.AllowedOrigins[0] != policy.NativeOrigin) {
			return sessionpermission.ErrDenied
		}
		if err := target.confirmAgentOrigin(ctx, policy.RunBinding); err != nil {
			return err
		}
		browser, ok := target.browser.(scopedBrowser)
		if !ok {
			return ErrUnavailable
		}
		if err := s.chargeAgent(ctx, policy, 0, 0); err != nil {
			return err
		}
		scope := &driver.WorkspaceScope{
			ControlID: target.controlID, Origins: slices.Clone(policy.AllowedOrigins),
			View: policy.View, ExpiresAt: policy.ExpiresAt, RequireCurrentOrigin: policy.NativeOrigin != "",
		}
		alreadyAttached := target.agentTurn != nil && target.agentTurn.policy != nil
		if alreadyAttached {
			if !matchesAgentScope(target.agentTurn.policy, policy) {
				return sessionpermission.ErrDenied
			}
		} else {
			// Record pending installation before attempting I/O so any lost
			// response still requires provider-confirmed scope removal.
			target.agentTurn = &agentTurn{}
			if err := target.updateAgentScope(ctx, browser, scope); err != nil {
				return err
			}
			target.agentTurn.policy = scope
		}
		target.agentTurn.checkAuthority = checkAuthority
		target.lastUse = s.now()
		controlID = target.controlID
		if !alreadyAttached {
			s.queueCheckpoint(target, policy, controlID, "attached")
		}
		return nil
	})
	return controlID, err
}

func matchesAgentScope(scope *driver.WorkspaceScope, policy AgentPolicy) bool {
	return scope != nil && scope.View == policy.View && scope.ExpiresAt.Equal(policy.ExpiresAt) &&
		scope.RequireCurrentOrigin == (policy.NativeOrigin != "") &&
		slices.Equal(scope.Origins, policy.AllowedOrigins)
}

func (s *Service) withAgentOperation(ctx context.Context, policy AgentPolicy, controlID string, operation func(context.Context, *runtimeTarget, scopedBrowser) error) error {
	return s.withAgentControl(ctx, policy.RunBinding, controlID, func(target *runtimeTarget) error {
		browser, ok := target.browser.(scopedBrowser)
		if !ok || target.agentTurn == nil || !matchesAgentScope(target.agentTurn.policy, policy) {
			return ErrLease
		}
		ctx, cancel := context.WithDeadline(driver.WithWorkspaceControl(ctx, controlID), policy.ExpiresAt)
		defer cancel()
		err := operation(ctx, target, browser)
		if err == nil && ctx.Err() != nil {
			return sessionpermission.ErrDenied
		}
		return err
	})
}

func (s *Service) ObserveAgent(ctx context.Context, policy AgentPolicy, controlID string) (*driver.NavigationStateResponse, *driver.CaptureScreenshotResponse, error) {
	var state *driver.NavigationStateResponse
	var screenshot *driver.CaptureScreenshotResponse
	err := s.withAgentOperation(ctx, policy, controlID, func(ctx context.Context, target *runtimeTarget, browser scopedBrowser) error {
		if !policy.View {
			return sessionpermission.ErrDenied
		}
		if err := s.chargeAgent(ctx, policy, 1, 0); err != nil {
			return err
		}
		var err error
		state, screenshot, err = browser.CaptureObservation(ctx, target.browser.InitialDriverPageID())
		if err != nil {
			return agentOperationError(target, ctx, err)
		}
		// State and screenshot are two provider reads, so verify we still have
		// the same document before making either part available.
		current, err := target.readNavigation(ctx)
		if err != nil {
			return err
		}
		if current.URL != state.URL {
			return sessionpermission.ErrDenied
		}
		payload, err := json.Marshal(struct {
			URL        string                            `json:"url"`
			Title      string                            `json:"title"`
			Screenshot *driver.CaptureScreenshotResponse `json:"screenshot"`
		}{state.URL, state.Title, screenshot})
		if err != nil {
			return ErrUnavailable
		}
		return s.chargeAgent(ctx, policy, 0, int64(len(payload)))
	})
	return state, screenshot, err
}

func (s *Service) AgentAccessibilityTree(ctx context.Context, policy AgentPolicy, controlID string) (*driver.AccessibilityTreeResponse, error) {
	var tree *driver.AccessibilityTreeResponse
	err := s.withAgentOperation(ctx, policy, controlID, func(ctx context.Context, target *runtimeTarget, browser scopedBrowser) error {
		if !policy.View {
			return sessionpermission.ErrDenied
		}
		if err := s.chargeAgent(ctx, policy, 1, 0); err != nil {
			return err
		}
		var err error
		tree, err = browser.ObserveAccessibilityTree(ctx, target.browser.InitialDriverPageID())
		if err != nil {
			return agentOperationError(target, ctx, err)
		}
		encoded, err := json.Marshal(tree.Tree)
		if err != nil {
			return err
		}
		if err := s.chargeAgent(ctx, policy, 0, int64(len(encoded))); err != nil {
			return err
		}
		tree.PageID = ""
		return nil
	})
	return tree, err
}

func (s *Service) RunAgent(ctx context.Context, policy AgentPolicy, controlID string, instruction contracts.CompiledInstruction) (contracts.StepOutcome, error) {
	action := instruction.Action
	switch action.GetType() {
	case actions.ActionType_ACTION_TYPE_NAVIGATE:
		navigate := action.GetNavigate()
		if !validWebURL(navigate.GetUrl()) || navigate.GetScenario() != "" || navigate.GetScenarioPath() != "" ||
			navigate.GetDestinationType() == actions.NavigateDestinationType_NAVIGATE_DESTINATION_TYPE_SCENARIO {
			return contracts.StepOutcome{}, sessionpermission.ErrDenied
		}
	case actions.ActionType_ACTION_TYPE_CLICK:
		if action.GetClick().GetSelector() == "" {
			return contracts.StepOutcome{}, sessionpermission.ErrDenied
		}
	case actions.ActionType_ACTION_TYPE_FOCUS:
		if !policy.View || policy.NativeOrigin != "" || !strings.HasPrefix(action.GetFocus().GetSelector(), "@bas-field-focus:") {
			return contracts.StepOutcome{}, sessionpermission.ErrDenied
		}
	case actions.ActionType_ACTION_TYPE_INPUT:
		if strings.HasPrefix(action.GetInput().GetSelector(), "@bas-field-") && (!policy.View || policy.NativeOrigin != "") {
			return contracts.StepOutcome{}, sessionpermission.ErrDenied
		}
		if action.GetInput().GetSelector() == "" || action.GetInput().GetIsSensitive() {
			return contracts.StepOutcome{}, sessionpermission.ErrDenied
		}
	case actions.ActionType_ACTION_TYPE_SCROLL:
		if action.GetScroll() == nil {
			return contracts.StepOutcome{}, sessionpermission.ErrDenied
		}
	default:
		return contracts.StepOutcome{}, sessionpermission.ErrDenied
	}
	action = proto.CloneOf(action)
	action.Metadata = nil
	payload, err := protojson.Marshal(action)
	if err != nil {
		return contracts.StepOutcome{}, ErrInvalid
	}
	// Strip client-controlled instruction metadata, retry instructions and
	// arbitrary input variables. The provider receives only a typed action.
	instruction = contracts.CompiledInstruction{
		Index: instruction.Index, NodeID: "workspace-action", Action: action,
		Telemetry: &execution.StepTelemetryDirective{Screenshot: execution.ScreenshotCapturePolicy_SCREENSHOT_CAPTURE_POLICY_NEVER},
	}
	var outcome contracts.StepOutcome
	err = s.withAgentOperation(ctx, policy, controlID, func(ctx context.Context, target *runtimeTarget, browser scopedBrowser) error {
		if err := s.chargeAgent(ctx, policy, 1, int64(len(payload))); err != nil {
			return err
		}
		// A later mutating operation invalidates pixels from an earlier
		// checkpoint attempt, even if the later operation fails.
		target.historyCapture.revision++
		result, err := browser.Run(ctx, instruction)
		if err != nil {
			return agentOperationError(target, ctx, err)
		}
		// A driver action can produce DOM/page data sampled for workflows. The
		// workspace action reply carries only status, never that result payload.
		outcome = contracts.StepOutcome{
			SchemaVersion: result.SchemaVersion, PayloadVersion: result.PayloadVersion,
			Success: result.Success, StepType: strings.ToLower(strings.TrimPrefix(action.GetType().String(), "ACTION_TYPE_")),
			StepIndex: instruction.Index,
		}
		if result.Success && ctx.Err() == nil {
			s.queueCheckpoint(target, policy, controlID, outcome.StepType)
		}
		return nil
	})
	return outcome, err
}

func agentOperationError(target *runtimeTarget, ctx context.Context, err error) error {
	// Provider error text can embed the current page, selector or typed value.
	// Check terminal provider errors before returning an opaque failure.
	var provider *driver.Error
	if errors.As(err, &provider) {
		switch provider.Status {
		case http.StatusForbidden:
			return sessionpermission.ErrDenied
		case http.StatusBadRequest:
			return ErrInvalid
		}
	}
	if errors.Is(target.providerError(ctx, err), ErrOffline) {
		return ErrOffline
	}
	return ErrUnavailable
}

func (s *Service) CloseAgent(ctx context.Context, policy AgentPolicy, controlID string) error {
	return s.withAgentControl(ctx, policy.RunBinding, controlID, func(target *runtimeTarget) error {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), maintenanceTimeout)
		defer cancel()
		return target.release(releaseCtx)
	})
}

// SetNativeAssignmentStatus installs the Agent Manager receipt-only liveness
// query. It conveys no authority to attach or use a browser.
func (s *Service) SetNativeAssignmentStatus(check func(context.Context, RunBinding) (bool, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nativeAssignmentActive = check
}

func (s *Service) agentRevoked(ctx context.Context, target *runtimeTarget) bool {
	if target.agentTurn == nil || target.agentTurn.checkAuthority == nil {
		return s.nativeAssignmentRevoked(ctx, target.claim.run)
	}
	revoked, _ := target.agentTurn.checkAuthority(ctx)
	return revoked
}

func (s *Service) nativeAssignmentRevoked(ctx context.Context, binding *RunBinding) bool {
	if binding == nil || binding.NativeOrigin == "" {
		return false
	}
	s.mu.Lock()
	check := s.nativeAssignmentActive
	s.mu.Unlock()
	if check == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	active, err := check(ctx, *binding)
	return err == nil && !active
}
