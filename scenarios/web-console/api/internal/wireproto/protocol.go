// Package wireproto owns the terminal WebSocket wire contract.
//
// Keep this package free of transport, PTY, and session dependencies. Both
// local and remote terminal handlers use the same message shape so a client
// cannot accidentally get a subtly different protocol by changing backends.
package wireproto

const ProtocolVersion = "1"

const (
	MsgTypeStdin                 = "stdin"
	MsgTypeStdout                = "stdout"
	MsgTypeResize                = "resize"
	MsgTypeResizeInfo            = "resize_info"
	MsgTypeSizeInfo              = "size_info"
	MsgTypeTakeLease             = "take_lease"
	MsgTypeExit                  = "exit"
	MsgTypeError                 = "error"
	MsgTypePing                  = "ping"
	MsgTypePong                  = "pong"
	MsgTypeSyncWarning           = "sync_warning"
	MsgTypeHistoryEnd            = "history_end"
	MsgTypeConversationAck       = "conversation_event_ack"
	MsgTypeSessionReady          = "session_ready"
	MsgTypeStdinAck              = "stdin_ack"
	MsgTypeControl               = "control"
	MsgTypeHello                 = "hello"
	MsgTypeResync                = "resync"
	MsgTypeSnapshotNotice        = "snapshot_notice"
	MsgTypeEchoState             = "echo_state"
	MsgTypeMouseMode             = "mouse_mode"
	MsgTypeScroll                = "scroll"
	MsgTypeReturnToLive          = "return_to_live"
	MsgTypePresence              = "presence"
	MsgTypeDeviceState           = "device_state"
	StdinIntentTyping            = "typing"
	StdinIntentBulkText          = "bulk_text"
	StdinIntentNamedKey          = "named_key"
	StdinAckReasonTmuxFailed     = "tmux_write_failed"
	StdinAckReasonPTYClosed      = "pty_closed"
	StdinAckReasonOffsetGap      = "offset_gap"
	StdinAckReasonUnreconcilable = "unreconcilable"
	StdinAckReasonQueueFull      = "input_queue_full"
)

// SurfaceState describes how the leader's window composes a terminal with the
// chrome around it: where the terminal sits inside the leader viewport, as
// fractions of that viewport, and which chrome the leader currently shows.
//
// It is display-only. A follower renders this descriptor instead of guessing
// the leader's device state from the shared grid, which reads as a wide tablet
// just as often as it reads as a laptop with a sidebar and side panel open.
type SurfaceState struct {
	// View is the leader's active view: "terminal" or "messages".
	View string `json:"view,omitempty"`
	// Terminal rect as fractions of the leader viewport (0..1).
	TX float64 `json:"tx"`
	TY float64 `json:"ty"`
	TW float64 `json:"tw"`
	TH float64 `json:"th"`
	// Aspect is the leader's physical screen aspect (width/height), or 0 when
	// the leader did not declare one.
	Aspect float64 `json:"aspect,omitempty"`
	// Chrome names the regions the leader shows around the terminal. Known
	// values are "sidebar", "panel", "header" and "composer".
	Chrome []string `json:"chrome,omitempty"`
}

// TerminalMessage is the JSON message exchanged by terminal WebSockets.
//
// Tag casing is historically mixed: the lease and presence fields are
// camelCase while the stream and echo fields are snake_case. Both spellings
// are load-bearing on the wire, so normalizing them is a breaking change that
// belongs behind a ProtocolVersion bump rather than an in-place rename. New
// fields follow the casing of the group they join.
type TerminalMessage struct {
	Type            string `json:"type"`
	Data            string `json:"data,omitempty"`
	Cols            int    `json:"cols,omitempty"`
	Rows            int    `json:"rows,omitempty"`
	Code            int    `json:"code,omitempty"`
	CoalescedFrames int    `json:"coalesced_frames,omitempty"`
	EventID         string `json:"eventId,omitempty"`
	Source          string `json:"source,omitempty"`
	Stage           string `json:"stage,omitempty"`
	Backend         string `json:"backend,omitempty"`
	Offset          int64  `json:"offset,omitempty"`
	AcceptedThrough int64  `json:"accepted_through,omitempty"`
	HaveThrough     int64  `json:"have_through,omitempty"`
	RenderedThrough int64  `json:"rendered_through,omitempty"`
	OutputCursor    int64  `json:"output_cursor,omitempty"`
	WantResume      bool   `json:"want_resume,omitempty"`
	ProtocolVersion string `json:"protocol_version,omitempty"`
	Ok              bool   `json:"ok,omitempty"`
	Gen             int64  `json:"gen,omitempty"`
	Intent          string `json:"intent,omitempty"`
	Reason          string `json:"reason,omitempty"`
	Leader          string `json:"leader,omitempty"`
	LeaderDevice    string `json:"leaderDevice,omitempty"`
	// DeviceClass is the leader's self-declared device family, used only to
	// choose a follower's decorative frame. It is never an authorization
	// signal and is not a hardware identity claim; an operator can edit it.
	DeviceClass string `json:"deviceClass,omitempty"`
	// KbOpen reports whether the leader's virtual keyboard currently covers
	// part of its viewport. Followers draw this state instead of inferring it
	// from the grid, which changes for many reasons besides a keyboard. It is
	// always serialized so a lease handover to a device with no keyboard clears
	// the previous leader's claim instead of leaving it stale.
	KbOpen bool `json:"kbOpen"`
	// Surface is the leader's declared window composition. It is display-only
	// and null until a leader declares one; it is always serialized so a
	// handover to a leader with no surface clears the previous one.
	Surface         *SurfaceState `json:"surface"`
	HoldsLease      bool          `json:"holdsLease"`
	ViewerCount     int  `json:"viewerCount,omitempty"`
	EchoKnown       bool `json:"echo_known,omitempty"`
	EchoEnabled     bool `json:"echo_enabled,omitempty"`
	InAltBuffer     bool `json:"in_alt_buffer,omitempty"`
	CursorAtLineEnd bool `json:"cursor_at_line_end,omitempty"`
	MouseMode       bool `json:"mouse_mode,omitempty"`
	MouseModeKnown  bool `json:"mouse_mode_known,omitempty"`
	// Lines carries a scroll request in terminal rows: negative scrolls back
	// toward older output, positive scrolls forward toward live output. It is
	// only meaningful on a `scroll` frame.
	Lines int `json:"lines,omitempty"`
}
