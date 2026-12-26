package desktopcompanion

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopvideo"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopwebrtc"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/x11"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"

	"github.com/vrooli/platform-go/desktopowner"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// X11Config identifies an exact operator login. Its values come from trusted
// local provisioning, never from a remote session open or input request.
type X11Config struct {
	Display          uint16
	AuthorityFile    string
	SessionID        string
	SessionBusSocket string
}

type X11Provider struct {
	mu            sync.Mutex
	backend       *x11.Backend
	config        X11Config
	version       string
	closed        bool
	focus         *focusPrivacy
	inputMu       sync.Mutex
	inputRevision atomic.Uint64
	privacyFrame  []byte
	encoder       desktopvideo.VP8Encoder
}

func NewX11(config X11Config, version string) (*X11Provider, error) {
	if !hosttools.Available("ffmpeg") {
		return nil, desktopvideo.ErrEncode
	}
	return &X11Provider{config: config, version: version, focus: newFocusPrivacy(config.SessionBusSocket)}, nil
}

func (p *X11Provider) native(ctx context.Context) (*x11.Backend, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, x11.ErrUnavailable
	}
	if p.backend != nil {
		return p.backend, nil
	}
	sessionID := p.config.SessionID
	if sessionID == "active-user" {
		bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		answer, err := exec.CommandContext(bounded, "loginctl", "show-user", strconv.Itoa(os.Getuid()), "--property=Display", "--value").Output()
		sessionID = strings.TrimSpace(string(answer))
		if err != nil || sessionID == "" || len(sessionID) > 64 {
			return nil, x11.ErrUnavailable
		}
	}
	backend, err := desktophelper.OpenX11Session(ctx, p.config.Display, p.config.AuthorityFile, sessionID)
	if err == nil {
		p.backend = backend
	}
	return backend, err
}

func (p *X11Provider) Readiness(ctx context.Context, displayID string) (*desktopv1.DesktopReadiness, error) {
	now := time.Now()
	r := &desktopv1.DesktopReadiness{
		State: desktopv1.ReadinessState_READINESS_STATE_NO_SESSION, ReasonCode: "x11_session_inactive",
		Recovery: "restore_the_bound_unlocked_x11_session", SessionType: "x11",
		CompanionVersion: p.version, ObservedAt: timestamppb.New(now), ExpiresAt: timestamppb.New(now.Add(10 * time.Second)),
	}
	backend, err := p.native(ctx)
	if err != nil {
		return r, nil
	}
	observedDisplay, revision, width, height, err := backend.DisplayGeometry(ctx)
	if err != nil {
		return r, nil
	}
	r.Displays = []*desktopv1.Display{{Id: observedDisplay, Name: "X11 desktop", Width: uint32(width), Height: uint32(height), Scale: 1}}
	if displayID != "" && displayID != observedDisplay {
		r.State = desktopv1.ReadinessState_READINESS_STATE_NO_DISPLAY
		r.ReasonCode, r.Recovery = "display_not_selected", "select_one_available_display"
		return r, nil
	}
	r.Displays[0].Selected = true
	r.State = desktopv1.ReadinessState_READINESS_STATE_READY
	r.ReasonCode, r.Recovery = "ready", ""
	if _, _, bound := p.focus.binding(ctx, backend); !bound {
		r.ReasonCode = desktopowner.ManualPreviewPrivacyReason
	}
	r.SelectedDisplayId, r.GeometryRevision = observedDisplay, revision
	r.CaptureAllowed, r.InputAllowed, r.HttpsFramesAllowed = true, true, true
	r.ClipboardAllowed = true
	return r, nil
}

func (p *X11Provider) CaptureVP8(ctx context.Context, target desktopwebrtc.CaptureTarget) ([]byte, time.Duration, error) {
	frame, err := p.capture(ctx, target, func(ctx context.Context, view x11.Snapshot) ([]byte, error) {
		return p.encoder.EncodeRGBA(ctx, view.Image.Bounds().Dx(), view.Image.Bounds().Dy(), view.Image.Pix)
	})
	if errors.Is(err, desktopwebrtc.ErrPreviewProtected) || errors.Is(err, desktopwebrtc.ErrPreviewFocusUnknown) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.privacyFrame == nil {
			const size = 64
			p.privacyFrame, err = desktopvideo.EncodeRGBA(ctx, size, size, make([]byte, size*size*4))
		} else {
			err = nil
		}
		frame = p.privacyFrame
	}
	return frame, time.Second / 60, err
}

func (p *X11Provider) ApplyInput(ctx context.Context, request *desktopv1.InputRequest) error {
	if request == nil || request.GetAction() == nil {
		return desktopwebrtc.ErrInvalidCall
	}
	payload, err := protojson.Marshal(request.GetAction())
	if err != nil {
		return err
	}
	backend, err := p.native(ctx)
	if err != nil {
		return err
	}
	bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if pointer := request.GetAction().GetPointer(); request.GetAction().GetKey() != nil || pointer != nil && pointer.GetKind() != desktopv1.PointerAction_KIND_MOVE {
		p.inputMu.Lock()
		defer p.inputMu.Unlock()
		p.inputRevision.Add(1)
		defer p.inputRevision.Add(1)
	}
	return backend.Apply(bounded, sessions.DesktopCommand{
		ID: request.GetCommandId(), GeometryRevision: request.GetGeometryRevision(), Payload: payload,
	})
}

func (p *X11Provider) ReadClipboard(ctx context.Context) (string, error) {
	backend, err := p.native(ctx)
	if err != nil {
		return "", err
	}
	return backend.ReadClipboard(ctx)
}

func (p *X11Provider) WriteClipboard(ctx context.Context, text string) error {
	backend, err := p.native(ctx)
	if err != nil {
		return err
	}
	return backend.WriteClipboard(ctx, text)
}

func (p *X11Provider) ReleaseHeld(ctx context.Context) error {
	p.mu.Lock()
	backend := p.backend
	p.mu.Unlock()
	if backend == nil {
		return nil
	}
	return backend.ReleaseHeld(ctx)
}

// Close is called by the session manager when the last viewer leaves.
// The X11 binding remains reusable; the idle encoder process does not.
func (p *X11Provider) Close(context.Context) error {
	p.encoder.Reset()
	return nil
}

func (p *X11Provider) Shutdown() error {
	p.focus.cancel()
	_ = p.encoder.Close()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	if p.backend == nil {
		return nil
	}
	return p.backend.Close()
}

var _ desktopwebrtc.Provider = (*X11Provider)(nil)
var _ desktopwebrtc.VP8Source = (*X11Provider)(nil)

func (p *X11Provider) CaptureJPEG(ctx context.Context, target desktopwebrtc.CaptureTarget) ([]byte, error) {
	return p.capture(ctx, target, func(_ context.Context, view x11.Snapshot) ([]byte, error) {
		return desktopvideo.EncodeJPEG(view.Image, desktopwebrtc.MaxJPEGBytes)
	})
}

func (p *X11Provider) capture(ctx context.Context, target desktopwebrtc.CaptureTarget, encode func(context.Context, x11.Snapshot) ([]byte, error)) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
	defer cancel()
	backend, err := p.native(ctx)
	if err != nil {
		return nil, err
	}
	inputRevision := p.inputRevision.Load()
	before, err := p.focus.witness(ctx, backend)
	if err != nil {
		if sessionErr := backend.CheckSession(ctx); sessionErr != nil {
			return nil, sessionErr
		}
		return nil, err
	}
	view, err := backend.Observe(ctx)
	if err != nil || view.DisplayID != target.DisplayID || view.GeometryRevision != target.GeometryRevision {
		return nil, x11.ErrUnavailable
	}
	frame, err := encode(ctx, view)
	if err != nil {
		return nil, err
	}
	if err := backend.CheckSession(ctx); err != nil {
		return nil, err
	}
	after, err := p.focus.witness(ctx, backend)
	if err != nil {
		return nil, err
	}
	if before != after || before.window != 0 && (inputRevision%2 != 0 || inputRevision != p.inputRevision.Load()) {
		return nil, desktopwebrtc.ErrPreviewFocusUnknown
	}
	return frame, nil
}
