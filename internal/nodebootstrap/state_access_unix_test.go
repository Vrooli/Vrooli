//go:build !windows

package nodebootstrap

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/platform-go/nodestate"
)

func TestAgentStatePreflightChecksGrantsWithoutTouchingUnrelatedFiles(t *testing.T) {
	e := &Engine{goos: "darwin", stateDir: t.TempDir()}
	e.rt.Uid = os.Getuid()
	private := filepath.Join(t.TempDir(), "private")
	if err := os.WriteFile(private, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(private, filepath.Join(e.stateDir, "unrelated")); err != nil {
		t.Fatal(err)
	}
	if err := e.ensureStateDirAccess(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, link := range []func(string, string) error{os.Symlink, os.Link} {
		path := nodestate.CredentialGrantsPath(e.stateDir)
		if err := link(private, path); err != nil {
			t.Fatal(err)
		}
		if err := e.ensureStateDirAccess(t.Context()); err == nil {
			t.Fatal("followed a linked credential grant")
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}
