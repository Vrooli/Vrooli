package desktophelper

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/testutil"
)

// No real login, bus or host command is used. The private display is the
// only X server whose process ID can satisfy this fixture's session facts.
func TestLocalEnrollmentPrivateX11Confirmation(t *testing.T) {
	if _, err := os.Stat("/usr/bin/zenity"); err != nil {
		t.Skip("requires Zenity")
	}
	input, err := exec.LookPath("xdotool")
	if err != nil {
		t.Skip("requires xdotool")
	}
	if os.Getuid() == 0 {
		t.Skip("requires a graphical user")
	}
	display, _, pid := testutil.IsolatedDisplay(t)
	dir := testutil.SocketDir(t)
	probe := fmt.Sprintf(`#!/bin/sh
test "$*" = "host desktop-session --session-id 42 --peer-pid %[1]d --json" || exit 1
echo '{"sessionId":"42","peerPid":"%[1]d","uid":%[2]d,"peerUid":%[2]d,"type":"x11","matched":true,"active":true,"observedAt":"'$(/bin/date -u +%%FT%%T.%%NZ)'"}'
`, pid, os.Getuid())
	require.NoError(t, os.WriteFile(filepath.Join(dir, "vrooli"), []byte(probe), 0700))
	t.Setenv("PATH", dir)
	// The dialog is opt-in: consent defaults to disabled, so a test that asserts
	// the on-screen confirmation must request it explicitly.
	env := environment.MapReader{
		"XDG_SESSION_ID": "42", "XDG_SESSION_TYPE": "x11", "XDG_RUNTIME_DIR": dir,
		"DISPLAY": fmt.Sprintf(":%d", display), "XAUTHORITY": os.Getenv("XAUTHORITY"),
		"HOME": dir, "LANG": "C.UTF-8", "VROOLI_RUNTIME_INSTANCE_ID": "fixture",
		DesktopConsentEnv: "required",
	}
	t.Setenv(DesktopConsentEnv, "required")
	activated := false
	s := NewLocalEnrollment(env, "fixture-host", func(path string) error { activated = true; return nil })
	require.Equal(t, EnrollmentStatus{State: "eligible", Desktop: "x11"}, s.Setup(t.Context(), false))
	question := func(keys []string, ask func(context.Context)) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
		defer cancel()
		// Send keys to the focused test display independently. A single
		// xdotool command keeps the window ID for key-up even after a
		// successful dismissal has destroyed the target.
		done := make(chan error, 1)
		go func() {
			run := func(args ...string) error {
				cmd := exec.CommandContext(ctx, input, args...)
				cmd.Env = []string{"DISPLAY=" + env["DISPLAY"], "XAUTHORITY=" + env["XAUTHORITY"], "HOME=" + dir}
				output, err := cmd.CombinedOutput()
				if err != nil {
					return fmt.Errorf("synthetic input: %w (%s)", err, output)
				}
				return nil
			}
			if err := run("search", "--sync", "--onlyvisible", "--name", "^Device Control$", "windowfocus", "--sync"); err != nil {
				done <- err
				return
			}
			done <- run(append([]string{"key", "--delay", "75"}, keys...)...)
		}()
		ask(ctx)
		require.NoError(t, <-done)
	}
	for _, step := range []struct {
		keys []string
		want EnrollmentStatus
	}{
		{[]string{"Escape"}, unavailable("declined")},
		{[]string{"Tab", "Return"}, EnrollmentStatus{State: "starting", Desktop: "x11"}},
	} {
		var got EnrollmentStatus
		question(step.keys, func(ctx context.Context) { got = s.Setup(ctx, true) })
		require.Equal(t, step.want, got)
		require.Equal(t, step.want.State == "starting", activated)
	}
	for key, value := range env {
		t.Setenv(key, value)
	}
	for _, key := range []string{OwnerEnv, HelperEnv, "WAYLAND_DISPLAY", "VROOLI_DESKTOP_MODE", cliutil.EnvInstanceVariant} {
		t.Setenv(key, "")
	}
	path := filepath.Join(RuntimeOwnerDirectory(env), "owner.json")
	owner, err := LoadOwnerBootstrap(path)
	require.NoError(t, err)
	portal := owner
	portal.OperatorSubject = "not-a-studio-login"
	require.Nil(t, AgentConfirmation(path, portal))
	confirm := AgentConfirmation(path, owner)
	require.NotNil(t, confirm)
	run := uuid.New()
	require.ErrorIs(t, confirm(t.Context(), uuid.Nil), ErrLoginChanged)
	// The default response grants nothing. Explicitly choosing Share on
	// the independent native dialog authorizes just the matching login.
	question([]string{"Return"}, func(ctx context.Context) { require.ErrorIs(t, confirm(ctx, run), errNotConfirmed) })
	question([]string{"Tab", "Return"}, func(ctx context.Context) { require.NoError(t, confirm(ctx, run)) })
	t.Setenv("XDG_SESSION_ID", "43")
	require.ErrorIs(t, confirm(t.Context(), run), ErrLoginChanged)
}
