package main

import (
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
)

func TestChromeRetainedTab(t *testing.T) {
	t.Setenv("API_PORT", "18080")
	var pairs atomic.Int32
	var changedRun, controlling, delay atomic.Bool
	entered, release := make(chan struct{}), make(chan struct{})
	am := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var binding map[string]string
		if json.NewDecoder(r.Body).Decode(&binding) != nil || binding["owner_subject"] != "owner" || binding["thread_id"] != "thread" || binding["expected_run_id"] != "run-1" || binding["web_console_session_id"] != "wc" || binding["purpose"] == "agent-tab" {
			t.Error("return crossed its original owner, thread, run, or selected-tab purpose")
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/api/v1/browser/pane/sessions":
			list := paneSessionInternalResponse{RunID: "run-1", ThreadID: "thread"}
			if changedRun.Load() {
				list.RunID = "run-2"
			}
			if controlling.Load() {
				list.Sessions = []paneSessionInternal{{Controller: true}}
			}
			json.NewEncoder(w).Encode(list)
		case "/api/v1/browser/pane/pair":
			pairs.Add(1)
			if delay.Load() {
				close(entered)
				select {
				case <-release:
				case <-r.Context().Done():
					return
				case <-time.After(5 * time.Second):
					t.Error("pair not released")
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"session_id": "new-target", "pairing_code": "private-code", "bridge_origin": "http://127.0.0.1:10001", "expires_at": time.Now().Add(time.Minute)})
		default:
			t.Error("unexpected authority call")
			w.WriteHeader(404)
		}
	}))
	defer am.Close()
	h := newChromeHosts(nil)
	router := mux.NewRouter()
	h.mount(router, chromeHostTestResolver(am))
	call := func(r *http.Request) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	access := func(owner, action, id string) *httptest.ResponseRecorder {
		return call(hostConsoleRequest(owner, "/access", fmt.Sprintf(`{"web_console_session_id":"wc","action":%q,"request_id":%q}`, action, id)))
	}
	extension := func(token, action string) *http.Request {
		req := hostExtensionRequest("/return", token)
		data := fmt.Sprintf(`{"request_id":"wc","token":%q,"action":%q}`, token, action)
		req.Body = io.NopCloser(strings.NewReader(data))
		req.ContentLength = int64(len(data))
		return req
	}
	collect := func(token, action string) *httptest.ResponseRecorder { return call(extension(token, action)) }
	visible := func(status string) string {
		t.Helper()
		w := access("owner", "check", "")
		var state map[string]string
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &state) != nil || len(state) != 3 || state["retained_tab"] != status || state["request_id"] == "" || state["expires_at"] == "" {
			t.Fatalf("expected limited %s prompt, got %d", status, w.Code)
		}
		return state["request_id"]
	}
	begin := func() string {
		h.mu.Lock()
		address := h.keepTabLocked("wc", chromeDigest("owner"), "host", "old-target")
		h.mu.Unlock()
		if address == nil || address.API != "http://127.0.0.1:18080" || len(address.Token) != 64 {
			t.Fatal("invalid account return route")
		}
		return address.Token
	}
	confirm := func(target string, selected bool) {
		h.confirmTab(chromeRun{Session: "wc", ID: "run-1"}, chromeDigest("owner"), []paneSessionInternal{{SessionID: target, Mode: "user_attached", UserSelected: selected}})
	}
	token := begin()
	h.hub = NewConversationHub()
	updates, _, _ := h.hub.Subscribe(0)
	defer h.hub.Unsubscribe(updates)
	if collect(token, "connected").Code != 204 || collect(token, "connected").Code != 204 || len(updates.events) != 1 {
		t.Fatal("the first connection should wake discovery exactly once")
	}
	update := <-updates.events
	if update.Kind != HubKindBrowserAccessChanged || update.SessionID != "wc" || update.Payload != struct{}{} {
		t.Fatal("a browser wakeup must contain no tab data")
	}
	invalid := extension(token, "available")
	invalid.Header.Set("Origin", "https://example.invalid")
	if call(invalid).Code != 403 || collect(strings.Repeat("a", 64), "available").Code != 403 {
		t.Fatal("unverified extension was accepted")
	}
	confirm("old-target", false)
	confirm("different", true)
	if collect(token, "available").Code != 204 || access("owner", "check", "").Code != 204 {
		t.Fatal("unconfirmed or dedicated tab was eligible")
	}
	confirm("old-target", true)
	if collect(token, "available").Code != 204 || collect(token, "claim").Code != 204 || access("other", "check", "").Code != 204 {
		t.Fatal("registration conveyed access")
	}
	id := visible("available")
	if access("other", "resume", id).Code != 409 || access("owner", "resume", "stale").Code != 409 {
		t.Fatal("wrong owner or notice was accepted")
	}
	changedRun.Store(true)
	if access("owner", "check", "").Code != 204 || access("owner", "resume", id).Code != 409 {
		t.Fatal("agent replacement inherited the original tab")
	}
	changedRun.Store(false)
	controlling.Store(true)
	if access("owner", "resume", id).Code != 409 {
		t.Fatal("interrupted human control")
	}
	controlling.Store(false)
	wake := make(chan chromeRequest, 1)
	h.listeners["host"] = wake
	if access("owner", "resume", id).Code != 204 || access("owner", "resume", id).Code != 409 {
		t.Fatal("fresh owner approval was not single-use")
	}
	select {
	case invitation := <-wake:
		if invitation.RequestID != "wc" || invitation.Destination != "resume" || invitation.panePairResponse != (panePairResponse{}) {
			t.Fatal("a registered host wakeup carried a grant or crossed conversations")
		}
	default:
		t.Fatal("no notification to the original registered host")
	}
	var decision struct {
		Requested bool      `json:"requested"`
		Expires   time.Time `json:"expires_at"`
	}
	ready := collect(token, "available")
	if ready.Code != 200 || json.Unmarshal(ready.Body.Bytes(), &decision) != nil || !decision.Requested ||
		!decision.Expires.After(time.Now()) || time.Until(decision.Expires) > 45*time.Second {
		t.Fatal("Chrome cannot verify the deadline of the current decision")
	}
	if visible("waiting") == id || collect(token, "blocked").Code != 204 || collect(token, "claim").Code != 204 || pairs.Load() != 0 {
		t.Fatal("blocked page yielded a grant")
	}
	id = visible("private")
	if access("owner", "resume", id).Code != 204 {
		t.Fatal("owner could not try again")
	}
	h.mu.Lock()
	row := h.returns["wc"]
	row.requestedUntil = time.Now().Add(-time.Second)
	h.returns["wc"] = row
	h.mu.Unlock()
	if collect(token, "claim").Code != 204 || access("owner", "resume", id).Code != 409 || pairs.Load() != 0 {
		t.Fatal("old approval revived")
	}
	if access("owner", "resume", visible("available")).Code != 204 {
		t.Fatal("fresh decision failed")
	}
	changedRun.Store(true)
	if collect(token, "claim").Code != 409 || pairs.Load() != 0 {
		t.Fatal("agent changed between approval and collection")
	}
	changedRun.Store(false)
	if access("owner", "forget", visible("waiting")).Code != 204 || collect(token, "claim").Code != 403 {
		t.Fatal("forgotten route is still accepted")
	}

	token = begin()
	confirm("old-target", true)
	collect(token, "available")
	if access("owner", "resume", visible("available")).Code != 204 {
		t.Fatal("second approval failed")
	}
	w := collect(token, "claim")
	var grant panePairResponse
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &grant) != nil || grant.PairingCode != "private-code" || grant.Return == nil || grant.Return.Token == token || strings.Contains(w.Body.String(), "new-target") || pairs.Load() != 1 || collect(token, "claim").Code != 403 {
		t.Fatal("fresh, one-use private pairing failed")
	}
	token = grant.Return.Token
	if collect(token, "available").Code != 204 || access("owner", "check", "").Code != 204 {
		t.Fatal("unconfirmed successor produced an offer")
	}
	confirm("new-target", true)
	collect(token, "available")
	if access("owner", "resume", visible("available")).Code != 204 {
		t.Fatal("returning twice failed")
	}
	delay.Store(true)
	result := make(chan int, 1)
	go func() { result <- collect(token, "claim").Code }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("no fresh pairing attempt")
	}
	if collect(token, "claim").Code != 204 || access("owner", "forget", visible("waiting")).Code != 204 {
		t.Fatal("concurrent collection was repeated or could not be canceled")
	}
	close(release)
	if <-result != 409 || pairs.Load() != 2 || collect(token, "claim").Code != 403 || access("owner", "check", "").Code != 204 {
		t.Fatal("forgotten pairing escaped during collection")
	}
}
