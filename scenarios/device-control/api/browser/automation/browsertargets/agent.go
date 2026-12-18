package browsertargets

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	execution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/telemetry"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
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
	checking       bool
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
		}
		// A reattachment can rotate the credential. A check started by the
		// previous attachment must never revoke or publish on behalf of it.
		target.agentTurn = &agentTurn{policy: scope, checkAuthority: checkAuthority}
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

// Commands are ordered per lease. Validate authority both before dispatch
// and before accepting a result. The viewer and takeover path stay available
// while Chrome is working. A late result cannot affect a replacement lease.
type agentOperation struct {
	input  *contracts.CompiledInstruction
	bytes  int64
	run    func(context.Context, scopedBrowser, string) error
	commit func(context.Context, *runtimeTarget) error
}

func (s *Service) withAgentOperation(ctx context.Context, policy AgentPolicy, controlID string, op agentOperation) error {
	if !policy.valid() {
		return ErrInvalid
	}
	if op.input == nil && !policy.View {
		return sessionpermission.ErrDenied
	}
	target := s.lookup(policy.Owner, policy.TargetID)
	if target == nil {
		return ErrOffline
	}
	target.mu.Lock()
	if !target.matchesAgent(s.now(), policy.RunBinding, controlID) {
		target.mu.Unlock()
		return ErrLease
	}
	queue := target.claim.commands
	target.mu.Unlock()
	ctx, cancel := context.WithDeadline(driver.WithWorkspaceControl(ctx, controlID), policy.ExpiresAt)
	defer cancel()
	select {
	case queue <- struct{}{}:
		defer func() { <-queue }()
	case <-ctx.Done():
		return ctx.Err()
	}
	var turn *agentTurn
	var provider scopedBrowser
	var page string
	err := s.withAgentControl(ctx, policy.RunBinding, controlID, func(state *runtimeTarget) error {
		var ok bool
		provider, ok = state.browser.(scopedBrowser)
		turn = state.agentTurn
		if !ok || turn == nil || !matchesAgentScope(turn.policy, policy) {
			return ErrLease
		}
		if err := s.chargeAgent(ctx, policy, 1, op.bytes); err != nil {
			return err
		}
		page = state.browser.InitialDriverPageID()
		if op.input != nil {
			// Invalidate pending history pixels even if the action later fails.
			state.historyCapture.revision++
			telemetry.ObserveContact(op.input, state.claim.activity.Watching())
		}
		return nil
	})
	if err != nil {
		return err
	}
	resultErr := op.run(ctx, provider, page)
	if ctx.Err() != nil {
		return sessionpermission.ErrDenied
	}
	return s.withAgentControl(ctx, policy.RunBinding, controlID, func(state *runtimeTarget) error {
		if state.agentTurn != turn || state != target {
			return ErrLease
		}
		if resultErr != nil {
			return agentOperationError(state, ctx, resultErr)
		}
		return op.commit(ctx, state)
	})
}

func (s *Service) ObserveAgent(ctx context.Context, policy AgentPolicy, controlID string) (*driver.NavigationStateResponse, *driver.CaptureScreenshotResponse, error) {
	var state *driver.NavigationStateResponse
	var screenshot *driver.CaptureScreenshotResponse
	var size int64
	err := s.withAgentOperation(ctx, policy, controlID, agentOperation{
		run: func(ctx context.Context, browser scopedBrowser, page string) error {
			var err error
			state, screenshot, err = browser.CaptureObservation(ctx, page)
			if err != nil {
				return err
			}
			if state == nil || screenshot == nil {
				return ErrUnavailable
			}
			payload, err := json.Marshal(struct {
				URL        string                            `json:"url"`
				Title      string                            `json:"title"`
				Screenshot *driver.CaptureScreenshotResponse `json:"screenshot"`
			}{state.URL, state.Title, screenshot})
			size = int64(len(payload))
			return err
		},
		commit: func(ctx context.Context, target *runtimeTarget) error {
			// State and screenshot are separate reads. Confirm the document.
			current, err := target.readNavigation(ctx)
			if err != nil {
				return err
			}
			if current.URL != state.URL {
				return sessionpermission.ErrDenied
			}
			return s.chargeAgent(ctx, policy, 0, size)
		},
	})
	if err != nil {
		return nil, nil, err
	}
	return state, screenshot, nil
}

func (s *Service) AgentAccessibilityTree(ctx context.Context, policy AgentPolicy, controlID string) (*driver.AccessibilityTreeResponse, error) {
	var tree *driver.AccessibilityTreeResponse
	var size int64
	err := s.withAgentOperation(ctx, policy, controlID, agentOperation{
		run: func(ctx context.Context, browser scopedBrowser, page string) error {
			var err error
			tree, err = browser.ObserveAccessibilityTree(ctx, page)
			if err != nil {
				return err
			}
			if tree == nil || tree.Tree == nil {
				return ErrUnavailable
			}
			encoded, err := json.Marshal(tree.Tree)
			size = int64(len(encoded))
			return err
		},
		commit: func(ctx context.Context, _ *runtimeTarget) error {
			return s.chargeAgent(ctx, policy, 0, size)
		},
	})
	if err != nil {
		return nil, err
	}
	tree.PageID = ""
	return tree, nil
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
	var outcome, result contracts.StepOutcome
	err = s.withAgentOperation(ctx, policy, controlID, agentOperation{
		input: &instruction, bytes: int64(len(payload)),
		run: func(ctx context.Context, browser scopedBrowser, _ string) error {
			var err error
			result, err = browser.Run(ctx, instruction)
			return err
		},
		commit: func(ctx context.Context, target *runtimeTarget) error {
			// A workflow may sample the DOM. The agent gets status only.
			outcome = contracts.StepOutcome{
				SchemaVersion: result.SchemaVersion, PayloadVersion: result.PayloadVersion,
				Success: result.Success, StepType: strings.ToLower(strings.TrimPrefix(action.GetType().String(), "ACTION_TYPE_")),
				StepIndex: instruction.Index,
			}
			if result.Success && ctx.Err() == nil {
				if target.claim.activity.Watching() {
					if event, ok := telemetry.AgentEvent(action, result); ok {
						target.claim.activity.Emit(event)
					}
				}
				s.queueCheckpoint(target, policy, controlID, outcome.StepType)
			}
			return nil
		},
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

// RecheckAgent uses a denied operation only as a hint. The caller cannot
// surrender another agent's turn. Only the authority captured when that
// exact turn attached can confirm a revocation.
func (s *Service) RecheckAgent(ctx context.Context, id uuid.UUID, controlID string) {
	if controlID == "" {
		return
	}
	s.mu.Lock()
	target := s.targets[id]
	s.mu.Unlock()
	if target != nil {
		s.checkAgentTurn(ctx, target, controlID)
	}
}

// Periodic maintenance and rejected operations share this check. Never
// wait on Agent Manager under the input lock. A human can take over while
// the check is in flight, and concurrent denials do not fan out requests.
func (s *Service) checkAgentTurn(ctx context.Context, target *runtimeTarget, expected string) {
	if !target.mu.TryLock() {
		return
	}
	turn := target.agentTurn
	if turn == nil || turn.checkAuthority == nil || turn.checking || !target.claim.active(s.now()) || (expected != "" && target.controlID != expected) {
		target.mu.Unlock()
		return
	}
	turn.checking = true
	target.mu.Unlock()

	verify, cancel := context.WithTimeout(ctx, time.Second)
	revoked, _ := turn.checkAuthority(verify)
	cancel()

	target.mu.Lock()
	defer target.mu.Unlock()
	turn.checking = false
	if !revoked || target.agentTurn != turn || target.claim == nil {
		return
	}
	release, done := context.WithTimeout(context.WithoutCancel(ctx), maintenanceTimeout)
	defer done()
	if err := target.release(release); err != nil && !errors.Is(err, ErrOffline) {
		s.log.WithField("target_id", target.id).Warn("Revoked browser input fenced pending cleanup")
	}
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
