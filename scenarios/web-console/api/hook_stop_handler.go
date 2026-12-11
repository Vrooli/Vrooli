package main

import (
	"log"
	"net/http"
	"time"

	"web-console/internal/sessionstore"
	"web-console/session"
)

// hookStopRequest mirrors the Claude Code CLI Stop-hook payload. Both the
// snake_case (`session_id`) and camelCase (`assistantResponse`) variants are
// accepted because Claude has shipped both shapes across versions.
type hookStopRequest struct {
	AssistantResponse    string `json:"assistantResponse"`
	LastAssistantMessage string `json:"last_assistant_message"`
	HookEventName        string `json:"hook_event_name"`
	SessionIDSnake       string `json:"session_id"`
	WebConsoleSessionID  string `json:"web_console_session_id"`
	CWD                  string `json:"cwd"`
}

func (r hookStopRequest) assistantText() string {
	if r.LastAssistantMessage != "" {
		return r.LastAssistantMessage
	}
	return r.AssistantResponse
}

// handleHookStop is the Claude Code Stop-hook receiver. The hook fires every
// time Claude finishes a tool/turn; the assistant text is routed into the
// owning terminal session's conversation log so the UI can render + read it.
func (s *Server) handleHookStop(w http.ResponseWriter, r *http.Request) {
	token := r.Header.Get("X-Hook-Token")
	if token == "" || token != s.hookAuthToken {
		writeRequestCatalogError(w, r, "hooks.stop", "unauthorized", "Invalid or missing hook token")
		return
	}
	var req hookStopRequest
	if !decodeJSON(w, r, "hooks.stop", &req) {
		return
	}
	// Stop ends the turn whether or not it carried text: the agent is idle.
	if detector := s.activityDetector(req.WebConsoleSessionID); detector != nil {
		detector.OnHook(session.HookIdle)
	}
	assistantText := req.assistantText()
	if assistantText == "" {
		writeRequestCatalogError(w, r, "hooks.stop", "tts_input_required", "Hook payload did not include assistant response text")
		return
	}
	result := s.AppendAssistant(r.Context(), assistantText, req.WebConsoleSessionID, "claude_hook")
	// Persist agent identity from the hook payload so the recovery flow can
	// later issue `claude --resume <agent_session_id>` against the right
	// project. The payload's session_id is Claude's own session UUID.
	if result.Appended && req.WebConsoleSessionID != "" && req.SessionIDSnake != "" && s.sessionStore != nil {
		if err := s.sessionStore.UpdateAgentInfo(r.Context(), req.WebConsoleSessionID, sessionstore.AgentInfo{
			AgentType:      sessionstore.AgentClaude,
			AgentSessionID: req.SessionIDSnake,
			CWD:            req.CWD,
			LastActivityAt: time.Now(),
		}); err != nil {
			log.Printf("claude hook: persist agent identity for %s: %v", req.WebConsoleSessionID, err)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "routing": result, "routed": result.Appended})
}
