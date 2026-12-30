package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCompiledStartupGuardAndStandaloneModes(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	binary := filepath.Join(t.TempDir(), "desktop-helper")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.CommandContext(ctx, "go", "build", "-mod=readonly", "-o", binary, ".")
	output, err := build.CombinedOutput()
	require.NoError(t, err, "build desktop-helper: %s", output)

	type invocation struct {
		stdout string
		stderr string
		code   int
	}
	invoke := func(t *testing.T, args ...string) invocation {
		t.Helper()
		runDir := t.TempDir()
		command := exec.CommandContext(ctx, binary, args...)
		command.Dir = runDir
		command.Env = sterileEnv(runDir)
		var stdout, stderr bytes.Buffer
		command.Stdout = &stdout
		command.Stderr = &stderr
		code := 0
		if err := command.Run(); err != nil {
			var exit *exec.ExitError
			require.True(t, errors.As(err, &exit), "run desktop-helper %v: %v", args, err)
			code = exit.ExitCode()
		}
		entries, err := os.ReadDir(runDir)
		require.NoError(t, err)
		require.Empty(t, entries, "desktop-helper had side effects for %v", args)
		return invocation{stdout: stdout.String(), stderr: stderr.String(), code: code}
	}
	guarded := func(t *testing.T, got invocation) {
		t.Helper()
		require.Equal(t, 1, got.code)
		require.Empty(t, got.stdout)
		require.Contains(t, got.stderr, "This binary must be run through the Vrooli lifecycle system.")
		require.Contains(t, got.stderr, "vrooli scenario start device-control")
	}

	t.Run("guarded server", func(t *testing.T) {
		guarded(t, invoke(t))
	})

	t.Run("malformed mode uses server guard", func(t *testing.T) {
		for _, mode := range []string{"unknown-mode", "prepare-portal-owner-extra"} {
			guarded(t, invoke(t, mode))
		}
	})

	t.Run("prepare-portal-owner standalone", func(t *testing.T) {
		help := invoke(t, "prepare-portal-owner", "--help")
		require.Equal(t, 0, help.code)
		require.Empty(t, help.stdout)
		require.Contains(t, help.stderr, "Usage of prepare-portal-owner")
		require.NotContains(t, help.stderr, "Vrooli lifecycle")

		invalid := invoke(t, "prepare-portal-owner", "--session", "active-user", "--wayland", "gnome")
		require.Equal(t, 1, invalid.code)
		require.Contains(t, invalid.stderr, "select an exact Linux desktop login")
		require.NotContains(t, invalid.stderr, "Vrooli lifecycle")

		malformed := invoke(t, "prepare-portal-owner", "--not-a-flag")
		require.Equal(t, 1, malformed.code)
		require.Contains(t, malformed.stderr, "flag provided but not defined")
		require.NotContains(t, malformed.stderr, "Vrooli lifecycle")
	})

	t.Run("verify-pan-enrollment standalone", func(t *testing.T) {
		help := invoke(t, "verify-pan-enrollment", "--help")
		if runtime.GOOS != "linux" {
			require.Equal(t, 1, help.code)
			require.Contains(t, help.stderr, "requires Linux")
			require.NotContains(t, help.stderr, "Vrooli lifecycle")
			return
		}
		require.Equal(t, 0, help.code)
		require.Empty(t, help.stdout)
		require.Contains(t, help.stderr, "Usage of verify-pan-enrollment")
		require.NotContains(t, help.stderr, "Vrooli lifecycle")

		malformed := invoke(t, "verify-pan-enrollment", "--release-id")
		require.Equal(t, 1, malformed.code)
		require.Contains(t, malformed.stderr, "flag needs an argument")
		require.NotContains(t, malformed.stderr, "Vrooli lifecycle")
	})
}

func sterileEnv(dir string) []string {
	env := []string{
		"HOME=" + dir,
		"USERPROFILE=" + dir,
		"TMPDIR=" + dir,
		"TEMP=" + dir,
		"TMP=" + dir,
		"XDG_RUNTIME_DIR=" + dir,
		"LANG=C",
		"LC_ALL=C",
	}
	if runtime.GOOS == "windows" {
		for _, key := range []string{"SystemRoot", "SYSTEMROOT", "windir", "WINDIR"} {
			if value, ok := os.LookupEnv(key); ok {
				env = append(env, key+"="+value)
			}
		}
	}
	return env
}
