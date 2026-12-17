package websocket

import "crypto/sha256"

// Each preview loop serves one grant. A phone reconnecting must not keep
// capturing frames for an earlier, disconnected viewer on the same lease.
func (h *Hub) HasTabPreviewSubscriber(sessionID, cookie string) bool {
	hash := sha256.Sum256([]byte(cookie))
	h.mu.RLock()
	defer h.mu.RUnlock()
	for client := range h.clients {
		if client.recordingGrantHash == hash && client.RecordingFrames && client.RecordingSessionID != nil && *client.RecordingSessionID == sessionID && h.authorizesRecordingSessionLocked(client, sessionID) {
			return true
		}
	}
	return false
}

func (h *Hub) ExpireTabPreview(sessionID, cookie string) {
	h.expireSessionStreamCookie(sessionID, sha256.Sum256([]byte(cookie)))
}
