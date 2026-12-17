//go:build linux

package control

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop/desktopv1connect"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/atspi"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/wayland"
)

// The optional live test exercises the login, helper generation, registration
// and owner socket. It never opens a grant or requests observation or input.
func TestPortalWaylandDiscovery(t *testing.T) {
	session := os.Getenv("DEVICE_CONTROL_TEST_WAYLAND_SESSION")
	if session == "" {
		t.Skip("requires an exact local Wayland login ID")
	}
	dir, err := os.MkdirTemp("", "portal-wl-")
	require.NoError(t, err)
	defer os.RemoveAll(dir)
	native := desktophelper.Config{SessionID: session, WaylandBackend: os.Getenv("DEVICE_CONTROL_TEST_WAYLAND_BACKEND"), AccessibilitySocket: os.Getenv("DEVICE_CONTROL_TEST_ATSPI_SOCKET")}
	if native.AccessibilitySocket != "" {
		probeCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		backend, err := wayland.NewForSession(probeCtx, native.WaylandBackend, session)
		require.NoError(t, err)
		native.AccessibilityBusID, err = atspi.RegistryID(probeCtx, native.AccessibilitySocket, backend.CheckSession)
		require.NoError(t, backend.Close())
		require.NoError(t, err)
	}
	cfg, err := desktophelper.CreatePortalOwner(filepath.Join(dir, "owner"), "fixture-host", "fake", "fixture-operator", native)
	require.NoError(t, err)
	ownerFile := filepath.Join(dir, "owner", "owner.json")
	service, _ := testService(t)
	authority, err := credentialauthority.NewAuthority(&desktopCredentialStore{})
	require.NoError(t, err)
	owner, err := service.provisionDesktopAdmission(authority, cfg.HelperConfigPath, cfg.DeviceID, cfg.Helper)
	require.NoError(t, err)
	owner.webIdentity = desktopIdentityFixture{}
	listener, closeListener, err := desktophelper.ListenOwner(ownerFile)
	require.NoError(t, err)
	defer closeListener()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	helperDone, ownerDone := make(chan error, 1), make(chan error, 1)
	go func() {
		helperDone <- desktophelper.RunBound(ctx, cfg.HelperConfigPath, ownerFile, desktophelper.SessionEnvironment{SessionType: "wayland"})
	}()
	go func() { ownerDone <- owner.serveDesktopOwner(ctx, listener, cfg.Helper) }()
	defer func() {
		cancel()
		for _, done := range []chan error{helperDone, ownerDone} {
			select {
			case err := <-done:
				if err != nil && err != context.Canceled {
					t.Errorf("desktop component: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Error("desktop component did not stop")
			}
		}
	}()
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(dir, "owner", "desktop-owner.sock"))
	}}
	defer transport.CloseIdleConnections()
	client := desktopv1connect.NewDesktopOwnerServiceClient(&http.Client{Transport: transport, Timeout: time.Second}, "http://desktop-owner")
	var described *desktopv1.OwnerDescribeResponse
	require.Eventually(t, func() bool {
		response, err := client.Describe(ctx, connect.NewRequest(&desktopv1.OwnerDescribeRequest{}))
		if err != nil {
			return false
		}
		described = response.Msg
		return true
	}, 6*time.Second, 75*time.Millisecond)
	require.Equal(t, session, described.GetSurface().GetDesktopSessionId())
	require.Equal(t, "fixture-host", described.GetSurface().GetRef().GetTarget().GetHostNodeId())
	require.NotEmpty(t, described.GetSurface().GetCapabilities())
	for _, fact := range described.GetSurface().GetCapabilities() {
		require.Equal(t, "owner_admission_required", fact.GetReasonCode())
	}
}
