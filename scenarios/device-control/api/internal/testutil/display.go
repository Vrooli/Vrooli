package testutil

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// IsolatedDisplay allocates a private local-only Xvfb. The authenticated
// display, cookie and server PID allow a test to pin its own login fixture.
func IsolatedDisplay(t *testing.T) (uint16, string, int) {
	t.Helper()
	path, err := exec.LookPath("Xvfb")
	if err != nil {
		t.Skip("Xvfb fixture unavailable")
	}
	// The display number is allocated atomically by Xvfb. A private
	// Xauthority file with FamilyWild and an empty number lets our two
	// clients connect without disabling the server's admission checks.
	cookie := make([]byte, 16)
	_, err = rand.Read(cookie)
	require.NoError(t, err)
	auth := []byte{0xff, 0xff, 0, 0, 0, 0}
	for _, field := range [][]byte{[]byte("MIT-MAGIC-COOKIE-1"), cookie} {
		auth = binary.BigEndian.AppendUint16(auth, uint16(len(field)))
		auth = append(auth, field...)
	}
	authority := filepath.Join(t.TempDir(), "Xauthority")
	require.NoError(t, os.WriteFile(authority, auth, 0600))
	t.Setenv("XAUTHORITY", authority)
	read, write, err := os.Pipe()
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	command := exec.CommandContext(ctx, path, "-displayfd", "3", "-screen", "0", "640x480x24", "-nolisten", "tcp", "-auth", authority)
	command.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + filepath.Dir(authority)}
	command.ExtraFiles = []*os.File{write}
	require.NoError(t, command.Start())
	write.Close()
	t.Cleanup(func() { cancel(); _ = command.Wait(); read.Close() })
	require.NoError(t, read.SetReadDeadline(time.Now().Add(5*time.Second)))
	line, err := bufio.NewReader(read).ReadString('\n')
	require.NoError(t, err)
	number, err := strconv.ParseUint(strings.TrimSpace(line), 10, 16)
	require.NoError(t, err)
	t.Setenv("DISPLAY", ":"+strconv.FormatUint(number, 10))
	return uint16(number), hex.EncodeToString(cookie), command.Process.Pid
}

// IsolatedGNOMELogin stands in for logind only inside the throwaway login
// created by ops/desktop-companion/check-gnome. Never use an existing display.
func IsolatedGNOMELogin(t *testing.T) {
	t.Helper()
	require.Equal(t, "/home/fixture", os.Getenv("HOME"))
	require.Equal(t, "fixture", os.Getenv("USER"))
	require.Equal(t, ":99", os.Getenv("DISPLAY"))
	marker, err := os.ReadFile("/run/fixture")
	require.NoError(t, err)
	require.Equal(t, "nested-gnome", string(marker))
	t.Setenv("VROOLI_RUNTIME_INSTANCE_ID", "fixture-service")
	t.Setenv("XDG_SESSION_ID", "fixture-login")
	script := fmt.Sprintf(`#!/bin/sh
test "$*" = "host desktop-session --session-id active-user --wayland-user-peer --stdio --json" || exit 1
while read check; do
 test "$check" = "check" || exit 1
 echo '{"sessionId":"fixture-login","peerPid":"%[1]d","uid":%[2]d,"peerUid":%[2]d,"type":"wayland","matched":true,"active":true,"observedAt":"'$(/bin/date -u +%%FT%%T.%%NZ)'"}'
done
`, os.Getpid(), os.Getuid())
	tools := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(tools, "vrooli"), []byte(script), 0700))
	t.Setenv("PATH", tools+":/usr/bin:/bin")
}
