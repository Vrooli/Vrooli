package websocket

import "github.com/vrooli/api-core/surfaceactivity"

// AgentPresentation snapshots the authorized observers before an action.
// Delivery is best effort and only to those same, still-active subscriptions.
// There is no replay slot and the actor never waits for a viewer to read.
func (h *Hub) AgentPresentation(session, owner, lease string) func(surfaceactivity.Event) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if !h.agentTurnLocked(session, owner, lease) {
		return nil
	}
	type observer struct {
		client       *Client
		subscription *string
		turn         uint64
	}
	var observers []observer
	for c := range h.clients {
		if h.agentObserverLocked(c, session) {
			observers = append(observers, observer{c, c.RecordingSessionID, c.agentTurn})
		}
	}
	if len(observers) == 0 {
		return nil
	}
	return func(event surfaceactivity.Event) {
		if !event.Valid() {
			return
		}
		h.mu.RLock()
		defer h.mu.RUnlock()
		if !h.agentTurnLocked(session, owner, lease) {
			return
		}
		for _, view := range observers {
			c := view.client
			if h.clients[c] && c.agentTurn == view.turn && c.RecordingSessionID == view.subscription && h.agentObserverLocked(c, session) {
				c.sendActivity(session, event)
			}
		}
	}
}

func (h *Hub) agentTurnLocked(session, owner, lease string) bool {
	grants := h.recordingGrants[session]
	for _, grant := range grants {
		if grant.executionID != owner || grant.leaseID != lease || grant.role == "control" {
			return false
		}
	}
	return len(grants) != 0
}

func (h *Hub) agentObserverLocked(c *Client, session string) bool {
	return c.RecordingFrames && c.RecordingSessionID != nil && *c.RecordingSessionID == session &&
		c.RecordingGrantRole == "observe" && h.authorizesRecordingSessionLocked(c, session)
}

// Existing read-only panes keep their frame policy during a human takeover.
// The agent's cursor must disappear as soon as the turn changes.
func (h *Hub) clearAgentActivityLocked(session string) {
	for c := range h.clients {
		if h.agentObserverLocked(c, session) {
			c.agentTurn++
			c.sendActivity(session, surfaceactivity.Event{Kind: surfaceactivity.Clear})
		}
	}
}

func (c *Client) sendActivity(session string, event surfaceactivity.Event) {
	c.outbound.trySend(map[string]any{"type": "agent_activity", "session_id": session, "activity": event})
}
