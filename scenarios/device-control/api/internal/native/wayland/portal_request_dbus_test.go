package wayland

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/stretchr/testify/require"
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

// Run with dbus-run-session and VROOLI_TEST_PRIVATE_PORTAL_BUS set to that
// session's address. Never claim the real desktop portal name on the user bus.
func TestCancelledPortalRequestClosesDialog(t *testing.T) {
	address := os.Getenv("VROOLI_TEST_PRIVATE_PORTAL_BUS")
	if address == "" {
		t.Skip("requires isolated D-Bus session")
	}
	server, err := dbus.Connect(address)
	require.NoError(t, err)
	defer server.Close()
	result, err := server.RequestName(portalName, dbus.NameFlagDoNotQueue)
	require.NoError(t, err)
	require.Equal(t, dbus.RequestNameReplyPrimaryOwner, result)
	requestPath := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/test")
	closed := make(chan struct{})
	require.NoError(t, server.Export(testPortal{path: requestPath}, portalPath, "org.freedesktop.portal.Test"))
	require.NoError(t, server.Export(testPortalRequest{closed: closed}, requestPath, requestIface))
	client, err := dbus.Connect(address)
	require.NoError(t, err)
	defer client.Close()
	b := &Backend{conn: client}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err = b.portalRequest(ctx, "org.freedesktop.portal.Test", "Start", map[string]dbus.Variant{})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("portal request was not closed after cancellation")
	}
	require.True(t, errors.Is(ctx.Err(), context.DeadlineExceeded))
}
