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
			Hub: h, Send: make(chan any, 4), RecordingFrames: true, RecordingSessionID: &id,
			RecordingGrantSessionID: id, RecordingGrantExecutionID: "owner", RecordingGrantRole: "observe",
			recordingGrantHash: sha256.Sum256([]byte(cookie)),
		}
		testAddHubClient(h, viewer)
		return viewer, cookie
	}
	stale := &Client{Hub: h, Send: make(chan any, 1), RecordingFrames: true, RecordingSessionID: &id, RecordingGrantRole: "observe"}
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
	require.Empty(t, first.Send)
	event := surfaceactivity.Event{Kind: surfaceactivity.Click, At: &surfaceactivity.Point{X: 7, Y: 14}}
	emit(event)
	require.Len(t, first.Send, 1)
	require.Equal(t, map[string]any{"type": "agent_activity", "session_id": id, "activity": event}, <-first.Send)
	require.Empty(t, late.Send)
	require.Empty(t, stale.Send)

	beforeExpiry := h.AgentPresentation(id, "owner", "lease")
	h.ExpireTabPreview(id, cookie)
	require.Len(t, first.Send, 1)
	require.Equal(t, revocationNotice(id), <-first.Send)
	beforeExpiry(event)
	require.Empty(t, first.Send)
	require.Len(t, late.Send, 1)
	<-late.Send

	_, control, err := h.IssueSessionStreamCookieRole(id, "owner", "lease", "control", time.Now().Add(time.Minute))
	require.NoError(t, err)
	require.Nil(t, h.AgentPresentation(id, "owner", "lease"))
	require.Len(t, late.Send, 1)
	require.Equal(t, map[string]any{"type": "agent_activity", "session_id": id, "activity": surfaceactivity.Event{Kind: surfaceactivity.Clear}}, <-late.Send)
	beforeExpiry(event)
	require.Empty(t, late.Send)
	h.ExpireTabPreview(id, control)
	beforeExpiry(event)
	require.Empty(t, late.Send, "a previous turn must stay retired after handback")
	require.Empty(t, stale.Send)
	resumed := h.AgentPresentation(id, "owner", "lease")
	require.NotNil(t, resumed)
	resumed(event)
	require.Len(t, late.Send, 1)
}
