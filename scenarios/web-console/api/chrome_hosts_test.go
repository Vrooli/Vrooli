package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/servicetoken"
	"web-console/internal/sessionstore"
)

func hostConsoleRequest(owner, action, body string) *http.Request {
	method := "POST"
	if action == "" {
		method = "GET"
	}
	req := httptest.NewRequest(method, "http://localhost:8080"+chromeHostsPath+action, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:8011"
	req.Header.Set("Origin", "http://localhost:8080")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	return req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: owner, Verified: true, Source: identity.SourcePersonalLocal, Scopes: []string{"web-console:read", "web-console:write"}, ExpiresAt: time.Now().Add(time.Hour)}))
}

func hostExtensionRequest(path, token string) *http.Request {
	req := httptest.NewRequest("POST", "http://127.0.0.1:18080"+chromeHostsPath+path, strings.NewReader(fmt.Sprintf(`{"token":%q}`, token)))
	req.RemoteAddr = "127.0.0.1:8011"
	req.Header.Set("Origin", chromeExtensionOrigin)
	return req
}

func TestChromeHosts(t *testing.T) {
	t.Setenv("API_PORT", "18080")
	db := openTestSQLite(t, ":memory:")
	if err := initSchema(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	h := newChromeHosts(db)
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/browser/pane/pair" {
			t.Error("unexpected request")
		}
		json.NewEncoder(w).Encode(panePairResponse{"fixture-private", "http://localhost:1234", time.Now().Add(time.Minute)})
	}))
	defer owner.Close()
	resolver := newWebConsoleBrowserPaneReceiptResolver(browserPaneTestSessionStore{meta: sessionstore.Metadata{ID: "wc", Owner: "owner", Status: sessionstore.StatusLive, NativeThreadID: "thread"}})
	resolver.private = nil
	resolver.resolve = func(context.Context) (string, error) { return owner.URL, nil }
	resolver.tokens = webConsoleBrowserPaneRole.NewTokens("web-console", func(context.Context) (string, error) { return "fixture", nil }, servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "fixture", ExpiresAt: time.Now().Add(time.Hour), Subject: webConsoleBrowserPaneRole.Principal("web-console"), Audience: webConsoleBrowserPaneRole.Audience, Scopes: []string{webConsoleBrowserPaneRole.Scope}}, nil
	}))
	router := mux.NewRouter()
	h.mount(router, resolver)
	run := func(req *http.Request, status int) string {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s got %d want %d", req.URL.Path, w.Code, status)
		}
		return w.Body.String()
	}
	local := hostConsoleRequest("owner", "/request", "")
	remote := hostConsoleRequest("owner", "/request", "")
	remote.Header.Set("CF-Connecting-IP", "192.0.2.1")
	if key, _ := h.offer(remote, time.Now().Add(time.Minute)); key != "" {
		t.Fatal("tunnel minted registration")
	}
	expired, _ := h.offer(local, time.Now().Add(-time.Minute))
	run(hostExtensionRequest("/register", expired), 403)
	token, origin := h.offer(local, time.Now().Add(time.Minute))
	if len(token) != 64 || origin != "http://127.0.0.1:18080" {
		t.Fatal("missing registration offer")
	}
	run(hostExtensionRequest("/poll", token), 403)
	wrong := hostExtensionRequest("/register", token)
	wrong.Header.Set("Origin", "https://example.org")
	run(wrong, 403)
	forwarded := hostExtensionRequest("/register", token)
	forwarded.Header.Set("X-Forwarded-Host", "localhost:8080")
	run(forwarded, 403)
	run(hostExtensionRequest("/register", token), 204)
	run(hostExtensionRequest("/register", token), 204)
	h = newChromeHosts(db)
	router = mux.NewRouter()
	h.mount(router, resolver)
	var list struct {
		Hosts []struct {
			ID     string
			Online bool
		}
	}
	body := run(hostConsoleRequest("owner", "", ""), 200)
	if strings.Contains(body, token) || strings.Contains(body, chromeDigest(token)) || json.Unmarshal([]byte(body), &list) != nil || len(list.Hosts) != 1 || list.Hosts[0].Online {
		t.Fatal("invalid restored inventory")
	}
	id := list.Hosts[0].ID
	if strings.Contains(run(hostConsoleRequest("other", "", ""), 200), id) {
		t.Fatal("foreign registration listed")
	}
	request := fmt.Sprintf(`{"host_id":%q,"destination":"google-cloud","web_console_session_id":"wc"}`, id)
	run(hostConsoleRequest("other", "/request", request), 404)
	run(hostConsoleRequest("owner", "/request", request), 409)
	run(hostConsoleRequest("owner", "/request", strings.Replace(request, "google-cloud", "https://example.com", 1)), 400)
	poll := func() chan *httptest.ResponseRecorder {
		ch := make(chan *httptest.ResponseRecorder, 1)
		req := hostExtensionRequest("/poll", token)
		ctx, cancel := context.WithTimeout(req.Context(), 3*time.Second)
		t.Cleanup(cancel)
		go func() { w := httptest.NewRecorder(); router.ServeHTTP(w, req.WithContext(ctx)); ch <- w }()
		for i := 0; i < 200; i++ {
			h.mu.Lock()
			online := h.listeners[id] != nil
			h.mu.Unlock()
			if online {
				return ch
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("listener unavailable")
		return nil
	}
	result := poll()
	run(hostConsoleRequest("owner", "/request", strings.Replace(request, `"wc"`, `"other"`, 1)), 403)
	reply := run(hostConsoleRequest("owner", "/request", request), 200)
	if strings.Contains(reply, "fixture-private") || !strings.Contains(reply, "expires_at") {
		t.Fatal("unsafe response")
	}
	delivered := <-result
	if delivered.Code != 200 || !strings.Contains(delivered.Body.String(), "fixture-private") || !strings.Contains(delivered.Body.String(), "google-cloud") {
		t.Fatal("request not delivered")
	}
	result = poll()
	forget := fmt.Sprintf(`{"host_id":%q}`, id)
	run(hostConsoleRequest("other", "/forget", forget), 404)
	run(hostConsoleRequest("owner", "/forget", forget), 204)
	if (<-result).Code != 403 {
		t.Fatal("listener not revoked")
	}
	run(hostExtensionRequest("/register", token), 403)
	run(hostExtensionRequest("/poll", token), 403)
}

func TestChromeHostsOfferWithoutRun(t *testing.T) {
	t.Setenv("API_PORT", "18080")
	router := mux.NewRouter()
	h := newChromeHosts(openTestSQLite(t, ":memory:"))
	h.mount(router, nil)
	for _, remote := range []bool{false, true} {
		req := hostConsoleRequest("owner", "/offer", "")
		if remote {
			req.Header.Set("CF-Connecting-IP", "192.0.2.1")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if remote {
			if w.Code != 403 {
				t.Fatal(w.Code)
			}
			continue
		}
		var body map[string]any
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &body) != nil || len(body) != 3 || body["registration_origin"] != "http://127.0.0.1:18080" || body["registration_code"] == nil || body["expires_at"] == nil {
			t.Fatal("invalid registration-only offer", w.Code)
		}
	}
}

func TestChromeAgentLaunch(t *testing.T) {
	t.Setenv("API_PORT", "18080")
	db := openTestSQLite(t, ":memory:")
	if err := initSchema(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	h := newChromeHosts(db)
	var connected atomic.Bool
	am := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/browser/resolve-context" {
			if r.Header.Get("X-Agent-Identity-Token") != "signed" || r.URL.Query().Get("profile_mode") != "user_attached" {
				w.WriteHeader(403)
				return
			}
			fmt.Fprint(w, `{"caller_id":"run:run-1","run_id":"run-1","web_console_session_id":"wc"}`)
			return
		}
		var binding map[string]string
		if json.NewDecoder(r.Body).Decode(&binding) != nil || binding["owner_subject"] != "owner" || binding["expected_run_id"] != "run-1" || binding["web_console_session_id"] != "wc" || binding["thread_id"] != "thread" || r.Header.Get("X-Agent-Identity-Token") != "" {
			t.Error("unbound request")
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/api/v1/browser/pane/sessions":
			list := paneSessionInternalResponse{RunID: "run-1", ThreadID: "thread"}
			if connected.Load() {
				list.Sessions = []paneSessionInternal{{SessionID: "new", Mode: "user_attached", CanControl: true}}
			}
			json.NewEncoder(w).Encode(list)
		case "/api/v1/browser/pane/pair":
			json.NewEncoder(w).Encode(map[string]any{"session_id": "new", "pairing_code": "sensitive", "bridge_origin": "http://localhost:1111", "expires_at": time.Now().Add(time.Minute)})
		default:
			w.WriteHeader(404)
		}
	}))
	defer am.Close()
	resolver := newWebConsoleBrowserPaneReceiptResolver(browserPaneTestSessionStore{meta: sessionstore.Metadata{ID: "wc", Owner: "owner", Status: sessionstore.StatusLive, NativeThreadID: "thread"}})
	resolver.private = nil
	resolver.resolve = func(context.Context) (string, error) { return am.URL, nil }
	resolver.tokens = webConsoleBrowserPaneRole.NewTokens("web-console", func(context.Context) (string, error) { return "fixture", nil }, servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "fixture", ExpiresAt: time.Now().Add(time.Hour), Subject: webConsoleBrowserPaneRole.Principal("web-console"), Audience: webConsoleBrowserPaneRole.Audience, Scopes: []string{webConsoleBrowserPaneRole.Scope}}, nil
	}))
	router := mux.NewRouter()
	h.mount(router, resolver)
	call := func(req *http.Request) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	launch := func(token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", chromeHostsPath+"/agent", strings.NewReader(body))
		req.Header.Set("X-Agent-Identity-Token", token)
		return call(req)
	}
	if launch("forged", "{}").Code != 403 || launch("signed", `{"host_id":"mychoice"}`).Code != 400 {
		t.Fatal("accepted untrusted selectors")
	}
	if !strings.Contains(launch("signed", "{}").Body.String(), "chrome_opt_in_required") {
		t.Fatal("missing opt-in")
	}
	token, _ := h.offer(hostConsoleRequest("owner", "/offer", ""), time.Now().Add(time.Minute))
	if call(hostExtensionRequest("/register", token)).Code != 204 {
		t.Fatal("registration")
	}
	if !strings.Contains(launch("signed", "{}").Body.String(), "chrome_offline") {
		t.Fatal("offline")
	}
	poll := hostExtensionRequest("/poll", token)
	poll.Body = io.NopCloser(strings.NewReader(fmt.Sprintf(`{"token":%q,"agent_tabs":true}`, token)))
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- call(poll) }()
	for i := 0; i < 200; i++ {
		h.mu.Lock()
		online := len(h.agentListeners) == 1
		h.mu.Unlock()
		if online {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	answer := make(chan *httptest.ResponseRecorder, 1)
	go func() { answer <- launch("signed", "{}") }()
	select {
	case request := <-done:
		if request.Code != 200 || !strings.Contains(request.Body.String(), "agent-tab") || !strings.Contains(request.Body.String(), "sensitive") {
			t.Fatal("bad delivery")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no agent request")
	}
	connected.Store(true)
	if launch("signed", "{}").Code != 409 {
		t.Fatal("duplicate launch")
	}
	ready := hostExtensionRequest("/ready", token)
	ready.Body = io.NopCloser(strings.NewReader(fmt.Sprintf(`{"token":%q,"session_id":"new"}`, token)))
	if call(ready).Code != 204 {
		t.Fatal("ready")
	}
	select {
	case res := <-answer:
		if res.Code != 200 || strings.Contains(res.Body.String(), "sensitive") || !strings.Contains(res.Body.String(), `"reused":false`) {
			t.Fatal(res.Code, res.Body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("launch timed out")
	}
	if !strings.Contains(launch("signed", "{}").Body.String(), `"reused":true`) {
		t.Fatal("no reuse")
	}
	call(hostExtensionRequest("/unregister", token))
	if launch("signed", "{}").Code != 409 {
		t.Fatal("reuse after revoke")
	}
}
