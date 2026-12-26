package websocket

import (
	"crypto/sha256"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/surfaceactivity"
)

func TestAgentPresentationRequiresOriginalObserverAndAgentTurn(t *testing.T) {
	h := newTestHub(t)
	id := uuid.NewString()
	h.SetInputStateReleaser(func(string, string, string) error { return nil })
	t.Cleanup(func() { h.RevokeSessionStreamCookie(id) })
	observe := func() (*Client, string) {
		_, cookie, err := h.IssueSessionStreamCookieRole(id, "owner", "lease", "observe", time.Now().Add(time.Minute))
		require.NoError(t, err)
		viewer := &Client{
			Hub: h, outbound: newOutboundQueue(4), RecordingFrames: true, RecordingSessionID: &id,
			RecordingGrantSessionID: id, RecordingGrantExecutionID: "owner", RecordingGrantRole: "observe",
			recordingGrantHash: sha256.Sum256([]byte(cookie)),
		}
		testAddHubClient(h, viewer)
		return viewer, cookie
	}
	stale := &Client{Hub: h, outbound: newOutboundQueue(1), RecordingFrames: true, RecordingSessionID: &id, RecordingGrantRole: "observe"}
	testAddHubClient(h, stale)
	require.Nil(t, h.AgentPresentation(id, "owner", "lease"))
	first, cookie := observe()
	require.Nil(t, h.AgentPresentation(id, "other", "lease"))
	require.Nil(t, h.AgentPresentation(id, "owner", "other"))
	require.Nil(t, h.AgentPresentation(uuid.NewString(), "owner", "lease"))
	emit := h.AgentPresentation(id, "owner", "lease")
	require.NotNil(t, emit)
	late, _ := observe()
	emit(surfaceactivity.Event{Kind: "untrusted"})
	require.Empty(t, first.outbound.ready)
	event := surfaceactivity.Event{Kind: surfaceactivity.Click, At: &surfaceactivity.Point{X: 7, Y: 14}}
	emit(event)
	require.Len(t, first.outbound.ready, 1)
	require.Equal(t, map[string]any{"type": "agent_activity", "session_id": id, "activity": event}, waitForMessage(t, first))
	require.Empty(t, late.outbound.ready)
	require.Empty(t, stale.outbound.ready)

	beforeExpiry := h.AgentPresentation(id, "owner", "lease")
	h.ExpireTabPreview(id, cookie)
	require.Len(t, first.outbound.ready, 1)
	require.Equal(t, revocationNotice(id), waitForMessage(t, first))
	beforeExpiry(event)
	require.Empty(t, first.outbound.ready)
	require.Len(t, late.outbound.ready, 1)
	waitForMessage(t, late)

	_, control, err := h.IssueSessionStreamCookieRole(id, "owner", "lease", "control", time.Now().Add(time.Minute))
	require.NoError(t, err)
	require.Nil(t, h.AgentPresentation(id, "owner", "lease"))
	require.Len(t, late.outbound.ready, 1)
	require.Equal(t, map[string]any{"type": "agent_activity", "session_id": id, "activity": surfaceactivity.Event{Kind: surfaceactivity.Clear}}, waitForMessage(t, late))
	beforeExpiry(event)
	require.Empty(t, late.outbound.ready)
	h.ExpireTabPreview(id, control)
	beforeExpiry(event)
	require.Empty(t, late.outbound.ready, "a previous turn must stay retired after handback")
	require.Empty(t, stale.outbound.ready)
	resumed := h.AgentPresentation(id, "owner", "lease")
	require.NotNil(t, resumed)
	resumed(event)
	require.Len(t, late.outbound.ready, 1)
}
