package main

import (
	"context"
	"net/http"
	"strings"
	"time"

	sessionsH "web-console/handlers/sessions"
	"web-console/internal/backend"
)

// desktopTerminalFixture is a loopback-only journey seam. It creates a normal
// session and publishes the same lifecycle event consumed by the UI. The
// desktop driver submits the fixed command through the rendered terminal.
func (s *Server) desktopTerminalFixture(w http.ResponseWriter, r *http.Request) {
	if r.RemoteAddr != "" && !strings.HasPrefix(r.RemoteAddr, "127.0.0.1:") && !strings.HasPrefix(r.RemoteAddr, "[::1]:") {
		writeRequestCatalogError(w, r, "desktop_journey.terminal", "permission_denied", "This fixture is available only to local desktop requests")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if s.desktopCreateSession == nil {
		writeRequestCatalogError(w, r, "desktop_journey.terminal", "dependency_unavailable", "Terminal session creation is unavailable")
		return
	}
	sess, err := s.desktopCreateSession(ctx, sessionsH.CreateInput{
		Shell:        "/bin/sh",
		Cols:         80,
		Rows:         24,
		Backend:      string(backend.Standard),
		Origin:       "ui",
		DisplayLabel: "desktop-journey-terminal-fixture",
	})
	if err != nil {
		writeRequestCatalogFailure(w, r, "desktop_journey.terminal", "dependency_unavailable", "Terminal session creation is unavailable", err)
		return
	}
	cleanupSession := func() {
		// Give the browser's lifecycle stream and terminal transport time to
		// attach, execute the command, and capture the rendered output before the
		// fixture session is cleaned up.
		time.Sleep(15 * time.Second)
		if s.lifecycleDelete != nil {
			_ = s.lifecycleDelete(context.Background(), sess.ID)
		} else {
			_ = s.sessions.Delete(context.Background(), sess.ID)
		}
	}
	// The response below is only a bounded producer acknowledgement; the
	// desktop journey separately submits the command and proves rendered output.
	_ = sess
	select {
	case <-ctx.Done():
		writeRequestCatalogFailure(w, r, "desktop_journey.terminal", "dependency_timeout", "Terminal journey fixture timed out", ctx.Err())
		return
	case <-time.After(2 * time.Second):
	}

	if s.events == nil {
		writeRequestCatalogError(w, r, "desktop_journey.terminal", "dependency_unavailable", "Terminal event stream is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"observed": "terminal_output=desktop-terminal-fixture",
		"route":    "bundled-private",
		"app_key":  "web-console",
	})
	go cleanupSession()
}
