package x11

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/testutil"
	"image/png"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jezek/xgb/xproto"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localprincipal"
	"github.com/vrooli/api-core/targetmodel"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop/desktopv1connect"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
	_ "modernc.org/sqlite"
)

func isolatedDisplay(t *testing.T) (uint16, string) {
	t.Helper()
	display, cookie, _ := testutil.IsolatedDisplay(t)
	return display, cookie
}

func TestXvfbRejectsUnapprovedClients(t *testing.T) {
	display, _ := isolatedDisplay(t)
	b, err := newBackend(t.Context(), display, strings.Repeat("00", 16), func(context.Context, Peer) error { return nil })
	if b != nil {
		defer b.Close()
	}
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestNativeX11CapturePointerAndRelease(t *testing.T) { // [REQ:DEVICECONTROL-EVERYWHERE-NAT-01] [REQ:DEVICECONTROL-EVERYWHERE-NAT-09]
	display, cookie := isolatedDisplay(t)
	allowed := true
	backend, err := newBackend(context.Background(), display, cookie, func(context.Context, Peer) error {
		if !allowed {
			return ErrUnavailable
		}
		return nil
	})
	require.NoError(t, err)
	defer backend.Close()
	require.NoError(t, xproto.ChangeWindowAttributesChecked(backend.conn, backend.root, xproto.CwBackPixel, []uint32{0xff0000}).Check())
	require.NoError(t, xproto.ClearAreaChecked(backend.conn, false, backend.root, 0, 0, 0, 0).Check())
	snapshot, err := backend.Observe(context.Background())
	require.NoError(t, err)
	require.Equal(t, 640, snapshot.Image.Bounds().Dx())
	require.Equal(t, 480, snapshot.Image.Bounds().Dy())
	r, g, b, a := snapshot.Image.At(10, 10).RGBA()
	require.EqualValues(t, 65535, r)
	require.Zero(t, g)
	require.Zero(t, b)
	require.EqualValues(t, 65535, a)
	action := &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_DOWN, Button: desktopv1.PointerAction_BUTTON_PRIMARY, DisplayId: snapshot.DisplayID, X: 120, Y: 80}}}
	payload, err := protojson.Marshal(action)
	require.NoError(t, err)
	cmd := sessions.DesktopCommand{GeometryRevision: snapshot.GeometryRevision, Payload: payload}
	require.NoError(t, backend.Validate(context.Background(), cmd))
	require.NoError(t, backend.Apply(context.Background(), cmd))
	pointer, err := xproto.QueryPointer(backend.conn, backend.root).Reply()
	require.NoError(t, err)
	require.EqualValues(t, 120, pointer.RootX)
	require.EqualValues(t, 80, pointer.RootY)
	require.NotZero(t, pointer.Mask&xproto.ButtonMask1)
	require.NoError(t, backend.ReleaseHeld(context.Background()))
	pointer, err = xproto.QueryPointer(backend.conn, backend.root).Reply()
	require.NoError(t, err)
	require.Zero(t, pointer.Mask&xproto.ButtonMask1)
	// Preserve a button pressed outside this helper's ownership.
	require.NoError(t, backend.event(xproto.ButtonPress, 1, 0, 0))
	require.Error(t, backend.Validate(context.Background(), cmd))
	require.Error(t, backend.Apply(context.Background(), cmd))
	action.GetPointer().Kind = desktopv1.PointerAction_KIND_UP
	cmd.Payload, err = protojson.Marshal(action)
	require.NoError(t, err)
	require.Error(t, backend.Apply(context.Background(), cmd))
	require.NoError(t, backend.ReleaseHeld(context.Background()))
	pointer, err = xproto.QueryPointer(backend.conn, backend.root).Reply()
	require.NoError(t, err)
	require.NotZero(t, pointer.Mask&xproto.ButtonMask1)
	require.NoError(t, backend.event(xproto.ButtonRelease, 1, 0, 0))
	action.GetPointer().Kind = desktopv1.PointerAction_KIND_DOWN
	cmd.Payload, err = protojson.Marshal(action)
	require.NoError(t, err)
	cmd.GeometryRevision = "stale"
	require.Error(t, backend.Apply(context.Background(), cmd))
	allowed = false
	_, err = backend.Observe(context.Background())
	require.Error(t, err)
	require.Error(t, backend.Validate(context.Background(), sessions.DesktopCommand{GeometryRevision: snapshot.GeometryRevision, Payload: payload}))
}

func TestNativeX11KeyboardOwnershipAndRelease(t *testing.T) { // [REQ:DEVICECONTROL-EVERYWHERE-NAT-09]
	display, cookie := isolatedDisplay(t)
	allowed := true
	b, err := newBackend(context.Background(), display, cookie, func(context.Context, Peer) error {
		if !allowed {
			return ErrUnavailable
		}
		return nil
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = b.Close() })
	snapshot, err := b.Observe(context.Background())
	require.NoError(t, err)
	command := func(name string, kind desktopv1.KeyAction_Kind) sessions.DesktopCommand {
		payload, err := protojson.Marshal(&desktopv1.Action{Action: &desktopv1.Action_Key{Key: &desktopv1.KeyAction{Key: name, Kind: kind}}})
		require.NoError(t, err)
		return sessions.DesktopCommand{GeometryRevision: snapshot.GeometryRevision, Payload: payload}
	}
	down := command("ShiftLeft", desktopv1.KeyAction_KIND_DOWN)
	require.NoError(t, b.Validate(context.Background(), down))
	require.NoError(t, b.Apply(context.Background(), down))
	code := b.heldKeys["ShiftLeft"]
	require.NotZero(t, code)
	state, err := xproto.QueryKeymap(b.conn).Reply()
	require.NoError(t, err)
	require.NotZero(t, state.Keys[code/8]&(1<<(code%8)))
	// A press may not consume a modifier held by an earlier command.
	require.Error(t, b.Apply(context.Background(), command("ShiftLeft", desktopv1.KeyAction_KIND_PRESS)))
	allowed = false
	require.Error(t, b.Apply(context.Background(), command("Enter", desktopv1.KeyAction_KIND_PRESS)))
	require.NoError(t, b.ReleaseHeld(context.Background()))
	state, err = xproto.QueryKeymap(b.conn).Reply()
	require.NoError(t, err)
	require.Zero(t, state.Keys[code/8]&(1<<(code%8)))
	allowed = true
	// A key held outside this helper must not be acquired or released by it.
	require.NoError(t, b.event(xproto.KeyPress, code, 0, 0))
	require.Error(t, b.Apply(context.Background(), down))
	require.Error(t, b.Apply(context.Background(), command("ShiftLeft", desktopv1.KeyAction_KIND_UP)))
	require.NoError(t, b.ReleaseHeld(context.Background()))
	state, err = xproto.QueryKeymap(b.conn).Reply()
	require.NoError(t, err)
	require.NotZero(t, state.Keys[code/8]&(1<<(code%8)))
	require.NoError(t, b.event(xproto.KeyRelease, code, 0, 0))
	for _, key := range []string{"Enter", "ArrowLeft", "F1", "a", "7"} {
		require.NoError(t, b.Apply(context.Background(), command(key, desktopv1.KeyAction_KIND_PRESS)))
	}
	require.Empty(t, b.heldKeys)
	require.Error(t, b.Apply(context.Background(), command("unsupported", desktopv1.KeyAction_KIND_PRESS)))
	down.GeometryRevision = "old-layout"
	require.Error(t, b.Apply(context.Background(), down))
}

func TestNativeX11WheelDeliveryAndBounds(t *testing.T) {
	display, cookie := isolatedDisplay(t)
	b, err := newBackend(context.Background(), display, cookie, func(context.Context, Peer) error { return nil })
	require.NoError(t, err)
	t.Cleanup(func() { _ = b.Close() })
	require.NoError(t, xproto.ChangeWindowAttributesChecked(b.conn, b.root, xproto.CwEventMask, []uint32{xproto.EventMaskButtonPress | xproto.EventMaskButtonRelease}).Check())
	snapshot, err := b.Observe(context.Background())
	require.NoError(t, err)
	makeCommand := func(h, v int32) sessions.DesktopCommand {
		payload, err := protojson.Marshal(&desktopv1.Action{Action: &desktopv1.Action_Wheel{Wheel: &desktopv1.WheelAction{DisplayId: snapshot.DisplayID, X: 50, Y: 60, HorizontalTicks: h, VerticalTicks: v}}})
		require.NoError(t, err)
		return sessions.DesktopCommand{GeometryRevision: snapshot.GeometryRevision, Payload: payload}
	}
	for _, ticks := range [][2]int32{{0, 0}, {21, 0}, {10, 11}, {-2147483648, 0}} {
		command := makeCommand(ticks[0], ticks[1])
		require.Error(t, b.Validate(context.Background(), command))
		require.Error(t, b.Apply(context.Background(), command))
	}
	command := makeCommand(1, -2)
	require.NoError(t, b.Validate(context.Background(), command))
	require.NoError(t, b.Apply(context.Background(), command))
	require.NoError(t, b.Apply(context.Background(), makeCommand(-1, 2)))
	var presses, releases []byte
	for {
		event, err := b.conn.PollForEvent()
		require.NoError(t, err)
		if event == nil {
			break
		}
		switch e := event.(type) {
		case xproto.ButtonPressEvent:
			presses = append(presses, byte(e.Detail))
			require.EqualValues(t, 50, e.RootX)
			require.EqualValues(t, 60, e.RootY)
		case xproto.ButtonReleaseEvent:
			releases = append(releases, byte(e.Detail))
		}
	}
	require.Equal(t, []byte{4, 4, 7, 5, 5, 6}, presses)
	require.Equal(t, presses, releases)
	require.Empty(t, b.held)
	command.GeometryRevision = "old-layout"
	require.Error(t, b.Apply(context.Background(), command))
}

func TestAuthenticatedHelperObservesAndControlsNativeX11(t *testing.T) {
	display, cookie := isolatedDisplay(t)
	backend, err := newBackend(context.Background(), display, cookie, func(context.Context, Peer) error { return nil })
	require.NoError(t, err)
	t.Cleanup(func() { _ = backend.Close() })
	// This second connection is a tiny synthetic application on the private
	// Xvfb display. It changes color only after receiving the actual X event.
	app, err := newBackend(t.Context(), display, cookie, func(context.Context, Peer) error { return nil })
	require.NoError(t, err)
	t.Cleanup(func() { _ = app.Close() })
	require.NoError(t, xproto.ChangeWindowAttributesChecked(app.conn, app.root, xproto.CwEventMask, []uint32{xproto.EventMaskButtonRelease}).Check())
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "helper.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	repo, err := sessions.NewSQLiteDesktopRepository(context.Background(), db, "fixture-desktop")
	require.NoError(t, err)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	var active atomic.Bool
	active.Store(true)
	authority, err := sessions.NewSignedDesktopAuthority(public, func(context.Context, string) (bool, error) { return active.Load(), nil })
	require.NoError(t, err)
	surface := targetmodel.SurfaceRef{Target: targetmodel.TargetRef{OwnerScenario: "vrooli-bridge", ResourceID: "fixture-host", HostNodeID: "fixture-host"}, OwnerScenario: "device-control", SurfaceID: "fixture-desktop"}
	controller, err := sessions.NewDesktopController(repo, authority, backend, surface, "fixture-login", "fixture-helper")
	require.NoError(t, err)
	require.NoError(t, controller.ActivateHelper(context.Background(), "", 0))
	helper, err := sessions.NewDesktopUnixHelper(controller, authority)
	require.NoError(t, err)
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(testutil.SocketDir(t), "h.sock"), Net: "unix"})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- helper.Serve(ctx, listener) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(10 * time.Second):
			t.Error("helper shutdown timeout")
		}
	})
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", listener.Addr().String())
	}}
	t.Cleanup(transport.CloseIdleConnections)
	client := desktopv1connect.NewDesktopHelperServiceClient(&http.Client{Transport: transport, Timeout: 5 * time.Second}, "http://fixture-helper")
	lease := sessions.DesktopLease{Ref: targetmodel.SessionRef{Surface: surface, SessionID: "fixture-session", DesktopSessionID: "fixture-login"}, Actor: "fixture-operator", HelperID: "fixture-helper", Epoch: 2, ExpiresAt: time.Now().Add(time.Minute), Control: true}
	principal, err := localprincipal.Current()
	require.NoError(t, err)
	token, err := sessions.SignDesktopGrant(private, sessions.DesktopGrant{ID: "fixture-grant", Principal: principal, Lease: lease, Operations: []string{"open", "observe", "act", "stop"}, IssuedAt: time.Now(), ExpiresAt: lease.ExpiresAt}, time.Now())
	require.NoError(t, err)
	wireLease := &desktopv1.Lease{Ref: lease.Ref.Proto(), Actor: lease.Actor, HelperId: lease.HelperID, Epoch: lease.Epoch, ExpiresAt: timestamppb.New(lease.ExpiresAt), Control: true}
	open := connect.NewRequest(&desktopv1.OpenRequest{Lease: wireLease, ExpectedEpoch: 1})
	open.Header().Set("Authorization", "DesktopGrant "+token)
	_, err = client.Open(context.Background(), open)
	require.NoError(t, err)
	observe := connect.NewRequest(&desktopv1.ObserveRequest{Lease: wireLease})
	observe.Header().Set("Authorization", "DesktopGrant "+token)
	captured, err := client.Observe(context.Background(), observe)
	require.NoError(t, err)
	pixels, err := png.Decode(bytes.NewReader(captured.Msg.Png))
	require.NoError(t, err)
	require.Equal(t, 640, pixels.Bounds().Dx())
	require.Equal(t, 480, pixels.Bounds().Dy())
	act := connect.NewRequest(&desktopv1.ActRequest{Lease: wireLease, CommandId: "native-wire-click", GeometryRevision: captured.Msg.GeometryRevision, Action: &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_CLICK, Button: desktopv1.PointerAction_BUTTON_PRIMARY, DisplayId: captured.Msg.DisplayId, X: 210, Y: 130}}}})
	act.Header().Set("Authorization", "DesktopGrant "+token)
	start := time.Now()
	receipt, err := client.Act(context.Background(), act)
	require.NoError(t, err)
	require.Equal(t, "applied", receipt.Msg.Receipt.Outcome)
	pointer, err := xproto.QueryPointer(backend.conn, backend.root).Reply()
	require.NoError(t, err)
	require.EqualValues(t, 210, pointer.RootX)
	require.EqualValues(t, 130, pointer.RootY)
	require.Zero(t, pointer.Mask&xproto.ButtonMask1)
	require.Eventually(t, func() bool {
		event, err := app.conn.PollForEvent()
		click, ok := event.(xproto.ButtonReleaseEvent)
		return err == nil && ok && click.Detail == 1 && click.RootX == 210 && click.RootY == 130
	}, time.Second, time.Millisecond)
	require.NoError(t, xproto.ChangeWindowAttributesChecked(app.conn, app.root, xproto.CwBackPixel, []uint32{0x00ff00}).Check())
	require.NoError(t, xproto.ClearAreaChecked(app.conn, false, app.root, 0, 0, 0, 0).Check())
	changed, err := client.Observe(t.Context(), observe)
	require.NoError(t, err)
	painted, err := png.Decode(bytes.NewReader(changed.Msg.Png))
	require.NoError(t, err)
	_, priorGreen, _, _ := pixels.At(210, 130).RGBA()
	r, g, b, _ := painted.At(210, 130).RGBA()
	require.Zero(t, priorGreen)
	require.Zero(t, r)
	require.EqualValues(t, 65535, g)
	require.Zero(t, b)
	t.Logf("private Xvfb click to changed decoded frame in %s", time.Since(start).Round(time.Millisecond))
	// Revoke after a native press, without sending any further helper request.
	// The maintenance loop must release it while the original lease is unexpired.
	act.Msg.CommandId = "native-held-button"
	act.Msg.Action.GetPointer().Kind = desktopv1.PointerAction_KIND_DOWN
	_, err = client.Act(context.Background(), act)
	require.NoError(t, err)
	pointer, err = xproto.QueryPointer(backend.conn, backend.root).Reply()
	require.NoError(t, err)
	require.NotZero(t, pointer.Mask&xproto.ButtonMask1)
	active.Store(false)
	require.Eventually(t, func() bool {
		pointer, err := xproto.QueryPointer(backend.conn, backend.root).Reply()
		return err == nil && pointer != nil && pointer.Mask&xproto.ButtonMask1 == 0
	}, 2*time.Second, 10*time.Millisecond)

}

func TestNativeX11CloseReleasesControl(t *testing.T) {
	display, cookie := isolatedDisplay(t)
	create := func() *Backend {
		b, err := newBackend(t.Context(), display, cookie, func(context.Context, Peer) error { return nil })
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, b.Close()) })
		return b
	}
	app, controller := create(), create()
	screen, err := controller.Observe(t.Context())
	require.NoError(t, err)
	payload, err := protojson.Marshal(&desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{
		Kind: desktopv1.PointerAction_KIND_DOWN, Button: desktopv1.PointerAction_BUTTON_PRIMARY,
		DisplayId: screen.DisplayID, X: 12, Y: 23,
	}}})
	require.NoError(t, err)
	cmd := sessions.DesktopCommand{Payload: payload, GeometryRevision: screen.GeometryRevision}
	require.NoError(t, controller.Apply(t.Context(), cmd))
	pointer, err := xproto.QueryPointer(app.conn, app.root).Reply()
	require.NoError(t, err)
	require.NotZero(t, pointer.Mask&xproto.ButtonMask1)
	require.NoError(t, controller.Close())
	require.ErrorIs(t, controller.Apply(t.Context(), cmd), ErrUnavailable)
	pointer, err = xproto.QueryPointer(app.conn, app.root).Reply()
	require.NoError(t, err)
	require.Zero(t, pointer.Mask&xproto.ButtonMask1)
}

func TestCancelledDisplayReadPreservesControlConnection(t *testing.T) {
	display, cookie := isolatedDisplay(t)
	b, err := newBackend(t.Context(), display, cookie, func(context.Context, Peer) error { return nil })
	require.NoError(t, err)
	defer b.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	require.ErrorIs(t, b.readDisplay(ctx, func() error {
		cancel()
		// The canceled read must drain on this connection. A replacement
		// connection would silently discard any prior XTEST state.
		_, _, _, err := b.geometry()
		return err
	}), ErrUnavailable)
	require.NoError(t, b.ReleaseHeld(t.Context()))
	frame, err := b.Observe(t.Context())
	require.NoError(t, err)
	require.Equal(t, 640, frame.Image.Bounds().Dx())
}
