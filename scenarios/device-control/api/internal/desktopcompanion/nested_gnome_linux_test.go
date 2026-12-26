//go:build linux

package desktopcompanion

import (
	"bytes"
	"context"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopwebrtc"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/wayland"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
	"google.golang.org/protobuf/encoding/protojson"
)

// The only launcher is ops/desktop-companion/check-gnome. It creates a
// private PID, mount and network namespace with an isolated graphical login.
// The synthetic login replaces logind only. D-Bus, the portal chooser,
// PipeWire, the GTK target and native keyboard and pointer calls are real.
func TestNestedGNOMEDesktop(t *testing.T) {
	mode := os.Getenv("DEVICE_CONTROL_NESTED_GNOME")
	if mode == "" {
		t.Skip("requires the private GNOME qualification launcher")
	}
	require.Contains(t, []string{"cancel", "observer", "mismatch", "control", "helper"}, mode)
	require.Equal(t, "/home/fixture", os.Getenv("HOME"))
	require.Equal(t, "fixture", os.Getenv("USER"))
	require.Equal(t, ":99", os.Getenv("DISPLAY"))
	marker, err := os.ReadFile("/run/fixture")
	require.NoError(t, err)
	require.Equal(t, "nested-gnome", string(marker))
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	if mode == "helper" {
		checkHelper(t, ctx)
		return
	}
	var restore *wayland.RestoreGrant
	if mode == "control" {
		restore = fixturePermission(t)
	}
	p, err := newWaylandProvider("fixture", func(ctx context.Context) error { return ctx.Err() },
		func(ctx context.Context) (waylandNative, error) { return wayland.NewForSharing(ctx, "gnome", restore) })
	require.NoError(t, err)
	defer func() { require.NoError(t, p.Shutdown()) }()
	p.portalDisplay = wayland.PortalDisplayID("gnome")
	p.checkSharing = func(ctx context.Context) error { return checkSharing(ctx, "gnome") }
	manager := desktopwebrtc.NewManager(p)
	surface := &commonv1.SurfaceRef{Target: &commonv1.TargetRef{ResourceId: "fixture"}}
	ready, err := manager.Readiness(ctx, surface, "")
	require.NoError(t, err)
	require.Equal(t, "wayland_portal_consent_required", ready.ReasonCode)

	t.Log("before", ready.GetReasonCode(), mode)
	started := time.Now()
	session, err := manager.Open(ctx, &desktopv1.OpenSessionRequest{Surface: surface, DisplayId: p.portalDisplay, Control: mode != "observer"})
	if mode == "cancel" || mode == "mismatch" {
		expected := desktopwebrtc.ErrSharingDeclined
		if mode == "mismatch" {
			expected = desktopwebrtc.ErrSharingViewOnly
		}
		require.ErrorIs(t, err, expected)
		require.Nil(t, p.native)
		require.Nil(t, p.frames)
		return
	}
	require.NoError(t, err)
	ready, err = manager.Readiness(ctx, surface, "")
	require.NoError(t, err)
	t.Log("opened", ready.GetReasonCode(), time.Since(started), p.width, p.height, "input", ready.InputAllowed)
	require.Equal(t, mode != "observer", ready.InputAllowed)
	display := session.GetSelectedDisplayId()
	request := &desktopv1.ReadFrameRequest{Session: session.Ref, LeaseId: session.LeaseId, LeaseEpoch: session.LeaseEpoch}
	color := func(goal [3]int) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		var seen [3]int
		for time.Now().Before(deadline) {
			frame, err := manager.ReadFrame(ctx, request)
			if err == desktopwebrtc.ErrFrameBusy {
				time.Sleep(20 * time.Millisecond)
				continue
			}
			require.NoError(t, err)
			img, err := jpeg.Decode(bytes.NewReader(frame.Jpeg))
			require.NoError(t, err)
			r, g, b, _ := img.At(img.Bounds().Dx()/4, img.Bounds().Dy()/2).RGBA()
			seen = [3]int{int(r >> 8), int(g >> 8), int(b >> 8)}
			if withinRGB(seen, goal) {
				t.Log("received JPEG", seen, time.Since(started))
				return
			}
		}
		t.Fatalf("observed %v, want %v", seen, goal)
	}
	color([3]int{17, 54, 94})
	action := &desktopv1.InputRequest{Session: session.Ref, LeaseId: session.LeaseId, LeaseEpoch: session.LeaseEpoch, DisplayId: display, GeometryRevision: session.GeometryRevision, CommandId: "click", Action: &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_CLICK, Button: desktopv1.PointerAction_BUTTON_PRIMARY, X: 300, Y: 300, DisplayId: display}}}}
	started = time.Now()
	_, err = manager.Input(ctx, action)
	if mode == "observer" {
		require.ErrorIs(t, err, desktopwebrtc.ErrNotControl)
		_, err = manager.TakeControl(ctx, &desktopv1.TakeControlRequest{Session: session.Ref, Takeover: true})
		require.ErrorIs(t, err, desktopwebrtc.ErrNotControl)
	} else {
		require.NoError(t, err)
		color([3]int{9, 132, 88})
		action.CommandId = "enter"
		action.Action = &desktopv1.Action{Action: &desktopv1.Action_Key{Key: &desktopv1.KeyAction{Kind: desktopv1.KeyAction_KIND_PRESS, Key: "Enter"}}}
		started = time.Now()
		_, err = manager.Input(ctx, action)
		require.NoError(t, err)
		color([3]int{184, 78, 32})
	}
	_, err = manager.Close(ctx, &desktopv1.CloseSessionRequest{Session: session.Ref})
	require.NoError(t, err)
	require.Nil(t, p.native)
	require.Nil(t, p.frames)
	_, err = manager.ReadFrame(ctx, request)
	require.Error(t, err)
	_, err = manager.Input(ctx, action)
	require.Error(t, err)

	if restore != nil {
		// The launcher only responds to the first portal dialog. A second prompt times out here.
		reconnect, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		next, err := manager.Open(reconnect, &desktopv1.OpenSessionRequest{Surface: surface, DisplayId: p.portalDisplay, Control: true})
		require.NoError(t, err)
		ready, err = manager.Readiness(reconnect, surface, "")
		require.NoError(t, err)
		require.True(t, ready.InputAllowed)
		_, err = manager.Close(ctx, &desktopv1.CloseSessionRequest{Session: next.Ref})
		require.NoError(t, err)
		t.Log("Reopened the remembered screen with a fresh control session")
	}
}

func withinRGB(actual, target [3]int) bool {
	for i, c := range actual {
		if c < target[i]-12 || c > target[i]+12 {
			return false
		}
	}
	return true
}

func fixturePermission(t *testing.T) *wayland.RestoreGrant {
	t.Helper()
	file, key := filepath.Join(t.TempDir(), "vault", "permissions.enc"), uuid.NewString()
	return wayland.OwnerGrant("gnome", "test-studio", "fixture", func() (*credentialauthority.Authority, error) {
		return credentialauthority.OpenEncryptedFile(file, key)
	})
}

func checkHelper(t *testing.T, ctx context.Context) {
	grant := fixturePermission(t)
	backend, err := wayland.NewForSharing(ctx, "gnome", grant)
	require.NoError(t, err)
	defer func() { require.NoError(t, backend.Close()) }()
	require.NoError(t, backend.PrepareObservation(ctx, sessions.DesktopLease{Actor: "fixture", Control: true}))
	initial, err := backend.Observe(ctx)
	require.NoError(t, err)
	pointer := &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_CLICK, Button: desktopv1.PointerAction_BUTTON_PRIMARY, DisplayId: initial.DisplayID, X: 300, Y: 300}
	payload, err := protojson.Marshal(&desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: pointer}})
	require.NoError(t, err)
	command := sessions.DesktopCommand{GeometryRevision: initial.GeometryRevision, Payload: payload}
	require.NoError(t, backend.Validate(ctx, command))
	started := time.Now()
	require.NoError(t, backend.Apply(ctx, command))
	for {
		snap, err := backend.Observe(ctx)
		require.NoError(t, err)
		require.Equal(t, initial.GeometryRevision, snap.GeometryRevision)
		r, g, b, _ := snap.Image.At(200, 300).RGBA()
		if withinRGB([3]int{int(r >> 8), int(g >> 8), int(b >> 8)}, [3]int{9, 132, 88}) {
			break
		}
		require.Less(t, time.Since(started), 4*time.Second)
	}
	t.Log("helper changed frame", time.Since(started))
	require.NoError(t, backend.EndSharing(ctx))
	require.Error(t, backend.Apply(ctx, command))
	_, err = backend.Observe(ctx)
	require.Error(t, err)
	// Only the first chooser receives input in the nested login.
	next, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	require.NoError(t, backend.PrepareObservation(next, sessions.DesktopLease{Actor: "fixture", Control: true}))
	_, err = backend.Observe(next)
	require.NoError(t, err)
	require.NoError(t, backend.EndSharing(next))
	t.Log("Studio resumed with the remembered permission after releasing input")
}
