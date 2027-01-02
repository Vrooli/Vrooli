package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A user verifier starts its own manager. Reusing the login directory can
// replace systemd/private while another check is reading a live unit.
func TestValidateSystemdKeepsEachUserManagerSeparate(t *testing.T) {
	bin, login := t.TempDir(), t.TempDir()
	if err := os.Chmod(login, 0700); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(bin, "observed")
	probe := `#!/bin/sh
set -eu
test "$1" = --user
test -d "$XDG_RUNTIME_DIR"
test "$(stat -c %a "$XDG_RUNTIME_DIR")" = 700
printf '%s\n' "$XDG_RUNTIME_DIR" >> "$RECORD"
`
	if err := os.WriteFile(filepath.Join(bin, "systemd-analyze"), []byte(probe), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("RECORD", record)
	t.Setenv("XDG_RUNTIME_DIR", login)
	unit, err := RenderSystemd(agentSliceDefinition())
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if verdict := ValidateSystemd(unit, ScopeUser); verdict.State != VerdictAccepted {
			t.Fatal(verdict)
		}
	}
	raw, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	dirs := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(dirs) != 2 || dirs[0] == dirs[1] || dirs[0] == login || dirs[1] == login {
		t.Fatalf("verification managers used %v, login directory %s", dirs, login)
	}
	for _, dir := range dirs {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("temporary manager directory %s was not removed: %v", dir, err)
		}
	}
	if got := os.Getenv("XDG_RUNTIME_DIR"); got != login {
		t.Fatalf("parent runtime directory changed to %s", got)
	}
}
