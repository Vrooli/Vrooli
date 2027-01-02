package main

import (
	"context"
	"strings"
	"time"

	opencodeversion "github.com/vrooli/vrooli/packages/opencode-version"
	"web-console/backends/opencode"
)

// A terminal can switch to a fresh chat without relaunching OpenCode.
// Require both the exact submission and the visible final verdict. Neither
// proximity nor a shared working directory establishes ownership.
func goalThreadEvidence(events []opencode.Emission, digest, screen string) bool {
	if len(events) < 2 || events[0].Role != "user" || goalPromptDigest(events[0].Text) != digest {
		return false
	}
	for _, e := range events[1:] {
		if e.Role != "assistant" {
			return false
		}
	}
	text := strings.TrimSpace(events[len(events)-1].Text)
	line := strings.TrimSpace(text[strings.LastIndex(text, "\n")+1:])
	flatten := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	return strings.HasPrefix(line, "GOAL-STATUS: continue - ") && len(line) > 35 && strings.Contains(flatten(screen), flatten(line))
}

func (s *Server) recoverGoalThread(ctx context.Context, id string, o goalObservation, digest string, sent time.Time) string {
	if s.sessions == nil || o.ThreadID == "" || digest == "" || !o.Idle {
		return ""
	}
	w := s.opencodeWatcher.captureForNativeSession(o.ThreadID)
	if w == nil || w.major != 2 {
		return ""
	}
	w.mu.Lock()
	client, owner := w.client, w.claimed[o.ThreadID]
	w.mu.Unlock()
	if client == nil || owner != id {
		return ""
	}
	sess, ok := s.sessions.Get(id)
	if !ok {
		return ""
	}
	m, err := s.sessionStore.Get(ctx, id)
	if err != nil || m.AgentSessionID != o.ThreadID {
		return ""
	}
	list, err := client.ListSessions(ctx, m.CWD)
	if err != nil {
		return ""
	}
	var match string
	for _, candidate := range list {
		if candidate.ID == o.ThreadID || candidate.ParentID != "" || candidate.Directory != m.CWD || time.UnixMilli(candidate.Time.Created).Sub(sent).Abs() > 30*time.Second {
			continue
		}
		messages, err := client.SessionMessages(ctx, candidate.ID)
		if err != nil {
			return ""
		}
		events, _ := opencode.Normalize(messages, opencode.Cursor{})
		_, screen := sess.ScreenWithText(false)
		if !goalThreadEvidence(events, digest, screen) {
			continue
		}
		if match != "" {
			return ""
		}
		match = candidate.ID
	}
	if match == "" || sess.InputRevision() != o.InputRevision || !goalForeground(ctx, m) {
		return ""
	}
	metas, err := s.sessionStore.List(ctx)
	if err != nil {
		return ""
	}
	for _, meta := range metas {
		if meta.AgentSessionID == match {
			return ""
		}
	}
	root := resolveSessionStateRoot()
	b, ok, err := opencodeversion.ReadPaneBinding(root, id)
	if err != nil || !ok || b.NativeSessionID != o.ThreadID || b.ProviderMajor != 2 {
		return ""
	}
	b.NativeSessionID, b.BoundAt, b.Source, b.Evidence = match, time.Now().UTC(), opencodeversion.PaneBindingSourceBackfill, "Exact goal submission, creation time and visible continuation verdict"
	if opencodeversion.WritePaneBinding(root, id, b) != nil {
		return ""
	}
	return match
}
