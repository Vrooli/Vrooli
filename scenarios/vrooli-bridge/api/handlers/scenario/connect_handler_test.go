package scenario

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"vrooli-bridge/internal/auth"
	internal "vrooli-bridge/internal/scenario"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/api-core/scopecatalog"
	"github.com/vrooli/platform-go/desktopowner"
)

func TestClassifyScenarioProxyFailureDistinguishesMissingRoute(t *testing.T) {
	failure := classifyScenarioProxyFailure(errors.New("target scenario: scenario API returned HTTP 404"), "vrooli-onboarding", "/OperatorInputsService/ListOperatorInputs")

	require.Equal(t, connect.CodeFailedPrecondition, failure.code)
	require.Equal(t, "target_incompatible", failure.classification)
	require.False(t, failure.retry)
	require.Equal(t, http.StatusNotFound, failure.upstreamStatus)
	require.Contains(t, failure.message, "missing the required API procedure")
}

func TestClassifyScenarioProxyFailureReportsPlatformUnsupported(t *testing.T) {
	failure := classifyScenarioProxyFailure(errors.New("target scenario: scenario API returned HTTP 501"), "system-monitor", "/vrooli.system_monitor.v1.capacity.CapacityService/GetCapacityConsumers")

	require.Equal(t, connect.CodeUnimplemented, failure.code)
	require.Equal(t, "target_unsupported", failure.classification)
	require.False(t, failure.retry)
	require.Equal(t, http.StatusNotImplemented, failure.upstreamStatus)
	require.Contains(t, failure.message, "does not support API procedure")
	require.Contains(t, failure.message, "target's platform")
}

func TestClassifyScenarioProxyFailureKeepsTransientFailureRetryable(t *testing.T) {
	failure := classifyScenarioProxyFailure(errors.New("target scenario: scenario API returned HTTP 503"), "vrooli-onboarding", "/ReadinessService/GetReadiness")

	require.Equal(t, connect.CodeUnavailable, failure.code)
	require.Equal(t, "target_service_failure", failure.classification)
	require.True(t, failure.retry)
	require.Equal(t, http.StatusServiceUnavailable, failure.upstreamStatus)
}

// A missing procedure on a reachable target is version skew. The failure must
// say which revisions differ and how to update the target, in both the prose
// and machine-readable metadata, so callers stop recommending retry/re-apply.
func TestIncompatibleTargetFailureCarriesVersionSkewAndUpdatePath(t *testing.T) {
	failure := classifyScenarioProxyFailure(errors.New("target scenario: scenario API returned HTTP 404"), "vrooli-onboarding", "/OperatorInputsService/ListOperatorInputs").
		withVersionFacts(VersionFacts{TargetRevision: "8ec19147c85f+dirty", ControlPlaneRevision: "1911dc4aea6", UpdatePath: "reonboard", UpdateCommand: "vrooli-bridge onboard connect --host minimouse.local --user matt --source working-tree"})

	require.Contains(t, failure.message, "target runs revision 8ec19147c85f+dirty and the control plane runs 1911dc4aea6")
	require.Contains(t, failure.message, "`vrooli-bridge onboard connect --host minimouse.local")

	rec := httptest.NewRecorder()
	writeScenarioProxyFailure(rec, httptest.NewRequest(http.MethodPost, "/", nil), failure)
	require.Equal(t, "8ec19147c85f+dirty", rec.Header().Get("X-Vrooli-Target-Revision"))
	require.Equal(t, "1911dc4aea6", rec.Header().Get("X-Vrooli-Control-Plane-Revision"))
	require.Equal(t, "reonboard", rec.Header().Get("X-Vrooli-Update-Path"))
	require.Contains(t, rec.Header().Get("X-Vrooli-Update-Command"), "--source working-tree")
}

// A node on the control plane's revision whose scenario still 404s is running
// a stale process. The failure must say so and name the restart, not tell the
// operator to re-ship a tree the node already has.
func TestIncompatibleTargetOnSameRevisionNamesTheRestart(t *testing.T) {
	failure := classifyScenarioProxyFailure(errors.New("target scenario: scenario API returned HTTP 404"), "vrooli-onboarding", "/OperatorInputsService/ListOperatorInputs").
		withVersionFacts(VersionFacts{TargetRevision: "8585f56f4765+dirty", ControlPlaneRevision: "8585f56f4765", UpdatePath: "restart", UpdateCommand: `vrooli-bridge relay call --node-id n1 --scenario vrooli-onboarding --command "scenario restart"`})

	require.Contains(t, failure.message, "already has revision 8585f56f4765+dirty but its running scenario has not restarted onto it")
	require.Contains(t, failure.message, "scenario restart")
	require.NotContains(t, failure.message, "control plane runs")
}

// Transient failures are not version skew; their wording must not change.
func TestTransientFailureIgnoresVersionFacts(t *testing.T) {
	failure := classifyScenarioProxyFailure(errors.New("target scenario: scenario API returned HTTP 503"), "vrooli-onboarding", "/ReadinessService/GetReadiness")
	enriched := failure.withVersionFacts(VersionFacts{TargetRevision: "a", ControlPlaneRevision: "b", UpdateCommand: "x"})
	require.Equal(t, failure.message, enriched.message)
	require.Empty(t, enriched.version.UpdateCommand)
}

func TestShortRevisionKeepsWorkingTreeMarker(t *testing.T) {
	require.Equal(t, "8ec19147c85f+dirty", shortRevision("8ec19147c85f1cc8fdd57fcbf07ca047776f8179+dirty"))
	require.Equal(t, "1911dc4aea6", shortRevision("1911dc4aea6"))
	require.Equal(t, "", shortRevision(""))
}

func TestWriteScenarioProxyFailureUsesConnectErrorContract(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/targets/node-1/scenarios/vrooli-onboarding/procedure", nil)
	failure := scenarioProxyFailure{
		code:           connect.CodeFailedPrecondition,
		classification: "target_incompatible",
		message:        "target onboarding API is incompatible",
		upstreamStatus: http.StatusNotFound,
	}

	writeScenarioProxyFailure(rec, req, failure)

	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	require.Contains(t, rec.Body.String(), "target onboarding API is incompatible")
}

type scenarioTestService struct{ called bool }

func (s *scenarioTestService) Call(context.Context, internal.Request) (internal.Response, error) {
	s.called = true
	return internal.Response{}, nil
}

type desktopResponseService struct{}

func (desktopResponseService) Call(context.Context, internal.Request) (internal.Response, error) {
	return internal.Response{Body: []byte(`{"state":6}`)}, nil
}

type timeoutCaptureService struct{ request internal.Request }

func (s *timeoutCaptureService) Call(_ context.Context, request internal.Request) (internal.Response, error) {
	s.request = request
	return internal.Response{}, nil
}

func TestDesktopReadinessAllowsTimeForPortalGrant(t *testing.T) {
	for _, tc := range []struct {
		scenario, procedure string
		timeout             int64
	}{
		{"device-control", "vrooli.device_control.v1.desktop.DesktopSessionService/GetReadiness", 38},
		{"device-control", "vrooli.device_control.v1.desktop.DesktopSessionService/ReadFrame", 30},
		{"other", "vrooli.device_control.v1.desktop.DesktopSessionService/GetReadiness", 30},
	} {
		svc := &timeoutCaptureService{}
		h := NewHandler(Deps{Service: svc})
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{OwnerID: "owner-1"}))
		req = mux.SetURLVars(req, map[string]string{"node": "node-1", "scenario": tc.scenario, "procedure": tc.procedure})
		h.Call(httptest.NewRecorder(), req)
		require.Equal(t, tc.timeout, svc.request.TimeoutSeconds)
	}
}

func TestDesktopScenarioProxyPreservesConnectJSONForBrowser(t *testing.T) {
	h := NewHandler(Deps{Service: desktopResponseService{}})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/targets/node-1/scenarios/device-control/vrooli.device_control.v1.desktop.DesktopSessionService/GetReadiness", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{OwnerID: "owner-1"}))
	req = mux.SetURLVars(req, map[string]string{
		"node": "node-1", "scenario": "device-control", "procedure": "vrooli.device_control.v1.desktop.DesktopSessionService/GetReadiness",
	})
	rec := httptest.NewRecorder()

	h.Call(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	require.JSONEq(t, `{"state":6}`, rec.Body.String())
}

type desktopFailureService struct{ response internal.Response }

func (s desktopFailureService) Call(context.Context, internal.Request) (internal.Response, error) {
	return s.response, errors.New("target scenario: " + s.response.Error)
}

func TestDesktopScenarioProxyPreservesOnlyKnownOwnerOutcomes(t *testing.T) {
	const absent = `{"code":"not_found","message":"desktop session is not open"}`
	const pending = `{"code":"failed_precondition","message":"desktop input cleanup is pending"}`
	const protectedFocus = `{"code":"failed_precondition","message":"desktop preview is hidden while a protected field has focus"}`
	const unknownFocus = `{"code":"failed_precondition","message":"desktop preview is waiting for reliable focus evidence"}`
	const paused = `{"code":"failed_precondition","message":"desktop preview is paused by the controller"}`
	const revoked = `{"code":"failed_precondition","message":"desktop session is revoked"}`
	const stale = `{"code":"failed_precondition","message":"desktop lease epoch is stale"}`
	const viewerOnly = `{"code":"permission_denied","message":"desktop session is viewer-only"}`
	const unavailable = `{"code":"failed_precondition","message":"desktop is not ready"}`
	for _, tc := range []struct {
		name, method, body, upstreamError, wantBody string
		truncated                                   bool
		wantStatus                                  int
	}{
		{"reaped session", "CloseSession", absent, "scenario API returned HTTP 404", absent, false, http.StatusNotFound},
		{"draining capture", "CloseSession", pending, "scenario API returned HTTP 400", pending, false, http.StatusBadRequest},
		{"protected focus", "ReadFrame", protectedFocus, "scenario API returned HTTP 400", protectedFocus, false, http.StatusBadRequest},
		{"unknown focus", "ReadFrame", unknownFocus, "scenario API returned HTTP 400", unknownFocus, false, http.StatusBadRequest},
		{"manual privacy", "ReadFrame", paused, "scenario API returned HTTP 400", paused, false, http.StatusBadRequest},
		{"revoked input", "Input", revoked, "scenario API returned HTTP 400", revoked, false, http.StatusBadRequest},
		{"stale privacy change", "SetPreviewPrivacy", stale, "scenario API returned HTTP 400", stale, false, http.StatusBadRequest},
		{"viewer privacy denied", "SetPreviewPrivacy", viewerOnly, "scenario API returned HTTP 403", viewerOnly, false, http.StatusForbidden},
		{"privacy unavailable", "SetPreviewPrivacy", unavailable, "scenario API returned HTTP 400", unavailable, false, http.StatusBadRequest},
		{"revocation leaked via other method", "GetReadiness", revoked, "scenario API returned HTTP 400", "", false, http.StatusBadRequest},
		{"privacy leaked via other method", "CloseSession", protectedFocus, "scenario API returned HTTP 400", "", false, http.StatusBadRequest},
		{"missing procedure", "CloseSession", "404 page not found", "scenario API returned HTTP 404", "", false, http.StatusBadRequest},
		{"other method", "AttachViewer", absent, "scenario API returned HTTP 404", "", false, http.StatusBadRequest},
		{"mismatched status", "CloseSession", absent, "scenario API returned HTTP 400", "", false, http.StatusBadRequest},
		{"truncated body", "CloseSession", absent, "scenario API returned HTTP 404", "", true, http.StatusBadRequest},
		{"unrecognized owner error", "CloseSession", `{"code":"failed_precondition","message":"owner internals"}`, "scenario API returned HTTP 400", "", false, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			procedure := desktopowner.Service + "/" + tc.method
			h := NewHandler(Deps{Service: desktopFailureService{response: internal.Response{Body: []byte(tc.body), Error: tc.upstreamError, Truncated: tc.truncated}}})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/targets/node-1/scenarios/device-control/"+procedure, nil)
			req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{OwnerID: "owner-1"}))
			req = mux.SetURLVars(req, map[string]string{"node": "node-1", "scenario": desktopowner.Scenario, "procedure": procedure})
			rec := httptest.NewRecorder()

			h.Call(rec, req)

			require.Equal(t, tc.wantStatus, rec.Code)
			wantDesktopCode := ""
			if tc.name == "reaped session" {
				wantDesktopCode = desktopowner.CloseSessionAbsentCode
			} else if tc.name == "draining capture" {
				wantDesktopCode = desktopowner.CloseSessionCleanupPendingCode
			}
			require.Equal(t, wantDesktopCode, rec.Header().Get(desktopowner.ErrorCodeHeader))
			if tc.wantBody != "" {
				require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
				require.JSONEq(t, tc.wantBody, rec.Body.String())
			} else {
				require.NotContains(t, rec.Body.String(), desktopowner.SessionAbsentMessage)
				require.NotContains(t, rec.Body.String(), desktopowner.PreviewProtectedMessage)
				require.NotContains(t, rec.Body.String(), desktopowner.SessionRevokedMessage)
				require.NotContains(t, rec.Body.String(), "owner internals")
			}
		})
	}
}

func TestScenarioProxyRequiresOwnerBeforeAdmission(t *testing.T) {
	svc := &scenarioTestService{}
	h := NewHandler(Deps{Service: svc})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/targets/node-1/scenarios/vrooli-onboarding/not-a-procedure", nil)
	req = mux.SetURLVars(req, map[string]string{
		"node": "node-1", "scenario": "vrooli-onboarding", "procedure": "not-a-procedure",
	})
	rec := httptest.NewRecorder()

	h.Call(rec, req)

	require.Equal(t, http.StatusUnauthorized, rec.Code)
	require.False(t, svc.called)
}

func TestClassifyScenarioProxyFailurePreservesTargetDetail(t *testing.T) {
	body := []byte(`{"code":"unimplemented","message":"host unit accounting requires Linux cgroup v2"}`)
	failure := classifyScenarioProxyFailure(
		errors.New("target scenario: scenario API returned HTTP 501"),
		"system-monitor", "/vrooli.system_monitor.v1.capacity.CapacityService/GetCapacityConsumers", body,
	)
	require.Equal(t, connect.CodeUnimplemented, failure.code)
	require.Equal(t, "target_unsupported", failure.classification)
	require.Contains(t, failure.message, "host unit accounting requires Linux cgroup v2")
	require.Equal(t, "host unit accounting requires Linux cgroup v2", failure.targetDetail)

	rec := httptest.NewRecorder()
	writeScenarioProxyFailure(rec, httptest.NewRequest(http.MethodPost, "/", nil), failure)
	require.Contains(t, rec.Body.String(), "host unit accounting requires Linux cgroup v2")

	nested := classifyScenarioProxyFailure(
		errors.New("target scenario: scenario API returned HTTP 400"),
		"system-monitor", "/vrooli.system_monitor.v1.settings.SettingsService/UpdateSettings",
		[]byte(`{"error":{"code":"validation","message":"retention_days must be positive"}}`),
	)
	require.Equal(t, "contract_mismatch", nested.classification)
	require.Contains(t, nested.message, "retention_days must be positive")
}

func TestTargetErrorDetailIsBoundedAndIgnoresBoilerplate(t *testing.T) {
	require.Empty(t, targetErrorDetail([]byte(`{"message":"404 page not found"}`)))
	require.Empty(t, targetErrorDetail([]byte(`not json`)))
	require.Empty(t, targetErrorDetail())
	long := targetErrorDetail([]byte(`{"message":"line one\nline two ` + strings.Repeat("x", 400) + `"}`))
	require.Contains(t, long, "line one line two")
	require.NotContains(t, long, "\n")
	require.LessOrEqual(t, len([]rune(long)), 241)
}

// An app that works alone is named as itself, by its verified proof only.
func TestAnAppCallsAsItself(t *testing.T) {
	const demo, screen = "demo.Service/Change", "vrooli.device_control.v1.desktop.DesktopSessionService/ReadFrame"
	for name, c := range map[string]struct {
		who                 auth.Identity
		scenario, procedure string
		status              int
		subject             string
		app                 bool
	}{
		"a person":             {auth.Identity{OwnerID: "me", Kind: identity.ActorHuman}, "demo", demo, http.StatusOK, "me", false},
		"an app":               {auth.Identity{OwnerID: "service:monitor:night", Kind: identity.ActorService, Scopes: []string{auth.DispatchServiceScope}}, "demo", demo, http.StatusOK, "monitor", true},
		"without the right":    {auth.Identity{OwnerID: "service:monitor", Kind: identity.ActorService}, "demo", demo, http.StatusUnauthorized, "", false},
		"without a name":       {auth.Identity{OwnerID: "service:", Kind: identity.ActorService, Scopes: []string{auth.DispatchServiceScope}}, "demo", demo, http.StatusUnauthorized, "", false},
		"an agent":             {auth.Identity{OwnerID: "me", Kind: identity.ActorAgent}, "demo", demo, http.StatusUnauthorized, "", false},
		"an app at the screen": {auth.Identity{OwnerID: "service:monitor", Kind: identity.ActorService, Scopes: []string{auth.DispatchServiceScope}}, "device-control", screen, http.StatusForbidden, "", false},
	} {
		svc := &timeoutCaptureService{}
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		// What the caller says of itself counts for nothing.
		req.Header.Set("Vrooli-Caller", "somebody")
		req = req.WithContext(auth.WithIdentity(req.Context(), c.who))
		req = mux.SetURLVars(req, map[string]string{"node": "node-1", "scenario": c.scenario, "procedure": c.procedure})
		rec := httptest.NewRecorder()
		NewHandler(Deps{Service: svc}).Call(rec, req)
		require.Equal(t, c.status, rec.Code, name)
		require.Equal(t, c.subject, svc.request.Subject, name)
		require.Equal(t, c.app, svc.request.App, name)
	}
}

// Only a person at that computer lifts its own limit, so nobody tries again.
func TestTheLimitOfTheOtherComputerIsToldInItsWords(t *testing.T) {
	failure := classifyScenarioProxyFailure(errors.New("target scenario: "+nodestate.LimitedHere+"it allows less"), "demo", "/Change")
	require.Equal(t, connect.CodePermissionDenied, failure.code)
	require.False(t, failure.retry)
	require.Equal(t, "node_limited_there", failure.classification)
	require.Equal(t, nodestate.LimitedHere+"it allows less", failure.message)
}

// A limit that is set here is not an outage: the caller learns that asking
// again won't help, and what to do.
func TestMissingPermissionIsNotReportedAsUnreachable(t *testing.T) {
	refused := admit(scopecatalog.Catalog{Scopes: []scopecatalog.Scope{{Scenario: "system-monitor", Service: "CapacityService", Method: "QueueJob", Value: "system-monitor:destructive"}}}, nil,
		internal.Request{Actor: "owner", NodeID: "n", Scenario: "system-monitor", Service: "vrooli.system_monitor.v1.capacity.CapacityService", Method: "QueueJob"},
		internal.TargetNode{ID: "n", Scopes: []string{"system-monitor:read"}})
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Header.Set("Content-Type", "application/proto")
	writeScenarioProxyFailure(rec, r, classifyScenarioProxyFailure(fmt.Errorf("call: %w", refused), "system-monitor", "/QueueJob"))
	if rec.Code != http.StatusForbidden || rec.Header().Get("X-Vrooli-Retryable") != "false" || rec.Header().Get("X-Vrooli-Missing-Scope") != "system-monitor:destructive" ||
		!strings.Contains(rec.Header().Get("X-Vrooli-Target-Detail"), "Lift the limit") {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
}
