package agentaccess

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/surfaceactivity"
)

type presentationSink struct {
	paneTestCookies
	active *entry
	events []surfaceactivity.Event
}

func (p *presentationSink) AgentPresentation(session, owner, lease string) func(surfaceactivity.Event) {
	if session != p.active.sessionID || owner != p.active.ownerID || lease != p.active.leaseID {
		return nil
	}
	return func(event surfaceactivity.Event) { p.events = append(p.events, event) }
}

func TestPersonalActivityUsesCurrentPreviewAndAcceptedActionOnly(t *testing.T) {
	tab, peer := openTypedTestTab(t, 1)
	b, e := newSelectedTabInventoryBroker(t, tab, "https://example.test/public/start")
	sink := &presentationSink{active: e}
	b.SetStreamAuthority(NewPaneStreamReceiptAuthority(b), sink)
	type command struct {
		Type    string    `json:"type"`
		ID      string    `json:"request_id"`
		Present bool      `json:"present"`
		Action  TabAction `json:"action"`
	}
	send := func(expectedType, replyType, activity string, wantPresentation bool) {
		t.Helper()
		done := make(chan error, 1)
		go func() { done <- b.agentTabInput(t.Context(), e, TabAction{Type: expectedType}) }()
		require.NoError(t, peer.SetReadDeadline(time.Now().Add(time.Second)))
		var in command
		require.NoError(t, peer.ReadJSON(&in))
		require.Equal(t, "act", in.Type)
		require.Equal(t, expectedType, in.Action.Type)
		require.Equal(t, wantPresentation, in.Present)
		require.NoError(t, peer.WriteJSON(map[string]any{"type": replyType, "request_id": in.ID, "activity": json.RawMessage(activity)}))
		if replyType == "denied" {
			require.Error(t, <-done)
		} else {
			require.NoError(t, <-done)
		}
	}
	e.ownerKey = "alice"
	e.tokenExpiresAt = time.Now().Add(30 * time.Second)
	_, _, err := b.SubscribeOperatorTabActivity("bob", e.sessionID)
	require.Error(t, err)
	sub, expiry, err := b.SubscribeOperatorTabActivity("alice", e.sessionID)
	require.NoError(t, err)
	defer sub.Close()
	require.Equal(t, e.tokenExpiresAt, expiry)
	const click = `{"kind":"click","at":{"x":32,"y":10}}`
	send("click", "action_complete", click, false)
	require.Empty(t, sink.events, "no observer pixels yet")
	e.tabInputSource = "active"
	send("click", "action_complete", `{"kind":"typing"}`, true)
	send("click", "action_complete", `{"kind":"click","page":"private"}`, true)
	send("click", "denied", click, true)
	send("type", "action_complete", `{"kind":"typing","length":12}`, true)
	require.Empty(t, sink.events)
	require.Empty(t, sub.Events())
	send("click", "action_complete", click, true)
	send("type", "action_complete", `{"kind":"typing"}`, true)
	send("navigate", "action_complete", `{"kind":"navigate"}`, true)
	require.Equal(t, []surfaceactivity.Event{
		{Kind: surfaceactivity.Click, At: &surfaceactivity.Point{X: 32, Y: 10}},
		{Kind: surfaceactivity.Typing}, {Kind: surfaceactivity.Navigate},
	}, sink.events)
	for _, expected := range sink.events {
		require.NotEmpty(t, sub.Events())
		require.Equal(t, expected, <-sub.Events())
	}
	b.streamCookies = nil
	send("click", "action_complete", click, true)
	require.Len(t, sub.Events(), 1)
	e.tabInputSource = ""
	require.Nil(t, b.agentPresentation(e), "suppressed private frame")
	e.tabInputSource = "active"
	_, err = b.ClaimOperatorTab("alice", e.sessionID, "")
	require.NoError(t, err)
	select {
	case <-sub.Done():
	default:
		t.Fatal("human takeover left activity open")
	}
	require.Empty(t, sub.Events())
	_, _, err = b.SubscribeOperatorTabActivity("alice", e.sessionID)
	require.Error(t, err)
	require.Nil(t, b.agentPresentation(e))
	e.humanControlUntil = time.Time{}
	e.socketTicketExpiry = time.Now().Add(-time.Second)
	require.Nil(t, b.agentPresentation(e))
}
