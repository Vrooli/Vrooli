package websocket

import "encoding/json"

// ExecutionFrame owns the driver's immutable JPEG. A late viewer only needs
// the newest image, and a session without viewers needs no JSON encoding.
type ExecutionFrame struct {
	ExecutionID   string
	SessionID     string
	Data          []byte
	MediaType     string
	Width, Height int
	CapturedAt    string
}

// Only the viewer's identifier goes on the wire. Clients using a session
// grant never see the private execution ID used for routing and coalescing.
type previewMessage struct {
	Type        string `json:"type"`
	ExecutionID string `json:"execution_id,omitempty"`
	SessionID   string `json:"session_id,omitempty"`
	Data        []byte `json:"data"`
	MediaType   string `json:"media_type"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	CapturedAt  string `json:"captured_at"`
	Timestamp   string `json:"timestamp"`
}

type queuedExecutionFrame struct {
	executionID string
	payload     []byte
}

func (f ExecutionFrame) executionPreview() queuedExecutionFrame {
	return f.encode(previewMessage{Type: "execution_frame", ExecutionID: f.ExecutionID})
}

func (f ExecutionFrame) sessionPreview() queuedExecutionFrame {
	return f.encode(previewMessage{Type: "session_frame", SessionID: f.SessionID})
}

func (f ExecutionFrame) encode(message previewMessage) queuedExecutionFrame {
	message.Data, message.MediaType, message.Width, message.Height = f.Data, f.MediaType, f.Width, f.Height
	message.CapturedAt, message.Timestamp = f.CapturedAt, getCurrentTimestamp()
	payload, err := json.Marshal(message)
	if err != nil {
		return queuedExecutionFrame{}
	}
	return queuedExecutionFrame{executionID: f.ExecutionID, payload: payload}
}

func (h *Hub) BroadcastExecutionFrame(frame ExecutionFrame) {
	id := frame.ExecutionID
	if id == "" || len(frame.Data) == 0 || len(frame.Data) > MaxClientBinaryQueueBytes {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.executionBelongsToRecordingLocked(id) && !h.liveSessionOwnsExecutionLocked(frame.SessionID, id) {
		return
	}
	h.latestFrames["execution:"+id] = latestLiveFrame{execution: &frame}
	// Encode at most once per audience. The same immutable bytes go to every
	// eligible viewer, but each slow socket accounts for its own queue.
	var session, execution queuedExecutionFrame
	for client := range h.clients {
		if client.ExecutionFrameStreamID == nil || *client.ExecutionFrameStreamID != id || !h.authorizesExecutionStreamLocked(client, id) {
			continue
		}
		if client.RecordingGrantSessionID != "" {
			if client.RecordingGrantExecutionID != id || client.RecordingGrantSessionID != frame.SessionID || !h.authorizesRecordingSessionLocked(client, frame.SessionID) {
				continue
			}
			if session.payload == nil {
				session = frame.sessionPreview()
			}
			client.outbound.trySend(session)
			continue
		}
		if execution.payload == nil {
			execution = frame.executionPreview()
		}
		client.outbound.trySend(execution)
	}
}
