package deviceworkspace

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
)

const guestLifetime = 30 * time.Minute

// GuestPool is shared by the agent endpoints, Studio and the workbench.
// A guest has its own server, in-memory controller and viewer hub. No guest
// transport is ever enrolled in the persistent device inventory.
type GuestPool struct {
	WebViews  *engine.AndroidWebViewEngine // configured once, before the first guest
	open      func(context.Context, string, string, bool) (*control.IsolatedAndroid, emulatorProvider, error)
	restore   func(context.Context) ([]control.RestoredRoutedGuest, error)
	available func(context.Context) (bool, string)
	mu        sync.Mutex
	guests    map[uuid.UUID]*guest
	finished  []finishedGuest
	closed    bool
	readiness sync.Mutex
	lastCheck time.Time
	reason    string
}

func (a *agentManagerAuthority) Guests() *GuestPool { return &a.emulators }

type guest struct {
	key      uuid.UUID
	studio   bool
	owner    string
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	closeErr error

	// Protected by GuestPool.mu. A session only appears after admission.
	session    *control.IsolatedAndroid
	provider   emulatorProvider
	viewers    *Viewers
	idle       *time.Timer
	binding    control.DeviceTargetRunBinding
	agentOwner string
	pending    *control.TurnRequest
	sharing    bool
}

func (p *GuestPool) reserveLocked(key uuid.UUID, owner string, expiry time.Time, studio bool) (*guest, error) {
	if p.closed || p.open == nil || owner == "" {
		return nil, control.ErrAndroidEmulatorUnavailable
	}
	if len(p.guests) >= maxGuests || p.guests[key] != nil {
		return nil, control.ErrAndroidEmulatorBusy
	}
	if limit := time.Now().UTC().Add(guestLifetime); expiry.IsZero() || expiry.After(limit) {
		expiry = limit
	}
	ctx, cancel := context.WithDeadline(context.Background(), expiry)
	g := &guest{key: key, studio: studio, owner: owner, ctx: ctx, cancel: cancel, done: make(chan struct{})}
	p.guests[key] = g
	return g, nil
}

type admission func(context.Context, *control.IsolatedAndroid, emulatorProvider) (control.DeviceTargetRunBinding, error)

func (p *GuestPool) start(parent context.Context, g *guest, admit admission) error {
	boot, finish := context.WithTimeout(parent, 140*time.Second)
	stop := context.AfterFunc(g.ctx, finish)
	defer finish()
	defer stop()
	session, provider, err := p.open(boot, g.owner, g.key.String(), g.studio)
	if err != nil {
		p.retire(g, "boot_failed")
		return err
	}
	var binding control.DeviceTargetRunBinding
	if admit != nil {
		binding, err = admit(boot, session, provider)
	} else if session.Service == nil {
		err = control.ErrAndroidEmulatorUnavailable
	}
	if err != nil || boot.Err() != nil {
		g.closeErr = session.Close()
		p.retire(g, "boot_failed")
		return errors.Join(err, boot.Err())
	}
	if binding.RunID != uuid.Nil {
		if err = session.RecordAgentBinding(context.WithoutCancel(boot), binding); err != nil {
			g.closeErr = session.Close()
			p.retire(g, "boot_failed")
			return err
		}
	}

	p.mu.Lock()
	if session.Service != nil {
		session.Service.SetWebViewEngine(p.WebViews)
	}
	g.session, g.provider, g.binding = session, provider, binding
	if g.studio {
		g.viewers = NewViewers(session.Service)
	} else {
		g.agentOwner = binding.Owner
	}
	g.idle = time.AfterFunc(emulatorIdle, g.cancel)
	p.mu.Unlock()
	go p.watch(g)
	return nil
}

func (p *GuestPool) watch(g *guest) {
	select {
	case <-g.session.Done:
	case <-g.ctx.Done():
	}
	g.cancel()
	cleanup, done := context.WithTimeout(context.Background(), 5*time.Second)
	if held, epoch, err := g.provider.DeviceTargetAgentTurn(cleanup, g.session.Target.ID); err == nil {
		_ = g.provider.ReleaseDeviceTargetAgent(cleanup, held, epoch)
	}
	done()
	g.closeErr = g.session.Close()
	p.retire(g, "guest_closed")
}

// RestoreRoutedGuests reinstates Studio and Agent pool entries for durable
// routed guests restored by the control plane (D-078). Entries that cannot fit
// the active slots or no longer match are closed rather than leaked.
func (p *GuestPool) RestoreRoutedGuests(ctx context.Context) error {
	if p == nil || p.restore == nil {
		return nil
	}
	restored, err := p.restore(ctx)
	if err != nil {
		return err
	}
	if len(restored) == 0 {
		return nil
	}
	var toClose []*control.IsolatedAndroid
	var toWatch []*guest
	now := time.Now().UTC()
	p.mu.Lock()
	if p.guests == nil {
		p.guests = map[uuid.UUID]*guest{}
	}
	for _, item := range restored {
		if item.Guest == nil || item.Guest.Service == nil || strings.TrimSpace(item.PoolKey) == "" {
			if item.Guest != nil {
				toClose = append(toClose, item.Guest)
			}
			continue
		}
		key, parseErr := uuid.Parse(strings.TrimSpace(item.PoolKey))
		if parseErr != nil || key == uuid.Nil || p.guests[key] != nil || p.closed || len(p.guests) >= maxGuests {
			toClose = append(toClose, item.Guest)
			continue
		}
		expires := item.ExpiresAt
		if expires.IsZero() || expires.After(now.Add(guestLifetime)) {
			expires = now.Add(guestLifetime)
		}
		if !expires.After(now) || strings.TrimSpace(item.Owner) == "" {
			toClose = append(toClose, item.Guest)
			continue
		}
		gctx, cancel := context.WithDeadline(context.Background(), expires)
		if p.WebViews != nil {
			item.Guest.Service.SetWebViewEngine(p.WebViews)
		}
		g := &guest{
			key: key, studio: item.Studio, owner: item.Owner, ctx: gctx, cancel: cancel,
			done: make(chan struct{}), session: item.Guest, provider: item.Guest.Service,
		}
		if item.Binding != nil {
			g.binding = *item.Binding
			g.agentOwner = item.Binding.Owner
		} else if item.Studio {
			g.viewers = NewViewers(item.Guest.Service)
		}
		g.idle = time.AfterFunc(emulatorIdle, g.cancel)
		p.guests[key] = g
		toWatch = append(toWatch, g)
	}
	p.mu.Unlock()
	for _, session := range toClose {
		_ = session.Close()
	}
	for _, g := range toWatch {
		go p.watch(g)
	}
	return nil
}

func (p *GuestPool) retire(g *guest, code string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	g.cancel()
	if g.idle != nil {
		g.idle.Stop()
	}
	delete(p.guests, g.key)
	if g.studio {
		// Bound completed receipts, so an HTTP retry does not silently start
		// a second emulator immediately after teardown.
		if len(p.finished) >= 32 {
			p.finished = p.finished[1:]
		}
		p.finished = append(p.finished, finishedGuest{key: g.key, owner: g.owner, code: code})
	}
	close(g.done)
}

func (p *GuestPool) targetLocked(id string) *guest {
	for _, g := range p.guests {
		if g.session != nil && g.session.Target.ID == id && g.ctx.Err() == nil {
			return g
		}
	}
	return nil
}

func (p *GuestPool) authorized(binding, current control.DeviceTargetRunBinding, verifyIdentity bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	g := p.targetLocked(binding.TargetID)
	if g == nil || g.binding != binding || !time.Now().Before(binding.ExpiresAt) {
		return false
	}
	if verifyIdentity {
		if current.Owner != g.agentOwner || current.RunID != binding.RunID || current.ExpiresAt.Before(binding.ExpiresAt) {
			return false
		}
		g.idle.Reset(emulatorIdle)
	}
	return true
}

type finishedGuest struct {
	key         uuid.UUID
	owner, code string
}

type GuestBoot struct {
	ID, State, Code string
	Target          *Guest
}

// Guest is a request snapshot, never marshalled. Only the owner may resolve
// Studio guests. An agent uses its independently verified exact target grant.
type Guest struct {
	ID         string
	Controller *control.Service
	Viewers    *Viewers
	Context    context.Context
	ExpiresAt  time.Time
	Pending    *control.TurnRequest
}

func (g *guest) snapshot() *Guest {
	expiry, _ := g.ctx.Deadline()
	view := &Guest{ID: g.session.Target.ID, Controller: g.session.Service, Viewers: g.viewers, Context: g.ctx, ExpiresAt: expiry}
	if g.pending != nil && time.Now().Before(g.pending.ExpiresAt) {
		view.Pending = g.pending
	}
	return view
}

func (p *GuestPool) Begin(owner, requestID string) (GuestBoot, error) {
	key := uuid.NewSHA1(uuid.NameSpaceOID, []byte(owner+"\x00"+requestID))
	p.mu.Lock()
	defer p.mu.Unlock()
	if receipt, ok := p.bootLocked(owner, key); ok {
		return receipt, nil
	}
	g, err := p.reserveLocked(key, owner, time.Time{}, true)
	if err != nil {
		return GuestBoot{}, err
	}
	go p.start(g.ctx, g, nil)
	return GuestBoot{ID: key.String(), State: "starting"}, nil
}

func (p *GuestPool) Boot(owner, id string) (GuestBoot, bool) {
	key, err := uuid.Parse(id)
	if err != nil || key.String() != id {
		return GuestBoot{}, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bootLocked(owner, key)
}

func (p *GuestPool) bootLocked(owner string, key uuid.UUID) (GuestBoot, bool) {
	ticket := GuestBoot{ID: key.String()}
	if g := p.guests[key]; g != nil && g.studio && g.owner == owner {
		ticket.State = "starting"
		if g.ctx.Err() != nil {
			ticket.State, ticket.Code = "failed", "guest_closed"
		} else if g.session != nil {
			ticket.State, ticket.Target = "ready", g.snapshot()
		}
		return ticket, true
	}
	for _, r := range p.finished {
		if r.key == key && r.owner == owner {
			ticket.State, ticket.Code = "failed", r.code
			return ticket, true
		}
	}
	return GuestBoot{}, false
}

type GuestAvailability struct {
	Available          bool   `json:"available"`
	Reason             string `json:"reason,omitempty"`
	MaxDurationSeconds int    `json:"max_duration_seconds"`
	IdleTimeoutSeconds int    `json:"idle_timeout_seconds"`
}

// Inventory never extends a guest's idle deadline. Capacity is live. Host
// prerequisites change much less often than the viewer polls the inventory.
func (p *GuestPool) Inventory(ctx context.Context, owner string) ([]*Guest, GuestAvailability) {
	status := GuestAvailability{MaxDurationSeconds: int(guestLifetime / time.Second), IdleTimeoutSeconds: int(emulatorIdle / time.Second)}
	if p == nil {
		status.Reason = "android_sdk_unavailable"
		return nil, status
	}
	guests, capacity := p.list(owner)
	if !capacity {
		status.Reason = "guest_capacity"
		return guests, status
	}
	p.readiness.Lock()
	defer p.readiness.Unlock()
	if time.Since(p.lastCheck) >= time.Minute {
		if p.available != nil {
			ok, reason := p.available(ctx)
			p.reason = ""
			if !ok {
				p.reason = reason
			}
		} else {
			p.reason = (control.AndroidEmulators{}).GuestUnavailable(ctx)
		}
		if ctx.Err() == nil {
			p.lastCheck = time.Now()
		}
	}
	status.Available, status.Reason = p.reason == "", p.reason
	return guests, status
}

func (p *GuestPool) list(owner string) ([]*Guest, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []*Guest
	for _, g := range p.guests {
		if g.studio && g.owner == owner && g.session != nil && g.ctx.Err() == nil {
			out = append(out, g.snapshot())
		}
	}
	return out, !p.closed && len(p.guests) < maxGuests
}

func (p *GuestPool) Resolve(owner, id string) *Guest {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	g := p.targetLocked(id)
	if g == nil || !g.studio || g.owner != owner {
		return nil
	}
	g.idle.Reset(emulatorIdle)
	return g.snapshot()
}

func (p *GuestPool) CloseGuest(owner, id string) error {
	p.mu.Lock()
	g := p.targetLocked(id)
	if g == nil || !g.studio || g.owner != owner {
		p.mu.Unlock()
		return control.ErrDeviceTargetUnknown
	}
	session := g.session
	p.mu.Unlock()
	if err := session.RetireIdle(); err != nil {
		return err
	}
	g.cancel()
	<-g.done
	return g.closeErr
}
