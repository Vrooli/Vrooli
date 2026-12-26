package websocket

import (
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

func TestTabPreviewRequiresCurrentObserverAndDoesNotCache(t *testing.T) {
	h := newTestHub(t)
	id := uuid.NewString()
	_, cookie, err := h.IssueSessionStreamCookieRole(id, "owner", "lease", "observe", time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	defer h.RevokeSessionStreamCookie(id)
	viewer := &Client{Hub: h, outbound: newOutboundQueue(2), BinarySend: make(chan []byte, 2), RecordingFrames: true, RecordingSessionID: &id, RecordingGrantSessionID: id, RecordingGrantExecutionID: "owner", RecordingGrantRole: "observe", recordingGrantHash: sha256.Sum256([]byte(cookie))}
	foreign := &Client{Hub: h, BinarySend: make(chan []byte, 2), RecordingFrames: true, RecordingSessionID: &id}
	h.mu.Lock()
	h.clients[viewer] = true
	h.clients[foreign] = true
	h.mu.Unlock()
	h.PauseTabPreview(id, "stale")
	h.PauseTabPreview(id, cookie)
	if len(viewer.outbound.ready) != 1 || len(foreign.outbound.ready) != 0 {
		t.Fatal("private marker reached the wrong tab")
	}
	notice := (waitForMessage(t, viewer)).(map[string]any)
	if len(notice) != 2 || notice["type"] != "tab_preview_private" || notice["session_id"] != id {
		t.Fatal("unexpected private marker payload")
	}
	h.BroadcastTabPreview(id, "stale", []byte("old"))
	h.BroadcastTabPreview(id, cookie, []byte("current"))
	h.mu.RLock()
	defer h.mu.RUnlock()
	if _, cached := h.latestFrames["recording:"+id]; cached || len(foreign.BinarySend) != 0 || len(viewer.BinarySend) != 1 || string(<-viewer.BinarySend) != "current" {
		t.Fatal("preview leaked, cached or delivered to wrong observer")
	}
}

func TestTabControlRotationFencesWithoutDriverRelease(t *testing.T) {
	h := newTestHub(t)
	id := uuid.NewString()
	h.SetTabInputForwarder(func(string, []byte, func() bool) (*driver.ForwardInputResponse, error) { return nil, nil })
	h.SetInputStateReleaser(func(string, string, string) error { t.Error("personal tab sent to managed driver"); return nil })
	expires := time.Now().Add(time.Minute)
	_, token, err := h.IssueTabControlCookie(id, "owner", "lease", expires)
	if err != nil {
		t.Fatal(err)
	}
	defer h.RevokeSessionStreamCookie(id)
	c := &Client{RecordingGrantSessionID: id, RecordingGrantExecutionID: "owner", RecordingGrantRole: "control", recordingGrantHash: sha256.Sum256([]byte(token))}
	if !h.authorizesRecordingInput(c, id) {
		t.Fatal("missing control")
	}
	if _, _, err = h.IssueSessionStreamCookieRole(id, "owner", "lease", "observe", expires); err != nil || h.authorizesRecordingInput(c, id) {
		t.Fatalf("rotation failed %v", err)
	}
}

// Revoke must end in a session-scoped notice and a normal close. An abrupt
// transport error makes the phone treat revocation as an invitation to retry.
func TestTabPreviewRevocationDeliversNoticeBeforeClosing(t *testing.T) {
	hub := newTestHub(t)
	id := uuid.NewString()
	_, cookie, err := hub.IssueSessionStreamCookieRole(id, uuid.NewString(), "lease", "observe", time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	defer hub.RevokeSessionStreamCookie(id)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := websocket.Upgrader{}
		c, upgradeErr := u.Upgrade(w, r, nil)
		if upgradeErr != nil {
			t.Error(upgradeErr)
			return
		}
		if !hub.ServeRecordingWS(c, id, cookie) {
			_ = c.Close()
			t.Error("valid recording grant refused")
		}
	}))
	defer server.Close()
	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var welcome map[string]any
	if err := client.ReadJSON(&welcome); err != nil || welcome["type"] != "connected" {
		t.Fatalf("welcome: %v", err)
	}
	hub.RevokeSessionStreamCookie(id)
	if hub.ValidateSessionStreamCookie(id, cookie) {
		t.Fatal("revoked cookie could reconnect")
	}
	var revoked map[string]any
	if err := client.ReadJSON(&revoked); err != nil || len(revoked) != 2 || revoked["type"] != "session_access_revoked" || revoked["session_id"] != id {
		t.Fatalf("revocation notice: %v", err)
	}
	if _, _, err := client.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
		t.Fatalf("unclean revoke: %v", err)
	}
}
