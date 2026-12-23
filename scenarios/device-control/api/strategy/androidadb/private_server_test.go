package androidadb

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPrivateADBServerUsesLoopbackPortAndDedicatedUserHome(t *testing.T) {
	home := filepath.Join(t.TempDir(), "adb-home")
	runner := commandRunner{privatePort: "5099", adbUserHome: home}
	cmd := runner.command(context.Background(), "adb", "devices", "-l")
	require.Equal(t, []string{"-P", "5099", "devices", "-l"}, cmd.Args[1:])
	require.Contains(t, cmd.Env, "ANDROID_USER_HOME="+home)
	info, err := os.Stat(home)
	require.NoError(t, err)
	require.True(t, info.IsDir())
	require.Zero(t, info.Mode().Perm()&0o077, "private ADB home must not be group/world accessible")
}

func TestNewWithConfigPrivateServerAssignsAStablePort(t *testing.T) {
	adapter := NewWithConfig(Config{PrivateADBServer: true})
	runner, ok := adapter.runner.(commandRunner)
	require.True(t, ok)
	require.NotEmpty(t, runner.privatePort)
	require.NotEqual(t, "5037", runner.privatePort)
	require.Equal(t, runner.privatePort, adapter.ForDevice("serial-1").(*Adapter).runner.(commandRunner).privatePort)

	pinned := NewWithConfig(Config{PrivateADBServer: true, ADBServerPort: "5111"})
	require.Equal(t, "5111", pinned.runner.(commandRunner).privatePort)

	shared := NewWithConfig(Config{PrivateADBServer: true, RequireDefaultServer: true, ADBServerPort: "5111"})
	require.Empty(t, shared.runner.(commandRunner).privatePort, "an explicit operator server override keeps shared mode")
}

func TestReverseTPCUsesPrivateServerPortAndRefusesOpaqueOverride(t *testing.T) {
	address, err := (commandRunner{privatePort: "5099"}).reverseTCPServerAddress()
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1:5099", address)

	address, err = (commandRunner{}).reverseTCPServerAddress()
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1:5037", address)

	_, err = (commandRunner{requireDefaultADBServer: true, privatePort: "5099"}).reverseTCPServerAddress()
	require.ErrorContains(t, err, "requires the default local ADB server")
}
