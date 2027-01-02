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
			online := h.listeners[id] != nil || h.popupListeners[id] != nil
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
	result := poll(metadata + `,"inventory_status":"partial","extension_inventory":[{"id":"offokopcpedbcbhcpgfclbhgnibkjeem","version":"1.6.3","enabled":true}]`)
	inventory := run(hostConsoleRequest("owner", "", ""), 200)
	if !strings.Contains(inventory, `"inventory_status":"partial"`) || !strings.Contains(inventory, `"extension_version":"1.6.3"`) || !strings.Contains(inventory, `"status":"update_recommended"`) {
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
	if delivered.Header().Get("X-Vrooli-Host-Inventory") != "1" {
		t.Fatal("missing inventory negotiation")
	}
	if delivered.Code != 200 || !strings.Contains(delivered.Body.String(), "fixture-private") || !strings.Contains(delivered.Body.String(), "google-cloud") {
		t.Fatal("request not delivered")
	}
	closeResult := poll(metadata)
	closeRequest := fmt.Sprintf(`{"host_id":%q,"destination":"close-tab","web_console_session_id":"wc","tab_id":42}`, id)
	run(hostConsoleRequest("owner", "/request", closeRequest), 200)
	closed := <-closeResult
	if closed.Code != 200 || !strings.Contains(closed.Body.String(), `"destination":"close-tab"`) || !strings.Contains(closed.Body.String(), `"tab_id":42`) {
		t.Fatal("close-tab request not delivered", closed.Code, closed.Body.String())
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

	popup := fmt.Sprintf(`{"host_id":%q,"extension_id":"glkbmfelkldgpbiogkcbagnifkiedgkb"}`, id)
	run(hostConsoleRequest("other", "/open-extension", popup), 404)
	run(hostConsoleRequest("owner", "/open-extension", strings.Replace(popup, "glkbmfelkldgpbiogkcbagnifkiedgkb", strings.Repeat("a", 32), 1)), 400)
	targeted := strings.Replace(popup, "{", `{"studio_id":"session-1",`, 1)
	// An online desktop renews its one-shot poll after each response.
	// A command arriving in the gap must wait, then validate the new target.
	stale := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, hostConsoleRequest("owner", "/open-extension", targeted))
		stale <- w
	}()
	for i := 0; i < 100; i++ {
		h.mu.Lock()
		waiting := h.pollChanged != nil
		h.mu.Unlock()
		if waiting {
			break
		}
		time.Sleep(time.Millisecond)
	}
	pending := poll(strings.Replace(metadata, "selected-tab-control", "open-extension", 1) + `,"studio_id":"session-2"`)
	if reply := <-stale; reply.Code != 409 || !strings.Contains(reply.Body.String(), "popup_target_changed") {
		t.Fatal("did not revalidate after reconnect", reply.Code, reply.Body.String())
	}
	releasePoll := startReload()
	var gapCommand chromeRequest
	if err := json.Unmarshal((<-pending).Body.Bytes(), &gapCommand); err != nil {
		t.Fatal(err)
	}
	if ack(gapCommand.RequestID, "refused", "busy").Code != 204 || (<-releasePoll).Code != 409 {
		t.Fatal("could not finish poll")
	}
	inlineBody := func(target, action string) string {
		return strings.Replace(target, "{", fmt.Sprintf(`{"popup_command":{"action":%q},`, action), 1)
	}
	run(hostConsoleRequest("owner", "/open-extension", inlineBody(popup, "open")), 400)
	for _, invalid := range []string{"", "a.b", strings.Repeat("a", 129)} {
		run(hostConsoleRequest("owner", "/open-extension", inlineBody(targeted, invalid)), 400)
	}
	for _, outcome := range []string{"accepted", "refused", "agent", "inline", "inline-agent"} {
		fields := strings.Replace(metadata, "selected-tab-control", "open-extension", 1)
		body := popup
		inline := strings.HasPrefix(outcome, "inline")
		agent := outcome == "agent" || outcome == "inline-agent"
		if inline {
			fields = strings.Replace(fields, "open-extension", `open-extension","inline-popup`, 1)
		}
		if agent || inline {
			outcome = "accepted"
		}
		if outcome == "refused" || agent || inline {
			fields = strings.Replace(fields, "open-extension", `open-extension","open-shared-extension`, 1)
			body = targeted
		}
		if agent {
			handle := strings.Repeat("a", 48)
			body = strings.Replace(popup, "{", `{"pane_handle":"`+handle+`",`, 1)
			record := paneHandleRecord{Owner: "other", SessionID: "session-1", Mode: "user_attached", Expires: time.Now().Add(time.Minute)}
			resolver.handles[handle] = record
			run(hostConsoleRequest("owner", "/open-extension", body), 409)
			record.Owner = "owner"
			record.Expires = time.Now().Add(-time.Minute)
			resolver.handles[handle] = record
			run(hostConsoleRequest("owner", "/open-extension", body), 409)
			record.Expires = time.Now().Add(time.Minute)
			resolver.handles[handle] = record
			result = poll(fields + `,"session_id":"session-1"`)
			run(hostConsoleRequest("owner", "/reload", reload), 409)
			run(hostConsoleRequest("owner", "/open-extension", popup), 409)
			h.mu.Lock()
			ordinary := h.listeners[id] != nil || h.agentListeners[id] != nil
			h.mu.Unlock()
			if ordinary {
				t.Fatal("agent popup poll advertised for other commands")
			}
		} else {
			result = poll(fields + `,"studio_id":"session-1"`)
		}
		if inline {
			body = inlineBody(body, "do_work-1")
		} else if outcome == "refused" {
			if !strings.Contains(run(hostConsoleRequest("owner", "/open-extension", inlineBody(targeted, "open")), 409), "extension_update_required") {
				t.Fatal("legacy worker received inline command")
			}
		} else if outcome == "accepted" && !agent {
			if !strings.Contains(run(hostConsoleRequest("owner", "/open-extension", targeted), 409), "extension_update_required") {
				t.Fatal("legacy worker would ignore a shared target")
			}
		}
		if !strings.Contains(run(hostConsoleRequest("owner", "/open-extension", strings.Replace(targeted, "session-1", "other", 1)), 409), "popup_target_changed") {
			t.Fatal("stale target dispatched")
		}
		opened := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, hostConsoleRequest("owner", "/open-extension", body))
			opened <- w
		}()
		var cmd chromeRequest
		if err := json.Unmarshal((<-result).Body.Bytes(), &cmd); err != nil || cmd.Destination != "open-extension" || cmd.ExtensionID != "glkbmfelkldgpbiogkcbagnifkiedgkb" {
			t.Fatal("popup command not delivered", err)
		}
		if (agent || outcome == "refused") && cmd.StudioID != "session-1" {
			t.Fatal("missing target")
		}
		if inline {
			if cmd.StudioID != "session-1" || cmd.PopupCommand == nil || cmd.PopupCommand.Action != "do_work-1" {
				t.Fatal("lost inline command or share")
			}
			if ack(cmd.RequestID, "accepted", "").Code != 400 {
				t.Fatal("accepted missing popup state")
			}
			receipt := func(state string) *http.Request {
				req := hostExtensionRequest("/ack", token)
				req.Body = io.NopCloser(strings.NewReader(fmt.Sprintf(`{"token":%q,"request_id":%q,"outcome":"accepted","popup_state":%s}`, token, cmd.RequestID, state)))
				return req
			}
			state := `{"title":"Settings","message":"Ready","actions":[{"id":"apply","label":"Apply"}]}`
			for _, bad := range []string{
				strings.Replace(state, "Ready", strings.Repeat("x", 1025), 1),
				strings.Replace(state, "apply", "a.b", 1),
				strings.Replace(state, "{", `{"token":"secret",`, 1),
				strings.Replace(state, "[", `[{"id":"apply","label":"Duplicate"},`, 1),
			} {
				run(receipt(bad), 400)
			}
			run(receipt(state), 204)
			if response := <-opened; response.Code != 200 || !strings.Contains(response.Body.String(), `"popup_state":`+state) || !strings.Contains(response.Body.String(), `"status":"opened"`) {
				t.Fatal("incorrect inline state", response.Code, response.Body.String())
			}
			continue
		}
		if ack(cmd.RequestID, outcome, "popup_target_changed").Code != 204 {
			t.Fatal("popup receipt rejected")
		}
		response := <-opened
		if outcome == "accepted" && (response.Code != 200 || !strings.Contains(response.Body.String(), `"status":"opened"`)) || outcome == "refused" && (response.Code != 409 || !strings.Contains(response.Body.String(), "popup_target_changed")) {
			t.Fatal("incorrect popup response", response.Code, response.Body.String())
		}
	}
	// The registered extension owns popup state. Wait for its storage receipt.
	result = poll(metadata + `,"preferences":{"showPointer":true,"background":true}`)
	preference := fmt.Sprintf(`{"host_id":%q,"preference":{"key":"showPointer","value":false}}`, id)
	run(hostConsoleRequest("other", "/preference", preference), 404)
	run(hostConsoleRequest("owner", "/preference", strings.Replace(preference, "showPointer", "agentTabsAllowed", 1)), 400)
	saved := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, hostConsoleRequest("owner", "/preference", preference))
		saved <- w
	}()
	var preferenceRequest chromeRequest
	if err := json.Unmarshal((<-result).Body.Bytes(), &preferenceRequest); err != nil || preferenceRequest.Destination != "preference" || preferenceRequest.Preference == nil || *preferenceRequest.Preference.Value {
		t.Fatal("preference not preferenceRequest", err)
	}
	receipt := hostExtensionRequest("/ack", token)
	receipt.Body = io.NopCloser(strings.NewReader(fmt.Sprintf(`{"token":%q,"request_id":%q,"outcome":"accepted","preferences":{"showPointer":false,"background":true}}`, token, preferenceRequest.RequestID)))
	run(receipt, 204)
	if r := <-saved; r.Code != 200 || !strings.Contains(r.Body.String(), `"showPointer":false`) {
		t.Fatal("missing storage receipt", r.Code)
	}
	// An explicit busy refusal must come back as a refusal, not success.
	result = poll("")
	reloadReply := startReload()
	reloaded := <-result
	var deliveredReload chromeRequest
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

	result = poll("")
	reloadReply = startReload()
	if json.Unmarshal((<-result).Body.Bytes(), &deliveredReload) != nil || ack(deliveredReload.RequestID, "refused", "sharing").Code != 204 {
		t.Fatal("failed to request confirmation")
	}
	confirmation := deliveredReload.RequestID
	if reply := <-reloadReply; reply.Code != 409 || !strings.Contains(reply.Body.String(), `"confirmation_id":"`+confirmation+`"`) {
		t.Fatal("missing share confirmation", reply.Body.String())
	}
	reload = fmt.Sprintf(`{"host_id":%q,"stop_share_id":%q}`, id, confirmation)
	run(hostConsoleRequest("other", "/reload", reload), 404)
	// Accepted reload completes only when the new extension version reconnects.
	result = poll("")
	reloadReply = startReload()
	reloaded = <-result
	if reloaded.Code != 200 || json.Unmarshal(reloaded.Body.Bytes(), &deliveredReload) != nil || deliveredReload.Destination != "reload-extension" {
		t.Fatal("second reload request not delivered", reloaded.Code, reloaded.Body.String())
	}
	if deliveredReload.StopShareID != confirmation {
		t.Fatal("missing confirmed share")
	}
	reload = fmt.Sprintf(`{"host_id":%q}`, id)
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

	// A worker restart alone must never count as restoring a shared tab.
	for _, resumed := range []string{"different", "", "session-1"} {
		fields := strings.Replace(metadata, "selected-tab-control", "reload-studio", 1)
		result = poll(fields + `,"studio_id":"session-1"`)
		reloadReply = startReload()
		var request chromeRequest
		if err := json.Unmarshal((<-result).Body.Bytes(), &request); err != nil || request.StudioID != "session-1" || request.StopShareID != "" {
			t.Fatalf("reload did not bind the active share: %v", err)
		}
		key := strings.Repeat("A", 43) + "="
		accept := hostExtensionRequest("/ack", token)
		accept.Body = io.NopCloser(strings.NewReader(fmt.Sprintf(`{"token":%q,"request_id":%q,"outcome":"accepted","handoff_key":%q}`, token, request.RequestID, key)))
		run(accept, 204)
		fetchKey := func(code int) string {
			req := hostExtensionRequest("/poll", token)
			req.Body = io.NopCloser(strings.NewReader(fmt.Sprintf(`{"token":%q,"handoff_request_id":%q}`, token, request.RequestID)))
			return run(req, code)
		}
		if !strings.Contains(fetchKey(200), key) {
			t.Fatal("no handoff")
		}
		fetchKey(404)
		receipt := hostExtensionRequest("/poll", token)
		receipt.Body = io.NopCloser(strings.NewReader(fmt.Sprintf(`{"token":%q,"reload_request_id":%q,"studio_id":%q%s}`, token, request.RequestID, resumed, fields)))
		run(receipt, 204)
		reply := <-reloadReply
		if resumed == "session-1" {
			if reply.Code != 200 || !strings.Contains(reply.Body.String(), `"share_restored":true`) {
				t.Fatal(reply.Code, reply.Body.String())
			}
		} else if reply.Code != 409 || !strings.Contains(reply.Body.String(), "share_not_restored") {
			t.Fatal("lost share reported restored", reply.Code, reply.Body.String())
		}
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
	t.Run("exact owner offer uses selected-tab grant and cannot be replayed", func(t *testing.T) {
		const id = "7c004fa5-62c3-46b1-ba3d-ea3da57bece2"
		var host string
		if err := db.QueryRowContext(t.Context(), "SELECT id FROM chrome_hosts WHERE owner_key=?", chromeDigest("owner")).Scan(&host); err != nil {
			t.Fatal(err)
		}
		messages := make(chan chromeRequest, 1)
		h.listeners[host] = messages
		h.hosts[host] = chromeHostExtension{StudioID: id}
		defer func() {
			delete(h.listeners, host)
			delete(h.ready, host)
			delete(h.hosts, host)
			connected.Store(false)
		}()
		body := `{"shared_tab":"` + id + `"}`
		offer := `{"target_id":"` + id + `"}`
		if launch("signed", body).Code != 409 || call(hostConsoleRequest("other", "/share-target", offer)).Code != 409 {
			t.Fatal("unoffered share")
		}
		if call(hostConsoleRequest("owner", "/share-target", offer)).Code != 204 {
			t.Fatal("could not offer exact share")
		}
		result := make(chan *httptest.ResponseRecorder, 1)
		go func() { result <- launch("signed", body) }()
		select {
		case cmd := <-messages:
			if cmd.StudioID != id || cmd.Destination != "shared-tab" || dedicated.Load() {
				t.Fatal("wrong share or grant")
			}
		case <-time.After(time.Second):
			t.Fatal("not delivered")
		}
		connected.Store(true)
		h.mu.Lock()
		h.ready[host] = "new"
		h.mu.Unlock()
		select {
		case resp := <-result:
			if resp.Code != 200 || !strings.Contains(resp.Body.String(), id) {
				t.Fatal(resp.Code, resp.Body.String())
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no receipt")
		}
		connected.Store(false)
		if launch("signed", body).Code != 409 {
			t.Fatal("offer replayed")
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
	old := assessChromeExtension(chromeHostExtension{Version: "1.9.17", Protocols: []string{"1"}, Capabilities: []string{"host-poll"}})
	if old.Status != "update_recommended" {
		t.Fatalf("older bridge not identified: %#v", old)
	}
	compatible := assessChromeExtension(chromeHostExtension{
		Version: catalogBridgeVersion(), Protocols: []string{"1"}, Capabilities: []string{"host-poll"},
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
