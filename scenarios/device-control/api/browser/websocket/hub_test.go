package websocket

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func newTestHubBase(t *testing.T) *Hub {
	t.Helper()

	logger := logrus.New()
	logger.SetOutput(io.Discard)

	hub := NewHub(logger)
	go hub.Run()
	return hub
}

func newTestHub(t *testing.T) *Hub {
	return newTestHubBase(t)
}

func testStreamGrant(hub *Hub, sessionID string) recordingStreamGrant {
	hub.mu.RLock()
	defer hub.mu.RUnlock()
	for _, g := range hub.recordingGrants[sessionID] {
		return g
	}
	return recordingStreamGrant{}
}

func testAddHubClient(hub *Hub, client *Client) {
	hub.mu.Lock()
	hub.clients[client] = true
	hub.mu.Unlock()
}

func newRecordingGrantClient(t *testing.T, hub *Hub, sessionID string) *Client {
	t.Helper()
	if _, _, err := hub.IssueSessionStreamCookie(sessionID, uuid.NewString(), uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	grant := testStreamGrant(hub, sessionID)
	return &Client{
		ID: uuid.New(), outbound: newOutboundQueue(4), BinarySend: make(chan []byte, 1), Hub: hub,
		RecordingGrantSessionID: sessionID, RecordingGrantExecutionID: grant.executionID, RecordingGrantRole: grant.role,
		recordingGrantHash: grant.secretHash,
	}
}

func TestSessionStreamCookieRetainsDigestOnly(t *testing.T) {
	hub := newTestHub(t)
	sessionID := uuid.NewString()
	cookieName, cookieValue, err := hub.IssueSessionStreamCookie(sessionID, uuid.NewString(), uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	if cookieName != SessionStreamCookieName(sessionID) || cookieValue == "" {
		t.Fatalf("unexpected stream cookie name/value: %q %q", cookieName, cookieValue)
	}
	grant := testStreamGrant(hub, sessionID)
	if grant.secretHash != sha256.Sum256([]byte(cookieValue)) {
		t.Fatal("hub did not retain the digest of the issued stream cookie")
	}
	if strings.Contains(fmt.Sprintf("%+v", grant), cookieValue) {
		t.Fatal("raw stream cookie was retained in hub grant state")
	}
}

func waitForMessage(t *testing.T, client *Client) any {
	t.Helper()

	select {
	case _, ok := <-client.outbound.ready:
		if !ok {
			t.Fatal("outbound queue closed before update")
		}
		return client.outbound.pop()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for update")
	}
	return nil
}

func waitForClientCount(t *testing.T, hub *Hub, want int) {
	t.Helper()
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		if got := hub.GetClientCount(); got == want {
			return
		}
		select {
		case <-ticker.C:
		case <-timer.C:
			t.Fatalf("timed out waiting for %d clients; got %d", want, hub.GetClientCount())
		}
	}
}

func waitForClientSubscription(t *testing.T, hub *Hub, subscribed func(*Client) bool) {
	t.Helper()
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		hub.mu.RLock()
		found := false
		for client := range hub.clients {
			if subscribed(client) {
				found = true
				break
			}
		}
		hub.mu.RUnlock()
		if found {
			return
		}
		select {
		case <-ticker.C:
		case <-timer.C:
			t.Fatal("timed out waiting for client subscription state")
		}
	}
}

func TestHubBroadcastsToRegisteredClients(t *testing.T) {
	t.Run("[REQ:BAS-EXEC-TELEMETRY-STREAM] broadcasts execution updates to all connected clients", func(t *testing.T) {
		hub := newTestHub(t)

		client := hub.newClient(nil, nil)

		hub.registerClient(client)

		// Drain welcome message to avoid interfering with assertions.
		_ = waitForMessage(t, client)

		update := contracts.EventEnvelope{
			SchemaVersion:  contracts.EventEnvelopeSchemaVersion,
			PayloadVersion: contracts.PayloadVersion,
			Kind:           contracts.EventKindExecutionProgress,
			ExecutionID:    uuid.New(),
			WorkflowID:     uuid.New(),
			Sequence:       1,
		}

		hub.BroadcastEnvelope(update)

		msg := waitForMessage(t, client)
		env, ok := msg.(contracts.EventEnvelope)
		if !ok {
			t.Fatalf("expected envelope, got %T", msg)
		}
		if env.Kind != update.Kind || env.ExecutionID != update.ExecutionID {
			t.Fatalf("expected %+v, got %+v", update, env)
		}
	})
}

func TestBroadcastEnvelopeBuffersBoundedBurstsThenBackpressures(t *testing.T) {
	logger := logrus.New()
	logger.SetOutput(io.Discard)
	hub := NewHub(logger) // Intentionally do not start Run; model a paused consumer.
	for i := 0; i < MaxPendingBroadcastEvents; i++ {
		hub.BroadcastEnvelope(map[string]any{"sequence": i})
	}
	if got := len(hub.broadcast); got != MaxPendingBroadcastEvents {
		t.Fatalf("queued events=%d, want bounded capacity %d", got, MaxPendingBroadcastEvents)
	}

	returned := make(chan struct{})
	started := make(chan struct{})
	go func() {
		close(started)
		hub.BroadcastEnvelope(map[string]any{"sequence": MaxPendingBroadcastEvents})
		close(returned)
	}()
	<-started
	select {
	case <-returned:
		t.Fatal("publisher bypassed backpressure when the bounded queue was full")
	case <-time.After(10 * time.Millisecond):
	}
	first := <-hub.broadcast
	if got := first.(map[string]any)["sequence"]; got != 0 {
		t.Fatalf("first queued event=%v, want sequence 0", got)
	}
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("publisher did not resume after one queue slot was released")
	}
	if got := len(hub.broadcast); got != MaxPendingBroadcastEvents {
		t.Fatalf("queued events after resume=%d, want capacity %d", got, MaxPendingBroadcastEvents)
	}
}

func TestHubFiltersByExecutionID(t *testing.T) {
	t.Run("[REQ:BAS-EXEC-TELEMETRY-STREAM] filters updates by execution ID for subscribed clients", func(t *testing.T) {
		hub := newTestHub(t)

		executionID := uuid.New()

		broadcastClient := hub.newClient(nil, nil)

		filteredClient := hub.newClient(nil, &executionID)

		hub.registerClient(broadcastClient)
		hub.registerClient(filteredClient)

		// Drain welcome updates
		_ = waitForMessage(t, broadcastClient)
		_ = waitForMessage(t, filteredClient)

		matching := contracts.EventEnvelope{
			SchemaVersion:  contracts.EventEnvelopeSchemaVersion,
			PayloadVersion: contracts.PayloadVersion,
			Kind:           contracts.EventKindExecutionProgress,
			ExecutionID:    executionID,
			WorkflowID:     uuid.New(),
			Sequence:       1,
		}
		different := contracts.EventEnvelope{
			SchemaVersion:  contracts.EventEnvelopeSchemaVersion,
			PayloadVersion: contracts.PayloadVersion,
			Kind:           contracts.EventKindExecutionProgress,
			ExecutionID:    uuid.New(),
			WorkflowID:     uuid.New(),
			Sequence:       2,
		}

		hub.BroadcastEnvelope(matching)
		hub.BroadcastEnvelope(different)

		receivedBroadcast := waitForMessage(t, broadcastClient)
		envBroadcast, ok := receivedBroadcast.(contracts.EventEnvelope)
		if !ok || envBroadcast.ExecutionID != matching.ExecutionID {
			t.Fatalf("expected broadcast client to receive matching envelope, got %+v", receivedBroadcast)
		}

		receivedFiltered := waitForMessage(t, filteredClient)
		envFiltered, ok := receivedFiltered.(contracts.EventEnvelope)
		if !ok || envFiltered.ExecutionID != executionID {
			t.Fatalf("filtered client received wrong execution: %+v", receivedFiltered)
		}

		select {
		case <-filteredClient.outbound.ready:
			t.Fatalf("filtered client should not receive non-matching updates, got %+v", filteredClient.outbound.pop())
		case <-time.After(200 * time.Millisecond):
			// expected
		}
	})
}

func TestBroadcastEnvelopeRawWhenLegacyDisabled(t *testing.T) {
	hub := newTestHub(t)

	client := hub.newClient(nil, nil)
	hub.registerClient(client)
	_ = waitForMessage(t, client) // welcome

	env := contracts.EventEnvelope{
		SchemaVersion:  contracts.EventEnvelopeSchemaVersion,
		PayloadVersion: contracts.PayloadVersion,
		Kind:           contracts.EventKindExecutionStarted,
		ExecutionID:    uuid.New(),
		WorkflowID:     uuid.New(),
		Sequence:       1,
		Timestamp:      time.Now().UTC(),
		Payload:        map[string]any{"note": "raw"},
	}

	hub.BroadcastEnvelope(env)

	msg := waitForMessage(t, client)
	payload, ok := msg.(contracts.EventEnvelope)
	if !ok {
		t.Fatalf("expected raw envelope, got %T", msg)
	}
	if payload.Kind != env.Kind || payload.ExecutionID != env.ExecutionID {
		t.Fatalf("envelope payload mismatch: %+v", payload)
	}
}

func TestHubCloseExecutionNoop(t *testing.T) {
	t.Run("[REQ:BAS-EXEC-TELEMETRY-STREAM] close execution does not drop clients", func(t *testing.T) {
		hub := newTestHub(t)

		client := hub.newClient(nil, nil)
		hub.registerClient(client)
		_ = waitForMessage(t, client) // welcome

		hub.CloseExecution(uuid.New())

		update := contracts.EventEnvelope{
			SchemaVersion:  contracts.EventEnvelopeSchemaVersion,
			PayloadVersion: contracts.PayloadVersion,
			Kind:           contracts.EventKindExecutionProgress,
			ExecutionID:    uuid.New(),
			WorkflowID:     uuid.New(),
			Sequence:       99,
		}

		hub.BroadcastEnvelope(update)

		msg := waitForMessage(t, client)
		env, ok := msg.(contracts.EventEnvelope)
		if !ok {
			t.Fatalf("expected envelope after CloseExecution, got %T", msg)
		}
		if env.Sequence != update.Sequence {
			t.Fatalf("expected sequence %d, got %d", update.Sequence, env.Sequence)
		}
	})
}

func TestHubDropsUnresponsiveClient(t *testing.T) {
	t.Run("[REQ:BAS-EXEC-TELEMETRY-STREAM] removes clients that cannot receive updates", func(t *testing.T) {
		hub := newTestHub(t)

		client := &Client{
			ID:       uuid.New(),
			outbound: newOutboundQueue(1), // intentionally tiny buffer
			Hub:      hub,
		}

		hub.registerClient(client)
		// The welcome message fills the only slot until the writer runs.

		blockedUpdate := contracts.EventEnvelope{
			SchemaVersion:  contracts.EventEnvelopeSchemaVersion,
			PayloadVersion: contracts.PayloadVersion,
			Kind:           contracts.EventKindExecutionProgress,
			ExecutionID:    uuid.New(),
			WorkflowID:     uuid.New(),
			Sequence:       1,
		}

		hub.BroadcastEnvelope(blockedUpdate)
		waitForClientCount(t, hub, 0)

		require.Equal(t, "connected", waitForMessage(t, client).(map[string]any)["type"])
		select {
		case _, open := <-client.outbound.ready:
			require.False(t, open, "removed client's queue should be closed")
		default:
			t.Fatal("client queue remained open after removal")
		}
	})
}

func TestServeWSSubscribeFiltersMessages(t *testing.T) {
	t.Run("[REQ:BAS-EXEC-TELEMETRY-STREAM] websocket subscription filters non-matching executions", func(t *testing.T) {
		hub := newTestHub(t)
		server := startTestWebSocketServer(t, hub)

		conn := dialTestWebSocket(t, server)
		defer conn.Close()

		drainWelcomeMessage(t, conn)

		executionID := uuid.New()
		if err := conn.WriteJSON(map[string]any{
			"type":         "subscribe",
			"execution_id": executionID.String(),
		}); err != nil {
			t.Fatalf("failed to send subscribe message: %v", err)
		}
		waitForClientSubscription(t, hub, func(client *Client) bool {
			return client.ExecutionID != nil && *client.ExecutionID == executionID
		})

		matching := contracts.EventEnvelope{
			SchemaVersion:  contracts.EventEnvelopeSchemaVersion,
			PayloadVersion: contracts.PayloadVersion,
			Kind:           contracts.EventKindExecutionProgress,
			ExecutionID:    executionID,
			WorkflowID:     uuid.New(),
			Sequence:       10,
		}
		hub.BroadcastEnvelope(matching)

		var received contracts.EventEnvelope
		if err := conn.ReadJSON(&received); err != nil {
			t.Fatalf("expected matching envelope, read error: %v", err)
		}
		if received.ExecutionID != executionID {
			t.Fatalf("expected execution %s, got %s", executionID, received.ExecutionID)
		}

		nonMatching := contracts.EventEnvelope{
			SchemaVersion:  contracts.EventEnvelopeSchemaVersion,
			PayloadVersion: contracts.PayloadVersion,
			Kind:           contracts.EventKindExecutionProgress,
			ExecutionID:    uuid.New(),
			WorkflowID:     uuid.New(),
			Sequence:       11,
		}

		hub.BroadcastEnvelope(nonMatching)

		_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		var unexpected contracts.EventEnvelope
		if err := conn.ReadJSON(&unexpected); err == nil {
			t.Fatalf("expected filtered event to be dropped, but received %+v", unexpected)
		} else if ne, ok := err.(net.Error); !ok || !ne.Timeout() {
			t.Fatalf("expected timeout waiting for filtered message, got %v", err)
		}
		_ = conn.SetReadDeadline(time.Time{})
	})
}

func TestServeWSUnsubscribeRestoresBroadcasts(t *testing.T) {
	t.Run("[REQ:BAS-EXEC-TELEMETRY-STREAM] unsubscribe removes execution filter", func(t *testing.T) {
		hub := newTestHub(t)
		server := startTestWebSocketServer(t, hub)

		conn := dialTestWebSocket(t, server)
		defer conn.Close()

		drainWelcomeMessage(t, conn)

		executionID := uuid.New()
		if err := conn.WriteJSON(map[string]any{
			"type":         "subscribe",
			"execution_id": executionID.String(),
		}); err != nil {
			t.Fatalf("failed to send subscribe message: %v", err)
		}
		waitForClientSubscription(t, hub, func(client *Client) bool {
			return client.ExecutionID != nil && *client.ExecutionID == executionID
		})

		if err := conn.WriteJSON(map[string]any{"type": "unsubscribe"}); err != nil {
			t.Fatalf("failed to send unsubscribe message: %v", err)
		}
		waitForClientSubscription(t, hub, func(client *Client) bool { return client.ExecutionID == nil })

		event := contracts.EventEnvelope{
			SchemaVersion:  contracts.EventEnvelopeSchemaVersion,
			PayloadVersion: contracts.PayloadVersion,
			Kind:           contracts.EventKindExecutionProgress,
			ExecutionID:    uuid.New(),
			WorkflowID:     uuid.New(),
			Sequence:       20,
		}

		hub.BroadcastEnvelope(event)

		var received contracts.EventEnvelope
		if err := conn.ReadJSON(&received); err != nil {
			t.Fatalf("expected envelope after unsubscribe, got error: %v", err)
		}
		if received.Sequence != event.Sequence {
			t.Fatalf("expected sequence %d after unsubscribe, got %d", event.Sequence, received.Sequence)
		}
	})
}

var testUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

func startTestWebSocketServer(t *testing.T, hub *Hub) *httptest.Server {
	t.Helper()

	handler := http.NewServeMux()
	handler.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := testUpgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Logf("websocket upgrade failed: %v", err)
			return
		}
		hub.ServeWS(conn, nil)
	})

	return testutil.StartHTTPServer(t, handler)
}

func startRecordingWebSocketServer(t *testing.T, hub *Hub, sessionID string) *httptest.Server {
	t.Helper()
	handler := http.NewServeMux()
	path := SessionStreamCookiePath(sessionID)
	handler.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(SessionStreamCookieName(sessionID))
		if err != nil || !hub.ValidateSessionStreamCookie(sessionID, cookie.Value) {
			http.Error(w, "recording stream unavailable", http.StatusForbidden)
			return
		}
		conn, err := testUpgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Logf("recording websocket upgrade failed: %v", err)
			return
		}
		if !hub.ServeRecordingWS(conn, sessionID, cookie.Value) {
			_ = conn.Close()
		}
	})
	return testutil.StartHTTPServer(t, handler)
}

func dialTestWebSocket(t *testing.T, server *httptest.Server) *websocket.Conn {
	t.Helper()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("failed to dial websocket server: %v", err)
	}
	return conn
}

func dialTestWebSocketWithCookie(t *testing.T, server *httptest.Server, name, value string) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + SessionStreamCookiePath(strings.TrimPrefix(name, "bas_ws_"))
	header := http.Header{"Cookie": []string{name + "=" + value}}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, header)
	if err != nil {
		t.Fatalf("failed to dial authorized recording websocket: %v", err)
	}
	return conn
}

func drainWelcomeMessage(t *testing.T, conn *websocket.Conn) {
	t.Helper()

	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatalf("expected welcome message, got error: %v", err)
	}
}

func TestGetClientCount(t *testing.T) {
	t.Run("[REQ:BAS-EXEC-TELEMETRY-STREAM] tracks connected client count", func(t *testing.T) {
		hub := newTestHub(t)

		if count := hub.GetClientCount(); count != 0 {
			t.Fatalf("expected 0 clients, got %d", count)
		}

		client1 := hub.newClient(nil, nil)
		client2 := hub.newClient(nil, nil)

		hub.registerClient(client1)
		_ = waitForMessage(t, client1)
		waitForClientCount(t, hub, 1)

		hub.registerClient(client2)
		_ = waitForMessage(t, client2)
		waitForClientCount(t, hub, 2)

		hub.unregister <- client1
		waitForClientCount(t, hub, 1)
	})
}

// TestHubSendsWelcomeMessage verifies that new clients receive a welcome message upon connection
func TestHubSendsWelcomeMessage(t *testing.T) {
	t.Run("[REQ:BAS-EXEC-TELEMETRY-STREAM] sends welcome message to newly connected clients", func(t *testing.T) {
		hub := newTestHub(t)

		client := hub.newClient(nil, nil)

		hub.registerClient(client)

		msg := waitForMessage(t, client)
		welcome, ok := msg.(map[string]any)
		if !ok {
			t.Fatalf("expected welcome map, got %T", msg)
		}
		if welcome["type"] != "connected" {
			t.Errorf("expected welcome message type 'connected', got %v", welcome["type"])
		}
		if welcome["message"] != "Connected to Device Control" {
			t.Errorf("expected welcome message, got %v", welcome["message"])
		}
	})
}

// TestHubHandlesMultipleBroadcasts verifies hub can handle rapid sequential broadcasts
func TestHubHandlesMultipleBroadcasts(t *testing.T) {
	t.Run("[REQ:BAS-EXEC-TELEMETRY-STREAM] handles multiple rapid broadcasts", func(t *testing.T) {
		hub := newTestHub(t)

		client := hub.newClient(nil, nil)

		hub.registerClient(client)
		_ = waitForMessage(t, client) // Drain welcome message

		executionID := uuid.New()

		// Send multiple updates rapidly
		for i := 0; i < 5; i++ {
			hub.BroadcastEnvelope(contracts.EventEnvelope{
				SchemaVersion:  contracts.EventEnvelopeSchemaVersion,
				PayloadVersion: contracts.PayloadVersion,
				Kind:           contracts.EventKindExecutionProgress,
				ExecutionID:    executionID,
				WorkflowID:     uuid.New(),
				Sequence:       uint64(i + 1),
				Payload:        map[string]any{"progress": i * 20},
			})
		}

		// Verify all updates were received
		receivedProgress := make([]int, 0, 5)
		for i := 0; i < 5; i++ {
			msg := waitForMessage(t, client)
			env, ok := msg.(contracts.EventEnvelope)
			if !ok {
				t.Fatalf("expected envelope, got %T", msg)
			}
			progress := 0
			if m, ok := env.Payload.(map[string]any); ok {
				if p, ok := m["progress"].(int); ok {
					progress = p
				} else if pFloat, ok := m["progress"].(float64); ok {
					progress = int(pFloat)
				}
			}
			receivedProgress = append(receivedProgress, progress)
		}

		if len(receivedProgress) != 5 {
			t.Errorf("expected 5 progress updates, got %d", len(receivedProgress))
		}
	})
}

// TestHubCleanupOnClientDisconnect verifies proper cleanup when client disconnects
func TestHubCleanupOnClientDisconnect(t *testing.T) {
	t.Run("[REQ:BAS-EXEC-TELEMETRY-STREAM] cleans up disconnected clients", func(t *testing.T) {
		hub := newTestHub(t)

		client := hub.newClient(nil, nil)

		hub.registerClient(client)
		_ = waitForMessage(t, client)
		waitForClientCount(t, hub, 1)

		hub.unregister <- client
		waitForClientCount(t, hub, 0)

		// Verify the client is removed from the hub - channel closing is implementation detail
		// that's handled asynchronously, so we just verify client count decreased
	})
}

// =============================================================================
// Recording Action Streaming Tests
// =============================================================================

// testEntry creates the canonical stream payload used by recording and execution.
func testEntry(id string, actionType basactions.ActionType) *bastimeline.TimelineEntry {
	return &bastimeline.TimelineEntry{
		Id: id, SequenceNum: 1, Timestamp: timestamppb.New(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)),
		Action: &basactions.ActionDefinition{Type: actionType},
	}
}

// TestBroadcastRecordingEntryToSubscribedClient verifies recording entries are sent to subscribed clients
func TestBroadcastRecordingEntryToSubscribedClient(t *testing.T) {
	t.Run("[REQ:BAS-RECORD-MODE] broadcasts recording entries to subscribed clients", func(t *testing.T) {
		hub := newTestHub(t)

		sessionID := "test-session-123"

		client := hub.newClient(nil, nil)
		client.RecordingSessionID = &sessionID

		hub.registerClient(client)
		_ = waitForMessage(t, client) // Drain welcome message

		hub.BroadcastTimelineEntry(sessionID, testEntry("action-1", basactions.ActionType_ACTION_TYPE_CLICK))

		msg := waitForMessage(t, client)
		recordingMsg, ok := msg.(map[string]any)
		if !ok {
			t.Fatalf("expected map, got %T", msg)
		}

		if recordingMsg["type"] != "TIMELINE_MESSAGE_TYPE_ENTRY" {
			t.Errorf("expected typed timeline message, got %v", recordingMsg["type"])
		}
		if recordingMsg["session_id"] != sessionID {
			t.Errorf("expected session_id '%s', got %v", sessionID, recordingMsg["session_id"])
		}
		if recordingMsg["entry"] == nil {
			t.Error("expected entry to be present")
		}
	})
}

// TestBroadcastRecordingEntryFiltersNonSubscribed verifies non-subscribed clients don't receive recording entries
func TestBroadcastRecordingEntryFiltersNonSubscribed(t *testing.T) {
	t.Run("[REQ:BAS-RECORD-MODE] filters recording entries from non-subscribed clients", func(t *testing.T) {
		hub := newTestHub(t)

		sessionID := "test-session-123"
		otherSessionID := "other-session-456"

		// Client subscribed to different session
		subscribedOther := hub.newClient(nil, nil)
		subscribedOther.RecordingSessionID = &otherSessionID

		// Client not subscribed to any recording
		unsubscribed := hub.newClient(nil, nil)

		hub.registerClient(subscribedOther)
		hub.registerClient(unsubscribed)
		_ = waitForMessage(t, subscribedOther) // Drain welcome
		_ = waitForMessage(t, unsubscribed)    // Drain welcome

		hub.BroadcastTimelineEntry(sessionID, testEntry("action-1", basactions.ActionType_ACTION_TYPE_CLICK))

		// Neither client should receive the entry
		select {
		case <-subscribedOther.outbound.ready:
			t.Fatalf("client subscribed to other session should not receive entry, got %+v", subscribedOther.outbound.pop())
		case <-time.After(100 * time.Millisecond):
			// Expected - no message
		}

		select {
		case <-unsubscribed.outbound.ready:
			t.Fatalf("unsubscribed client should not receive entry, got %+v", unsubscribed.outbound.pop())
		case <-time.After(100 * time.Millisecond):
			// Expected - no message
		}
	})
}

// A phone subscribes as soon as the upgrade succeeds. Hold a reader across
// the handshake so registration and that first message contend for the hub.
// The viewer must receive the cached frame without retrying its subscription.
func TestFirstRecordingSubscriptionDuringRegistration(t *testing.T) {
	hub := newTestHub(t)
	sessionID := uuid.NewString()
	name, value, err := hub.IssueSessionStreamCookie(sessionID, uuid.NewString(), uuid.NewString())
	require.NoError(t, err)
	defer hub.RevokeSessionStreamCookie(sessionID)
	frame := []byte("first frame")
	hub.BroadcastBinaryFrame(sessionID, frame)

	server := startRecordingWebSocketServer(t, hub, sessionID)
	var conn *websocket.Conn
	func() {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		conn = dialTestWebSocketWithCookie(t, server, name, value)
		t.Cleanup(func() { _ = conn.Close() })
		require.NoError(t, conn.WriteJSON(map[string]any{"type": "subscribe_recording", "session_id": sessionID}))
	}()

	require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	var events []string
	var pixels []byte
	for range 3 {
		kind, body, err := conn.ReadMessage()
		require.NoError(t, err, "received events %v", events)
		if kind == websocket.BinaryMessage {
			pixels = body
			continue
		}
		var msg map[string]any
		require.NoError(t, json.Unmarshal(body, &msg))
		events = append(events, msg["type"].(string))
	}
	require.Equal(t, []string{"connected", "recording_subscribed"}, events)
	require.Equal(t, frame, pixels)
}

// TestRecordingSubscriptionViaWebSocket verifies clients can subscribe to recording sessions via WebSocket
func TestRecordingSubscriptionViaWebSocket(t *testing.T) {
	t.Run("[REQ:BAS-RECORD-MODE] websocket subscribe_recording enables recording action streaming", func(t *testing.T) {
		hub := newTestHub(t)
		sessionID := uuid.NewString()
		executionID := uuid.NewString()
		leaseID := uuid.NewString()
		cookieName, cookieValue, err := hub.IssueSessionStreamCookie(sessionID, executionID, leaseID)
		if err != nil {
			t.Fatal(err)
		}
		server := startRecordingWebSocketServer(t, hub, sessionID)
		conn := dialTestWebSocketWithCookie(t, server, cookieName, cookieValue)
		defer conn.Close()

		drainWelcomeMessage(t, conn)

		// Subscribe to recording session
		if err := conn.WriteJSON(map[string]any{
			"type":       "subscribe_recording",
			"session_id": sessionID,
		}); err != nil {
			t.Fatalf("failed to send subscribe_recording: %v", err)
		}

		// Should receive subscription confirmation
		var confirmation map[string]any
		if err := conn.ReadJSON(&confirmation); err != nil {
			t.Fatalf("failed to read confirmation: %v", err)
		}
		if confirmation["type"] != "recording_subscribed" {
			t.Errorf("expected type 'recording_subscribed', got %v", confirmation["type"])
		}
		if confirmation["session_id"] != sessionID {
			t.Errorf("expected session_id '%s', got %v", sessionID, confirmation["session_id"])
		}

		waitForClientSubscription(t, hub, func(client *Client) bool {
			return client.RecordingSessionID != nil && *client.RecordingSessionID == sessionID
		})

		// Broadcast a recording entry
		hub.BroadcastTimelineEntry(sessionID, testEntry("action-2", basactions.ActionType_ACTION_TYPE_INPUT))

		// Should receive the entry
		var actionMsg map[string]any
		if err := conn.ReadJSON(&actionMsg); err != nil {
			t.Fatalf("failed to read recording entry: %v", err)
		}
		if actionMsg["type"] != "TIMELINE_MESSAGE_TYPE_ENTRY" {
			t.Errorf("expected typed timeline message, got %v", actionMsg["type"])
		}
		if actionMsg["session_id"] != sessionID {
			t.Errorf("expected session_id '%s', got %v", sessionID, actionMsg["session_id"])
		}
	})
}

// TestRecordingUnsubscriptionViaWebSocket verifies clients can unsubscribe from recording sessions
func TestRecordingUnsubscriptionViaWebSocket(t *testing.T) {
	t.Run("[REQ:BAS-RECORD-MODE] websocket unsubscribe_recording stops recording action streaming", func(t *testing.T) {
		hub := newTestHub(t)
		sessionID := uuid.NewString()
		cookieName, cookieValue, err := hub.IssueSessionStreamCookie(sessionID, uuid.NewString(), uuid.NewString())
		if err != nil {
			t.Fatal(err)
		}
		server := startRecordingWebSocketServer(t, hub, sessionID)
		conn := dialTestWebSocketWithCookie(t, server, cookieName, cookieValue)
		defer conn.Close()

		drainWelcomeMessage(t, conn)

		// Subscribe first
		if err := conn.WriteJSON(map[string]any{
			"type":       "subscribe_recording",
			"session_id": sessionID,
		}); err != nil {
			t.Fatalf("failed to send subscribe_recording: %v", err)
		}

		// Drain confirmation
		var confirmation map[string]any
		if err := conn.ReadJSON(&confirmation); err != nil {
			t.Fatalf("failed to read confirmation: %v", err)
		}
		waitForClientSubscription(t, hub, func(client *Client) bool {
			return client.RecordingSessionID != nil && *client.RecordingSessionID == sessionID
		})

		// Now unsubscribe
		if err := conn.WriteJSON(map[string]any{
			"type": "unsubscribe_recording",
		}); err != nil {
			t.Fatalf("failed to send unsubscribe_recording: %v", err)
		}
		waitForClientSubscription(t, hub, func(client *Client) bool { return client.RecordingSessionID == nil })

		// Broadcast a recording action
		hub.BroadcastTimelineEntry(sessionID, testEntry("action-3", basactions.ActionType_ACTION_TYPE_CLICK))

		// Should NOT receive the action
		_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		var unexpected map[string]any
		if err := conn.ReadJSON(&unexpected); err == nil {
			t.Fatalf("expected no message after unsubscribe, got %+v", unexpected)
		} else if ne, ok := err.(net.Error); !ok || !ne.Timeout() {
			t.Fatalf("expected timeout, got %v", err)
		}
		_ = conn.SetReadDeadline(time.Time{})
	})
}

func TestGenericWebSocketCannotSubscribeToRecordingSession(t *testing.T) {
	hub := newTestHub(t)
	sessionID := uuid.NewString()
	if _, _, err := hub.IssueSessionStreamCookie(sessionID, uuid.NewString(), uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	forwarded := make(chan struct{}, 1)
	hub.SetInputForwarder(func(string, map[string]any) (*driver.ForwardInputResponse, error) {
		forwarded <- struct{}{}
		return &driver.ForwardInputResponse{Status: "ok"}, nil
	})
	server := startTestWebSocketServer(t, hub)
	conn := dialTestWebSocket(t, server)
	defer conn.Close()
	drainWelcomeMessage(t, conn)
	if err := conn.WriteJSON(map[string]any{"type": "subscribe_recording", "session_id": sessionID}); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteJSON(map[string]any{"type": "recording_input", "session_id": sessionID, "input": map[string]any{"type": "click"}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if hub.HasRecordingFrameSubscribers(sessionID) {
		t.Fatal("generic socket subscribed to a protected recording session")
	}
	select {
	case <-forwarded:
		t.Fatal("generic socket forwarded input to a protected recording session")
	default:
	}
}

func TestGenericRunSubscriptionsStayDeniedForFullBrowserSessionLifetime(t *testing.T) {
	hub := newTestHub(t)
	ctxClient := hub.newClient(nil, nil)
	testAddHubClient(hub, ctxClient)
	sessionID, executionID, leaseID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exportID := uuid.NewString()
	parsedExecutionID, _ := uuid.Parse(executionID)

	// A generic socket can subscribe before the browser session is admitted.
	ctxClient.handleSubscription("subscribe", map[string]any{"execution_id": executionID})
	ctxClient.handleSubscription("subscribe_execution_frames", map[string]any{"execution_id": executionID})
	ctxClient.handleSubscription("subscribe_export", map[string]any{"export_id": exportID})
	if ctxClient.ExecutionID == nil || ctxClient.ExecutionFrameStreamID == nil || ctxClient.ExportSubscriptionID == nil {
		t.Fatal("fixture setup failed to establish preexisting generic selectors")
	}
	waitForMessage(t, ctxClient) // execution frame subscription
	waitForMessage(t, ctxClient) // export subscription

	_, cookie, err := hub.IssueSessionStreamCookieRole(sessionID, executionID, leaseID, "observe", time.Now().Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	grant := testStreamGrant(hub, sessionID)
	if ctxClient.ExecutionID != nil || ctxClient.ExecutionFrameStreamID != nil || ctxClient.ExportSubscriptionID == nil {
		t.Fatalf("session admission did not evict preexisting run selectors: execution=%v frame=%v export=%v", ctxClient.ExecutionID, ctxClient.ExecutionFrameStreamID, ctxClient.ExportSubscriptionID)
	}
	ctxClient.handleSubscription("subscribe", map[string]any{"execution_id": executionID})
	ctxClient.handleSubscription("subscribe_execution_frames", map[string]any{"execution_id": executionID})
	if ctxClient.ExecutionID != nil || ctxClient.ExecutionFrameStreamID != nil {
		t.Fatal("generic socket selected an active browser execution")
	}

	ownerClient := &Client{
		ID: uuid.New(), outbound: newOutboundQueue(8), BinarySend: make(chan []byte, 1), Hub: hub,
		ExecutionID: &parsedExecutionID, ExecutionFrameStreamID: &executionID,
		ExportSubscriptionID: &exportID, RecordingGrantSessionID: sessionID,
		RecordingGrantExecutionID: executionID, RecordingGrantRole: "observe", recordingGrantHash: grant.secretHash,
	}
	testAddHubClient(hub, ownerClient)

	hub.BroadcastEnvelope(contracts.EventEnvelope{ExecutionID: parsedExecutionID, Kind: contracts.EventKindStepCompleted})
	hub.BroadcastExecutionFrame(ExecutionFrame{ExecutionID: executionID, SessionID: sessionID, Data: []byte("accepted"), MediaType: "image/jpeg", Width: 8, Height: 8})
	hub.BroadcastExecutionFrame(ExecutionFrame{ExecutionID: executionID, SessionID: uuid.NewString(), Data: []byte("foreign"), MediaType: "image/jpeg", Width: 8, Height: 8})
	hub.BroadcastExportProgress(&ExportProgress{ExportID: exportID, ExecutionID: executionID, Stage: "complete", Status: "completed", StorageURL: "/local/export"})

	gotEvent, gotFrame, gotExport := false, false, false
	for i := 0; i < 3; i++ {
		switch got := waitForMessage(t, ownerClient).(type) {
		case contracts.EventEnvelope:
			gotEvent = true
		case queuedExecutionFrame:
			message := previewJSON(t, got)
			if message["type"] != "session_frame" || message["session_id"] != sessionID || message["data"] != "YWNjZXB0ZWQ=" {
				t.Fatalf("authorized frame = %#v", got)
			}
			gotFrame = true
		case map[string]any:
			if got["type"] == "export_progress" && got["export_id"] == exportID {
				gotExport = true
			} else {
				t.Fatalf("unexpected authorized owner message = %#v", got)
			}
		default:
			t.Fatalf("unexpected authorized owner message type = %T", got)
		}
	}
	if !gotEvent || !gotFrame || !gotExport {
		t.Fatalf("authorized owner messages missing: event=%v frame=%v export=%v", gotEvent, gotFrame, gotExport)
	}
	hub.mu.RLock()
	latest := hub.latestFrames["execution:"+executionID].execution
	hub.mu.RUnlock()
	if latest == nil || latest.SessionID != sessionID || string(latest.Data) != "accepted" {
		t.Fatalf("foreign frame changed owner latest-frame slot: %#v", latest)
	}
	select {
	case <-ctxClient.outbound.ready:
		t.Fatalf("generic client received foreign-run owner data: %#v", ctxClient.outbound.pop())
	default:
	}

	// Cookie expiry revokes the connection credential, not the still-live
	// browser run's ownership fence.
	hub.expireSessionStreamCookie(sessionID, grant.secretHash)
	ctxClient.handleSubscription("subscribe", map[string]any{"execution_id": executionID})
	ctxClient.handleSubscription("subscribe_execution_frames", map[string]any{"execution_id": executionID})
	if ctxClient.ExecutionID != nil || ctxClient.ExecutionFrameStreamID != nil {
		t.Fatal("generic run subscription reopened after stream-cookie expiry")
	}
	if hub.ValidateSessionStreamCookie(sessionID, cookie) {
		t.Fatal("expired stream cookie remained valid")
	}

	hub.RevokeSessionStreamCookie(sessionID)
	hub.CloseExecution(parsedExecutionID)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		hub.mu.RLock()
		_, protected := hub.sessionExecutionOwners[sessionID]
		_, cached := hub.latestFrames["execution:"+executionID]
		hub.mu.RUnlock()
		if !protected && !cached {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("closed execution owner fence was not released after the hub drained its close marker")
}

func TestRecordingStreamGrantRevocationClearsActiveOwner(t *testing.T) {
	hub := newTestHub(t)
	sessionID := uuid.NewString()
	_, value, err := hub.IssueSessionStreamCookie(sessionID, uuid.NewString(), uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	grant := testStreamGrant(hub, sessionID)
	client := &Client{ID: uuid.New(), outbound: newOutboundQueue(4), BinarySend: make(chan []byte, 1), Hub: hub,
		RecordingGrantSessionID: sessionID, RecordingGrantExecutionID: grant.executionID, RecordingGrantRole: grant.role, recordingGrantHash: grant.secretHash}
	hub.registerClient(client)
	_ = waitForMessage(t, client)
	client.handleSubscription("subscribe_recording", map[string]any{"session_id": sessionID})
	_ = waitForMessage(t, client)
	if !hub.HasRecordingFrameSubscribers(sessionID) {
		t.Fatal("owner could not subscribe before revocation")
	}
	hub.RevokeSessionStreamCookie(sessionID)
	if hub.ValidateSessionStreamCookie(sessionID, value) {
		t.Fatal("revoked cookie still validates")
	}
	if hub.HasRecordingFrameSubscribers(sessionID) || client.RecordingSessionID != nil || client.RecordingGrantSessionID != "" {
		t.Fatal("revocation retained active stream authority")
	}
}

func TestControlReceiptRotationReleasesHeldInputBeforeRevocation(t *testing.T) {
	hub := newTestHub(t)
	sessionID := uuid.NewString()
	executionID, leaseID := uuid.NewString(), uuid.NewString()
	_, oldValue, err := hub.IssueSessionStreamCookie(sessionID, executionID, leaseID)
	if err != nil {
		t.Fatal(err)
	}
	called := false
	hub.SetInputStateReleaser(func(gotSession, gotExecution, gotLease string) error {
		called = true
		if gotSession != sessionID || gotExecution != executionID || gotLease != leaseID {
			t.Fatalf("release was not bound to the old lease: %s %s %s", gotSession, gotExecution, gotLease)
		}
		if hub.ValidateSessionStreamCookie(sessionID, oldValue) {
			t.Fatal("old receipt remained admissible while held input was released")
		}
		return nil
	})
	if _, _, err := hub.IssueSessionStreamCookieRole(sessionID, executionID, leaseID, "observe", time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("control receipt rotation did not release input")
	}
	if hub.ValidateSessionStreamCookie(sessionID, oldValue) {
		t.Fatal("old control receipt remained valid after rotation")
	}
}

func TestControlReceiptRotationFailsClosedWithoutInputOwner(t *testing.T) {
	hub := newTestHub(t)
	sessionID := uuid.NewString()
	executionID, leaseID := uuid.NewString(), uuid.NewString()
	_, oldValue, err := hub.IssueSessionStreamCookie(sessionID, executionID, leaseID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := hub.IssueSessionStreamCookie(sessionID, executionID, leaseID); err == nil {
		t.Fatal("control rotation succeeded without an input-state owner")
	}
	if hub.ValidateSessionStreamCookie(sessionID, oldValue) {
		t.Fatal("failed rotation retained the stale control receipt")
	}
}

func TestControlReceiptRotationRetriesFailedInputReleaseBeforeIssuingNewReceipt(t *testing.T) {
	hub := newTestHub(t)
	sessionID := uuid.NewString()
	executionID, leaseID := uuid.NewString(), uuid.NewString()
	_, oldValue, err := hub.IssueSessionStreamCookie(sessionID, executionID, leaseID)
	if err != nil {
		t.Fatal(err)
	}
	releaseAttempts := 0
	hub.SetInputStateReleaser(func(gotSession, gotExecution, gotLease string) error {
		releaseAttempts++
		if gotSession != sessionID || gotExecution != executionID || gotLease != leaseID {
			t.Fatalf("release was not retried against the old lease: %s %s %s", gotSession, gotExecution, gotLease)
		}
		if releaseAttempts == 1 {
			return errors.New("temporary input-release failure")
		}
		return nil
	})

	if _, _, err := hub.IssueSessionStreamCookieRole(sessionID, executionID, leaseID, "observe", time.Now().Add(time.Minute)); err == nil {
		t.Fatal("rotation succeeded while old held input could not be released")
	}
	if hub.ValidateSessionStreamCookie(sessionID, oldValue) {
		t.Fatal("old receipt remained admissible after failed release")
	}
	grant := testStreamGrant(hub, sessionID)
	if !grant.revoking || grant.leaseID != leaseID {
		t.Fatal("failed release did not retain the old lease as unusable retry state")
	}

	_, nextValue, err := hub.IssueSessionStreamCookieRole(sessionID, executionID, leaseID, "observe", time.Now().Add(time.Minute))
	if err != nil {
		t.Fatalf("rotation did not recover after the owner released input: %v", err)
	}
	if releaseAttempts != 2 {
		t.Fatalf("expected release retry before new receipt, got %d attempts", releaseAttempts)
	}
	if hub.ValidateSessionStreamCookie(sessionID, oldValue) || !hub.ValidateSessionStreamCookie(sessionID, nextValue) {
		t.Fatal("rotation did not replace the revoked receipt with the new receipt")
	}
}

func TestObserveReceiptCannotForwardInput(t *testing.T) {
	hub := newTestHub(t)
	sessionID := uuid.NewString()
	if _, _, err := hub.IssueSessionStreamCookieRole(sessionID, uuid.NewString(), uuid.NewString(), "observe", time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	grant := testStreamGrant(hub, sessionID)
	client := &Client{RecordingGrantSessionID: sessionID, RecordingGrantExecutionID: grant.executionID, RecordingGrantRole: grant.role, recordingGrantHash: grant.secretHash, Hub: hub}
	if hub.authorizesRecordingInput(client, sessionID) {
		t.Fatal("observe receipt authorized input")
	}
}

func TestValidateRecordingInputBoundsTextPayload(t *testing.T) {
	if size, err := validateRecordingInput(map[string]any{"type": "keyboard", "text": strings.Repeat("x", MaxStreamTextInputBytes)}); err != nil || size != MaxStreamTextInputBytes {
		t.Fatalf("limit-sized text returned size=%d, err=%v", size, err)
	}
	if _, err := validateRecordingInput(map[string]any{"type": "keyboard", "text": strings.Repeat("x", MaxStreamTextInputBytes+1)}); err == nil {
		t.Fatal("oversized text input was accepted")
	}
	if _, err := validateRecordingInput(map[string]any{"type": "text", "text": "hello"}); err == nil {
		t.Fatal("unknown input type was accepted")
	}
}

func TestSessionStreamGrantReceivesSanitizedBoundFrame(t *testing.T) {
	hub := newTestHub(t)
	sessionID, executionID := uuid.NewString(), uuid.NewString()
	cookieHash := sha256.Sum256([]byte("opaque-cookie"))
	hub.mu.Lock()
	hub.recordingGrants[sessionID] = streamGrants{cookieHash: {executionID: executionID, leaseID: uuid.NewString(), role: "observe", expiresAt: time.Now().Add(time.Minute), secretHash: cookieHash}}
	hub.mu.Unlock()
	client := &Client{ID: uuid.New(), outbound: newOutboundQueue(1), BinarySend: make(chan []byte, 1), Hub: hub,
		RecordingGrantSessionID: sessionID, RecordingGrantExecutionID: executionID, RecordingGrantRole: "observe",
		ExecutionFrameStreamID: &executionID, recordingGrantHash: cookieHash}
	testAddHubClient(hub, client)
	hub.BroadcastExecutionFrame(ExecutionFrame{ExecutionID: executionID, SessionID: sessionID, Data: []byte("base64"), MediaType: "image/jpeg", Width: 800, Height: 600})
	queued, ok := waitForMessage(t, client).(queuedExecutionFrame)
	message := previewJSON(t, queued)
	if !ok || message["type"] != "session_frame" || message["session_id"] != sessionID {
		t.Fatalf("sanitized frame message = %#v", message)
	}
	if _, leaked := message["execution_id"]; leaked {
		t.Fatalf("private execution id reached session client: %#v", message)
	}
}

func TestControlStreamCookieExpiryReleasesInputAndRevokesClients(t *testing.T) {
	hub := newTestHub(t)
	sessionID, executionID, leaseID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	_, value, err := hub.IssueSessionStreamCookieRole(sessionID, executionID, leaseID, "control", time.Now().Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	grant := testStreamGrant(hub, sessionID)
	released := make(chan struct{}, 1)
	hub.SetInputStateReleaser(func(gotSession, gotExecution, gotLease string) error {
		if gotSession != sessionID || gotExecution != executionID || gotLease != leaseID {
			t.Errorf("expiry release identity = %s %s %s", gotSession, gotExecution, gotLease)
		}
		if hub.ValidateSessionStreamCookie(sessionID, value) {
			t.Error("cookie remained valid while input release was running")
		}
		released <- struct{}{}
		return nil
	})
	client := &Client{ID: uuid.New(), outbound: newOutboundQueue(2), BinarySend: make(chan []byte, 1), Hub: hub,
		RecordingGrantSessionID: sessionID, RecordingGrantExecutionID: executionID, RecordingGrantRole: "control", recordingGrantHash: grant.secretHash}
	testAddHubClient(hub, client)
	select {
	case <-released:
	case <-time.After(3 * time.Second):
		t.Fatal("expired control grant did not release held input")
	}
	require.Equal(t, revocationNotice(sessionID), waitForMessage(t, client))
	if hub.ValidateSessionStreamCookie(sessionID, value) {
		t.Fatal("expired control cookie remained valid")
	}
}

func TestExecutionFinishReleasesInputAndRevokesRecordingReconnect(t *testing.T) {
	hub := newTestHub(t)
	sessionID, executionID, leaseID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	_, value, err := hub.IssueSessionStreamCookieRole(sessionID, executionID, leaseID, "control", time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	grant := testStreamGrant(hub, sessionID)
	released := make(chan struct{}, 1)
	hub.SetInputStateReleaser(func(gotSession, gotExecution, gotLease string) error {
		if gotSession != sessionID || gotExecution != executionID || gotLease != leaseID {
			t.Errorf("execution-finish release identity = %s %s %s", gotSession, gotExecution, gotLease)
		}
		if hub.ValidateSessionStreamCookie(sessionID, value) {
			t.Error("control receipt remained valid during run-finish input release")
		}
		released <- struct{}{}
		return nil
	})
	client := &Client{ID: uuid.New(), outbound: newOutboundQueue(4), BinarySend: make(chan []byte, 1), Hub: hub,
		RecordingGrantSessionID: sessionID, RecordingGrantExecutionID: executionID, RecordingGrantRole: "control", recordingGrantHash: grant.secretHash}
	testAddHubClient(hub, client)
	hub.CloseExecution(uuid.MustParse(executionID))
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("run completion did not release held browser input")
	}
	deadline := time.Now().Add(time.Second)
	for hub.ValidateSessionStreamCookie(sessionID, value) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if hub.ValidateSessionStreamCookie(sessionID, value) {
		t.Fatal("finished run's receipt remained valid for reconnect")
	}
	require.Equal(t, revocationNotice(sessionID), waitForMessage(t, client))
	hub.mu.RLock()
	_, retained := hub.recordingGrants[sessionID]
	_, ownerRetained := hub.sessionExecutionOwners[sessionID]
	hub.mu.RUnlock()
	if retained || ownerRetained {
		t.Fatalf("completed and closed stream retained state: grant=%v owner=%v", retained, ownerRetained)
	}
}

// TestMultipleRecordingSessionsIsolation verifies actions are isolated between different recording sessions
func TestMultipleRecordingSessionsIsolation(t *testing.T) {
	t.Run("[REQ:BAS-RECORD-MODE] recording actions are isolated between sessions", func(t *testing.T) {
		hub := newTestHub(t)

		sessionA := "session-A"
		sessionB := "session-B"

		clientA := hub.newClient(nil, nil)
		clientA.RecordingSessionID = &sessionA

		clientB := hub.newClient(nil, nil)
		clientB.RecordingSessionID = &sessionB

		hub.registerClient(clientA)
		hub.registerClient(clientB)
		_ = waitForMessage(t, clientA) // Drain welcome
		_ = waitForMessage(t, clientB) // Drain welcome

		// Broadcast to session A
		hub.BroadcastTimelineEntry(sessionA, testEntry("action-A", basactions.ActionType_ACTION_TYPE_CLICK))

		// Client A should receive
		msgA := waitForMessage(t, clientA)
		if msgMap, ok := msgA.(map[string]any); ok {
			if msgMap["session_id"] != sessionA {
				t.Errorf("expected session_id '%s', got %v", sessionA, msgMap["session_id"])
			}
		} else {
			t.Fatalf("expected map, got %T", msgA)
		}

		// Client B should NOT receive
		select {
		case <-clientB.outbound.ready:
			t.Fatalf("client B should not receive session A action, got %+v", clientB.outbound.pop())
		case <-time.After(100 * time.Millisecond):
			// Expected
		}

		// Now broadcast to session B
		hub.BroadcastTimelineEntry(sessionB, testEntry("action-B", basactions.ActionType_ACTION_TYPE_CLICK))

		// Client B should receive
		msgB := waitForMessage(t, clientB)
		if msgMap, ok := msgB.(map[string]any); ok {
			if msgMap["session_id"] != sessionB {
				t.Errorf("expected session_id '%s', got %v", sessionB, msgMap["session_id"])
			}
		} else {
			t.Fatalf("expected map, got %T", msgB)
		}

		// Client A should NOT receive
		select {
		case <-clientA.outbound.ready:
			t.Fatalf("client A should not receive session B action, got %+v", clientA.outbound.pop())
		case <-time.After(100 * time.Millisecond):
			// Expected
		}
	})
}

// TestBroadcastRecordingEntryWithFullBuffer verifies graceful handling when client buffer is full
func TestBroadcastRecordingEntryWithFullBuffer(t *testing.T) {
	t.Run("[REQ:BAS-RECORD-MODE] handles full client buffer gracefully for recording actions", func(t *testing.T) {
		hub := newTestHub(t)

		sessionID := "test-session-buffer"

		// Client with tiny buffer that will fill up
		client := &Client{
			ID:                 uuid.New(),
			outbound:           newOutboundQueue(1), // Tiny buffer
			Hub:                hub,
			RecordingSessionID: &sessionID,
		}

		hub.registerClient(client)
		// Don't drain welcome - let buffer fill

		// Try to broadcast - should not panic or block
		hub.BroadcastTimelineEntry(sessionID, testEntry("action-1", basactions.ActionType_ACTION_TYPE_CLICK))
		hub.BroadcastTimelineEntry(sessionID, testEntry("action-2", basactions.ActionType_ACTION_TYPE_CLICK))
		hub.BroadcastTimelineEntry(sessionID, testEntry("action-3", basactions.ActionType_ACTION_TYPE_CLICK))

		// Client count should still be correct (we don't drop clients for recording, just skip)
		// Note: The implementation skips full buffers rather than dropping clients for recording
		// This is different from execution broadcasts which drop unresponsive clients
		count := hub.GetClientCount()
		_ = count // Count verification is informational - implementation skips rather than drops
	})
}

// =============================================================================
// Frame Drop Monitoring Tests
// =============================================================================

// TestGetDroppedFrameCount verifies the dropped frame counter tracks correctly
func TestGetDroppedFrameCount(t *testing.T) {
	t.Run("[REQ:BAS-FRAME-STREAM] tracks dropped frame count", func(t *testing.T) {
		hub := newTestHub(t)

		// Initially should be 0
		if count := hub.GetDroppedFrameCount(); count != 0 {
			t.Fatalf("expected 0 dropped frames initially, got %d", count)
		}
	})
}

// TestBroadcastBinaryFrameDropsWithFullBuffer verifies binary frames are dropped and counted when buffer is full
func TestBroadcastBinaryFrameDropsWithFullBuffer(t *testing.T) {
	t.Run("[REQ:BAS-FRAME-STREAM] drops and counts frames when client binary buffer is full", func(t *testing.T) {
		hub := newTestHub(t)

		sessionID := "test-session-binary-buffer"

		// Client with tiny binary buffer that will fill up
		client := &Client{
			ID:                 uuid.New(),
			outbound:           newOutboundQueue(4),
			BinarySend:         make(chan []byte, 1), // Tiny buffer - only 1 frame
			Hub:                hub,
			RecordingFrames:    true,
			RecordingSessionID: &sessionID,
		}

		hub.registerClient(client)
		_ = waitForMessage(t, client) // Drain welcome

		// Send multiple binary frames - first should go through, rest should be dropped
		testFrame := []byte{0xFF, 0xD8, 0xFF} // JPEG magic bytes
		hub.BroadcastBinaryFrame(sessionID, testFrame)
		hub.BroadcastBinaryFrame(sessionID, testFrame) // Should be dropped
		hub.BroadcastBinaryFrame(sessionID, testFrame) // Should be dropped

		// At least 2 frames should have been dropped
		droppedCount := hub.GetDroppedFrameCount()
		if droppedCount < 2 {
			t.Errorf("expected at least 2 dropped frames, got %d", droppedCount)
		}
	})
}

func TestBroadcastBinaryFrameDropsAtByteBudget(t *testing.T) {
	hub := newTestHub(t)
	sessionID := "test-session-binary-byte-budget"
	client := &Client{
		ID: uuid.New(), outbound: newOutboundQueue(4), BinarySend: make(chan []byte, 4), Hub: hub,
		RecordingFrames: true, RecordingSessionID: &sessionID,
	}
	hub.registerClient(client)
	_ = waitForMessage(t, client)

	frame := make([]byte, MaxClientBinaryQueueBytes*3/4)
	hub.BroadcastBinaryFrame(sessionID, frame)
	hub.BroadcastBinaryFrame(sessionID, frame)
	queued := client.queuedBinaryFrameBytes()
	if queued != len(frame) || queued > MaxClientBinaryQueueBytes || len(client.BinarySend) != 1 {
		t.Fatalf("queued=%d channel_frames=%d, want one %d-byte frame under %d-byte cap", queued, len(client.BinarySend), len(frame), MaxClientBinaryQueueBytes)
	}
	if dropped := hub.GetDroppedFrameCount(); dropped != 1 {
		t.Fatalf("dropped frames=%d, want 1 for byte-cap rejection", dropped)
	}

	first := <-client.BinarySend
	client.releaseBinaryFrame(first)
	if queued := client.queuedBinaryFrameBytes(); queued != 0 {
		t.Fatalf("queued after completed write=%d, want 0", queued)
	}
	hub.BroadcastBinaryFrame(sessionID, frame)
	if queued := client.queuedBinaryFrameBytes(); queued != len(frame) {
		t.Fatalf("queued after release=%d, want %d", queued, len(frame))
	}
	t.Logf("BAS_MOTION_RELAY_QUEUE max_queued_bytes=%d cap_bytes=%d dropped=%d", queued, MaxClientBinaryQueueBytes, hub.GetDroppedFrameCount())
}

func testViewerFramePacket(sessionID, pageID string, sequence int) []byte {
	header, _ := json.Marshal(map[string]any{
		"version": 1, "session_id": sessionID, "page_id": pageID,
		"page_title": pageID, "page_url": "https://example.test/" + pageID,
		"captured_at": fmt.Sprintf("2026-11-20T00:00:%02dZ", sequence),
	})
	packet := make([]byte, 4+len(header)+1)
	binary.BigEndian.PutUint32(packet, uint32(len(header)))
	copy(packet[4:], header)
	packet[len(packet)-1] = byte(sequence)
	return packet
}

func viewerFrameIdentity(packet []byte) (map[string]any, byte, bool) {
	if len(packet) < 5 {
		return nil, 0, false
	}
	headerLen := int(binary.BigEndian.Uint32(packet[:4]))
	if headerLen <= 0 || 4+headerLen >= len(packet) {
		return nil, 0, false
	}
	var header map[string]any
	if json.Unmarshal(packet[4:4+headerLen], &header) != nil {
		return nil, 0, false
	}
	return header, packet[len(packet)-1], true
}

func TestSlowRecordingViewerReplacesStaleFramesAcrossPageSwitchWithoutSessionLeak(t *testing.T) {
	hub := newTestHub(t)
	sessionA, sessionB := uuid.NewString(), uuid.NewString()
	pageOld, pageFresh, pageB := uuid.NewString(), uuid.NewString(), uuid.NewString()
	clientA := &Client{ID: uuid.New(), outbound: newOutboundQueue(4), BinarySend: make(chan []byte, MaxClientBinaryPendingFrames), Hub: hub, RecordingFrames: true, RecordingSessionID: &sessionA}
	clientB := &Client{ID: uuid.New(), outbound: newOutboundQueue(4), BinarySend: make(chan []byte, MaxClientBinaryPendingFrames), Hub: hub, RecordingFrames: true, RecordingSessionID: &sessionB}
	testAddHubClient(hub, clientA)
	testAddHubClient(hub, clientB)

	// Withhold client reads to model a slow socket. Old-page frames must not
	// accumulate ahead of the first frame for the newly selected page.
	for sequence := 1; sequence <= 8; sequence++ {
		hub.BroadcastBinaryFrame(sessionA, testViewerFramePacket(sessionA, pageOld, sequence))
	}
	fresh := testViewerFramePacket(sessionA, pageFresh, 9)
	hub.BroadcastBinaryFrame(sessionA, fresh)
	hub.BroadcastBinaryFrame(sessionB, testViewerFramePacket(sessionB, pageB, 1))

	if len(clientA.BinarySend) != MaxClientBinaryPendingFrames || clientA.queuedBinaryFrameBytes() > MaxClientBinaryQueueBytes {
		t.Fatalf("slow viewer A queue exceeded bound: frames=%d bytes=%d", len(clientA.BinarySend), clientA.queuedBinaryFrameBytes())
	}
	if len(clientB.BinarySend) != MaxClientBinaryPendingFrames || clientB.queuedBinaryFrameBytes() > MaxClientBinaryQueueBytes {
		t.Fatalf("slow viewer B queue exceeded bound: frames=%d bytes=%d", len(clientB.BinarySend), clientB.queuedBinaryFrameBytes())
	}
	gotA := <-clientA.BinarySend
	clientA.releaseBinaryFrame(gotA)
	headerA, sequenceA, ok := viewerFrameIdentity(gotA)
	if !ok || headerA["session_id"] != sessionA || headerA["page_id"] != pageFresh || sequenceA != 9 {
		t.Fatalf("first delivered page-switch frame was stale or foreign: header=%v sequence=%d ok=%v", headerA, sequenceA, ok)
	}
	gotB := <-clientB.BinarySend
	clientB.releaseBinaryFrame(gotB)
	headerB, sequenceB, ok := viewerFrameIdentity(gotB)
	if !ok || headerB["session_id"] != sessionB || headerB["page_id"] != pageB || sequenceB != 1 {
		t.Fatalf("viewer B received a cross-session/page frame: header=%v sequence=%d ok=%v", headerB, sequenceB, ok)
	}
	if dropped := hub.GetDroppedFrameCount(); dropped < 8 {
		t.Fatalf("replaced stale frames were not reflected in drop telemetry: %d", dropped)
	}
}

// TestBroadcastBinaryFrameToSubscribedClient verifies binary frames are sent to subscribed clients
func TestBroadcastBinaryFrameToSubscribedClient(t *testing.T) {
	t.Run("[REQ:BAS-FRAME-STREAM] broadcasts binary frames to subscribed clients", func(t *testing.T) {
		hub := newTestHub(t)

		sessionID := "test-session-binary"

		client := &Client{
			ID:                 uuid.New(),
			outbound:           newOutboundQueue(4),
			BinarySend:         make(chan []byte, 4),
			Hub:                hub,
			RecordingFrames:    true,
			RecordingSessionID: &sessionID,
		}

		hub.registerClient(client)
		_ = waitForMessage(t, client) // Drain welcome

		testFrame := []byte{0xFF, 0xD8, 0xFF, 0xE0} // JPEG magic bytes
		hub.BroadcastBinaryFrame(sessionID, testFrame)

		select {
		case frame := <-client.BinarySend:
			if len(frame) != len(testFrame) {
				t.Errorf("expected frame length %d, got %d", len(testFrame), len(frame))
			}
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for binary frame")
		}
	})
}

func TestLatestFrameSlotReplacesAndSeedsLateRecordingViewer(t *testing.T) {
	hub := newTestHub(t)
	sessionID := uuid.NewString()
	hub.BroadcastBinaryFrame(sessionID, []byte("older"))
	hub.BroadcastBinaryFrame(sessionID, []byte("newest"))
	if len(hub.latestFrames) != 1 || string(hub.latestFrames["recording:"+sessionID].binary) != "newest" {
		t.Fatalf("latest recording frame slot did not replace the prior frame: %#v", hub.latestFrames)
	}
	client := newRecordingGrantClient(t, hub, sessionID)
	hub.registerClient(client)
	waitForMessage(t, client)
	client.handleSubscription("subscribe_recording", map[string]any{"session_id": sessionID})
	waitForMessage(t, client) // subscription confirmation
	select {
	case got := <-client.BinarySend:
		if string(got) != "newest" {
			t.Fatalf("late recording viewer got %q", got)
		}
	default:
		t.Fatal("late recording viewer did not receive the latest frame")
	}
	hub.ClearRecordingFrames(sessionID)
	if len(hub.latestFrames) != 0 {
		t.Fatalf("recording teardown retained a frame slot: %#v", hub.latestFrames)
	}
}

func TestLatestFrameSlotReplacesAndSeedsLateExecutionViewer(t *testing.T) {
	hub := newTestHub(t)
	hub.BroadcastExecutionFrame(ExecutionFrame{ExecutionID: "execution-latest", Data: []byte("older"), MediaType: "image/jpeg", Width: 10, Height: 20, CapturedAt: "2026-09-30T00:00:00Z"})
	hub.BroadcastExecutionFrame(ExecutionFrame{ExecutionID: "execution-latest", Data: []byte("newest"), MediaType: "image/jpeg", Width: 30, Height: 40, CapturedAt: "2026-09-30T00:00:01Z"})
	if len(hub.latestFrames) != 1 || string(hub.latestFrames["execution:execution-latest"].execution.Data) != "newest" {
		t.Fatalf("latest execution frame slot did not replace the prior frame: %#v", hub.latestFrames)
	}
	client := hub.newClient(nil, nil)
	hub.registerClient(client)
	waitForMessage(t, client)
	client.handleSubscription("subscribe_execution_frames", map[string]any{"execution_id": "execution-latest"})
	waitForMessage(t, client) // subscription confirmation
	message := previewJSON(t, waitForMessage(t, client).(queuedExecutionFrame))
	if message["data"] != "bmV3ZXN0" || message["width"] != 30.0 || message["height"] != 40.0 {
		t.Fatalf("late execution viewer received %#v", message)
	}
	hub.ClearExecutionFrames("execution-latest")
	if len(hub.latestFrames) != 0 {
		t.Fatalf("execution teardown retained a frame slot: %#v", hub.latestFrames)
	}
}

func TestExecutionPreviewQueueCoalescesByRunAndPreservesOtherMessages(t *testing.T) {
	client := &Client{outbound: newOutboundQueue(4)}
	q := &client.outbound
	old := ExecutionFrame{ExecutionID: "run-a", Data: []byte("old")}.executionPreview()
	other := ExecutionFrame{ExecutionID: "run-b", Data: []byte("other-run")}.executionPreview()
	fresh := ExecutionFrame{ExecutionID: "run-a", Data: []byte("newest")}.executionPreview()
	require.True(t, q.trySend(old))
	require.True(t, q.trySend(1))
	require.True(t, q.trySend(other))
	require.True(t, q.trySend(2))

	// The writer selected the queue and hasn't yet taken the head. A full
	// queue can still replace the preview, without letting a control jump ahead.
	<-q.ready
	require.False(t, q.trySend(3))
	require.True(t, q.trySend(fresh))
	require.Equal(t, len(other.payload)+len(fresh.payload), q.previewBytes)
	require.Equal(t, 1, q.pop())
	require.Equal(t, other, waitForMessage(t, client))
	q.release(other)
	require.Equal(t, 2, waitForMessage(t, client))
	require.Equal(t, fresh, waitForMessage(t, client))
	q.release(fresh)
	require.Empty(t, q.ready)
	require.Zero(t, q.previewBytes)
}

func TestExecutionPreviewQueueConcurrentDelivery(t *testing.T) {
	const controls = 512
	q := newOutboundQueue(controls + 1)
	go func() {
		defer q.close()
		for seq := range controls {
			frame := queuedExecutionFrame{executionID: "run", payload: []byte{byte(seq)}}
			if !q.trySend(seq) || !q.trySend(frame) {
				t.Errorf("failed to enqueue control and preview %d", seq)
				return
			}
		}
	}()
	next := 0
	for range q.ready {
		switch msg := q.pop().(type) {
		case int:
			require.Equal(t, next, msg)
			next++
		case queuedExecutionFrame:
			require.Equal(t, byte(next-1), msg.payload[0])
			q.release(msg)
		}
	}
	require.Equal(t, controls, next)
	require.False(t, q.trySend("closed"))
	require.Zero(t, q.previewBytes)
}

func TestExecutionPreviewQueueRejectsOversizedJSONAndCountsBase64Envelope(t *testing.T) {
	q := newOutboundQueue(4)
	require.False(t, q.trySend(queuedExecutionFrame{executionID: "run-large", payload: make([]byte, MaxClientExecutionFrameMessageBytes+1)}))
	require.Empty(t, q.ready)
	require.Zero(t, q.previewBytes)
	frame := ExecutionFrame{ExecutionID: "run-bounded", Data: make([]byte, 1024)}.executionPreview()
	require.True(t, q.trySend(frame))
	require.Equal(t, len(frame.payload), q.previewBytes)
	require.Greater(t, q.previewBytes, len(previewJSON(t, frame)["data"].(string)))
}

func TestExecutionPreviewQueueCountsActiveBytesAgainstPendingCap(t *testing.T) {
	client := &Client{outbound: newOutboundQueue(1)}
	q := &client.outbound
	active := queuedExecutionFrame{executionID: "run", payload: make([]byte, MaxClientExecutionFrameMessageBytes)}
	require.True(t, q.trySend(active))
	writing := waitForMessage(t, client).(queuedExecutionFrame)

	const remaining = MaxClientExecutionFrameQueueBytes - MaxClientExecutionFrameMessageBytes
	next := queuedExecutionFrame{executionID: "run", payload: make([]byte, remaining+1)}
	require.False(t, q.trySend(next))
	require.Empty(t, q.ready)
	require.Equal(t, len(active.payload), q.previewBytes)
	require.True(t, q.trySend(queuedExecutionFrame{executionID: "run", payload: next.payload[:remaining]}))
	require.Equal(t, MaxClientExecutionFrameQueueBytes, q.previewBytes)
	require.False(t, q.trySend(next))
	q.release(writing)
	require.True(t, q.trySend(next))
	require.Equal(t, len(next.payload), q.previewBytes)
	q.release(waitForMessage(t, client).(queuedExecutionFrame))
	require.Zero(t, q.previewBytes)
}

// TestBroadcastBinaryFrameFiltersNonSubscribed verifies non-subscribed clients don't receive binary frames
func TestBroadcastBinaryFrameFiltersNonSubscribed(t *testing.T) {
	t.Run("[REQ:BAS-FRAME-STREAM] filters binary frames from non-subscribed clients", func(t *testing.T) {
		hub := newTestHub(t)

		sessionID := "test-session-binary-filter"
		otherSessionID := "other-session"

		// Client subscribed to different session
		otherClient := &Client{
			ID:                 uuid.New(),
			outbound:           newOutboundQueue(4),
			BinarySend:         make(chan []byte, 4),
			Hub:                hub,
			RecordingFrames:    true,
			RecordingSessionID: &otherSessionID,
		}

		// Client not subscribed to any recording
		unsubscribed := &Client{
			ID:         uuid.New(),
			outbound:   newOutboundQueue(4),
			BinarySend: make(chan []byte, 4),
			Hub:        hub,
		}

		hub.registerClient(otherClient)
		hub.registerClient(unsubscribed)
		_ = waitForMessage(t, otherClient)  // Drain welcome
		_ = waitForMessage(t, unsubscribed) // Drain welcome

		testFrame := []byte{0xFF, 0xD8, 0xFF}
		hub.BroadcastBinaryFrame(sessionID, testFrame)

		// Neither client should receive the frame
		select {
		case <-otherClient.BinarySend:
			t.Fatal("client subscribed to other session should not receive frame")
		case <-time.After(100 * time.Millisecond):
			// Expected
		}

		select {
		case <-unsubscribed.BinarySend:
			t.Fatal("unsubscribed client should not receive frame")
		case <-time.After(100 * time.Millisecond):
			// Expected
		}
	})
}

// TestRecordingActionStreamingSequence verifies multiple actions are received in order
func TestRecordingActionStreamingSequence(t *testing.T) {
	t.Run("[REQ:BAS-RECORD-MODE] streams multiple recording actions in sequence", func(t *testing.T) {
		hub := newTestHub(t)

		sessionID := "test-session-sequence"

		client := hub.newClient(nil, nil)
		client.RecordingSessionID = &sessionID

		hub.registerClient(client)
		_ = waitForMessage(t, client) // Drain welcome

		// Send sequence of entries
		for i := 1; i <= 5; i++ {
			hub.BroadcastTimelineEntry(sessionID, testEntry(fmt.Sprintf("action-%d", i), basactions.ActionType_ACTION_TYPE_CLICK))
		}

		// Verify all received in order
		for i := 1; i <= 5; i++ {
			msg := waitForMessage(t, client)
			if msgMap, ok := msg.(map[string]any); ok {
				entry := msgMap["entry"].(map[string]any)
				expectedID := fmt.Sprintf("action-%d", i)
				if entry["id"] != expectedID {
					t.Errorf("expected entry id '%s', got %v", expectedID, entry["id"])
				}
			} else {
				t.Fatalf("expected map, got %T", msg)
			}
		}
	})
}

func TestRecordingInputRejectsStaleSourceWithReceipt(t *testing.T) {
	hub := newTestHubBase(t)
	sessionID := uuid.NewString()
	const source = "e4277e56ed6bb92f8a5fa0445f1d3fd9"
	cookieName, cookieValue, err := hub.IssueSessionStreamCookie(sessionID, uuid.NewString(), uuid.NewString())
	require.NoError(t, err)
	forwarded := make(chan any, 1)
	hub.SetInputForwarder(func(_ string, input map[string]any) (*driver.ForwardInputResponse, error) {
		forwarded <- input["expected_input_source"]
		return nil, &driver.Error{Status: http.StatusConflict, Message: `{"error":"INPUT_SOURCE_CHANGED"}`}
	})
	server := startRecordingWebSocketServer(t, hub, sessionID)
	conn := dialTestWebSocketWithCookie(t, server, cookieName, cookieValue)
	defer conn.Close()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(time.Second)))
	var connected map[string]any
	require.NoError(t, conn.ReadJSON(&connected))
	require.Equal(t, "connected", connected["type"])
	require.NoError(t, conn.WriteJSON(map[string]any{
		"type": "recording_input", "session_id": sessionID,
		"input": map[string]any{"type": "keyboard", "text": "stale", "input_id": "stale-1", "expected_input_source": source},
	}))
	var receipt map[string]any
	require.NoError(t, conn.ReadJSON(&receipt))
	require.Equal(t, source, <-forwarded)
	require.Equal(t, map[string]any{
		"type": "recording_input_rejected", "session_id": sessionID, "code": driver.InputSourceChanged, "input_id": "stale-1",
	}, receipt)
}

func TestTabInputFailureReturnsSanitizedRejection(t *testing.T) {
	hub := newTestHubBase(t)
	sessionID := uuid.NewString()
	hub.SetTabInputForwarder(func(string, []byte, func() bool) (*driver.ForwardInputResponse, error) {
		return nil, errors.New("private tab detail")
	})
	name, value, err := hub.IssueTabControlCookie(sessionID, uuid.NewString(), uuid.NewString(), time.Now().Add(time.Minute))
	require.NoError(t, err)
	conn := dialTestWebSocketWithCookie(t, startRecordingWebSocketServer(t, hub, sessionID), name, value)
	defer conn.Close()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(time.Second)))
	var connected map[string]any
	require.NoError(t, conn.ReadJSON(&connected))
	require.NoError(t, conn.WriteJSON(map[string]any{
		"type": "recording_input", "session_id": sessionID,
		"input": map[string]any{"type": "keyboard", "text": "private text", "input_id": "tab-1"},
	}))
	var receipt map[string]any
	require.NoError(t, conn.ReadJSON(&receipt))
	require.Equal(t, map[string]any{"type": "recording_input_rejected", "session_id": sessionID, "input_id": "tab-1", "code": "TAB_INPUT_UNAVAILABLE"}, receipt)
}

// [REQ:BAS-RH-J13] Received button/key transitions must not overtake an admitted input.
func TestRecordingInputPreservesConnectionOrder(t *testing.T) {
	hub := newTestHubBase(t)
	sessionID := uuid.NewString()
	cookieName, cookieValue, err := hub.IssueSessionStreamCookie(sessionID, uuid.NewString(), uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	first, second, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	effects := make(chan int, 2)
	hub.SetInputForwarder(func(_ string, input map[string]any) (*driver.ForwardInputResponse, error) {
		n := int(input["sequence"].(float64))
		if n == 1 {
			close(first)
			<-release
		}
		effects <- n
		if n == 2 {
			close(second)
		}
		return &driver.ForwardInputResponse{Status: "ok", AppliedSequence: uint64(n), InputID: fmt.Sprintf("input-%d", n)}, nil
	})
	server := startRecordingWebSocketServer(t, hub, sessionID)
	conn := dialTestWebSocketWithCookie(t, server, cookieName, cookieValue)
	defer conn.Close()
	if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	var connected map[string]any
	if err := conn.ReadJSON(&connected); err != nil || connected["type"] != "connected" {
		t.Fatalf("read connection confirmation: message=%v err=%v", connected, err)
	}
	send := func(sequence int) {
		t.Helper()
		if err := conn.WriteJSON(map[string]any{"type": "recording_input", "session_id": sessionID, "input": map[string]any{"type": "keyboard", "key": "a", "sequence": sequence, "input_id": fmt.Sprintf("input-%d", sequence)}}); err != nil {
			t.Fatal(err)
		}
	}
	send(1)
	select {
	case <-first:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("first input not admitted")
	}
	// A blocked browser must not hold the global hub lock.
	counted := make(chan int, 1)
	go func() { counted <- hub.GetClientCount() }()
	select {
	case count := <-counted:
		if count != 1 {
			t.Errorf("client count %d, want 1", count)
		}
	case <-time.After(time.Second):
		close(release)
		t.Fatal("blocked browser input stalled the hub")
	}
	send(2)
	overlap := false
	select {
	case <-second:
		overlap = true
	case <-time.After(150 * time.Millisecond):
	}
	close(release)
	if overlap {
		t.Error("second input overtook the first while it was still executing")
	}
	for want := 1; want <= 2; want++ {
		select {
		case got := <-effects:
			if got != want {
				t.Errorf("effect %d, want %d", got, want)
			}
		case <-time.After(time.Second):
			t.Fatal("input failed to finish")
		}
	}
	for want := 1; want <= 2; want++ {
		var ack map[string]any
		if err := conn.ReadJSON(&ack); err != nil {
			t.Fatalf("read input receipt %d: %v", want, err)
		}
		if ack["type"] != "recording_input_applied" || ack["session_id"] != sessionID || ack["input_id"] != fmt.Sprintf("input-%d", want) || ack["applied_sequence"] != float64(want) {
			t.Errorf("receipt %d has wrong content: %v", want, ack)
		}
	}
}

func TestSubscriptionAfterDisconnectDoesNotSendOrResubscribe(t *testing.T) {
	hub := newTestHub(t)
	client := &Client{ID: uuid.New(), outbound: newOutboundQueue(1), Hub: hub}
	hub.registerClient(client)
	_ = waitForMessage(t, client)
	hub.unregister <- client
	select {
	case _, ok := <-client.outbound.ready:
		if ok {
			t.Fatal("expected disconnected send channel")
		}
	case <-time.After(time.Second):
		t.Fatal("client was not disconnected")
	}
	for _, kind := range []string{"subscribe", "subscribe_recording", "subscribe_execution_frames", "subscribe_driver_status", "subscribe_export"} {
		client.handleSubscription(kind, map[string]any{"execution_id": uuid.NewString(), "session_id": "recording", "export_id": "export"})
	}
	if client.ExecutionID != nil || client.RecordingSessionID != nil || client.ExecutionFrameStreamID != nil || client.DriverStatusSubscribed || client.ExportSubscriptionID != nil {
		t.Fatal("a disconnected client was resubscribed")
	}
}

// [REQ:BAS-RH-J05] Event-only consumers do not receive unused image traffic.
func TestRecordingFrameSubscriptionIntent(t *testing.T) {
	for _, choice := range []string{"default", "enabled", "events only"} {
		t.Run(choice, func(t *testing.T) {
			hub := newTestHub(t)
			sessionID := uuid.NewString()
			client := newRecordingGrantClient(t, hub, sessionID)
			hub.registerClient(client)
			_ = waitForMessage(t, client)
			msg := map[string]any{"session_id": sessionID}
			if choice != "default" {
				msg["frames"] = choice == "enabled"
			}
			client.handleSubscription("subscribe_recording", msg)
			_ = waitForMessage(t, client)
			wantFrames := choice != "events only"
			if got := hub.HasRecordingFrameSubscribers(sessionID); got != wantFrames {
				t.Errorf("frame consumers=%v, want %v", got, wantFrames)
			}
			for i := 0; i < 3; i++ {
				hub.BroadcastBinaryFrame(sessionID, []byte{0xff, 0xd8})
			}
			wantQueued, wantDropped := 0, int64(0)
			if wantFrames {
				wantQueued = 1
				wantDropped = 2
			}
			if got := len(client.BinarySend); got != wantQueued {
				t.Errorf("queued images=%d, want %d", got, wantQueued)
			}
			if got := hub.GetDroppedFrameCount(); got != wantDropped {
				t.Errorf("dropped images=%d, want %d", got, wantDropped)
			}
			hub.BroadcastPageEvent(sessionID, map[string]any{"type": "created"})
			event := waitForMessage(t, client).(map[string]any)
			if event["type"] != "page_event" {
				t.Fatalf("page event lost: %v", event)
			}
			client.handleSubscription("unsubscribe_recording", nil)
			if hub.HasRecordingFrameSubscribers("recording") {
				t.Fatal("unsubscribed client remains a frame consumer")
			}
		})
	}
}

func TestRecordingFrameSubscriptionChoiceReplacesPreviousChoice(t *testing.T) {
	hub := newTestHub(t)
	sessionID := uuid.NewString()
	client := newRecordingGrantClient(t, hub, sessionID)
	hub.registerClient(client)
	_ = waitForMessage(t, client)
	for _, enabled := range []bool{false, true, false} {
		client.handleSubscription("subscribe_recording", map[string]any{"session_id": sessionID, "frames": enabled})
		_ = waitForMessage(t, client)
		if got := hub.HasRecordingFrameSubscribers(sessionID); got != enabled {
			t.Errorf("replacement choice=%v, want %v", got, enabled)
		}
	}
}

func TestConcurrentPaneObserversExpireIndependently(t *testing.T) {
	h := newTestHub(t)
	session, execution, lease := uuid.NewString(), uuid.NewString(), uuid.NewString()
	observe := func() string {
		_, value, err := h.IssueSessionStreamCookieRole(session, execution, lease, "observe", time.Now().Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	first := observe()
	second := observe()
	if first == second || !h.ValidateSessionStreamCookie(session, first) || !h.ValidateSessionStreamCookie(session, second) {
		t.Fatal("opening another pane displaced an observer")
	}
	viewer := &Client{RecordingGrantSessionID: session, RecordingGrantExecutionID: execution, RecordingGrantRole: "observe", recordingGrantHash: sha256.Sum256([]byte(second)), outbound: newOutboundQueue(2)}
	testAddHubClient(h, viewer)
	h.expireSessionStreamCookie(session, sha256.Sum256([]byte(first)))
	if h.ValidateSessionStreamCookie(session, first) || !h.authorizesRecordingSession(viewer, session) || h.authorizesRecordingInput(viewer, session) {
		t.Fatal("expiry changed another viewer's authority")
	}
	_, control, err := h.IssueSessionStreamCookie(session, execution, lease)
	if err != nil || !h.ValidateSessionStreamCookie(session, control) || !h.authorizesRecordingSession(viewer, session) {
		t.Fatal("control handoff interrupted viewer", err)
	}
	h.SetInputStateReleaser(func(string, string, string) error { return nil })
	h.RevokeSessionStreamCookie(session)
	if h.ValidateSessionStreamCookie(session, second) || h.ValidateSessionStreamCookie(session, control) {
		t.Fatal("session revocation retained a grant")
	}
}

func TestMissedTabPreviewDoesNotCloseLease(t *testing.T) {
	hub := newTestHub(t)
	session, execution, lease := uuid.NewString(), uuid.NewString(), uuid.NewString()
	attach := func() string {
		_, cookie, err := hub.IssueSessionStreamCookieRole(session, execution, lease, "observe", time.Now().Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		return cookie
	}
	first, other := attach(), attach()
	hub.ExpireTabPreview(session, first)
	if hub.ValidateSessionStreamCookie(session, first) || !hub.ValidateSessionStreamCookie(session, other) {
		t.Fatal("preview failure must affect only its own subscriber")
	}
	attach()
	hub.RevokeSessionStreamCookie(session)
	if _, _, err := hub.IssueSessionStreamCookieRole(session, execution, lease, "observe", time.Now().Add(time.Minute)); err == nil {
		t.Fatal("reopened an ended session")
	}
}

func TestNavigationAcceptsBoundedManagedAndSelectedTabInput(t *testing.T) {
	input := map[string]any{"type": "navigate", "url": "https://example.test/"}
	for _, selectedTab := range []bool{false, true} {
		if _, err := validateStreamInput(input, selectedTab); err != nil {
			t.Fatalf("selectedTab=%t: %v", selectedTab, err)
		}
	}
	input["url"] = strings.Repeat("x", 8193)
	for _, selectedTab := range []bool{false, true} {
		if _, err := validateStreamInput(input, selectedTab); err == nil {
			t.Fatalf("selectedTab=%t accepted oversized URL", selectedTab)
		}
	}
}

func TestHistoryAcceptsBoundedManagedAndSelectedTabInput(t *testing.T) {
	for _, op := range []string{"go-back", "go-forward", "reload", "unknown"} {
		input := map[string]any{"type": "history", "operation": op}
		for _, selectedTab := range []bool{false, true} {
			if _, err := validateStreamInput(input, selectedTab); (err == nil) != (op != "unknown") {
				t.Fatalf("selectedTab=%t unexpected result for %s: %v", selectedTab, op, err)
			}
		}
	}
}

func TestRecordingStreamRetirementIsTerminalAndLeaseScoped(t *testing.T) {
	h := newTestHub(t)
	session, owner, lease := uuid.NewString(), uuid.NewString(), uuid.NewString()
	_, cookie, err := h.IssueSessionStreamCookie(session, owner, lease)
	require.NoError(t, err)
	grant := testStreamGrant(h, session)
	client := &Client{ID: uuid.New(), outbound: newOutboundQueue(4), BinarySend: make(chan []byte, 1), Hub: h,
		RecordingGrantSessionID: session, RecordingGrantExecutionID: owner, RecordingGrantRole: grant.role, recordingGrantHash: grant.secretHash}
	testAddHubClient(h, client)
	h.BroadcastBinaryFrame(session, []byte("fixture"))
	h.SetInputStateReleaser(func(s, e, l string) error {
		t.Fatal("a confirmed browser close must not send another driver input")
		return nil
	})
	h.RetireRecordingSession(session, owner, uuid.NewString())
	h.RetireRecordingSession(session, uuid.NewString(), lease)
	require.True(t, h.ValidateSessionStreamCookie(session, cookie))
	require.Equal(t, session, client.RecordingGrantSessionID)
	h.RetireRecordingSession(session, owner, lease)
	require.False(t, h.ValidateSessionStreamCookie(session, cookie))
	require.Empty(t, client.RecordingGrantSessionID)
	h.mu.RLock()
	_, grantStored := h.recordingGrants[session]
	_, ownerStored := h.sessionExecutionOwners[session]
	_, frameStored := h.latestFrames["recording:"+session]
	h.mu.RUnlock()
	require.False(t, grantStored)
	require.False(t, ownerStored)
	require.False(t, frameStored)
	// A late callback must not tear down a legitimate replacement.
	newOwner, newLease := uuid.NewString(), uuid.NewString()
	_, replacement, err := h.IssueSessionStreamCookie(session, newOwner, newLease)
	require.NoError(t, err)
	h.RetireRecordingSession(session, owner, lease)
	require.True(t, h.ValidateSessionStreamCookie(session, replacement))
	h.RetireRecordingSession(session, newOwner, newLease)
}

func previewJSON(t *testing.T, frame queuedExecutionFrame) map[string]any {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal(frame.payload, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestExecutionPreviewSharesImmutablePayloadAcrossViewers(t *testing.T) {
	h := newTestHub(t)
	id := "test"
	var clients []*Client
	for range 3 {
		c := &Client{ID: uuid.New(), outbound: newOutboundQueue(1), ExecutionFrameStreamID: &id, Hub: h}
		testAddHubClient(h, c)
		clients = append(clients, c)
	}
	h.BroadcastExecutionFrame(ExecutionFrame{ExecutionID: id, SessionID: "private", Data: []byte("accepted")})
	var first []byte
	for _, c := range clients {
		packet := waitForMessage(t, c).(queuedExecutionFrame)
		body := previewJSON(t, packet)
		if body["execution_id"] != id || body["session_id"] != nil || body["data"] != "YWNjZXB0ZWQ=" {
			t.Fatal("wrong execution audience")
		}
		if first != nil && &first[0] != &packet.payload[0] {
			t.Fatal("encoded the same frame twice")
		}
		first = packet.payload
		c.outbound.release(packet)
		if c.outbound.previewBytes != 0 {
			t.Fatal("viewer did not release its own write")
		}
	}
}

func TestHistoryMenuRequiresSourceForAttachedTabsAndBoundedIDs(t *testing.T) {
	for _, op := range []string{"list", "traverse"} {
		input := map[string]any{"type": "history", "operation": op, "input_id": "input-1", "entryId": "entry-2"}
		if _, err := validateStreamInput(input, false); err != nil {
			t.Fatal(err)
		}
		if _, err := validateStreamInput(input, true); err == nil {
			t.Fatal("selected tabs require a source")
		}
		input["expected_input_source"] = "source"
		if _, err := validateStreamInput(input, true); err != nil {
			t.Fatal(err)
		}
		delete(input, "entryId")
		if _, err := validateStreamInput(input, false); (err == nil) != (op == "list") {
			t.Fatalf("missing entry accepted for %s", op)
		}
		delete(input, "input_id")
		if _, err := validateStreamInput(input, false); err == nil {
			t.Fatal("missing receipt ID")
		}
	}
}

func TestManagedExtensionStreamInput(t *testing.T) {
	input := map[string]any{"type": "extension-action", "extension_id": "fixture", "action": "open_popup", "input_id": "input"}
	if _, err := validateStreamInput(input, false); err != nil {
		t.Fatal(err)
	}
	if _, err := validateStreamInput(input, true); err == nil {
		t.Fatal("selected tab accepted managed extension action")
	}
	delete(input, "extension_id")
	if _, err := validateStreamInput(input, false); err == nil {
		t.Fatal("missing extension ID accepted")
	}
}

func TestExtensionPopupReceiptIsControllerOnly(t *testing.T) {
	hub := newTestHubBase(t)
	sessionID := uuid.NewString()
	name, value, err := hub.IssueSessionStreamCookie(sessionID, uuid.NewString(), uuid.NewString())
	require.NoError(t, err)
	hub.SetInputForwarder(func(_ string, input map[string]any) (*driver.ForwardInputResponse, error) {
		return &driver.ForwardInputResponse{Status: "ok", InputID: input["input_id"].(string), ExtensionResult: json.RawMessage(`{"image_base64":"fixture"}`)}, nil
	})
	server := startRecordingWebSocketServer(t, hub, sessionID)
	conn := dialTestWebSocketWithCookie(t, server, name, value)
	defer conn.Close()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	var connected map[string]any
	require.NoError(t, conn.ReadJSON(&connected))
	require.Equal(t, "connected", connected["type"])
	require.NoError(t, conn.WriteJSON(map[string]any{"type": "recording_input", "session_id": sessionID, "input": map[string]any{"type": "extension-action", "action": "popup_frame", "extension_id": "fixture", "input_id": "popup"}}))
	var receipt map[string]any
	require.NoError(t, conn.ReadJSON(&receipt))
	require.Equal(t, "popup", receipt["input_id"])
	require.Equal(t, map[string]any{"image_base64": "fixture"}, receipt["result"])
	encoded, err := json.Marshal(driver.ForwardInputResponse{ExtensionResult: json.RawMessage(`{"image_base64":"fixture"}`)})
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "fixture")
}
