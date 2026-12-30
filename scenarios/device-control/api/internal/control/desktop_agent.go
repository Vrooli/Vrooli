package control

import (
	"context"
	"time"

	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/surfaceactivity"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"
)

const desktopTurnLifetime = time.Minute

type checkDesktopGrant = func(context.Context, DeviceTargetRunBinding) (bool, error)

// DesktopAgentTurn has no owner credential or general device control methods.
// Only the verified device agent endpoint dispatches its bounded operations.
// Mutable fields belong to stream.viewer.mu, as does the human lease.
type DesktopAgentTurn struct {
	stream     *DesktopStream
	tab        string
	binding    DeviceTargetRunBinding
	check      checkDesktopGrant
	ctx        context.Context
	cancel     context.CancelFunc
	display    desktopFrame
	firstFrame time.Time
	activity   surfaceactivity.Feed
	observed   chan struct{}
	requested  time.Time
	frame      strategy.Frame
	seen       map[string]bool
	revision   string
	until      time.Time
	busy       bool
}

func (d *DesktopViewer) CanRequestAgent(ctx context.Context) bool {
	return d != nil && d.owner != nil && d.owner.confirmAgent != nil && d.ID() == hostdesktop.ID && d.accepts(ctx)
}

func (s *Service) RequestDesktopTurn(ctx context.Context, binding DeviceTargetRunBinding) (*TurnRequest, error) {
	d := s.desktopViewer.Load()
	if !d.CanRequestAgent(ctx) || binding.TargetID != hostdesktop.ID || !binding.valid() || !time.Now().Before(binding.ExpiresAt) {
		return nil, ErrDeviceTargetLease
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.agentLocked() != nil || d.confirming {
		return nil, ErrDeviceTargetBusy
	}
	now := time.Now()
	if current := d.pending; current != nil && now.Before(current.ExpiresAt) {
		if current.binding != binding {
			return nil, ErrDeviceTargetBusy
		}
		return current, nil
	}
	d.pending = NewTurnRequest(binding, binding.ExpiresAt)
	return d.pending, nil
}

func (d *DesktopViewer) PendingAgent() *TurnRequest {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pending == nil || !time.Now().Before(d.pending.ExpiresAt) {
		return nil
	}
	return d.pending
}

func (d *DesktopViewer) accepts(ctx context.Context) bool {
	return d.rpc != nil && d.lifetime.Err() == nil && d.owner.service.desktopViewer.Load() == d &&
		!coredb.IsTestMode(ctx) && ctx.Err() == nil
}

func (d *DesktopViewer) agentLocked() *DesktopAgentTurn {
	if d.stream == nil {
		return nil
	}
	return d.stream.agent
}

func currentDesktopGrant(ctx context.Context, check checkDesktopGrant, binding DeviceTargetRunBinding) bool {
	if check == nil || ctx.Err() != nil || !time.Now().Before(binding.ExpiresAt) {
		return false
	}
	active, err := check(ctx, binding)
	return active && err == nil && ctx.Err() == nil && time.Now().Before(binding.ExpiresAt)
}

// ShareDesktop consumes exactly one reviewed request. Never hold the viewer
// lock over an Agent Manager call or the native consent dialog.
func (d *DesktopViewer) ShareDesktop(ctx context.Context, requestID, token, epoch, tab string, check checkDesktopGrant) error {
	d.mu.Lock()
	pending, stream, display := d.pending, d.stream, d.frame
	valid := func() bool {
		return d.accepts(ctx) && d.validLocked(token) && d.stream == stream && stream.session.SessionId == epoch &&
			d.frame == display && display.revision != "" && tab != "" && stream.viewers[tab] > 0 && pending != nil &&
			pending.ID == requestID && time.Now().Before(pending.ExpiresAt)
	}
	if d.confirming || d.owner.confirmAgent == nil || !valid() {
		d.mu.Unlock()
		return ErrDeviceTargetLease
	}
	d.confirming = true
	d.pending = nil
	d.mu.Unlock()
	defer func() { d.mu.Lock(); d.confirming = false; d.mu.Unlock() }()
	binding := pending.binding
	if !currentDesktopGrant(ctx, check, binding) {
		return ErrDeviceTargetLease
	}
	// Drain already dispatched effects before asking the person. No forwarded
	// pointer or key (even over a private owner socket) can answer the prompt.
	d.rpc.input.Lock()
	defer d.rpc.input.Unlock()
	if err := d.owner.confirmAgent(ctx, binding.RunID); err != nil {
		return ErrDesktopSharingDeclined
	}
	if !currentDesktopGrant(ctx, check, binding) {
		return ErrDeviceTargetLease
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !valid() {
		return ErrDeviceTargetLease
	}
	end := time.Now().Add(desktopTurnLifetime)
	if binding.ExpiresAt.Before(end) {
		end = binding.ExpiresAt
	}
	if d.expires.Before(end) {
		end = d.expires
	}
	if err := d.openAgentLocked(ctx, binding, display, end, tab, check); err != nil {
		// A transfer with an uncertain result must retire both handles.
		_ = d.stopLocked(ctx)
		return err
	}
	return nil
}

// A delegated actor must never be accepted from the Unix owner or Portal
// APIs. Only this process can bind the exact signed session in this context.
type desktopAgentKey struct{}

func (a *DesktopAgentTurn) actor() string {
	return deviceTargetAgentActorPrefix + a.binding.RunID.String()
}
func (a *DesktopAgentTurn) asAgent(ctx context.Context) context.Context {
	return context.WithValue(ctx, desktopAgentKey{}, a)
}
func (a *DesktopAgentTurn) ID() string                      { return a.stream.session.SessionId }
func (a *DesktopAgentTurn) Binding() DeviceTargetRunBinding { return a.binding }

func (d *DesktopViewer) openAgentLocked(ctx context.Context, binding DeviceTargetRunBinding, display desktopFrame, end time.Time, tab string, check checkDesktopGrant) error {
	a := &DesktopAgentTurn{
		tab: tab, binding: binding, check: check, display: display,
		firstFrame: time.Now().Add(12 * time.Second), seen: map[string]bool{},
	}
	p := d.rpc
	p.mu.Lock()
	defer p.mu.Unlock()
	ttl := time.Until(end)
	if ttl <= 0 || ttl > desktopTurnLifetime || !d.accepts(ctx) {
		return ErrDeviceTargetLease
	}
	previous, err := p.resolve(ctx, d.stream.session)
	if err != nil {
		return ErrDeviceTargetLease
	}
	grant, token, err := d.owner.issue(ctx, a.actor(), end, true, 0, &previous.grant)
	if err != nil {
		return ErrDeviceTargetLease
	}
	signed, err := p.install(ctx, grant, token, "", nil)
	if err != nil {
		return ErrDeviceTargetUnavailable
	}
	delete(p.sessions, previous.grant.Lease.Ref.SessionID)
	d.detachLocked()
	a.stream = &DesktopStream{viewer: d, session: signed.Msg.Session, agent: a, wake: make(chan struct{}, 1), done: make(chan struct{})}
	a.ctx, a.cancel = context.WithDeadline(d.lifetime, end)
	d.stream, d.expires = a.stream, end
	go a.watch()
	return nil
}

func (a *DesktopAgentTurn) watch() {
	timer := time.NewTicker(time.Second)
	defer timer.Stop()
	defer a.revoke()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-timer.C:
			d := a.stream.viewer
			d.mu.Lock()
			ready := (a.frame.Timestamp.IsZero() && time.Now().Before(a.firstFrame)) || a.readyLocked()
			d.mu.Unlock()
			if !ready || !currentDesktopGrant(a.ctx, a.check, a.binding) {
				return
			}
		}
	}
}

func (a *DesktopAgentTurn) revoke() {
	a.cancel()
	d := a.stream.viewer
	d.mu.Lock()
	if d.stream != a.stream {
		d.mu.Unlock()
		return
	}
	stream := d.detachLocked()
	done := make(chan struct{})
	d.retiring = done
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		d.retiring = nil
		close(done)
		d.mu.Unlock()
	}()
	_ = d.stopDetached(context.Background(), stream)
}

func (s *Service) CurrentDesktopAgent(ctx context.Context) *DesktopAgentTurn {
	d := s.desktopViewer.Load()
	if d == nil || !d.accepts(ctx) {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	a := d.agentLocked()
	if a == nil || a.ctx.Err() != nil || !time.Now().Before(d.expires) {
		return nil
	}
	return a
}

func (a *DesktopAgentTurn) readyLocked() bool {
	d := a.stream.viewer
	return d.stream == a.stream && a.ctx.Err() == nil && time.Now().Before(d.expires) &&
		a.stream.viewers[a.tab] > 0 && d.frame.revision != "" && time.Since(a.frame.Timestamp) < 2*time.Second
}

// acceptedFrame is called by the existing Studio frame capture. A desktop
// grant never starts a background screen reader or saves a checkpoint.
func (a *DesktopAgentTurn) acceptedFrame(f strategy.Frame, display desktopFrame) error {
	expected := a.display
	if display.geometry != expected.geometry || display.display != expected.display || display.width != expected.width || display.height != expected.height ||
		f.Timestamp.After(time.Now()) || time.Since(f.Timestamp) > 2*time.Second || a.ctx.Err() != nil {
		a.cancel()
		return ErrDeviceTargetFrame
	}
	a.frame = f
	if a.observed != nil && !f.Timestamp.Before(a.requested) {
		close(a.observed)
		a.observed = nil
	}
	return nil
}

func (a *DesktopAgentTurn) Attach(ctx context.Context) (DeviceTarget, error) {
	d := a.stream.viewer
	d.mu.Lock()
	defer d.mu.Unlock()
	if !a.readyLocked() || !d.accepts(ctx) {
		return DeviceTarget{}, ErrDeviceTargetLease
	}
	return d.targetLocked(ctx), nil
}

func (a *DesktopAgentTurn) Observe(ctx context.Context, revision string) (strategy.Frame, error) {
	d := a.stream.viewer
	d.mu.Lock()
	if !a.readyLocked() || !d.accepts(ctx) || a.busy || revision == "" || len(a.seen) >= 1024 || a.seen[revision] {
		d.mu.Unlock()
		return strategy.Frame{}, ErrDeviceTargetLease
	}
	a.seen[revision] = true
	a.revision = ""
	a.busy = true
	defer func() {
		d.mu.Lock()
		a.busy, a.observed = false, nil
		d.mu.Unlock()
	}()
	observed := make(chan struct{})
	a.observed, a.requested = observed, time.Now()
	select {
	case a.stream.wake <- struct{}{}:
	default:
	}
	d.mu.Unlock()
	// Wait for a new lock-checked picture. A lock, change or stopped viewer
	// cannot expose the last image from just before the request.
	select {
	case <-ctx.Done():
		return strategy.Frame{}, ctx.Err()
	case <-a.ctx.Done():
		return strategy.Frame{}, ErrDeviceTargetLease
	case <-observed:
	}
	if !currentDesktopGrant(ctx, a.check, a.binding) {
		a.revoke()
		return strategy.Frame{}, ErrDeviceTargetLease
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !a.readyLocked() || !d.accepts(ctx) {
		return strategy.Frame{}, ErrDeviceTargetLease
	}
	a.revision = revision
	a.until = time.Now().Add(10 * time.Second)
	out := a.frame
	out.Revision = revision
	return out, nil
}

func (a *DesktopAgentTurn) Input(ctx context.Context, revision string, input DeviceTargetInput) error {
	key := map[string]string{"up": "ArrowUp", "down": "ArrowDown", "left": "ArrowLeft", "right": "ArrowRight", "back": "Escape", "select": "Enter"}[input.Kind]
	if !input.valid() || (input.Kind != "tap" && key == "") {
		return ErrDeviceTargetInput
	}
	d := a.stream.viewer
	d.mu.Lock()
	if !a.readyLocked() || !d.accepts(ctx) || a.busy || revision == "" || a.revision != revision || !time.Now().Before(a.until) {
		d.mu.Unlock()
		return ErrDeviceTargetFrame
	}
	a.revision = ""
	action, err := d.frame.action(key, input)
	if err != nil {
		d.mu.Unlock()
		return err
	}
	a.busy = true
	d.mu.Unlock()
	// The helper rechecks the signed lease and active login at the native
	// mutation boundary. Stop drains the same boundary before takeover.
	effect, cancel := context.WithDeadline(ctx, a.until)
	stop := context.AfterFunc(a.ctx, cancel)
	defer func() { stop(); cancel() }()
	// The request body may have taken time to arrive after HTTP admission.
	// Recheck the signed assignment at dispatch and never retry a spent frame.
	if !currentDesktopGrant(effect, a.check, a.binding) {
		a.revoke()
		return ErrDeviceTargetLease
	}
	err = a.stream.act(effect, revision, action, a.display.geometry)
	d.mu.Lock()
	defer d.mu.Unlock()
	a.busy = false
	if err != nil || ctx.Err() != nil {
		a.cancel()
		return ErrDeviceTargetInputUncertain
	}
	if !a.readyLocked() || !d.accepts(ctx) {
		return ErrDeviceTargetLease
	}
	event := surfaceactivity.Event{Kind: surfaceactivity.Key}
	if input.Kind == "tap" {
		event = surfaceactivity.Event{Kind: surfaceactivity.Click, At: &surfaceactivity.Point{X: *input.X, Y: *input.Y}, Size: &surfaceactivity.Size{Width: input.Width, Height: input.Height}}
	}
	a.activity.Emit(event)
	return nil
}

func (a *DesktopAgentTurn) Release(ctx context.Context) error {
	d := a.stream.viewer
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stream != a.stream || !d.accepts(ctx) {
		return ErrDeviceTargetLease
	}
	return d.stopLocked(ctx)
}

func (d *DesktopViewer) TakeControl(ctx context.Context, epoch string) (DeviceTargetClaim, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	a := d.agentLocked()
	if a == nil || a.ID() != epoch || !d.accepts(ctx) {
		return DeviceTargetClaim{}, ErrDeviceTargetLease
	}
	if err := d.stopLocked(ctx); err != nil {
		return DeviceTargetClaim{}, err
	}
	if err := d.openLocked(ctx, true); err != nil {
		return DeviceTargetClaim{}, err
	}
	return DeviceTargetClaim{DeviceTarget: d.targetLocked(ctx), LeaseToken: d.token}, nil
}

func (d *DesktopViewer) SubscribeActivity(ctx context.Context) (*surfaceactivity.Subscription, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	a := d.agentLocked()
	if a == nil || !a.readyLocked() || !d.accepts(ctx) {
		return nil, ErrDeviceTargetLease
	}
	sub := a.activity.Subscribe()
	if sub == nil {
		return nil, ErrDeviceTargetBusy
	}
	return sub, nil
}
