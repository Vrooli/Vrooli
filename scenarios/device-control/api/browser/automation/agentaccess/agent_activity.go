package agentaccess

import (
	"context"
	"time"

	"github.com/vrooli/api-core/surfaceactivity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
)

// A pane is an optional observer of the current turn. Neither a tab nor
// the caller can select which pane, if any, sees a confirmed action.
type agentPresentationHub interface {
	AgentPresentation(session, owner, lease string) func(surfaceactivity.Event)
}

// Call under the entry operation lock, before dispatching the input.
func (b *Broker) agentPresentation(e *entry) func(surfaceactivity.Event) {
	if !e.profile.View || e.handedOff || e.revoking.Load() || e.humanControlUntil.After(time.Now()) {
		return nil
	}
	b.mu.RLock()
	hub, ok := b.streamCookies.(agentPresentationHub)
	b.mu.RUnlock()
	owner, lease := e.ownerID, e.leaseID
	if e.session != nil {
		owner, lease = e.session.OwnerIdentity()
	} else if e.tabInputSource == "" || !activeTabPreview(e) {
		// Never send feedback before a live frame or while a private
		// checkpoint is suppressing the selected tab's preview.
		return nil
	}
	var pane func(surfaceactivity.Event)
	if ok {
		pane = hub.AgentPresentation(e.sessionID, owner, lease)
	}
	if e.session != nil || !e.operatorActivity.Watching() {
		return pane
	}
	return func(event surfaceactivity.Event) {
		if pane != nil {
			pane(event)
		}
		if e.tokenExpiresAt.IsZero() || time.Now().Before(e.tokenExpiresAt) {
			e.operatorActivity.Emit(event)
		}
	}
}

func (b *Broker) agentTabInput(ctx context.Context, e *entry, action TabAction) error {
	tab, ok := e.attachedTab.(*webSocketTab)
	if !ok {
		return e.attachedTab.Act(ctx, action)
	}
	display := b.agentPresentation(e)
	reply, err := tab.performAction(ctx, action, display != nil)
	if err == nil && display != nil && !e.revoking.Load() && activeTabPreview(e) {
		if event, valid := surfaceactivity.Decode(reply.Activity); valid && matchesActivity(action.Type, event.Kind) {
			display(event)
		}
	}
	return err
}

// A peer may report only the action that this broker actually admitted.
func matchesActivity(action string, kind surfaceactivity.Kind) bool {
	switch action {
	case "click":
		return kind == surfaceactivity.Click
	case "hover":
		return kind == surfaceactivity.Move
	case "focus":
		return kind == surfaceactivity.Focus
	case "type":
		return kind == surfaceactivity.Typing
	case "scroll":
		return kind == surfaceactivity.Scroll
	case "navigate":
		return kind == surfaceactivity.Navigate
	default:
		return false
	}
}

// SubscribeOperatorTabActivity follows one live selected-tab turn. A viewer
// may connect before the first frame, but no event is requested until it arrives.
func (b *Broker) SubscribeOperatorTabActivity(owner, id string) (*surfaceactivity.Subscription, time.Time, error) {
	e, err := b.operatorEntry(owner, id)
	if err != nil || b.lockStreamEntry(e) != nil {
		return nil, time.Time{}, browsertargets.ErrNotFound
	}
	defer e.opMu.Unlock()
	if !e.profile.View || !activeTabPreview(e) || e.handedOff || e.humanControlUntil.After(time.Now()) {
		return nil, time.Time{}, browsertargets.ErrLease
	}
	expiry := e.socketTicketExpiry
	if !e.tokenExpiresAt.IsZero() && e.tokenExpiresAt.Before(expiry) {
		expiry = e.tokenExpiresAt
	}
	sub := e.operatorActivity.Subscribe()
	if sub == nil {
		return nil, time.Time{}, browsertargets.ErrUnavailable
	}
	if e.revoking.Load() {
		sub.Close()
		return nil, time.Time{}, browsertargets.ErrNotFound
	}
	return sub, expiry, nil
}
