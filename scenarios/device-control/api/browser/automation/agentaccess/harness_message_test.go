package agentaccess

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/vrooli/api-core/browserinteraction"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/harness"
)

type harnessProbe struct {
	calls          int
	command        driver.HarnessCommand
	beforeDispatch func()
	failure        error
}

func (p *harnessProbe) InvokeHarness(_ context.Context, call driver.HarnessCall, dispatch driver.HarnessDispatch) (json.RawMessage, error) {
	p.calls++
	if p.failure != nil {
		return nil, p.failure
	}
	if call.Method == "tools/list" {
		return json.RawMessage(`{"tools":[{"name":"browser_snapshot"}]}`), nil
	}
	if p.beforeDispatch != nil {
		p.beforeDispatch()
	}
	if _, err := dispatch(p.command); err != nil {
		return nil, err
	}
	return json.RawMessage(`{"content":[]}`), nil
}

func TestHarnessAuthorizesTheSessionAndRechecksAtDispatch(t *testing.T) {
	registry, err := harness.NewDefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	const discovery = `{"method":"tools/list"}`
	const click = `{"method":"tools/call","name":"browser_click","input":{"target":"e123"}}`
	const playwright = "playwright-mcp"
	for _, tc := range []struct {
		name, adapter, request string
		status, calls          int
		code                   string
		dispatches             int32
	}{
		{"discovery", playwright, discovery, 200, 1, "", 0},
		{"missing grant", playwright, discovery, 401, 0, "", 0},
		{"mixed authority", playwright, discovery, 401, 0, "", 0},
		{"wrong owner", playwright, discovery, 403, 0, "", 0},
		{"unknown", "unregistered", discovery, 400, 0, "", 0},
		{"external", "browser-use", discovery, 400, 0, "", 0},
		{"invalid method", playwright, `{"method":"browser_click"}`, 400, 0, "", 0},
		{"side effect in discovery", playwright, `{"method":"tools/list","name":"browser_click"}`, 400, 0, "", 0},
		{"read only", "accessibility-first", click, 403, 1, "", 0},
		{"mismatched operation", playwright, `{"method":"tools/call","name":"browser_snapshot"}`, 403, 1, "", 0},
		{"selector injection", playwright, click, 403, 1, "", 0},
		{"draft substitution", playwright, `{"method":"tools/call","name":"browser_draft_trace"}`, 403, 1, "", 0},
		{"grant revoked before dispatch", playwright, click, 403, 1, "", 0},
		{"stale", playwright, click, 409, 1, "ACCESSIBILITY_REFERENCE_STALE", 1},
		{"interrupted", playwright, click, 502, 1, "OUTCOME_UNKNOWN", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newPermissionParityHarness(t, "managed")
			defer h.close()
			probe := &harnessProbe{command: driver.HarnessCommand{Task: &browserinteraction.Task{Operation: "click", Ref: "e123"}}}
			router := chi.NewRouter()
			(&HTTPHandler{Broker: h.broker, Harnesses: registry, HarnessDriver: probe}).RegisterRoutes(router)
			req := httptest.NewRequestWithContext(h.ctx, http.MethodPost, "/sessions/"+h.info.SessionID+"/harnesses/"+tc.adapter+"/mcp", strings.NewReader(tc.request))
			req.Header.Set("X-Agent-Identity-Token", "identity")
			req.Header.Set(browserGrantHeader, "grant")
			switch tc.name {
			case "missing grant":
				req.Header.Del(browserGrantHeader)
			case "mixed authority":
				req.Header.Set(workspaceTargetCredentialHeader, "workspace")
			case "wrong owner":
				h.caller.value.Store("run:other")
			case "selector injection":
				probe.command.Task = &browserinteraction.Task{Operation: "click", Selector: "button"}
			case "grant revoked before dispatch":
				probe.beforeDispatch = func() { h.resolver.profile.Control = false }
			case "interrupted":
				probe.failure = &driver.Error{Status: 502, Message: "private diagnostics"}
			}
			reply := httptest.NewRecorder()
			router.ServeHTTP(reply, req)
			if reply.Code != tc.status || probe.calls != tc.calls || h.dispatches.Load() != tc.dispatches || h.actions.Load() != 0 || !strings.Contains(reply.Body.String(), tc.code) || strings.Contains(reply.Body.String(), "private diagnostics") {
				t.Errorf("HTTP %d harness=%d driver=%d effects=%d body=%s", reply.Code, probe.calls, h.dispatches.Load(), h.actions.Load(), reply.Body)
			}
		})
	}
}

func TestHarnessActionReturnsOnlyAnAcknowledgementToTheAdapter(t *testing.T) {
	h := newPermissionParityHarness(t, "managed")
	defer h.close()
	command := driver.HarnessCommand{Task: &browserinteraction.Task{Operation: "navigate", URL: "https://safe.test/next"}}
	result, err := h.broker.dispatchHarness(h.ctx, h.info.SessionID, "browser_navigate", command)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(result)
	if err != nil || string(wire) != `{"accepted":true}` || h.actions.Load() != 1 {
		t.Fatalf("action report=%s effects=%d err=%v", wire, h.actions.Load(), err)
	}
}
