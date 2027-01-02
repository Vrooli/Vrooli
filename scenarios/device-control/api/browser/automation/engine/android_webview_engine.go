package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

// A WebViewOwner resolves an opaque attachment using the native device
// lease. Only this in-process owner can supply an endpoint. HTTP requests,
// stored plans and browser profiles never carry an ADB debug address.
type WebViewOwner func(context.Context, driver.AppTarget, driver.ValidationContext) (WebViewLease, error)
type WebViewLease struct {
	Context  context.Context
	Endpoint string
	Check    func(context.Context) error
	Release  func(context.Context) error
}

type AndroidWebViewEngine struct {
	playwright *PlaywrightEngine
}

func NewAndroidWebViewEngine(playwright *PlaywrightEngine) (*AndroidWebViewEngine, error) {
	if playwright == nil {
		return nil, errors.New("playwright engine is required")
	}
	return &AndroidWebViewEngine{playwright: playwright}, nil
}

func (e *AndroidWebViewEngine) Name() string { return "android-webview" }

func (e *AndroidWebViewEngine) Capabilities(ctx context.Context) (contracts.EngineCapabilities, error) {
	if e == nil || e.playwright == nil {
		return contracts.EngineCapabilities{}, errors.New("Android WebView engine is not configured")
	}
	capabilities, err := e.playwright.Capabilities(ctx)
	if err != nil {
		return contracts.EngineCapabilities{}, err
	}
	capabilities.Engine = e.Name()
	capabilities.AllowsParallelTabs = false
	capabilities.SupportsFileUploads = false
	capabilities.SupportsDownloads = false
	capabilities.SupportsAccessibility = false
	capabilities.SupportsVideo = false
	capabilities.SupportsHAR = false
	capabilities.SupportsTracing = false
	capabilities.SupportsPerfTrace = false
	capabilities.Notes = "One app renderer under an exclusive Android lease"
	return capabilities, nil
}

// SetOwner is wired at startup, before the runtime accepts requests.
func (e *AndroidWebViewEngine) SetOwner(owner WebViewOwner) { e.playwright.webViewOwner = owner }

func (e *AndroidWebViewEngine) StartSession(ctx context.Context, spec SessionSpec) (EngineSession, error) {
	if e == nil || e.playwright == nil || spec.AppTarget == nil || spec.ValidationContext == nil {
		return nil, errors.New("Android WebView requires a target and native lease")
	}
	target, v := *spec.AppTarget, *spec.ValidationContext
	if target.TargetKind != driver.TargetKindAndroidWebView || target.TargetID == "" || target.TargetID != v.TargetID ||
		target.ContextID == "" || target.ContextID != v.ContextID || target.ScenarioName == "" || target.ScenarioName != v.ScenarioName ||
		(spec.WebViewOwner == nil && target.ArtifactDigest == "") || target.ArtifactDigest != v.ArtifactDigest || target.RendererID == "" || target.RendererURL == "" || v.ProfileID != "" ||
		target.CDPEndpoint != "" || target.CDPTransport != "loopback-authenticated" || target.DownloadPath != "" || target.TestDatabaseRoot != "" || strings.TrimSpace(v.IsolationLeaseID) == "" {
		return nil, errors.New("Android WebView requires a matching app, attachment and lease")
	}
	if spec.FrameStreaming != nil || spec.ManagedSession != nil || len(spec.StorageState) != 0 || spec.SessionProfileVersion != "" || spec.BrowserProfile != nil || spec.FakeMicrophoneWav != "" || spec.Journey != nil || spec.Capabilities.NeedsParallelTabs || spec.Capabilities.NeedsFileUploads || spec.Capabilities.NeedsDownloads {
		return nil, errors.New("Android WebView requires one app-owned page without a browser profile")
	}
	owner := spec.WebViewOwner
	if owner == nil {
		owner = e.playwright.webViewOwner
	}
	if owner == nil {
		return nil, errors.New("Android WebView owner unavailable")
	}
	grant, err := owner(ctx, target, v)
	if err != nil {
		return nil, err
	}
	if grant.Context == nil || grant.Check == nil || grant.Release == nil {
		if grant.Release != nil {
			_ = grant.Release(context.WithoutCancel(ctx))
		}
		return nil, errors.New("Android WebView owner supplied an incomplete grant")
	}
	live := &androidWebViewSession{origin: target.RendererURL, grant: grant, start: time.Now().UTC(), recordingID: spec.RecordingID}
	if spec.RecordingStartAt != nil {
		live.start = spec.RecordingStartAt.UTC()
	}
	if err := grant.Check(ctx); err != nil {
		return nil, errors.Join(err, live.Close(ctx))
	}
	target.CDPEndpoint = grant.Endpoint
	spec.AppTarget, spec.ReuseMode = &target, ReuseModeFresh
	// A private index keeps the leased renderer out of raw browser-session
	// lookups. Closing the session releases its exact native grant.
	create, done := live.scope(ctx)
	live.session, err = e.playwright.createSession(create, spec, e.playwright.sessions.PrivateIndex())
	done()
	if err != nil {
		return nil, errors.Join(err, live.Close(ctx))
	}
	if err = grant.Check(ctx); err != nil {
		return nil, errors.Join(err, live.Close(ctx))
	}
	context.AfterFunc(grant.Context, func() { _ = live.Close(grant.Context) })
	return live, nil
}

type androidWebViewSession struct {
	busy        atomic.Bool
	closed      atomic.Bool
	origin      string
	session     EngineSession
	grant       WebViewLease
	start       time.Time
	recordingID string
	once        sync.Once
	closeErr    error
}

func (s *androidWebViewSession) scope(ctx context.Context) (context.Context, func()) {
	scoped, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.grant.Context, cancel)
	return scoped, func() { stop(); cancel() }
}

func (s *androidWebViewSession) Close(ctx context.Context) error {
	s.closed.Store(true)
	s.once.Do(func() {
		if s.session != nil {
			deadline, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			s.closeErr = s.session.Close(deadline)
			cancel()
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		s.closeErr = errors.Join(s.closeErr, s.grant.Release(cleanup))
	})
	return s.closeErr
}
func (s *androidWebViewSession) Reset(context.Context) error {
	return errors.New("WebView attachments cannot be reused")
}
func (s *androidWebViewSession) GetStorageState(context.Context) (json.RawMessage, error) {
	return nil, errors.New("WebView storage belongs to the app")
}

func (s *androidWebViewSession) Run(ctx context.Context, instruction contracts.CompiledInstruction) (contracts.StepOutcome, error) {
	if s.closed.Load() || !s.busy.CompareAndSwap(false, true) {
		return contracts.StepOutcome{}, errors.New("Android WebView is closed or busy")
	}
	defer s.busy.Store(false)
	if !s.admits(instruction) {
		return contracts.StepOutcome{}, errors.Join(errors.New("operation is outside the approved Android WebView"), s.Close(ctx))
	}
	scoped, done := s.scope(ctx)
	defer done()
	if err := s.grant.Check(scoped); err != nil {
		return contracts.StepOutcome{}, errors.Join(err, s.Close(ctx))
	}
	if s.closed.Load() {
		return contracts.StepOutcome{}, errors.New("Android WebView is closed")
	}
	outcome, err := s.session.Run(scoped, instruction)
	if check := s.grant.Check(scoped); check != nil {
		return contracts.StepOutcome{}, errors.Join(err, check, s.Close(ctx))
	}
	offset := max(time.Since(s.start).Milliseconds(), 0)
	outcome.RecordingOffsetMs = &offset
	outcome.RecordingID = s.recordingID
	if err != nil || !outcome.Success {
		err = errors.Join(err, s.Close(ctx))
	}
	return outcome, err
}

// Delivery workflows may navigate inside the admitted app. They cannot
// create pages, evaluate scripts, switch frames or replay an uncertain click.
func (s *androidWebViewSession) admits(in contracts.CompiledInstruction) bool {
	a := in.Action
	if a == nil || in.PreloadHTML != "" || in.Attempt > 1 || in.PageID != nil {
		return false
	}
	switch a.Type {
	case actions.ActionType_ACTION_TYPE_NAVIGATE:
		address, err := url.Parse(a.GetNavigate().GetUrl())
		return err == nil && address.User == nil && (address.Scheme == "https" || address.Scheme == "http") && address.Host != "" && address.Scheme+"://"+address.Host == s.origin
	case actions.ActionType_ACTION_TYPE_CLICK:
		return a.GetClick() != nil && a.GetClick().GetSelector() != "" && !a.GetClick().GetForce()
	case actions.ActionType_ACTION_TYPE_ASSERT:
		return a.GetAssert() != nil && a.GetAssert().GetSelector() != ""
	case actions.ActionType_ACTION_TYPE_INPUT:
		return a.GetInput() != nil && !a.GetInput().GetIsSensitive()
	case actions.ActionType_ACTION_TYPE_WAIT:
		return a.GetWait() != nil
	case actions.ActionType_ACTION_TYPE_KEYBOARD:
		return a.GetKeyboard() != nil
	case actions.ActionType_ACTION_TYPE_SCROLL:
		return a.GetScroll() != nil
	case actions.ActionType_ACTION_TYPE_SCREENSHOT:
		return a.GetScreenshot() != nil
	}
	return false
}

var _ AutomationEngine = (*AndroidWebViewEngine)(nil)
