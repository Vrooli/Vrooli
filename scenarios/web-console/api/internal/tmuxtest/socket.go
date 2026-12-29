// Package tmuxtest gives each test its own short Unix socket path.
package tmuxtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Socket avoids t.TempDir's long test names and repeated numeric suffixes.
// Capture the path so cleanup cannot target a different server after an env change.
func Socket(t testing.TB) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "wc-")
	if err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(dir, "tmux.sock")
	t.Cleanup(func() {
		_ = exec.Command("tmux", "-S", socket, "kill-server").Run()
		_ = os.RemoveAll(dir)
	})
	return socket
}
