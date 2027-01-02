package control

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	execution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

var webViewSelector = regexp.MustCompile(`^(#[A-Za-z][A-Za-z0-9_-]{0,79}|\[data-testid="[A-Za-z0-9_-]{1,80}"\])$`)

// ValidateWebViewSteps binds the reviewed flow to one uninterrupted visit.
// A return to web content would require a new renderer and a fresh approval.
func ValidateWebViewSteps(flow Flow) error {
	var packageName, origin string
	last := -1
	for i, step := range flow.Steps {
		if strategy.Operation(step.Kind).Route != strategy.RouteWebView {
			continue
		}
		address, _ := step.Arguments["origin"].(string)
		selector, _ := step.Arguments["selector"].(string)
		uri, err := url.Parse(address)
		if err != nil || len(address) > 512 || (uri.Scheme != "https" && uri.Scheme != "http") || uri.Hostname() == "" || strings.HasSuffix(uri.Host, ":") || uri.Host != strings.ToLower(uri.Host) || uri.Scheme+"://"+uri.Host != address || uri.User != nil {
			return errors.New("WebView requires the exact HTTP or HTTPS origin without a path, credentials, query or fragment")
		}
		if uri.Port() != "" {
			if port, err := strconv.ParseUint(uri.Port(), 10, 16); err != nil || port == 0 || uri.Scheme == "http" && port == 80 || uri.Scheme == "https" && port == 443 {
				return errors.New("WebView requires a valid port")
			}
		}
		if len(step.Target) > 255 || !androidPackageName.MatchString(step.Target) || len(step.Arguments) != 2 || !webViewSelector.MatchString(selector) {
			return errors.New("WebView requires an Android package and a simple #id or [data-testid=\"id\"] selector")
		}
		if last >= 0 && (i != last+1 || step.Target != packageName || address != origin) || flow.ApplicationID != "" && flow.ApplicationID != step.Target {
			return errors.New("keep WebView steps together in one app and origin")
		}
		if step.RetryBudget != 0 || flow.RetryBudget != 0 || step.IdempotencyKey != "" {
			return errors.New("WebView steps require a fresh review without retries or cached receipts")
		}
		last, packageName, origin = i, step.Target, address
	}
	return nil
}

func (e *flowStep) webViewAction(ctx context.Context) error {
	if e.service.webViews == nil || isDeviceTargetActor(e.session.Actor) {
		return errWebViewStale
	}
	if e.webView == nil {
		var err error
		e.webView, err = e.startWebView(ctx)
		if err != nil {
			return err
		}
	}
	selector := e.step.Arguments["selector"].(string)
	var action actions.ActionDefinition
	switch e.step.Kind {
	case "webview-click":
		action.Type = actions.ActionType_ACTION_TYPE_CLICK
		action.Params = &actions.ActionDefinition_Click{Click: &actions.ClickParams{Selector: selector}}
	case "webview-visible":
		action.Type = actions.ActionType_ACTION_TYPE_ASSERT
		action.Params = &actions.ActionDefinition_Assert{Assert: &actions.AssertParams{Mode: base.AssertionMode_ASSERTION_MODE_VISIBLE, Selector: selector}}
	default:
		return errWebViewStale
	}
	perform := func() error {
		// The native timeline needs only the typed outcome, never implicit page evidence.
		outcome, err := e.webView.Run(ctx, contracts.CompiledInstruction{
			NodeID: e.step.ID, Index: len(e.result.Chapters), Action: &action,
			Telemetry: &execution.StepTelemetryDirective{Screenshot: execution.ScreenshotCapturePolicy_SCREENSHOT_CAPTURE_POLICY_NEVER},
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, errWebViewStale) {
			return errWebViewStale
		}
		if err != nil || !outcome.Success {
			if e.op.Assertion {
				return errors.New("WebView element visibility could not be verified")
			}
			return errors.New("WebView click could not be verified. Check the app before trying again.")
		}
		return nil
	}
	if e.op.Assertion {
		return perform()
	}
	return e.dispatch(ctx, perform)
}

func (e *flowStep) startWebView(ctx context.Context) (live engine.EngineSession, err error) {
	controller, ok := e.adapter.(strategy.WebViewController)
	if !ok {
		return nil, errWebViewStale
	}
	s := e.service
	endpoint, err := s.openWebView(ctx, controller, e.deviceID, e.session, e.flow.Transport, e.step.Target)
	if err != nil {
		return nil, errors.New("WebView unavailable. Open the debug-enabled app and check its attachment status.")
	}
	claimed := false
	defer func() {
		if !claimed {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if _, cleanupErr := s.DetachWebView(cleanup, e.deviceID, e.actor, endpoint.AttachmentID); cleanupErr != nil {
				err = errors.Join(err, errors.New("WebView owner cleanup pending"))
			}
		}
	}()
	if endpoint.RendererURL != e.step.Arguments["origin"] {
		return nil, errWebViewStale
	}
	runID := e.result.RunID
	exec := uuid.MustParse(runID)
	target := driver.AppTarget{TargetKind: driver.TargetKindAndroidWebView, TargetID: endpoint.AttachmentID, RendererID: endpoint.RendererID, RendererURL: endpoint.RendererURL, ScenarioName: e.step.Target, ContextID: runID, CDPTransport: "loopback-authenticated"}
	validation := driver.ValidationContext{TargetID: target.TargetID, ScenarioName: target.ScenarioName, ArtifactDigest: target.ArtifactDigest, ContextID: runID, WorkflowID: runID, IsolationLeaseID: e.session.ID}
	spec := engine.SessionSpec{AppTarget: &target, ValidationContext: &validation, ExecutionID: exec, WorkflowID: exec, ReuseMode: engine.ReuseModeFresh}
	spec.WebViewOwner = func(_ context.Context, t driver.AppTarget, v driver.ValidationContext) (engine.WebViewLease, error) {
		grant, err := s.claimWebView(e.operation, t, v, &e.session)
		claimed = err == nil
		return grant, err
	}
	live, err = s.webViews.StartSession(ctx, spec)
	if err != nil {
		return nil, errors.New("WebView attachment could not be verified. Check that the app still has one visible page on the approved origin.")
	}
	return live, nil
}
