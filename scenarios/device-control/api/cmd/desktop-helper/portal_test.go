//go:build linux

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
)

type testLogin struct {
	closed   bool
	checkErr error
}

func (l *testLogin) Close() error                       { l.closed = true; return nil }
func (l *testLogin) CheckSession(context.Context) error { return l.checkErr }
func (l *testLogin) open(context.Context, desktophelper.Config) (desktophelper.Login, error) {
	return l, nil
}

func TestPortalOwnerPreparation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new")
	require.NoError(t, os.Chmod(filepath.Dir(dir), 0700))
	login := &testLogin{}
	args := []string{"--session", "86", "--wayland", "gnome"}
	var out bytes.Buffer
	run := func(extra ...string) error {
		out.Reset()
		return preparePortalOwner(context.Background(), append(args, extra...), &out, io.Discard, login.open)
	}
	require.NoError(t, run())
	require.JSONEq(t, `{"session":"86","login_verified":true,"accessibility_bus_verified":false,"created":false}`, out.String())
	require.True(t, login.closed)
	require.NoDirExists(t, dir)
	require.Error(t, run("--create", dir))
	require.NoDirExists(t, dir)
	flags := []string{"--host", "desktop-node", "--device", "desktop-device", "--operator-subject", "test-operator", "--create", dir}
	login.checkErr = errors.New("login changed")
	require.Error(t, run(flags...))
	require.NoDirExists(t, dir)
	login.checkErr = nil
	require.NoError(t, run(flags...))
	require.NotContains(t, out.String(), "test-operator")
	require.Contains(t, out.String(), filepath.Join(dir, "desktop-owner.sock"))
	path := filepath.Join(dir, "owner.json")
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	owner, err := desktophelper.LoadOwnerBootstrap(path)
	require.NoError(t, err)
	require.Equal(t, "desktop-node", owner.Helper.Surface.Target.HostNodeID)
	require.Equal(t, "desktop-node", owner.Helper.Surface.Target.ResourceID)
	require.Equal(t, "test-operator", owner.OperatorSubject)
	require.Equal(t, "desktop-device", owner.DeviceID)
	require.Equal(t, "86", owner.Helper.SessionID)
	require.Empty(t, owner.Helper.PublicKey)
	require.NoFileExists(t, owner.HelperConfigPath)
	flags[5] = "different-operator"
	require.Error(t, run(flags...))
	unchanged, err := desktophelper.LoadOwnerBootstrap(path)
	require.NoError(t, err)
	require.Equal(t, owner, unchanged)
}

func TestPortalOwnerRejectsAmbiguousOrUnprotectedSetup(t *testing.T) {
	login := &testLogin{}
	for _, args := range [][]string{
		{"--session", "active-user", "--wayland", "gnome"},
		{"--session", "1", "--wayland", "kde", "--display", "0"},
		{"--session", "1", "--display", "2"},
		{"--session", "1", "--wayland", "unknown"},
	} {
		require.Error(t, preparePortalOwner(context.Background(), args, io.Discard, io.Discard, login.open))
	}
	require.False(t, login.closed)
	parent := t.TempDir()
	require.NoError(t, os.Chmod(parent, 0755))
	path := filepath.Join(parent, "owner")
	_, err := desktophelper.CreatePortalOwner(path, "host", "device", "actor", desktophelper.Config{SessionID: "2", WaylandBackend: "kde"})
	require.Error(t, err)
	require.NoDirExists(t, path)
}

func TestDesktopPairingBootstrap(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "owner")
	require.NoError(t, os.Chmod(filepath.Dir(dir), 0700))
	args := []string{"--session", "86", "--wayland", "gnome", "--create", dir, "--host", "node", "--confirm-on-desktop"}
	login := &testLogin{}
	require.Error(t, preparePortalOwner(context.Background(), append(args, "--operator-subject", "other"), io.Discard, io.Discard, login.open))
	require.NoError(t, preparePortalOwner(context.Background(), args, io.Discard, io.Discard, login.open))
	path := filepath.Join(dir, "owner.json")
	cfg, err := desktophelper.LoadOwnerBootstrap(path)
	require.NoError(t, err)
	require.True(t, cfg.ConfirmOnDesktop)
	require.Equal(t, "host-desktop", cfg.DeviceID)
	require.Empty(t, cfg.OperatorSubject)
	require.NoError(t, desktophelper.PinPortalOperator(path, cfg, "one"))
	require.Error(t, desktophelper.PinPortalOperator(path, cfg, "two"))
	cfg, err = desktophelper.LoadOwnerBootstrap(path)
	require.NoError(t, err)
	require.False(t, cfg.ConfirmOnDesktop)
	require.Equal(t, "one", cfg.OperatorSubject)
}
