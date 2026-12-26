package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/browsercapability"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/identity"
)

type paneReceiptIssuerFake struct {
	dedicated bool
	exclusive bool
	called    bool
	listed    bool
	grant     string
	profile   string
	owner     string
	session   string
	role      string
	err       error
}

func (f *paneReceiptIssuerFake) IssueBrowserPaneReceipt(_ context.Context, _ uuid.UUID, grant, profile, session, role string) (BrowserPaneReceipt, error) {
	f.called = true
	f.grant, f.profile, f.session, f.role = grant, profile, session, role
	return BrowserPaneReceipt{SessionID: session, Role: role, Receipt: "opaque-pane-receipt"}, f.err
}

func (f *paneReceiptIssuerFake) IssueBrowserPaneReceiptUntil(ctx context.Context, run uuid.UUID, grant, profile, session, role string, notAfter time.Time) (BrowserPaneReceipt, error) {
	issued, err := f.IssueBrowserPaneReceipt(ctx, run, grant, profile, session, role)
	issued.ExpiresAt = notAfter.Add(-time.Second)
	return issued, err
}

func (f *paneReceiptIssuerFake) ListBrowserPaneSessions(_ context.Context, _ uuid.UUID, grant, profile string) ([]BrowserPaneSession, error) {
	f.listed = true
	f.grant = grant
	f.profile = profile
	return []BrowserPaneSession{{SessionID: "bas-active", Mode: "managed", CanControl: true, ExclusiveControl: f.exclusive}}, nil
}

type paneListRunService struct {
	orchestration.RunService
	runs []*domain.Run
}

func (f paneListRunService) ListBrowserPaneRuns(context.Context, string, string) ([]*domain.Run, error) {
	return f.runs, nil
}
func (f paneListRunService) ListRunsByWebConsoleThread(_ context.Context, webSession, thread string) ([]*domain.Run, error) {
	matched := make([]*domain.Run, 0, len(f.runs))
	for _, run := range f.runs {
		if run != nil && run.WebConsoleSessionID == webSession && run.SessionID == thread {
			matched = append(matched, run)
		}
	}
	return matched, nil
}

func TestResolveBrowserPaneRequiresExactHumanOwnedRunThreadAndPermissions(t *testing.T) {
	runID := uuid.New()
	grant := "private-run-grant"
	run := &domain.Run{
		ID: runID, Status: domain.RunStatusRunning, ExecutionMode: domain.ExecutionModeInteractive,
		OwnerSubject: "human-1", WebConsoleSessionID: "web-1", SessionID: "thread-1",
		ResolvedConfig: &domain.RunConfig{Features: domain.FeatureFlags{BrowserCapability: &browsercapability.Capability{
			Enabled: true, GrantReceipt: grant, Permissions: browsercapability.PermissionProfileSpec{ProfileID: "profile-1", View: true, Control: true},
		}}},
	}
	issuer := &paneReceiptIssuerFake{}
	h := &Handler{svc: orchestration.HandlerServices{RunService: browserRunFake{run: run}}, browserPaneReceipts: issuer}
	call := func(subject, session, thread, role string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(browserPaneResolveRequest{RunID: runID.String(), WebConsoleSessionID: session, ThreadID: thread, SessionID: "bas-session-1", Role: role})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/browser/pane/resolve", strings.NewReader(string(body)))
		principal := identity.Principal{Kind: identity.ActorHuman, Subject: subject, Verified: true, Scopes: []string{"agent-manager:write"}}
		req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
		res := httptest.NewRecorder()
		h.ResolveBrowserPane(res, req)
		return res
	}
	if got := call("other-human", "web-1", "thread-1", "observe"); got.Code != http.StatusForbidden || issuer.called {
		t.Fatalf("foreign human: status=%d issuer_called=%t", got.Code, issuer.called)
	}
	if got := call("human-1", "web-other", "thread-1", "observe"); got.Code != http.StatusForbidden || issuer.called {
		t.Fatalf("wrong Web Console session: status=%d issuer_called=%t", got.Code, issuer.called)
	}
	if got := call("human-1", "web-1", "thread-other", "observe"); got.Code != http.StatusForbidden || issuer.called {
		t.Fatalf("wrong thread: status=%d issuer_called=%t", got.Code, issuer.called)
	}
	got := call("human-1", "web-1", "thread-1", "observe")
	if got.Code != http.StatusOK || !issuer.called {
		t.Fatalf("authorized observer: status=%d issuer_called=%t body=%s", got.Code, issuer.called, got.Body.String())
	}
	if issuer.grant != grant || issuer.profile != "profile-1" || issuer.session != "bas-session-1" || issuer.role != "observe" {
		t.Fatalf("issuer binding mismatch: %#v", issuer)
	}
	if strings.Contains(got.Body.String(), grant) || strings.Contains(got.Body.String(), "lease") {
		t.Fatalf("response disclosed authority internals: %s", got.Body.String())
	}
	run.ExecutionMode, run.HarnessSessionID, run.SessionID = domain.ExecutionModeAttached, "thread-1", ""
	if got := call("human-1", "web-1", "thread-1", "observe"); got.Code != http.StatusOK {
		t.Fatal(got.Body)
	}
	if got := call("human-1", "web-1", "thread-1", "control"); got.Code != http.StatusForbidden {
		t.Fatal(got.Body)
	}
	run.ExecutionMode, run.SessionID = domain.ExecutionModeInteractive, "thread-1"
	run.ApprovalState = domain.ApprovalStatePending
	issuer.called = false
	if got := call("human-1", "web-1", "thread-1", "control"); got.Code != http.StatusForbidden || issuer.called {
		t.Fatalf("control during unresolved approval: status=%d issuer_called=%t body=%s", got.Code, issuer.called, got.Body.String())
	}
	run.ApprovalState = domain.ApprovalStateNone
	run.ResolvedConfig.Features.BrowserCapability.Permissions.Control = false
	if got := call("human-1", "web-1", "thread-1", "control"); got.Code != http.StatusForbidden || issuer.called {
		t.Fatalf("control without persisted grant: status=%d issuer_called=%t body=%s", got.Code, issuer.called, got.Body.String())
	}
}

func TestResolveBrowserPaneFailsClosedWithoutReceiptIssuerOrViewPermission(t *testing.T) {
	runID := uuid.New()
	run := &domain.Run{
		ID: runID, Status: domain.RunStatusRunning, ExecutionMode: domain.ExecutionModeInteractive,
		OwnerSubject: "human-1", WebConsoleSessionID: "web-1", SessionID: "thread-1",
		ResolvedConfig: &domain.RunConfig{Features: domain.FeatureFlags{BrowserCapability: &browsercapability.Capability{
			Enabled: true, GrantReceipt: "grant", Permissions: browsercapability.PermissionProfileSpec{ProfileID: "profile-1"},
		}}},
	}
	request := func(h *Handler, role string) *httptest.ResponseRecorder {
		body := `{"run_id":"` + runID.String() + `","web_console_session_id":"web-1","thread_id":"thread-1","session_id":"bas-session","role":"` + role + `"}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/browser/pane/resolve", strings.NewReader(body))
		principal := identity.Principal{Kind: identity.ActorHuman, Subject: "human-1", Verified: true, Scopes: []string{"agent-manager:write"}}
		req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
		res := httptest.NewRecorder()
		h.ResolveBrowserPane(res, req)
		return res
	}
	if got := request(&Handler{svc: orchestration.HandlerServices{RunService: browserRunFake{run: run}}}, "observe"); got.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing Device Control issuer status=%d", got.Code)
	}
	issuer := &paneReceiptIssuerFake{}
	if got := request(&Handler{svc: orchestration.HandlerServices{RunService: browserRunFake{run: run}}, browserPaneReceipts: issuer}, "observe"); got.Code != http.StatusForbidden || issuer.called {
		t.Fatalf("missing view permission status=%d issuer_called=%t", got.Code, issuer.called)
	}
}

func TestResolveBrowserPaneAcceptsOnlyDedicatedWebConsoleServiceRole(t *testing.T) {
	runID := uuid.New()
	run := &domain.Run{
		ID: runID, Status: domain.RunStatusRunning, ExecutionMode: domain.ExecutionModeInteractive,
		OwnerSubject: "human-1", WebConsoleSessionID: "web-1", SessionID: "thread-1",
		ResolvedConfig: &domain.RunConfig{Features: domain.FeatureFlags{BrowserCapability: &browsercapability.Capability{
			Enabled: true, GrantReceipt: "private-grant", Permissions: browsercapability.PermissionProfileSpec{ProfileID: "profile-1", View: true},
		}}},
	}
	issuer := &paneReceiptIssuerFake{}
	h := &Handler{svc: orchestration.HandlerServices{RunService: browserRunFake{run: run}}, browserPaneReceipts: issuer}
	body := `{"run_id":"` + runID.String() + `","web_console_session_id":"web-1","thread_id":"thread-1","session_id":"bas-1","role":"observe","owner_subject":"human-1"}`
	call := func(subject string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/browser/pane/resolve", strings.NewReader(body))
		principal := identity.Principal{Kind: identity.ActorService, Subject: subject, Verified: true, Audience: "scenario-authenticator:agent-manager", Scopes: []string{browserPaneDelegatorScope}}
		req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
		res := httptest.NewRecorder()
		h.ResolveBrowserPane(res, req)
		return res
	}
	if got := call("unrelated-service"); got.Code != http.StatusForbidden || issuer.called {
		t.Fatalf("unrelated service: status=%d issuer_called=%t", got.Code, issuer.called)
	}
	if got := call(BrowserPaneDelegatorRole.Principal("web-console")); got.Code != http.StatusOK || !issuer.called {
		t.Fatalf("Web Console role: status=%d issuer_called=%t body=%s", got.Code, issuer.called, got.Body.String())
	}
	run.ExecutionMode, run.OwnerSubject, run.SessionID, run.HarnessSessionID = domain.ExecutionModeAttached, "", "", "codex-random-lease"
	service := BrowserPaneDelegatorRole.Principal("web-console")
	h.svc.RunService = paneListRunService{RunService: browserRunFake{run: run}, runs: []*domain.Run{run}}
	if got := call(service); got.Code != http.StatusOK {
		t.Fatalf("live owner-attested attachment: %s", got.Body)
	}
	issuer.called = false
	run.OwnerSubject = "different-owner"
	if got := call(service); got.Code != http.StatusForbidden || issuer.called {
		t.Fatal("foreign attachment accepted")
	}
	run.OwnerSubject = ""
	for _, candidates := range [][]*domain.Run{nil, {run, run}} {
		h.svc.RunService = paneListRunService{RunService: browserRunFake{run: run}, runs: candidates}
		if got := call(service); got.Code != http.StatusForbidden || issuer.called {
			t.Fatal("absent or ambiguous attachment accepted")
		}
	}
}

func TestListBrowserPaneSessionsRequiresOneExactRunningOwnerRun(t *testing.T) {
	runID := uuid.New()
	run := &domain.Run{ID: runID, Status: domain.RunStatusRunning, ExecutionMode: domain.ExecutionModeInteractive, OwnerSubject: "human-1", WebConsoleSessionID: "web-1", SessionID: "thread-1", ResolvedConfig: &domain.RunConfig{Features: domain.FeatureFlags{BrowserCapability: &browsercapability.Capability{Enabled: true, GrantReceipt: "private-grant", Permissions: browsercapability.PermissionProfileSpec{ProfileID: "profile-1", View: true, Control: true}}}}}
	issuer := &paneReceiptIssuerFake{}
	h := &Handler{svc: orchestration.HandlerServices{RunService: paneListRunService{runs: []*domain.Run{run}}}, browserPaneReceipts: issuer}
	body := browserPaneListRequest{WebConsoleSessionID: "web-1", ThreadID: "thread-1"}
	call := func() *httptest.ResponseRecorder {
		data, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/browser/pane/sessions", strings.NewReader(string(data)))
		req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "human-1", Verified: true, Scopes: []string{"agent-manager:write"}}))
		res := httptest.NewRecorder()
		h.ListBrowserPaneSessions(res, req)
		return res
	}
	other := uuid.NewString()
	body.ExpectedRunID = &other
	if call().Code != http.StatusConflict || issuer.listed {
		t.Fatal("listed sessions of replacement run")
	}
	body.ExpectedRunID = nil
	got := call()
	if got.Code != http.StatusOK || !issuer.listed || issuer.grant != "private-grant" || issuer.profile != "profile-1" {
		t.Fatalf("list status=%d issued=%t body=%s", got.Code, issuer.listed, got.Body.String())
	}
	if strings.Contains(got.Body.String(), "private-grant") || strings.Contains(got.Body.String(), "lease") {
		t.Fatalf("pane list leaked authority: %s", got.Body.String())
	}
	if !strings.Contains(got.Body.String(), `"can_control":true`) {
		t.Fatalf("AM control permission was not reflected in candidate: %s", got.Body.String())
	}
	run.ExecutionMode, run.HarnessSessionID, run.SessionID = domain.ExecutionModeAttached, "thread-1", ""
	if got := call(); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"can_control":false`) {
		t.Fatal(got.Body)
	}
	run.ExecutionMode, run.SessionID = domain.ExecutionModeInteractive, "thread-1"
	capability := run.ResolvedConfig.Features.BrowserCapability
	capability.Permissions.Control = false
	issuer.listed = false
	got = call()
	if got.Code != http.StatusOK || !issuer.listed || !strings.Contains(got.Body.String(), `"can_control":false`) {
		t.Fatalf("candidate exceeded AM's persisted control permission: status=%d listed=%t body=%s", got.Code, issuer.listed, got.Body.String())
	}
	capability.Permissions.Control = true
	issuer.listed = false
	h.svc.RunService = paneListRunService{runs: []*domain.Run{run, run}}
	got = call()
	if got.Code != http.StatusConflict || issuer.listed {
		t.Fatalf("ambiguous match status=%d issued=%t body=%s", got.Code, issuer.listed, got.Body.String())
	}
	issuer.listed = false
	tooMany := make([]*domain.Run, 1001)
	for i := range tooMany {
		tooMany[i] = run
	}
	h.svc.RunService = paneListRunService{runs: tooMany}
	got = call()
	if got.Code != http.StatusConflict || issuer.listed || !strings.Contains(got.Body.String(), "ambiguous_browser_pane_run") {
		t.Fatalf("large exact lookup did not detect ambiguity: status=%d listed=%t body=%s", got.Code, issuer.listed, got.Body.String())
	}
	run.Status = domain.RunStatusComplete
	issuer.listed = false
	h.svc.RunService = paneListRunService{runs: []*domain.Run{run}}
	got = call()
	if got.Code != http.StatusGone || issuer.listed || !strings.Contains(got.Body.String(), "browser_run_not_active") {
		t.Fatalf("finished exact run retained browser discovery: status=%d listed=%t body=%s", got.Code, issuer.listed, got.Body.String())
	}
}

func TestPrivateBrowserViewer(t *testing.T) {
	run := &domain.Run{ID: uuid.New(), Status: domain.RunStatusRunning, ExecutionMode: domain.ExecutionModeAttached, HarnessSessionID: "lease", OwnerSubject: "human-1", WebConsoleSessionID: "web-1", ResolvedConfig: &domain.RunConfig{Features: domain.FeatureFlags{BrowserCapability: &browsercapability.Capability{Enabled: true, GrantReceipt: "private-grant", Permissions: browsercapability.PermissionProfileSpec{ProfileID: "profile-1", View: true, Control: true}}}}}
	issuer := &paneReceiptIssuerFake{}
	h := &Handler{svc: orchestration.HandlerServices{RunService: paneListRunService{runs: []*domain.Run{run}}}, browserPaneReceipts: issuer}
	mux := http.NewServeMux()
	h.RegisterPrivateBrowserViewer(mux)
	for _, tc := range []struct {
		path, header string
		status       int
	}{
		{"sessions", "", 200}, {"sessions", "Cookie", 400}, {"sessions", "Authorization", 400}, {"yield", "", 400}, {"return", "", 400},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/browser/pane/"+tc.path, strings.NewReader(`{"web_console_session_id":"web-1","thread_id":"thread-1","owner_subject":"human-1"}`))
		if tc.header != "" {
			req.Header.Set(tc.header, "unexpected")
		}
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		if res.Code != tc.status || strings.Contains(res.Body.String(), `"can_control":true`) {
			t.Fatalf("%s %s: %d %s", tc.path, tc.header, res.Code, res.Body)
		}
	}
}

type attachedPaneService struct{ paneListRunService }

func (s attachedPaneService) GetRun(context.Context, uuid.UUID) (*domain.Run, error) {
	return s.runs[0], nil
}
func (s attachedPaneService) YieldBrowserPaneControl(_ context.Context, b orchestration.BrowserPaneControlBinding) (orchestration.BrowserPaneControlYield, error) {
	if b.AttachedLeaseID != "lease" || b.ThreadID != "native" {
		panic("wrong binding")
	}
	return orchestration.BrowserPaneControlYield{Receipt: "human", ExpiresAt: time.Now().Add(time.Minute)}, nil
}
func (s attachedPaneService) ConfirmBrowserPaneControl(orchestration.BrowserPaneControlBinding, string, time.Time) error {
	return nil
}
func (s attachedPaneService) ReturnBrowserPaneControl(_ context.Context, b orchestration.BrowserPaneControlBinding, r string) error {
	if b.AttachedLeaseID != "lease" || r != "human" {
		panic("wrong return")
	}
	return nil
}
func TestPrivateBrowserViewerAttachedYield(t *testing.T) {
	run := &domain.Run{ID: uuid.New(), Status: domain.RunStatusRunning, ExecutionMode: domain.ExecutionModeAttached, HarnessSessionID: "lease", WebConsoleSessionID: "wc", ResolvedConfig: &domain.RunConfig{Features: domain.FeatureFlags{BrowserCapability: &browsercapability.Capability{Enabled: true, GrantReceipt: "private", Permissions: browsercapability.PermissionProfileSpec{ProfileID: "profile", View: true, Control: true}}}}}
	issuer := &paneReceiptIssuerFake{}
	h := &Handler{svc: orchestration.HandlerServices{RunService: attachedPaneService{paneListRunService{runs: []*domain.Run{run}}}}, browserPaneReceipts: issuer}
	mux := http.NewServeMux()
	h.RegisterPrivateBrowserViewer(mux)
	call := func(path, role string, status int) {
		body, _ := json.Marshal(browserPaneResolveRequest{RunID: run.ID.String(), OwnerSubject: "owner", WebConsoleSessionID: "wc", ThreadID: "native", SessionID: "bas-active", Role: role, YieldReceipt: "human"})
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, httptest.NewRequest("POST", "/api/v1/browser/pane/"+path, strings.NewReader(string(body))))
		if res.Code != status {
			t.Fatalf("%s: %d %s", path, res.Code, res.Body)
		}
	}
	call("yield", "control", 403)
	issuer.exclusive = true
	call("yield", "control", 200)
	call("return", "observe", 200)
}

type sharedPaneIssuer struct {
	paneReceiptIssuerFake
	shared      bool
	noExclusive bool
}

func (f *sharedPaneIssuer) ListBrowserPaneSessions(ctx context.Context, id uuid.UUID, grant, profile string) ([]BrowserPaneSession, error) {
	if profile == browsercapability.SelectedTabProfileID {
		if f.shared {
			return []BrowserPaneSession{{SessionID: "tab", Mode: "user_attached", CanControl: true, ExclusiveControl: !f.noExclusive}}, nil
		}
		return nil, nil
	}
	return f.paneReceiptIssuerFake.ListBrowserPaneSessions(ctx, id, grant, profile)
}

func TestBrowserPanePrefersActiveSelectedTab(t *testing.T) {
	c := &browsercapability.Capability{Enabled: true, Mode: browsercapability.ModeManaged, GrantReceipt: "private", Permissions: browsercapability.PermissionProfileSpec{ProfileID: "managed-default", ProfileMode: browsercapability.SessionProfileFresh, View: true, Control: true}}
	run := &domain.Run{ID: uuid.New(), Status: domain.RunStatusRunning, ExecutionMode: domain.ExecutionModeAttached, HarnessSessionID: "lease", WebConsoleSessionID: "wc", ResolvedConfig: &domain.RunConfig{Features: domain.FeatureFlags{BrowserCapability: c}}}
	issuer := &sharedPaneIssuer{}
	h := &Handler{svc: orchestration.HandlerServices{RunService: attachedPaneService{paneListRunService{runs: []*domain.Run{run}}}}, browserPaneReceipts: issuer}
	mux := http.NewServeMux()
	h.RegisterPrivateBrowserViewer(mux)
	call := func(path string, body any) string {
		data, _ := json.Marshal(body)
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, httptest.NewRequest("POST", "/api/v1/browser/pane/"+path, strings.NewReader(string(data))))
		if res.Code != 200 {
			t.Fatalf("%s: %d %s", path, res.Code, res.Body)
		}
		return res.Body.String()
	}
	for _, tc := range []struct {
		allowed, shared  bool
		session, profile string
	}{
		{true, true, "tab", "selected-tab-default"}, {true, false, "bas-active", "managed-default"}, {false, true, "bas-active", "managed-default"},
	} {
		c.SelectedTabBrowser = tc.allowed
		issuer.shared = tc.shared
		result := call("sessions", map[string]string{"owner_subject": "owner", "web_console_session_id": "wc", "thread_id": "native"})
		var list struct{ Sessions []BrowserPaneSession }
		if json.Unmarshal([]byte(result), &list) != nil || len(list.Sessions) != 1 || list.Sessions[0].SessionID != tc.session || list.Sessions[0].CanControl != (tc.session == "tab") {
			t.Fatalf("%+v: %s", tc, result)
		}
		call("resolve", browserPaneResolveRequest{RunID: run.ID.String(), OwnerSubject: "owner", WebConsoleSessionID: "wc", ThreadID: "native", SessionID: tc.session, Role: "observe"})
		if tc.session == "tab" {
			req := browserPaneResolveRequest{RunID: run.ID.String(), OwnerSubject: "owner", WebConsoleSessionID: "wc", ThreadID: "native", SessionID: tc.session, Role: "control"}
			issuer.noExclusive = true
			data, _ := json.Marshal(req)
			res := httptest.NewRecorder()
			mux.ServeHTTP(res, httptest.NewRequest("POST", "/api/v1/browser/pane/yield", strings.NewReader(string(data))))
			if res.Code != http.StatusForbidden || issuer.role != "observe" {
				t.Fatalf("yield without exclusive control: %d %s", res.Code, res.Body)
			}
			issuer.noExclusive = false
			call("yield", req)
			if issuer.role != "control" || issuer.session != "tab" || issuer.profile != tc.profile {
				t.Fatalf("wrong control receipt: %+v", issuer)
			}
			req.Role, req.YieldReceipt = "observe", "human"
			call("return", req)
		}
		if issuer.profile != tc.profile || issuer.grant != "private" {
			t.Fatalf("%+v: wrong receipt profile %q", tc, issuer.profile)
		}
	}
}

func (f *paneReceiptIssuerFake) PairBrowserPane(_ context.Context, _ uuid.UUID, grant, profile, token string, dedicated bool, owner string) (panePairing, error) {
	f.dedicated = dedicated
	f.grant, f.profile, f.owner = grant, profile, owner
	return panePairing{SessionID: "tab", Code: "new-code", Origin: "http://127.0.0.1:5000", ExpiresAt: time.Now().Add(time.Minute)}, nil
}

func TestBrowserPanePairRequiresOwnerAndSelectedTab(t *testing.T) {
	c := &browsercapability.Capability{Enabled: true, Mode: browsercapability.ModeManaged, GrantReceipt: "secret-grant", Permissions: browsercapability.PermissionProfileSpec{ProfileID: "managed", ProfileMode: browsercapability.SessionProfileFresh, View: true}}
	run := &domain.Run{ID: uuid.New(), Status: domain.RunStatusRunning, ExecutionMode: domain.ExecutionModeInteractive, OwnerSubject: "owner", WebConsoleSessionID: "web", SessionID: "thread", ResolvedConfig: &domain.RunConfig{Features: domain.FeatureFlags{BrowserCapability: c}}}
	issuer := &paneReceiptIssuerFake{}
	h := &Handler{svc: orchestration.HandlerServices{RunService: paneListRunService{runs: []*domain.Run{run}}}, browserPaneReceipts: issuer}
	expected := run.ID.String()
	call := func(subject string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/browser/pane/pair", strings.NewReader(`{"expected_run_id":"`+expected+`","web_console_session_id":"web","thread_id":"thread"}`))
		req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: subject, Verified: true, Scopes: []string{"agent-manager:write"}}))
		res := httptest.NewRecorder()
		h.PairBrowserPane(res, req)
		return res
	}
	if call("owner").Code != 403 {
		t.Fatal("accepted disabled selected tab")
	}
	c.SelectedTabBrowser = true
	if call("other").Code == 200 || issuer.grant != "" {
		t.Fatal("accepted foreign owner")
	}
	expected = uuid.NewString()
	if call("owner").Code != http.StatusConflict || issuer.grant != "" {
		t.Fatal("paired a replacement run")
	}
	expected = run.ID.String()
	res := call("owner")
	if issuer.dedicated || issuer.owner != "owner" || res.Code != 200 || !strings.Contains(res.Body.String(), `"session_id":"tab"`) || issuer.grant != "secret-grant" || issuer.profile != browsercapability.SelectedTabProfileID || res.Header().Get("Cache-Control") != "no-store" || strings.Contains(res.Body.String(), "secret-grant") || !strings.Contains(res.Body.String(), "new-code") {
		t.Fatal("wrong pairing response", res.Code)
	}
	for _, tc := range []struct {
		bound   bool
		purpose string
		want    int
	}{{false, "", 200}, {true, "", 200}, {true, "agent-tab", 200}, {false, "agent-tab", 400}, {true, "unknown", 400}} {
		body := map[string]string{"owner_subject": "owner", "web_console_session_id": "web", "thread_id": "thread", "purpose": tc.purpose}
		if tc.bound {
			body["expected_run_id"] = expected
		}
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/browser/pane/pair", strings.NewReader(string(raw)))
		principal := identity.Principal{Kind: identity.ActorService, Subject: BrowserPaneDelegatorRole.Principal("web-console"), Verified: true, Audience: "scenario-authenticator:agent-manager", Scopes: []string{browserPaneDelegatorScope}}
		res := httptest.NewRecorder()
		h.PairBrowserPane(res, req.WithContext(identity.WithPrincipal(req.Context(), principal)))
		if res.Code != tc.want || (tc.want == 200 && issuer.dedicated != (tc.purpose == "agent-tab")) {
			t.Fatalf("bound=%v purpose=%s status=%d dedicated=%v", tc.bound, tc.purpose, res.Code, issuer.dedicated)
		}
	}
}
