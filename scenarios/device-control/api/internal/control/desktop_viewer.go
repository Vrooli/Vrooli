package control

import (
	"bytes"
	"context"
	"crypto/subtle"
	"image/png"
	"net"
	"net/http"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	coredb "github.com/vrooli/api-core/database"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop/desktopv1connect"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

var ErrDesktopSharingDeclined = sessions.ErrDesktopSharingDeclined

// DesktopViewer speaks to the registered desktop owner over its private Unix
// listener. The helper still verifies the signed admission for each effect.
// Only an opaque, turn-specific handle ever reaches Studio.
type DesktopViewer struct {
	lifetime   context.Context
	rpc        *desktopOwnerRPC
	pending    *TurnRequest
	confirming bool
	portal     bool
	owner      *LocalDesktopAdmission
	client     desktopv1connect.DesktopOwnerServiceClient
	mu         sync.Mutex
	stream     *DesktopStream
	retiring   chan struct{}
	token      string
	expires    time.Time
	frame      desktopFrame
}
type desktopFrame struct {
	revision, geometry, display string
	width, height               int
}

func newDesktopViewer(owner *LocalDesktopAdmission, listener *net.UnixListener, timeout time.Duration) (*DesktopViewer, *http.Transport) {
	address := listener.Addr().String()
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", address)
	}, IdleConnTimeout: 10 * time.Second}
	client := desktopv1connect.NewDesktopOwnerServiceClient(&http.Client{Transport: transport, Timeout: timeout}, "http://desktop-owner", connect.WithReadMaxBytes(33<<20))
	return &DesktopViewer{owner: owner, client: client}, transport
}

// LocalDesktop never elevates an arbitrary signed-in account or TCP caller
// into a private Unix peer. Account-pinned desktop access uses the existing
// DesktopAccountService with per-request account proof.
func (s *Service) LocalDesktop(ctx context.Context) *DesktopViewer {
	if !operator.Local(ctx) || coredb.IsTestMode(ctx) {
		return nil
	}
	return s.desktopViewer.Load()
}
func (d *DesktopViewer) ID() string { return d.owner.deviceID }

func (d *DesktopViewer) validLocked(token string) bool {
	return d.stream != nil && token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(d.token)) == 1 && time.Now().Before(d.expires)
}
func (d *DesktopViewer) targetLocked(ctx context.Context) DeviceTarget {
	v := DeviceTarget{ID: d.ID(), Name: "Local desktop", DesktopPortal: d.portal, Kind: "desktop", Availability: "ready", CanObserve: true, CanControl: true, Driver: "idle"}
	if agent := d.agentLocked(); agent != nil {
		expires := d.expires
		v.Driver, v.ControlID, v.LeaseExpires, v.AgentRunID = "agent", agent.ID(), &expires, agent.binding.RunID.String()
	} else if d.validLocked(d.token) {
		expires := d.expires
		v.Driver, v.ControlID, v.LeaseExpires = "human", d.stream.session.SessionId, &expires
	} else {
		v = d.owner.service.targetDriver(ctx, "", v)
		v.ControlID = ""
	}
	return v
}
func (d *DesktopViewer) State(ctx context.Context) DeviceTarget {
	d.mu.Lock()
	defer d.mu.Unlock()
	target := d.targetLocked(ctx)
	reg, err := d.owner.registration(ctx)
	if err != nil || reg.Surface != d.owner.surface || reg.SessionID == "" || reg.HelperID == "" {
		target.Availability, target.CanObserve, target.CanControl = "offline", false, false
	}
	return target
}

// lockForOpen returns holding mu on success. Check for retirement under the
// same lock used to admit a stream so revocation cannot start in between.
func (d *DesktopViewer) lockForOpen(ctx context.Context) error {
	for {
		d.mu.Lock()
		if err := ctx.Err(); err != nil {
			d.mu.Unlock()
			return err
		}
		done := d.retiring
		if done == nil {
			return nil
		}
		d.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (d *DesktopViewer) openLocked(ctx context.Context, control bool) error {
	if agent := d.agentLocked(); agent != nil {
		if control || agent.ctx.Err() != nil || !time.Now().Before(d.expires) {
			return ErrDeviceTargetBusy
		}
		return nil
	}
	if d.stream != nil && time.Now().Before(d.expires) {
		if d.token != "" || !control {
			return nil
		}
		if err := d.stopLocked(ctx); err != nil {
			return err
		}
	}
	s, err := d.openSession(ctx, control)
	if err != nil {
		return err
	}
	if d.stream != nil {
		close(d.stream.done)
	}
	d.stream = &DesktopStream{viewer: d, session: s.Session, wake: make(chan struct{}, 1), done: make(chan struct{})}
	d.expires, d.token, d.frame = s.ExpiresAt.AsTime(), "", desktopFrame{}
	if control {
		d.token = uuid.NewString()
	}
	return nil
}

func (d *DesktopViewer) openSession(ctx context.Context, control bool) (*desktopv1.OwnerOpenResponse, error) {
	ttl := uint32(45)
	if control {
		ttl = 300
	}
	intent := &desktopv1.OwnerOpenRequest{Surface: d.owner.surface.Proto(), Control: control, TtlSeconds: ttl, RequestId: uuid.NewString()}
	opened, err := d.client.Open(ctx, connect.NewRequest(intent))
	if err != nil || opened == nil || opened.Msg == nil || opened.Msg.Session.GetSessionId() == "" || opened.Msg.Control != control || !opened.Msg.ExpiresAt.IsValid() || !time.Now().Before(opened.Msg.ExpiresAt.AsTime()) {
		d.cancelOpen(ctx, intent)
		return nil, ErrDeviceTargetUnavailable
	}
	return opened.Msg, nil
}

// If the client disconnected after admission, reconcile the same request ID.
// This fences late arrivals and can close the original grant without replaying
// admission or guessing which desktop session belongs to this viewer.
func (d *DesktopViewer) cancelOpen(ctx context.Context, intent *desktopv1.OwnerOpenRequest) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	result, err := d.client.ReconcileOpen(cleanup, connect.NewRequest(intent))
	if err != nil || result == nil || result.Msg == nil || result.Msg.RequestId != intent.RequestId || result.Msg.State != "forwarding" || result.Msg.Session.GetSessionId() == "" {
		return
	}
	_, _ = d.client.Stop(cleanup, connect.NewRequest(&desktopv1.OwnerStopRequest{Session: result.Msg.Session}))
}

func (d *DesktopViewer) Claim(ctx context.Context, token string) (DeviceTargetClaim, error) {
	if err := d.lockForOpen(ctx); err != nil {
		return DeviceTargetClaim{}, err
	}
	defer d.mu.Unlock()
	if token != "" {
		if !d.validLocked(token) {
			return DeviceTargetClaim{}, ErrDeviceTargetLease
		}
	} else {
		if d.validLocked(d.token) {
			return DeviceTargetClaim{}, ErrDeviceTargetBusy
		}
		if err := d.openLocked(ctx, true); err != nil {
			return DeviceTargetClaim{}, err
		}
	}
	// Signed admissions have a fixed expiry. A heartbeat cannot silently
	// create a fresh helper session after the operator's authority expires.
	return DeviceTargetClaim{DeviceTarget: d.targetLocked(ctx), LeaseToken: d.token}, nil
}

func (d *DesktopViewer) HumanTurn(token string) (string, time.Time, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.validLocked(token) {
		return "", time.Time{}, ErrDeviceTargetLease
	}
	return d.stream.session.SessionId, d.expires, nil
}

func (d *DesktopViewer) detachLocked() *DesktopStream {
	stream := d.stream
	close(stream.done)
	if a := stream.agent; a != nil {
		a.cancel()
		a.activity.Reset()
		a.frame = strategy.Frame{}
	}
	d.stream, d.token, d.frame = nil, "", desktopFrame{}
	return stream
}

func (d *DesktopViewer) stopLocked(ctx context.Context) error {
	return d.stopDetached(ctx, d.detachLocked())
}

// stopDetached retires one already detached stream. Autonomous revocation
// releases the viewer mutex before this bounded owner RPC so liveness and
// status reads never block behind disk-backed helper cleanup.
func (d *DesktopViewer) stopDetached(ctx context.Context, stream *DesktopStream) error {
	ref := stream.session
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	req := connect.NewRequest(&desktopv1.OwnerStopRequest{Session: ref})
	var err error
	if a := stream.agent; a != nil {
		_, err = d.rpc.Stop(a.asAgent(cleanup), req)
	} else {
		_, err = d.client.Stop(cleanup, req)
	}
	if err != nil {
		return ErrDeviceTargetUnavailable
	}
	return nil
}
func (d *DesktopViewer) Release(ctx context.Context, token string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.validLocked(token) {
		return ErrDeviceTargetLease
	}
	return d.stopLocked(ctx)
}

// A DesktopStream follows a single viewing or control turn. Only a local,
// passive viewer can switch between signed observation sessions. Switching
// between viewing and driving always retires the stream and frame revision.
type DesktopStream struct {
	agent   *DesktopAgentTurn
	viewer  *DesktopViewer
	session *commonv1.SessionRef
	capture sync.Mutex
	wake    chan struct{}
	done    chan struct{}
	viewers map[string]int // per tab, guarded by viewer.mu
	local   bool           // every subscriber is the current machine's operator
}

func (d *DesktopViewer) Frame(ctx context.Context) (strategy.Frame, error) {
	if err := d.lockForOpen(ctx); err != nil {
		return strategy.Frame{}, err
	}
	err := d.openLocked(ctx, false)
	stream := d.stream
	d.mu.Unlock()
	if err != nil {
		return strategy.Frame{}, err
	}
	return stream.observe(ctx)
}

// Subscribe tracks the approving Studio tab separately from other observers.
// An empty tab identifies an ordinary viewer and cannot sustain an agent turn.
func (d *DesktopViewer) Subscribe(ctx context.Context, tab string) (*DesktopStream, func(), error) {
	if err := d.lockForOpen(ctx); err != nil {
		return nil, nil, err
	}
	defer d.mu.Unlock()
	if err := d.openLocked(ctx, false); err != nil {
		return nil, nil, err
	}
	s := d.stream
	if s.viewers == nil {
		s.viewers = make(map[string]int)
		s.local = true
	}
	s.local = s.local && d.owner.service.LocalDesktop(ctx) == d
	s.viewers[tab]++
	return s, sync.OnceFunc(func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		s.viewers[tab]--
		if s.viewers[tab] == 0 {
			delete(s.viewers, tab)
		}
		if d.stream == s && d.token == "" && (len(s.viewers) == 0 || s.agent != nil && s.agent.tab == tab && s.viewers[tab] == 0) {
			_ = d.stopLocked(ctx)
		}
	}), nil
}

func (s *DesktopStream) Done() <-chan struct{} { return s.done }

func (s *DesktopStream) Current(revision string) bool {
	d := s.viewer
	d.mu.Lock()
	defer d.mu.Unlock()
	return s.currentLocked() && revision != "" && d.frame.revision == revision
}

func (s *DesktopStream) currentLocked() bool {
	d := s.viewer
	return d.stream == s && time.Now().Before(d.expires) && (!s.local || d.accepts(d.lifetime))
}

// prepareObservation runs under capture, before reading the next frame.
// Overlap two independently signed view-only grants briefly. A failed
// replacement ends the stream, exactly like any other capture failure.
func (s *DesktopStream) prepareObservation(ctx context.Context) error {
	d := s.viewer
	d.mu.Lock()
	defer d.mu.Unlock()
	if !s.currentLocked() {
		return ErrDeviceTargetLease
	}
	// Leave room for an idle capture interval and a slow helper. Neither
	// the old expiry nor the owner's independent liveness check can move.
	if !s.local || len(s.viewers) == 0 || d.portal || d.token != "" || s.agent != nil || time.Until(d.expires) > 3*time.Second {
		return nil
	}
	if err := s.replaceObserverLocked(ctx); err != nil {
		// No queued frame on this stream may outlive a failed handoff.
		d.frame = desktopFrame{}
		return err
	}
	return nil
}

func (s *DesktopStream) replaceObserverLocked(ctx context.Context) error {
	d := s.viewer
	ctx, cancel := context.WithDeadline(ctx, d.expires)
	defer cancel()
	old, err := d.localObserver(ctx, s.session)
	if err != nil {
		return err
	}
	reg, err := d.owner.registration(ctx)
	if err != nil || reg.Surface != old.Ref.Surface || reg.SessionID != old.Ref.DesktopSessionID || reg.HelperID != old.HelperID {
		return ErrDeviceTargetLease
	}
	next, err := d.openSession(ctx, false)
	if err != nil {
		return err
	}
	// Stop validates the old grant again. Never allow a denied or revoked
	// admission to cross the boundary, even if a new Open was successful.
	fresh, err := d.localObserver(ctx, next.Session)
	if err == nil && fresh.Ref.DesktopSessionID == old.Ref.DesktopSessionID && fresh.HelperID == old.HelperID &&
		fresh.Epoch > old.Epoch && fresh.ExpiresAt.After(old.ExpiresAt) {
		_, err = d.client.Stop(ctx, connect.NewRequest(&desktopv1.OwnerStopRequest{Session: s.session}))
		if err == nil && ctx.Err() == nil && s.currentLocked() {
			// The passive revision stays valid only for the same display and
			// geometry. Watch verifies the next capture before publishing it.
			// Claim always retires this stream before accepting any input.
			s.session, d.expires = next.Session, next.ExpiresAt.AsTime()
			return nil
		}
	}
	cleanup, done := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer done()
	_, _ = d.client.Stop(cleanup, connect.NewRequest(&desktopv1.OwnerStopRequest{Session: next.Session}))
	return ErrDeviceTargetLease
}

// A device ID or an unchanged screen size cannot identify a desktop login.
func (d *DesktopViewer) localObserver(ctx context.Context, session *commonv1.SessionRef) (sessions.DesktopLease, error) {
	rpc := d.rpc
	rpc.mu.Lock()
	defer rpc.mu.Unlock()
	s, err := rpc.resolve(ctx, session)
	grant := s.grant
	lease := grant.Lease
	if err != nil || grant.Insertion != nil || lease.Control || grant.Principal != d.owner.principal ||
		lease.Actor != d.owner.principal.String() || lease.Ref.Surface != d.owner.surface {
		return sessions.DesktopLease{}, ErrDeviceTargetLease
	}
	return lease, nil
}

func (s *DesktopStream) observe(ctx context.Context) (strategy.Frame, error) {
	s.capture.Lock()
	defer s.capture.Unlock()
	select {
	case <-ctx.Done():
		return strategy.Frame{}, ctx.Err()
	case <-s.done:
		return strategy.Frame{}, ErrDeviceTargetLease
	default:
	}
	if err := s.prepareObservation(ctx); err != nil {
		return strategy.Frame{}, err
	}
	// Never hold the input mutex across a capture. The helper serializes
	// native operations, and a late reply cannot advance a retired session.
	request := connect.NewRequest(&desktopv1.OwnerObserveRequest{Session: s.session})
	observe := s.viewer.client.Observe
	if a := s.agent; a != nil {
		if a.ctx.Err() != nil {
			return strategy.Frame{}, ErrDeviceTargetLease
		}
		observe = s.viewer.rpc.Observe
		ctx = a.asAgent(ctx)
	}
	image, err := observe(ctx, request)
	d := s.viewer
	d.mu.Lock()
	defer d.mu.Unlock()
	if ctx.Err() != nil {
		return strategy.Frame{}, ctx.Err()
	}
	if !s.currentLocked() {
		return strategy.Frame{}, ErrDeviceTargetLease
	}
	if err != nil || image == nil || image.Msg == nil {
		d.frame = desktopFrame{}
		if s.agent != nil {
			s.agent.cancel()
		}
		if d.portal && connect.CodeOf(err) == connect.CodeFailedPrecondition {
			return strategy.Frame{}, ErrDesktopSharingDeclined
		}
		return strategy.Frame{}, ErrDeviceTargetUnavailable
	}
	v := image.Msg
	dim, err := png.DecodeConfig(bytes.NewReader(v.Png))
	if err != nil || dim.Width != int(v.Width) || dim.Height != int(v.Height) || v.DisplayId == "" || v.GeometryRevision == "" || !v.CapturedAt.IsValid() {
		d.frame = desktopFrame{}
		if s.agent != nil {
			s.agent.cancel()
		}
		return strategy.Frame{}, ErrDeviceTargetFrame
	}
	if d.frame.geometry != v.GeometryRevision || d.frame.display != v.DisplayId || d.frame.width != dim.Width || d.frame.height != dim.Height {
		d.frame = desktopFrame{revision: uuid.NewString(), geometry: v.GeometryRevision, display: v.DisplayId, width: dim.Width, height: dim.Height}
	}
	frame := strategy.Frame{Width: dim.Width, Height: dim.Height, MediaType: "image/png", Bytes: v.Png, Timestamp: v.CapturedAt.AsTime(), Revision: d.frame.revision}
	if s.agent != nil {
		if err := s.agent.acceptedFrame(frame, d.frame); err != nil {
			return strategy.Frame{}, err
		}
	}
	return frame, nil
}

// Watch emits the helper PNG directly. A changing desktop is sampled at up
// to 20 fps. Idle displays back off, with an immediate sample on applied input.
func (s *DesktopStream) Watch(ctx context.Context, publish func(strategy.Frame)) error {
	var previous strategy.Frame
	var idle int
	for {
		start := time.Now()
		frame, err := s.observe(ctx)
		if err != nil {
			return err
		}
		if previous.Revision != "" && previous.Revision != frame.Revision {
			return ErrDeviceTargetFrame
		}
		publish(frame)
		if bytes.Equal(frame.Bytes, previous.Bytes) {
			idle++
		} else {
			idle = 0
		}
		previous = frame
		interval := 50 * time.Millisecond
		if idle >= 4 {
			interval = 250 * time.Millisecond
		}
		wait := time.NewTimer(max(5*time.Millisecond, interval-time.Since(start)))
		select {
		case <-ctx.Done():
			wait.Stop()
			return ctx.Err()
		case <-s.done:
			wait.Stop()
			return ErrDeviceTargetLease
		case <-s.wake:
			wait.Stop()
			idle = 0
		case <-wait.C:
		}
	}
}

func (d *DesktopViewer) Input(ctx context.Context, token, revision, key string, tap DeviceTargetInput) error {
	return d.Event(ctx, token, revision, DesktopInput{
		Kind: tap.Kind, Key: key, X: tap.X, Y: tap.Y, EndX: tap.EndX, EndY: tap.EndY,
		Width: tap.Width, Height: tap.Height, DurationMS: tap.DurationMS,
	})
}

func (frame desktopFrame) action(key string, tap DeviceTargetInput) (*desktopv1.Action, error) {
	actions, err := frame.actions(DesktopInput{
		Kind: tap.Kind, Key: key, X: tap.X, Y: tap.Y, EndX: tap.EndX, EndY: tap.EndY,
		Width: tap.Width, Height: tap.Height, DurationMS: tap.DurationMS,
	})
	if err != nil {
		return nil, err
	}
	if len(actions) != 1 {
		return nil, ErrDeviceTargetInput
	}
	return actions[0], nil
}
func (s *DesktopStream) act(ctx context.Context, id string, action *desktopv1.Action, geometry string) error {
	act := s.viewer.client.Act
	if s.agent != nil {
		if s.agent.ctx.Err() != nil {
			return ErrDeviceTargetLease
		}
		act = s.viewer.rpc.Act
		ctx = s.agent.asAgent(ctx)
	}
	result, err := act(ctx, connect.NewRequest(&desktopv1.OwnerActRequest{Session: s.session, CommandId: id, GeometryRevision: geometry, Action: action}))
	if err != nil || result == nil || result.Msg == nil || result.Msg.Receipt.GetCommandId() != id || result.Msg.Receipt.GetOutcome() != "applied" {
		return ErrDeviceTargetInputUncertain
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return nil
}
