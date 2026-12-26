package wayland

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/godbus/dbus/v5"
	"github.com/stretchr/testify/require"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
	"google.golang.org/protobuf/encoding/protojson"
)

type fixtureFrames struct{ closed bool }

func (f *fixtureFrames) Close() error { f.closed = true; return nil }
func (f *fixtureFrames) Next(context.Context) ([]byte, error) {
	if f.closed {
		return nil, ErrUnavailable
	}
	return make([]byte, 8*6*4), nil
}

func testAction(t *testing.T, action *desktopv1.Action) []byte {
	t.Helper()
	data, err := protojson.Marshal(action)
	require.NoError(t, err)
	return data
}

func exercisePortalFlow(t *testing.T, compositor string) {
	frames := new(fixtureFrames)
	var requests []string
	var calls []string
	b := &Backend{displayID: "wayland-" + compositor + "-portal"}
	b.requestFn = func(_ context.Context, iface, method string, _ ...any) (map[string]dbus.Variant, error) {
		requests = append(requests, iface+"."+method)
		switch iface + "." + method {
		case "org.freedesktop.portal.RemoteDesktop.CreateSession":
			return map[string]dbus.Variant{"session_handle": dbus.MakeVariant(dbus.ObjectPath("/org/freedesktop/portal/desktop/session/1"))}, nil
		case "org.freedesktop.portal.RemoteDesktop.SelectDevices":
			return map[string]dbus.Variant{}, nil
		case "org.freedesktop.portal.ScreenCast.SelectSources":
			return map[string]dbus.Variant{}, nil
		case "org.freedesktop.portal.RemoteDesktop.Start":
			streams := []struct {
				ID         uint32
				Properties map[string]dbus.Variant
			}{{ID: 17, Properties: map[string]dbus.Variant{"size": dbus.MakeVariant([]any{int32(8), int32(6)})}}}
			return map[string]dbus.Variant{"streams": dbus.MakeVariant(streams), "devices": dbus.MakeVariant(uint32(3))}, nil
		default:
			t.Fatalf("unexpected portal request %s.%s", iface, method)
			return nil, ErrUnavailable
		}
	}
	b.callFn = func(_ context.Context, method string, _ ...any) error {
		calls = append(calls, method)
		return nil
	}
	b.openRemoteFn = func(_ context.Context, session dbus.ObjectPath) (*os.File, error) {
		require.Equal(t, b.session, session)
		r, w, err := os.Pipe()
		require.NoError(t, err)
		require.NoError(t, w.Close())
		return r, nil
	}
	b.newFrames = func(ctx context.Context, f *os.File, stream PipeWireStream, w, h int) (portalFrames, error) {
		require.Equal(t, 8, w)
		require.Equal(t, 6, h)
		require.Equal(t, uint32(17), stream.NodeID)
		require.True(t, stream.InputAllowed)
		return frames, nil
	}
	_, err := b.Observe(t.Context())
	require.ErrorIs(t, err, ErrUnavailable)
	require.Empty(t, requests, "a passive capture must never start a prompt")
	require.NoError(t, b.PrepareObservation(t.Context(), sessions.DesktopLease{Actor: "fixture", Control: true}))
	snapshot, err := b.Observe(context.Background())
	require.NoError(t, err)
	require.Equal(t, 8, snapshot.Image.Bounds().Dx())
	require.Equal(t, "wayland-"+compositor+"-portal", snapshot.DisplayID)
	newFrame, err := b.Observe(context.Background())
	require.NoError(t, err)
	require.Equal(t, snapshot.GeometryRevision, newFrame.GeometryRevision)
	action := &desktopv1.Action{Action: &desktopv1.Action_Key{Key: &desktopv1.KeyAction{Kind: desktopv1.KeyAction_KIND_PRESS, Key: "A"}}}
	command := sessions.DesktopCommand{GeometryRevision: snapshot.GeometryRevision, Payload: testAction(t, action)}
	require.NoError(t, b.Validate(context.Background(), command))
	require.NoError(t, b.Apply(context.Background(), command))
	require.Equal(t, []string{"NotifyKeyboardKeysym", "NotifyKeyboardKeysym"}, calls)
	streamRevision := snapshot.GeometryRevision
	wheel := &desktopv1.Action{Action: &desktopv1.Action_Wheel{Wheel: &desktopv1.WheelAction{DisplayId: snapshot.DisplayID, X: 2, Y: 3, VerticalTicks: 1}}}
	wheelCommand := sessions.DesktopCommand{GeometryRevision: streamRevision, Payload: testAction(t, wheel)}
	require.NoError(t, b.Validate(context.Background(), wheelCommand))
	require.NoError(t, b.Apply(context.Background(), wheelCommand))
	require.Equal(t, []string{"NotifyKeyboardKeysym", "NotifyKeyboardKeysym", "NotifyPointerMotionAbsolute", "NotifyPointerAxis"}, calls)
	require.Equal(t, []string{"org.freedesktop.portal.RemoteDesktop.CreateSession", "org.freedesktop.portal.RemoteDesktop.SelectDevices", "org.freedesktop.portal.ScreenCast.SelectSources", "org.freedesktop.portal.RemoteDesktop.Start"}, requests)
	require.NoError(t, b.EndSharing(t.Context()))
	require.True(t, frames.closed)
	require.Empty(t, b.revision)
	require.Equal(t, "Session.Close", calls[len(calls)-1])
	require.ErrorIs(t, b.Apply(t.Context(), command), ErrUnavailable)
}

func TestPortalBackendCapturesAndUsesGrantedRemoteDesktop(t *testing.T) {
	exercisePortalFlow(t, "gnome")
}

func TestPortalRespondsWithExplicitInputGrant(t *testing.T) {
	for _, v := range []any{nil, uint32(0), uint32(1), uint32(2), uint32(3), "3"} {
		b := &Backend{displayID: "display", requestFn: func(_ context.Context, _, method string, _ ...any) (map[string]dbus.Variant, error) {
			result := map[string]dbus.Variant{}
			switch method {
			case "CreateSession":
				result["session_handle"] = dbus.MakeVariant("/session")
			case "Start":
				if v != nil {
					result["devices"] = dbus.MakeVariant(v)
				}
				result["streams"] = dbus.MakeVariant([]struct {
					ID         uint32
					Properties map[string]dbus.Variant
				}{{ID: 17, Properties: map[string]dbus.Variant{"size": dbus.MakeVariant(struct{ Width, Height int32 }{8, 6})}}})
			}
			return result, nil
		}}
		require.NoError(t, b.ensureRemoteDesktop(t.Context()))
		stream := b.grantedStream()
		_, geometry, err := b.BindStreamFrame(t.Context(), stream, 8, 6)
		require.NoError(t, err)
		payload := testAction(t, &desktopv1.Action{Action: &desktopv1.Action_Key{Key: &desktopv1.KeyAction{Kind: desktopv1.KeyAction_KIND_PRESS, Key: "Enter"}}})
		command := sessions.DesktopCommand{GeometryRevision: geometry, Payload: payload}
		if v == uint32(3) {
			require.True(t, stream.InputAllowed)
			require.NoError(t, b.Validate(t.Context(), command))
			continue
		}
		require.False(t, stream.InputAllowed)
		require.ErrorIs(t, b.Validate(t.Context(), command), ErrPermissionDenied)
		require.ErrorIs(t, b.Apply(t.Context(), command), ErrPermissionDenied)
	}
}

func TestPipeWireStreamUsesGrantedDesktopSession(t *testing.T) {
	path := dbus.ObjectPath("/org/freedesktop/portal/desktop/session/1")
	b := &Backend{displayID: "wayland-gnome-portal"}
	b.requestFn = func(_ context.Context, iface, method string, _ ...any) (map[string]dbus.Variant, error) {
		switch iface + "." + method {
		case "org.freedesktop.portal.RemoteDesktop.CreateSession":
			return map[string]dbus.Variant{"session_handle": dbus.MakeVariant(path)}, nil
		case "org.freedesktop.portal.RemoteDesktop.SelectDevices", "org.freedesktop.portal.ScreenCast.SelectSources":
			return map[string]dbus.Variant{}, nil
		case "org.freedesktop.portal.RemoteDesktop.Start":
			streams := []struct {
				ID         uint32
				Properties map[string]dbus.Variant
			}{{ID: 17, Properties: map[string]dbus.Variant{"pipewire-serial": dbus.MakeVariant(uint64(12345))}}}
			return map[string]dbus.Variant{"streams": dbus.MakeVariant(streams)}, nil
		default:
			return nil, ErrUnavailable
		}
	}
	read, write, err := os.Pipe()
	require.NoError(t, err)
	defer write.Close()
	b.openRemoteFn = func(_ context.Context, session dbus.ObjectPath) (*os.File, error) {
		require.Equal(t, path, session)
		return read, nil
	}
	remote, stream, err := b.OpenPipeWireStream(context.Background())
	require.NoError(t, err)
	require.Equal(t, uint32(17), stream.NodeID)
	require.Equal(t, uint64(12345), stream.Serial)
	require.Same(t, read, remote)
	require.NoError(t, remote.Close())
}

func TestExtractStreamAcceptsDBusDecodedTuple(t *testing.T) {
	sig, err := dbus.ParseSignature("a(ua{sv})")
	require.NoError(t, err)
	sizeSig, err := dbus.ParseSignature("(ii)")
	require.NoError(t, err)
	wire := [][]any{{uint32(31), map[string]dbus.Variant{
		"size":            dbus.MakeVariantWithSignature([]any{int32(1920), int32(1080)}, sizeSig),
		"pipewire-serial": dbus.MakeVariant(uint64(777)),
	}}}
	id, serial, width, height, ok := extractStream(dbus.MakeVariantWithSignature(wire, sig))
	require.True(t, ok)
	require.Equal(t, uint32(31), id)
	require.Equal(t, uint64(777), serial)
	require.Equal(t, int32(1920), width)
	require.Equal(t, int32(1080), height)
	_, _, _, _, ok = extractStream(dbus.MakeVariantWithSignature(append(wire, wire[0]), sig))
	require.False(t, ok, "a multi-monitor response must not silently select a monitor")
}

func TestPipeWireStreamRefusesMissingMonitorGrant(t *testing.T) {
	b := &Backend{started: true, session: "/session", screenSession: "/session", requestFn: func(context.Context, string, string, ...any) (map[string]dbus.Variant, error) { return nil, nil }}
	b.openRemoteFn = func(context.Context, dbus.ObjectPath) (*os.File, error) {
		t.Fatal("must not open a PipeWire remote without a monitor stream")
		return nil, nil
	}
	_, _, err := b.OpenPipeWireStream(context.Background())
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestPortalClosesUncommittedSessionWhenStartFails(t *testing.T) {
	var closed dbus.ObjectPath
	b := &Backend{requestFn: func(_ context.Context, iface, method string, _ ...any) (map[string]dbus.Variant, error) {
		switch iface + "." + method {
		case "org.freedesktop.portal.RemoteDesktop.CreateSession":
			return map[string]dbus.Variant{"session_handle": dbus.MakeVariant(dbus.ObjectPath("/session/1"))}, nil
		case "org.freedesktop.portal.RemoteDesktop.SelectDevices", "org.freedesktop.portal.ScreenCast.SelectSources":
			return map[string]dbus.Variant{}, nil
		default:
			return nil, context.DeadlineExceeded
		}
	}, callFn: func(_ context.Context, method string, args ...any) error {
		require.Equal(t, "Session.Close", method)
		closed = args[0].(dbus.ObjectPath)
		return nil
	}}
	require.ErrorIs(t, b.ensureRemoteDesktop(context.Background()), context.DeadlineExceeded)
	require.Equal(t, dbus.ObjectPath("/session/1"), closed)
	require.False(t, b.started)
	require.Empty(t, b.screenSession)
}

func TestPortalDoesNotRequestControlWhenScreenSelectionFails(t *testing.T) {
	selectionErr := errors.New("screen selection unavailable")
	var started, closed bool
	b := &Backend{requestFn: func(_ context.Context, iface, method string, _ ...any) (map[string]dbus.Variant, error) {
		switch iface + "." + method {
		case "org.freedesktop.portal.RemoteDesktop.CreateSession":
			return map[string]dbus.Variant{"session_handle": dbus.MakeVariant(dbus.ObjectPath("/session/1"))}, nil
		case "org.freedesktop.portal.RemoteDesktop.SelectDevices":
			return map[string]dbus.Variant{}, nil
		case "org.freedesktop.portal.ScreenCast.SelectSources":
			return nil, selectionErr
		case "org.freedesktop.portal.RemoteDesktop.Start":
			started = true
		}
		return nil, nil
	}, callFn: func(_ context.Context, method string, _ ...any) error {
		if method == "Session.Close" {
			closed = true
		}
		return nil
	}}
	require.ErrorIs(t, b.ensureRemoteDesktop(context.Background()), selectionErr)
	require.False(t, started)
	require.True(t, closed)
}

func TestScreenSourceUsesEmbeddedCursorOnlyWhenAdvertised(t *testing.T) {
	for _, modes := range []uint32{0, 1, 4, 5} {
		options := screenSourceOptions(modes)
		require.Equal(t, uint32(1), options["types"].Value())
		require.NotContains(t, options, "cursor_mode")
	}
	for _, modes := range []uint32{2, 3, 7} {
		options := screenSourceOptions(modes)
		require.Equal(t, uint32(2), options["cursor_mode"].Value())
	}
}

func TestStreamFrameGeometryBindsExactGrantedMonitor(t *testing.T) {
	b := &Backend{displayID: "wayland-gnome-portal", started: true, session: "/session", screenSession: "/session", stream: 17, streamSerial: 99, logicalWidth: 1920, logicalHeight: 1080, requestFn: func(context.Context, string, string, ...any) (map[string]dbus.Variant, error) { return nil, nil }}
	stream := PipeWireStream{NodeID: 17, Serial: 99}
	_, first, err := b.BindStreamFrame(context.Background(), stream, 1280, 720)
	require.NoError(t, err)
	_, again, err := b.BindStreamFrame(context.Background(), stream, 1280, 720)
	require.NoError(t, err)
	require.Equal(t, first, again)
	_, resized, err := b.BindStreamFrame(context.Background(), stream, 640, 360)
	require.NoError(t, err)
	require.NotEqual(t, first, resized)
	_, _, err = b.BindStreamFrame(context.Background(), PipeWireStream{NodeID: 17, Serial: 100}, 640, 360)
	require.ErrorIs(t, err, ErrUnavailable)
	_, _, err = b.BindStreamFrame(context.Background(), stream, 640, 640)
	require.ErrorIs(t, err, ErrUnavailable)
	command := sessions.DesktopCommand{GeometryRevision: first, Payload: testAction(t, &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_MOVE, DisplayId: b.displayID, X: 1, Y: 1}}})}
	require.ErrorIs(t, b.Validate(context.Background(), command), ErrUnavailable)
}

func TestAcceptanceNAT06GNOMEWaylandPortalCaptureAndInput(t *testing.T) {
	exercisePortalFlow(t, "gnome")
}

func TestAcceptanceNAT07KDEWaylandPortalCaptureAndInput(t *testing.T) {
	exercisePortalFlow(t, "kde")
}

func TestPortalBackendAbsolutePointerRequiresAStream(t *testing.T) {
	b := &Backend{displayID: "wayland-kde-portal", width: 10, height: 10, revision: "r", requestFn: func(context.Context, string, string, ...any) (map[string]dbus.Variant, error) {
		return map[string]dbus.Variant{}, nil
	}, callFn: func(context.Context, string, ...any) error { return nil }}
	b.started = true
	b.session = dbus.ObjectPath("/session")
	action := &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_MOVE, DisplayId: b.displayID, X: 1, Y: 2}}}
	command := sessions.DesktopCommand{GeometryRevision: "r", Payload: testAction(t, action)}
	require.ErrorIs(t, b.Validate(context.Background(), command), ErrUnavailable)
	err := b.Apply(context.Background(), command)
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestWaylandRelativePointerUsesPortalDeltas(t *testing.T) {
	var calls []string
	b := &Backend{displayID: "display", revision: "revision", geometryStream: true, inputAllowed: true, width: 200, height: 100, logicalWidth: 200, logicalHeight: 100, stream: 7, started: true, session: "/session", screenSession: "/session", heldButtons: map[uint32]bool{}, requestFn: func(context.Context, string, string, ...any) (map[string]dbus.Variant, error) { return nil, nil }}
	b.callFn = func(_ context.Context, method string, args ...any) error {
		calls = append(calls, method)
		if method == "NotifyPointerMotion" {
			require.Equal(t, float64(-12), args[2])
			require.Equal(t, float64(7), args[3])
		}
		return nil
	}
	p := &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_RELATIVE_MOVE, DisplayId: "display", X: -12, Y: 7}
	command := sessions.DesktopCommand{GeometryRevision: "revision", Payload: testAction(t, &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: p}})}
	require.NoError(t, b.Apply(context.Background(), command))
	require.Equal(t, []string{"NotifyPointerMotion"}, calls)
	p.X = 2049
	command.Payload = testAction(t, &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: p}})
	require.Error(t, b.Apply(context.Background(), command))
	require.Len(t, calls, 1)
	p.X, p.Y, p.Button, p.Kind = 0, 0, desktopv1.PointerAction_BUTTON_PRIMARY, desktopv1.PointerAction_KIND_RELATIVE_DOWN
	command.Payload = testAction(t, &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: p}})
	require.NoError(t, b.Apply(context.Background(), command))
	p.Kind = desktopv1.PointerAction_KIND_RELATIVE_UP
	command.Payload = testAction(t, &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: p}})
	require.NoError(t, b.Apply(context.Background(), command))
	require.Equal(t, []string{"NotifyPointerMotion", "NotifyPointerButton", "NotifyPointerButton"}, calls)
	for _, button := range []desktopv1.PointerAction_Button{desktopv1.PointerAction_BUTTON_PRIMARY, desktopv1.PointerAction_BUTTON_SECONDARY} {
		p.Kind, p.Button = desktopv1.PointerAction_KIND_RELATIVE_DOWN, button
		command.Payload = testAction(t, &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: p}})
		require.NoError(t, b.Apply(context.Background(), command))
	}
	require.Len(t, b.heldButtons, 2)
	require.NoError(t, b.ReleaseHeld(context.Background()))
	require.Empty(t, b.heldButtons)
	require.Len(t, calls, 7)
}

func TestRemoteDesktopUsesSharedSessionForScreenCastStream(t *testing.T) {
	var requests []string
	var selectedPath dbus.ObjectPath
	b := &Backend{displayID: "wayland-kde-portal", requestFn: func(_ context.Context, iface, method string, args ...any) (map[string]dbus.Variant, error) {
		requests = append(requests, iface+"."+method)
		switch iface + "." + method {
		case "org.freedesktop.portal.RemoteDesktop.CreateSession":
			options, ok := args[0].(map[string]dbus.Variant)
			require.True(t, ok)
			token, ok := options["session_handle_token"].Value().(string)
			require.True(t, ok)
			require.Regexp(t, `^vrooli[0-9a-f]{32}$`, token)
			return map[string]dbus.Variant{"session_handle": dbus.MakeVariant("/session/1")}, nil
		case "org.freedesktop.portal.RemoteDesktop.SelectDevices":
			selectedPath, _ = args[0].(dbus.ObjectPath)
			options, ok := args[1].(map[string]dbus.Variant)
			require.True(t, ok)
			require.Equal(t, uint32(3), options["types"].Value())
			return map[string]dbus.Variant{}, nil
		case "org.freedesktop.portal.ScreenCast.SelectSources":
			require.Equal(t, selectedPath, args[0])
			options, ok := args[1].(map[string]dbus.Variant)
			require.True(t, ok)
			require.Equal(t, uint32(1), options["types"].Value())
			return map[string]dbus.Variant{}, nil
		case "org.freedesktop.portal.RemoteDesktop.Start":
			require.Equal(t, selectedPath, args[0])
			streams := []struct {
				ID         uint32
				Properties map[string]dbus.Variant
			}{{ID: 22}}
			return map[string]dbus.Variant{"streams": dbus.MakeVariant(streams)}, nil
		default:
			return nil, ErrUnavailable
		}
	}, callFn: func(context.Context, string, ...any) error { return nil }}
	require.NoError(t, b.ensureRemoteDesktop(context.Background()))
	require.Equal(t, dbus.ObjectPath("/session/1"), b.session)
	require.Equal(t, uint32(22), b.stream)
	require.Equal(t, []string{"org.freedesktop.portal.RemoteDesktop.CreateSession", "org.freedesktop.portal.RemoteDesktop.SelectDevices", "org.freedesktop.portal.ScreenCast.SelectSources", "org.freedesktop.portal.RemoteDesktop.Start"}, requests)
}

func TestPortalRequestsUseDistinctHandlesWithoutMutatingOptions(t *testing.T) {
	var tokens []string
	b := &Backend{requestFn: func(_ context.Context, _, _ string, args ...any) (map[string]dbus.Variant, error) {
		options := args[len(args)-1].(map[string]dbus.Variant)
		token, ok := options["handle_token"].Value().(string)
		require.True(t, ok)
		require.Regexp(t, `^vrooli[0-9a-f]{32}$`, token)
		require.Equal(t, uint32(3), options["types"].Value())
		tokens = append(tokens, token)
		return nil, nil
	}}
	options := map[string]dbus.Variant{"types": dbus.MakeVariant(uint32(3))}
	_, err := b.portalRequest(context.Background(), "iface", "first", options)
	require.NoError(t, err)
	_, err = b.portalRequest(context.Background(), "iface", "second", options)
	require.NoError(t, err)
	require.NotEqual(t, tokens[0], tokens[1])
	require.NotContains(t, options, "handle_token")
}

func TestKeySymAcceptsUnicodeAndNamedKeys(t *testing.T) {
	for key, want := range map[string]int32{" ": 32, "ArrowDown": 0xff54, "ArrowLeft": 0xff51, "ArrowRight": 0xff53, "ArrowUp": 0xff52, "東": 0x01006771} {
		v, ok := keySym(key)
		require.True(t, ok, key)
		require.Equal(t, want, v, key)
	}
	for _, key := range []string{"", "\xff", "\x01", "\t", "AB"} {
		_, ok := keySym(key)
		require.False(t, ok, key)
	}
	v, ok := keySym("é")
	require.True(t, ok)
	require.Equal(t, int32('é'), v)
	v, ok = keySym("ENTER")
	require.True(t, ok)
	require.Equal(t, int32(0xff0d), v)
	v, ok = keySym("ShiftLeft")
	require.True(t, ok)
	require.Equal(t, int32(0xffe1), v)
	v, ok = keySym("F12")
	require.True(t, ok)
	require.Equal(t, int32(0xffc9), v)
	_, ok = keySym("F13")
	require.False(t, ok)
}

func TestPortalBackendStopsGrantedSessionOnClose(t *testing.T) {
	var calls []string
	b := &Backend{session: dbus.ObjectPath("/session"), started: true, callFn: func(_ context.Context, method string, _ ...any) error {
		calls = append(calls, method)
		return nil
	}}
	require.NoError(t, b.Close())
	require.Equal(t, []string{"Session.Close"}, calls)
}

func TestPortalBackendReleasesHeldKeysAndButtons(t *testing.T) {
	var calls []string
	b := &Backend{
		displayID:     "wayland-gnome-portal",
		width:         100,
		height:        100,
		logicalWidth:  100,
		logicalHeight: 100,
		stream:        7,
		started:       true,
		session:       dbus.ObjectPath("/session/1"),
		callFn: func(_ context.Context, method string, _ ...any) error {
			calls = append(calls, method)
			return nil
		},
	}
	require.NoError(t, b.key(context.Background(), &desktopv1.KeyAction{Kind: desktopv1.KeyAction_KIND_DOWN, Key: "A"}))
	require.NoError(t, b.pointer(context.Background(), &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_DOWN, DisplayId: b.displayID, X: 10, Y: 20, Button: desktopv1.PointerAction_BUTTON_PRIMARY}))
	require.True(t, b.heldKeys[int32('A')])
	require.True(t, b.heldButtons[0x110])
	require.NoError(t, b.ReleaseHeld(context.Background()))
	require.Empty(t, b.heldKeys)
	require.Empty(t, b.heldButtons)
	require.Equal(t, []string{"NotifyKeyboardKeysym", "NotifyPointerMotionAbsolute", "NotifyPointerButton", "NotifyKeyboardKeysym", "NotifyPointerButton"}, calls)
}

func TestPortalPointerUsesLogicalCoordinatesAndEvdevButtons(t *testing.T) {
	var motion, button []any
	b := &Backend{displayID: "wayland-gnome-portal", width: 200, height: 100, logicalWidth: 100, logicalHeight: 50, stream: 7, started: true, session: "/session/1"}
	b.callFn = func(_ context.Context, method string, args ...any) error {
		if method == "NotifyPointerMotionAbsolute" {
			motion = args
		}
		if method == "NotifyPointerButton" {
			button = args
		}
		return nil
	}
	err := b.pointer(context.Background(), &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_DOWN, DisplayId: b.displayID, X: 150, Y: 40, Button: desktopv1.PointerAction_BUTTON_SECONDARY})
	require.NoError(t, err)
	require.Equal(t, float64(75), motion[3])
	require.Equal(t, float64(20), motion[4])
	require.Equal(t, int32(0x111), button[2])
	require.Equal(t, uint32(1), button[3])
	b.logicalWidth = 0
	require.ErrorIs(t, b.pointer(context.Background(), &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_MOVE, X: 1, Y: 1}), ErrUnavailable)
}

func TestPortalBackendRetainsHeldStateWhenReleaseFails(t *testing.T) {
	failRelease := true
	b := &Backend{
		started: true,
		session: dbus.ObjectPath("/session/1"),
		callFn: func(_ context.Context, method string, args ...any) error {
			if method == "NotifyKeyboardKeysym" && len(args) > 0 && args[len(args)-1] == uint32(0) && failRelease {
				return errors.New("release unavailable")
			}
			return nil
		},
	}
	b.heldKeys = map[int32]bool{65: true}
	require.Error(t, b.ReleaseHeld(context.Background()))
	require.True(t, b.heldKeys[65], "failed release must remain pending for a later cleanup attempt")
	failRelease = false
	require.NoError(t, b.ReleaseHeld(context.Background()))
	require.Empty(t, b.heldKeys)
}

func TestPortalBackendCloseReleasesHeldInputBeforeSessionClose(t *testing.T) {
	var calls []string
	b := &Backend{
		started:     true,
		session:     dbus.ObjectPath("/session/1"),
		heldKeys:    map[int32]bool{65: true},
		heldButtons: map[uint32]bool{0x110: true},
		callFn: func(_ context.Context, method string, _ ...any) error {
			calls = append(calls, method)
			return nil
		},
	}
	require.NoError(t, b.Close())
	require.Equal(t, []string{"NotifyKeyboardKeysym", "NotifyPointerButton", "Session.Close"}, calls)
}

func TestPortalOperationsRecheckUserSessionBeforeUse(t *testing.T) {
	sessionChanged := errors.New("portal user session changed")
	requests := 0
	b := &Backend{
		displayID: "wayland-gnome-portal",
		width:     8,
		height:    6,
		revision:  "r1",
		requestFn: func(context.Context, string, string, ...any) (map[string]dbus.Variant, error) {
			requests++
			return nil, nil
		},
		sessionCheckFn: func(context.Context) error { return sessionChanged },
	}
	_, err := b.Observe(context.Background())
	require.ErrorIs(t, err, sessionChanged)
	action := &desktopv1.Action{Action: &desktopv1.Action_Key{Key: &desktopv1.KeyAction{Kind: desktopv1.KeyAction_KIND_PRESS, Key: "A"}}}
	command := sessions.DesktopCommand{GeometryRevision: "r1", Payload: testAction(t, action)}
	require.ErrorIs(t, b.Validate(context.Background(), command), sessionChanged)
	require.ErrorIs(t, b.Apply(context.Background(), command), sessionChanged)
	require.Zero(t, requests, "a changed user session must be rejected before portal use")
}

func TestSessionPathRejectsMalformedPortalObjectPaths(t *testing.T) {
	for _, value := range []dbus.Variant{
		dbus.MakeVariant("relative/session"),
		dbus.MakeVariant("/session//child"),
		dbus.MakeVariant("/session/child/é"),
	} {
		_, ok := sessionPath(value)
		require.False(t, ok)
	}
	path, ok := sessionPath(dbus.MakeVariant("/session/child"))
	require.True(t, ok)
	require.Equal(t, dbus.ObjectPath("/session/child"), path)
}

func TestRemoteDesktopRotatesApplicationGrant(t *testing.T) {
	grant := &RestoreGrant{}
	for _, step := range []struct{ prior, next string }{{"", "first"}, {"first", "second"}, {"second", ""}} {
		b := &Backend{restore: grant, requestFn: func(_ context.Context, iface, method string, args ...any) (map[string]dbus.Variant, error) {
			switch method {
			case "CreateSession":
				return map[string]dbus.Variant{"session_handle": dbus.MakeVariant("/session/1")}, nil
			case "SelectDevices":
				opts := args[1].(map[string]dbus.Variant)
				require.Equal(t, uint32(1), opts["persist_mode"].Value())
				if step.prior == "" {
					require.NotContains(t, opts, "restore_token")
				} else {
					require.Equal(t, step.prior, opts["restore_token"].Value())
				}
				require.Empty(t, grant.token)
			case "Start":
				if step.next != "" {
					return map[string]dbus.Variant{
						"restore_token": dbus.MakeVariant(step.next), "devices": dbus.MakeVariant(uint32(3)),
						"streams": dbus.MakeVariant([]struct {
							ID         uint32
							Properties map[string]dbus.Variant
						}{{1, map[string]dbus.Variant{"size": dbus.MakeVariant([]any{int32(8), int32(6)})}}}),
					}, nil
				}
			}
			return map[string]dbus.Variant{}, nil
		}}
		require.NoError(t, b.ensureRemoteDesktop(context.Background()))
		require.Equal(t, step.next, grant.token)
	}
}

func TestWaylandBrokenStreamImmediatelyInvalidatesInput(t *testing.T) {
	got := []string{}
	b := &Backend{session: "/session", screenSession: "/session", stream: 11, displayID: "test", logicalWidth: 8, logicalHeight: 6, started: true, inputAllowed: true, geometryStream: true, width: 8, height: 6, revision: "old", frames: &fixtureFrames{closed: true}, heldKeys: map[int32]bool{42: true}, sessionCheckFn: func(context.Context) error { return nil }, callFn: func(_ context.Context, name string, _ ...any) error { got = append(got, name); return nil }}
	_, err := b.Observe(t.Context())
	require.ErrorIs(t, err, ErrUnavailable)
	require.Equal(t, []string{"NotifyKeyboardKeysym", "Session.Close"}, got)
	require.Empty(t, b.revision)
	require.Empty(t, b.heldKeys)
	require.False(t, b.inputAllowed)
	require.True(t, b.NeedsSharing(true))
}
