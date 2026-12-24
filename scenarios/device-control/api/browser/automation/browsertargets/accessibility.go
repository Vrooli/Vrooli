package browsertargets

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/browserinteraction"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	execution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

const ownerAccessibilityScopeTTL = 15 * time.Second

// ensureOwnerScope installs one short-lived driver workspace scope for a
// human-owned target accessibility observation. Managed targets require the
// driver's workspace control header for accessibility and typed reference
// activation; the scope is bound to the current page origin and view-only
// until a control lease authorizes an activation. The scope is reused across
// observations on the same origin so a fresh tree's references stay valid.
func (t *runtimeTarget) ensureOwnerScope(ctx context.Context, now time.Time) (*driver.WorkspaceScope, error) {
	if t.agentTurn != nil {
		return nil, ErrUnavailable
	}
	scoped, ok := t.browser.(scopedBrowser)
	if !ok {
		return nil, ErrUnavailable
	}
	nav, err := t.readNavigation(ctx)
	if err != nil {
		return nil, err
	}
	origin, ok := httpOrigin(nav.URL)
	if !ok {
		return nil, fmt.Errorf("%w: target page has no http(s) origin to observe", ErrUnavailable)
	}
	if scope := t.ownerScope; scope != nil && scope.ControlID != "" &&
		now.Before(scope.ExpiresAt.Add(-2*time.Second)) && len(scope.Origins) == 1 && scope.Origins[0] == origin && scope.View {
		return scope, nil
	}
	scope := &driver.WorkspaceScope{
		ControlID: uuid.NewString(), Origins: []string{origin}, View: true,
		ExpiresAt: now.Add(ownerAccessibilityScopeTTL),
	}
	if err := t.updateAgentScope(ctx, scoped, scope); err != nil {
		return nil, err
	}
	t.ownerScope = scope
	return scope, nil
}

// clearOwnerScope removes a human-target accessibility scope before navigation
// or restoration. A stale workspace scope blocks later cross-origin
// navigation in the driver's document guard, so navigation must not inherit
// one from an earlier observation.
func (t *runtimeTarget) clearOwnerScope(ctx context.Context) error {
	if t.ownerScope == nil {
		return nil
	}
	scoped, ok := t.browser.(scopedBrowser)
	if !ok {
		return ErrUnavailable
	}
	if err := t.updateAgentScope(ctx, scoped, nil); err != nil {
		return err
	}
	t.ownerScope = nil
	return nil
}

// httpOrigin returns the scheme://host[:port] origin for one http(s) URL.
func httpOrigin(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed == nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
		return "", false
	}
	return parsed.Scheme + "://" + parsed.Host, true
}

// AccessibilityTree reads the normalized accessibility tree of the target's
// active page. It carries no CDP endpoint or node handle and never changes the
// page. The response is verified against the exact live session and page.
func (s *Service) AccessibilityTree(ctx context.Context, owner string, id uuid.UUID) (*driver.AccessibilityTreeResponse, error) {
	var observed browser
	var provider scopedBrowser
	var scope *driver.WorkspaceScope
	pageID := ""
	if err := s.withReady(ctx, owner, id, func(state *runtimeTarget) error {
		var ok bool
		provider, ok = state.browser.(scopedBrowser)
		if !ok {
			return ErrUnavailable
		}
		var err error
		scope, err = state.ensureOwnerScope(ctx, s.now())
		if err != nil {
			return err
		}
		observed = state.browser
		pageID = observed.InitialDriverPageID()
		if pageID == "" {
			return ErrUnavailable
		}
		return nil
	}); err != nil {
		return nil, err
	}
	observeCtx, cancel := context.WithDeadline(driver.WithWorkspaceControl(ctx, scope.ControlID), scope.ExpiresAt)
	defer cancel()
	result, captureErr := provider.ObserveAccessibilityTree(observeCtx, pageID)
	err := s.withReady(ctx, owner, id, func(state *runtimeTarget) error {
		if state.browser != observed || state.ownerScope != scope {
			return ErrOffline
		}
		if captureErr != nil {
			return state.providerError(ctx, captureErr)
		}
		if result == nil || result.Tree == nil || result.SessionID != observed.ID() || result.PageID != pageID ||
			result.Tree.Contract != "bas-accessibility-tree-observation/v1" {
			return ErrUnavailable
		}
		state.lastUse = s.now()
		state.observeURL(result.Tree.URL, s.now())
		return nil
	})
	if err != nil {
		return nil, err
	}
	result.PageID = ""
	return result, nil
}

// ActivateSemanticRef clicks one opaque accessibility reference captured from
// a current AccessibilityTree observation. The caller must hold the target's
// control lease; the lease is rechecked under the target lock at dispatch.
// The instruction is a typed click only, with no arbitrary action or metadata.
func (s *Service) ActivateSemanticRef(ctx context.Context, owner string, id uuid.UUID, token, ref string) error {
	ref = strings.TrimSpace(ref)
	if !browserinteraction.ValidReference(ref) {
		return ErrInvalid
	}
	action := &actions.ActionDefinition{
		Type: actions.ActionType_ACTION_TYPE_CLICK,
		Params: &actions.ActionDefinition_Click{
			Click: &actions.ClickParams{Selector: "@bas-ref:" + ref},
		},
	}
	instruction := contracts.CompiledInstruction{
		NodeID: "semantic-ref",
		Action: action,
		Telemetry: &execution.StepTelemetryDirective{
			Screenshot: execution.ScreenshotCapturePolicy_SCREENSHOT_CAPTURE_POLICY_NEVER,
		},
	}
	return s.withControl(ctx, owner, id, token, func(state *runtimeTarget) error {
		scope := state.ownerScope
		if scope == nil || scope.ControlID == "" || !s.now().Before(scope.ExpiresAt) {
			return fmt.Errorf("%w: no active accessibility observation scope", ErrUnavailable)
		}
		provider, ok := state.browser.(scopedBrowser)
		if !ok {
			return ErrUnavailable
		}
		actCtx, cancel := context.WithDeadline(driver.WithWorkspaceControl(ctx, scope.ControlID), scope.ExpiresAt)
		defer cancel()
		outcome, err := provider.Run(actCtx, instruction)
		if err != nil {
			return state.providerError(ctx, err)
		}
		if !outcome.Success {
			return ErrUnavailable
		}
		return nil
	})
}
