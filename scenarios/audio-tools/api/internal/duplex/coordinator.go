package duplex

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	hostedadmission "github.com/vrooli/api-core/hostedadmission"

	"github.com/google/uuid"

	"audio-tools/internal/session"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
)

// CoordinatorConfig composes routes, providers and hosted admission. With no
// Admission, only the local route can open; hosted requests fail closed.
type CoordinatorConfig struct {
	Registry               *ProviderRegistry
	Admission              ReservingAdmission
	Routes                 []Route
	ConsentRecheckInterval time.Duration
	Clock                  func() time.Time
	NewTrace               func(sessionID, routeID, providerID, modelID string, startedAt time.Time) TraceCollector
}

// Coordinator selects a route, admits hosted sessions, owns the session bus
// and exposes the conversation trace.
type Coordinator struct {
	registry     *ProviderRegistry
	admission    ReservingAdmission
	routes       []Route
	routeByID    map[string]Route
	recheckAfter time.Duration
	clock        func() time.Time
	newTrace     func(sessionID, routeID, providerID, modelID string, startedAt time.Time) TraceCollector
	handlesMu    sync.RWMutex
	handles      map[string]*Handle
}

func NewCoordinator(cfg CoordinatorConfig) (*Coordinator, error) {
	if cfg.Registry == nil {
		return nil, errors.New("audio-tools/duplex: coordinator requires a provider registry")
	}
	if len(cfg.Routes) == 0 {
		return nil, errors.New("audio-tools/duplex: coordinator requires at least one route")
	}
	clock := cfg.Clock
	if clock == nil {
		clock = time.Now
	}
	recheck := cfg.ConsentRecheckInterval
	if recheck <= 0 {
		recheck = 30 * time.Second
	}
	byID := make(map[string]Route, len(cfg.Routes))
	defaults := 0
	for _, route := range cfg.Routes {
		if route.ID == "" {
			return nil, errors.New("audio-tools/duplex: route has an empty id")
		}
		if _, dup := byID[route.ID]; dup {
			return nil, fmt.Errorf("audio-tools/duplex: duplicate route id %q", route.ID)
		}
		if route.Kind != RouteLocal && route.Kind != RouteHosted || route.Default && route.Kind != RouteLocal {
			return nil, fmt.Errorf("audio-tools/duplex: invalid route kind or nonlocal default %q", route.ID)
		}
		if route.Default {
			defaults++
		}
		byID[route.ID] = route
	}
	if defaults != 1 {
		return nil, errors.New("audio-tools/duplex: exactly one default (local) route is required")
	}
	return &Coordinator{
		registry: cfg.Registry, admission: cfg.Admission, routes: append([]Route(nil), cfg.Routes...),
		routeByID: byID, recheckAfter: recheck, clock: clock, newTrace: cfg.NewTrace, handles: make(map[string]*Handle),
	}, nil
}

// Routes returns the mounted route table with live configuration status.
func (c *Coordinator) Routes() []Route {
	out := make([]Route, 0, len(c.routes))
	for _, route := range c.routes {
		route.Configured = false
		if reg, ok := c.registry.Resolve(route.ProviderID); ok && reg.Provider != nil {
			route.Configured = true
			if route.ModelID == "" {
				route.ModelID = reg.ModelID
			}
		}
		if route.Kind == RouteHosted {
			route.RequiresConsent = true
			route.RequiresWallet = true
			route.RequiresCapacity = true
			if c.admission == nil || route.MinBudgetMicros == 0 || route.MaxBudgetMicros < route.MinBudgetMicros {
				route.Configured = false
			}
		}
		out = append(out, route)
	}
	return out
}

// RouteFor resolves the route a request would select without opening a
// session or contacting admission or a provider.
func (c *Coordinator) RouteFor(request Request) (Route, error) { return c.selectRoute(request) }

// HostedAdmissionConfigured reports whether hosted routes are wired to the
// shared consent, capacity and wallet admission boundary.
func (c *Coordinator) HostedAdmissionConfigured() bool { return c != nil && c.admission != nil }

// SetConsentRecheckInterval sets the active-consent revalidation cadence.
func (c *Coordinator) SetConsentRecheckInterval(d time.Duration) {
	if c != nil && d > 0 {
		c.recheckAfter = d
	}
}

func (c *Coordinator) selectRoute(request Request) (Route, error) {
	if request.RouteID != "" {
		route, ok := c.routeByID[request.RouteID]
		if !ok {
			return Route{}, ErrUnknownRoute
		}
		return route, nil
	}
	if request.ProviderID != "" {
		for _, route := range c.routes {
			if route.ProviderID == request.ProviderID {
				return route, nil
			}
		}
		return Route{}, ErrUnknownRoute
	}
	for _, route := range c.routes {
		if route.Default {
			return route, nil
		}
	}
	return Route{}, ErrUnknownRoute
}

// Open starts one conversation. The requested route is exact; there is no
// fallback to another provider. Hosted routes reserve capacity and wallet
// spend and verify consent before any provider contact.
func (c *Coordinator) Open(ctx context.Context, request Request) (*Handle, error) {
	if ctx == nil {
		return nil, ErrNilContext
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	route, err := c.selectRoute(request)
	if err != nil {
		return nil, err
	}
	providerReq := request
	if providerReq.RouteID == "" {
		providerReq.RouteID = route.ID
	}
	if providerReq.ProviderID == "" {
		providerReq.ProviderID = route.ProviderID
	} else if providerReq.ProviderID != route.ProviderID {
		return nil, ErrProviderMismatch
	}
	if providerReq.Model == "" {
		providerReq.Model = route.ModelID
	} else if route.ModelID != "" && providerReq.Model != route.ModelID {
		return nil, ErrProviderMismatch
	}
	registration, ok := c.registry.Resolve(route.ProviderID)
	if !ok || registration.Provider == nil {
		return nil, ErrRouteUnavailable
	}
	if route.Kind == RouteHosted {
		if c.admission == nil {
			return nil, ErrNilAdmission
		}
		if providerReq.BudgetMicros < route.MinBudgetMicros {
			return nil, ErrSessionBudgetRequired
		}
		if route.MaxBudgetMicros != 0 && providerReq.BudgetMicros > route.MaxBudgetMicros {
			return nil, ErrSessionBudgetTooLarge
		}
		if err := c.admission.Authorize(ctx, providerReq); err != nil {
			return nil, err
		}
	}

	now := c.clock().UTC()
	id := uuid.NewString()
	var collector TraceCollector = noopTrace{}
	if c.newTrace != nil {
		if trace := c.newTrace(id, route.ID, route.ProviderID, providerReq.Model, now); trace != nil {
			collector = trace
		}
	}
	h := &Handle{
		id: id, coordinator: c, route: route, request: providerReq, clock: c.clock, collector: collector,
		done: make(chan struct{}), providerCtxCancel: func() {},
	}
	if principal, ok := identity.PrincipalFromContext(ctx); ok {
		h.consentPrincipal = principal
		h.hasConsentPrincipal = true
	}
	if bearer, ok := hostedadmission.HumanBearer(ctx); ok {
		h.consentBearer = bearer
	}
	h.session = session.New(session.Options{
		Transport: "duplex", Voice: providerReq.Voice, Language: providerReq.Language,
		Clock: schedule.System(),
		CancelHook: func(reason session.BargeInReason, eventID string) {
			h.cancelProvider(reason, eventID)
		},
	})
	h.startCollector()

	var reservation Reservation
	if route.Kind == RouteHosted {
		reservation, err = c.admission.Reserve(ctx, providerReq)
		if err != nil {
			h.closeLocal("admission-failed")
			return nil, err
		}
		if reservation == nil {
			h.closeLocal("admission-failed")
			return nil, ErrReservationRequired
		}
		h.reservation = reservation
		if err := reservation.Dispatch(ctx); err != nil {
			_ = reservation.RetainUncertain(context.WithoutCancel(ctx))
			h.closeLocal("dispatch-refused")
			return nil, err
		}
		h.dispatched = true
		revalidate := false
		if req, ok := c.admission.(ActiveConsentRequirement); ok && req.RequiresActiveConsentRevalidation(providerReq) {
			if _, ok := c.admission.(ActiveConsentAdmission); !ok {
				_ = reservation.RetainUncertain(context.WithoutCancel(ctx))
				h.closeLocal("consent-revalidator-missing")
				return nil, ErrConsentRevalidatorReq
			}
			revalidate = true
		}
		if revalidate {
			checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := c.admission.(ActiveConsentAdmission).RevalidateConsent(checkCtx, providerReq)
			cancel()
			if err != nil {
				_ = reservation.RetainUncertain(context.WithoutCancel(ctx))
				h.closeLocal("consent-invalid")
				return nil, ErrConsentInvalid
			}
		}
	}
	if err := ctx.Err(); err != nil {
		if reservation != nil {
			_ = reservation.RetainUncertain(context.WithoutCancel(ctx))
		}
		h.closeLocal("context-canceled")
		return nil, err
	}

	providerCtx, cancel := context.WithCancel(context.Background())
	h.providerCtx = providerCtx
	h.providerCtxCancel = cancel
	conn, err := registration.Provider.Open(providerCtx, providerReq, h)
	if err != nil {
		if reservation != nil {
			_ = reservation.RetainUncertain(context.WithoutCancel(ctx))
		}
		h.closeLocal("provider-start-failed")
		return nil, err
	}
	if conn == nil {
		if reservation != nil {
			_ = reservation.RetainUncertain(context.WithoutCancel(ctx))
		}
		h.closeLocal("provider-start-failed")
		return nil, errors.New("audio-tools/duplex: provider returned a nil connection")
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		_ = conn.Close()
		return nil, ErrSessionClosed
	}
	h.conn = conn
	h.mu.Unlock()
	c.handlesMu.Lock()
	c.handles[id] = h
	c.handlesMu.Unlock()
	if route.Kind == RouteHosted && c.admission != nil {
		if req, ok := c.admission.(ActiveConsentRequirement); ok && req.RequiresActiveConsentRevalidation(providerReq) {
			go h.monitorConsent()
		}
	}
	return h, nil
}

// Resume returns a live conversation by session ID for a dropped client
// connection. It never opens a provider; the server-side session owns state.
func (c *Coordinator) Resume(sessionID string) (*Handle, bool) {
	c.handlesMu.RLock()
	defer c.handlesMu.RUnlock()
	h, ok := c.handles[sessionID]
	return h, ok
}

// Handle is one live conversation: session event bus, provider connection,
// admission hold and retained conversation trace.
type Handle struct {
	id                string
	coordinator       *Coordinator
	route             Route
	request           Request
	clock             func() time.Time
	collector         TraceCollector
	session           *session.Session
	collectorDone     chan struct{}
	providerCtx       context.Context
	providerCtxCancel context.CancelFunc

	mu                  sync.Mutex
	conn                Connection
	closed              bool
	closeOnce           sync.Once
	done                chan struct{}
	reservation         Reservation
	dispatched          bool
	consentPrincipal    identity.Principal
	hasConsentPrincipal bool
	consentBearer       string
}

func (h *Handle) ID() string                { return h.id }
func (h *Handle) Route() Route              { return h.route }
func (h *Handle) Session() *session.Session { return h.session }
func (h *Handle) OperationID() string {
	if h.reservation == nil {
		return ""
	}
	return h.reservation.OperationID()
}

func (h *Handle) startCollector() {
	ctx := context.Background()
	key, ch, err := h.session.Subscribe(ctx, 1024)
	if err != nil {
		return
	}
	h.collectorDone = make(chan struct{})
	go func() {
		defer close(h.collectorDone)
		for evt := range ch {
			h.collector.Observe(evt)
		}
		_ = key
	}()
}

// Emit implements Sink and feeds provider events into the session bus.
func (h *Handle) Emit(event Event) {
	if event.Err != nil {
		h.session.EmitEvent(session.SessionEvent{Type: session.EventProviderError, ProviderError: &session.ProviderError{Message: event.Err.Error()}})
		go h.Close("provider-error")
		return
	}
	evt := event.Value
	if evt.EventID == "" {
		evt.EventID = uuid.NewString()
	}
	if evt.SessionID == "" {
		evt.SessionID = h.id
	}
	if evt.EmittedAt.IsZero() {
		evt.EmittedAt = h.clock().UTC()
	}
	switch evt.Type {
	case session.EventAudioResponseStarted:
		if evt.AudioResponseStarted != nil {
			h.session.MarkInflight(evt.AudioResponseStarted.ResponseID)
		}
	case session.EventAudioResponseFinished:
		if evt.AudioResponseFinished != nil {
			h.session.ClearInflight(evt.AudioResponseFinished.ResponseID)
		}
	case session.EventClosed:
		go h.Close("provider-closed")
	}
	h.session.EmitEvent(evt)
}

// CanResume checks the original owner before replaying a transcript or
// attaching a microphone. Recheck hosted permission without reserving again.
func (h *Handle) CanResume(ctx context.Context) bool {
	owner := h.consentPrincipal
	if !h.hasConsentPrincipal || !owner.Verified {
		return h.route.Kind == RouteLocal && !h.hasConsentPrincipal
	}
	caller, ok := identity.PrincipalFromContext(ctx)
	if !ok || !caller.Verified || caller.Subject == "" || owner.Subject != caller.Subject ||
		owner.Kind != caller.Kind || owner.Source != caller.Source ||
		owner.Realm != caller.Realm || owner.Issuer != caller.Issuer {
		return false
	}
	return h.route.Kind == RouteLocal || h.coordinator.admission.Authorize(ctx, h.request) == nil
}

// RequestBargeIn implements BargeInSink.
func (h *Handle) RequestBargeIn(reason session.BargeInReason) {
	h.session.BargeIn(reason)
}

// RecordVoice implements TimelineSink.
func (h *Handle) RecordVoice(at time.Time) { h.collector.RecordVoice(at) }

// RecordPlaybackStop implements TimelineSink.
func (h *Handle) RecordPlaybackStop(at time.Time) { h.collector.RecordPlaybackStop(at) }

func (h *Handle) cancelProvider(reason session.BargeInReason, eventID string) {
	h.mu.Lock()
	conn := h.conn
	h.mu.Unlock()
	if conn == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = conn.Cancel(ctx, reason, eventID)
}

func (h *Handle) SendAudio(ctx context.Context, frame session.AudioFrame) error {
	h.mu.Lock()
	conn := h.conn
	closed := h.closed
	h.mu.Unlock()
	if closed || conn == nil {
		return ErrSessionClosed
	}
	return conn.SendAudio(ctx, frame)
}

func (h *Handle) SendText(ctx context.Context, text string) error {
	h.mu.Lock()
	conn := h.conn
	closed := h.closed
	h.mu.Unlock()
	if closed || conn == nil {
		return ErrSessionClosed
	}
	return conn.SendText(ctx, text)
}

func (h *Handle) BargeIn(reason session.BargeInReason) {
	// An explicit interruption can arrive before the first playable
	// frame, while the session still has no inflight playback marker.
	h.mu.Lock()
	pending, ok := h.conn.(interface{ stopPending() })
	h.mu.Unlock()
	if ok {
		pending.stopPending()
	}
	h.session.BargeIn(reason)
}

func (h *Handle) Subscribe(ctx context.Context, buffer int) (string, <-chan session.SessionEvent, error) {
	return h.session.Subscribe(ctx, buffer)
}

func (h *Handle) SubscribeFrom(ctx context.Context, buffer int, fromEventID string) (string, <-chan session.SessionEvent, error) {
	return h.session.SubscribeFrom(ctx, buffer, fromEventID)
}

// Collector returns the configured conversation trace collector.
func (h *Handle) Collector() TraceCollector { return h.collector }

func (h *Handle) monitorConsent() {
	ticker := time.NewTicker(h.coordinator.recheckAfter)
	defer ticker.Stop()
	for {
		select {
		case <-h.done:
			return
		case <-h.providerCtx.Done():
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			if h.hasConsentPrincipal {
				ctx = identity.WithPrincipal(ctx, h.consentPrincipal)
			}
			if h.consentBearer != "" {
				ctx, _ = WithVerifiedHumanBearer(ctx, "Bearer "+h.consentBearer)
			}
			err := h.coordinator.admission.(ActiveConsentAdmission).RevalidateConsent(ctx, h.request)
			cancel()
			if err != nil {
				h.session.EmitEvent(session.SessionEvent{Type: session.EventProviderError, ProviderError: &session.ProviderError{Message: ErrConsentInvalid.Error()}})
				_ = h.Close("consent-revoked")
				return
			}
		}
	}
}

func (h *Handle) closeLocal(reason string) {
	if h.session != nil {
		h.session.Close(reason)
	}
	if h.collectorDone != nil {
		<-h.collectorDone
	}
}

// Close terminates the session once, closes the provider, releases capacity
// and settles or conservatively retains the wallet hold.
func (h *Handle) Close(reason string) error {
	var closeErr error
	h.closeOnce.Do(func() {
		h.mu.Lock()
		h.closed = true
		conn := h.conn
		h.mu.Unlock()
		h.providerCtxCancel()
		if conn != nil {
			closeErr = conn.Close()
		}
		h.session.Close(reason)
		if h.collectorDone != nil {
			select {
			case <-h.collectorDone:
			case <-time.After(2 * time.Second):
			}
		}
		h.coordinator.handlesMu.Lock()
		delete(h.coordinator.handles, h.id)
		h.coordinator.handlesMu.Unlock()
		close(h.done)
		if h.reservation != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			usage := ProviderUsage{}
			confirmed := false
			if reporter, ok := conn.(UsageReporter); ok && reporter != nil {
				usage = reporter.Usage()
				confirmed = usage.Confirmed
			}
			if confirmed {
				if err := h.reservation.Settle(ctx, usage); err != nil {
					_ = h.reservation.RetainUncertain(ctx)
				}
			} else {
				_ = h.reservation.RetainUncertain(ctx)
			}
		}
	})
	return closeErr
}

// TraceCollector receives session events and timeline observations. Product
// wiring leaves it as a no-op; qualification drivers attach a concrete trace.
type TraceCollector interface {
	Observe(session.SessionEvent)
	RecordVoice(time.Time)
	RecordPlaybackStop(time.Time)
}

type noopTrace struct{}

func (noopTrace) Observe(session.SessionEvent) {}
func (noopTrace) RecordVoice(time.Time)        {}
func (noopTrace) RecordPlaybackStop(time.Time) {}
