package agentaccess

import (
	"context"
	"time"

	"github.com/vrooli/api-core/surfaceactivity"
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
	if !ok {
		return nil
	}
	owner, lease := e.ownerID, e.leaseID
	if e.session != nil {
		owner, lease = e.session.OwnerIdentity()
	} else if e.tabInputSource == "" || !activeTabPreview(e) {
		// Never send feedback before a live frame or while a private
		// checkpoint is suppressing the selected tab's preview.
		return nil
	}
	return hub.AgentPresentation(e.sessionID, owner, lease)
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
