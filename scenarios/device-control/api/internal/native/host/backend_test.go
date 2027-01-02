package host

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/targetmodel"
	"github.com/vrooli/platform-go/desktopowner"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appdata"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
	"google.golang.org/protobuf/encoding/protojson"
	_ "modernc.org/sqlite"
)

func framePNG(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, png.Encode(&out, image.NewRGBA(image.Rect(0, 0, 4, 5))))
	return out.Bytes()
}

func darwinFixture(t *testing.T) (*Backend, *desktopDisplay) {
	t.Helper()
	v := &desktopDisplay{user: "fixture", width: 64, height: 48, screen: true, input: true, id: 7}
	b := newBackendForPlatform("darwin", func(_ context.Context, name string, args ...string) ([]byte, error) {
		if !strings.HasSuffix(name, "ffmpeg") {
			t.Fatalf("unexpected readiness or session command %q", name)
		}
		return []byte(" V....D libvpx               libvpx VP8 (codec vp8)\n"), nil
	}, func(context.Context, string, ...string) error { return nil })
	b.lookPath = func(binary string) (string, error) { return "/fixture/" + binary, nil }
	b.displayFacts = func(context.Context) (desktopDisplay, error) { return *v, nil }
	b.nativeCapture = func(context.Context) (*image.RGBA, error) {
		t.Fatal("unexpected pixel capture")
		return nil, ErrUnavailable
	}
	t.Cleanup(func() { require.NoError(t, b.Close()) })
	return b, v
}

func TestDarwinVideoAndJPEGRequireExactAdmittedDisplay(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg required")
	}
	b, v := darwinFixture(t)
	ready, err := b.Probe(t.Context())
	require.NoError(t, err)
	require.NotEmpty(t, ready.GeometryRevision)
	input := image.NewRGBA(image.Rect(0, 0, v.width, v.height))
	b.nativeCapture = func(context.Context) (*image.RGBA, error) { return input, nil }
	for run := 0; run < 2; run++ {
		for i := 0; i < 3; i++ {
			picture, _, err := b.CaptureVP8(t.Context(), ready.GeometryRevision)
			require.NoError(t, err)
			require.NotEmpty(t, picture)
			require.LessOrEqual(t, len(picture), maxCaptureBytes)
		}
		b.ResetVideo()
	}
	picture, err := b.CaptureJPEG(t.Context(), ready.GeometryRevision, 90<<10)
	require.NoError(t, err)
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(picture))
	require.NoError(t, err)
	require.Equal(t, v.width, cfg.Width)
	require.Equal(t, v.height, cfg.Height)
	b.nativeCapture = func(context.Context) (*image.RGBA, error) {
		t.Fatal("stale capture touched pixels")
		return nil, ErrUnavailable
	}
	v.id++ // Same logical "main" display and dimensions, different monitor.
	next, err := b.Probe(t.Context())
	require.NoError(t, err)
	require.NotEqual(t, ready.GeometryRevision, next.GeometryRevision)
	picture, err = b.CaptureJPEG(t.Context(), ready.GeometryRevision, 90<<10)
	require.ErrorIs(t, err, ErrUnavailable)
	require.Empty(t, picture)
	_, _, err = b.CaptureVP8(t.Context(), ready.GeometryRevision)
	require.ErrorIs(t, err, ErrUnavailable)
	require.ErrorIs(t, b.Apply(t.Context(), sessions.DesktopCommand{GeometryRevision: ready.GeometryRevision}), ErrUnavailable)
}

func TestDarwinRevocationDuringCaptureDiscardsFrame(t *testing.T) {
	b, v := darwinFixture(t)
	ready, err := b.Probe(t.Context())
	require.NoError(t, err)
	input := image.NewRGBA(image.Rect(0, 0, v.width, v.height))
	b.nativeCapture = func(context.Context) (*image.RGBA, error) { v.screen = false; return input, nil }
	picture, err := b.CaptureJPEG(t.Context(), ready.GeometryRevision, 90<<10)
	require.ErrorIs(t, err, ErrUnavailable)
	require.Empty(t, picture)
	_, err = b.ReadClipboard(t.Context())
	require.ErrorIs(t, err, ErrUnavailable)
}

func actionPayload(t *testing.T, action *desktopv1.Action) []byte {
	t.Helper()
	payload, err := protojson.Marshal(action)
	require.NoError(t, err)
	return payload
}

func quartzFixture(t *testing.T, events *[]quartzEvent) *Backend {
	b := newBackendForPlatform("darwin", nil, nil)
	b.nativeCapture = func(context.Context) (*image.RGBA, error) { return image.NewRGBA(image.Rect(0, 0, 4, 5)), nil }
	b.quartz = func(e quartzEvent) error { *events = append(*events, e); return nil }
	return b
}

func TestDarwinBackendCapturesAndAppliesPointerInBoundUserSession(t *testing.T) {
	var events []quartzEvent
	b := quartzFixture(t, &events)
	snapshot, err := b.Observe(context.Background())
	require.NoError(t, err)
	require.Equal(t, 4, snapshot.Image.Bounds().Dx())
	require.Equal(t, 5, snapshot.Image.Bounds().Dy())
	require.Equal(t, "main", snapshot.DisplayID)
	payload := actionPayload(t, &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_CLICK, DisplayId: snapshot.DisplayID, X: 1, Y: 2, Button: desktopv1.PointerAction_BUTTON_PRIMARY}}})
	command := sessions.DesktopCommand{GeometryRevision: snapshot.GeometryRevision, Payload: payload}
	require.NoError(t, b.Validate(context.Background(), command))
	require.NoError(t, b.Apply(context.Background(), command))
	require.Len(t, events, 2)
	require.Equal(t, desktopv1.PointerAction_KIND_DOWN, events[0].pointer.Kind)
	require.Equal(t, desktopv1.PointerAction_KIND_UP, events[1].pointer.Kind)
}

func TestDarwinVP8RejectsAnUnselectedDisplay(t *testing.T) {
	b := newBackendForPlatform("darwin", func(context.Context, string, ...string) ([]byte, error) {
		t.Fatal("capture must not run for an unselected display")
		return nil, nil
	}, func(context.Context, string, ...string) error { return nil })
	b.display = "secondary"
	_, _, err := b.CaptureVP8(context.Background(), "revision")
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestDarwinBackendUsesOnlyScreenCaptureKit(t *testing.T) {
	frame := image.NewRGBA(image.Rect(0, 0, 4, 5))
	commandCalled := false
	b := newBackendForPlatform("darwin", func(context.Context, string, ...string) ([]byte, error) {
		commandCalled = true
		return nil, errors.New("compatibility capture must not be selected")
	}, func(context.Context, string, ...string) error { return nil })
	b.nativeCapture = func(context.Context) (*image.RGBA, error) { return frame, nil }

	snapshot, err := b.Observe(context.Background())
	require.NoError(t, err)
	require.Equal(t, 4, snapshot.Image.Bounds().Dx())
	require.False(t, commandCalled, "ScreenCaptureKit should not shell out")
}

func TestDarwinBackendDoesNotFallbackWhenScreenCaptureKitUnavailable(t *testing.T) {
	pngData := framePNG(t)
	commandCalled := false
	b := newBackendForPlatform("darwin", func(_ context.Context, name string, args ...string) ([]byte, error) {
		commandCalled = true
		return pngData, nil
	}, func(context.Context, string, ...string) error { return nil })
	b.nativeCapture = func(context.Context) (*image.RGBA, error) { return nil, errors.New("ScreenCaptureKit unavailable") }

	_, err := b.Observe(context.Background())
	require.ErrorContains(t, err, "ScreenCaptureKit unavailable")
	require.False(t, commandCalled, "native capture failure must not switch capture authorities")
}

func TestWindowsBackendDecodesBoundedCaptureAndAppliesKey(t *testing.T) {
	pngData := base64.StdEncoding.EncodeToString(framePNG(t))
	var calls [][]string
	b := newBackendForPlatform("windows", func(_ context.Context, name string, args ...string) ([]byte, error) {
		require.Equal(t, "powershell.exe", name)
		return []byte(pngData), nil
	}, func(_ context.Context, name string, args ...string) error {
		calls = append(calls, append([]string{name}, args...))
		return nil
	})
	snapshot, err := b.Observe(context.Background())
	require.NoError(t, err)
	payload := actionPayload(t, &desktopv1.Action{Action: &desktopv1.Action_Key{Key: &desktopv1.KeyAction{Kind: desktopv1.KeyAction_KIND_PRESS, Key: "Tab"}}})
	command := sessions.DesktopCommand{GeometryRevision: snapshot.GeometryRevision, Payload: payload}
	require.NoError(t, b.Validate(context.Background(), command))
	require.NoError(t, b.Apply(context.Background(), command))
	require.Equal(t, "powershell.exe", calls[0][0])
	require.Len(t, calls, 2)
	require.Contains(t, calls[0][len(calls[0])-1], "keybd_event([byte]0x09,")
}

func TestWindowsHeldKeyIsReleasedAndDuplicateDownIsIdempotent(t *testing.T) {
	pngData := base64.StdEncoding.EncodeToString(framePNG(t))
	var calls [][]string
	b := newBackendForPlatform("windows", func(context.Context, string, ...string) ([]byte, error) {
		return []byte(pngData), nil
	}, func(_ context.Context, name string, args ...string) error {
		calls = append(calls, append([]string{name}, args...))
		return nil
	})
	snapshot, err := b.Observe(context.Background())
	require.NoError(t, err)
	command := sessions.DesktopCommand{GeometryRevision: snapshot.GeometryRevision, Payload: actionPayload(t, &desktopv1.Action{Action: &desktopv1.Action_Key{Key: &desktopv1.KeyAction{Kind: desktopv1.KeyAction_KIND_DOWN, Key: "ShiftLeft"}}})}
	require.NoError(t, b.Validate(context.Background(), command))
	require.NoError(t, b.Apply(context.Background(), command))
	require.NoError(t, b.Validate(context.Background(), command))
	require.NoError(t, b.Apply(context.Background(), command))
	require.True(t, b.heldKeys[0xa0])
	require.Len(t, calls, 1, "duplicate DOWN must not send a second native effect")
	require.NoError(t, b.ReleaseHeld(context.Background()))
	require.Empty(t, b.heldKeys)
	require.Len(t, calls, 2)
	require.Contains(t, calls[0][len(calls[0])-1], "keybd_event")
	require.Contains(t, calls[1][len(calls[1])-1], "0x0002")
}

func TestMacOSHeldKeyUsesQuartzRelease(t *testing.T) {
	var events []quartzEvent
	b := quartzFixture(t, &events)
	snapshot, err := b.Observe(context.Background())
	require.NoError(t, err)
	command := sessions.DesktopCommand{GeometryRevision: snapshot.GeometryRevision, Payload: actionPayload(t, &desktopv1.Action{Action: &desktopv1.Action_Key{Key: &desktopv1.KeyAction{Kind: desktopv1.KeyAction_KIND_DOWN, Key: "ShiftLeft"}}})}
	require.NoError(t, b.Apply(context.Background(), command))
	require.NoError(t, b.ReleaseHeld(context.Background()))
	require.Empty(t, b.heldKeys)
	require.Equal(t, []quartzEvent{
		{code: 56, down: true, flags: 1 << 17},
		{code: 56, released: 1 << 17},
	}, events)
}

func TestMacOSVirtualKeysPreserveHeldCommandAndSendNamedControls(t *testing.T) {
	var events []quartzEvent
	b := quartzFixture(t, &events)
	ctx := context.Background()
	snapshot, err := b.Observe(ctx)
	require.NoError(t, err)
	send := func(kind desktopv1.KeyAction_Kind, key string) {
		action := &desktopv1.Action{Action: &desktopv1.Action_Key{Key: &desktopv1.KeyAction{Kind: kind, Key: key}}}
		require.NoError(t, b.Apply(ctx, sessions.DesktopCommand{GeometryRevision: snapshot.GeometryRevision, Payload: actionPayload(t, action)}))
	}
	send(desktopv1.KeyAction_KIND_DOWN, "MetaLeft")
	send(desktopv1.KeyAction_KIND_PRESS, "v")
	send(desktopv1.KeyAction_KIND_UP, "MetaLeft")
	send(desktopv1.KeyAction_KIND_PRESS, "Tab")
	send(desktopv1.KeyAction_KIND_DOWN, "a")
	send(desktopv1.KeyAction_KIND_DOWN, "a") // native keycode zero remains held
	send(desktopv1.KeyAction_KIND_UP, "a")
	require.Equal(t, []quartzEvent{
		{code: 55, down: true, flags: 1 << 20}, {code: 9, down: true, flags: 1 << 20}, {code: 9, flags: 1 << 20},
		{code: 55, released: 1 << 20}, {code: 48, down: true}, {code: 48}, {code: 0, down: true}, {code: 0},
	}, events)
	require.Empty(t, b.heldKeys)
}

func TestWindowsHeldPointerIsReleasedWithoutMovingCursor(t *testing.T) {
	pngData := base64.StdEncoding.EncodeToString(framePNG(t))
	var calls [][]string
	b := newBackendForPlatform("windows", func(context.Context, string, ...string) ([]byte, error) { return []byte(pngData), nil }, func(_ context.Context, name string, args ...string) error {
		calls = append(calls, append([]string{name}, args...))
		return nil
	})
	snapshot, err := b.Observe(context.Background())
	require.NoError(t, err)
	action := &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_DOWN, DisplayId: snapshot.DisplayID, X: 1, Y: 2, Button: desktopv1.PointerAction_BUTTON_PRIMARY}}}
	command := sessions.DesktopCommand{GeometryRevision: snapshot.GeometryRevision, Payload: actionPayload(t, action)}
	require.NoError(t, b.Apply(context.Background(), command))
	require.True(t, b.heldButtons[desktopv1.PointerAction_BUTTON_PRIMARY])
	require.NoError(t, b.ReleaseHeld(context.Background()))
	require.Empty(t, b.heldButtons)
	require.Len(t, calls, 2)
	require.Contains(t, calls[0][len(calls[0])-1], "SetCursorPos(($v.Left + 1),($v.Top + 2))")
	require.NotContains(t, calls[1][len(calls[1])-1], "SetCursorPos")
	require.Contains(t, calls[1][len(calls[1])-1], "0x0004")
}

func TestMacOSHeldPointerUsesQuartzAndReleasesAtCurrentLocation(t *testing.T) {
	var events []quartzEvent
	b := quartzFixture(t, &events)
	snapshot, err := b.Observe(context.Background())
	require.NoError(t, err)
	action := &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_DOWN, DisplayId: snapshot.DisplayID, X: 1, Y: 2, Button: desktopv1.PointerAction_BUTTON_PRIMARY}}}
	command := sessions.DesktopCommand{GeometryRevision: snapshot.GeometryRevision, Payload: actionPayload(t, action)}
	require.NoError(t, b.Apply(context.Background(), command))
	require.True(t, b.heldButtons[desktopv1.PointerAction_BUTTON_PRIMARY])
	require.NoError(t, b.ReleaseHeld(context.Background()))
	require.Empty(t, b.heldButtons)
	require.Len(t, events, 2)
	require.Equal(t, desktopv1.PointerAction_KIND_DOWN, events[0].pointer.Kind)
	require.Equal(t, desktopv1.PointerAction_KIND_UP, events[1].pointer.Kind)
	require.True(t, events[1].releaseHere)
}

func TestWindowsBackendAppliesWheelWithBoundedNativeDeltas(t *testing.T) {
	pngData := base64.StdEncoding.EncodeToString(framePNG(t))
	var calls [][]string
	b := newBackendForPlatform("windows", func(_ context.Context, name string, args ...string) ([]byte, error) {
		return []byte(pngData), nil
	}, func(_ context.Context, name string, args ...string) error {
		calls = append(calls, append([]string{name}, args...))
		return nil
	})
	snapshot, err := b.Observe(context.Background())
	require.NoError(t, err)
	action := &desktopv1.Action{Action: &desktopv1.Action_Wheel{Wheel: &desktopv1.WheelAction{
		DisplayId: snapshot.DisplayID, X: 1, Y: 2, VerticalTicks: 2, HorizontalTicks: -1,
	}}}
	command := sessions.DesktopCommand{GeometryRevision: snapshot.GeometryRevision, Payload: actionPayload(t, action)}
	require.NoError(t, b.Validate(context.Background(), command))
	require.NoError(t, b.Apply(context.Background(), command))
	require.Len(t, calls, 1)
	require.Contains(t, calls[0][len(calls[0])-1], "0x0800")
	require.Contains(t, calls[0][len(calls[0])-1], "0x1000")
}

func TestDarwinBackendAppliesWheelDirections(t *testing.T) {
	var events []quartzEvent
	b := quartzFixture(t, &events)
	snapshot, err := b.Observe(context.Background())
	require.NoError(t, err)
	action := &desktopv1.Action{Action: &desktopv1.Action_Wheel{Wheel: &desktopv1.WheelAction{
		DisplayId: snapshot.DisplayID, X: 1, Y: 2, VerticalTicks: -1, HorizontalTicks: 1,
	}}}
	command := sessions.DesktopCommand{GeometryRevision: snapshot.GeometryRevision, Payload: actionPayload(t, action)}
	require.NoError(t, b.Apply(context.Background(), command))
	require.Len(t, events, 1)
	require.Equal(t, action.GetWheel(), events[0].wheel)
}

func TestBackendRejectsStaleGeometryAndInvalidCapture(t *testing.T) {
	b := newBackendForPlatform("darwin", nil, nil)
	b.nativeCapture = func(context.Context) (*image.RGBA, error) { return &image.RGBA{}, nil }
	_, err := b.Observe(context.Background())
	require.Error(t, err)
	require.Error(t, b.Validate(context.Background(), sessions.DesktopCommand{GeometryRevision: "stale", Payload: []byte(`{"key":{"key":"A"}}`)}))
}

func TestDarwinCaptureFailureSurfacesPermissionEvidence(t *testing.T) {
	b := newBackendForPlatform("darwin", nil, nil)
	b.nativeCapture = func(context.Context) (*image.RGBA, error) { return nil, ErrPermissionDenied }
	_, err := b.Observe(context.Background())
	require.Error(t, err)
	require.ErrorIs(t, err, ErrPermissionDenied)
}

func TestDarwinEmptyCaptureDoesNotInferPermissionDenial(t *testing.T) {
	b := newBackendForPlatform("darwin", nil, nil)
	_, err := b.Observe(t.Context())
	require.ErrorIs(t, err, ErrNativeBuild)
	b.nativeCapture = func(context.Context) (*image.RGBA, error) { return nil, nil }
	_, err = b.Observe(t.Context())
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestDarwinProbeChecksPermissionsWithoutScreenOrClipboard(t *testing.T) {
	b, v := darwinFixture(t)
	v.screen = false
	ready, err := b.Probe(t.Context())
	require.NoError(t, err)
	require.Equal(t, "screen_recording_required", ready.PermissionCode)
	v.screen, v.input = true, false
	ready, err = b.Probe(t.Context())
	require.NoError(t, err)
	require.Equal(t, "accessibility_required", ready.PermissionCode)
	v.input = true
	ready, err = b.Probe(t.Context())
	require.NoError(t, err)
	require.Equal(t, "main", ready.DisplayID)
	require.True(t, ready.ClipboardAllowed)
	require.True(t, ready.VP8EncoderAvailable)
	require.NotEmpty(t, ready.GeometryRevision)
	v.user = ""
	ready, err = b.Probe(t.Context())
	require.NoError(t, err)
	require.Equal(t, NativeProbe{PermissionCode: "mac_session_unverified"}, ready)
	require.ErrorIs(t, b.CheckSession(t.Context()), ErrUnavailable)
}

func TestDarwinProbeRejectsVP9ForWebRTCButRetainsJPEG(t *testing.T) {
	b, _ := darwinFixture(t)
	b.command = func(context.Context, string, ...string) ([]byte, error) {
		return []byte(" V....D libvpx-vp9 libvpx VP9 (codec vp9)\n"), nil
	}
	ready, err := b.Probe(t.Context())
	require.NoError(t, err)
	require.Empty(t, ready.PermissionCode)
	require.False(t, ready.VP8EncoderAvailable)
	require.NotEmpty(t, ready.GeometryRevision)
}

func TestDarwinProbeRetainsJPEGWhenVP8IsUnavailable(t *testing.T) {
	b, _ := darwinFixture(t)
	b.lookPath = func(string) (string, error) { return "", errors.New("ffmpeg missing") }
	ready, err := b.Probe(t.Context())
	require.NoError(t, err)
	require.Empty(t, ready.PermissionCode)
	require.False(t, ready.VP8EncoderAvailable)
	require.NotEmpty(t, ready.GeometryRevision)
	require.False(t, ready.VP8EncoderAvailable)
}

func TestAcceptanceNAT04MacOSRevokeDoesNotReuseStaleCapture(t *testing.T) {
	frame := image.NewRGBA(image.Rect(0, 0, 4, 5))
	active := true
	b := newBackendForPlatform("darwin", nil, nil)
	b.nativeCapture = func(context.Context) (*image.RGBA, error) {
		if !active {
			return nil, ErrPermissionDenied
		}
		return frame, nil
	}
	first, err := b.Observe(context.Background())
	require.NoError(t, err)
	require.NotNil(t, first.Image)
	active = false
	second, err := b.Observe(context.Background())
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.Nil(t, second.Image, "a revoked grant must not return the previous image")
}

func TestBackendRefusesSemanticTextWithoutAnAccessibilityAdapter(t *testing.T) {
	pngData := framePNG(t)
	b := newBackendForPlatform("windows", func(context.Context, string, ...string) ([]byte, error) {
		return []byte(base64.StdEncoding.EncodeToString(pngData)), nil
	}, func(context.Context, string, ...string) error { return nil })
	snapshot, err := b.Observe(context.Background())
	require.NoError(t, err)
	payload := actionPayload(t, &desktopv1.Action{Action: &desktopv1.Action_Text{Text: &desktopv1.TextAction{Text: "hello", ElementId: "element", ObservationRevision: "observation"}}})
	require.Error(t, b.Validate(context.Background(), sessions.DesktopCommand{GeometryRevision: snapshot.GeometryRevision, Payload: payload}))
}

func TestBackendBoundsPointerWheelAndCaptureOutput(t *testing.T) {
	var output boundedOutput
	_, err := output.Write(make([]byte, maxCaptureBytes+1))
	require.Error(t, err)
	b := quartzFixture(t, new([]quartzEvent))
	snapshot, err := b.Observe(context.Background())
	require.NoError(t, err)
	invalid := []*desktopv1.Action{
		{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_CLICK, DisplayId: snapshot.DisplayID, X: 1, Y: 1}}},
		{Action: &desktopv1.Action_Wheel{Wheel: &desktopv1.WheelAction{DisplayId: snapshot.DisplayID, X: 1, Y: 1, VerticalTicks: 21}}},
	}
	for _, action := range invalid {
		require.Error(t, b.Validate(context.Background(), sessions.DesktopCommand{GeometryRevision: snapshot.GeometryRevision, Payload: actionPayload(t, action)}))
	}
}

func TestSessionMonitorRejectsWrongWindowsSession(t *testing.T) {
	b := newBackendForPlatform("windows", func(_ context.Context, name string, args ...string) ([]byte, error) {
		require.Equal(t, "powershell.exe", name)
		return []byte("7\n"), nil
	}, func(context.Context, string, ...string) error { return nil })
	b.session = "8"
	require.Error(t, b.CheckSession(context.Background()))
	b.session = "7"
	require.NoError(t, b.CheckSession(context.Background()))
}

func TestSessionBoundObserveRechecksWindowsSessionAroundCapture(t *testing.T) {
	pngData := base64.StdEncoding.EncodeToString(framePNG(t))
	checks := 0
	b := newBackendForPlatform("windows", func(_ context.Context, name string, args ...string) ([]byte, error) {
		require.Equal(t, "powershell.exe", name)
		script := args[len(args)-1]
		if strings.Contains(script, "GetCurrentProcess().SessionId") {
			checks++
			return []byte("7\n"), nil
		}
		require.Contains(t, script, "SystemInformation")
		return []byte(pngData), nil
	}, func(context.Context, string, ...string) error { return nil })
	b.session = "7"
	_, err := b.Observe(context.Background())
	require.NoError(t, err)
	require.Equal(t, 2, checks, "a session-bound capture must be bracketed by identity checks")
}

func TestWindowsUIAutomationEnumeratesResolvesAndSetsText(t *testing.T) {
	pngData := base64.StdEncoding.EncodeToString(framePNG(t))
	var commands [][]string
	command := func(_ context.Context, name string, args ...string) ([]byte, error) {
		commands = append(commands, append([]string{name}, args...))
		script := args[len(args)-1]
		switch {
		case strings.Contains(script, "GetCurrentProcess().SessionId"):
			return []byte("7\n"), nil
		case strings.Contains(script, "SystemInformation"):
			return []byte(pngData), nil
		case strings.Contains(script, "parent_index"):
			return []byte(`[ {"name":"Editor","runtime_id":"1,2","editable":false,"value":"","parent_index":-1,"window_index":0}, {"name":"Title","runtime_id":"1,3","editable":true,"value":"before","parent_index":0,"window_index":0} ]`), nil
		case strings.Contains(script, "$window.FindFirst") && strings.Contains(script, "ValuePattern") && strings.Contains(script, "ConvertTo-Json"):
			return []byte(`"before"`), nil
		case strings.Contains(script, "SetValue"):
			return nil, nil
		case strings.Contains(script, "process_id"):
			return []byte(`{"name":"Editor","runtime_id":"1,2","process_id":42}`), nil
		default:
			t.Fatalf("unexpected UI Automation command: %s", script)
			return nil, errors.New("unexpected UI Automation command")
		}
	}
	var runs [][]string
	b := newBackendForPlatform("windows", command, nil)
	b.input = func(_ context.Context, args []string, value string) error {
		runs = append(runs, args)
		require.NotContains(t, strings.Join(args, " "), "after")
		require.Contains(t, value, "after")
		return nil
	}
	catalog, err := b.Applications(context.Background(), "session-1")
	require.NoError(t, err)
	require.Len(t, catalog.Applications, 1)
	snapshot, err := b.ObserveApplication(context.Background(), catalog.Applications[0].ID, catalog.Revision, "session-1")
	require.NoError(t, err)
	require.NotNil(t, snapshot.Semantic)
	require.Len(t, snapshot.Semantic.Elements, 2)
	windowID := snapshot.Semantic.Elements[0].ID
	resolution, err := b.Resolve(context.Background(), sessions.DesktopSelector{Revision: snapshot.Semantic.Revision, WindowID: windowID, Name: "Title", EditableOnly: true}, "session-1")
	require.NoError(t, err)
	require.Equal(t, "unique", resolution.Disposition)
	require.Len(t, resolution.ElementIDs, 1)
	textAction := &desktopv1.Action{Action: &desktopv1.Action_Text{Text: &desktopv1.TextAction{Text: "after", ElementId: resolution.ElementIDs[0], ObservationRevision: snapshot.Semantic.Revision}}}
	lease := sessions.DesktopLease{Ref: targetmodel.SessionRef{SessionID: "session-1"}}
	commandPayload := sessions.DesktopCommand{Lease: lease, GeometryRevision: snapshot.GeometryRevision, Payload: actionPayload(t, textAction)}
	require.NoError(t, b.Validate(context.Background(), commandPayload))
	require.NoError(t, b.Apply(context.Background(), commandPayload))
	require.Len(t, runs, 1)
	require.Contains(t, runs[0][len(runs[0])-1], "SetValue")
	require.NotEmpty(t, commands)
}

func TestWindowsApplicationsReportFocusGeometryAndMinimized(t *testing.T) {
	command := func(_ context.Context, name string, args ...string) ([]byte, error) {
		script := args[len(args)-1]
		switch {
		case strings.Contains(script, "GetCurrentProcess().SessionId"):
			return []byte("7\n"), nil
		case strings.Contains(script, "GetForegroundWindow"):
			return []byte(`[{"name":"Browser","runtime_id":"1,2","process_id":42,"focused":true,"minimized":false,"x":10,"y":20,"width":800,"height":600},{"name":"Other","runtime_id":"1,3","process_id":43,"focused":false,"minimized":true,"x":0,"y":0,"width":0,"height":0}]`), nil
		default:
			t.Fatalf("unexpected applications command: %s", script)
			return nil, errors.New("unexpected applications command")
		}
	}
	b := newBackendForPlatform("windows", command, nil)
	catalog, err := b.Applications(context.Background(), "session-1")
	require.NoError(t, err)
	require.Len(t, catalog.Applications, 2)
	first := catalog.Applications[0]
	require.NotNil(t, first.Focused)
	require.True(t, *first.Focused)
	require.NotNil(t, first.Minimized)
	require.False(t, *first.Minimized)
	require.NotNil(t, first.Bounds)
	require.Equal(t, int32(10), first.Bounds.X)
	require.Equal(t, uint32(600), first.Bounds.Height)
	second := catalog.Applications[1]
	require.NotNil(t, second.Minimized)
	require.True(t, *second.Minimized)
	require.Nil(t, second.Bounds, "a zero-sized window is unknown, not a real bound")
}

func TestMacOSApplicationsResolveDeclaredStorageForKnownApp(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "Library", "Application Support", "Google", "Chrome")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	dbPath := filepath.Join(dir, "History")
	sqlDB, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	_, err = sqlDB.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO items(name) VALUES ('alpha'), ('beta');`)
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())
	command := func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name == "osascript" && strings.Contains(args[len(args)-1], "applicationProcesses") {
			return []byte(`[{"name":"Google Chrome","runtime_id":"pid:42","process_id":42,"focused":true}]`), nil
		}
		return nil, errors.New("unexpected macOS applications command")
	}
	b := newBackendForPlatform("darwin", command, func(context.Context, string, ...string) error { return nil })
	b.displayFacts = func(context.Context) (desktopDisplay, error) {
		return desktopDisplay{user: "fixture", id: 7, width: 4, height: 5, screen: true, input: true}, nil
	}
	catalog, err := b.Applications(context.Background(), "lease-mac")
	require.NoError(t, err)
	require.Len(t, catalog.Applications, 1)
	require.Equal(t, []string{dir}, catalog.Applications[0].DataDirs)
	listing, err := b.AppData(context.Background(), catalog.Applications[0].ID, catalog.Revision, "", "lease-mac", 0)
	require.NoError(t, err)
	require.Len(t, listing.Entries, 1)
	require.Equal(t, "History", listing.Entries[0].Name)
	require.True(t, listing.Entries[0].SQLite)
	read, err := b.AppDataRead(context.Background(), catalog.Applications[0].ID, catalog.Revision, "History", "lease-mac", 16)
	require.NoError(t, err)
	require.Equal(t, []byte("SQLite format 3\x00"), read.Data)
	require.True(t, read.Truncated)
	query, err := b.AppDataQuery(context.Background(), catalog.Applications[0].ID, catalog.Revision, "History", "SELECT name FROM items ORDER BY id", "lease-mac", 10, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"alpha"}, {"beta"}}, query.Rows)
	one := int64(1)
	outcome, err := b.AppDataWrite(context.Background(), catalog.Applications[0].ID, catalog.Revision, "History", appdata.WriteSpec{
		Statement: "UPDATE items SET name = 'written' WHERE id = 1", ExpectedChanges: &one,
	}, "lease-mac")
	require.NoError(t, err)
	require.True(t, outcome.Verified)
	require.Equal(t, dbPath, outcome.Path)
	require.FileExists(t, outcome.BackupPath)
	require.NotZero(t, outcome.BackupBytes)
	require.Len(t, outcome.SnapshotSHA256, 64)
	require.Len(t, outcome.BackupSHA256, 64)
	require.Len(t, outcome.WrittenSHA256, 64)
	require.Equal(t, uint64(appdata.DefaultSQLiteSnapshotBytes), outcome.SnapshotLimitBytes)
	_, err = b.AppDataWrite(context.Background(), catalog.Applications[0].ID, catalog.Revision, "History", appdata.WriteSpec{Statement: "DELETE FROM items"}, "other-lease")
	require.Error(t, err)
	outcome, err = b.AppDataWrite(context.Background(), catalog.Applications[0].ID, catalog.Revision, "History", appdata.WriteSpec{
		Statements: []string{"CREATE TABLE audit (id INTEGER PRIMARY KEY)", "INSERT INTO audit (id) VALUES (1)"},
	}, "lease-mac")
	require.NoError(t, err)
	require.True(t, outcome.Verified)
	query, err = b.AppDataQuery(context.Background(), catalog.Applications[0].ID, catalog.Revision, "History", "SELECT id FROM audit", "lease-mac", 10, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(1)}}, query.Rows)
	chunk, err := b.AppDataExport(context.Background(), catalog.Applications[0].ID, catalog.Revision, "History", 0, 8, "lease-mac")
	require.NoError(t, err)
	require.Equal(t, []byte("SQLite f"), chunk.Data)
	require.Equal(t, uint64(8), chunk.NextOffset)
	require.False(t, chunk.EOF)
	require.Len(t, chunk.SHA256, 64)
	_, err = b.AppDataExport(context.Background(), catalog.Applications[0].ID, catalog.Revision, "History", 1<<62, 8, "lease-mac")
	require.Error(t, err)
	_, err = b.AppDataExport(context.Background(), catalog.Applications[0].ID, catalog.Revision, "History", 0, 8, "other-lease")
	require.Error(t, err)
}

func TestApplicationWindowFactsCommandsDeclareWhatTheyRead(t *testing.T) {
	windows := windowsApplicationsCommand()
	windowsScript := windows[len(windows)-1]
	for _, want := range []string{"GetForegroundWindow", "WindowVisualState", "NativeWindowHandle", "width", "height"} {
		require.Contains(t, windowsScript, want)
	}
	mac := macOSApplicationsCommand()
	macScript := mac[len(mac)-1]
	for _, want := range []string{"frontmost()", "AXMinimized", "position()", "size()", "width", "height"} {
		require.Contains(t, macScript, want)
	}
}

func TestAcceptanceNAT03WindowsSemanticInvoke(t *testing.T) {
	pngData := base64.StdEncoding.EncodeToString(framePNG(t))
	var runs [][]string
	command := func(_ context.Context, name string, args ...string) ([]byte, error) {
		script := args[len(args)-1]
		switch {
		case strings.Contains(script, "GetCurrentProcess().SessionId"):
			return []byte("7\n"), nil
		case strings.Contains(script, "SystemInformation"):
			return []byte(pngData), nil
		case strings.Contains(script, "parent_index"):
			return []byte(`[{"name":"Editor","runtime_id":"1,2","editable":false,"value":"","parent_index":-1,"window_index":0},{"name":"Save","runtime_id":"1,3","editable":false,"value":"","parent_index":0,"window_index":0}]`), nil
		case strings.Contains(script, "process_id"):
			return []byte(`{"name":"Editor","runtime_id":"1,2","process_id":42}`), nil
		default:
			t.Fatalf("unexpected changing-text UI Automation command: %s", script)
			return nil, errors.New("unexpected UI Automation command")
		}
	}
	b := newBackendForPlatform("windows", command, func(_ context.Context, name string, args ...string) error {
		runs = append(runs, append([]string{name}, args...))
		return nil
	})
	catalog, err := b.Applications(context.Background(), "session-1")
	require.NoError(t, err)
	snapshot, err := b.ObserveApplication(context.Background(), catalog.Applications[0].ID, catalog.Revision, "session-1")
	require.NoError(t, err)
	action := &desktopv1.Action{Action: &desktopv1.Action_Invoke{Invoke: &desktopv1.InvokeAction{ElementId: snapshot.Semantic.Elements[1].ID, ObservationRevision: snapshot.Semantic.Revision}}}
	commandPayload := sessions.DesktopCommand{Lease: sessions.DesktopLease{Ref: targetmodel.SessionRef{SessionID: "session-1"}}, GeometryRevision: snapshot.GeometryRevision, Payload: actionPayload(t, action)}
	require.NoError(t, b.Validate(context.Background(), commandPayload))
	require.NoError(t, b.Apply(context.Background(), commandPayload))
	require.Len(t, runs, 1)
	require.Contains(t, runs[0][len(runs[0])-1], "InvokePattern")
}

func TestSemanticInvokeRefusesReplacementProcess(t *testing.T) {
	pngData := base64.StdEncoding.EncodeToString(framePNG(t))
	processChecks := 0
	runs := 0
	command := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		script := args[len(args)-1]
		switch {
		case strings.Contains(script, "SystemInformation"):
			return []byte(pngData), nil
		case strings.Contains(script, "parent_index"):
			return []byte(`[{"name":"Editor","runtime_id":"1,2","editable":false,"value":"","parent_index":-1,"window_index":0},{"name":"Export","runtime_id":"1,3","editable":false,"value":"","parent_index":0,"window_index":0}]`), nil
		case strings.Contains(script, "GetCurrentProcess().SessionId"):
			return []byte("7\n"), nil
		case strings.Contains(script, "process_id"):
			processChecks++
			if processChecks == 1 {
				return []byte(`{"name":"Editor","runtime_id":"1,2","process_id":42}`), nil
			}
			return []byte(`[]`), nil
		default:
			t.Fatalf("unexpected changing-text UI Automation command: %s", script)
			return nil, errors.New("unexpected UI Automation command")
		}
	}
	b := newBackendForPlatform("windows", command, func(context.Context, string, ...string) error { runs++; return nil })
	catalog, err := b.Applications(context.Background(), "session-1")
	require.NoError(t, err)
	snapshot, err := b.ObserveApplication(context.Background(), catalog.Applications[0].ID, catalog.Revision, "session-1")
	require.NoError(t, err)
	action := &desktopv1.Action{Action: &desktopv1.Action_Invoke{Invoke: &desktopv1.InvokeAction{ElementId: snapshot.Semantic.Elements[1].ID, ObservationRevision: snapshot.Semantic.Revision}}}
	payload := actionPayload(t, action)
	lease := sessions.DesktopLease{Ref: targetmodel.SessionRef{SessionID: "session-1"}}
	err = b.Apply(context.Background(), sessions.DesktopCommand{Lease: lease, GeometryRevision: snapshot.GeometryRevision, Payload: payload})
	require.ErrorIs(t, err, ErrUnavailable)
	require.Zero(t, runs, "a replacement process must be refused before invoking the cached element")
}

func TestSemanticTextRefusesValueChangeAfterValidation(t *testing.T) {
	pngData := base64.StdEncoding.EncodeToString(framePNG(t))
	reads := 0
	runs := 0
	command := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		script := args[len(args)-1]
		switch {
		case strings.Contains(script, "GetCurrentProcess().SessionId"):
			return []byte("7\n"), nil
		case strings.Contains(script, "SystemInformation"):
			return []byte(pngData), nil
		case strings.Contains(script, "parent_index"):
			return []byte(`[{"name":"Editor","runtime_id":"1,2","editable":false,"value":"","parent_index":-1,"window_index":0},{"name":"Title","runtime_id":"1,3","editable":true,"value":"before","parent_index":0,"window_index":0}]`), nil
		case strings.Contains(script, "ValuePattern") && strings.Contains(script, "ConvertTo-Json"):
			reads++
			if reads == 1 {
				return []byte(`"before"`), nil
			}
			return []byte(`"changed"`), nil
		case strings.Contains(script, "process_id"):
			return []byte(`{"name":"Editor","runtime_id":"1,2","process_id":42}`), nil
		default:
			return nil, errors.New("unexpected UI Automation command")
		}
	}
	b := newBackendForPlatform("windows", command, func(context.Context, string, ...string) error { runs++; return nil })
	snapshot, err := b.ObserveProcess(context.Background(), 42, "session-1")
	require.NoError(t, err)
	action := &desktopv1.Action{Action: &desktopv1.Action_Text{Text: &desktopv1.TextAction{Text: "after", ElementId: snapshot.Semantic.Elements[1].ID, ObservationRevision: snapshot.Semantic.Revision}}}
	err = b.Apply(context.Background(), sessions.DesktopCommand{Lease: sessions.DesktopLease{Ref: targetmodel.SessionRef{SessionID: "session-1"}}, GeometryRevision: snapshot.GeometryRevision, Payload: actionPayload(t, action)})
	require.ErrorIs(t, err, ErrUnavailable)
	require.Zero(t, runs, "a value change after validation must refuse the setter")
}

func TestWindowsActivationProbeAndWindowVerification(t *testing.T) {
	var runs [][]string
	b := newBackendForPlatform("windows", func(_ context.Context, name string, args ...string) ([]byte, error) {
		require.Equal(t, "powershell.exe", name)
		script := args[len(args)-1]
		switch {
		case strings.Contains(script, "active_window"):
			return []byte(`{"active_window":42,"process_id":7,"pointer_window":42,"pointer_x":10,"pointer_y":20,"x":1,"y":2,"width":800,"height":600}`), nil
		default:
			return nil, errors.New("unexpected activation command")
		}
	}, func(_ context.Context, name string, args ...string) error {
		runs = append(runs, append([]string{name}, args...))
		return nil
	})
	metadata, err := b.CaptureActivation(context.Background())
	require.NoError(t, err)
	require.Equal(t, uint64(42), metadata.ActiveWindow)
	require.Equal(t, uint32(7), metadata.ProcessID)
	require.Equal(t, uint32(800), metadata.SourceBounds.Width)
	require.NoError(t, b.VerifyWindowProcess(context.Background(), 99, 7))
	require.Len(t, runs, 1)
	require.Contains(t, runs[0][len(runs[0])-1], "window process mismatch")
}

func TestMacOSWindowVerificationRequiresFrontmostWindow(t *testing.T) {
	var script string
	b := newBackendForPlatform("darwin", func(context.Context, string, ...string) ([]byte, error) {
		return nil, errors.New("unexpected macOS command")
	}, func(_ context.Context, name string, args ...string) error {
		require.Equal(t, "osascript", name)
		script = args[len(args)-1]
		return nil
	})
	require.NoError(t, b.VerifyWindowProcess(context.Background(), 42, 42))
	require.Contains(t, script, "frontmost()!==true")
	require.Contains(t, script, "ws && ws.length>0")
}

func TestMacOSWindowVerificationRefusesNonFrontmostProcess(t *testing.T) {
	b := newBackendForPlatform("darwin", func(context.Context, string, ...string) ([]byte, error) {
		return nil, errors.New("unexpected macOS command")
	}, func(_ context.Context, name string, args ...string) error {
		require.Equal(t, "osascript", name)
		require.Contains(t, args[len(args)-1], "frontmost()!==true")
		return errors.New("frontmost window process unavailable")
	})
	require.ErrorIs(t, b.VerifyWindowProcess(context.Background(), 42, 42), ErrUnavailable)
}

func TestMacOSActivationProbeAndImageRemainBounded(t *testing.T) {
	frame := image.NewRGBA(image.Rect(0, 0, 4, 5))
	commands := 0
	b := newBackendForPlatform("darwin", func(_ context.Context, name string, args ...string) ([]byte, error) {
		commands++
		script := args[len(args)-1]
		if strings.Contains(script, "frontmost process unavailable") {
			return []byte(`{"active_window":42,"process_id":42,"pointer_window":42,"pointer_x":0,"pointer_y":0,"x":0,"y":0,"width":4,"height":5,"root_x":0,"root_y":0}`), nil
		}
		return nil, errors.New("unexpected macOS activation command")
	}, func(_ context.Context, _ string, _ ...string) error { return nil })
	b.nativeCapture = func(context.Context) (*image.RGBA, error) { commands++; return frame, nil }
	imageEvidence, err := b.CaptureActivationImage(context.Background())
	require.NoError(t, err)
	require.Equal(t, uint64(42), imageEvidence.Context.ActiveWindow)
	require.Equal(t, 4, imageEvidence.Image.Bounds().Dx())
	require.Equal(t, 5, imageEvidence.Image.Bounds().Dy())
	require.Equal(t, 3, commands, "two identity reads and one bounded image capture")
}

func TestActivationImageCropsVirtualScreenOrigin(t *testing.T) {
	pngData := framePNG(t)
	b := newBackendForPlatform("windows", func(_ context.Context, name string, args ...string) ([]byte, error) {
		require.Equal(t, "powershell.exe", name)
		script := args[len(args)-1]
		if strings.Contains(script, "active_window") {
			return []byte(`{"active_window":42,"process_id":7,"pointer_window":42,"pointer_x":0,"pointer_y":0,"x":-99,"y":-49,"width":2,"height":3,"root_x":-100,"root_y":-50}`), nil
		}
		if strings.Contains(script, "SystemInformation") {
			return []byte(base64.StdEncoding.EncodeToString(pngData)), nil
		}
		return nil, errors.New("unexpected activation command")
	}, func(context.Context, string, ...string) error { return nil })
	evidence, err := b.CaptureActivationImage(context.Background())
	require.NoError(t, err)
	require.Equal(t, 2, evidence.Image.Bounds().Dx())
	require.Equal(t, 3, evidence.Image.Bounds().Dy())
}

func TestActivationImageRejectsSessionChangeAfterCapture(t *testing.T) {
	pngData := base64.StdEncoding.EncodeToString(framePNG(t))
	sessionChecks := 0
	b := newBackendForPlatform("windows", func(_ context.Context, name string, args ...string) ([]byte, error) {
		require.Equal(t, "powershell.exe", name)
		script := args[len(args)-1]
		switch {
		case strings.Contains(script, "GetCurrentProcess().SessionId"):
			sessionChecks++
			if sessionChecks >= 3 {
				return []byte("8\n"), nil
			}
			return []byte("7\n"), nil
		case strings.Contains(script, "active_window"):
			return []byte(`{"active_window":42,"process_id":7,"pointer_window":42,"pointer_x":0,"pointer_y":0,"x":0,"y":0,"width":4,"height":5,"root_x":0,"root_y":0}`), nil
		case strings.Contains(script, "SystemInformation"):
			return []byte(pngData), nil
		default:
			return nil, errors.New("unexpected activation command")
		}
	}, func(context.Context, string, ...string) error { return nil })
	b.session = "7"
	_, err := b.CaptureActivationImage(context.Background())
	require.ErrorIs(t, err, ErrUnavailable)
	require.Equal(t, 3, sessionChecks, "session is checked before probing, after probing, and after capture")
}

func TestSessionBoundSemanticInvokeRechecksBeforeEffect(t *testing.T) {
	pngData := base64.StdEncoding.EncodeToString(framePNG(t))
	checks := 0
	var runs [][]string
	command := func(_ context.Context, name string, args ...string) ([]byte, error) {
		script := args[len(args)-1]
		switch {
		case strings.Contains(script, "GetCurrentProcess().SessionId"):
			checks++
			return []byte("7\n"), nil
		case strings.Contains(script, "SystemInformation"):
			return []byte(pngData), nil
		case strings.Contains(script, "parent_index"):
			return []byte(`[{"name":"Editor","runtime_id":"1,2","editable":false,"value":"","parent_index":-1,"window_index":0},{"name":"Export","runtime_id":"1,3","editable":false,"value":"","parent_index":0,"window_index":0}]`), nil
		case strings.Contains(script, "process_id"):
			return []byte(`{"name":"Editor","runtime_id":"1,2","process_id":42}`), nil
		default:
			return nil, errors.New("unexpected UI Automation command")
		}
	}
	b := newBackendForPlatform("windows", command, func(_ context.Context, name string, args ...string) error {
		runs = append(runs, append([]string{name}, args...))
		return nil
	})
	b.session = "7"
	catalog, err := b.Applications(context.Background(), "session-1")
	require.NoError(t, err)
	snapshot, err := b.ObserveApplication(context.Background(), catalog.Applications[0].ID, catalog.Revision, "session-1")
	require.NoError(t, err)
	action := &desktopv1.Action{Action: &desktopv1.Action_Invoke{Invoke: &desktopv1.InvokeAction{ElementId: snapshot.Semantic.Elements[1].ID, ObservationRevision: snapshot.Semantic.Revision}}}
	commandPayload := sessions.DesktopCommand{Lease: sessions.DesktopLease{Ref: targetmodel.SessionRef{SessionID: "session-1"}}, GeometryRevision: snapshot.GeometryRevision, Payload: actionPayload(t, action)}
	before := checks
	require.NoError(t, b.Apply(context.Background(), commandPayload))
	require.GreaterOrEqual(t, checks-before, 2, "semantic invocation must recheck the bound session immediately before the effect")
	require.Len(t, runs, 1)
}

func TestMacOSAccessibilityEnumeratesResolvesAndSetsText(t *testing.T) {
	frame := image.NewRGBA(image.Rect(0, 0, 4, 5))
	var runs [][]string
	command := func(_ context.Context, name string, args ...string) ([]byte, error) {
		switch name {
		case "osascript":
			script := args[len(args)-1]
			switch {
			case strings.Contains(script, "JSON.stringify(value)"):
				return []byte(`"before"`), nil
			case strings.Contains(script, "entireContents") && strings.Contains(script, "JSON.stringify(out)"):
				return []byte(`[{"name":"Editor","runtime_id":"pid:42:0:0","editable":false,"value":"","parent_index":-1,"window_index":0},{"name":"Title","runtime_id":"pid:42:0:1","editable":true,"value":"before","parent_index":0,"window_index":0}]`), nil
			case strings.Contains(script, "applicationProcesses"):
				return []byte(`[{"name":"Editor","runtime_id":"pid:42","process_id":42}]`), nil
			default:
				return nil, errors.New("unexpected macOS accessibility script")
			}
		default:
			return nil, errors.New("unexpected macOS command")
		}
	}
	b := newBackendForPlatform("darwin", command, nil)
	b.input = func(_ context.Context, args []string, value string) error {
		runs = append(runs, args)
		require.NotContains(t, strings.Join(args, " "), "after")
		require.Contains(t, value, "after")
		return nil
	}
	b.nativeCapture = func(context.Context) (*image.RGBA, error) { return frame, nil }
	b.displayFacts = func(context.Context) (desktopDisplay, error) {
		return desktopDisplay{user: "fixture", id: 7, width: 4, height: 5, screen: true, input: true}, nil
	}
	catalog, err := b.Applications(context.Background(), "lease-mac")
	require.NoError(t, err)
	require.Len(t, catalog.Applications, 1)
	snapshot, err := b.ObserveApplication(context.Background(), catalog.Applications[0].ID, catalog.Revision, "lease-mac")
	require.NoError(t, err)
	require.NotNil(t, snapshot.Semantic)
	require.Len(t, snapshot.Semantic.Elements, 2)
	resolution, err := b.Resolve(context.Background(), sessions.DesktopSelector{Revision: snapshot.Semantic.Revision, WindowID: snapshot.Semantic.Elements[0].ID, Name: "Title", EditableOnly: true}, "lease-mac")
	require.NoError(t, err)
	require.Equal(t, "unique", resolution.Disposition)
	textAction := &desktopv1.Action{Action: &desktopv1.Action_Text{Text: &desktopv1.TextAction{Text: "after", ElementId: resolution.ElementIDs[0], ObservationRevision: snapshot.Semantic.Revision}}}
	commandPayload := sessions.DesktopCommand{Lease: sessions.DesktopLease{Ref: targetmodel.SessionRef{SessionID: "lease-mac"}}, GeometryRevision: snapshot.GeometryRevision, Payload: actionPayload(t, textAction)}
	require.NoError(t, b.Validate(context.Background(), commandPayload))
	require.NoError(t, b.Apply(context.Background(), commandPayload))
	require.Len(t, runs, 1)
	require.Equal(t, "osascript", runs[0][0])
	require.Contains(t, runs[0][len(runs[0])-1], "target.value")
}

func TestMacOSSemanticInvokeRefusesReplacedElement(t *testing.T) {
	frame := image.NewRGBA(image.Rect(0, 0, 4, 5))
	semanticCalls := 0
	runs := 0
	command := func(_ context.Context, name string, args ...string) ([]byte, error) {
		switch name {
		case "osascript":
			script := args[len(args)-1]
			switch {
			case strings.Contains(script, "entireContents") && strings.Contains(script, "JSON.stringify(out)"):
				semanticCalls++
				if semanticCalls == 1 {
					return []byte(`[{"name":"Editor","runtime_id":"pid:42:0:0","editable":false,"value":"","parent_index":-1,"window_index":0},{"name":"Export","runtime_id":"pid:42:0:1","editable":false,"value":"","parent_index":0,"window_index":0}]`), nil
				}
				return []byte(`[{"name":"Editor","runtime_id":"pid:42:0:0","editable":false,"value":"","parent_index":-1,"window_index":0},{"name":"Different action","runtime_id":"pid:42:0:1","editable":false,"value":"","parent_index":0,"window_index":0}]`), nil
			case strings.Contains(script, "applicationProcesses"):
				return []byte(`[{"name":"Editor","runtime_id":"pid:42","process_id":42}]`), nil
			default:
				return nil, errors.New("unexpected macOS semantic command")
			}
		default:
			return nil, errors.New("unexpected macOS command")
		}
	}
	b := newBackendForPlatform("darwin", command, func(_ context.Context, _ string, _ ...string) error {
		runs++
		return nil
	})
	b.nativeCapture = func(context.Context) (*image.RGBA, error) { return frame, nil }
	b.displayFacts = func(context.Context) (desktopDisplay, error) {
		return desktopDisplay{user: "fixture", id: 7, width: 4, height: 5, screen: true, input: true}, nil
	}
	catalog, err := b.Applications(context.Background(), "lease-mac")
	require.NoError(t, err)
	snapshot, err := b.ObserveApplication(context.Background(), catalog.Applications[0].ID, catalog.Revision, "lease-mac")
	require.NoError(t, err)
	action := &desktopv1.Action{Action: &desktopv1.Action_Invoke{Invoke: &desktopv1.InvokeAction{ElementId: snapshot.Semantic.Elements[1].ID, ObservationRevision: snapshot.Semantic.Revision}}}
	err = b.Validate(context.Background(), sessions.DesktopCommand{Lease: sessions.DesktopLease{Ref: targetmodel.SessionRef{SessionID: "lease-mac"}}, GeometryRevision: snapshot.GeometryRevision, Payload: actionPayload(t, action)})
	require.ErrorIs(t, err, ErrUnavailable)
	require.Zero(t, runs, "a replaced macOS element must be refused before invoking it")
}

func TestMacOSSemanticCommandSeparatesWindowOrdinalFromRootIndex(t *testing.T) {
	command := macOSSemanticCommand("pid:42")
	script := command[len(command)-1]
	require.Contains(t, script, "function add(e,parent,windowNumber,id,rootIndex)")
	require.Contains(t, script, "runtime_id:\"pid:\"+pid+\":\"+windowNumber+\":\"+id")
	require.Contains(t, script, "window_index:rootIndex")
	require.Contains(t, script, "const rootIndex=out.length; add(windows[wi],-1,wi,0,rootIndex)")
	require.Contains(t, script, "add(children[ei],rootIndex,wi,ei+1,rootIndex)")
}

func TestWindowsRuntimeIDRejectsNegativeComponent(t *testing.T) {
	require.False(t, validRuntimeID("1,-2"))
	require.True(t, validRuntimeID("1,2"))
}

func TestWindowsUIACommandsResolveInsideObservedWindow(t *testing.T) {
	cmd := windowsApplicationForProcessCommand(7)
	require.Contains(t, cmd[len(cmd)-1], "::ProcessIdProperty,$owner")
	require.NotContains(t, cmd[len(cmd)-1], "::TrueCondition")
	e := windowsElement{windowRuntimeID: "42,100", runtimeID: "42,101"}
	for _, cmd := range [][]string{windowsSemanticCommand(e.windowRuntimeID, 7), windowsReadTextCommand(e, 7), windowsSetTextCommand(e, 7), windowsInvokeCommand(e, 7)} {
		script := cmd[len(cmd)-1]
		require.NotContains(t, script, "FromRuntimeId")
		require.Contains(t, script, "::RuntimeIdProperty")
		require.Contains(t, script, "$root.FindFirst([System.Windows.Automation.TreeScope]::Children")
		require.Contains(t, script, "[int[]]@(42,100)")
		require.Contains(t, script, "$window.Current.ProcessId -ne 7")
		if strings.Contains(script, "parent_index") {
			require.Contains(t, script, "$c.ProcessId -ne $owner -or $c.IsPassword")
			continue
		}
		require.Contains(t, script, "[int[]]@(42,101)")
		require.Contains(t, script, "$window.FindFirst([System.Windows.Automation.TreeScope]::Subtree")
		require.Contains(t, script, "$e.Current.ProcessId -ne $window.Current.ProcessId -or $e.Current.IsPassword")
	}
}

func TestDarwinPixelsDropPaddingAndReleaseNativeBuffer(t *testing.T) {
	source := []byte{1, 2, 3, 255, 99, 0, 0, 0, 4, 5, 6, 255, 88, 0, 0, 0}
	frame, err := fromBGRA(source, 1, 2, 8)
	require.NoError(t, err)
	clear(source)
	require.Equal(t, []byte{3, 2, 1, 255, 6, 5, 4, 255}, frame.Pix)
	for _, item := range [][3]int{{1, 2, 3}, {2, 2, 9}, {-1, 2, 8}, {8193, 2, 8}, {1, 2, 1 << 30}} {
		_, err = fromBGRA(source, item[0], item[1], item[2])
		require.ErrorIs(t, err, ErrUnavailable)
	}
}

func TestDarwinProbeReportsOnlyObservedConditions(t *testing.T) {
	b, v := darwinFixture(t)
	v.width, v.height = 7680, 4320
	ready, err := b.Probe(t.Context())
	require.NoError(t, err)
	require.Equal(t, NativeProbe{PermissionCode: "display_size_unsupported"}, ready)
	v.width = 0
	ready, err = b.Probe(t.Context())
	require.NoError(t, err)
	require.Equal(t, NativeProbe{PermissionCode: "no_display"}, ready)
	for err, code := range map[error]string{
		ErrNoDisplay:                      "no_display",
		ErrScreenLocked:                   "screen_locked",
		ErrNativeBuild:                    "native_build_required",
		ErrUnavailable:                    "mac_session_unverified",
		desktopowner.MacConsoleInactive:   "mac_console_inactive",
		desktopowner.MacConsoleMismatch:   "mac_console_mismatch",
		desktopowner.MacConsoleUnverified: "mac_console_unverified",
		desktopowner.MacSessionUnverified: "mac_session_unverified",
	} {
		b.displayFacts = func(context.Context) (desktopDisplay, error) { return desktopDisplay{}, err }
		p, e := b.Probe(t.Context())
		require.NoError(t, e)
		require.Equal(t, code, p.PermissionCode)
		require.Empty(t, p.ActiveUser)
		require.Empty(t, p.GeometryRevision)
		require.False(t, p.ClipboardAllowed)
		require.Error(t, b.CheckSession(t.Context()))
	}
}

type windowsRecorder struct{ calls int }

func (s *windowsRecorder) mouse(context.Context, *desktopv1.Action) error { s.calls++; return nil }
func (s *windowsRecorder) key(context.Context, uint16, bool) error        { s.calls++; return nil }
func (s *windowsRecorder) character(context.Context, rune) error          { s.calls++; return nil }
func (s *windowsRecorder) buttonUp(context.Context, desktopv1.PointerAction_Button) error {
	s.calls++
	return nil
}

func TestWindowsCompanionRequiresAnObservedUnlockedLogin(t *testing.T) {
	events := new(windowsRecorder)
	b := newBackendForPlatform("windows", nil, nil)
	b.win, b.display = events, "main"
	b.lookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	facts := desktopDisplay{user: "test", width: 100, height: 80, screen: true, input: true, id: 8}
	var lost error
	b.displayFacts = func(context.Context) (desktopDisplay, error) { return facts, lost }
	captures := 0
	b.nativeCapture = func(context.Context) (*image.RGBA, error) {
		captures++
		return image.NewRGBA(image.Rect(0, 0, 100, 80)), nil
	}
	ready, err := b.Probe(t.Context())
	require.NoError(t, err)
	require.Equal(t, "Windows", ready.SessionType)
	require.False(t, ready.ClipboardAllowed)
	require.False(t, ready.VP8EncoderAvailable)
	require.Zero(t, captures)
	click := sessions.DesktopCommand{GeometryRevision: ready.GeometryRevision, Payload: actionPayload(t, &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_CLICK, DisplayId: "main", Button: desktopv1.PointerAction_BUTTON_PRIMARY, X: 10, Y: 30}}})}
	require.Error(t, b.Apply(t.Context(), click))
	data, err := b.CaptureJPEG(t.Context(), ready.GeometryRevision, 1<<20)
	require.NoError(t, err)
	_, err = jpeg.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	require.NoError(t, b.Apply(t.Context(), click))
	key := sessions.DesktopCommand{GeometryRevision: ready.GeometryRevision, Payload: actionPayload(t, &desktopv1.Action{Action: &desktopv1.Action_Key{Key: &desktopv1.KeyAction{Kind: desktopv1.KeyAction_KIND_PRESS, Key: "Enter"}}})}
	require.NoError(t, b.Apply(t.Context(), key))
	require.Equal(t, 3, events.calls)
	lost = ErrScreenLocked
	_, err = b.CaptureJPEG(t.Context(), ready.GeometryRevision, 1<<20)
	require.Error(t, err)
	require.Error(t, b.Apply(t.Context(), key))
	state, err := b.Probe(t.Context())
	require.NoError(t, err)
	require.Equal(t, "screen_locked", state.PermissionCode)
	lost = nil
	facts.id++
	require.Error(t, b.Apply(t.Context(), click))
	require.Equal(t, 1, captures)
	require.Equal(t, 3, events.calls)
}
