package websocket

import "crypto/sha256"

// Each preview loop serves one grant. A phone reconnecting must not keep
// capturing frames for an earlier, disconnected viewer on the same lease.
func (h *Hub) HasTabPreviewSubscriber(sessionID, cookie string) bool {
	return h.tabSubscribers(sessionID, cookie, nil)
}

// PauseTabPreview tells only the same verified viewer to clear its canvas.
// It carries no page state, image, field description or input.
func (h *Hub) PauseTabPreview(sessionID, cookie string) {
	h.tabSubscribers(sessionID, cookie, func(client *Client) {
		client.outbound.trySend(map[string]any{"type": "tab_preview_private", "session_id": sessionID})
	})
}

func (h *Hub) tabSubscribers(sessionID, cookie string, notify func(*Client)) bool {
	found := false
	hash := sha256.Sum256([]byte(cookie))
	h.mu.RLock()
	defer h.mu.RUnlock()
	for client := range h.clients {
		if client.recordingGrantHash == hash && client.RecordingFrames && client.RecordingSessionID != nil && *client.RecordingSessionID == sessionID && h.authorizesRecordingSessionLocked(client, sessionID) {
			if notify == nil {
				return true
			}
			found = true
			notify(client)
		}
	}
	return found
}

func (h *Hub) ExpireTabPreview(sessionID, cookie string) {
	h.expireSessionStreamCookie(sessionID, sha256.Sum256([]byte(cookie)))
}
