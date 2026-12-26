package control

import (
	"context"
	"crypto/subtle"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/mediabundle"
)

const (
	routedMediaLeaseTTL        = 30 * time.Second
	routedMediaPullDefaultMS   = int64(1000)
	routedMediaPullMinMS       = int64(100)
	routedMediaPullMaxMS       = int64(8000)
	routedMediaMaxSessions     = 16
	routedMediaMaxPerDevice    = 4
	routedMediaBufferPictures  = 240
	routedMediaBufferBytes     = 32 << 20
	routedMediaWatchdogPeriod  = time.Second
	routedMediaEndedRetention  = 10 * time.Second
	routedMediaCloseWait       = 2 * time.Second
	routedMediaH264Mode        = mediabundle.ModeH264
	routedMediaFramesMode      = mediabundle.ModeFrames
	routedMediaMaxNextSeqDrift = 1 << 20
)

// RoutedMediaInfo is the node-side handle returned when a persistent live-media
// session is opened. The capture pipeline stays resident on the node between
// pulls; the control plane owns the observation lease and closes the session.
type RoutedMediaInfo struct {
	SessionID string `json:"session_id"`
	DeviceID  string `json:"device_id"`
	Mode      string `json:"mode"`
	ExpiresAt string `json:"expires_at"`
}

type routedMediaPicture struct {
	seq        uint64
	keyframe   bool
	width      int
	height     int
	capturedAt time.Time
	annexB     []byte
}

type routedMediaSession struct {
	id         string
	deviceID   string
	actor      string
	mode       string
	tokenHash  string // digest of the control-plane lease token presented at open
	local      Session
	release    func()
	cancel     context.CancelFunc
	done       chan struct{}
	createdAt  time.Time
	lastPullAt time.Time

	mu          sync.Mutex
	notify      chan struct{}
	closed      bool
	endedErr    error
	endedAt     time.Time
	nextSeq     uint64
	latest      *frameEntry
	pictures    []routedMediaPicture
	oldestSeq   uint64
	buffered    int
	framesBytes int
	lastPull    uint64
}

type frameEntry struct {
	seq        uint64
	width      int
	height     int
	mediaType  string
	capturedAt time.Time
	bytes      []byte
}

func (m *routedMediaSession) wakeLocked() {
	if m.notify != nil {
		close(m.notify)
	}
	m.notify = make(chan struct{})
}

func (m *routedMediaSession) broadcast() {
	m.mu.Lock()
	m.wakeLocked()
	m.mu.Unlock()
}

func (m *routedMediaSession) setEnded(err error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	if m.endedErr == nil {
		m.endedErr = err
		m.endedAt = time.Now().UTC()
	}
	m.wakeLocked()
	m.mu.Unlock()
}

func (s *Service) routedMediaMap() map[string]*routedMediaSession {
	if s.routedMediaSessions == nil {
		s.routedMediaSessions = make(map[string]*routedMediaSession)
	}
	return s.routedMediaSessions
}

func validRoutedMediaMode(mode string) bool {
	return mode == routedMediaFramesMode || mode == routedMediaH264Mode
}

// RoutedMediaOpen resolves the control plane's cross-node selector, admits its
// observation lease (locally or through Bridge), and starts a node-resident
// capture pipeline for frames or H.264 pictures. The caller owns the session
// and must pull it to keep the node-local observation session alive, then close
// it.
func (s *Service) RoutedMediaOpen(ctx context.Context, selector, actor, leaseToken, mode string) (RoutedMediaInfo, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if !validRoutedMediaMode(mode) {
		return RoutedMediaInfo{}, fmt.Errorf("media mode must be %q or %q", routedMediaFramesMode, routedMediaH264Mode)
	}
	actor = strings.TrimSpace(actor)
	if actor == "" {
		actor = "routed-media"
	}
	leaseToken = strings.TrimSpace(leaseToken)
	resolved, err := s.resolveDeviceID(strings.TrimSpace(selector))
	if err != nil {
		return RoutedMediaInfo{}, err
	}
	record, found := s.devices.Get(resolved)
	if !found || !localAndroidTarget(record) {
		return RoutedMediaInfo{}, ErrDeviceTargetUnknown
	}
	if s.remoteOperationTarget(resolved) {
		return RoutedMediaInfo{}, fmt.Errorf("device %q is not local to this node", resolved)
	}
	local, release, _, err := s.sessionForRoutedObservation(ctx, resolved, actor, leaseToken, routedMediaLeaseTTL)
	if err != nil {
		return RoutedMediaInfo{}, err
	}
	s.routedMediaMu.Lock()
	sessions := s.routedMediaMap()
	now := time.Now().UTC()
	s.reapRoutedMediaLocked(now)
	if len(sessions) >= routedMediaMaxSessions {
		s.routedMediaMu.Unlock()
		release()
		return RoutedMediaInfo{}, fmt.Errorf("routed media session limit reached")
	}
	perDevice := 0
	for _, existing := range sessions {
		if existing.deviceID == resolved && !existing.closedState() {
			perDevice++
		}
	}
	if perDevice >= routedMediaMaxPerDevice {
		s.routedMediaMu.Unlock()
		release()
		return RoutedMediaInfo{}, fmt.Errorf("routed media session limit reached for device %q", resolved)
	}
	mediaCtx, cancel := context.WithCancel(context.Background())
	session := &routedMediaSession{
		id: uuid.NewString(), deviceID: resolved, actor: actor, mode: mode,
		tokenHash: mediaTokenDigest(leaseToken), local: local, release: release,
		cancel: cancel, done: make(chan struct{}), createdAt: now, lastPullAt: now,
		notify: make(chan struct{}),
	}
	sessions[session.id] = session
	s.routedMediaMu.Unlock()

	go s.runRoutedMediaCapture(mediaCtx, session)
	go s.watchRoutedMediaSession(session)
	expires := local.ExpiresAt
	if expires.IsZero() {
		expires = now.Add(routedMediaLeaseTTL)
	}
	return RoutedMediaInfo{SessionID: session.id, DeviceID: resolved, Mode: mode, ExpiresAt: expires.UTC().Format(time.RFC3339Nano)}, nil
}

func mediaTokenDigest(token string) string { return sessions.Digest(token) }

func (m *routedMediaSession) closedState() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closed
}

func (s *Service) runRoutedMediaCapture(ctx context.Context, session *routedMediaSession) {
	defer close(session.done)
	var err error
	switch session.mode {
	case routedMediaFramesMode:
		err = s.WatchDeviceTargetFrames(ctx, session.deviceID, func(frame strategy.Frame) {
			captured := frame.Timestamp
			if captured.IsZero() {
				captured = time.Now().UTC()
			}
			session.mu.Lock()
			if session.closed {
				session.mu.Unlock()
				return
			}
			session.nextSeq++
			session.latest = &frameEntry{
				seq: session.nextSeq, width: frame.Width, height: frame.Height,
				mediaType:  strings.ToLower(strings.TrimSpace(frame.MediaType)),
				capturedAt: captured, bytes: append([]byte(nil), frame.Bytes...),
			}
			session.wakeLocked()
			session.mu.Unlock()
		})
	case routedMediaH264Mode:
		err = s.WatchDeviceTargetH264Pictures(ctx, session.deviceID, func(picture strategy.WorkspaceH264Picture) error {
			if picture.Heartbeat && len(picture.AnnexB) == 0 {
				return nil
			}
			if len(picture.AnnexB) == 0 || len(picture.AnnexB) > mediabundle.MaxPictureBytes || picture.Width < 1 || picture.Height < 1 {
				return ErrDeviceTargetUnavailable
			}
			captured := picture.ReceivedAt
			if captured.IsZero() {
				captured = time.Now().UTC()
			}
			session.mu.Lock()
			defer session.mu.Unlock()
			if session.closed {
				return context.Canceled
			}
			session.nextSeq++
			session.pictures = append(session.pictures, routedMediaPicture{
				seq: session.nextSeq, keyframe: picture.Keyframe, width: picture.Width, height: picture.Height,
				capturedAt: captured, annexB: append([]byte(nil), picture.AnnexB...),
			})
			session.buffered += len(picture.AnnexB)
			for len(session.pictures) > routedMediaBufferPictures || session.buffered > routedMediaBufferBytes {
				old := session.pictures[0]
				session.pictures = session.pictures[1:]
				session.buffered -= len(old.annexB)
				if len(session.pictures) > 0 {
					session.oldestSeq = session.pictures[0].seq
				}
			}
			if len(session.pictures) > 0 && session.oldestSeq == 0 {
				session.oldestSeq = session.pictures[0].seq
			}
			session.wakeLocked()
			return nil
		})
	}
	if session.closedState() {
		return
	}
	if err == nil {
		err = ErrDeviceTargetUnavailable
	}
	session.setEnded(err)
}

// watchRoutedMediaSession stops a session whose node-local observation session
// expired, was released or was killed, or whose control plane stopped pulling.
func (s *Service) watchRoutedMediaSession(session *routedMediaSession) {
	ticker := time.NewTicker(routedMediaWatchdogPeriod)
	defer ticker.Stop()
	done := session.done
	for {
		if done != nil {
			select {
			case <-done:
				done = nil
				continue
			case <-ticker.C:
			}
		} else {
			<-ticker.C
		}
		now := time.Now().UTC()
		session.mu.Lock()
		closed := session.closed
		ended := session.endedAt
		lastPull := session.lastPullAt
		local := session.local
		session.mu.Unlock()
		if closed {
			return
		}
		if !ended.IsZero() {
			if now.Sub(ended) > routedMediaEndedRetention {
				s.stopRoutedMediaSession(session, true)
				return
			}
			continue
		}
		if now.Sub(lastPull) > routedMediaLeaseTTL {
			session.setEnded(ErrDeviceTargetLease)
			s.stopRoutedMediaSession(session, true)
			return
		}
		checkCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, tokenErr := s.sessionToken(checkCtx, session.deviceID, local.LeaseToken, true)
		cancel()
		if tokenErr != nil {
			session.setEnded(ErrDeviceTargetLease)
			s.stopRoutedMediaSession(session, true)
			return
		}
	}
}

func (s *Service) stopRoutedMediaSession(session *routedMediaSession, remove bool) {
	session.mu.Lock()
	wasClosed := session.closed
	session.closed = true
	if !wasClosed {
		session.wakeLocked()
	}
	session.mu.Unlock()
	if !wasClosed {
		session.cancel()
		select {
		case <-session.done:
		case <-time.After(routedMediaCloseWait):
		}
		session.release()
	}
	if remove {
		s.routedMediaMu.Lock()
		delete(s.routedMediaMap(), session.id)
		s.routedMediaMu.Unlock()
	}
}

func (s *Service) reapRoutedMediaLocked(now time.Time) {
	for id, existing := range s.routedMediaMap() {
		existing.mu.Lock()
		ended := existing.endedAt
		closed := existing.closed
		existing.mu.Unlock()
		if closed || (!ended.IsZero() && now.Sub(ended) > routedMediaEndedRetention) {
			delete(s.routedMediaSessions, id)
		}
	}
}

func (s *Service) mediaSessionForDevice(sessionID, selector string) (*routedMediaSession, string, error) {
	resolved, err := s.resolveDeviceID(strings.TrimSpace(selector))
	if err != nil {
		return nil, "", err
	}
	s.routedMediaMu.Lock()
	session := s.routedMediaMap()[strings.TrimSpace(sessionID)]
	s.routedMediaMu.Unlock()
	if session == nil || session.deviceID != resolved {
		return nil, "", fmt.Errorf("routed media session %q is not active for device %q", sessionID, resolved)
	}
	return session, resolved, nil
}

// authorizeRoutedMediaPull verifies the presented control-plane lease still
// authorizes this session, renews the node-local observation session, and
// reports whether authority was lost.
func (s *Service) authorizeRoutedMediaPull(ctx context.Context, session *routedMediaSession, deviceID, leaseToken string) error {
	leaseToken = strings.TrimSpace(leaseToken)
	if leaseToken == "" || subtle.ConstantTimeCompare([]byte(session.tokenHash), []byte(mediaTokenDigest(leaseToken))) != 1 {
		return ErrDeviceTargetLease
	}
	// The node-local observation session authorizes local use; a dispatched
	// control plane is additionally checked against Bridge's current reach
	// record, which the dispatching control plane holds for this pull.
	if _, err := s.sessionToken(ctx, deviceID, leaseToken, true); err != nil && !s.routedLeaseHeld(ctx, deviceID, leaseToken) {
		return ErrDeviceTargetLease
	}
	session.mu.Lock()
	local := session.local
	session.mu.Unlock()
	renewed, err := s.renewObservationLease(ctx, local, routedMediaLeaseTTL)
	if err != nil {
		return ErrDeviceTargetLease
	}
	session.mu.Lock()
	session.local = renewed
	session.lastPullAt = time.Now().UTC()
	session.mu.Unlock()
	return nil
}

// RoutedMediaPull waits up to max for media newer than after and returns one
// bounded bundle. Frames follow latest-frame semantics (one newest image);
// H.264 returns an ordered, gap-free picture run and reports a stale
// continuation rather than skipping inter-predicted pictures.
func (s *Service) RoutedMediaPull(ctx context.Context, selector, sessionID, actor, leaseToken string, after uint64, max time.Duration) (mediabundle.Bundle, error) {
	session, resolved, err := s.mediaSessionForDevice(sessionID, selector)
	if err != nil {
		return mediabundle.Bundle{}, err
	}
	if max <= 0 {
		max = time.Duration(routedMediaPullDefaultMS) * time.Millisecond
	}
	if max < time.Duration(routedMediaPullMinMS)*time.Millisecond || max > time.Duration(routedMediaPullMaxMS)*time.Millisecond {
		return mediabundle.Bundle{}, fmt.Errorf("media pull window must be between %dms and %dms", routedMediaPullMinMS, routedMediaPullMaxMS)
	}
	if err := s.authorizeRoutedMediaPull(ctx, session, resolved, leaseToken); err != nil {
		return mediabundle.Bundle{}, err
	}
	deadline := time.NewTimer(max)
	defer deadline.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return mediabundle.Bundle{}, err
		}
		bundle, deliverable, err := routedMediaDeliverable(session, after)
		if err != nil {
			return mediabundle.Bundle{}, err
		}
		if deliverable {
			return bundle, nil
		}
		session.mu.Lock()
		notify := session.notify
		ended := session.endedErr
		session.mu.Unlock()
		if ended != nil {
			return mediabundle.Bundle{}, ended
		}
		select {
		case <-ctx.Done():
			return mediabundle.Bundle{}, ctx.Err()
		case <-deadline.C:
			return routedMediaIdleBundle(session), nil
		case <-notify:
			// Authority is still checked at the next pull dispatch; a release
			// wakes the session watchdog and ends capture.
		}
	}
}

func routedMediaDeliverable(session *routedMediaSession, after uint64) (mediabundle.Bundle, bool, error) {
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.endedErr != nil && (session.latest == nil && len(session.pictures) == 0) {
		return mediabundle.Bundle{}, false, session.endedErr
	}
	if session.mode == routedMediaFramesMode {
		latest := session.latest
		if latest == nil || latest.seq <= after {
			return mediabundle.Bundle{}, false, nil
		}
		return mediabundle.Bundle{
			SessionID: session.id, Mode: session.mode, Status: mediabundle.StatusFrames, NextSeq: latest.seq,
			Frames: []mediabundle.Frame{{
				Seq: latest.seq, Width: latest.width, Height: latest.height, MediaType: latest.mediaType,
				CapturedAt: latest.capturedAt, Bytes: append([]byte(nil), latest.bytes...),
			}},
		}, true, nil
	}
	// H.264 picture session.
	pictures := session.pictures
	if len(pictures) == 0 {
		return mediabundle.Bundle{}, false, nil
	}
	start := -1
	if after == 0 {
		// A new viewer must begin at a keyframe. Prefer the newest buffered
		// keyframe so a slow open does not return a long obsolete GOP.
		for i := len(pictures) - 1; i >= 0; i-- {
			if pictures[i].keyframe {
				start = i
				break
			}
		}
		if start < 0 {
			return mediabundle.Bundle{}, false, nil
		}
	} else {
		for i := range pictures {
			if pictures[i].seq > after {
				start = i
				break
			}
		}
		if start < 0 {
			return mediabundle.Bundle{}, false, nil
		}
		if pictures[start].seq != after+1 {
			// At least one buffered predecessor was dropped. Never skip a
			// dependent picture; tell the viewer to restart from a keyframe.
			return mediabundle.Bundle{
				SessionID: session.id, Mode: session.mode, Status: mediabundle.StatusStale,
				NextSeq: session.nextSeq + 1,
			}, true, nil
		}
	}
	end := start + mediabundle.MaxPictures
	if end > len(pictures) {
		end = len(pictures)
	}
	selected := make([]mediabundle.Picture, 0, end-start)
	for _, picture := range pictures[start:end] {
		selected = append(selected, mediabundle.Picture{
			Seq: picture.seq, Keyframe: picture.keyframe, Width: picture.width, Height: picture.height,
			CapturedAt: picture.capturedAt, AnnexB: append([]byte(nil), picture.annexB...),
		})
	}
	return mediabundle.Bundle{
		SessionID: session.id, Mode: session.mode, Status: mediabundle.StatusPictures,
		NextSeq: selected[len(selected)-1].Seq, Pictures: selected,
	}, true, nil
}

func routedMediaIdleBundle(session *routedMediaSession) mediabundle.Bundle {
	session.mu.Lock()
	defer session.mu.Unlock()
	bundle := mediabundle.Bundle{SessionID: session.id, Mode: session.mode, Status: mediabundle.StatusIdle, NextSeq: session.nextSeq}
	if session.mode == routedMediaFramesMode && session.latest != nil {
		bundle.NextSeq = session.latest.seq
	}
	if session.mode == routedMediaH264Mode && len(session.pictures) > 0 {
		bundle.NextSeq = session.pictures[len(session.pictures)-1].seq
	}
	return bundle
}

// RoutedMediaClose stops a persistent media session and releases its node-local
// observation session. Closing is idempotent for the exact opened lease token.
func (s *Service) RoutedMediaClose(ctx context.Context, selector, sessionID, actor, leaseToken string) error {
	session, _, err := s.mediaSessionForDevice(sessionID, selector)
	if err != nil {
		return nil
	}
	leaseToken = strings.TrimSpace(leaseToken)
	if leaseToken == "" || subtle.ConstantTimeCompare([]byte(session.tokenHash), []byte(mediaTokenDigest(leaseToken))) != 1 {
		if _, localErr := s.sessionToken(ctx, session.deviceID, leaseToken, true); localErr != nil {
			return ErrDeviceTargetLease
		}
	}
	s.stopRoutedMediaSession(session, true)
	return nil
}
