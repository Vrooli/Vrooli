package deviceworkspace

import (
	"context"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"

	"github.com/google/uuid"
)

func (a *agentManagerAuthority) requestGuestTurn(ctx context.Context, id, token string) (*control.TurnRequest, error) {
	p := &a.emulators
	p.mu.Lock()
	g := p.targetLocked(id)
	p.mu.Unlock()
	if g == nil || !g.studio {
		return nil, nil
	}
	run, err := a.ordinaryRun(ctx, token)
	if err != nil {
		return nil, err
	}
	target, err := g.session.Service.NativeSurface(ctx, id, g.owner)
	if err != nil || target.ReturnToRunID != "" || (target.Driver != "human" && target.Driver != "idle") {
		return nil, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if g != p.targetLocked(id) || g.sharing {
		return nil, nil
	}
	now := time.Now().UTC()
	if pending := g.pending; pending != nil && now.Before(pending.ExpiresAt) {
		if pending.RequestedBinding().RunID != run.RunID || pending.RequestedBinding().Owner != run.Owner {
			return nil, nil
		}
		return pending, nil
	}
	end, _ := g.ctx.Deadline()
	g.pending = control.NewTurnRequest(run, end)
	return g.pending, nil
}

// Share consumes a specific request and uses the same lease transfer, drain
// fence and epoch checks as a granted Web Console target. Every subsequent
// agent operation must present a fresh matching verified invocation.
func (p *GuestPool) Share(ctx context.Context, owner, id, requestID, lease, epoch string) error {
	p.mu.Lock()
	g := p.targetLocked(id)
	if g == nil || !g.studio || g.owner != owner {
		p.mu.Unlock()
		return control.ErrDeviceTargetUnknown
	}
	pending := g.pending
	if pending == nil || pending.ID != requestID || lease == "" || !time.Now().Before(pending.ExpiresAt) {
		p.mu.Unlock()
		return control.ErrDeviceTargetLease
	}
	grant := pending.RequestedBinding()
	grant.TargetID = id
	grant.Owner = owner
	if expiry, _ := g.ctx.Deadline(); grant.ExpiresAt.After(expiry) {
		grant.ExpiresAt = expiry
	}
	grant.GrantReceipt = isolatedGrant + uuid.NewString()
	g.pending = nil
	g.sharing = true
	g.agentOwner = pending.RequestedBinding().Owner
	g.binding = grant
	p.mu.Unlock()
	_, err := g.provider.ShareDeviceTarget(ctx, grant, lease, epoch)
	p.mu.Lock()
	defer p.mu.Unlock()
	g.sharing = false
	if err != nil && g.binding == grant {
		g.binding = control.DeviceTargetRunBinding{}
		g.agentOwner = ""
		g.pending = pending
	}
	return err
}
