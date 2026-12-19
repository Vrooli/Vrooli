package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	commonv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
)

type consoleHubFixture struct {
	commonv1connect.UnimplementedConnectionServiceHandler
	rotated []string
	deleted string
}

func (f *consoleHubFixture) ListConnections(_ context.Context, req *connect.Request[commonv1.ListConnectionsRequest]) (*connect.Response[commonv1.ListConnectionsResponse], error) {
	if req.Msg.ConnectorId != "" {
		return nil, errors.New("unexpected provider filter")
	}
	var rows []*commonv1.Connection
	for _, id := range []string{"alternate", consoleKeyID, "research"} {
		provider := "openrouter"
		if id == "research" {
			provider = "firecrawl"
		}
		rows = append(rows, &commonv1.Connection{Id: id, ConnectorId: provider, ConnectorName: provider, Status: commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED, ReasonCode: "provider_rejected", ProviderCheckedAt: "2026-12-13T12:30:00Z", CredentialAuthorityRef: "private-ref", AccountIdentity: "private-subject", SupportedActions: []commonv1.ConnectionActionKind{commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_DELETE}})
	}
	return connect.NewResponse(&commonv1.ListConnectionsResponse{Connections: rows}), nil
}

func (f *consoleHubFixture) CreateConnection(_ context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	if req.Msg.ConnectionId != consoleKeyID || req.Msg.ConnectorId != "openrouter" || req.Msg.RequestId != "" {
		return nil, errors.New("wrong create target")
	}
	return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("exists"))
}

func (f *consoleHubFixture) RotateConnection(_ context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	if req.Msg.ConnectionId != consoleKeyID || req.Msg.ConnectorId != "openrouter" || req.Msg.RequestId != "" {
		return nil, errors.New("wrong rotation target")
	}
	f.rotated = append(f.rotated, req.Msg.CredentialValue)
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{}), nil
}

func (f *consoleHubFixture) DeleteConnection(_ context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	if req.Msg.ConnectorId != "openrouter" || req.Msg.RequestId != "" {
		return nil, errors.New("wrong deletion target")
	}
	f.deleted = req.Msg.ConnectionId
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{}), nil
}

func consoleHubRequest(method, body string) *http.Request {
	r := httptest.NewRequest(method, "/", strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:3141"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cf-Access-Jwt-Assertion", "signed-fixture")
	r.Header.Set("X-Vrooli-Identity", "untrusted")
	return r
}

func TestConsoleHubTargetsAndProjections(t *testing.T) {
	f := &consoleHubFixture{}
	_, handler := commonv1connect.NewConnectionServiceHandler(f)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cf-Access-Jwt-Assertion") != "signed-fixture" || r.Header.Get("X-Vrooli-Identity") != "" {
			t.Error("identity headers crossed boundary incorrectly")
		}
		handler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	s := &Server{integrationHubURL: srv.URL}
	w := httptest.NewRecorder()
	s.connectionsHandler(w, consoleHubRequest("GET", ""))
	var out struct {
		Connections []connectionMetadata `json:"connections"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Connections) != 3 || strings.Contains(w.Body.String(), "private-") {
		t.Fatalf("invalid projection %d %s", w.Code, w.Body.String())
	}
	for _, c := range out.Connections {
		if strings.Join(c.SupportedActions, ",") != "delete" || c.ProviderState != "rejected" || c.ProviderCheck == "" || c.ProviderCheckedAt != "2026-12-13T12:30:00Z" {
			t.Errorf("wrong action or check state for %s", c.ID)
		}
	}
	for _, key := range []string{"fixture-a", "fixture-b"} {
		w = httptest.NewRecorder()
		s.credentialProvisionHandler(w, consoleHubRequest("POST", `{"identity":"vrooli/openrouter","field":"api-key","value":"`+key+`"}`))
		if w.Code != 201 || strings.Contains(w.Body.String(), key) {
			t.Fatalf("provision %d", w.Code)
		}
	}
	w = httptest.NewRecorder()
	s.credentialDeleteHandler(w, consoleHubRequest("DELETE", `{"identity":"vrooli/openrouter","field":"api-key"}`))
	if w.Code != 204 || f.deleted != consoleKeyID || strings.Join(f.rotated, ",") != "fixture-a,fixture-b" {
		t.Fatal("mutations did not reach the exact console key")
	}
}

func TestConsoleHubProviderCheck(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/v1/integrations/provider-checks" || r.Method != "POST" || r.Header.Get("Cf-Access-Jwt-Assertion") != "signed-fixture" {
			t.Error("unexpected upstream operation")
		}
		var target providerTarget
		if json.NewDecoder(r.Body).Decode(&target) != nil {
			t.Error("missing target")
		}
		if target.ID == "redirect" {
			http.Redirect(w, r, "/unexpected", 307)
			return
		}
		if target.ID == "broken" {
			w.Write([]byte(`{"state":"sensitive"}`))
			return
		}
		if target.ID != "research" || target.Connector != "firecrawl" {
			t.Error("wrong target")
		}
		w.Write([]byte(`{"state":"quota_exhausted","checked_at":"2026-12-01T00:00:00Z","detail":"sensitive"}`))
	}))
	defer srv.Close()
	s := &Server{integrationHubURL: srv.URL}
	for _, tc := range []struct {
		payload string
		want    int
	}{
		{`{"id":"research","connector":"firecrawl","url":"https://example.org"}`, 400},
		{`{"id":"research","connector":"unreviewed"}`, 400},
		{`{"id":"research","connector":"firecrawl"}`, 200},
		{`{"id":"redirect","connector":"firecrawl"}`, 502},
		{`{"id":"broken","connector":"firecrawl"}`, 502},
	} {
		w := httptest.NewRecorder()
		s.providerCheckHandler(w, consoleHubRequest("POST", tc.payload))
		if w.Code != tc.want || strings.Contains(w.Body.String(), "sensitive") || (w.Code == 200 && !strings.Contains(w.Body.String(), "quota_exhausted")) {
			t.Errorf("response %d %s", w.Code, w.Body.String())
		}
	}
	if calls != 3 {
		t.Errorf("got %d calls, expected 3", calls)
	}
}

func TestConsoleHubRequiresOwnerAndSameOrigin(t *testing.T) {
	s := &Server{integrationHubURL: "https://hub.invalid"}
	for name, handler := range map[string]http.HandlerFunc{
		"list": s.connectionsHandler, "provision": s.credentialProvisionHandler,
		"delete": s.credentialDeleteHandler, "test": s.credentialTestHandler,
		"check": s.providerCheckHandler, "keys": s.keyActionHandler,
	} {
		for _, crossOrigin := range []bool{false, true} {
			body := `{"identity":"vrooli/openrouter","field":"api-key","value":"fixture"}`
			if name == "check" {
				body = `{"id":"research","connector":"firecrawl"}`
			}
			r := consoleHubRequest("POST", body)
			if crossOrigin {
				r.Header.Set("Origin", "https://other.example")
			} else {
				r.Header.Del("Cf-Access-Jwt-Assertion")
			}
			w := httptest.NewRecorder()
			handler(w, r)
			if w.Code != http.StatusForbidden {
				t.Errorf("%s crossOrigin=%v got %d", name, crossOrigin, w.Code)
			}
		}
	}
}

type keyFixture struct {
	commonv1connect.UnimplementedConnectionServiceHandler
	calls []string
	t     *testing.T
}
type (
	keyRequest  = connect.Request[commonv1.ConnectionMutationRequest]
	keyResponse = connect.Response[commonv1.ConnectionMutationResponse]
)

func (f *keyFixture) capture(action string, req *keyRequest) (*keyResponse, error) {
	f.calls = append(f.calls, action)
	target, scope := "firecrawl", "search"
	scenario, binding := "web-search", "live-search"
	if req.Msg.ConnectionId == "photos" {
		target, scope = "pexels", "media"
	} else if req.Msg.ConnectionId == "cloud" {
		target, scope = "browserbase", "browser-sessions"
		scenario, binding = "device-control", "local-browser"
	} else if req.Msg.ConnectionId != "research" {
		f.t.Error("wrong ID")
	}
	if req.Msg.ConnectorId != target || req.Header().Get("Cf-Access-Jwt-Assertion") != "signed-fixture" {
		f.t.Error("incorrect key target or owner")
	}
	if action == "BindConnection" || action == "UnbindConnection" {
		if req.Msg.BindingScenarioSlug != scenario || req.Msg.BindingContext != binding || strings.Join(req.Msg.RequiredScopes, ",") != scope {
			f.t.Error("wrong binding")
		}
	}
	want := ""
	if action == "CreateConnection" || action == "RotateConnection" {
		want = "fixture"
	}
	if req.Msg.CredentialValue != want {
		f.t.Error("incorrect key body")
	}
	if action == "CreateConnection" {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("fixture"))
	}
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{}), nil
}

func (f *keyFixture) ProbeConnection(_ context.Context, req *keyRequest) (*keyResponse, error) {
	return f.capture("ProbeConnection", req)
}

func (f *keyFixture) CreateConnection(_ context.Context, req *keyRequest) (*keyResponse, error) {
	return f.capture("CreateConnection", req)
}

func (f *keyFixture) RotateConnection(_ context.Context, req *keyRequest) (*keyResponse, error) {
	return f.capture("RotateConnection", req)
}

func (f *keyFixture) DeleteConnection(_ context.Context, req *keyRequest) (*keyResponse, error) {
	return f.capture("DeleteConnection", req)
}

func (f *keyFixture) BindConnection(_ context.Context, req *keyRequest) (*keyResponse, error) {
	return f.capture("BindConnection", req)
}

func (f *keyFixture) UnbindConnection(_ context.Context, req *keyRequest) (*keyResponse, error) {
	return f.capture("UnbindConnection", req)
}

func TestConsoleHubKeyActions(t *testing.T) {
	f := &keyFixture{t: t}
	_, handler := commonv1connect.NewConnectionServiceHandler(f)
	server := httptest.NewServer(handler)
	defer server.Close()
	s := &Server{integrationHubURL: server.URL}
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"action":"create","connector":"firecrawl","id":"research","value":"fixture"}`, 409},
		{`{"action":"rotate","connector":"firecrawl","id":"research","value":"fixture"}`, 204},
		{`{"action":"probe","connector":"firecrawl","id":"research"}`, 204},
		{`{"action":"enable-search","connector":"firecrawl","id":"research"}`, 204},
		{`{"action":"disable-search","connector":"firecrawl","id":"research"}`, 204},
		{`{"action":"enable-search","connector":"pexels","id":"photos"}`, 204},
		{`{"action":"enable-browserbase","connector":"browserbase","id":"cloud"}`, 204},
		{`{"action":"disable-browserbase","connector":"browserbase","id":"cloud"}`, 204},
		{`{"action":"enable-search","connector":"browserbase","id":"cloud"}`, 400},
		{`{"action":"enable-browserbase","connector":"firecrawl","id":"research"}`, 400},
		{`{"action":"enable-browserbase","connector":"browserbase","id":"cloud","value":"fixture"}`, 400},
		{`{"action":"create","connector":"browserbase","id":"path/key","value":"fixture"}`, 400},
		{`{"action":"enable-search","connector":"openrouter","id":"research"}`, 400},
		{`{"action":"delete","connector":"firecrawl","id":"research"}`, 204},
		{`{"action":"delete","connector":"firecrawl","id":"web-console-openrouter"}`, 400},
		{`{"action":"delete","connector":"gmail","id":"research"}`, 400},
		{`{"action":"create","connector":"firecrawl","id":"research"}`, 400},
		{`{"action":"probe","connector":"firecrawl","id":"research","value":"fixture"}`, 400},
		{`{"action":"rotate","connector":"external","id":"research","value":"fixture"}`, 400},
		{`{"action":"delete","connector":"firecrawl","id":"research","owner":"other"}`, 400},
	} {
		w := httptest.NewRecorder()
		s.keyActionHandler(w, consoleHubRequest("POST", tc.body))
		if w.Code != tc.status || strings.Contains(w.Body.String(), "fixture") || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("wanted %d got %d", tc.status, w.Code)
		}
	}
	if strings.Join(f.calls, ",") != "CreateConnection,RotateConnection,ProbeConnection,BindConnection,UnbindConnection,BindConnection,BindConnection,UnbindConnection,DeleteConnection" {
		t.Errorf("unexpected mutations %v", f.calls)
	}
}

func TestProjectHubSearchBinding(t *testing.T) {
	c := &commonv1.Connection{
		Id: "research", ConnectorId: "firecrawl", Status: commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED,
		SupportedActions: []commonv1.ConnectionActionKind{commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_BIND, commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_UNBIND},
		Bindings:         []*commonv1.ConnectionBinding{{ScenarioSlug: "web-search"}},
	}
	if strings.Join(projectHubConnection(c).SupportedActions, ",") != "enable-search" {
		t.Error("generic binding incorrectly enabled search")
	}
	c.Bindings[0].Context = "live-search"
	if strings.Join(projectHubConnection(c).SupportedActions, ",") != "disable-search" {
		t.Error("expected disable action")
	}
	c.ConnectorId = "browserbase"
	if strings.Join(projectHubConnection(c).SupportedActions, ",") != "enable-browserbase" {
		t.Fatal("missing browser grant action")
	}
	c.Bindings[0].ScenarioSlug = "device-control"
	c.Bindings[0].Context = "local-browser"
	if strings.Join(projectHubConnection(c).SupportedActions, ",") != "disable-browserbase" {
		t.Fatal("missing browser revoke action")
	}
	c.ConnectorId = "openrouter"
	if len(projectHubConnection(c).SupportedActions) != 0 {
		t.Error("unsupported provider offered search")
	}
}

func TestConsoleHubDelegatedRequestsStayRestricted(t *testing.T) {
	s := &Server{integrationHubURL: "https://hub.invalid"}
	for _, name := range []string{"X-Agent-Identity-Token", "X-Agent-Operation-Token"} {
		r := consoleHubRequest("POST", `{"action":"enable-search","connector":"firecrawl","id":"research"}`)
		r.Header.Set(name, "agent")
		w := httptest.NewRecorder()
		s.keyActionHandler(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatalf("delegated call got %d", w.Code)
		}
	}
}

func TestConsoleHubRequiresSecureBase(t *testing.T) {
	for _, base := range []string{"http://external.test", "https://user@external.test", "https://external.test?key=test", "https://external.test#fragment"} {
		s := &Server{integrationHubURL: base}
		if _, err := s.hubClient(); err == nil || s.hubAvailable() {
			t.Error("unsafe Hub URL accepted")
		}
	}
}
