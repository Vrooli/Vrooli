// Package websocket provides WebSocket hub for real-time communication.
//
// DOC: docs/architecture/recording.md#manual-recording-websocket-flow
package websocket

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/sirupsen/logrus"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/sidecar/health"
	"google.golang.org/protobuf/encoding/protojson"
)

// MaxClientBinaryQueueBytes bounds binary frame data queued and being written
// for one viewer. It matches one maximum recording-frame packet from the driver.
const MaxClientBinaryQueueBytes = 12*1024*1024 + 4*1024

// MaxClientBinaryPendingFrames bounds each slow viewer to the in-flight write
// plus one replaceable newest frame. Live preview has no value in replaying a
// stale frame queue after the browser has moved to a later page state.
const MaxClientBinaryPendingFrames = 1

// MaxClientExecutionFrameMessageBytes bounds one execution preview after its
// base64 and JSON envelope are included. The aggregate cap covers both a
// pending frame and the frame currently being written.
const MaxClientExecutionFrameMessageBytes = 17 * 1024 * 1024
const MaxClientExecutionFrameQueueBytes = 20 * 1024 * 1024

// MaxPendingBroadcastEvents absorbs a short event burst without making the
// event producer wait for Hub.Run on every publication. The queue is bounded;
// publishers still apply backpressure when the consumer falls behind.
const MaxPendingBroadcastEvents = 64

// MaxStreamTextInputBytes bounds operator text submitted through a role-bound
// browser control stream. The value is measured in UTF-8 bytes.
const MaxStreamTextInputBytes = 4096

// Client represents a WebSocket client. Hub.mu protects its subscription fields
// and Send-channel lifetime after registration.
type Client struct {
	ID                        uuid.UUID
	Conn                      *websocket.Conn
	Send                      chan any
	BinarySend                chan []byte // For binary frame data (recording frames)
	Hub                       *Hub
	ExecutionID               *uuid.UUID // Optional: client can subscribe to specific execution timeline events
	RecordingSessionID        *string    // Optional: client can subscribe to recording session updates
	RecordingFrames           bool       // Whether this recording subscription consumes binary frames
	ExecutionFrameStreamID    *string    // Optional: client can subscribe to execution frame streaming
	DriverStatusSubscribed    bool       // Optional: client can subscribe to driver status updates
	ExportSubscriptionID      *string    // Optional: client can subscribe to export progress updates (export ID or execution ID)
	RecordingGrantSessionID   string
	RecordingGrantExecutionID string
	RecordingGrantRole        string
	recordingGrantHash        [sha256.Size]byte
	agentTurn                 uint64 // Fences pending activity across a human takeover of this subscription.
	revokedSession            atomic.Pointer[string]
	binaryQueueMu             sync.Mutex
	binaryQueuedBytes         int
	sendQueueMu               sync.Mutex
	sendClosed                bool
	executionFrameQueueMu     sync.Mutex
	executionFrameQueueBytes  int
}

// queuedExecutionFrame carries queue accounting metadata that is not part of
// the wire representation. Its JSON remains the existing execution_frame map.
type queuedExecutionFrame struct {
	executionID string
	message     map[string]any
	bytes       int
}

func (f queuedExecutionFrame) MarshalJSON() ([]byte, error) { return json.Marshal(f.message) }

func (c *Client) trySendMessage(message any) bool {
	c.sendQueueMu.Lock()
	defer c.sendQueueMu.Unlock()
	if c.sendClosed {
		return false
	}
	select {
	case c.Send <- message:
		return true
	default:
		return false
	}
}

func (c *Client) closeSendQueue() {
	c.sendQueueMu.Lock()
	defer c.sendQueueMu.Unlock()
	if c.sendClosed {
		return
	}
	c.sendClosed = true
	close(c.Send)
}

func (c *Client) enqueueExecutionFrame(executionID string, message map[string]any) bool {
	encoded, err := json.Marshal(message)
	if err != nil || len(encoded) == 0 || len(encoded) > MaxClientExecutionFrameMessageBytes {
		return false
	}
	queued := queuedExecutionFrame{executionID: executionID, message: message, bytes: len(encoded)}
	c.sendQueueMu.Lock()
	defer c.sendQueueMu.Unlock()
	if c.sendClosed {
		return false
	}
	c.executionFrameQueueMu.Lock()
	defer c.executionFrameQueueMu.Unlock()

	// Retain every control/status/text message in order. Only stale preview
	// frames for this execution are coalesced; another run keeps its frame.
	retained := make([]any, 0, len(c.Send))
	removedBytes := 0
	for {
		select {
		case item, ok := <-c.Send:
			if !ok {
				return false
			}
			if stale, ok := item.(queuedExecutionFrame); ok && stale.executionID == executionID {
				removedBytes += stale.bytes
				continue
			}
			retained = append(retained, item)
		default:
			goto drained
		}
	}

drained:
	if c.executionFrameQueueBytes < removedBytes {
		c.executionFrameQueueBytes = 0
	} else {
		c.executionFrameQueueBytes -= removedBytes
	}
	if len(encoded) > MaxClientExecutionFrameQueueBytes-c.executionFrameQueueBytes {
		for _, item := range retained {
			c.Send <- item
		}
		return false
	}
	for _, item := range retained {
		c.Send <- item
	}
	select {
	case c.Send <- queued:
		c.executionFrameQueueBytes += queued.bytes
		return true
	default:
		return false
	}
}

func (c *Client) releaseExecutionFrame(frame queuedExecutionFrame) {
	c.executionFrameQueueMu.Lock()
	defer c.executionFrameQueueMu.Unlock()
	if frame.bytes > c.executionFrameQueueBytes {
		c.executionFrameQueueBytes = 0
		return
	}
	c.executionFrameQueueBytes -= frame.bytes
}

func (c *Client) enqueueBinaryFrame(data []byte) (bool, int) {
	if len(data) == 0 || len(data) > MaxClientBinaryQueueBytes {
		return false, 0
	}
	c.binaryQueueMu.Lock()
	defer c.binaryQueueMu.Unlock()

	// Remove every not-yet-written frame before adding the new one. A blocked
	// socket may finish its current write, but the pending slot always advances
	// to the freshest frame instead of replaying a stale FIFO after it.
	replaced := 0
	for {
		select {
		case stale, ok := <-c.BinarySend:
			if !ok {
				return false, replaced
			}
			if len(stale) > c.binaryQueuedBytes {
				c.binaryQueuedBytes = 0
			} else {
				c.binaryQueuedBytes -= len(stale)
			}
			replaced++
		default:
			goto pendingQueueDrained
		}
	}

pendingQueueDrained:
	if c.binaryQueuedBytes+len(data) > MaxClientBinaryQueueBytes {
		return false, replaced
	}
	select {
	case c.BinarySend <- data:
		c.binaryQueuedBytes += len(data)
		return true, replaced
	default:
		return false, replaced
	}
}

func (c *Client) releaseBinaryFrame(data []byte) {
	c.binaryQueueMu.Lock()
	defer c.binaryQueueMu.Unlock()
	if len(data) > c.binaryQueuedBytes {
		c.Hub.log.WithField("client_id", c.ID).Error("Binary frame queue byte accounting underflow")
		c.binaryQueuedBytes = 0
		return
	}
	c.binaryQueuedBytes -= len(data)
}

func (c *Client) queuedBinaryFrameBytes() int {
	c.binaryQueueMu.Lock()
	defer c.binaryQueueMu.Unlock()
	return c.binaryQueuedBytes
}

// ExportProgress represents progress updates during export rendering.
// Sent to clients subscribed to export progress via WebSocket.
type ExportProgress struct {
	ExportID        string  `json:"export_id"`
	ExecutionID     string  `json:"execution_id"`
	Stage           string  `json:"stage"`            // preparing, capturing, encoding, finalizing, completed, failed
	ProgressPercent float64 `json:"progress_percent"` // 0-100
	Status          string  `json:"status"`           // processing, completed, failed
	StorageURL      string  `json:"storage_url,omitempty"`
	FileSizeBytes   int64   `json:"file_size_bytes,omitempty"`
	Error           string  `json:"error,omitempty"`
}

// InputForwarder is a function that forwards input events to the playwright-driver.
// This allows the hub to forward WebSocket input messages without importing handlers.
type InputForwarder func(sessionID string, input map[string]any) (*driver.ForwardInputResponse, error)
type InputStateReleaser func(sessionID, executionID, leaseID string) error

// Hub maintains the set of active clients and broadcasts messages to them
type Hub struct {
	clients            map[*Client]bool
	broadcast          chan any
	unregister         chan *Client
	log                *logrus.Logger
	mu                 sync.RWMutex
	streamGrantMu      sync.Mutex
	tabInputForwarder  func(string, []byte, func() bool) (*driver.ForwardInputResponse, error)
	inputForwarder     InputForwarder // Optional: forwards input events to playwright-driver
	inputStateReleaser InputStateReleaser
	latestFrames       map[string]latestLiveFrame
	recordingGrants    map[string]streamGrants
	// sessionExecutionOwners outlives the short stream cookie so generic hub
	// subscriptions cannot regain access while a browser session remains live.
	sessionExecutionOwners map[string]sessionExecutionOwner // session ID -> exact run/session lifecycle

	// Driver status broadcasting
	currentDriverStatus *health.DriverHealth // Cached for immediate send on subscribe
	driverStatusMu      sync.RWMutex

	// Frame drop monitoring
	droppedFrameCount   int64     // Total dropped frames since startup
	lastDropLogTime     time.Time // Last time we logged about dropped frames
	droppedFrameCountMu sync.Mutex
}

type streamGrants map[[sha256.Size]byte]recordingStreamGrant

type recordingStreamGrant struct {
	executionID string
	leaseID     string
	role        string
	expiresAt   time.Time
	secretHash  [sha256.Size]byte
	revoking    bool
	selectedTab bool
}

type sessionExecutionOwner struct {
	leaseID           string
	executionID       string
	sessionClosed     bool
	executionFinished bool
}

type executionBroadcastClosed struct{ executionID string }

// latestLiveFrame is a single replacement slot for one active stream. It is
// retained only to seed late subscribers and never forms a frame history.
type latestLiveFrame struct {
	binary    []byte
	execution *ExecutionFrame
}

// NewHub creates a new WebSocket hub
func NewHub(log *logrus.Logger) *Hub {
	return &Hub{
		clients:                make(map[*Client]bool),
		latestFrames:           make(map[string]latestLiveFrame),
		recordingGrants:        make(map[string]streamGrants),
		sessionExecutionOwners: make(map[string]sessionExecutionOwner),
		broadcast:              make(chan any, MaxPendingBroadcastEvents),
		unregister:             make(chan *Client),
		log:                    log,
	}
}

// SessionStreamCookieName scopes the browser-held credential to one route.
// Session IDs are generated UUIDs and are safe cookie-name suffixes.
func SessionStreamCookieName(sessionID string) string { return "bas_ws_" + sessionID }

// SessionStreamCookiePath limits delivery of a recording credential to its
// exact WebSocket route; it is never sent to the generic hub or frame ingress.
func SessionStreamCookiePath(sessionID string) string { return "/ws/sessions/" + sessionID }

// IssueSessionStreamCookie binds read and control authority to the exact
// broker execution lease. The raw secret is returned once for Set-Cookie;
// only its digest is retained by the hub.
func (h *Hub) IssueSessionStreamCookie(sessionID, executionID, leaseID string) (string, string, error) {
	return h.IssueSessionStreamCookieRole(sessionID, executionID, leaseID, "control", time.Now().Add(5*time.Minute))
}

// IssueSessionStreamCookieRole binds a short-lived view or control receipt to
// one immutable broker lease. View clients cannot forward input frames.
func (h *Hub) IssueSessionStreamCookieRole(sessionID, executionID, leaseID, role string, expiresAt time.Time) (string, string, error) {
	return h.issueStreamCookie(sessionID, executionID, leaseID, role, expiresAt, false)
}

func (h *Hub) SetTabInputForwarder(f func(string, []byte, func() bool) (*driver.ForwardInputResponse, error)) {
	h.tabInputForwarder = f
}

// Selected tabs accept only atomic actions. They never hold driver input state.
func (h *Hub) IssueTabControlCookie(sessionID, executionID, leaseID string, expiresAt time.Time) (string, string, error) {
	if h.tabInputForwarder == nil {
		return "", "", ErrSessionStreamGrantUnavailable
	}
	return h.issueStreamCookie(sessionID, executionID, leaseID, "control", expiresAt, true)
}

func (h *Hub) issueStreamCookie(sessionID, executionID, leaseID, role string, expiresAt time.Time, selectedTab bool) (string, string, error) {
	if _, err := uuid.Parse(sessionID); err != nil || executionID == "" || leaseID == "" {
		return "", "", ErrSessionStreamGrantUnavailable
	}
	if role != "observe" && role != "control" || !expiresAt.After(time.Now()) || expiresAt.After(time.Now().Add(5*time.Minute)) {
		return "", "", ErrSessionStreamGrantUnavailable
	}
	h.streamGrantMu.Lock()
	defer h.streamGrantMu.Unlock()
	h.mu.RLock()
	boundExecution, alreadyBound := h.sessionExecutionOwners[sessionID]
	h.mu.RUnlock()
	if alreadyBound && (boundExecution.executionID != executionID || boundExecution.sessionClosed || boundExecution.executionFinished) {
		return "", "", ErrSessionStreamGrantUnavailable
	}
	if err := h.revokeStreamGrants(sessionID, func(g recordingStreamGrant) bool { return g.role == "control" || g.leaseID != leaseID }); err != nil {
		return "", "", fmt.Errorf("release old session input before stream receipt rotation: %w", err)
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", "", fmt.Errorf("create session stream grant: %w", err)
	}
	value := base64.RawURLEncoding.EncodeToString(secret)
	grant := recordingStreamGrant{selectedTab: selectedTab, executionID: executionID, leaseID: leaseID, role: role, expiresAt: expiresAt, secretHash: sha256.Sum256([]byte(value))}
	h.mu.Lock()
	if owner := h.sessionExecutionOwners[sessionID]; owner.executionFinished || owner.sessionClosed {
		h.mu.Unlock()
		return "", "", ErrSessionStreamGrantUnavailable
	}
	if h.recordingGrants[sessionID] == nil {
		h.recordingGrants[sessionID] = make(streamGrants)
	}
	h.recordingGrants[sessionID][grant.secretHash] = grant
	if role == "control" {
		h.clearAgentActivityLocked(sessionID)
	}
	h.sessionExecutionOwners[sessionID] = sessionExecutionOwner{executionID: executionID, leaseID: leaseID}
	// Generic clients may have selected this execution before the browser
	// session was created. Drop those selectors as soon as the live owner is
	// established; the exact path-scoped cookie remains the allowed stream.
	for client := range h.clients {
		if h.authorizesExecutionStreamLocked(client, executionID) {
			continue
		}
		if client.ExecutionID != nil && client.ExecutionID.String() == executionID {
			client.ExecutionID = nil
		}
		if client.ExecutionFrameStreamID != nil && *client.ExecutionFrameStreamID == executionID {
			client.ExecutionFrameStreamID = nil
		}
		if client.ExportSubscriptionID != nil && *client.ExportSubscriptionID == executionID {
			client.ExportSubscriptionID = nil
		}
	}
	h.mu.Unlock()
	const releaseLead = 250 * time.Millisecond
	revokeAfter := time.Until(expiresAt) - releaseLead
	if revokeAfter < 0 {
		revokeAfter = 0
	}
	time.AfterFunc(revokeAfter, func() { h.expireSessionStreamCookie(sessionID, grant.secretHash) })
	return SessionStreamCookieName(sessionID), value, nil
}

// RetireRecordingSession is the broker's confirmed-close callback for a
// standalone recording. Its execution ID was generated for the stream and
// has no workflow completion event. A closed browser has no remaining input
// to release. A live handoff or expiry still requires a checked release.
func (h *Hub) RetireRecordingSession(sessionID, executionID, leaseID string) {
	if h == nil || sessionID == "" || executionID == "" || leaseID == "" {
		return
	}
	h.streamGrantMu.Lock()
	defer h.streamGrantMu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	if owner, ok := h.sessionExecutionOwners[sessionID]; ok && (owner.executionID != executionID || owner.leaseID != leaseID) {
		return
	}
	h.disconnectStreamClientsLocked(sessionID, h.recordingGrants[sessionID])
	delete(h.recordingGrants, sessionID)
	delete(h.sessionExecutionOwners, sessionID)
	delete(h.latestFrames, "recording:"+sessionID)
}

// RevokeSessionStreamCookie invalidates reconnects and clears every active
// subscription/input channel bound to the session.
func (h *Hub) RevokeSessionStreamCookie(sessionID string) {
	if err := h.RevokeSessionStreamCookieChecked(sessionID); err != nil {
		h.log.WithError(err).WithField("session_id", sessionID).Error("Could not release held browser input during stream revoke")
	}
}

// RevokeSessionStreamCookieChecked releases held input before invalidating the
// prior control receipt. A failed release prevents receipt rotation.
func (h *Hub) RevokeSessionStreamCookieChecked(sessionID string) error {
	h.streamGrantMu.Lock()
	defer h.streamGrantMu.Unlock()
	if err := h.revokeStreamGrants(sessionID, nil); err != nil {
		return err
	}
	h.mu.Lock()
	if owner, ok := h.sessionExecutionOwners[sessionID]; ok {
		owner.sessionClosed = true
		if owner.executionFinished {
			delete(h.sessionExecutionOwners, sessionID)
		} else {
			h.sessionExecutionOwners[sessionID] = owner
		}
	}
	h.mu.Unlock()
	return nil
}

func (h *Hub) expireSessionStreamCookie(sessionID string, expectedHash [sha256.Size]byte) {
	h.streamGrantMu.Lock()
	defer h.streamGrantMu.Unlock()
	if err := h.revokeStreamGrants(sessionID, func(g recordingStreamGrant) bool { return g.secretHash == expectedHash }); err != nil {
		h.log.WithError(err).WithField("session_id", sessionID).Error("Could not release held browser input during stream grant expiry")
	}
}

// Called under streamGrantMu. Observers on the same lease expire independently.
// A handoff still fences the sole controller before releasing held input.
func (h *Hub) revokeStreamGrants(sessionID string, matches func(recordingStreamGrant) bool) error {
	h.mu.Lock()
	grants := h.recordingGrants[sessionID]
	var controller recordingStreamGrant
	selected := make(streamGrants)
	for hash, g := range grants {
		if matches != nil && !matches(g) {
			continue
		}
		g.revoking = true
		grants[hash] = g
		selected[hash] = g
		if g.role == "control" {
			controller = g
		}
	}
	releaser := h.inputStateReleaser
	h.mu.Unlock()
	if len(selected) == 0 {
		return nil
	}
	var releaseErr error
	if controller.role == "control" && !controller.selectedTab {
		if releaser == nil {
			releaseErr = fmt.Errorf("control stream input owner is unavailable")
		} else {
			releaseErr = releaser(sessionID, controller.executionID, controller.leaseID)
		}
	}
	h.mu.Lock()
	for hash, g := range selected {
		// Keep a failed control release fenced for retry.
		if g.role != "control" || releaseErr == nil {
			delete(grants, hash)
		}
	}
	if len(grants) == 0 {
		delete(h.recordingGrants, sessionID)
	}
	h.disconnectStreamClientsLocked(sessionID, selected)
	h.mu.Unlock()
	return releaseErr
}

func (h *Hub) disconnectStreamClientsLocked(sessionID string, selected streamGrants) {
	for client := range h.clients {
		if client.RecordingGrantSessionID != sessionID {
			continue
		}
		if _, ok := selected[client.recordingGrantHash]; !ok {
			continue
		}
		client.RecordingSessionID = nil
		client.RecordingFrames = false
		client.ExecutionFrameStreamID = nil
		client.ExecutionID = nil
		client.ExportSubscriptionID = nil
		client.RecordingGrantSessionID = ""
		client.RecordingGrantExecutionID = ""
		client.RecordingGrantRole = ""
		client.recordingGrantHash = [sha256.Size]byte{}
		client.revokeRecording(sessionID)
	}
}

// Revoke before notifying. The writer owns the final frame and drops pending
// pixels. Bound the close even if the peer has stopped reading.
func (c *Client) revokeRecording(sessionID string) {
	if !c.revokedSession.CompareAndSwap(nil, &sessionID) {
		return
	}
	c.trySendMessage(revocationNotice(sessionID))
	if c.Conn != nil {
		time.AfterFunc(500*time.Millisecond, func() { _ = c.Conn.Close() })
	}
}

func revocationNotice(sessionID string) map[string]any {
	return map[string]any{"type": "session_access_revoked", "session_id": sessionID}
}

func (c *Client) finishRevocation() bool {
	id := c.revokedSession.Load()
	if id == nil {
		return false
	}
	deadline := time.Now().Add(300 * time.Millisecond)
	_ = c.Conn.SetWriteDeadline(deadline)
	_ = c.Conn.WriteJSON(revocationNotice(*id))
	_ = c.Conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), deadline)
	return true
}

// ServeRecordingWS admits one browser connection only when its path-scoped
// cookie matches the current session grant, then pins its session and
// execution identity for all subscriptions and input.
func (h *Hub) ServeRecordingWS(conn *websocket.Conn, sessionID, cookieValue string) bool {
	if !h.ValidateSessionStreamCookie(sessionID, cookieValue) {
		return false
	}
	hash := sha256.Sum256([]byte(cookieValue))
	h.mu.RLock()
	grant, ok := h.recordingGrants[sessionID][hash]
	valid := ok && subtle.ConstantTimeCompare(hash[:], grant.secretHash[:]) == 1
	h.mu.RUnlock()
	if !valid {
		return false
	}
	if _, err := uuid.Parse(grant.executionID); err != nil {
		return false
	}
	client := h.newClient(conn, nil)
	client.RecordingGrantSessionID = sessionID
	client.RecordingGrantExecutionID = grant.executionID
	client.RecordingGrantRole = grant.role
	client.recordingGrantHash = hash
	// Keep the execution id server-side. The path-scoped grant is already
	// bound to it, so the browser receives only session_frame events.
	executionStreamID := grant.executionID
	client.ExecutionFrameStreamID = &executionStreamID
	return h.startClient(client)
}

func (h *Hub) ValidateSessionStreamCookie(sessionID, cookieValue string) bool {
	if sessionID == "" || cookieValue == "" {
		return false
	}
	hash := sha256.Sum256([]byte(cookieValue))
	h.mu.RLock()
	grant, ok := h.recordingGrants[sessionID][hash]
	h.mu.RUnlock()
	return ok && !grant.revoking && grant.expiresAt.After(time.Now()) && subtle.ConstantTimeCompare(hash[:], grant.secretHash[:]) == 1
}

func (h *Hub) authorizesRecordingSession(client *Client, sessionID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.authorizesRecordingSessionLocked(client, sessionID)
}

func (h *Hub) authorizesRecordingSessionLocked(client *Client, sessionID string) bool {
	if client == nil || client.RecordingGrantSessionID == "" || client.RecordingGrantSessionID != sessionID {
		return false
	}
	grant, ok := h.recordingGrants[sessionID][client.recordingGrantHash]
	return ok && !grant.revoking && grant.expiresAt.After(time.Now()) && grant.executionID == client.RecordingGrantExecutionID && grant.role == client.RecordingGrantRole &&
		subtle.ConstantTimeCompare(client.recordingGrantHash[:], grant.secretHash[:]) == 1
}

func (h *Hub) authorizesRecordingInput(client *Client, sessionID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return client != nil && client.RecordingGrantRole == "control" && h.authorizesRecordingSessionLocked(client, sessionID)
}

func (h *Hub) executionBelongsToRecordingLocked(executionID string) bool {
	for _, owner := range h.sessionExecutionOwners {
		if owner.executionID == executionID {
			return true
		}
	}
	return false
}

// authorizesExecutionStreamLocked preserves the exact BAS session/run owner
// check for timeline, frame, and export messages. Generic clients can receive
// unscoped workflow data only when no live browser session owns the execution.
func (h *Hub) authorizesExecutionStreamLocked(client *Client, executionID string) bool {
	protected := false
	for sessionID, owner := range h.sessionExecutionOwners {
		if owner.executionID != executionID {
			continue
		}
		protected = true
		if client != nil && client.RecordingGrantSessionID == sessionID && client.RecordingGrantExecutionID == executionID && h.authorizesRecordingSessionLocked(client, sessionID) {
			return true
		}
	}
	return !protected
}

func (h *Hub) liveSessionOwnsExecutionLocked(sessionID, executionID string) bool {
	owner, ok := h.sessionExecutionOwners[sessionID]
	return ok && !owner.sessionClosed && owner.executionID == executionID
}

// SetInputForwarder sets the function used to forward input events to the playwright-driver.
// This should be called during server initialization.
func (h *Hub) SetInputForwarder(forwarder InputForwarder) {
	h.inputForwarder = forwarder
}

func (h *Hub) SetInputStateReleaser(releaser InputStateReleaser) {
	h.mu.Lock()
	h.inputStateReleaser = releaser
	h.mu.Unlock()
}

// recordDroppedFrame increments the dropped frame counter and logs periodically.
// This helps diagnose performance issues without flooding the logs.
func (h *Hub) recordDroppedFrame(sessionID string, clientID uuid.UUID, reason string) {
	h.droppedFrameCountMu.Lock()
	defer h.droppedFrameCountMu.Unlock()

	h.droppedFrameCount++

	// Log at most once per second to avoid log spam
	now := time.Now()
	if now.Sub(h.lastDropLogTime) >= time.Second {
		h.log.WithFields(logrus.Fields{
			"session_id":    sessionID,
			"client_id":     clientID,
			"total_dropped": h.droppedFrameCount,
			"reason":        reason,
		}).Warn("Frame dropped: client buffer full")
		h.lastDropLogTime = now
	}
}

// GetDroppedFrameCount returns the total number of dropped frames since startup.
func (h *Hub) GetDroppedFrameCount() int64 {
	h.droppedFrameCountMu.Lock()
	defer h.droppedFrameCountMu.Unlock()
	return h.droppedFrameCount
}

// Publish the client before starting its reader. A channel handoff to Run
// only confirms receipt, so an immediate subscription could otherwise
// race insertion and look like a message from a disconnected client.
func (h *Hub) registerClient(client *Client) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if id := client.RecordingGrantSessionID; id != "" && !h.authorizesRecordingSessionLocked(client, id) {
		client.revokeRecording(id)
		return false
	}
	if !client.trySendMessage(map[string]any{
		"type":      "connected",
		"message":   "Connected to Device Control",
		"timestamp": getCurrentTimestamp(),
	}) {
		client.closeSendQueue()
		return false
	}
	// Seed the viewer under the same lock as live fanout. A newer frame
	// must never be replaced by an older snapshot read during startup.
	if id := client.RecordingGrantSessionID; id != "" && client.ExecutionFrameStreamID != nil {
		executionID := client.RecordingGrantExecutionID
		latest := h.latestFrames["execution:"+executionID]
		if latest.execution != nil && latest.execution.SessionID == id {
			client.enqueueExecutionFrame(executionID, sessionFrameMessage(id, latest.execution))
		}
	}
	h.clients[client] = true
	h.log.WithField("client_id", client.ID).Info("Client connected to WebSocket hub")
	return true
}

// A rejected client can still have a final revocation notice queued.
func (h *Hub) startClient(client *Client) bool {
	if !h.registerClient(client) {
		client.finishRevocation()
		return false
	}
	go client.writePump()
	go client.readPump()
	return true
}

// Run starts the hub's main loop
func (h *Hub) Run() {
	for {
		select {
		case client := <-h.unregister:
			h.mu.Lock()
			if _, ok := h.clients[client]; ok {
				delete(h.clients, client)
				client.closeSendQueue()
				h.log.WithField("client_id", client.ID).Info("Client disconnected from WebSocket hub")
			}
			h.mu.Unlock()

		case update := <-h.broadcast:
			if closed, ok := update.(executionBroadcastClosed); ok {
				var sessionIDs []string
				h.mu.Lock()
				for sessionID, owner := range h.sessionExecutionOwners {
					if owner.executionID != closed.executionID {
						continue
					}
					owner.executionFinished = true
					h.sessionExecutionOwners[sessionID] = owner
					for hash, grant := range h.recordingGrants[sessionID] {
						// Fence frame delivery and input admission atomically with the
						// terminal owner state, before potentially slow input release.
						grant.revoking = true
						h.recordingGrants[sessionID][hash] = grant
					}
					sessionIDs = append(sessionIDs, sessionID)
				}
				h.mu.Unlock()
				// A finished run cannot continue supplying a browser stream. Revoke
				// each short-lived receipt through the normal path so control input
				// is released before the grant is discarded. Marking the execution
				// finished above also prevents receipt rotation while release runs.
				for _, sessionID := range sessionIDs {
					if err := h.RevokeSessionStreamCookieChecked(sessionID); err != nil {
						h.log.WithError(err).WithFields(logrus.Fields{"session_id": sessionID, "execution_id": closed.executionID}).Error("Could not release held browser input after execution finished")
					}
				}
				continue
			}
			h.mu.Lock()
			execID := extractExecutionID(update)
			for client := range h.clients {
				if client.RecordingGrantSessionID != "" && (execID == nil || execID.String() != client.RecordingGrantExecutionID) {
					continue
				}
				if execID != nil && !h.authorizesExecutionStreamLocked(client, execID.String()) {
					continue
				}
				// If client is subscribed to a specific execution, filter updates
				if client.ExecutionID != nil && execID != nil && *client.ExecutionID != *execID {
					continue
				}

				if !client.trySendMessage(update) {
					delete(h.clients, client)
					client.closeSendQueue()
				}
			}
			h.mu.Unlock()
		}
	}
}

// BroadcastUpdate sends an update to all connected clients
// BroadcastEnvelope pushes an automation event envelope directly to clients.
func (h *Hub) BroadcastEnvelope(event any) {
	h.broadcast <- event
	if envelope, ok := event.(contracts.EventEnvelope); ok {
		switch envelope.Kind {
		case contracts.EventKindExecutionCompleted, contracts.EventKindExecutionFailed, contracts.EventKindExecutionCancelled:
			h.ClearExecutionFrames(envelope.ExecutionID.String())
		}
	}
}

// BroadcastResult contains metrics from a broadcast operation.
// Used for observability to track whether broadcasts succeed and reach subscribers.
//
// DOC: docs/architecture/recording.md#broadcastresult-metrics
type BroadcastResult struct {
	// SubscriberCount is the number of clients subscribed to this session.
	SubscriberCount int
	// SentCount is the number of clients that successfully received the message.
	SentCount int
	// DroppedCount is the number of clients whose buffers were full (message dropped).
	DroppedCount int
}

// BroadcastTimelineEntry streams the canonical TimelineEntry protobuf value in
// the TimelineStreamMessage JSON representation. This is intentionally
// separate from the retired recording_action envelope so callers cannot
// accidentally flatten typed actions into a legacy payload.
func (h *Hub) BroadcastTimelineEntry(sessionID string, entry *bastimeline.TimelineEntry) BroadcastResult {
	result := BroadcastResult{}
	if entry == nil {
		h.log.WithField("session_id", sessionID).Warn("BroadcastTimelineEntry: nil entry")
		return result
	}
	encoded, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(entry)
	if err != nil {
		h.log.WithError(err).WithField("session_id", sessionID).Warn("BroadcastTimelineEntry: marshal entry")
		return result
	}
	var payload map[string]any
	if err := json.Unmarshal(encoded, &payload); err != nil {
		h.log.WithError(err).WithField("session_id", sessionID).Warn("BroadcastTimelineEntry: decode entry")
		return result
	}
	message := map[string]any{
		"type":       "TIMELINE_MESSAGE_TYPE_ENTRY",
		"session_id": sessionID,
		"entry":      payload,
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for client := range h.clients {
		if client.RecordingSessionID != nil && *client.RecordingSessionID == sessionID {
			result.SubscriberCount++
			if client.trySendMessage(message) {
				result.SentCount++
			} else {
				result.DroppedCount++
			}
		}
	}
	return result
}

// BroadcastBinaryFrame sends a source-bearing frame envelope to recording viewers.
func (h *Hub) BroadcastBinaryFrame(sessionID string, jpegData []byte) {
	h.mu.Lock()
	h.latestFrames["recording:"+sessionID] = latestLiveFrame{binary: append([]byte(nil), jpegData...)}
	h.broadcastRecordingLocked(sessionID, jpegData, nil)
	h.mu.Unlock()
}

// BroadcastTabPreview never caches personal tab pixels for subsequent subscribers.
func (h *Hub) BroadcastTabPreview(sessionID, cookie string, frame []byte) {
	hash := sha256.Sum256([]byte(cookie))
	h.mu.Lock()
	defer h.mu.Unlock()
	grant, ok := h.recordingGrants[sessionID][hash]
	if ok && !grant.revoking && (grant.role == "observe" || grant.selectedTab) && grant.expiresAt.After(time.Now()) && subtle.ConstantTimeCompare(hash[:], grant.secretHash[:]) == 1 {
		h.broadcastRecordingLocked(sessionID, frame, &hash)
	}
}

func (h *Hub) broadcastRecordingLocked(sessionID string, jpegData []byte, previewGrant *[sha256.Size]byte) {
	for client := range h.clients {
		if previewGrant != nil && (client.recordingGrantHash != *previewGrant || !h.authorizesRecordingSessionLocked(client, sessionID)) {
			continue
		}
		// Only send to clients subscribed to this recording session
		if client.RecordingFrames && client.RecordingSessionID != nil && *client.RecordingSessionID == sessionID {
			accepted, replaced := client.enqueueBinaryFrame(jpegData)
			for range replaced {
				h.recordDroppedFrame(sessionID, client.ID, "stale_frame_replaced")
			}
			if !accepted {
				// The active write may consume the byte budget; skip the new frame
				// without blocking the source stream.
				h.recordDroppedFrame(sessionID, client.ID, "client_buffer_full")
			}
		}
	}
}

// HasRecordingFrameSubscribers returns true if any clients are subscribed to the given session.
// The API can skip encoding and broadcasting images for event-only consumers.
func (h *Hub) HasRecordingFrameSubscribers(sessionID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for client := range h.clients {
		if client.RecordingFrames && client.RecordingSessionID != nil && *client.RecordingSessionID == sessionID {
			return true
		}
	}
	return false
}

// ExecutionFrame represents a frame pushed from the playwright-driver during workflow execution.
// This enables live preview of workflow execution in the UI.
type ExecutionFrame struct {
	ExecutionID string `json:"execution_id"`
	SessionID   string `json:"-"`
	Data        string `json:"data"`       // Base64 encoded image data
	MediaType   string `json:"media_type"` // e.g., "image/jpeg"
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	CapturedAt  string `json:"captured_at"`
}

// HasExecutionFrameSubscribers returns true if any clients are subscribed to execution frame streaming.
// Used to avoid processing frames when no one is watching.
func (h *Hub) HasExecutionFrameSubscribers(executionID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for client := range h.clients {
		if client.ExecutionFrameStreamID != nil && *client.ExecutionFrameStreamID == executionID {
			if !h.authorizesExecutionStreamLocked(client, executionID) {
				continue
			}
			return true
		}
	}
	return false
}

// BroadcastExecutionFrame sends a frame to clients subscribed to execution frame streaming.
// This enables live preview of workflow execution.
func (h *Hub) BroadcastExecutionFrame(executionID string, frame *ExecutionFrame) {
	message := executionFrameMessage(executionID, frame)
	h.mu.Lock()
	if h.executionBelongsToRecordingLocked(executionID) && !h.liveSessionOwnsExecutionLocked(frame.SessionID, executionID) {
		// Do not let a wrong-session frame reach a subscriber or replace the
		// latest-frame slot for the actual session owner.
		h.mu.Unlock()
		return
	}
	copyFrame := *frame
	h.latestFrames["execution:"+executionID] = latestLiveFrame{execution: &copyFrame}

	for client := range h.clients {
		if client.ExecutionFrameStreamID != nil && *client.ExecutionFrameStreamID == executionID {
			if !h.authorizesExecutionStreamLocked(client, executionID) {
				continue
			}
			if client.RecordingGrantSessionID != "" {
				if client.RecordingGrantExecutionID != executionID || client.RecordingGrantSessionID != frame.SessionID || !h.authorizesRecordingSessionLocked(client, frame.SessionID) {
					continue
				}
				client.enqueueExecutionFrame(executionID, sessionFrameMessage(frame.SessionID, frame))
				continue
			}
			client.enqueueExecutionFrame(executionID, message)
		}
	}
	h.mu.Unlock()
}

func sessionFrameMessage(sessionID string, frame *ExecutionFrame) map[string]any {
	return map[string]any{
		"type": "session_frame", "session_id": sessionID, "data": frame.Data,
		"media_type": frame.MediaType, "width": frame.Width, "height": frame.Height,
		"captured_at": frame.CapturedAt, "timestamp": getCurrentTimestamp(),
	}
}

func executionFrameMessage(executionID string, frame *ExecutionFrame) map[string]any {
	return map[string]any{
		"type":         "execution_frame",
		"execution_id": executionID,
		"data":         frame.Data,
		"media_type":   frame.MediaType,
		"width":        frame.Width,
		"height":       frame.Height,
		"captured_at":  frame.CapturedAt,
		"timestamp":    getCurrentTimestamp(),
	}
}

// ClearRecordingFrames releases the bounded preview slot when its session ends.
func (h *Hub) ClearRecordingFrames(sessionID string) {
	h.mu.Lock()
	delete(h.latestFrames, "recording:"+sessionID)
	h.mu.Unlock()
}

// ClearExecutionFrames releases the bounded preview slot when its execution ends.
func (h *Hub) ClearExecutionFrames(executionID string) {
	h.mu.Lock()
	delete(h.latestFrames, "execution:"+executionID)
	h.mu.Unlock()
}

// BroadcastPerfStats sends performance statistics to clients subscribed to a recording session.
// Used by the debug performance mode to stream aggregated timing data.
func (h *Hub) BroadcastPerfStats(sessionID string, stats any) {
	message := map[string]any{
		"type":       "perf_stats",
		"session_id": sessionID,
		"stats":      stats,
		"timestamp":  getCurrentTimestamp(),
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	for client := range h.clients {
		// Only send to clients subscribed to this recording session
		if client.RecordingSessionID != nil && *client.RecordingSessionID == sessionID {
			client.trySendMessage(message)
		}
	}
}

// BroadcastPageEvent sends a page lifecycle event to clients subscribed to a recording session.
// This notifies clients when pages are created, navigated, or closed.
func (h *Hub) BroadcastPageEvent(sessionID string, event any) {
	message := map[string]any{
		"type":       "page_event",
		"session_id": sessionID,
		"event":      event,
		"timestamp":  getCurrentTimestamp(),
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	for client := range h.clients {
		// Only send to clients subscribed to this recording session
		if client.RecordingSessionID != nil && *client.RecordingSessionID == sessionID {
			client.trySendMessage(message)
		}
	}
}

// BroadcastPageSwitch sends a page switch notification to clients.
// This is sent when the active page changes.
func (h *Hub) BroadcastPageSwitch(sessionID, activePageID string) {
	message := map[string]any{
		"type":           "page_switch",
		"session_id":     sessionID,
		"active_page_id": activePageID,
		"timestamp":      getCurrentTimestamp(),
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	for client := range h.clients {
		// Only send to clients subscribed to this recording session
		if client.RecordingSessionID != nil && *client.RecordingSessionID == sessionID {
			client.trySendMessage(message)
		}
	}
}

// BroadcastExportProgress sends export progress updates to subscribed clients.
// Clients can subscribe to either a specific export ID or an execution ID.
func (h *Hub) BroadcastExportProgress(progress *ExportProgress) {
	if progress == nil {
		return
	}

	message := map[string]any{
		"type":             "export_progress",
		"export_id":        progress.ExportID,
		"execution_id":     progress.ExecutionID,
		"stage":            progress.Stage,
		"progress_percent": progress.ProgressPercent,
		"status":           progress.Status,
		"timestamp":        getCurrentTimestamp(),
	}

	if progress.StorageURL != "" {
		message["storage_url"] = progress.StorageURL
	}
	if progress.FileSizeBytes > 0 {
		message["file_size_bytes"] = progress.FileSizeBytes
	}
	if progress.Error != "" {
		message["error"] = progress.Error
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	for client := range h.clients {
		// Send to clients subscribed to this export or execution
		if client.ExportSubscriptionID != nil {
			subID := *client.ExportSubscriptionID
			if subID == progress.ExportID || subID == progress.ExecutionID {
				if client.RecordingGrantSessionID != "" && progress.ExecutionID != client.RecordingGrantExecutionID {
					continue
				}
				if progress.ExecutionID != "" && !h.authorizesExecutionStreamLocked(client, progress.ExecutionID) {
					continue
				}
				client.trySendMessage(message)
			}
		}
	}
}

// BroadcastDriverStatus sends driver health status to clients subscribed to driver status updates.
// This enables real-time visibility into the playwright-driver sidecar health.
func (h *Hub) BroadcastDriverStatus(driverHealth health.DriverHealth) {
	// Cache for new subscribers
	h.driverStatusMu.Lock()
	h.currentDriverStatus = &driverHealth
	h.driverStatusMu.Unlock()

	message := h.driverHealthToMessage(&driverHealth)

	h.mu.RLock()
	defer h.mu.RUnlock()

	for client := range h.clients {
		if client.DriverStatusSubscribed {
			client.trySendMessage(message)
		}
	}
}

// driverHealthToMessage converts a DriverHealth to a WebSocket message.
func (h *Hub) driverHealthToMessage(driverHealth *health.DriverHealth) map[string]any {
	msg := map[string]any{
		"type":            "driver_status",
		"status":          string(driverHealth.Status),
		"circuit_breaker": driverHealth.CircuitBreaker,
		"active_sessions": driverHealth.ActiveSessions,
		"restart_count":   driverHealth.RestartCount,
		"uptime_ms":       driverHealth.UptimeMS,
		"updated_at":      driverHealth.UpdatedAt.UTC().Format("2006-01-02T15:04:05.000Z"),
		"timestamp":       getCurrentTimestamp(),
	}

	if driverHealth.LastError != nil {
		msg["last_error"] = *driverHealth.LastError
	}
	if driverHealth.EstimatedRecoveryMS != nil {
		msg["estimated_recovery_ms"] = *driverHealth.EstimatedRecoveryMS
	}

	return msg
}

// GetClientCount returns the number of connected clients.
func (h *Hub) GetClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// CloseExecution closes the run's event-stream lifetime after its event sink
// drains accepted updates. The marker preserves ordering with the Hub fanout
// queue before releasing closed session/run owner bindings.
func (h *Hub) CloseExecution(executionID uuid.UUID) {
	h.ClearExecutionFrames(executionID.String())
	// The event sink calls this only after draining accepted events. Queue a
	// marker behind those events so an owner binding is released only after
	// its terminal data has crossed the hub's fanout boundary.
	h.broadcast <- executionBroadcastClosed{executionID: executionID.String()}
}

// ServeWS handles WebSocket requests from clients.
func (h *Hub) ServeWS(conn *websocket.Conn, executionID *uuid.UUID) {
	if !h.startClient(h.newClient(conn, executionID)) {
		_ = conn.Close()
	}
}

func (h *Hub) newClient(conn *websocket.Conn, executionID *uuid.UUID) *Client {
	cfg := config.Load()
	return &Client{
		ID:          uuid.New(),
		Conn:        conn,
		Send:        make(chan any, cfg.WebSocket.ClientSendBufferSize),
		BinarySend:  make(chan []byte, MaxClientBinaryPendingFrames),
		Hub:         h,
		ExecutionID: executionID,
	}
}

// readPump pumps messages from the websocket connection to the hub.
func (c *Client) readPump() {
	defer func() {
		c.Hub.unregister <- c
		c.Conn.Close()
	}()

	// Set read deadline and pong handler for keepalive
	cfg := config.Load()
	c.Conn.SetReadLimit(cfg.WebSocket.ClientReadLimit)
	c.Conn.SetPongHandler(func(string) error {
		return nil
	})

	for {
		// Read message from client
		var msg map[string]any
		if err := c.Conn.ReadJSON(&msg); err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway, websocket.CloseAbnormalClosure, websocket.CloseNoStatusReceived) {
				c.Hub.log.WithError(err).Error("WebSocket error")
			}
			break
		}

		if c.revokedSession.Load() != nil {
			continue
		}
		msgType, _ := msg["type"].(string)
		if msgType == "recording_input" {
			// Forward input event to playwright-driver via the hub's forwarder
			// The shared forwarder owns its request deadline and session lease.
			sessionID, hasSession := msg["session_id"].(string)
			if !hasSession || sessionID == "" {
				c.Hub.log.Warn("recording_input missing session_id")
				continue
			}
			if !c.Hub.authorizesRecordingInput(c, sessionID) {
				c.Hub.log.WithField("session_id", sessionID).Warn("Denied recording input without a matching active control grant")
				continue
			}
			input, hasInput := msg["input"].(map[string]any)
			if !hasInput {
				c.Hub.log.Warn("recording_input missing input payload")
				continue
			}
			c.Hub.mu.RLock()
			grant, active := c.Hub.recordingGrants[sessionID][c.recordingGrantHash]
			c.Hub.mu.RUnlock()
			if !active || grant.revoking {
				continue
			}
			textBytes, validationErr := validateStreamInput(input, grant.selectedTab)
			// Address changes are authorized and validated by the selected-tab
			// broker. Never pass navigation to the generic driver input route.
			if validationErr != nil {
				c.Hub.log.WithError(validationErr).WithField("session_id", sessionID).Warn("Rejected invalid recording input")
				continue
			}
			if grant.selectedTab || c.Hub.inputForwarder != nil {
				// Await forwarding so button/key transitions retain received order.
				// The read loop provides backpressure without a per-event goroutine.
				var receipt *driver.ForwardInputResponse
				var err error
				if grant.selectedTab {
					body, marshalErr := json.Marshal(input)
					if marshalErr != nil {
						continue
					}
					receipt, err = c.Hub.tabInputForwarder(sessionID, body, func() bool { return c.Hub.authorizesRecordingInput(c, sessionID) })
				} else {
					receipt, err = c.Hub.inputForwarder(sessionID, input)
				}
				if changed := driver.IsInputSourceChanged(err); changed || (grant.selectedTab && err != nil) {
					code := driver.InputSourceChanged
					if !changed {
						code = "TAB_INPUT_UNAVAILABLE"
					}
					rejected := map[string]any{
						"type": "recording_input_rejected", "session_id": sessionID, "code": code,
					}
					if inputID, ok := input["input_id"].(string); ok && inputID != "" && len(inputID) <= 128 {
						rejected["input_id"] = inputID
					}
					c.trySendMessage(rejected)
				} else if err != nil {
					c.Hub.log.WithError(err).WithField("session_id", sessionID).Warn("Failed to forward input")
				} else if receipt != nil {
					ack := map[string]any{
						"type": "recording_input_applied", "session_id": sessionID,
						"applied_sequence": receipt.AppliedSequence, "coalesced_count": receipt.CoalescedCount,
					}
					if textBytes > 0 {
						ack["text_bytes"] = textBytes
					}
					if receipt.InputID != "" {
						ack["input_id"] = receipt.InputID
					}
					if !c.trySendMessage(ack) {
						c.Hub.log.WithField("session_id", sessionID).Warn("Dropped recording input receipt because client send queue is full")
					}
				}
			}
			continue
		}
		c.handleSubscription(msgType, msg)
	}
}

func validateStreamInput(input map[string]any, selectedTab bool) (int, error) {
	if selectedTab && input["type"] == "history" {
		switch input["operation"] {
		case "go-back", "go-forward", "reload":
			return 0, nil
		}
		return 0, errors.New("unsupported shared tab history operation")
	}
	if selectedTab && input["type"] == "navigate" {
		if dest, ok := input["url"].(string); ok && len(dest) > 0 && len(dest) <= 8192 {
			return 0, nil
		}
		return 0, errors.New("shared tab navigation requires a bounded URL")
	}
	return validateRecordingInput(input)
}

func validateRecordingInput(input map[string]any) (int, error) {
	inputType, _ := input["type"].(string)
	switch inputType {
	case "keyboard":
		if text, ok := input["text"].(string); ok {
			if len([]byte(text)) > MaxStreamTextInputBytes {
				return 0, fmt.Errorf("keyboard text exceeds %d-byte stream limit", MaxStreamTextInputBytes)
			}
			if text == "" {
				return 0, errors.New("keyboard text must not be empty")
			}
			return len([]byte(text)), nil
		}
		if key, ok := input["key"].(string); ok && key != "" && len(key) <= 128 {
			return 0, nil
		}
		return 0, errors.New("keyboard input requires bounded text or key")
	case "pointer", "wheel":
		return 0, nil
	default:
		return 0, errors.New("input type must be keyboard, pointer, or wheel")
	}
}

// handleSubscription shares the broadcast lock so filtering and confirmation
// sends cannot race client removal. Network input forwarding never holds it.
func (c *Client) handleSubscription(msgType string, msg map[string]any) {
	c.Hub.mu.Lock()
	defer c.Hub.mu.Unlock()
	if !c.Hub.clients[c] {
		return
	}
	switch msgType {
	case "subscribe":
		if execID, ok := msg["execution_id"].(string); ok {
			if c.RecordingGrantSessionID != "" {
				return
			}
			if id, err := uuid.Parse(execID); err == nil {
				if c.Hub.executionBelongsToRecordingLocked(execID) &&
					(c.RecordingGrantExecutionID != execID || c.RecordingGrantSessionID == "") {
					return
				}
				c.ExecutionID = &id
				c.Hub.log.WithFields(logrus.Fields{
					"client_id":    c.ID,
					"execution_id": id,
				}).Info("Client subscribed to execution updates")
			}
		}
	case "unsubscribe":
		c.ExecutionID = nil
		c.Hub.log.WithField("client_id", c.ID).Info("Client unsubscribed from execution updates")
	case "subscribe_recording":
		if sessionID, ok := msg["session_id"].(string); ok && sessionID != "" && c.Hub.authorizesRecordingSessionLocked(c, sessionID) {
			c.RecordingSessionID = &sessionID
			c.RecordingFrames = msg["frames"] != false
			c.Hub.log.WithFields(logrus.Fields{
				"client_id":  c.ID,
				"session_id": sessionID,
			}).Info("Client subscribed to recording updates")
			// Send confirmation
			c.trySendMessage(map[string]any{
				"type":       "recording_subscribed",
				"session_id": sessionID,
				"timestamp":  getCurrentTimestamp(),
			})
			if c.RecordingFrames {
				if latest, ok := c.Hub.latestFrames["recording:"+sessionID]; ok && len(latest.binary) > 0 {
					_, _ = c.enqueueBinaryFrame(latest.binary)
				}
			}
		}
	case "unsubscribe_recording":
		c.RecordingSessionID = nil
		c.RecordingFrames = false
		c.Hub.log.WithField("client_id", c.ID).Info("Client unsubscribed from recording updates")
	case "subscribe_execution_frames":
		if c.RecordingGrantSessionID != "" {
			// A session cookie already owns one private frame subscription. The
			// browser cannot select or learn arbitrary execution identifiers.
			return
		}
		// Subscribe to execution frame streaming (live preview)
		if execID, ok := msg["execution_id"].(string); ok && execID != "" &&
			(!c.Hub.executionBelongsToRecordingLocked(execID) ||
				(c.RecordingGrantExecutionID == execID && c.RecordingGrantSessionID != "")) {
			c.ExecutionFrameStreamID = &execID
			c.Hub.log.WithFields(logrus.Fields{
				"client_id":    c.ID,
				"execution_id": execID,
			}).Info("Client subscribed to execution frame streaming")
			// Send confirmation
			c.trySendMessage(map[string]any{
				"type":         "execution_frame_subscribed",
				"execution_id": execID,
				"timestamp":    getCurrentTimestamp(),
			})
			if latest, ok := c.Hub.latestFrames["execution:"+execID]; ok && latest.execution != nil {
				c.enqueueExecutionFrame(execID, executionFrameMessage(execID, latest.execution))
			}
		}
	case "unsubscribe_execution_frames":
		c.ExecutionFrameStreamID = nil
		c.Hub.log.WithField("client_id", c.ID).Info("Client unsubscribed from execution frame streaming")
	case "subscribe_driver_status":
		c.DriverStatusSubscribed = true
		c.Hub.log.WithField("client_id", c.ID).Info("Client subscribed to driver status")
		// Send current status immediately if available
		c.Hub.driverStatusMu.RLock()
		if c.Hub.currentDriverStatus != nil {
			msg := c.Hub.driverHealthToMessage(c.Hub.currentDriverStatus)
			c.trySendMessage(msg)
		}
		c.Hub.driverStatusMu.RUnlock()
		// Send confirmation
		c.trySendMessage(map[string]any{
			"type":      "driver_status_subscribed",
			"timestamp": getCurrentTimestamp(),
		})
	case "unsubscribe_driver_status":
		c.DriverStatusSubscribed = false
		c.Hub.log.WithField("client_id", c.ID).Info("Client unsubscribed from driver status")
	case "subscribe_export":
		// Subscribe to export progress updates
		// Can subscribe by export_id or execution_id
		var subID string
		if exportID, ok := msg["export_id"].(string); ok && exportID != "" {
			subID = exportID
		} else if execID, ok := msg["execution_id"].(string); ok && execID != "" {
			subID = execID
		}
		if subID != "" {
			c.ExportSubscriptionID = &subID
			c.Hub.log.WithFields(logrus.Fields{
				"client_id":       c.ID,
				"subscription_id": subID,
			}).Info("Client subscribed to export progress")
			// Send confirmation
			c.trySendMessage(map[string]any{
				"type":            "export_subscribed",
				"subscription_id": subID,
				"timestamp":       getCurrentTimestamp(),
			})
		}
	case "unsubscribe_export":
		c.ExportSubscriptionID = nil
		c.Hub.log.WithField("client_id", c.ID).Info("Client unsubscribed from export progress")
	}
}

func (c *Client) logWriteFailure(err error, message string) {
	if c.revokedSession.Load() != nil || errors.Is(err, net.ErrClosed) || errors.Is(err, websocket.ErrCloseSent) {
		return
	}
	c.Hub.log.WithError(err).WithField("client_id", c.ID).Error(message)
}

// writePump pumps messages from the hub to the websocket connection.
// Handles both JSON (text) messages and binary frames.
func (c *Client) writePump() {
	defer c.Conn.Close()

	for {
		select {
		case data, ok := <-c.BinarySend:
			if c.finishRevocation() {
				return
			}
			if !ok {
				_ = c.Conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			// Send the canonical source envelope and JPEG payload
			err := c.Conn.WriteMessage(websocket.BinaryMessage, data)
			c.releaseBinaryFrame(data)
			if err != nil {
				c.logWriteFailure(err, "Failed to write binary WebSocket frame")
				return
			}

		case update, ok := <-c.Send:
			if c.finishRevocation() {
				return
			}
			if !ok {
				_ = c.Conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			// Keep execution frame bytes charged until the active socket write
			// completes. MarshalJSON keeps the existing wire message unchanged.
			if frame, ok := update.(queuedExecutionFrame); ok {
				err := c.Conn.WriteJSON(frame)
				c.releaseExecutionFrame(frame)
				if err != nil {
					c.logWriteFailure(err, "Failed to write WebSocket execution frame")
					return
				}
				continue
			}
			if err := c.Conn.WriteJSON(update); err != nil {
				c.logWriteFailure(err, "Failed to write WebSocket message")
				return
			}
		}
	}
}

// getCurrentTimestamp returns the current timestamp as ISO8601 string
func getCurrentTimestamp() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

func extractExecutionID(msg any) *uuid.UUID {
	switch v := msg.(type) {
	case contracts.EventEnvelope:
		return &v.ExecutionID
	case *contracts.EventEnvelope:
		return &v.ExecutionID
	case map[string]any:
		if env, ok := v["data"].(contracts.EventEnvelope); ok {
			return &env.ExecutionID
		}
		if raw, ok := v["execution_id"]; ok {
			if s, ok := raw.(string); ok {
				if id, err := uuid.Parse(s); err == nil {
					return &id
				}
			}
		}
		if raw, ok := v["executionId"]; ok {
			if s, ok := raw.(string); ok {
				if id, err := uuid.Parse(s); err == nil {
					return &id
				}
			}
		}
	default:
		return nil
	}
	return nil
}
