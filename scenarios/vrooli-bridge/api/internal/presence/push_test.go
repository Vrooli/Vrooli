package presence_test

import (
	"testing"
	"time"

	"vrooli-bridge/internal/compat"
	"vrooli-bridge/internal/presence"

	"github.com/vrooli/api-core/scheduletest"

	"github.com/stretchr/testify/require"
)

func fixedNow() time.Time { return time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC) }

// [REQ:BRG-P0-004] The control plane pushes a typed job frame down a node's held
// dial-out channel; the SSE handler drains conn.Out(). A push to an online node
// reaches its connection.
func TestHub_PushDeliversToOnlineNode(t *testing.T) {
	hub := presence.NewHub(scheduletest.New(fixedNow()))
	conn := hub.Connect("n1")
	defer conn.Close()

	delivered := hub.Push("n1", []byte(`{"job":{}}`))
	require.Equal(t, 1, delivered)

	select {
	case got := <-conn.Out():
		require.Equal(t, `{"job":{}}`, string(got))
	default:
		t.Fatal("expected the pushed frame on conn.Out()")
	}
}

// [REQ:BRG-P0-004] A push to an offline node reaches nothing (delivered 0), so
// dispatch treats it as non-delivery.
func TestHub_PushToOfflineNodeDeliversNothing(t *testing.T) {
	hub := presence.NewHub(scheduletest.New(fixedNow()))
	require.Equal(t, 0, hub.Push("ghost", []byte("x")))
}

// [REQ:BRG-P0-004] A push fans out to every live connection a node holds.
func TestHub_PushFansOutToAllConnections(t *testing.T) {
	hub := presence.NewHub(scheduletest.New(fixedNow()))
	c1 := hub.Connect("n1")
	c2 := hub.Connect("n1")
	defer c1.Close()
	defer c2.Close()

	require.Equal(t, 2, hub.Push("n1", []byte("frame")))
}

// [REQ:BRG-P0-004] A wedged node whose buffer is full does not stall the push
// path: once its buffer fills, further pushes report it as undelivered.
func TestHub_PushNonBlockingWhenBufferFull(t *testing.T) { // REM-06
	hub := presence.NewHub(scheduletest.New(fixedNow()))
	conn := hub.Connect("n1")
	defer conn.Close()

	// Fill the buffer without draining conn.Out().
	delivered := 0
	for i := 0; i < 1000; i++ {
		delivered += hub.Push("n1", []byte("x"))
	}
	require.Greater(t, delivered, 0, "some pushes land in the buffer")
	require.Less(t, delivered, 1000, "a full buffer reports non-delivery rather than blocking")
}

func TestHub_DeliveryAckIsNodeBoundAndIdempotent(t *testing.T) {
	hub := presence.NewHub(scheduletest.New(fixedNow()))
	conn := hub.Connect("n1")
	defer conn.Close()

	require.Equal(t, 1, hub.PushFrame("n1", "frame-1", []byte("payload")))
	require.ErrorIs(t, hub.RecordDeliveryAck(presence.DeliveryAck{NodeID: "n2", FrameID: "frame-1"}), presence.ErrUnknownDeliveryFrame)

	ack := presence.DeliveryAck{NodeID: "n1", FrameID: "frame-1", RunID: "run-1", ReceivedAt: fixedNow()}
	require.NoError(t, hub.RecordDeliveryAck(ack))
	require.NoError(t, hub.RecordDeliveryAck(ack), "retries of the same receipt are harmless")
	require.Len(t, hub.DeliveryAcks(), 1)
}

func TestHub_OfflineHookRunsOnlyAfterLastConnectionCloses(t *testing.T) {
	hub := presence.NewHub(scheduletest.New(fixedNow()))
	var offline []string
	hub.SetOfflineHook(func(nodeID string) { offline = append(offline, nodeID) })
	first := hub.Connect("n1")
	second := hub.Connect("n1")
	first.Close()
	require.Empty(t, offline)
	second.Close()
	require.Equal(t, []string{"n1"}, offline)
	second.Close()
	require.Equal(t, []string{"n1"}, offline)
}

func TestCasePushRefusesOverlappingConnections(t *testing.T) {
	hub := presence.NewHub(scheduletest.New(fixedNow()))
	first, second := hub.Connect("win"), hub.Connect("win")
	defer first.Close()
	defer second.Close()
	hub.Heartbeat("win", presence.HealthSnapshot{})
	hub.SetCompatibility("win", compat.StatusOK)
	require.Zero(t, hub.PushSingleFrame("win", "case", []byte("job")))
	require.Empty(t, first.Out())
	require.Empty(t, second.Out())
	require.ErrorIs(t, hub.RecordDeliveryAck(presence.DeliveryAck{NodeID: "win", FrameID: "case"}), presence.ErrUnknownDeliveryFrame)
	first.Close()
	require.Equal(t, 1, hub.PushSingleFrame("win", "case", []byte("job")))
	require.Equal(t, []byte("job"), <-second.Out())
	require.NoError(t, hub.RecordDeliveryAck(presence.DeliveryAck{NodeID: "win", FrameID: "case"}))
}

func TestCasePushRequiresMeasuredReadiness(t *testing.T) {
	hub := presence.NewHub(scheduletest.New(fixedNow()))
	c := hub.Connect("win")
	defer c.Close()
	send := func() int { return hub.PushSingleFrame("win", "case", []byte("job")) }
	hub.SetCompatibility("win", compat.StatusOK)
	require.Zero(t, send(), "a connection alone gives no heartbeat")
	for _, delta := range []time.Duration{-time.Hour, time.Minute} {
		hub.Heartbeat("win", presence.HealthSnapshot{ReportedAt: fixedNow().Add(delta)})
		require.Zero(t, send())
	}
	hub.Heartbeat("win", presence.HealthSnapshot{})
	hub.SetCompatibility("win", compat.StatusNeedsUpdate)
	require.Zero(t, send())
	require.Empty(t, c.Out())
}

func TestFirstHeartbeatAfterReconnectOwnsQueueWake(t *testing.T) {
	h := presence.NewHub(scheduletest.New(fixedNow()))
	count := 0
	h.SetWorkReadyHook(func(id string) {
		require.Equal(t, "node", id)
		require.True(t, h.WorkReady(id), "the hook runs outside the hub lock")
		count++
	})
	h.SetCompatibility("node", compat.StatusOK)
	first := h.Connect("node")
	require.False(t, h.WorkReady("node"))
	h.Heartbeat("node", presence.HealthSnapshot{})
	require.Equal(t, 1, count)
	first.Close()
	second := h.Connect("node")
	defer second.Close()
	require.False(t, h.WorkReady("node"), "previous heartbeat must not cross a reconnect")
	h.Heartbeat("node", presence.HealthSnapshot{})
	require.Equal(t, 2, count)
	overlap := h.Connect("node")
	defer overlap.Close()
	h.Heartbeat("node", presence.HealthSnapshot{})
	require.False(t, h.WorkReady("node"))
	require.Equal(t, 2, count)
}
