package control

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/drivertest"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
	"google.golang.org/protobuf/proto"
)

const fixtureWebViewApp = "org.example.embedded"
const fixtureWebViewOrigin = "https://fixture.test"

func webViewTestFlow() Flow {
	web := func(id, kind, selector string) Step {
		return Step{ID: id, Kind: kind, Target: fixtureWebViewApp, Arguments: map[string]any{"origin": fixtureWebViewOrigin, "selector": selector}}
	}
	return Flow{Steps: []Step{
		{ID: "before", Kind: "assert-foreground", Target: fixtureWebViewApp},
		web("ready", "webview-visible", "#book"),
		web("reserve", "webview-click", "#book"),
		web("done", "webview-visible", `[data-testid="receipt"]`),
		{ID: "after", Kind: "assert-foreground", Target: fixtureWebViewApp},
	}}
}

func TestWebViewVisitScope(t *testing.T) {
	require.NoError(t, ValidateWebViewSteps(webViewTestFlow()))
	for name, edit := range map[string]func(*Flow){
		"selector": func(f *Flow) { f.Steps[2].Arguments["selector"] = "iframe >> #book" },
		"app":      func(f *Flow) { f.Steps[2].Target = "org.example.different" },
		"package":  func(f *Flow) { f.Steps[1].Target = "org.example;cmd" },
		"origin":   func(f *Flow) { f.Steps[1].Arguments["origin"] = "https://other.test" },
		"body":     func(f *Flow) { f.Steps[1].Arguments["script"] = "no" },
		"return":   func(f *Flow) { f.Steps[2] = Step{ID: "other", Kind: "wait"} },
		"retry":    func(f *Flow) { f.RetryBudget = 1 },
		"reuse":    func(f *Flow) { f.Steps[2].IdempotencyKey = "prior" },
		"revision": func(f *Flow) { f.ApplicationID = "org.example.other" },
	} {
		t.Run(name, func(t *testing.T) { f := webViewTestFlow(); edit(&f); require.Error(t, ValidateWebViewSteps(f)) })
	}
	for _, addr := range []string{"https://example.test/", "javascript:alert(1)", "https://user@example.test", "http://example.test:0", "http://example.test:99999", "https://example.test?x=1", "https://example.test#token"} {
		f := webViewTestFlow()
		f.Steps = f.Steps[1:2]
		f.Steps[0].Arguments["origin"] = addr
		require.Error(t, ValidateWebViewSteps(f), addr)
	}
}

type webViewVisit struct {
	*durableWebViewFixture
	foreground              string
	stale                   atomic.Bool
	starts, actions, closes atomic.Int32
	onRun                   func()
	onLookup                func()
}

func (v *webViewVisit) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{LockState: "unlocked", ScreenState: "on", ForegroundPackage: v.foreground}, nil
}
func (v *webViewVisit) ValidateWebView(ctx context.Context, endpoint strategy.WebViewEndpoint) error {
	status, err := v.InspectWebViewForward(ctx, endpoint)
	if err != nil || status != strategy.WebViewForwardMatches || endpoint.Package != v.foreground || endpoint.RendererID != v.endpoint.RendererID || v.stale.Load() {
		return errors.New("renderer replaced")
	}
	return nil
}
func newWebViewVisit(t *testing.T) (*Service, *webViewVisit, Session) {
	t.Helper()
	v := &webViewVisit{foreground: fixtureWebViewApp, durableWebViewFixture: &durableWebViewFixture{
		Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach), trace: &durableWebViewTrace{},
		endpoint: strategy.WebViewEndpoint{Package: fixtureWebViewApp, Socket: "webview_devtools_remote_4312", CDPEndpoint: "http://127.0.0.1:43123", Transport: "adb-forward", RendererID: "one-page", RendererURL: fixtureWebViewOrigin},
	}}
	db, err := sql.Open("sqlite", "file:"+uuid.NewString()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	s, err := NewWithDB(registry.New(v), db)
	require.NoError(t, err)
	require.NoError(t, s.SetWebViewBrokerDirectory(t.TempDir()))
	setupWebViewBrokerTestDevice(t, s, v.durableWebViewFixture, "fixture")
	handler := http.NewServeMux()
	handler.HandleFunc("/session/start", func(w http.ResponseWriter, r *http.Request) {
		v.starts.Add(1)
		fmt.Fprint(w, `{"session_id":"isolated","lease_id":"once"}`)
	})
	handler.HandleFunc("/session/isolated/run", func(w http.ResponseWriter, r *http.Request) {
		v.actions.Add(1)
		if v.onLookup != nil {
			v.onLookup()
		}
		if v.onRun != nil {
			v.onRun()
		}
		drivertest.Reply(w, r, &contracts.ProtoStepOutcome{Success: true, DomSnapshot: &contracts.ProtoDOMSnapshot{Html: proto.String("private-page")}})
	})
	handler.HandleFunc("/session/isolated/close", func(w http.ResponseWriter, r *http.Request) {
		v.closes.Add(1)
		fmt.Fprint(w, `{"success":true}`)
	})
	handler.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := driver.NewClientWithURL(server.URL, driver.WithHTTPClient(server.Client()))
	require.NoError(t, err)
	manager := session.NewManagerWithClient(client)
	v.onLookup = func() {
		if _, ok := manager.Get("isolated"); ok {
			t.Error("WebView appeared in browser inventory")
		}
	}
	pw, err := engine.NewPlaywrightEngineWithSessionManager(manager, nil)
	require.NoError(t, err)
	owner, err := engine.NewAndroidWebViewEngine(pw)
	require.NoError(t, err)
	owner.SetOwner(s.ClaimWebView)
	s.SetWebViewEngine(owner)
	lease, err := s.Acquire("fixture", "operator", time.Minute)
	require.NoError(t, err)
	return s, v, lease
}

func TestWebViewNativeTimeline(t *testing.T) { // [REQ:DVC-P1-007]
	s, v, lease := newWebViewVisit(t)
	ctx := t.Context()
	run := func(confirmed bool) (RunResult, error) {
		return s.RunWithLeaseConfirmed(ctx, webViewTestFlow(), lease.DeviceID, lease.Actor, lease.LeaseToken, confirmed)
	}
	_, err := run(false)
	require.ErrorContains(t, err, "explicit confirmation")
	require.Zero(t, v.starts.Load())
	res, err := run(true)
	require.NoError(t, err)
	require.Equal(t, "passed", res.Disposition, res.Chapters)
	require.Equal(t, lease.ID, res.Binding.LeaseID)
	require.Len(t, res.Chapters, 5)
	for i, step := range webViewTestFlow().Steps {
		require.Equal(t, step.ID, res.Chapters[i].ID)
		require.Equal(t, "passed", res.Chapters[i].Disposition)
	}
	require.EqualValues(t, 1, v.starts.Load())
	require.EqualValues(t, 3, v.actions.Load())
	require.EqualValues(t, 1, v.closes.Load())
	require.False(t, s.hasWebViewAttachment(lease.DeviceID))
	require.Len(t, v.trace.detached, 1)
	saved, err := json.Marshal(res)
	require.NoError(t, err)
	for _, private := range []string{"private-page", v.endpoint.CDPEndpoint, v.endpoint.Socket, lease.LeaseToken} {
		require.NotContains(t, string(saved), private)
	}
	v.onRun = func() { v.stale.Store(true) }
	res, err = run(true)
	require.NoError(t, err)
	require.Equal(t, "failed", res.Disposition)
	require.Len(t, res.Chapters, 2)
	require.EqualValues(t, 4, v.actions.Load())
	require.False(t, s.hasWebViewAttachment(lease.DeviceID))
	require.EqualValues(t, 2, v.closes.Load())
	require.Len(t, v.trace.detached, 2)
}

func TestWebViewGrantCannotCrossLeaseOrRenderer(t *testing.T) { // [REQ:DVC-P1-007]
	s, v, held := newWebViewVisit(t)
	ctx := t.Context()
	ep, err := s.AttachWebView(ctx, held.DeviceID, held.Actor, held.LeaseToken, fixtureWebViewApp)
	require.NoError(t, err)
	target := driver.AppTarget{TargetKind: driver.TargetKindAndroidWebView, TargetID: ep.AttachmentID, RendererID: ep.RendererID, RendererURL: ep.RendererURL, ContextID: "request", ArtifactDigest: "sha256:verified", ScenarioName: "fixture", CDPTransport: "loopback-authenticated"}
	validation := driver.ValidationContext{TargetID: target.TargetID, ContextID: target.ContextID, ArtifactDigest: target.ArtifactDigest, ScenarioName: target.ScenarioName, IsolationLeaseID: held.ID}
	spec := engine.SessionSpec{AppTarget: &target, ValidationContext: &validation, ExecutionID: uuid.New(), WorkflowID: uuid.New()}
	for _, mutate := range []func(*driver.AppTarget, *driver.ValidationContext){
		func(_ *driver.AppTarget, v *driver.ValidationContext) { v.IsolationLeaseID = "stale" },
		func(a *driver.AppTarget, _ *driver.ValidationContext) { a.RendererURL = "https://other.test" },
		func(a *driver.AppTarget, _ *driver.ValidationContext) { a.RendererID = "replaced" },
		func(a *driver.AppTarget, _ *driver.ValidationContext) { a.CDPEndpoint = ep.CDPEndpoint },
	} {
		copy := spec
		a, b := target, validation
		mutate(&a, &b)
		copy.AppTarget, copy.ValidationContext = &a, &b
		_, err := s.webViews.StartSession(ctx, copy)
		require.Error(t, err)
	}
	require.Zero(t, v.starts.Load())
	_, err = s.ListWebViewAttachmentRecoveries(ctx, held.DeviceID, held.LeaseToken)
	require.NoError(t, err)
	live, err := s.webViews.StartSession(ctx, spec)
	require.NoError(t, err)
	_, err = s.webViews.StartSession(ctx, spec)
	require.Error(t, err)
	_, err = s.DetachWebView(ctx, held.DeviceID, held.Actor, ep.AttachmentID)
	require.Error(t, err)
	_, err = s.EndPublicSession(ctx, held.ID, true)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return !s.hasWebViewAttachment(held.DeviceID) }, 2*time.Second, 10*time.Millisecond)
	require.NoError(t, live.Close(ctx))
	_, err = s.webViews.StartSession(ctx, spec)
	require.Error(t, err)
	require.EqualValues(t, 1, v.starts.Load())
	require.EqualValues(t, 1, v.closes.Load())
	require.Len(t, v.trace.detached, 1)
}
func TestWebViewAbandonedAttachmentReleased(t *testing.T) {
	s, v, held := newWebViewVisit(t)
	_, err := s.AttachWebView(t.Context(), held.DeviceID, held.Actor, held.LeaseToken, fixtureWebViewApp)
	require.NoError(t, err)
	_, err = s.EndPublicSession(t.Context(), held.ID, false)
	require.NoError(t, err)
	require.False(t, s.hasWebViewAttachment(held.DeviceID))
	require.Len(t, v.trace.detached, 1)
}

func TestWebViewFailedActivationDetachesOnlyOnce(t *testing.T) {
	s, v, held := newWebViewVisit(t)
	v.trace.activationErr = &strategy.WebViewAttachFailure{Stage: strategy.WebViewStageRendererDiscovery, Err: errors.New("no renderer")}
	_, err := s.AttachWebView(t.Context(), held.DeviceID, held.Actor, held.LeaseToken, fixtureWebViewApp)
	require.Error(t, err)
	require.False(t, s.hasWebViewAttachment(held.DeviceID))
	require.Len(t, v.trace.detached, 1)
	require.False(t, v.trace.forward)
	require.Zero(t, v.starts.Load())
}
