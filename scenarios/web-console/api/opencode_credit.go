package main

import (
	"context"
	"time"
	"web-console/internal/sessionstore"
)

// Only the pane currently attached to the failing thread owns this evidence.
func (s *Server) openCodeCreditLimit(ctx context.Context, sessionID string) (string, bool) {
	if sessionID == "" || s.sessionStore == nil {
		return "", false
	}
	m, err := s.sessionStore.Get(ctx, sessionID)
	if err != nil || m.AgentType != sessionstore.AgentOpenCode || m.Status != sessionstore.StatusLive || m.Retired() || m.AgentSessionID == "" {
		return "", false
	}
	w := s.opencodeWatcher.captureForNativeSession(m.AgentSessionID)
	if w == nil {
		return "", false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	u := w.contextUsage[m.AgentSessionID]
	if w.claimed[m.AgentSessionID] != sessionID || u.CreditProvider == "" || time.Since(u.ObservedAt) > 5*time.Minute {
		return "", false
	}
	return u.CreditProvider, true
}

const goalCreditReason = "The provider declined the request for insufficient available credits. The session owner can check credit options or retry after pending requests settle."

// Credit failures can be silent in the terminal projection. Use the same
// interruption category and dwell as other provider failures. Never forward
// a raw response body, billing identifier or model prompt to the hub.
func (n *sessionNotifier) creditTransition(id, failure string, seen bool) {
	if n == nil || id == "" {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.creditFailure == nil {
		n.creditFailure = make(map[string]string)
	}
	if n.creditFailure[id] == failure {
		return
	}
	n.cancelLocked(id)
	if failure == "" {
		delete(n.creditFailure, id)
		return
	}
	n.creditFailure[id] = failure
	if !seen {
		return
	}
	notice := sessionNotice{SessionID: id, Category: categoryAgentInterrupted, Urgency: "high", Title: "Agent paused for provider credits", Body: goalCreditReason, DedupeKey: id + ":provider_credit:" + failure}
	n.pending[id] = n.schedule(noticeDwell(notice.Category), func() {
		n.mu.Lock()
		if n.creditFailure[id] != failure {
			n.mu.Unlock()
			return
		}
		delete(n.pending, id)
		n.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		n.deliver(ctx, notice)
	})
}
