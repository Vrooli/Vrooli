package desktopwebrtc

import (
	"context"
	"errors"
	"time"

	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// CaptureTarget is copied from the admitted session before releasing the
// manager lock. A later readiness probe cannot redirect an existing stream.
type CaptureTarget struct {
	DisplayID        string
	GeometryRevision string
}

func captureTarget(s *desktopv1.DesktopSession) CaptureTarget {
	return CaptureTarget{DisplayID: s.GetSelectedDisplayId(), GeometryRevision: s.GetGeometryRevision()}
}

// JPEGSource supplies bounded snapshots for the same-origin fallback.
// A frame still requires a live session and its current epoch.
type JPEGSource interface {
	CaptureJPEG(context.Context, CaptureTarget) ([]byte, error)
}

// 90 KiB expands to 120 KiB in Connect JSON, within the web proxy limit.
const MaxJPEGBytes = 90 * 1024
const minFrameInterval = 150 * time.Millisecond

func (m *Manager) ReadFrame(ctx context.Context, req *desktopv1.ReadFrameRequest) (*desktopv1.ReadFrameResponse, error) {
	source, ok := m.provider.(JPEGSource)
	if !ok {
		return nil, ErrNotReady
	}
	if req == nil {
		return nil, ErrInvalidCall
	}

	m.mu.Lock()
	s, err := m.lookupLocked(req.GetSession())
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	if err := frameLease(s, req); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	target := captureTarget(s.session)
	display := target.DisplayID
	preview := m.displayPreviewLocked(display)
	if preview.paused {
		m.mu.Unlock()
		return nil, ErrPreviewPaused
	}
	now := m.now()
	if s.peer != nil || m.frameBusy || now.Before(s.nextFrame) {
		m.mu.Unlock()
		return nil, ErrFrameBusy
	}
	s.nextFrame = now.Add(minFrameInterval)
	m.frameBusy = true
	s.inFlight++
	capture, finish := preview.captureContext(ctx)
	m.mu.Unlock()

	jpeg, captureErr := source.CaptureJPEG(capture, target)
	finish()

	m.mu.Lock()
	defer func() {
		retryCleanup := s.revoked && s.cleanupPending && s.inFlight == 0
		m.mu.Unlock()
		if retryCleanup {
			m.Revoke(req.GetSession().GetSessionId())
		}
	}()
	m.frameBusy = false
	s.inFlight--
	current, err := m.lookupLocked(req.GetSession())
	if err != nil || current != s {
		return nil, ErrRevoked
	}
	if err := frameLease(s, req); err != nil {
		return nil, err
	}
	if m.previews[display] != preview {
		return nil, ErrPreviewPaused
	}
	if errors.Is(captureErr, ErrPreviewProtected) || errors.Is(captureErr, ErrPreviewFocusUnknown) {
		return nil, captureErr
	}
	if captureErr != nil || len(jpeg) == 0 || len(jpeg) > MaxJPEGBytes {
		return nil, ErrNotReady
	}
	return &desktopv1.ReadFrameResponse{Jpeg: jpeg, CapturedAt: timestamppb.New(now)}, nil
}

func frameLease(s *state, req *desktopv1.ReadFrameRequest) error {
	if !proto.Equal(req.GetSession(), s.session.GetRef()) {
		return ErrNotControl
	}
	return checkFrameLease(s, req.GetLeaseId(), req.GetLeaseEpoch())
}

func checkFrameLease(s *state, leaseID string, epoch uint64) error {
	if s.releasing || leaseID == "" || leaseID != s.session.GetLeaseId() {
		return ErrNotControl
	}
	if epoch != s.session.GetLeaseEpoch() {
		return ErrStaleEpoch
	}
	return nil
}
