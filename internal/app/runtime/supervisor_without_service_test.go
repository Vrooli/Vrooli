package runtimeapp

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/runtimesupervisor"
)

// Where a person has no services of their own, Autoheal's one repair for the
// supervisor still has to bring it back, and nothing may claim an installed
// service that isn't there.
func TestASystemWithoutUserServicesStillGetsItsSupervisorBack(t *testing.T) {
	previous := supervisorEffects
	t.Cleanup(func() { supervisorEffects = previous })
	started := ""
	supervisorEffects.hasUserService = func() bool { return false }
	supervisorEffects.ensureRunning = func(_ context.Context, cfg runtimesupervisor.Config) error {
		started = cfg.HomeDir
		return nil
	}

	home := t.TempDir()
	var out bytes.Buffer
	if err := (&Service{}).InstallSupervisor(context.Background(), home, &out, SupervisorServiceOptions{User: true}); err != nil {
		t.Fatal(err)
	}
	if started != home {
		t.Fatalf("supervisor started for %q, want %q", started, home)
	}
	if !strings.Contains(out.String(), "Autoheal starts it again") {
		t.Fatalf("output = %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "systemd")); !os.IsNotExist(err) {
		t.Fatalf("a service file was written: %v", err)
	}
}
