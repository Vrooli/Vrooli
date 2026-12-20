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
		json.NewEncoder(w).Encode(panePairResponse{PairingCode: "fixture-private", BridgeOrigin: "http://localhost:1234", ExpiresAt: time.Now().Add(time.Minute)})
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
			ID        string `json:"id"`
			Online    bool   `json:"online"`
			AgentTabs bool   `json:"agent_tabs"`
		}
	}
	body := run(hostConsoleRequest("owner", "", ""), 200)
	if strings.Contains(body, token) || strings.Contains(body, chromeDigest(token)) || json.Unmarshal([]byte(body), &list) != nil || len(list.Hosts) != 1 || list.Hosts[0].Online || list.Hosts[0].AgentTabs {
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
	poll := func(fields string) chan *httptest.ResponseRecorder {
		ch := make(chan *httptest.ResponseRecorder, 1)
		req := hostExtensionRequest("/poll", token)
		req.Body = io.NopCloser(strings.NewReader(fmt.Sprintf(`{"token":%q%s}`, token, fields)))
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
	metadata := `,"extension_version":"1.6.3","protocol_versions":["1"],"capabilities":["host-poll","selected-tab-control"]`
	result := poll(metadata)
	inventory := run(hostConsoleRequest("owner", "", ""), 200)
	if !strings.Contains(inventory, `"extension_version":"1.6.3"`) || !strings.Contains(inventory, `"status":"compatible"`) {
		t.Fatal("host metadata missing from inventory", inventory)
	}
	run(hostConsoleRequest("owner", "/request", strings.Replace(request, `"wc"`, `"other"`, 1)), 403)
	optin := httptest.NewRecorder()
	router.ServeHTTP(optin, hostConsoleRequest("owner", "/request", strings.Replace(request, "google-cloud", "agent-tab", 1)))
	if optin.Code != http.StatusConflict || !strings.Contains(optin.Body.String(), "chrome_opt_in_required") {
		t.Fatal("agent tab allowed without standing opt-in", optin.Code, optin.Body.String())
	}
	reply := run(hostConsoleRequest("owner", "/request", request), 200)
	if strings.Contains(reply, "fixture-private") || !strings.Contains(reply, "expires_at") {
		t.Fatal("unsafe response")
	}
	delivered := <-result
	if delivered.Code != 200 || !strings.Contains(delivered.Body.String(), "fixture-private") || !strings.Contains(delivered.Body.String(), "google-cloud") {
		t.Fatal("request not delivered")
	}
	reload := fmt.Sprintf(`{"host_id":%q}`, id)
	run(hostConsoleRequest("other", "/reload", reload), 404)
	run(hostConsoleRequest("owner", "/reload", fmt.Sprintf(`{"host_id":%q,"web_console_session_id":"wc"}`, id)), 400)
	startReload := func() chan *httptest.ResponseRecorder {
		ch := make(chan *httptest.ResponseRecorder, 1)
		req := hostConsoleRequest("owner", "/reload", reload)
		go func() { w := httptest.NewRecorder(); router.ServeHTTP(w, req); ch <- w }()
		return ch
	}
	ack := func(requestID, outcome, reason string) *httptest.ResponseRecorder {
		req := hostExtensionRequest("/ack", token)
		req.Body = io.NopCloser(strings.NewReader(fmt.Sprintf(`{"token":%q,"request_id":%q,"outcome":%q,"reason":%q}`, token, requestID, outcome, reason)))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	// An explicit busy refusal must come back as a refusal, not success.
	result = poll("")
	reloadReply := startReload()
	reloaded := <-result
	var deliveredReload struct {
		RequestID   string `json:"request_id"`
		Destination string `json:"destination"`
	}
	if reloaded.Code != 200 || json.Unmarshal(reloaded.Body.Bytes(), &deliveredReload) != nil ||
		deliveredReload.RequestID == "" || deliveredReload.Destination != "reload-extension" || deliveredReload.RequestID == "extension-reload" {
		t.Fatal("reload request not delivered", reloaded.Code, reloaded.Body.String())
	}
	if reply := ack(deliveredReload.RequestID, "refused", "busy"); reply.Code != 204 {
		t.Fatal("reload refusal was not acknowledged", reply.Code)
	}
	if reply := <-reloadReply; reply.Code != http.StatusConflict || !strings.Contains(reply.Body.String(), "host_busy") {
		t.Fatal("reload refusal was reported as success", reply.Code, reply.Body.String())
	}

	// Accepted reload completes only when the new extension version reconnects.
	result = poll("")
	reloadReply = startReload()
	reloaded = <-result
	if reloaded.Code != 200 || json.Unmarshal(reloaded.Body.Bytes(), &deliveredReload) != nil || deliveredReload.Destination != "reload-extension" {
		t.Fatal("second reload request not delivered", reloaded.Code, reloaded.Body.String())
	}
	if reply := ack(deliveredReload.RequestID, "accepted", ""); reply.Code != 204 {
		t.Fatal("reload acceptance was not acknowledged", reply.Code)
	}
	reconnect := hostExtensionRequest("/poll", token)
	reconnect.Body = io.NopCloser(strings.NewReader(fmt.Sprintf(
		`{"token":%q,"reload_request_id":%q,"extension_version":"1.6.4","protocol_versions":["1"],"capabilities":["host-poll","selected-tab-control"]}`,
		token, deliveredReload.RequestID)))
	run(reconnect, 204)
	if reply := <-reloadReply; reply.Code != 200 || !strings.Contains(reply.Body.String(), `"status":"reloaded"`) || !strings.Contains(reply.Body.String(), `"extension_version":"1.6.4"`) {
		t.Fatal("reload did not wait for reconnected metadata", reply.Code, reply.Body.String())
	}

	// Acceptance without a reconnect receipt is not success.
	h.reloadTimeout = 30 * time.Millisecond
	result = poll("")
	reloadReply = startReload()
	reloaded = <-result
	if reloaded.Code != 200 || json.Unmarshal(reloaded.Body.Bytes(), &deliveredReload) != nil || deliveredReload.Destination != "reload-extension" {
		t.Fatal("timeout reload request not delivered", reloaded.Code, reloaded.Body.String())
	}
	if reply := ack(deliveredReload.RequestID, "accepted", ""); reply.Code != 204 {
		t.Fatal("timeout reload acceptance not acknowledged", reply.Code)
	}
	if reply := <-reloadReply; reply.Code != http.StatusAccepted || !strings.Contains(reply.Body.String(), `"status":"reconnecting"`) {
		t.Fatal("unconfirmed reload was reported as success", reply.Code, reply.Body.String())
	}
	h.reloadTimeout = defaultChromeReloadTimeout
	result = poll("")
	forget := fmt.Sprintf(`{"host_id":%q}`, id)
	run(hostConsoleRequest("other", "/forget", forget), 404)
	run(hostConsoleRequest("owner", "/forget", forget), 204)
	if (<-result).Code != 403 {
		t.Fatal("listener not revoked")
	}
	run(hostExtensionRequest("/register", token), 403)
	run(hostExtensionRequest("/poll", token), 403)
}

func TestChromeHostsPendingWithoutActiveRun(t *testing.T) {
	t.Setenv("API_PORT", "18080")
	db := openTestSQLite(t, ":memory:")
	if err := initSchema(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	h := newChromeHosts(db)
	am := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/browser/pane/pair" {
			t.Errorf("unexpected Agent Manager request %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(http.StatusGone)
		_, _ = io.WriteString(w, `{"error":"browser_run_not_active"}`)
	}))
	defer am.Close()
	resolver := chromeHostTestResolver(am)
	router := mux.NewRouter()
	h.mount(router, resolver)
	call := func(req *http.Request) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	token, _ := h.offer(hostConsoleRequest("owner", "/offer", ""), time.Now().Add(time.Minute))
	if call(hostExtensionRequest("/register", token)).Code != 204 {
		t.Fatal("register")
	}
	poll := hostExtensionRequest("/poll", token)
	poll.Body = io.NopCloser(strings.NewReader(fmt.Sprintf(`{"token":%q,"agent_tabs":true}`, token)))
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- call(poll) }()
	var id string
	if err := db.QueryRowContext(t.Context(), "SELECT id FROM chrome_hosts WHERE owner_key=?", chromeDigest("owner")).Scan(&id); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200; i++ {
		h.mu.Lock()
		online := h.agentListeners[id] != nil
		h.mu.Unlock()
		if online {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	response := call(hostConsoleRequest("owner", "/request",
		fmt.Sprintf(`{"host_id":%q,"web_console_session_id":"wc","destination":"agent-tab"}`, id)))
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"pending":true`) || strings.Contains(response.Body.String(), "pairing_code") {
		t.Fatal("pending request was not returned", response.Code, response.Body.String())
	}
	var delivered chromeRequest
	select {
	case result := <-done:
		if result.Code != 200 || json.Unmarshal(result.Body.Bytes(), &delivered) != nil || !delivered.Pending ||
			delivered.Destination != "agent-tab" || delivered.RequestID != "wc" || delivered.PairingCode != "" {
			t.Fatal("invalid pending delivery", result.Code, result.Body.String())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pending request timed out")
	}
	pending := hostConsoleRequest("owner", "/pending?session_id=wc", "")
	pending.Method = http.MethodGet
	if status := call(pending); status.Code != 200 || !strings.Contains(status.Body.String(), `"pending":false`) {
		t.Fatal("unexpected pending status before extension ready", status.Code, status.Body.String())
	}
	ready := hostExtensionRequest("/pending", token)
	ready.Body = io.NopCloser(strings.NewReader(fmt.Sprintf(`{"token":%q,"request_id":"wc"}`, token)))
	if status := call(ready); status.Code != 204 {
		t.Fatal("pending ready failed", status.Code)
	}
	if status := call(pending); status.Code != 200 || !strings.Contains(status.Body.String(), `"pending":true`) {
		t.Fatal("pending status did not confirm", status.Code, status.Body.String())
	}
	foreign := hostConsoleRequest("other", "/pending?session_id=wc", "")
	foreign.Method = http.MethodGet
	if status := call(foreign); status.Code != 200 || !strings.Contains(status.Body.String(), `"pending":false`) {
		t.Fatal("other owner saw pending state", status.Code, status.Body.String())
	}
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

func chromeHostTestResolver(am *httptest.Server) *webConsoleBrowserPaneReceiptResolver {
	resolver := newWebConsoleBrowserPaneReceiptResolver(browserPaneTestSessionStore{meta: sessionstore.Metadata{ID: "wc", Owner: "owner", Status: sessionstore.StatusLive, NativeThreadID: "thread"}})
	resolver.private = nil
	resolver.resolve = func(context.Context) (string, error) { return am.URL, nil }
	resolver.tokens = webConsoleBrowserPaneRole.NewTokens("web-console", func(context.Context) (string, error) { return "fixture", nil }, servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "fixture", ExpiresAt: time.Now().Add(time.Hour), Subject: webConsoleBrowserPaneRole.Principal("web-console"), Audience: webConsoleBrowserPaneRole.Audience, Scopes: []string{webConsoleBrowserPaneRole.Scope}}, nil
	}))
	return resolver
}

func TestChromeAgentLaunch(t *testing.T) {
	t.Setenv("API_PORT", "18080")
	db := openTestSQLite(t, ":memory:")
	if err := initSchema(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	h := newChromeHosts(db)
	h.hub = NewConversationHub()
	updates, _, _ := h.hub.Subscribe(0)
	defer h.hub.Unsubscribe(updates)
	var connected, dedicated, replacement, manual, controller atomic.Bool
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
				list.Sessions = []paneSessionInternal{{SessionID: "new", Mode: "user_attached", CanControl: true, UserSelected: manual.Load(), Controller: controller.Load()}}
			}
			json.NewEncoder(w).Encode(list)
		case "/api/v1/browser/pane/pair":
			if replacement.Load() {
				w.WriteHeader(409)
				return
			}
			dedicated.Store(binding["purpose"] == "agent-tab")
			json.NewEncoder(w).Encode(map[string]any{"session_id": "new", "pairing_code": "sensitive", "bridge_origin": "http://localhost:1111", "expires_at": time.Now().Add(time.Minute)})
		default:
			w.WriteHeader(404)
		}
	}))
	defer am.Close()
	resolver := chromeHostTestResolver(am)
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
	access := func(owner, action, id string) *httptest.ResponseRecorder {
		return call(hostConsoleRequest(owner, "/access", fmt.Sprintf(`{"web_console_session_id":"wc","action":%q,"request_id":%q}`, action, id)))
	}
	if access("owner", "check", "").Code != 204 {
		t.Fatal("forgery raised an approval")
	}
	requestID := func() string {
		response := launch("signed", "{}")
		if response.Code != 409 || !strings.Contains(response.Body.String(), `"approval_pending":true`) || strings.Contains(response.Body.String(), "request_id") {
			t.Fatal("agent did not receive pending state only")
		}
		result := access("owner", "check", "")
		var ask struct {
			ID      string    `json:"request_id"`
			Expires time.Time `json:"expires_at"`
		}
		if json.Unmarshal(result.Body.Bytes(), &ask) != nil || ask.ID == "" || !ask.Expires.After(time.Now()) || strings.Contains(result.Body.String(), "run-1") {
			t.Fatal("owner did not get a short-lived decision")
		}
		return ask.ID
	}
	id := requestID()
	if access("someone-else", "check", "").Code != 204 || access("someone-else", "approve", id).Code != 409 ||
		access("owner", "approve", "wrong").Code != 409 || requestID() != id {
		t.Fatal("approval was not owner-bound or deduplicated")
	}
	select {
	case update := <-updates.events:
		if update.Kind != HubKindBrowserAccessChanged || update.SessionID != "wc" || update.Payload != struct{}{} {
			t.Fatal("unexpected conversation event or private content")
		}
	default:
		t.Fatal("no conversation event")
	}
	if len(updates.events) != 0 {
		t.Fatal("duplicate requests spammed the conversation")
	}
	if access("owner", "decline", id).Code != 204 || access("owner", "approve", id).Code != 409 ||
		!strings.Contains(launch("signed", "{}").Body.String(), `"approval_pending":false`) || access("owner", "check", "").Code != 204 {
		t.Fatal("decline did not suppress a retry")
	}
	h.mu.Lock()
	old := h.access["wc"]
	old.expires = time.Now().Add(-time.Second)
	h.access["wc"] = old
	h.mu.Unlock()
	next := requestID()
	if next == id || access("owner", "approve", id).Code != 409 {
		t.Fatal("expired request reused")
	}
	replacement.Store(true)
	if access("owner", "approve", next).Code != 409 {
		t.Fatal("approved a replacement run")
	}
	replacement.Store(false)
	approval := access("owner", "approve", next)
	if approval.Code != 200 || !strings.Contains(approval.Body.String(), "sensitive") || strings.Contains(approval.Body.String(), "session_id") ||
		approval.Header().Get("Cache-Control") != "no-store" || dedicated.Load() || access("owner", "approve", next).Code != 409 {
		t.Fatal("single-tab approval was not exclusive and private", approval.Code)
	}
	if launch("signed", "{}").Code != 409 {
		t.Fatal("agent got control before browser confirmation")
	}
	waiting := access("owner", "check", "")
	if waiting.Code != http.StatusOK || !strings.Contains(waiting.Body.String(), `"waiting_for_tab":true`) ||
		strings.Contains(waiting.Body.String(), "sensitive") || access("someone-else", "check", "").Code != http.StatusNoContent {
		t.Fatal("only the owner may see the pending tab handoff")
	}
	connected.Store(true)
	manual.Store(true)
	if retry := launch("signed", "{}"); retry.Code != 200 || !strings.Contains(retry.Body.String(), `"session_id":"new"`) {
		t.Fatal("confirmed tab not returned to requesting run")
	}
	if access("owner", "check", "").Code != http.StatusNoContent {
		t.Fatal("completed handoff still visible")
	}
	controller.Store(true)
	if retry := launch("signed", "{}"); retry.Code != 409 || !strings.Contains(retry.Body.String(), "chrome_busy") {
		t.Fatal("claimed while the owner was in control")
	}
	controller.Store(false)
	if retry := launch("signed", "{}"); retry.Code != 200 || !strings.Contains(retry.Body.String(), `"reused":true`) {
		t.Fatal("lost the same manually approved tab after release")
	}
	manual.Store(false)
	connected.Store(false)
	token, _ := h.offer(hostConsoleRequest("owner", "/offer", ""), time.Now().Add(time.Minute))
	if call(hostExtensionRequest("/register", token)).Code != 204 {
		t.Fatal("registration")
	}
	if !strings.Contains(launch("signed", "{}").Body.String(), "chrome_offline") {
		t.Fatal("offline")
	}
	t.Run("approval targets only the chosen online owner host", func(t *testing.T) {
		pending := requestID()
		remote := func(hostID string) *httptest.ResponseRecorder {
			body := fmt.Sprintf(`{"web_console_session_id":"wc","action":"approve","request_id":%q,"host_id":%q}`, pending, hostID)
			request := hostConsoleRequest("owner", "/access", body)
			request.Header.Set("CF-Connecting-IP", "192.0.2.1")
			return call(request)
		}
		var host string
		if err := db.QueryRowContext(t.Context(), "SELECT id FROM chrome_hosts WHERE owner_key=?", chromeDigest("owner")).Scan(&host); err != nil {
			t.Fatal(err)
		}
		if remote("foreign").Code != http.StatusNotFound || remote(host).Code != http.StatusConflict {
			t.Fatal("unavailable hosts accepted a pairing")
		}
		messages := make(chan chromeRequest, 1)
		h.listeners[host] = messages
		defer delete(h.listeners, host)
		reply := remote(host)
		if reply.Code != http.StatusOK || strings.Contains(reply.Body.String(), "sensitive") || !strings.Contains(reply.Body.String(), "expires_at") {
			t.Fatal("remote approval disclosed the pairing or failed")
		}
		select {
		case req := <-messages:
			if req.Destination != "existing" || req.RequestID != "wc" || req.PairingCode != "sensitive" || dedicated.Load() {
				t.Fatal("approval did not offer one manually selected tab")
			}
		default:
			t.Fatal("no remote pairing")
		}
		connected.Store(true)
		defer connected.Store(false)
		if launch("signed", "{}").Code != http.StatusOK {
			t.Fatal("verified remote share unavailable")
		}
	})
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
		if !dedicated.Load() || request.Code != 200 || !strings.Contains(request.Body.String(), "agent-tab") || !strings.Contains(request.Body.String(), "sensitive") {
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

func TestChromeHostCompatibilityAssessment(t *testing.T) {
	legacy := assessChromeExtension(chromeHostExtension{})
	if legacy.Status != "compatible" {
		t.Fatalf("legacy protocol-v1 host was flagged: %#v", legacy)
	}
	compatible := assessChromeExtension(chromeHostExtension{
		Version: "1.6.3", Protocols: []string{"1"}, Capabilities: []string{"host-poll"},
	})
	if compatible.Status != "compatible" {
		t.Fatalf("compatible metadata was flagged: %#v", compatible)
	}
	required := []chromeHostExtension{
		{Version: "1.6.3", Protocols: []string{"2"}, Capabilities: []string{"host-poll"}},
		{Version: "1.6.3", Protocols: []string{"1"}, Capabilities: []string{"selected-tab-control"}},
		{Version: "not-a-version", Protocols: []string{"1"}, Capabilities: []string{"host-poll"}},
	}
	for _, metadata := range required {
		if assessment := assessChromeExtension(metadata); assessment.Status != "update_required" {
			t.Fatalf("metadata %#v was not flagged for update: %#v", metadata, assessment)
		}
	}
}
