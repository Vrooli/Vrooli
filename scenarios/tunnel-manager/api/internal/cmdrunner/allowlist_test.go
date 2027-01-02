package cmdrunner

import (
	"strings"
	"testing"
)

func TestRejectUnexpectedExecutable(t *testing.T) {
	for _, name := range []string{"sh", "/tmp/vrooli", ""} {
		if _, err := Default(t.Context(), name); err == nil || !strings.Contains(err.Error(), "unsupported tunnel manager command") {
			t.Errorf("expected rejection before executing %q, got %v", name, err)
		}
	}
}

func TestAllowedOperations(t *testing.T) {
	for _, tc := range []struct {
		cmd string
		ok  bool
	}{
		{"vrooli resource status cloudflared --json", true},
		{"vrooli resource restart cloudflared", true},
		{"vrooli scenario restart web-console", true},
		{"vrooli scenario wait web-console", true},
		{"vrooli scenario restart --all", false},
		{"vrooli scenario wait ../foo", false},
		{"vrooli resource restart cloudflared --force", false},
		{"lsof -nP -iTCP:65535 -sTCP:LISTEN -Fpn", true},
		{"lsof -nP -iTCP:65536 -sTCP:LISTEN -Fpn", false},
		{"ps -p 25 -o lstart= -o comm=", true},
		{"ps -p -1 -o lstart= -o comm=", false},
	} {
		argv := strings.Fields(tc.cmd)
		cmd := command(argv[0], argv[1:])
		if (cmd != nil) != tc.ok || cmd != nil && strings.Join(cmd, " ") != tc.cmd {
			t.Error(tc.cmd)
		}
	}
}
