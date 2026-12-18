//go:build linux

package desktopcompanion

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopwebrtc"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/wayland"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
)

type waylandNativeFixture struct {
	closed, applied bool
	stream          wayland.PipeWireStream
	closeErr        error
}

func (f *waylandNativeFixture) OpenPipeWireStream(context.Context) (*os.File, wayland.PipeWireStream, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, wayland.PipeWireStream{}, err
	}
	_ = w.Close()
	return r, f.stream, nil
}
func (f *waylandNativeFixture) BindStreamFrame(_ context.Context, s wayland.PipeWireStream, w, h int) (string, string, error) {
	if s != f.stream || w != 64 || h != 48 {
		return "", "", errors.New("wrong geometry")
	}
	return "display", "revision", nil
}
func (f *waylandNativeFixture) CheckSession(context.Context) error { return nil }
func (f *waylandNativeFixture) Apply(_ context.Context, c sessions.DesktopCommand) error {
	if c.GeometryRevision != "revision" {
		return errors.New("stale")
	}
	f.applied = true
	return nil
}
func (f *waylandNativeFixture) ReleaseHeld(context.Context) error { return nil }
func (f *waylandNativeFixture) Close() error                      { f.closed = true; return f.closeErr }

type waylandFramesFixture struct{ closed bool }

func (*waylandFramesFixture) Next(context.Context) ([]byte, error) { return make([]byte, 64*48*4), nil }
func (f *waylandFramesFixture) Close() error                       { f.closed = true; return nil }

type blockingWaylandFrames struct {
	once                     sync.Once
	entered, release, closed chan struct{}
	first                    bool
}

func (f *blockingWaylandFrames) Next(ctx context.Context) ([]byte, error) {
	if !f.first {
		f.first = true
		return make([]byte, 64*48*4), nil
	}
	close(f.entered)
	select {
	case <-f.release:
		return make([]byte, 64*48*4), nil
	case <-f.closed:
		return nil, errors.New("closed")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func (f *blockingWaylandFrames) Close() error { f.once.Do(func() { close(f.closed) }); return nil }

// A frame reader can finish an already-started read after Close returns.
type lateWaylandFrames struct {
	first            bool
	entered, release chan struct{}
}

func (f *lateWaylandFrames) Next(context.Context) ([]byte, error) {
	if !f.first {
		f.first = true
		return make([]byte, 64*48*4), nil
	}
	close(f.entered)
	<-f.release
	return make([]byte, 64*48*4), nil
}
func (*lateWaylandFrames) Close() error { return nil }

func TestWaylandLateFrameCannotCrossSessionReset(t *testing.T) {
	oldFrames := &lateWaylandFrames{entered: make(chan struct{}), release: make(chan struct{})}
	created := 0
	p, err := newWaylandProvider("test", func(context.Context) error { return nil }, func(context.Context) (waylandNative, error) {
		return &waylandNativeFixture{stream: wayland.PipeWireStream{NodeID: 7, LogicalWidth: 64, LogicalHeight: 48, InputAllowed: true}}, nil
	})
	require.NoError(t, err)
	p.newFrames = func(context.Context, *os.File, wayland.PipeWireStream, int, int) (waylandFrames, error) {
		created++
		if created == 1 {
			return oldFrames, nil
		}
		return &waylandFramesFixture{}, nil
	}
	require.NoError(t, p.open(context.Background()))
	ready, err := p.Readiness(context.Background(), "")
	require.NoError(t, err)
	require.Equal(t, desktopv1.ReadinessState_READINESS_STATE_READY, ready.State)
	result := make(chan error, 1)
	go func() {
		_, err := p.CaptureJPEG(context.Background(), desktopwebrtc.CaptureTarget{DisplayID: "display", GeometryRevision: "revision"})
		result <- err
	}()
	select {
	case <-oldFrames.entered:
	case <-time.After(time.Second):
		t.Fatal("capture did not wait for frame")
	}
	require.NoError(t, p.Close(context.Background()))
	require.NoError(t, p.open(context.Background()))
	ready, err = p.Readiness(context.Background(), "")
	require.NoError(t, err)
	require.Equal(t, desktopv1.ReadinessState_READINESS_STATE_READY, ready.State)
	close(oldFrames.release)
	select {
	case err := <-result:
		require.Error(t, err)
	case <-time.After(time.Second):
		t.Fatal("old capture did not finish")
	}
	jpeg, err := p.CaptureJPEG(context.Background(), desktopwebrtc.CaptureTarget{DisplayID: "display", GeometryRevision: "revision"})
	require.NoError(t, err)
	require.NotEmpty(t, jpeg)
	require.Equal(t, 2, created, "old capture must not reset the new session")
	require.NoError(t, p.Close(context.Background()))
}

func TestWaylandInputAndCloseWhileWaitingForFrame(t *testing.T) {
	native := &waylandNativeFixture{stream: wayland.PipeWireStream{NodeID: 7, LogicalWidth: 64, LogicalHeight: 48, InputAllowed: true}}
	frames := &blockingWaylandFrames{entered: make(chan struct{}), release: make(chan struct{}), closed: make(chan struct{})}
	p, err := newWaylandProvider("test", func(context.Context) error { return nil }, func(context.Context) (waylandNative, error) { return native, nil })
	require.NoError(t, err)
	p.newFrames = func(context.Context, *os.File, wayland.PipeWireStream, int, int) (waylandFrames, error) {
		return frames, nil
	}
	require.NoError(t, p.open(context.Background()))
	ready, err := p.Readiness(context.Background(), "")
	require.NoError(t, err)
	require.Equal(t, desktopv1.ReadinessState_READINESS_STATE_READY, ready.State)
	result := make(chan error, 1)
	go func() {
		_, err := p.CaptureJPEG(context.Background(), desktopwebrtc.CaptureTarget{DisplayID: "display", GeometryRevision: "revision"})
		result <- err
	}()
	select {
	case <-frames.entered:
	case <-time.After(time.Second):
		t.Fatal("capture did not wait for frame")
	}
	req := &desktopv1.InputRequest{GeometryRevision: "revision", Action: &desktopv1.Action{Action: &desktopv1.Action_Key{Key: &desktopv1.KeyAction{Kind: desktopv1.KeyAction_KIND_PRESS, Key: "A"}}}}
	input := make(chan error, 1)
	go func() { input <- p.ApplyInput(context.Background(), req) }()
	select {
	case err := <-input:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("input blocked on frame")
	}
	closed := make(chan error, 1)
	go func() { closed <- p.Close(context.Background()) }()
	select {
	case err := <-closed:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("close blocked on frame")
	}
	select {
	case err := <-result:
		require.Error(t, err)
	case <-time.After(time.Second):
		t.Fatal("capture did not stop after close")
	}
}

func TestWaylandProviderBindsFrameAndFencesSession(t *testing.T) {
	allowed := true
	native := &waylandNativeFixture{stream: wayland.PipeWireStream{NodeID: 7, Serial: 9, LogicalWidth: 64, LogicalHeight: 48, InputAllowed: true}}
	frames := &waylandFramesFixture{}
	p, err := newWaylandProvider("test", func(context.Context) error {
		if !allowed {
			return errors.New("locked")
		}
		return nil
	}, func(context.Context) (waylandNative, error) { return native, nil })
	require.NoError(t, err)
	p.newFrames = func(_ context.Context, _ *os.File, s wayland.PipeWireStream, w, h int) (waylandFrames, error) {
		require.Equal(t, native.stream, s)
		require.Equal(t, 64, w)
		require.Equal(t, 48, h)
		return frames, nil
	}
	require.NoError(t, p.open(context.Background()))
	ready, err := p.Readiness(context.Background(), "")
	require.NoError(t, err)
	require.Equal(t, desktopv1.ReadinessState_READINESS_STATE_READY, ready.State)
	require.Equal(t, "revision", ready.GeometryRevision)
	require.True(t, ready.RelativePointerAllowed)
	_, err = p.CaptureJPEG(t.Context(), desktopwebrtc.CaptureTarget{DisplayID: "display", GeometryRevision: "stale"})
	require.ErrorIs(t, err, desktopwebrtc.ErrNotReady)
	jpeg, err := p.CaptureJPEG(context.Background(), desktopwebrtc.CaptureTarget{DisplayID: "display", GeometryRevision: "revision"})
	require.NoError(t, err)
	require.NotEmpty(t, jpeg)
	req := &desktopv1.InputRequest{GeometryRevision: "revision", Action: &desktopv1.Action{Action: &desktopv1.Action_Key{Key: &desktopv1.KeyAction{Kind: desktopv1.KeyAction_KIND_PRESS, Key: "A"}}}}
	require.NoError(t, p.ApplyInput(context.Background(), req))
	require.True(t, native.applied)
	allowed = false
	_, err = p.CaptureJPEG(context.Background(), desktopwebrtc.CaptureTarget{DisplayID: "display", GeometryRevision: "revision"})
	require.Error(t, err)
	require.True(t, native.closed)
	require.True(t, frames.closed)
	require.Error(t, p.ApplyInput(context.Background(), req))
	require.NoError(t, p.Close(context.Background()))
	require.True(t, native.closed)
	require.True(t, frames.closed)
}

func TestWaylandProviderRequiresHostGuard(t *testing.T) {
	_, err := newWaylandProvider("test", nil, func(context.Context) (waylandNative, error) { return nil, nil })
	require.Error(t, err)
}

func TestWaylandReadinessReportsHostSessionFailure(t *testing.T) {
	p, err := newWaylandProvider("test", func(context.Context) error { return errors.New("locked") }, func(context.Context) (waylandNative, error) {
		t.Fatal("must not request a portal grant for an unavailable session")
		return nil, nil
	})
	require.NoError(t, err)

	ready, err := p.Readiness(context.Background(), "")
	require.NoError(t, err)
	require.Equal(t, desktopv1.ReadinessState_READINESS_STATE_NO_SESSION, ready.State)
	require.Equal(t, "wayland_session_inactive", ready.ReasonCode)
	require.Equal(t, "restore_the_bound_unlocked_wayland_session", ready.Recovery)
}

func TestWaylandSharingReportsCaptureStartupFailure(t *testing.T) {
	native := &waylandNativeFixture{stream: wayland.PipeWireStream{NodeID: 7, LogicalWidth: 64, LogicalHeight: 48, InputAllowed: true}}
	p, err := newWaylandProvider("test", func(context.Context) error { return nil }, func(context.Context) (waylandNative, error) { return native, nil })
	require.NoError(t, err)
	p.newFrames = func(context.Context, *os.File, wayland.PipeWireStream, int, int) (waylandFrames, error) {
		return nil, errors.New("capture process failed")
	}
	require.ErrorIs(t, p.open(context.Background()), errWaylandCaptureUnavailable)
	require.True(t, native.closed)
}

func TestWaylandReadinessAndCaptureNeverRequestSharing(t *testing.T) {
	calls := 0
	p, err := newWaylandProvider("test", func(context.Context) error { return nil }, func(context.Context) (waylandNative, error) {
		calls++
		return &waylandNativeFixture{stream: wayland.PipeWireStream{NodeID: 7, LogicalWidth: 64, LogicalHeight: 48, InputAllowed: true}}, nil
	})
	require.NoError(t, err)
	p.newFrames = func(context.Context, *os.File, wayland.PipeWireStream, int, int) (waylandFrames, error) {
		return &waylandFramesFixture{}, nil
	}
	p.portalDisplay = "display"
	manager := desktopwebrtc.NewManager(p)
	surface := &commonv1.SurfaceRef{Target: &commonv1.TargetRef{ResourceId: "fixture"}}
	passive := func(want int) {
		ready, err := manager.Readiness(context.Background(), surface, "")
		require.Equal(t, "wayland_portal_consent_required", ready.GetReasonCode())
		require.Equal(t, "display", ready.GetSelectedDisplayId())
		require.NoError(t, err)
		require.Equal(t, desktopv1.ReadinessState_READINESS_STATE_PERMISSION_REQUIRED, ready.State)
		_, err = p.CaptureJPEG(context.Background(), desktopwebrtc.CaptureTarget{DisplayID: "display", GeometryRevision: "revision"})
		require.Error(t, err)
		require.Equal(t, want, calls)
	}
	passive(0)
	_, err = manager.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface, DisplayId: "wrong"})
	require.Error(t, err)
	require.Zero(t, calls)
	_, err = manager.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface, DisplayId: "display"})
	require.NoError(t, err)
	ready, err := p.Readiness(context.Background(), "")
	require.NoError(t, err)
	require.Equal(t, desktopv1.ReadinessState_READINESS_STATE_READY, ready.State)
	require.NoError(t, p.Close(context.Background()))
	passive(1)
}

func TestWaylandProviderFailsClosedOnCleanupFailure(t *testing.T) {
	cleanupErr := errors.New("portal cleanup failed")
	native := &waylandNativeFixture{stream: wayland.PipeWireStream{NodeID: 7, LogicalWidth: 64, LogicalHeight: 48, InputAllowed: true}, closeErr: cleanupErr}
	created := 0
	p, err := newWaylandProvider("test", func(context.Context) error { return nil }, func(context.Context) (waylandNative, error) { created++; return native, nil })
	require.NoError(t, err)
	p.newFrames = func(context.Context, *os.File, wayland.PipeWireStream, int, int) (waylandFrames, error) {
		return &waylandFramesFixture{}, nil
	}
	require.NoError(t, p.open(context.Background()))
	ready, err := p.Readiness(context.Background(), "")
	require.NoError(t, err)
	require.Equal(t, desktopv1.ReadinessState_READINESS_STATE_READY, ready.State)
	require.ErrorIs(t, p.Close(context.Background()), cleanupErr)
	ready, err = p.Readiness(context.Background(), "")
	require.NoError(t, err)
	require.NotEqual(t, desktopv1.ReadinessState_READINESS_STATE_READY, ready.State)
	require.Equal(t, 1, created, "a failed cleanup must not open another portal grant")
}

func TestWaylandMissingPortalNeverAsksForConsent(t *testing.T) {
	p, err := newWaylandProvider("test", func(context.Context) error { return nil }, func(context.Context) (waylandNative, error) {
		t.Fatal("readiness attempted to open a session")
		return nil, nil
	})
	require.NoError(t, err)
	p.checkSharing = func(context.Context) error { return wayland.ErrUnavailable }
	r, err := p.Readiness(t.Context(), "")
	require.NoError(t, err)
	require.Equal(t, "wayland_portal_unavailable", r.ReasonCode)
	require.Empty(t, r.Displays)
	require.False(t, r.InputAllowed)
}
