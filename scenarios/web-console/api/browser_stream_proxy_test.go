package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
	"web-console/internal/sessionstore"
)

type fixedBrowserPaneReceiptResolver struct {
	receipt string
	list    paneSessionListResponse
	called  atomic.Int32
}

func (r *fixedBrowserPaneReceiptResolver) Issue(_ context.Context, webSessionID, runID, sessionID, role string) (string, error) {
	r.called.Add(1)
	if webSessionID != "web-9" || runID != "run-31" || sessionID != "session-42" || role != "observe" {
		return "", context.Canceled
	}
	return r.receipt, nil
}
func (r *fixedBrowserPaneReceiptResolver) List(context.Context, string) (paneSessionListResponse, error) {
	return r.list, nil
}
func (r *fixedBrowserPaneReceiptResolver) IssueHandle(_ context.Context, handle, role string, _ bool) (paneReceiptGrant, error) {
	r.called.Add(1)
	if len(handle) != 48 || role != "observe" {
		return paneReceiptGrant{}, context.Canceled
	}
	return paneReceiptGrant{SessionID: "session-42", Receipt: r.receipt}, nil
}
func (*fixedBrowserPaneReceiptResolver) ReturnHandle(context.Context, string) error { return nil }

type browserPaneTestSessionStore struct {
	sessionstore.Store
	meta sessionstore.Metadata
}

func (s browserPaneTestSessionStore) Get(_ context.Context, id string) (sessionstore.Metadata, error) {
	if id != s.meta.ID {
		return sessionstore.Metadata{}, context.Canceled
	}
	return s.meta, nil
}

func TestBrowserStreamProxyExchangesReceiptForOwnerCookieAndRelaysFrames(t *testing.T) {
	var cookieCalls atomic.Int32
	ownerMessages := make(chan string, 2)
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/browser/sessions/session-42/stream-cookie":
			cookieCalls.Add(1)
			if r.Header.Get("Origin") != "" {
				http.Error(w, "unexpected browser origin", http.StatusForbidden)
				return
			}
			if r.Method != http.MethodPost {
				t.Errorf("cookie method=%s", r.Method)
			}
			var request map[string]string
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode cookie request: %v", err)
			}
			if request["receipt"] != "opaque-view" || request["role"] != "observe" {
				t.Errorf("cookie request=%v", request)
			}
			http.SetCookie(w, &http.Cookie{Name: "bas_ws_session-42", Value: "server-only-cookie", Path: "/ws/sessions/session-42", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			_, _ = w.Write([]byte(`{"session_id":"session-42","role":"observe"}`))
		case "/ws/sessions/session-42":
			if !strings.Contains(r.Header.Get("Cookie"), "bas_ws_session-42=server-only-cookie") {
				t.Errorf("upstream cookie=%q", r.Header.Get("Cookie"))
			}
			conn, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(w, r, nil)
			if err != nil {
				t.Errorf("upstream upgrade: %v", err)
				return
			}
			defer conn.Close()
			for index := 0; index < 2; index++ {
				_, payload, err := conn.ReadMessage()
				if err != nil {
					return
				}
				ownerMessages <- string(payload)
				if index == 0 {
					_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"recording_subscribed","session_id":"session-42"}`))
				} else {
					_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"recording_input_applied","session_id":"session-42","input_id":"in-1"}`))
					_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"session_access_revoked","session_id":"session-42"}`))
				}
			}
		default:
			t.Errorf("unexpected owner path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer owner.Close()

	receipts := &fixedBrowserPaneReceiptResolver{receipt: "opaque-view"}
	proxy := newBrowserStreamProxy(func(context.Context) (string, error) { return owner.URL, nil }, receipts)
	router := mux.NewRouter()
	router.Handle("/api/v1/browser/stream", proxy).Methods(http.MethodGet)
	web := httptest.NewServer(router)
	defer web.Close()
	handle := strings.Repeat("a", 48)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(web.URL, "http")+"/api/v1/browser/stream", http.Header{"Origin": []string{web.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(browserStreamAttach{Type: "attach", Role: "observe", PaneHandle: strings.Repeat("a", 48)}); err != nil {
		t.Fatal(err)
	}
	subscribe := `{"type":"subscribe_recording","session_id":"` + handle + `"}`
	if err := conn.WriteMessage(websocket.TextMessage, []byte(subscribe)); err != nil {
		t.Fatal(err)
	}
	_, got, err := conn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"session_id":"`+handle+`","type":"recording_subscribed"}` {
		t.Fatalf("relayed=%s", got)
	}
	input := `{"type":"recording_input","session_id":"` + handle + `","input":{"type":"keyboard","key":"a"}}`
	if err := conn.WriteMessage(websocket.TextMessage, []byte(input)); err != nil {
		t.Fatal(err)
	}
	if got := <-ownerMessages; !strings.Contains(got, `"session_id":"session-42"`) {
		t.Fatalf("first owner message=%s", got)
	}
	if got := <-ownerMessages; !strings.Contains(got, `"session_id":"session-42"`) {
		t.Fatalf("second owner message=%s", got)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, got, err = conn.ReadMessage()
	if err != nil || !strings.Contains(string(got), `"type":"recording_input_applied"`) {
		t.Fatalf("input acknowledgement relay=%s err=%v", got, err)
	}
	_, got, err = conn.ReadMessage()
	if err != nil || string(got) != `{"session_id":"`+handle+`","type":"session_access_revoked"}` {
		t.Fatalf("revocation relay=%s err=%v", got, err)
	}
	if cookieCalls.Load() != 1 {
		t.Fatalf("owner cookie calls=%d, want 1", cookieCalls.Load())
	}
	if receipts.called.Load() != 1 {
		t.Fatalf("pane receipt calls=%d, want 1", receipts.called.Load())
	}
}

func TestBrowserHubProxyMessageAllowlistIsSessionBound(t *testing.T) {
	for _, tc := range []struct {
		payload string
		want    bool
	}{
		{`{"type":"tab_preview_private","session_id":"s-1"}`, true},
		{`{"type":"tab_preview_private","session_id":"s-2"}`, false},
		{`{"type":"tab_preview_private","session_id":"s-1","value":"secret"}`, false},
	} {
		if got := allowedBrowserHubOutput(websocket.TextMessage, []byte(tc.payload), "s-1"); got != tc.want {
			t.Errorf("private preview event allow=%v, want %v", got, tc.want)
		}
	}
	for _, test := range []struct {
		name    string
		payload string
		allow   bool
	}{
		{name: "same session subscription", payload: `{"type":"subscribe_recording","session_id":"s-1"}`, allow: true},
		{name: "same session input", payload: `{"type":"recording_input","session_id":"s-1","input":{"type":"keyboard","key":"a"}}`, allow: true},
		{name: "other session subscription", payload: `{"type":"subscribe_recording","session_id":"s-2"}`},
		{name: "driver status escape", payload: `{"type":"subscribe_driver_status"}`},
		{name: "execution subscription escape", payload: `{"type":"subscribe_execution_frames","execution_id":"elsewhere"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := allowedBrowserHubInput([]byte(test.payload), "s-1"); got != test.allow {
				t.Fatalf("allow=%t, want %t", got, test.allow)
			}
		})
	}
	if allowedBrowserHubOutput(websocket.TextMessage, []byte(`{"type":"session_frame","session_id":"s-2","data":"abc","media_type":"image/png","width":1,"height":1}`), "s-1") {
		t.Fatal("cross-session frame was allowed")
	}
	const source = "abcdef1234567890abcdef1234567890"
	packet := browserFramePacket(t, `{"version":1,"session_id":"s-1","page_origin":"https://example.test","page_id":"private-page","page_title":"Private title","page_url":"https://example.test/private?token=secret","captured_at":"2026-11-19T00:00:00Z","viewport_width":1280,"viewport_height":720,"input_source":"`+source+`"}`, []byte{0xff, 0xd8, 0xff, 0xd9})
	sanitized, err := sanitizeBrowserBinaryFrame(packet, "s-1", "pane")
	if err != nil {
		t.Fatal(err)
	}
	headerSize := binary.BigEndian.Uint32(sanitized[:4])
	var safeHeader map[string]any
	if err := json.Unmarshal(sanitized[4:4+headerSize], &safeHeader); err != nil {
		t.Fatal(err)
	}
	if safeHeader["session_id"] != "pane" || string(sanitized[4+headerSize:]) != "\xff\xd8\xff\xd9" {
		t.Fatal("pane alias or JPEG changed")
	}
	if safeHeader["page_origin"] != "https://example.test" {
		t.Fatal("missing preview origin")
	}
	for _, bad := range []string{"https://example.test/private", "https://example.test?token=x", "https://user@example.test", "file://test"} {
		packet := browserFramePacket(t, `{"version":1,"session_id":"s-1","page_origin":"`+bad+`"}`, []byte{0xff, 0xd8})
		if _, err := sanitizeBrowserBinaryFrame(packet, "s-1", "pane"); err == nil {
			t.Fatal("unsafe origin reached preview")
		}
	}
	if _, exists := safeHeader["page_url"]; exists {
		t.Fatal("page URL reached the browser frame envelope")
	}
	if _, exists := safeHeader["page_title"]; exists {
		t.Fatal("page title reached the browser frame envelope")
	}
	if safeHeader["viewport_width"] != float64(1280) || safeHeader["viewport_height"] != float64(720) {
		t.Fatalf("Device Control CSS viewport was not preserved: %#v", safeHeader)
	}
	if safeHeader["input_source"] != source || safeHeader["page_id"] != nil {
		t.Fatalf("Device Control input source and private page identity were not projected correctly: %#v", safeHeader)
	}
	for _, raw := range []string{`""`, `"ABCDEF1234567890abcdef1234567890"`, `"a-page-id"`, `42`} {
		packet := browserFramePacket(t, `{"version":1,"session_id":"s-1","input_source":`+raw+`}`, []byte{0xff, 0xd8})
		if _, err := sanitizeBrowserBinaryFrame(packet, "s-1", "pane"); err == nil {
			t.Fatalf("invalid input source allowed: %s", raw)
		}
	}
	for _, event := range []struct {
		payload string
		allow   bool
	}{
		{`{"type":"recording_input_rejected","session_id":"s-1","code":"TAB_INPUT_UNAVAILABLE","input_id":"wc-input-3"}`, true},
		{`{"type":"recording_input_rejected","session_id":"s-1","code":"INPUT_SOURCE_CHANGED","input_id":"wc-input-3"}`, true},
		{`{"type":"recording_input_rejected","session_id":"s-1","code":"EXTENSION_UNAVAILABLE","input_id":"wc-input-3"}`, true},
		{`{"type":"recording_input_rejected","session_id":"s-2","code":"TAB_INPUT_UNAVAILABLE"}`, false},
		{`{"type":"recording_input_rejected","session_id":"s-2","code":"INPUT_SOURCE_CHANGED"}`, false},
		{`{"type":"recording_input_rejected","session_id":"s-1","code":"TAB_INPUT_UNAVAILABLE","detail":"private"}`, false},
		{`{"type":"recording_input_rejected","session_id":"s-1","code":"INPUT_SOURCE_CHANGED","detail":"private"}`, false},
		{`{"type":"recording_input_rejected","session_id":"s-1","code":"PRIVATE_PROVIDER_ERROR"}`, false},
	} {
		if got := allowedBrowserHubOutput(websocket.TextMessage, []byte(event.payload), "s-1"); got != event.allow {
			t.Fatalf("unexpected rejection receipt admission: %v for %s", got, event.payload)
		}
	}
	for _, header := range []string{
		`{"version":1,"session_id":"s-1","viewport_width":1280}`,
		`{"version":1,"session_id":"s-1","viewport_width":0,"viewport_height":720}`,
		`{"version":1,"session_id":"s-1","viewport_width":16385,"viewport_height":720}`,
		`{"version":1,"session_id":"s-1","viewport_width":1280,"viewport_height":720.5}`,
	} {
		if _, err := sanitizeBrowserBinaryFrame(browserFramePacket(t, header, []byte{0xff, 0xd8}), "s-1", "pane"); err == nil {
			t.Fatalf("invalid viewport allowed: %s", header)
		}
	}
	if allowedBrowserHubOutput(websocket.BinaryMessage, packet, "s-2") {
		t.Fatal("cross-session binary frame was allowed")
	}
	if !allowedBrowserHubOutput(websocket.TextMessage, []byte(`{"type":"session_access_revoked","session_id":"s-1"}`), "s-1") {
		t.Fatal("owner revocation for the selected session was filtered")
	}
	for _, payload := range []string{
		`{"type":"session_access_revoked","session_id":"s-2"}`,
		`{"type":"session_access_revoked"}`,
		`{"type":"session_access_revoked","session_id":"s-1","secret":"must-not-cross"}`,
	} {
		if allowedBrowserHubOutput(websocket.TextMessage, []byte(payload), "s-1") {
			t.Fatalf("unbound owner revocation was allowed: %s", payload)
		}
	}
}

func browserFramePacket(t *testing.T, header string, image []byte) []byte {
	t.Helper()
	packet := make([]byte, 4+len(header)+len(image))
	binary.BigEndian.PutUint32(packet[:4], uint32(len(header)))
	copy(packet[4:], header)
	copy(packet[4+len(header):], image)
	return packet
}

func TestBrowserStreamProxyRejectsInvalidAttachBeforeOwnerCall(t *testing.T) {
	var calls atomic.Int32
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}))
	defer owner.Close()
	proxy := newBrowserStreamProxy(func(context.Context) (string, error) { return owner.URL, nil })
	router := mux.NewRouter()
	router.Handle("/api/v1/browser/stream", proxy).Methods(http.MethodGet)
	web := httptest.NewServer(router)
	defer web.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(web.URL, "http")+"/api/v1/browser/stream", http.Header{"Origin": []string{web.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(browserStreamAttach{Type: "attach", Role: "invalid", PaneHandle: strings.Repeat("a", 48)}); err != nil {
		t.Fatal(err)
	}
	_, payload, err := conn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(payload), "attach_invalid") {
		t.Fatalf("error frame=%s", payload)
	}
	if calls.Load() != 0 {
		t.Fatalf("owner contacted %d times for invalid attach", calls.Load())
	}
}

func TestBrowserStreamProxyKeepsBrowserReceiptDenialFailClosed(t *testing.T) {
	var streamDials atomic.Int32
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws/sessions/session-42" {
			streamDials.Add(1)
			return
		}
		http.Error(w, "receipt invalid", http.StatusForbidden)
	}))
	defer owner.Close()
	proxy := newBrowserStreamProxy(func(context.Context) (string, error) { return owner.URL, nil }, &fixedBrowserPaneReceiptResolver{receipt: "opaque-but-invalid"})
	router := mux.NewRouter()
	router.Handle("/api/v1/browser/stream", proxy).Methods(http.MethodGet)
	web := httptest.NewServer(router)
	defer web.Close()
	t.Run("unissued control has no handback", func(t *testing.T) {
		conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(web.URL, "http")+"/api/v1/browser/stream", http.Header{"Origin": []string{web.URL}})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if err := conn.WriteJSON(browserStreamAttach{Type: "attach", Role: "control", PaneHandle: strings.Repeat("a", 48)}); err != nil {
			t.Fatal(err)
		}
		var frame struct{ Reason string }
		if err := conn.ReadJSON(&frame); err != nil || frame.Reason != "control_not_issued" {
			t.Fatalf("unexpected denial %v %v", frame, err)
		}
	})
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(web.URL, "http")+"/api/v1/browser/stream", http.Header{"Origin": []string{web.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(browserStreamAttach{Type: "attach", Role: "observe", PaneHandle: strings.Repeat("a", 48)}); err != nil {
		t.Fatal(err)
	}
	_, payload, err := conn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(payload), "owner_denied") {
		t.Fatalf("error frame=%s", payload)
	}
	if _, _, err := conn.ReadMessage(); !websocket.IsCloseError(err, websocket.ClosePolicyViolation) {
		t.Fatalf("expected explicit policy close after denial, got %v", err)
	}
	if streamDials.Load() != 0 {
		t.Fatalf("Hub stream opened %d times after Device Control denied the receipt", streamDials.Load())
	}
}

func BenchmarkBrowserPaneFrame(b *testing.B) {
	header := []byte(`{"version":1,"session_id":"session","viewport_width":1280,"viewport_height":720,"title":"private","page_url":"https://example.com/this-is-private"}`)
	packet := make([]byte, 4+len(header)+(256<<10))
	binary.BigEndian.PutUint32(packet, uint32(len(header)))
	copy(packet[4:], header)
	copy(packet[4+len(header):], []byte{0xff, 0xd8})
	alias := strings.Repeat("a", 48)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		binary.BigEndian.PutUint32(packet, uint32(len(header)))
		copy(packet[4:], header)
		if _, err := sanitizeBrowserBinaryFrame(packet, "session", alias); err != nil {
			b.Fatal(err)
		}
	}
}
