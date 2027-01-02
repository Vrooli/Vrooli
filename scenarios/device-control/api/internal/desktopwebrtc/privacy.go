package desktopwebrtc

import (
	"context"
	"errors"
	"strings"

	"github.com/vrooli/platform-go/desktopowner"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"google.golang.org/protobuf/proto"
)

var ErrPreviewPaused = errors.New(desktopowner.PreviewPausedMessage)

// A display latch outlives individual sessions and lease handoffs. Replacing it
// invalidates work that started before the change, including a pause followed by
// a quick resume. The context additionally interrupts cooperative providers.
type displayPreview struct {
	paused  bool
	changed context.Context
	cancel  context.CancelFunc
}

func (m *Manager) displayPreviewLocked(display string) *displayPreview {
	if preview := m.previews[display]; preview != nil {
		return preview
	}
	changed, cancel := context.WithCancel(context.Background())
	preview := &displayPreview{changed: changed, cancel: cancel}
	m.previews[display] = preview
	return preview
}

func (p *displayPreview) captureContext(parent context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(p.changed, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

func (m *Manager) supportsPreviewPrivacy() bool {
	_, jpeg := m.provider.(JPEGSource)
	_, video := m.provider.(VP8Source)
	return jpeg || video
}

func (m *Manager) SetPreviewPrivacy(req *desktopv1.SetPreviewPrivacyRequest) (*desktopv1.SetPreviewPrivacyResponse, error) {
	if req.GetSession() == nil || strings.TrimSpace(req.GetLeaseId()) == "" || req.GetLeaseEpoch() == 0 || req.Paused == nil {
		return nil, ErrInvalidCall
	}
	if !m.supportsPreviewPrivacy() {
		return nil, ErrNotReady
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.lookupLocked(req.GetSession())
	if err != nil {
		return nil, err
	}
	if !s.session.GetController() || !proto.Equal(req.GetSession(), s.session.GetRef()) {
		return nil, ErrNotControl
	}
	if err := checkFrameLease(s, req.GetLeaseId(), req.GetLeaseEpoch()); err != nil {
		return nil, err
	}

	display := s.session.GetSelectedDisplayId()
	preview := m.displayPreviewLocked(display)
	paused := req.GetPaused()
	if preview.paused != paused {
		preview.cancel()
		changed, cancel := context.WithCancel(context.Background())
		m.previews[display] = &displayPreview{paused: paused, changed: changed, cancel: cancel}
		for _, current := range m.sessions {
			if current.session.GetSelectedDisplayId() != display {
				continue
			}
			current.session.PreviewPaused = paused
			if current.peer != nil {
				current.peer.setVideoPaused(paused)
			}
		}
	}
	return &desktopv1.SetPreviewPrivacyResponse{Paused: proto.Bool(paused)}, nil
}
