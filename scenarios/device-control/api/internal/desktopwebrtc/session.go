// Package desktopwebrtc owns the ephemeral browser-session policy around the
// native desktop provider. It deliberately has no capture or OS input code;
// the provider is the only component allowed to touch the user session.
package desktopwebrtc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopinput"

	"github.com/google/uuid"
	"github.com/pion/webrtc/v4"
	"github.com/vrooli/platform-go/desktopowner"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const MaxClipboardBytes = 64 * 1024
const MaxDataMessageBytes = 128 * 1024

var (
	ErrNotReady            = errors.New(desktopowner.NotReadyMessage)
	ErrSharingDeclined     = errors.New("Desktop sharing was declined on the selected computer.")
	ErrSharingTimeout      = errors.New("The desktop sharing request expired before confirmation.")
	ErrSharingUnavailable  = errors.New("Desktop sharing is unavailable. Check the desktop portal and PipeWire on the selected computer.")
	ErrSharingViewOnly     = errors.New("The computer allowed viewing only. Choose View only or enable remote interaction on that computer when sharing.")
	ErrNoSession           = errors.New(desktopowner.SessionAbsentMessage)
	ErrNotControl          = errors.New(desktopowner.ViewerOnlyMessage)
	ErrStaleEpoch          = errors.New(desktopowner.StaleLeaseMessage)
	ErrRevoked             = errors.New(desktopowner.SessionRevokedMessage)
	ErrClipboard           = errors.New("clipboard capability is not granted")
	ErrInvalidCall         = errors.New("invalid desktop session request")
	ErrFrameBusy           = errors.New("desktop frame transport is busy")
	ErrCleanupPending      = errors.New(desktopowner.CleanupPendingMessage)
	ErrPreviewProtected    = errors.New(desktopowner.PreviewProtectedMessage)
	ErrPreviewFocusUnknown = errors.New(desktopowner.PreviewFocusUnknownMessage)
)

// Provider is implemented by the native companion or a deterministic test
// fake. It receives already-authorized commands and never receives a browser
// credential or a Bridge transport token.
type Provider interface {
	Readiness(context.Context, string) (*desktopv1.DesktopReadiness, error)
	ApplyInput(context.Context, *desktopv1.InputRequest) error
	ReadClipboard(context.Context) (string, error)
	WriteClipboard(context.Context, string) error
}

// VP8Source is an optional native capture seam. The provider owns capture and
// encoding; Device Control only schedules bounded ephemeral samples into the
// already-authorized peer.
type VP8Source interface {
	CaptureVP8(context.Context, CaptureTarget) ([]byte, time.Duration, error)
}

type closableProvider interface {
	Close(context.Context) error
}

type heldInputReleaser interface {
	ReleaseHeld(context.Context) error
}

// UnavailableProvider is the production fail-closed default until a native
// companion is configured. It makes the public session service safe to mount
// on hosts that cannot provide an interactive desktop.
type UnavailableProvider struct{}

func (UnavailableProvider) Readiness(context.Context, string) (*desktopv1.DesktopReadiness, error) {
	return &desktopv1.DesktopReadiness{State: desktopv1.ReadinessState_READINESS_STATE_OFFLINE, ReasonCode: "companion_unavailable", Recovery: "install_or_start_desktop_companion"}, nil
}
func (UnavailableProvider) ApplyInput(context.Context, *desktopv1.InputRequest) error {
	return ErrNotReady
}
func (UnavailableProvider) ReadClipboard(context.Context) (string, error) { return "", ErrNotReady }
func (UnavailableProvider) WriteClipboard(context.Context, string) error  { return ErrNotReady }

type Manager struct {
	mu             sync.Mutex
	provider       Provider
	newPeer        func(context.Context, webrtc.Configuration, DataMessageHandler) (*PionPeer, error)
	now            func() time.Time
	sessions       map[string]*state
	previews       map[string]*displayPreview
	frameBusy      bool
	stopping       bool
	sharing        map[string]context.CancelFunc
	sharingCleanup bool
}

type state struct {
	inputAllowed    bool
	relativePointer bool
	nextFrame       time.Time
	session         *desktopv1.DesktopSession
	clipboard       bool
	revoked         bool
	cleanupPending  bool
	heldReleased    bool
	cleanupError    string
	inFlight        int
	actionsInFlight int
	actionDone      chan struct{}
	releasing       bool
	releasedLeaseID string
	releasedEpoch   uint64
	signalMu        sync.Mutex
	generation      string
	peer            *PionPeer
	peerCancel      context.CancelFunc
	captureCancel   context.CancelFunc
	captureDone     chan struct{}
}

// Signal terminates the browser-to-companion negotiation at Device Control.
// Bridge transports the bounded signal but never parses SDP or owns the peer.
func (m *Manager) Signal(ctx context.Context, req *desktopv1.DesktopSignalRequest) (*desktopv1.DesktopSignalResponse, error) {
	if req == nil || req.GetSession() == nil || strings.TrimSpace(req.GetGeneration()) == "" || len(req.GetPayload()) == 0 || len(req.GetPayload()) > 256*1024 {
		return nil, ErrInvalidCall
	}
	if req.GetKind() != desktopv1.DesktopSignalKind_DESKTOP_SIGNAL_KIND_OFFER && req.GetKind() != desktopv1.DesktopSignalKind_DESKTOP_SIGNAL_KIND_ICE {
		return nil, ErrInvalidCall
	}
	var offer webrtc.SessionDescription
	var candidate webrtc.ICECandidateInit
	switch req.GetKind() {
	case desktopv1.DesktopSignalKind_DESKTOP_SIGNAL_KIND_OFFER:
		if err := json.Unmarshal(req.GetPayload(), &offer); err != nil {
			return nil, fmt.Errorf("decode browser offer: %w", err)
		}
		if offer.Type != webrtc.SDPTypeOffer || strings.TrimSpace(offer.SDP) == "" {
			return nil, ErrInvalidCall
		}
	case desktopv1.DesktopSignalKind_DESKTOP_SIGNAL_KIND_ICE:
		if err := json.Unmarshal(req.GetPayload(), &candidate); err != nil {
			return nil, fmt.Errorf("decode browser ICE candidate: %w", err)
		}
	}
	// Signaling can wait on the network. Serialize it for just this session
	// and check the current lease after waiting, never under the global lock.
	sessionID := req.GetSession().GetSessionId()
	m.mu.Lock()
	target := m.sessions[sessionID]
	m.mu.Unlock()
	if target == nil {
		return nil, ErrNoSession
	}
	target.signalMu.Lock()
	defer target.signalMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	// A signed Bridge ICE envelope carries the session ID and lease, while
	// a local signal may additionally supply the complete surface binding.
	s, err := m.lookupIDLocked(sessionID)
	if err == nil && req.GetSession().GetSurface() != nil && !proto.Equal(req.GetSession(), s.session.GetRef()) {
		err = ErrNotControl
	}
	if err == nil && (req.GetLeaseId() != s.session.GetLeaseId() || s.releasing) {
		err = ErrNotControl
	}
	if err == nil && req.GetLeaseEpoch() != s.session.GetLeaseEpoch() {
		err = ErrStaleEpoch
	}
	if err == nil && req.GetKind() == desktopv1.DesktopSignalKind_DESKTOP_SIGNAL_KIND_ICE &&
		(s.peer == nil || s.generation != req.GetGeneration()) {
		err = ErrInvalidCall
	}
	if err == nil && s.peer == nil {
		peerCtx, cancel := context.WithCancel(context.Background())
		var peer *PionPeer
		peer, err = m.newPeer(peerCtx, iceConfiguration(req.GetIceServers()), func(label string, payload []byte) {
			m.handleDataMessage(sessionID, peer, label, payload)
		})
		if err == nil {
			peer.setVideoPaused(s.session.GetPreviewPaused())
			displayID := s.session.GetSelectedDisplayId()
			// An offer is not a receiver. Start capture only once DTLS connects.
			// Let the transport worker return before Close waits on its workers.
			peer.setSessionHandlers(
				func() { go m.startCapture(sessionID, displayID) },
				func() { go m.Revoke(sessionID) },
			)
		}
		s.peer = peer
		if err == nil {
			s.peerCancel = cancel
		} else {
			cancel()
		}
	}
	if err != nil {
		m.mu.Unlock()
		return &desktopv1.DesktopSignalResponse{ReasonCode: reason(err)}, err
	}
	peer := s.peer
	m.mu.Unlock()
	response := &desktopv1.DesktopSignalResponse{Accepted: true, Kind: req.GetKind(), Generation: req.GetGeneration()}
	switch req.GetKind() {
	case desktopv1.DesktopSignalKind_DESKTOP_SIGNAL_KIND_OFFER:
		answer, err := peer.Answer(ctx, offer)
		if err != nil {
			return nil, err
		}
		s.generation = req.GetGeneration()
		response.Kind = desktopv1.DesktopSignalKind_DESKTOP_SIGNAL_KIND_ANSWER
		response.Payload, err = json.Marshal(answer)
		if err != nil {
			return nil, err
		}
	case desktopv1.DesktopSignalKind_DESKTOP_SIGNAL_KIND_ICE:
		if err := peer.AddICECandidate(candidate); err != nil {
			return nil, err
		}
	default:
		return nil, ErrInvalidCall
	}
	response.TransportStats = peer.Stats()
	return response, nil
}

func iceConfiguration(servers []*desktopv1.IceServer) webrtc.Configuration {
	configuration := webrtc.Configuration{}
	for _, server := range servers {
		if server == nil || strings.TrimSpace(server.GetUrl()) == "" {
			continue
		}
		configuration.ICEServers = append(configuration.ICEServers, webrtc.ICEServer{URLs: []string{server.GetUrl()}, Username: server.GetUsername(), Credential: server.GetCredential()})
		if len(configuration.ICEServers) == 8 {
			break
		}
	}
	return configuration
}

type dataEnvelope struct {
	Kind    string          `json:"kind"`
	Request json.RawMessage `json:"request"`
}

type dataReceipt struct {
	Kind    string          `json:"kind"`
	Receipt json.RawMessage `json:"receipt,omitempty"`
	Error   string          `json:"error,omitempty"`
}

func (m *Manager) handleDataMessage(sessionID string, peer *PionPeer, label string, payload []byte) {
	if peer == nil || label != "data" || len(payload) == 0 || len(payload) > MaxDataMessageBytes {
		return
	}
	var envelope dataEnvelope
	if json.Unmarshal(payload, &envelope) != nil || len(envelope.Request) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var response dataReceipt
	switch envelope.Kind {
	case "input":
		var request desktopv1.InputRequest
		if protojson.Unmarshal(envelope.Request, &request) != nil || request.GetSession() == nil || request.GetSession().GetSessionId() != sessionID {
			return
		}
		receipt, err := m.Input(ctx, &request)
		encodedReceipt, marshalErr := protojson.Marshal(receipt)
		if marshalErr != nil {
			return
		}
		response = dataReceipt{Kind: "input", Receipt: encodedReceipt}
		if err != nil {
			response.Error = reason(err)
		}
	case "clipboard":
		var request desktopv1.ClipboardRequest
		if protojson.Unmarshal(envelope.Request, &request) != nil || request.GetSession() == nil || request.GetSession().GetSessionId() != sessionID {
			return
		}
		receipt, err := m.Clipboard(ctx, &request)
		encodedReceipt, marshalErr := protojson.Marshal(receipt)
		if marshalErr != nil {
			return
		}
		response = dataReceipt{Kind: "clipboard", Receipt: encodedReceipt}
		if err != nil {
			response.Error = reason(err)
		}
	default:
		return
	}
	encoded, err := json.Marshal(response)
	if err == nil && len(encoded) <= MaxDataMessageBytes {
		_ = peer.WriteData(encoded)
	}
}

func NewManager(provider Provider) *Manager {
	return &Manager{provider: provider, newPeer: NewPionPeerWithDataHandler, now: func() time.Time { return time.Now().UTC() },
		sessions: make(map[string]*state), previews: make(map[string]*displayPreview)}
}

func (m *Manager) Readiness(ctx context.Context, surface *commonv1.SurfaceRef, displayID string) (*desktopv1.DesktopReadiness, error) {
	if m == nil || m.provider == nil || surface == nil {
		return nil, ErrNotReady
	}
	ready, err := m.provider.Readiness(ctx, displayID)
	if err != nil || ready.GetState() != desktopv1.ReadinessState_READINESS_STATE_READY || !m.supportsPreviewPrivacy() {
		return ready, err
	}
	ready = proto.CloneOf(ready)
	m.mu.Lock()
	defer m.mu.Unlock()
	ready.PreviewPrivacyAllowed = true
	ready.PreviewPaused = m.displayPreviewLocked(ready.GetSelectedDisplayId()).paused
	return ready, nil
}

func (m *Manager) Open(ctx context.Context, req *desktopv1.OpenSessionRequest) (_ *desktopv1.DesktopSession, resultErr error) {
	if req == nil || req.GetSurface() == nil || req.GetSurface().GetTarget() == nil || strings.TrimSpace(req.GetSurface().GetTarget().GetResourceId()) == "" || strings.TrimSpace(req.GetDisplayId()) == "" {
		return nil, ErrInvalidCall
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	id := "desktop-" + uuid.NewString()
	provider, mediated := m.provider.(interface {
		RequestSharing(context.Context, string) error
	})
	m.mu.Lock()
	if m.stopping {
		m.mu.Unlock()
		return nil, ErrRevoked
	}
	if mediated {
		if m.sharingCleanup {
			if m.closeProviderIfIdleLocked(ctx, "") != nil {
				m.mu.Unlock()
				return nil, ErrCleanupPending
			}
			m.sharingCleanup = false
		}
		if m.sharing == nil {
			m.sharing = make(map[string]context.CancelFunc)
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		m.sharing[id] = cancel
		defer cancel()
	}
	m.mu.Unlock()
	if mediated {
		// A portal can open a stream yet withhold input. Retire such a grant
		// after failed admission unless another open or lease still owns it.
		defer func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			delete(m.sharing, id)
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if m.closeProviderIfIdleLocked(cleanup, "") != nil {
				m.sharingCleanup = true
				resultErr = ErrCleanupPending
			}
		}()
		if err := provider.RequestSharing(ctx, req.GetDisplayId()); err != nil {
			switch err {
			case ErrSharingDeclined, ErrSharingTimeout, ErrSharingUnavailable:
				return nil, err
			default:
				return nil, ErrNotReady
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	ready, err := m.Readiness(ctx, req.GetSurface(), req.GetDisplayId())
	if err != nil || ready == nil || ready.GetState() != desktopv1.ReadinessState_READINESS_STATE_READY {
		return nil, fmt.Errorf("%w: %s", ErrNotReady, readinessReason(ready, err))
	}
	if !ready.GetCaptureAllowed() || ready.GetGeometryRevision() == "" {
		return nil, fmt.Errorf("%w: capture_unavailable", ErrNotReady)
	}
	if req.GetControl() && !ready.GetInputAllowed() {
		if mediated {
			return nil, ErrSharingViewOnly
		}
		return nil, ErrNotControl
	}
	if ready.GetSelectedDisplayId() != req.GetDisplayId() {
		return nil, fmt.Errorf("%w: display_not_selected", ErrNotReady)
	}
	ttl := time.Duration(req.GetTtlSeconds()) * time.Second
	if ttl <= 0 || ttl > 30*time.Minute {
		ttl = 10 * time.Minute
	}
	now := m.now()
	s := &desktopv1.DesktopSession{
		Ref:       &commonv1.SessionRef{Surface: proto.CloneOf(req.GetSurface()), SessionId: id},
		ChannelId: "channel-" + uuid.NewString(), LeaseId: "lease-" + uuid.NewString(), LeaseEpoch: 1,
		SelectedDisplayId: req.GetDisplayId(), Codec: "VP8", ConnectionState: "connecting",
		GeometryRevision: ready.GetGeometryRevision(),
		Controller:       req.GetControl(), ExpiresAt: timestamppb.New(now.Add(ttl)),
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopping {
		return nil, ErrRevoked
	}
	m.reapExpiredLocked("")
	s.PreviewPaused = m.displayPreviewLocked(req.GetDisplayId()).paused
	if m.hasPendingCleanupLocked() {
		return nil, ErrCleanupPending
	}
	if req.GetControl() {
		if _, ok := m.provider.(heldInputReleaser); !ok {
			return nil, ErrCleanupPending
		}
		for _, existing := range m.sessions {
			if !existing.revoked && existing.session.GetController() {
				return nil, ErrNotControl
			}
		}
	}
	m.sessions[id] = &state{session: s, inputAllowed: ready.GetInputAllowed(),
		clipboard:       req.GetClipboard() && ready.GetClipboardAllowed(),
		relativePointer: ready.GetRelativePointerAllowed()}
	return cloneSession(s), nil
}

func (m *Manager) startCapture(sessionID, displayID string) {
	source, ok := m.provider.(VP8Source)
	if !ok {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	s, err := m.lookupIDLocked(sessionID)
	if err != nil || s.peer == nil || s.captureCancel != nil {
		m.mu.Unlock()
		cancel()
		return
	}
	s.captureCancel = cancel
	done := make(chan struct{})
	s.captureDone = done
	target := captureTarget(s.session)
	m.mu.Unlock()
	go func() {
		defer func() {
			close(done)
			// Re-run terminal cleanup after the capture worker has actually exited.
			m.Revoke(sessionID)
		}()
		var lastFrame time.Time
		for {
			started := time.Now()
			m.mu.Lock()
			current := m.sessions[sessionID]
			if current != s || s.revoked {
				m.mu.Unlock()
				return
			}
			preview := m.displayPreviewLocked(displayID)
			if preview.paused {
				lastFrame = time.Time{}
				m.mu.Unlock()
				select {
				case <-ctx.Done():
					return
				case <-preview.changed.Done():
					continue
				}
			}
			capture, finish := preview.captureContext(ctx)
			s.inFlight++
			m.mu.Unlock()
			payload, duration, err := source.CaptureVP8(capture, target)
			finish()
			m.mu.Lock()
			s.inFlight--
			if m.sessions[sessionID] != s || s.revoked {
				m.mu.Unlock()
				return
			}
			if m.previews[displayID] != preview {
				m.mu.Unlock()
				continue
			}
			if err == nil && len(payload) > 0 {
				now := time.Now()
				err = s.peer.AddVP8Sample(ctx, payload, captureSampleDuration(lastFrame, now, duration))
				lastFrame = now
			}
			m.mu.Unlock()
			if err != nil {
				// A native capture failure means the session's media authority is
				// gone or its permission state changed. Keep the lease from
				// appearing healthy while the browser waits forever for frames.
				m.Revoke(sessionID)
				return
			}
			wait := captureDelay(started, time.Now(), duration)
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
}

func captureInterval(target time.Duration) time.Duration {
	if target < time.Millisecond || target > time.Second {
		return 33 * time.Millisecond
	}
	return target
}

func captureDelay(started, now time.Time, target time.Duration) time.Duration {
	wait := captureInterval(target) - now.Sub(started)
	if wait < 0 {
		return 0
	}
	return wait
}

func captureSampleDuration(previous, now time.Time, target time.Duration) time.Duration {
	if previous.IsZero() || !now.After(previous) || now.Sub(previous) > time.Second {
		return captureInterval(target)
	}
	return now.Sub(previous)
}

func (m *Manager) AttachViewer(_ context.Context, req *desktopv1.AttachViewerRequest) (*desktopv1.DesktopSession, error) {
	if req == nil {
		return nil, ErrInvalidCall
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.lookupLocked(req.GetSession())
	if err != nil {
		return nil, err
	}
	s.session.ViewerCount++
	return cloneState(s), nil
}

func (m *Manager) TakeControl(_ context.Context, req *desktopv1.TakeControlRequest) (*desktopv1.DesktopSession, error) {
	if req == nil {
		return nil, ErrInvalidCall
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hasPendingCleanupLocked() {
		return nil, ErrCleanupPending
	}
	if m.hasReleaseInProgressLocked() {
		return nil, ErrCleanupPending
	}
	if _, ok := m.provider.(heldInputReleaser); !ok {
		return nil, ErrCleanupPending
	}
	s, err := m.lookupLocked(req.GetSession())
	if err != nil {
		return nil, err
	}
	if m.hasPendingCleanupLocked() {
		return nil, ErrCleanupPending
	}
	if !s.inputAllowed || (!req.GetTakeover() && s.session.GetController()) {
		return nil, ErrNotControl
	}
	targetID := s.session.GetRef().GetSurface().GetTarget().GetResourceId()
	for _, existing := range m.sessions {
		if existing != s && !existing.revoked && existing.session.GetController() && existing.session.GetRef().GetSurface().GetTarget().GetResourceId() != targetID {
			return nil, ErrNotControl
		}
	}
	if !req.GetTakeover() {
		for _, existing := range m.sessions {
			if existing == s || existing.revoked || !existing.session.GetController() {
				continue
			}
			if existing.session.GetRef().GetSurface().GetTarget().GetResourceId() == targetID {
				return nil, ErrNotControl
			}
		}
	}
	if req.GetTakeover() {
		hasController := false
		for _, existing := range m.sessions {
			if existing == s || existing.revoked || !existing.session.GetController() {
				continue
			}
			if existing.session.GetRef().GetSurface().GetTarget().GetResourceId() == targetID {
				if existing.inFlight != 0 {
					return nil, ErrCleanupPending
				}
				hasController = true
			}
		}
		if hasController {
			if releaser, ok := m.provider.(heldInputReleaser); ok {
				if err := releaser.ReleaseHeld(context.Background()); err != nil {
					for _, existing := range m.sessions {
						if existing == s || existing.revoked || !existing.session.GetController() || existing.session.GetRef().GetSurface().GetTarget().GetResourceId() != targetID {
							continue
						}
						existing.revoked, existing.cleanupPending = true, true
						existing.cleanupError = err.Error()
						if existing.captureCancel != nil {
							existing.captureCancel()
						}
						if existing.peerCancel != nil {
							existing.peerCancel()
						}
						if existing.peer != nil {
							if closeErr := existing.peer.Close(); closeErr != nil {
								existing.cleanupError = closeErr.Error()
							}
						}
					}
					return nil, err
				}
			}
			for _, existing := range m.sessions {
				if existing == s || existing.revoked || !existing.session.GetController() {
					continue
				}
				if existing.session.GetRef().GetSurface().GetTarget().GetResourceId() == targetID {
					existing.session.Controller = false
					existing.session.LeaseEpoch++
				}
			}
		}
	}
	s.session.Controller = true
	s.session.LeaseEpoch++
	return cloneState(s), nil
}

// ReleaseControl hands control back while keeping the Device Control session
// alive for observers. The exact current lease is required; a completed
// request can be retried with its original lease binding.
func (m *Manager) ReleaseControl(ctx context.Context, req *desktopv1.ReleaseControlRequest) (*desktopv1.DesktopSession, error) {
	if req == nil || req.GetSession() == nil || strings.TrimSpace(req.GetLeaseId()) == "" || req.GetLeaseEpoch() == 0 {
		return nil, ErrInvalidCall
	}
	m.mu.Lock()
	s, err := m.lookupLocked(req.GetSession())
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	if req.GetLeaseId() != s.session.GetLeaseId() {
		m.mu.Unlock()
		return nil, ErrNotControl
	}
	if !s.session.GetController() {
		if s.releasedLeaseID == req.GetLeaseId() && s.releasedEpoch == req.GetLeaseEpoch() {
			result := cloneState(s)
			m.mu.Unlock()
			return result, nil
		}
		m.mu.Unlock()
		return nil, ErrNotControl
	}
	if req.GetLeaseEpoch() != s.session.GetLeaseEpoch() {
		m.mu.Unlock()
		return nil, ErrStaleEpoch
	}
	releaser, ok := m.provider.(heldInputReleaser)
	if !ok || s.releasing {
		m.mu.Unlock()
		return nil, ErrCleanupPending
	}
	s.releasing = true // closes the mutation gate before draining accepted work
	done := s.actionDone
	if s.actionsInFlight == 0 {
		done = nil
	}
	m.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			m.mu.Lock()
			s.releasing = false
			m.mu.Unlock()
			return nil, ctx.Err()
		}
	}
	if err := releaser.ReleaseHeld(ctx); err != nil {
		m.mu.Lock()
		s.releasing = false
		m.mu.Unlock()
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// Close/revoke may have started while the provider was releasing input.
	if s.revoked || !s.releasing || s.session.GetLeaseEpoch() != req.GetLeaseEpoch() {
		return nil, ErrRevoked
	}
	s.releasedLeaseID, s.releasedEpoch = req.GetLeaseId(), req.GetLeaseEpoch()
	s.session.Controller = false
	s.session.LeaseEpoch++
	s.releasing = false
	return cloneState(s), nil
}

func (m *Manager) hasReleaseInProgressLocked() bool {
	for _, s := range m.sessions {
		if s != nil && s.releasing {
			return true
		}
	}
	return false
}

func (m *Manager) Input(ctx context.Context, req *desktopv1.InputRequest) (*desktopv1.InputReceipt, error) {
	if req == nil {
		return nil, ErrInvalidCall
	}
	m.mu.Lock()
	s, err := m.lookupLocked(req.GetSession())
	if err == nil && (!s.session.GetController() || s.releasing || req.GetLeaseId() != s.session.GetLeaseId()) {
		err = ErrNotControl
	}
	if err == nil && req.GetLeaseEpoch() != s.session.GetLeaseEpoch() {
		err = ErrStaleEpoch
	}
	if err == nil && req.GetDisplayId() != s.session.GetSelectedDisplayId() {
		err = ErrInvalidCall
	}
	if err == nil && req.GetGeometryRevision() == "" {
		err = ErrInvalidCall
	}
	if err == nil && req.GetGeometryRevision() != s.session.GetGeometryRevision() {
		err = ErrStaleEpoch
	}
	if err == nil {
		pointer := req.GetAction().GetPointer()
		if pointer != nil && pointer.GetKind() >= desktopv1.PointerAction_KIND_RELATIVE_MOVE && pointer.GetKind() <= desktopv1.PointerAction_KIND_RELATIVE_UP {
			if !s.relativePointer || pointer.GetDisplayId() != s.session.GetSelectedDisplayId() || !desktopinput.RelativePointer(pointer) {
				err = ErrInvalidCall
			}
		}
	}
	if err == nil {
		s.inFlight++
		s.actionsInFlight++
		if s.actionsInFlight == 1 {
			s.actionDone = make(chan struct{})
		}
	}
	m.mu.Unlock()
	if err != nil {
		return &desktopv1.InputReceipt{CommandId: req.GetCommandId(), Outcome: desktopv1.InputOutcome_INPUT_OUTCOME_REJECTED, ReasonCode: reason(err)}, err
	}
	defer m.finishAction(s)
	if err = m.provider.ApplyInput(ctx, req); err != nil {
		return &desktopv1.InputReceipt{CommandId: req.GetCommandId(), Outcome: desktopv1.InputOutcome_INPUT_OUTCOME_UNKNOWN, ReasonCode: "provider_unconfirmed"}, err
	}
	return &desktopv1.InputReceipt{CommandId: req.GetCommandId(), Outcome: desktopv1.InputOutcome_INPUT_OUTCOME_ACCEPTED, ReasonCode: "applied", ObservedAt: timestamppb.New(m.now())}, nil
}

func (m *Manager) Clipboard(ctx context.Context, req *desktopv1.ClipboardRequest) (*desktopv1.ClipboardReceipt, error) {
	if req == nil || len([]byte(req.GetText())) > MaxClipboardBytes {
		return nil, ErrInvalidCall
	}
	m.mu.Lock()
	s, err := m.lookupLocked(req.GetSession())
	if err == nil && (!s.clipboard || !s.session.GetController() || s.releasing || req.GetLeaseId() != s.session.GetLeaseId()) {
		err = ErrClipboard
	}
	if err == nil && req.GetLeaseEpoch() != s.session.GetLeaseEpoch() {
		err = ErrStaleEpoch
	}
	if err == nil {
		s.inFlight++
		s.actionsInFlight++
		if s.actionsInFlight == 1 {
			s.actionDone = make(chan struct{})
		}
	}
	m.mu.Unlock()
	if err != nil {
		return &desktopv1.ClipboardReceipt{CommandId: req.GetCommandId(), Outcome: desktopv1.InputOutcome_INPUT_OUTCOME_REJECTED, ReasonCode: reason(err)}, err
	}
	defer m.finishAction(s)
	var text string
	if req.GetDirection() == desktopv1.ClipboardDirection_CLIPBOARD_DIRECTION_TO_DESKTOP {
		err = m.provider.WriteClipboard(ctx, req.GetText())
	} else if req.GetDirection() == desktopv1.ClipboardDirection_CLIPBOARD_DIRECTION_FROM_DESKTOP {
		text, err = m.provider.ReadClipboard(ctx)
	} else {
		err = ErrInvalidCall
	}
	if err != nil {
		return &desktopv1.ClipboardReceipt{CommandId: req.GetCommandId(), Outcome: desktopv1.InputOutcome_INPUT_OUTCOME_UNKNOWN, ReasonCode: "provider_unconfirmed"}, err
	}
	return &desktopv1.ClipboardReceipt{CommandId: req.GetCommandId(), Outcome: desktopv1.InputOutcome_INPUT_OUTCOME_ACCEPTED, TextLength: uint32(len([]byte(text))), Text: text, ReasonCode: "transferred", ObservedAt: timestamppb.New(m.now())}, nil
}

func (m *Manager) Close(ctx context.Context, req *desktopv1.CloseSessionRequest) (*desktopv1.CloseSessionResponse, error) {
	return m.closeSession(ctx, req.GetSession(), "", 0)
}

func (m *Manager) RevokeLease(ctx context.Context, req *desktopv1.RevokeSessionRequest) (*desktopv1.CloseSessionResponse, error) {
	if strings.TrimSpace(req.GetLeaseId()) == "" || req.GetLeaseEpoch() == 0 {
		return nil, ErrInvalidCall
	}
	return m.closeSession(ctx, req.GetSession(), req.GetLeaseId(), req.GetLeaseEpoch())
}

func (m *Manager) closeSession(ctx context.Context, ref *commonv1.SessionRef, leaseID string, epoch uint64) (*desktopv1.CloseSessionResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ref == nil || ref.GetSessionId() == "" {
		return nil, ErrInvalidCall
	}
	s, found := m.sessions[ref.GetSessionId()]
	if !found || s == nil {
		return nil, ErrNoSession
	}
	if !proto.Equal(ref, s.session.GetRef()) {
		return nil, ErrInvalidCall
	}
	if leaseID != "" {
		if leaseID != s.session.GetLeaseId() {
			return nil, ErrNotControl
		}
		if epoch != s.session.GetLeaseEpoch() {
			return nil, ErrStaleEpoch
		}
	}
	if err := m.retireLocked(ctx, s); err != nil {
		return nil, err
	}
	return &desktopv1.CloseSessionResponse{Closed: true}, nil
}

func (m *Manager) Revoke(sessionID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reapExpiredLocked("")
	s, ok := m.sessions[sessionID]
	if !ok {
		return false
	}
	_ = m.retireLocked(context.Background(), s)
	return true
}

// Close, signed revocation, expiry and shutdown share one terminal path.
// Revoke authority before draining, then release held input before closing
// an idle provider. A retry after a failed close never repeats a release.
func (m *Manager) retireLocked(ctx context.Context, s *state) error {
	if s.releasing {
		return ErrCleanupPending
	}
	if s.revoked && !s.cleanupPending && s.cleanupError == "" {
		return nil
	}
	s.revoked = true
	s.cleanupPending = true
	if s.captureCancel != nil {
		s.captureCancel()
	}
	if s.peerCancel != nil {
		s.peerCancel()
	}
	if s.peer != nil {
		if err := s.peer.Close(); err != nil {
			s.cleanupError = err.Error()
			return err
		}
	}
	if s.inFlight != 0 || captureRunning(s.captureDone) {
		return ErrCleanupPending
	}
	if s.session.GetController() && !s.heldReleased {
		releaser, ok := m.provider.(heldInputReleaser)
		if !ok {
			s.cleanupError = "provider cannot confirm held-input release"
			return ErrCleanupPending
		}
		if err := releaser.ReleaseHeld(ctx); err != nil {
			s.cleanupError = err.Error()
			return err
		}
		s.heldReleased = true
	}
	if err := m.closeProviderIfIdleLocked(ctx, s.session.GetRef().GetSessionId()); err != nil {
		s.cleanupError = err.Error()
		return err
	}
	s.cleanupPending = false
	s.cleanupError = ""
	return nil
}

func (m *Manager) hasPendingCleanupLocked() bool {
	for _, s := range m.sessions {
		if s != nil && s.cleanupPending {
			return true
		}
	}
	return false
}

func (m *Manager) finishAction(s *state) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s.inFlight--
	s.actionsInFlight--
	if s.actionsInFlight == 0 && s.actionDone != nil {
		close(s.actionDone)
		s.actionDone = nil
	}
}

func (m *Manager) closeProviderIfIdleLocked(ctx context.Context, exceptID string) error {
	if len(m.sharing) > 0 {
		return nil
	}
	for id, current := range m.sessions {
		if id == exceptID {
			continue
		}
		if current.cleanupPending || current.inFlight != 0 || captureRunning(current.captureDone) {
			return nil
		}
		if !current.revoked {
			return nil
		}
	}
	if closer, ok := m.provider.(closableProvider); ok {
		return closer.Close(ctx)
	}
	return nil
}

func (m *Manager) lookupLocked(ref *commonv1.SessionRef) (*state, error) {
	s, err := m.lookupIDLocked(ref.GetSessionId())
	if err != nil {
		return nil, err
	}
	if !proto.Equal(ref, s.session.GetRef()) {
		return nil, ErrNotControl
	}
	return s, nil
}
func (m *Manager) lookupIDLocked(id string) (*state, error) {
	if strings.TrimSpace(id) == "" {
		return nil, ErrInvalidCall
	}
	if m.reapExpiredLocked(id) {
		return nil, ErrRevoked
	}
	s, ok := m.sessions[id]
	if !ok {
		return nil, ErrNoSession
	}
	if s.revoked {
		return nil, ErrRevoked
	}
	return s, nil
}

func (m *Manager) reapExpiredLocked(exceptionID string) bool {
	now := m.now()
	expiredException := false
	for id, s := range m.sessions {
		if s == nil || s.revoked || s.releasing || s.session.GetExpiresAt().AsTime().After(now) {
			continue
		}
		if id == exceptionID {
			expiredException = true
		}
		if m.retireLocked(context.Background(), s) != nil {
			continue
		}
		delete(m.sessions, id)
	}
	return expiredException
}

func cloneSession(in *desktopv1.DesktopSession) *desktopv1.DesktopSession {
	return proto.Clone(in).(*desktopv1.DesktopSession)
}

func cloneState(in *state) *desktopv1.DesktopSession {
	if in == nil || in.session == nil {
		return nil
	}
	out := cloneSession(in.session)
	if in.peer != nil {
		out.TransportStats = in.peer.Stats()
	}
	return out
}
func readinessReason(r *desktopv1.DesktopReadiness, err error) string {
	if err != nil {
		return err.Error()
	}
	if r == nil {
		return "missing"
	}
	return r.GetReasonCode()
}
func reason(err error) string {
	switch {
	case errors.Is(err, ErrStaleEpoch):
		return "stale_epoch"
	case errors.Is(err, ErrClipboard):
		return "clipboard_not_granted"
	case errors.Is(err, ErrNotControl):
		return "controller_required"
	case errors.Is(err, ErrRevoked):
		return "revoked"
	default:
		return "rejected"
	}
}
