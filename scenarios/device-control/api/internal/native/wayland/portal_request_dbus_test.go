//go:build linux

package wayland

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/testutil"
)

type testPortal struct{ path dbus.ObjectPath }

func (p testPortal) Start(map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	return p.path, nil
}

type testPortalRequest struct{ closed chan struct{} }

func (r testPortalRequest) Close() *dbus.Error {
	close(r.closed)
	return nil
}

// Always start our own temporary D-Bus daemon. Even an accidentally
// inherited portal address must never bind a test to the user's desktop.
func privatePortal(t *testing.T) (*dbus.Conn, *Backend, string) {
	t.Helper()
	path, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("private bus requires dbus-daemon")
	}
	root := testutil.SocketDir(t)
	address := "unix:path=" + filepath.Join(root, "bus")
	daemon := exec.CommandContext(t.Context(), path, "--session", "--nofork", "--nopidfile", "--nosyslog", "--address="+address)
	daemon.Env = []string{"HOME=" + root, "XDG_RUNTIME_DIR=" + root}
	require.NoError(t, daemon.Start())
	t.Cleanup(func() { _ = daemon.Process.Kill(); _ = daemon.Wait() })
	var server *dbus.Conn
	require.Eventually(t, func() bool {
		server, err = dbus.Connect(address)
		return err == nil
	}, 2*time.Second, 10*time.Millisecond)
	t.Cleanup(func() { server.Close() })
	result, err := server.RequestName(portalName, dbus.NameFlagDoNotQueue)
	require.NoError(t, err)
	require.Equal(t, dbus.RequestNameReplyPrimaryOwner, result)
	client, err := dbus.Connect(address)
	require.NoError(t, err)
	b := &Backend{conn: client}
	t.Cleanup(func() { _ = b.Close() })
	return server, b, address
}

func TestCancelledPortalRequestClosesDialog(t *testing.T) {
	server, b, _ := privatePortal(t)
	requestPath := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/test")
	closed := make(chan struct{})
	require.NoError(t, server.Export(testPortal{path: requestPath}, portalPath, "org.freedesktop.portal.Test"))
	require.NoError(t, server.Export(testPortalRequest{closed: closed}, requestPath, requestIface))
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err := b.portalRequest(ctx, "org.freedesktop.portal.Test", "Start", map[string]dbus.Variant{})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("portal request was not closed after cancellation")
	}
	require.True(t, errors.Is(ctx.Err(), context.DeadlineExceeded))
}

func TestOnlyTheIssuingPortalCanEndItsOwnGrant(t *testing.T) {
	server, b, address := privatePortal(t)
	other, err := dbus.Connect(address)
	require.NoError(t, err)
	defer other.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	const path = dbus.ObjectPath("/org/freedesktop/portal/desktop/session/fixture")
	require.NoError(t, b.watchSession(ctx, path))
	require.NoError(t, b.CheckSession(ctx))
	// Broader subscriptions on the same private connection can deliver
	// signals from other clients to this watcher. Ignore all such messages.
	require.NoError(t, b.conn.AddMatchSignal(dbus.WithMatchInterface(sessionIface)))
	require.NoError(t, other.Emit(path, sessionIface+".Closed", map[string]dbus.Variant{}))
	require.NoError(t, server.Emit(path+"_wrong", sessionIface+".Closed", map[string]dbus.Variant{}))
	require.Eventually(t, func() bool { return len(b.grant.Load().signals) >= 2 }, time.Second, 10*time.Millisecond)
	require.NoError(t, b.CheckSession(ctx))
	require.NoError(t, server.Emit(path, sessionIface+".Closed", map[string]dbus.Variant{}))
	require.Eventually(t, func() bool { return errors.Is(b.CheckSession(ctx), ErrUnavailable) }, time.Second, 10*time.Millisecond)
	require.ErrorIs(t, b.call(ctx, "NotifyKeyboardKeysym"), ErrUnavailable)
	require.NoError(t, b.EndSharing(ctx))
	require.Nil(t, b.grant.Load())
}

func TestPortalRestartInvalidatesIdleGrant(t *testing.T) {
	server, b, address := privatePortal(t)
	require.NoError(t, b.watchSession(t.Context(), "/session"))
	require.NoError(t, b.CheckSession(t.Context()))
	require.NoError(t, server.Close())
	replacement, err := dbus.Connect(address)
	require.NoError(t, err)
	defer replacement.Close()
	status, err := replacement.RequestName(portalName, dbus.NameFlagDoNotQueue)
	require.NoError(t, err)
	require.Equal(t, dbus.RequestNameReplyPrimaryOwner, status)
	require.ErrorIs(t, b.CheckSession(t.Context()), ErrUnavailable)
}

// Reported protocol capabilities are public properties. This fixture
// implements no portal methods at all, so opening a dialog cannot succeed.
type portalProperties struct{ sources, devices uint32 }

func (p portalProperties) Get(iface, property string) (dbus.Variant, *dbus.Error) {
	switch iface + "." + property {
	case "org.freedesktop.portal.ScreenCast.AvailableSourceTypes":
		return dbus.MakeVariant(p.sources), nil
	case "org.freedesktop.portal.RemoteDesktop.AvailableDeviceTypes":
		return dbus.MakeVariant(p.devices), nil
	}
	return dbus.Variant{}, dbus.MakeFailedError(ErrUnavailable)
}
func TestPortalPassiveCheckDistinguishesMissingInterfaces(t *testing.T) {
	server, b, _ := privatePortal(t)
	require.ErrorIs(t, b.CheckSharing(t.Context()), ErrUnavailable)
	for _, p := range []portalProperties{{sources: 2, devices: 3}, {sources: 1, devices: 0}, {sources: 7, devices: 3}} {
		require.NoError(t, server.Export(p, portalPath, "org.freedesktop.DBus.Properties"))
		if p.sources == 7 {
			require.NoError(t, b.CheckSharing(t.Context()))
		} else {
			require.ErrorIs(t, b.CheckSharing(t.Context()), ErrUnavailable)
		}
	}
}

func TestSetupBindsJustOneCompositorAndRejectsOwnerChanges(t *testing.T) {
	server, b, address := privatePortal(t)
	ctx := t.Context()
	_, _, err := compositorIdentity(ctx, b.conn)
	require.ErrorIs(t, err, ErrCompositor)
	acquire := func(c *dbus.Conn, backend string) {
		reply, err := c.RequestName(compositorName(backend), dbus.NameFlagDoNotQueue)
		require.NoError(t, err)
		require.Equal(t, dbus.RequestNameReplyPrimaryOwner, reply)
	}
	acquire(server, "gnome")
	backend, owner, err := compositorIdentity(ctx, b.conn)
	require.NoError(t, err)
	require.Equal(t, "gnome", backend)
	require.NotEmpty(t, owner)
	b.compositor, b.compositorOwner = backend, owner
	require.True(t, b.sameCompositor(ctx))
	acquire(server, "kde")
	_, _, err = compositorIdentity(ctx, b.conn)
	require.ErrorIs(t, err, ErrCompositor)
	_, err = server.ReleaseName(compositorName("gnome"))
	require.NoError(t, err)
	backend, _, err = compositorIdentity(ctx, b.conn)
	require.NoError(t, err)
	require.Equal(t, "kde", backend)
	require.False(t, b.sameCompositor(ctx))
	_, err = server.ReleaseName(compositorName("kde"))
	require.NoError(t, err)
	replacement, err := dbus.Connect(address)
	require.NoError(t, err)
	defer replacement.Close()
	acquire(replacement, "gnome")
	require.False(t, b.sameCompositor(ctx))
}
