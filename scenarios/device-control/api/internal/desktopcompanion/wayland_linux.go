//go:build linux

package desktopcompanion

import (
	"context"
	"errors"
	"image"
	"os"
	"sync"
	"time"

	"github.com/vrooli/platform-go/desktopowner"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopvideo"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopwebrtc"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/wayland"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type waylandNative interface {
	OpenPipeWireStream(context.Context) (*os.File, wayland.PipeWireStream, error)
	BindStreamFrame(context.Context, wayland.PipeWireStream, int, int) (string, string, error)
	CheckSession(context.Context) error
	Apply(context.Context, sessions.DesktopCommand) error
	ReleaseHeld(context.Context) error
	Close() error
}
type waylandFrames interface {
	Next(context.Context) ([]byte, error)
	Close() error
}
type waylandFrameFactory func(context.Context, *os.File, wayland.PipeWireStream, int, int) (waylandFrames, error)

var errWaylandSessionUnavailable = errors.New("Wayland host session unavailable")
var errWaylandCaptureUnavailable = errors.New("Wayland capture unavailable")

// WaylandProvider owns a portal grant and capture pipeline for one authorized
// local session. The host guard is mandatory and must check the exact active,
// unlocked local login; a D-Bus session alone is not sufficient authority.
type WaylandProvider struct {
	mu                sync.Mutex
	guard             func(context.Context) error
	guardReset        func()
	checkSharing      func(context.Context) error
	newNative         func(context.Context) (waylandNative, error)
	newFrames         waylandFrameFactory
	portalDisplay     string
	version           string
	native            waylandNative
	frames            waylandFrames
	cancel            context.CancelFunc
	encoder           desktopvideo.VP8Encoder
	stream            wayland.PipeWireStream
	width, height     int
	display, revision string
	closed            bool
	cleanupErr        error
	generation        uint64
}

func newWaylandProvider(version string, guard func(context.Context) error, factory func(context.Context) (waylandNative, error)) (*WaylandProvider, error) {
	if guard == nil || factory == nil {
		return nil, desktopwebrtc.ErrNotReady
	}
	return &WaylandProvider{version: version, guard: guard, newNative: factory, newFrames: func(ctx context.Context, remote *os.File, stream wayland.PipeWireStream, w, h int) (waylandFrames, error) {
		return desktopvideo.StartPipeWireFrames(ctx, remote, stream.NodeID, stream.Serial, w, h)
	}}, nil
}

func (p *WaylandProvider) check(ctx context.Context) error {
	if p.closed || p.cleanupErr != nil {
		return desktopwebrtc.ErrNotReady
	}
	if p.guard(ctx) != nil {
		return errors.Join(desktopwebrtc.ErrNotReady, errWaylandSessionUnavailable)
	}
	if p.native != nil && p.native.CheckSession(ctx) != nil {
		return errors.Join(desktopwebrtc.ErrNotReady, errWaylandSessionUnavailable)
	}
	return nil
}

// RequestSharing runs only for an explicit desktop session open.
func (p *WaylandProvider) RequestSharing(ctx context.Context, display string) (err error) {
	if display == "" || display != p.portalDisplay {
		return desktopwebrtc.ErrNotReady
	}
	switch err := p.open(ctx); {
	case err == nil:
		return nil
	case errors.Is(err, wayland.ErrPermissionDenied):
		return desktopwebrtc.ErrSharingDeclined
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return desktopwebrtc.ErrSharingTimeout
	default:
		return desktopwebrtc.ErrSharingUnavailable
	}
}
func (p *WaylandProvider) open(ctx context.Context) (err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err = p.check(ctx); err != nil {
		_ = p.reset()
		return err
	}
	if p.native != nil && p.frames != nil {
		return nil
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, p.reset())
		}
	}()
	p.native, err = p.newNative(ctx)
	if err != nil {
		return err
	}
	if p.native == nil {
		return desktopwebrtc.ErrNotReady
	}
	var remote *os.File
	remote, p.stream, err = p.native.OpenPipeWireStream(ctx)
	if err != nil {
		if errors.Is(err, wayland.ErrUnavailable) {
			return errors.Join(err, errWaylandCaptureUnavailable)
		}
		return err
	}
	if remote == nil {
		return errors.Join(desktopwebrtc.ErrNotReady, errWaylandCaptureUnavailable)
	}
	defer remote.Close()
	p.width, p.height, err = p.stream.FrameSize()
	if err != nil {
		return errors.Join(desktopwebrtc.ErrNotReady, errWaylandCaptureUnavailable)
	}
	var captureCtx context.Context
	captureCtx, p.cancel = context.WithCancel(context.Background())
	p.frames, err = p.newFrames(captureCtx, remote, p.stream, p.width, p.height)
	if err != nil {
		return errors.Join(err, errWaylandCaptureUnavailable)
	}
	if p.frames == nil {
		return errors.Join(desktopwebrtc.ErrNotReady, errWaylandCaptureUnavailable)
	}
	var first []byte
	first, err = p.frames.Next(ctx)
	if err != nil || len(first) != p.width*p.height*4 {
		return errors.Join(desktopwebrtc.ErrNotReady, errWaylandCaptureUnavailable)
	}
	if err = p.check(ctx); err != nil {
		return err
	}
	p.display, p.revision, err = p.native.BindStreamFrame(ctx, p.stream, p.width, p.height)
	if err != nil {
		return errors.Join(err, errWaylandCaptureUnavailable)
	}
	return err
}

func (p *WaylandProvider) Readiness(ctx context.Context, requested string) (*desktopv1.DesktopReadiness, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := &desktopv1.DesktopReadiness{State: desktopv1.ReadinessState_READINESS_STATE_FAILED, ReasonCode: "wayland_portal_unavailable", Recovery: "inspect_wayland_companion", SessionType: "wayland", CompanionVersion: p.version}
	err := p.check(ctx)
	if err != nil {
		_ = p.reset()
	}
	now := time.Now().UTC()
	r.ObservedAt, r.ExpiresAt = timestamppb.New(now), timestamppb.New(now.Add(10*time.Second))
	if errors.Is(err, errWaylandSessionUnavailable) {
		r.State = desktopv1.ReadinessState_READINESS_STATE_NO_SESSION
		r.ReasonCode, r.Recovery = "wayland_session_inactive", "restore_the_bound_unlocked_wayland_session"
	}
	if err != nil {
		return r, nil
	}
	if p.native == nil || p.frames == nil {
		if p.checkSharing != nil && p.checkSharing(ctx) != nil {
			return r, nil
		}
		r.State = desktopv1.ReadinessState_READINESS_STATE_PERMISSION_REQUIRED
		r.ReasonCode = "wayland_portal_consent_required"
		r.Recovery = "open_desktop_session_to_request_sharing"
		r.SelectedDisplayId = p.portalDisplay
		r.Displays = []*desktopv1.Display{{Id: p.portalDisplay, Name: "Wayland portal display", Selected: true}}
		return r, nil
	}
	if requested != "" && requested != p.display {
		r.State = desktopv1.ReadinessState_READINESS_STATE_NO_DISPLAY
		r.ReasonCode = "display_not_selected"
		return r, nil
	}
	r.State = desktopv1.ReadinessState_READINESS_STATE_READY
	r.ReasonCode = desktopowner.ManualPreviewPrivacyReason
	r.Recovery = ""
	r.SelectedDisplayId, r.GeometryRevision = p.display, p.revision
	r.Displays = []*desktopv1.Display{{Id: p.display, Name: "Wayland portal display", Width: uint32(p.width), Height: uint32(p.height), Scale: 1, Selected: true}}
	r.CaptureAllowed, r.HttpsFramesAllowed = true, true
	r.InputAllowed, r.RelativePointerAllowed = p.stream.InputAllowed, p.stream.InputAllowed
	return r, nil
}

// next is entered with p.mu held and releases it while waiting for a frame.
func (p *WaylandProvider) next(ctx context.Context, target desktopwebrtc.CaptureTarget) ([]byte, error) {
	if err := p.check(ctx); err != nil {
		_ = p.reset()
		return nil, err
	}
	if p.frames == nil || target.DisplayID != p.display || target.GeometryRevision != p.revision {
		return nil, desktopwebrtc.ErrNotReady
	}
	frames, generation := p.frames, p.generation
	p.mu.Unlock()
	frame, err := frames.Next(ctx)
	p.mu.Lock()
	if generation != p.generation {
		return nil, desktopwebrtc.ErrNotReady
	}
	if err != nil || len(frame) != p.width*p.height*4 {
		_ = p.reset()
		return nil, desktopwebrtc.ErrNotReady
	}
	id, revision, err := p.native.BindStreamFrame(ctx, p.stream, p.width, p.height)
	if err != nil || id != p.display || revision != p.revision {
		_ = p.reset()
		return nil, desktopwebrtc.ErrNotReady
	}
	return frame, nil
}
func (p *WaylandProvider) CaptureVP8(ctx context.Context, target desktopwebrtc.CaptureTarget) ([]byte, time.Duration, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	frame, err := p.next(ctx, target)
	if err != nil {
		return nil, 0, err
	}
	encoded, err := p.encoder.EncodeRGBA(ctx, p.width, p.height, frame)
	if err != nil {
		return nil, 0, err
	}
	if err := p.check(ctx); err != nil {
		_ = p.reset()
		return nil, 0, err
	}
	return encoded, time.Second / 60, nil
}
func (p *WaylandProvider) CaptureJPEG(ctx context.Context, target desktopwebrtc.CaptureTarget) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	frame, err := p.next(ctx, target)
	if err != nil {
		return nil, err
	}
	img := &image.RGBA{Pix: frame, Stride: p.width * 4, Rect: image.Rect(0, 0, p.width, p.height)}
	jpeg, err := desktopvideo.EncodeJPEG(img, desktopwebrtc.MaxJPEGBytes)
	if err != nil {
		return nil, err
	}
	if err := p.check(ctx); err != nil {
		_ = p.reset()
		return nil, err
	}
	return jpeg, nil
}
func (p *WaylandProvider) ApplyInput(ctx context.Context, req *desktopv1.InputRequest) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if req == nil || req.GetAction() == nil || p.native == nil || !p.stream.InputAllowed {
		return desktopwebrtc.ErrNotReady
	}
	if err := p.check(ctx); err != nil {
		_ = p.reset()
		return err
	}
	payload, err := protojson.Marshal(req.GetAction())
	if err != nil {
		return err
	}
	return p.native.Apply(ctx, sessions.DesktopCommand{ID: req.GetCommandId(), GeometryRevision: req.GetGeometryRevision(), Payload: payload})
}
func (*WaylandProvider) ReadClipboard(context.Context) (string, error) {
	return "", desktopwebrtc.ErrNotReady
}
func (*WaylandProvider) WriteClipboard(context.Context, string) error {
	return desktopwebrtc.ErrNotReady
}
func (p *WaylandProvider) ReleaseHeld(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.native == nil {
		return nil
	}
	return p.native.ReleaseHeld(ctx)
}
func (p *WaylandProvider) reset() error {
	p.generation++
	var cleanup error
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	if p.frames != nil {
		cleanup = errors.Join(cleanup, p.frames.Close())
		p.frames = nil
	}
	if p.native != nil {
		cleanup = errors.Join(cleanup, p.native.Close())
		p.native = nil
	}
	p.encoder.Reset()
	p.display, p.revision = "", ""
	p.cleanupErr = errors.Join(p.cleanupErr, cleanup)
	if p.cleanupErr == nil && p.guardReset != nil {
		p.guardReset()
	}
	return p.cleanupErr
}
func (p *WaylandProvider) Close(context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reset()
}
func (p *WaylandProvider) Shutdown() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	return errors.Join(p.reset(), p.encoder.Close())
}

var _ desktopwebrtc.Provider = (*WaylandProvider)(nil)
var _ desktopwebrtc.VP8Source = (*WaylandProvider)(nil)
var _ desktopwebrtc.JPEGSource = (*WaylandProvider)(nil)
