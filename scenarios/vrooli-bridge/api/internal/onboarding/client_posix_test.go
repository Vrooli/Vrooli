//go:build !windows

package onboarding

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Exercise the exact POSIX commands Bridge sends, with no access to installed
// Vrooli binaries. A space in the home directory also tests the shell quoting.
type handoffShell struct {
	home, bin, shell string
}

func newHandoffShell(t *testing.T, setup string) handoffShell {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("POSIX shell required for the SSH transport")
	}
	home := filepath.Join(t.TempDir(), "joining user")
	bin := filepath.Join(home, ".vrooli", "bin")
	require.NoError(t, os.MkdirAll(bin, 0700))
	for _, name := range []string{"mktemp", "rm", "base64", "chmod"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Skipf("%s required for the POSIX transport", name)
		}
		require.NoError(t, os.Symlink(path, filepath.Join(bin, name)))
	}
	const prepare = `#!/bin/sh
set -eu
echo prepared >> "$HOME/calls"
[ "$*" = "scenario setup vrooli-onboarding" ] && [ "$VROOLI_SETUP_COMPONENTS" = api ] || exit 42
`
	require.NoError(t, os.WriteFile(filepath.Join(bin, "vrooli"), []byte(prepare+setup), 0700))
	return handoffShell{home: home, bin: bin, shell: sh}
}

func (s handoffShell) Run(ctx context.Context, _ Target, command string) (Result, error) {
	cmd := exec.CommandContext(ctx, s.shell, "-c", command)
	cmd.Dir = s.home
	cmd.Env = []string{"HOME=" + s.home, "TMPDIR=" + s.home, "PATH=" + s.bin}
	stdout, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return Result{ExitCode: exit.ExitCode(), Stdout: string(stdout), Stderr: string(exit.Stderr)}, nil
	}
	return Result{Stdout: string(stdout)}, err
}

func TestFirstHandoffPreparesMissingCLIOnce(t *testing.T) {
	const install = `printf '%s\n' '#!/bin/sh' 'echo "$1 $2" >> "$HOME/calls"' > "$HOME/.vrooli/bin/vrooli-onboarding"
chmod 700 "$HOME/.vrooli/bin/vrooli-onboarding"`
	shell := newHandoffShell(t, install)
	result, err := ApplyAndReadiness(t.Context(), shell, Target{}, Selection{Apply: true})
	require.NoError(t, err)
	require.Zero(t, result.ExitCode, result.Stderr)
	calls, err := os.ReadFile(filepath.Join(shell.home, "calls"))
	require.NoError(t, err)
	require.Equal(t, "prepared\n--auto-start handoff\n--auto-start readiness\n", string(calls))
}

func TestReadinessDoesNotPrepareAMissingCLI(t *testing.T) {
	shell := newHandoffShell(t, "exit 1")
	result, err := Readiness(t.Context(), shell, Target{})
	require.NoError(t, err)
	require.Equal(t, 127, result.ExitCode)
	require.NoFileExists(t, filepath.Join(shell.home, "calls"))
}

func TestRefusedHandoffSetupIsNotRetriedByReadiness(t *testing.T) {
	shell := newHandoffShell(t, "echo refused >&2; exit 1")
	result, err := ApplyAndReadiness(t.Context(), shell, Target{}, Selection{Apply: true})
	require.NoError(t, err)
	require.NotZero(t, result.ExitCode)
	require.Contains(t, result.Stderr, "refused")
	calls, err := os.ReadFile(filepath.Join(shell.home, "calls"))
	require.NoError(t, err)
	require.Equal(t, "prepared\n", string(calls))
}

func TestHandoffRequiresStagedSelectionBeforeSetup(t *testing.T) {
	for _, tool := range []string{"mktemp", "base64"} {
		t.Run(tool, func(t *testing.T) {
			shell := newHandoffShell(t, "exit 1")
			path := filepath.Join(shell.bin, tool)
			require.NoError(t, os.Remove(path))
			require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\nexit 1\n"), 0700))
			result, err := ApplyAndReadiness(t.Context(), shell, Target{}, Selection{Apply: true})
			require.NoError(t, err)
			require.NotZero(t, result.ExitCode)
			require.NoFileExists(t, filepath.Join(shell.home, "calls"))
			files, err := filepath.Glob(filepath.Join(shell.home, "tmp.*"))
			require.NoError(t, err)
			require.Empty(t, files)
		})
	}
}
