package websocket

import (
	"crypto/sha256"
	"github.com/google/uuid"
	"testing"
	"time"
)

func TestTabPreviewRequiresCurrentObserverAndDoesNotCache(t *testing.T) {
	h := newTestHub(t)
	id := uuid.NewString()
	_, cookie, err := h.IssueSessionStreamCookieRole(id, "owner", "lease", "observe", time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	defer h.RevokeSessionStreamCookie(id)
	viewer := &Client{Hub: h, Send: make(chan any, 2), BinarySend: make(chan []byte, 2), RecordingFrames: true, RecordingSessionID: &id, RecordingGrantSessionID: id, RecordingGrantExecutionID: "owner", RecordingGrantRole: "observe", recordingGrantHash: sha256.Sum256([]byte(cookie))}
	foreign := &Client{Hub: h, BinarySend: make(chan []byte, 2), RecordingFrames: true, RecordingSessionID: &id}
	h.mu.Lock()
	h.clients[viewer] = true
	h.clients[foreign] = true
	h.mu.Unlock()
	h.BroadcastTabPreview(id, "stale", []byte("old"))
	h.BroadcastTabPreview(id, cookie, []byte("current"))
	h.mu.RLock()
	defer h.mu.RUnlock()
	if _, cached := h.latestFrames["recording:"+id]; cached || len(foreign.BinarySend) != 0 || len(viewer.BinarySend) != 1 || string(<-viewer.BinarySend) != "current" {
		t.Fatal("preview leaked, cached or delivered to wrong observer")
	}
}
