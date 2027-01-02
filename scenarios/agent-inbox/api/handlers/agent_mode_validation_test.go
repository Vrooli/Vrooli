package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
)

// =============================================================================
// Validation Tests (no DB required)
// =============================================================================

func TestAgentModeHandlersRejectInvalidChatUUID(t *testing.T) {
	tests := []struct {
		name, method, id, path string
		call                   func(*Handlers, http.ResponseWriter, *http.Request)
	}{
		{"start", http.MethodPost, "not-a-uuid", "/agent-mode/start", (*Handlers).StartAgentMode},
		{"send_message", http.MethodPost, "bad", "/agent-mode/message", (*Handlers).SendAgentMessage},
		{"events", http.MethodGet, "xyz", "/agent-mode/events", (*Handlers).GetAgentEvents},
		{"stop", http.MethodPost, "xyz", "/agent-mode/stop", (*Handlers).StopAgentMode},
		{"status", http.MethodGet, "xyz", "/agent-mode/status", (*Handlers).GetAgentStatus},
		{"clear", http.MethodPost, "xyz", "/agent-mode/clear", (*Handlers).ClearAgentMode},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := &Handlers{}
			req := httptest.NewRequest(tc.method, "/api/v1/chats/"+tc.id+tc.path, nil)
			req = mux.SetURLVars(req, map[string]string{"id": tc.id})
			w := httptest.NewRecorder()

			tc.call(h, w, req)

			if w.Code != http.StatusBadRequest {
				t.Fatalf("invalid chat ID returned %d, want %d: %s", w.Code, http.StatusBadRequest, w.Body.String())
			}
		})
	}
}
