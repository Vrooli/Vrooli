package presence

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"vrooli-bridge/internal/compat"

	"github.com/vrooli/api-core/schedule"
)

// Hub is the in-memory presence tracker. It is safe for concurrent use and
// constructed once in main.go, shared with the registry read path (it satisfies
// the registry handler's Presence seam via IsOnline) and the channel handler
// (which opens a Conn per dial-out connection and feeds heartbeats).
//
// A node is "online" while it holds at least one live channel connection. The
// Hub tracks the live *Conn set per node (not just a count) so an atomic
// revocation can force-close every held channel for a node (Disconnect). The
// set still tolerates a brief reconnect overlap — a node that reconnects before
// its old connection's Close lands never flickers offline.
type Hub struct {
	clock         schedule.Clock
	staleAfter    time.Duration
	onlineHook    func(string)
	workReadyHook func(string)

	mu            sync.Mutex
	conns         map[string]map[*Conn]struct{}  // nodeID -> live connections
	health        map[string]HealthSnapshot      // nodeID -> latest self-reported health
	compat        map[string]compat.Status       // nodeID -> protocol-compatibility verdict
	pending       map[string]map[string]struct{} // nodeID -> frame ids awaiting acknowledgement
	acks          []DeliveryAck
	offlineHook   func(string)
	onlineWaiters map[string]map[chan struct{}]struct{}
}

const DefaultHeartbeatStaleAfter = 45 * time.Second

type Option func(*Hub)

func WithHeartbeatStaleAfter(after time.Duration) Option {
	return func(h *Hub) {
		if after > 0 {
			h.staleAfter = after
		}
	}
}

// DeliveryAck is the proto-free delivery receipt recorded by the presence
// layer. Phase 3 persists this fact with the run; keeping the seam here makes
// the protocol acknowledgement testable without coupling presence to SQLite.
type DeliveryAck struct {
	NodeID     string
	FrameID    string
	RunID      string
	OpID       string
	ReceivedAt time.Time
}

var ErrUnknownDeliveryFrame = errors.New("delivery acknowledgement does not match a frame sent to this node")

// NewHub constructs an empty Hub.
func NewHub(clk schedule.Clock, opts ...Option) *Hub {
	h := &Hub{
		clock: clk, staleAfter: DefaultHeartbeatStaleAfter,
		conns:   make(map[string]map[*Conn]struct{}),
		health:  make(map[string]HealthSnapshot),
		compat:  make(map[string]compat.Status),
		pending: make(map[string]map[string]struct{}), onlineWaiters: make(map[string]map[chan struct{}]struct{}),
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

func (h *Hub) SetOnlineHook(hook func(string)) {
	h.mu.Lock()
	h.onlineHook = hook
	h.mu.Unlock()
}

// SetOfflineHook registers a callback invoked after the last live channel for
// a node closes. Consumers use this edge to terminate work that cannot make
// progress without the node, such as an interactive PTY session. The callback
// runs outside the hub lock.
func (h *Hub) SetOfflineHook(hook func(string)) {
	h.mu.Lock()
	h.offlineHook = hook
	h.mu.Unlock()
}

// pushBuffer bounds a connection's outbound frame queue. The control plane
// pushes job/provision/control frames here; the SSE handler drains them to the
// node. A wedged node whose buffer fills causes Push to report non-delivery
// (the dispatcher then aborts the run) rather than blocking the dispatch path.
const pushBuffer = 16

// Conn represents one held dial-out channel connection. Close marks the node
// one connection closer to offline; it is idempotent so the channel handler can
// defer it safely. Done is closed when the connection should end — either via
// Close (the node hung up) or Disconnect (the control plane severed it, e.g.
// atomic revocation); the SSE handler selects on it to stop holding the stream.
type Conn struct {
	hub    *Hub
	nodeID string

	done chan struct{}
	out  chan []byte
	once sync.Once
}

// Done returns a channel closed when this connection should terminate. The SSE
// handler selects on it so a server-side revocation drops the held stream
// immediately, not on the next keepalive.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Out returns the connection's outbound frame channel. The SSE handler selects
// on it and writes each payload to the node as an SSE `data:` event. Each
// payload is one already-serialised channel.ServerFrame (the proto translation
// happens at the handler/dispatch boundary so the presence domain stays
// proto-free).
func (c *Conn) Out() <-chan []byte { return c.out }

// Connect registers a new live connection for nodeID and returns its Conn. The
// node is online for as long as any Conn is open.
func (h *Hub) Connect(nodeID string) *Conn {
	c := &Conn{hub: h, nodeID: nodeID, done: make(chan struct{}), out: make(chan []byte, pushBuffer)}
	h.mu.Lock()
	wasOffline := len(h.conns[nodeID]) == 0
	if wasOffline {
		// A new channel cannot inherit the previous worker's limit,
		// capabilities or evidence of a fresh heartbeat.
		delete(h.health, nodeID)
	}
	onlineHook := h.onlineHook
	waiters := h.onlineWaiters[nodeID]
	delete(h.onlineWaiters, nodeID)
	set := h.conns[nodeID]
	if set == nil {
		set = make(map[*Conn]struct{})
		h.conns[nodeID] = set
	}
	set[c] = struct{}{}
	h.mu.Unlock()
	for waiter := range waiters {
		close(waiter)
	}
	if wasOffline && onlineHook != nil {
		onlineHook(nodeID)
	}
	return c
}

// WaitOnline blocks until nodeID acquires a live channel or ctx ends.
func (h *Hub) WaitOnline(ctx context.Context, nodeID string) bool {
	if h.IsOnline(nodeID) {
		return true
	}
	waiter := make(chan struct{})
	h.mu.Lock()
	if h.onlineLocked(nodeID) {
		h.mu.Unlock()
		return true
	}
	if h.onlineWaiters[nodeID] == nil {
		h.onlineWaiters[nodeID] = make(map[chan struct{}]struct{})
	}
	h.onlineWaiters[nodeID][waiter] = struct{}{}
	h.mu.Unlock()
	select {
	case <-waiter:
		return true
	case <-ctx.Done():
		h.mu.Lock()
		if waiters := h.onlineWaiters[nodeID]; waiters != nil {
			delete(waiters, waiter)
			if len(waiters) == 0 {
				delete(h.onlineWaiters, nodeID)
			}
		}
		h.mu.Unlock()
		return false
	}
}

// Close drops this connection, marking the node offline when its last
// connection closes. Idempotent.
func (c *Conn) Close() {
	c.once.Do(func() {
		close(c.done)
		h := c.hub
		h.mu.Lock()
		offlineHook := func(string) {}
		becameOffline := false
		if set := h.conns[c.nodeID]; set != nil {
			delete(set, c)
			if len(set) == 0 {
				delete(h.conns, c.nodeID)
				// Health is retained until the node reconnects and re-reports.
				becameOffline = true
				offlineHook = h.offlineHook
			}
		}
		h.mu.Unlock()
		if becameOffline && offlineHook != nil {
			offlineHook(c.nodeID)
		}
	})
}

// Disconnect force-closes every live channel for nodeID and clears its presence
// + health. It is the in-memory half of atomic revocation: a revoked node's
// held SSE stream drops immediately (its Conn.Done fires) and it reads offline
// at once. Returns the number of connections dropped. Idempotent (a node with
// no live channel is a no-op).
func (h *Hub) Disconnect(nodeID string) int {
	h.mu.Lock()
	set := h.conns[nodeID]
	conns := make([]*Conn, 0, len(set))
	for c := range set {
		conns = append(conns, c)
	}
	delete(h.conns, nodeID)
	delete(h.health, nodeID)
	delete(h.compat, nodeID)
	offlineHook := h.offlineHook
	h.mu.Unlock()

	for _, c := range conns {
		c.once.Do(func() { close(c.done) })
	}
	if len(conns) > 0 && offlineHook != nil {
		offlineHook(nodeID)
	}
	return len(conns)
}

// SetCompatibility records a node's protocol-compatibility verdict (computed
// from the version it reported when it dialed out). It is stored on the live
// layer; dispatch and the fleet roll read it via Compatibility/Dispatchable to
// exclude a version-drifted node from work rather than mis-drive it.
func (h *Hub) SetCompatibility(nodeID string, status compat.Status) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.compat[nodeID] = status
}

// Compatibility returns a node's recorded protocol-compatibility verdict. A node
// with no recorded verdict (never reported a version) reads as
// compat.StatusUnspecified, which cannot receive work.
func (h *Hub) Compatibility(nodeID string) compat.Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.compat[nodeID]
}

// Dispatchable reports whether the node may currently receive WORK: it must be
// online AND its protocol verdict must not be a flagged (needs-update /
// incompatible) one. This is the seam dispatch and the fleet roll gate on.
func (h *Hub) Dispatchable(nodeID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.onlineLocked(nodeID) {
		return false
	}
	return h.compat[nodeID].Dispatchable()
}

// IsOnline reports whether nodeID currently holds a dial-out channel. This is
// the method the registry handler's Presence seam calls.
func (h *Hub) IsOnline(nodeID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.onlineLocked(nodeID)
}

// Readiness returns five independent live facts. ChannelHeld intentionally
// ignores heartbeat freshness so operators can distinguish a half-open
// transport from a genuinely absent channel.
func (h *Hub) Readiness(nodeID string) ReadinessFacts {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.readinessLocked(nodeID)
}

func (h *Hub) readinessLocked(nodeID string) ReadinessFacts {
	now := h.clock.Now().UTC()
	channelHeld := len(h.conns[nodeID]) > 0
	heartbeatFresh := false
	var age time.Duration
	if snap, ok := h.health[nodeID]; ok && !snap.ReportedAt.IsZero() {
		age = now.Sub(snap.ReportedAt)
		heartbeatFresh = age >= 0 && age <= h.staleAfter
	}
	protocolCompatible := h.compat[nodeID].Dispatchable()
	return ReadinessFacts{
		HeartbeatFresh: heartbeatFresh, HeartbeatAge: age, ChannelHeld: channelHeld,
		ProtocolCompatible: protocolCompatible, Dispatchable: h.onlineLocked(nodeID) && protocolCompatible, OwnLimit: h.health[nodeID].OwnLimit,
	}
}

func (h *Hub) onlineLocked(nodeID string) bool {
	if len(h.conns[nodeID]) == 0 {
		return false
	}
	snap, ok := h.health[nodeID]
	if !ok || snap.ReportedAt.IsZero() || h.staleAfter <= 0 {
		return true
	}
	return h.clock.Now().UTC().Sub(snap.ReportedAt) <= h.staleAfter
}

// WorkReady requires one compatible, measured connection. Recheck the
// same facts under the push lock so an overlapping reconnect cannot
// execute a job twice.
func (h *Hub) WorkReady(nodeID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.workReadyLocked(nodeID)
}

func (h *Hub) workReadyLocked(nodeID string) bool {
	ready := h.readinessLocked(nodeID)
	return len(h.conns[nodeID]) == 1 && ready.HeartbeatFresh && ready.Dispatchable
}

// SetWorkReadyHook wakes queued work on a compatible heartbeat. Other
// online consumers can still act when a connection first opens.
func (h *Hub) SetWorkReadyHook(hook func(string)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.workReadyHook = hook
}

// Push enqueues an already-serialised ServerFrame payload to every live channel
// the node holds, returning the number of connections it reached. It is
// non-blocking: a connection whose outbound buffer is full is skipped (and not
// counted), so a single wedged node can never stall the dispatch path. A return
// of 0 means the node is offline or wedged — the caller (dispatch) treats that
// as non-delivery. This is the control-plane → node push half of the channel
// (JobPush in Phase 3, ProvisionCommand in Phase 4).
func (h *Hub) Push(nodeID string, payload []byte) int {
	return h.PushFrame(nodeID, "", payload)
}

// PushFrame enqueues a frame and records its delivery identity for the exact
// node connections that accepted it. A frame id is required for any push that
// expects a DeliveryAck; the legacy Push seam remains for raw keepalive/test
// payloads that have no acknowledgement contract.
func (h *Hub) PushFrame(nodeID, frameID string, payload []byte) int {
	return h.pushFrame(nodeID, frameID, payload, false)
}

// PushSingleFrame requires one compatible, recently reporting connection.
// Check under the send lock so a reconnect cannot turn a case into a broadcast.
func (h *Hub) PushSingleFrame(nodeID, frameID string, payload []byte) int {
	return h.pushFrame(nodeID, frameID, payload, true)
}

func (h *Hub) pushFrame(nodeID, frameID string, payload []byte, single bool) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	set := h.conns[nodeID]
	if single && !h.workReadyLocked(nodeID) {
		return 0
	}

	delivered := 0
	for c := range set {
		select {
		case c.out <- payload:
			delivered++
			if frameID != "" {
				frames := h.pending[nodeID]
				if frames == nil {
					frames = make(map[string]struct{})
					h.pending[nodeID] = frames
				}
				frames[frameID] = struct{}{}
			}
		default:
			// Buffer full: the node is not draining; skip it.
		}
	}
	return delivered
}

// RecordDeliveryAck accepts a receipt only for a frame previously enqueued to
// the same node. Duplicate receipts are harmless and remain idempotent; a
// receipt from another node cannot forge delivery for the intended recipient.
func (h *Hub) RecordDeliveryAck(ack DeliveryAck) error {
	if ack.NodeID == "" || ack.FrameID == "" {
		return ErrUnknownDeliveryFrame
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	frames := h.pending[ack.NodeID]
	if _, ok := frames[ack.FrameID]; !ok {
		for _, prior := range h.acks {
			if prior.NodeID == ack.NodeID && prior.FrameID == ack.FrameID {
				return nil
			}
		}
		return ErrUnknownDeliveryFrame
	}
	delete(frames, ack.FrameID)
	if len(frames) == 0 {
		delete(h.pending, ack.NodeID)
	}
	if ack.ReceivedAt.IsZero() {
		ack.ReceivedAt = h.clock.Now().UTC()
	}
	h.acks = append(h.acks, ack)
	return nil
}

// DeliveryAcks returns a stable copy of receipts recorded by the hub.
func (h *Hub) DeliveryAcks() []DeliveryAck {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]DeliveryAck, len(h.acks))
	copy(out, h.acks)
	return out
}

// Heartbeat records the node's latest self-reported health. A heartbeat from a
// node with no open connection is still stored (the connection may be racing
// the first heartbeat), but only surfaces once the node is online.
func (h *Hub) Heartbeat(nodeID string, snap HealthSnapshot) {
	if snap.ReportedAt.IsZero() {
		snap.ReportedAt = h.clock.Now().UTC()
	}
	h.mu.Lock()
	h.health[nodeID] = snap
	hook := h.workReadyHook
	ready := hook != nil && h.workReadyLocked(nodeID)
	h.mu.Unlock()
	if ready {
		hook(nodeID)
	}
}

// Health returns the node's last-reported health and whether any has been
// reported.
func (h *Hub) Health(nodeID string) (HealthSnapshot, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	snap, ok := h.health[nodeID]
	return snap, ok
}

// CurrentHealth returns the node's latest authenticated heartbeat snapshot only
// when that heartbeat is current: the node holds a live channel and the
// heartbeat is fresh. It reads both facts under one lock so a reconnect or new
// heartbeat cannot mix an old profile with a new connection.
func (h *Hub) CurrentHealth(nodeID string) (HealthSnapshot, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.onlineLocked(nodeID) {
		return HealthSnapshot{}, false
	}
	snap, ok := h.health[nodeID]
	if !ok || snap.ReportedAt.IsZero() {
		return HealthSnapshot{}, false
	}
	return snap, true
}

// OnlineNodes returns the ids of every currently-online node, sorted for
// deterministic output.
func (h *Hub) OnlineNodes() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, 0, len(h.conns))
	for id := range h.conns {
		if !h.onlineLocked(id) {
			continue
		}
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Presence returns a point-in-time view of every online node with its health
// overlay. Offline nodes are omitted — durable identity comes from the
// registry; this is the ephemeral live layer.
func (h *Hub) Presence() []NodePresence {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]NodePresence, 0, len(h.conns))
	for id := range h.conns {
		if !h.onlineLocked(id) {
			continue
		}
		np := NodePresence{NodeID: id, Online: true, Compatibility: h.compat[id]}
		if snap, ok := h.health[id]; ok {
			np.Health = snap
			np.HasHealth = true
		}
		out = append(out, np)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].NodeID < out[j].NodeID })
	return out
}
