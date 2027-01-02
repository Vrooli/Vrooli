package sessions

import (
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"web-console/internal/sessionstore"
)

func needsSessionTitle(s Session) bool {
	switch strings.TrimSpace(s.DisplayLabel) {
	case "", "This machine", "Remote target", "terminal", s.Shell, filepath.Base(s.Shell):
		return true
	}
	return false
}

// Titles are terminal-controlled. Reject escape sequences, bidi overrides
// and oversized output before passing them to clients (including CLIs).
func sessionTitle(raw string, agents ...sessionstore.Agent) string {
	title := strings.TrimSpace(raw)
	if len(title) <= 1024 && utf8.ValidString(title) && strings.IndexFunc(title, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r)
	}) < 0 {
		title = strings.TrimLeftFunc(title, func(r rune) bool {
			return unicode.IsSpace(r) || r >= 0x2800 && r <= 0x28ff || strings.ContainsRune("✳✻✽✶✢✦✧⏺", r)
		})
		switch title {
		case "", "bash", "zsh", "sh", "fish", "terminal":
		default:
			return title
		}
	}
	for _, agent := range agents {
		switch agent {
		case sessionstore.AgentClaude:
			return "Claude"
		case sessionstore.AgentCodex:
			return "Codex"
		case sessionstore.AgentOpenCode:
			return "OpenCode"
		case sessionstore.AgentGrok:
			return "Grok"
		}
	}
	return ""
}
