package channelmanager

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/provenance"
)

func TestWorkspaceAlertsRequireOptInAndCommittedTransitions(t *testing.T) {
	var before, after workspaceDocument
	require.NoError(t, json.Unmarshal([]byte(`{"prefs":{},"s":{}}`), &before))
	require.NoError(t, json.Unmarshal([]byte(`{"prefs":{"deliverAlerts":true},"s":{"accounts":[{"mode":"Flagged"}],"posts":[{"id":1,"st":"Review","copy":"private caption"},{"id":2,"st":"Uncertain"}],"msgs":[{"id":3,"q":"private message"},{"id":4}]}}`), &after))
	require.Empty(t, workspaceEvents(before, after, 1))
	before.Prefs.DeliverAlerts = true
	events := workspaceEvents(before, after, 2)
	require.Len(t, events, 4)
	raw, err := json.Marshal(events)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "private caption")
	require.NotContains(t, string(raw), "private message")
	require.Empty(t, workspaceEvents(after, after, 3))
	after.Prefs.DeliverAlerts = false
	require.Empty(t, workspaceEvents(before, after, 4))
}

func TestWorkspaceAlertsPublishAsScenarioWithBoundedContext(t *testing.T) {
	type traceKey struct{}
	parent, stop := context.WithCancel(context.WithValue(t.Context(), traceKey{}, "trace"))
	parent = provenance.NewContext(parent, provenance.Provenance{Actor: provenance.ActorAgent})
	ctx, cancel := notificationContext(parent)
	defer cancel()
	stop()
	require.NoError(t, ctx.Err())
	require.Equal(t, "trace", ctx.Value(traceKey{}))
	require.False(t, provenance.FromContext(ctx).IsAgent())
	deadline, ok := ctx.Deadline()
	require.True(t, ok)
	require.LessOrEqual(t, time.Until(deadline), 5*time.Second)
	cancel()
	require.ErrorIs(t, ctx.Err(), context.Canceled)
}
