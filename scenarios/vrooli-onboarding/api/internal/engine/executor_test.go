package engine

import (
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"

	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

func TestControlPlaneExecutorUsesDeclaredCommands(t *testing.T) {
	var got []string
	previous := doors.Command
	doors.Command = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		got = append([]string{name}, args...)
		return exec.CommandContext(ctx, "true")
	}
	t.Cleanup(func() { doors.Command = previous })
	// The door runs the installed vrooli itself, so a test puts a stand-in there.
	door, previousOpen := &fakecomputer.Door{Modes: map[string]operatorstate.Mode{}}, doors.OpenControlPlane
	doors.OpenControlPlane = func(string, string) doors.ControlPlane { return door }
	t.Cleanup(func() { doors.OpenControlPlane = previousOpen })
	if err := (ControlPlane{}).InstallTool(context.Background(), "git", false); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, " ") != "vrooli host install git --json --sudo-mode error" {
		t.Fatalf("command = %q", got)
	}
	for _, action := range []func(context.Context) error{
		func(ctx context.Context) error { return (ControlPlane{}).ApplySafeguard(ctx, "safe", false) },
		func(ctx context.Context) error { return (ControlPlane{}).SetEngine(ctx, "postgres", true) },
		func(ctx context.Context) error { return (ControlPlane{}).RestartApp(ctx, "demo") },
	} {
		if err := action(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if calls := door.Calls(); !slices.Equal(calls, []string{"resource:postgres"}) {
		t.Errorf("asked of the control plane = %v", calls)
	}
	doors.Command = func(ctx context.Context, _ string, _ ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "false")
	}
	if err := (ControlPlane{}).InstallTool(context.Background(), "git", false); err == nil {
		t.Fatal("control-plane failure should be returned")
	}
}

func TestPrivilegedApplyUsesProvisionedGrantAndAuditsInvocation(t *testing.T) {
	var got []string
	previousCommand := doors.Command
	previousExecutable := doors.LookPath
	previousStatePath := installation.SettingsPath
	root := t.TempDir()
	doors.LookPath = func(string) (string, error) { return "/usr/local/bin/vrooli", nil }
	doors.Command = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		got = append([]string{name}, args...)
		return exec.CommandContext(ctx, "true")
	}
	installation.SettingsPath = func() (string, error) { return filepath.Join(root, "operator-state.json"), nil }
	t.Cleanup(func() {
		doors.Command = previousCommand
		doors.LookPath = previousExecutable
		installation.SettingsPath = previousStatePath
	})
	if err := (ControlPlane{}).InstallTool(context.Background(), "qemu", true); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, " ") != "sudo -n /usr/local/bin/vrooli host install qemu --json --sudo-mode error" {
		t.Fatalf("granted command = %q", got)
	}
	audit, err := os.ReadFile(filepath.Join(root, "audit", "onboarding-privileged.jsonl"))
	if err != nil || !strings.Contains(string(audit), `"outcome":"applied"`) || !strings.Contains(string(audit), `"qemu"`) {
		t.Fatalf("audit = %s, err=%v", audit, err)
	}
}

func TestPrivilegedApplyReturnsTypedNeedsElevationWhenGrantIsMissing(t *testing.T) {
	previousCommand := doors.Command
	previousExecutable := doors.LookPath
	doors.LookPath = func(string) (string, error) { return "/usr/local/bin/vrooli", nil }
	doors.Command = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", "-c", "echo 'sudo: a password is required' >&2; exit 1")
	}
	t.Cleanup(func() { doors.Command = previousCommand; doors.LookPath = previousExecutable })
	err := (ControlPlane{}).ApplySafeguard(context.Background(), "clock", true)
	var typed *needsElevationError
	if !errors.As(err, &typed) || !strings.Contains(typed.Error(), "vrooli setup --sudo-mode=ask") {
		t.Fatalf("error = %v, want typed needs-elevation result", err)
	}
}
