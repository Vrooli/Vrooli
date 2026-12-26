package main

// terminal_ws_input.go: Client → server input dispatch.
//
// This file owns the per-message handling inside the terminal WebSocket
// input loop: intent-aware stdin dispatch (persistent-mode-safe via
// PTY.WriteInput), stdin_ack emission with typed reason codes, resize,
// ping/pong, and conversation_event_ack routing. The main loop glue
// itself stays in terminal_ws.go so the WebSocket lifecycle is easy to
// read in one place.
//
// (screaming architecture) and §8.2 (input kind/reason wire contract).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"web-console/internal/events"
	"web-console/internal/pty"
	"web-console/internal/wireproto"
	"web-console/session"

	"github.com/gorilla/websocket"
)

// inputDispatchResult tells the input loop whether to continue or to
// close the WebSocket. When CloseReason is non-empty the loop emits
// that reason as a WS-level error before returning.
type inputDispatchResult struct {
	Close       bool
	CloseReason string
	FailureCode string
}

// dispatchInputMessage processes a single TerminalMessage received on
// the WebSocket. Extracted from handleTerminalWS so the per-type
// switch is separately testable and the lifecycle glue stays small.
//
// Fatal backend failures (PTY write errors after a seemingly-ready
// session) are surfaced as Close=true + CloseReason — the caller then
// writes an error frame and returns.
func (s *Server) dispatchInputMessage(
	r *http.Request,
	conn *websocket.Conn,
	writeMu *sync.Mutex,
	sess *session.Session,
	client chan []byte,
	sessionID string,
	msg TerminalMessage,
	resumeCh chan<- terminalResumeRequest,
) inputDispatchResult {
	switch msg.Type {
	case wireproto.MsgTypeStdin:
		if !sess.HoldsLease(client) {
			_ = sess.AcquireLease(client, session.LeaseReasonInput)
		}
		accepted := sess.ClientAcceptedThrough(client)
		head := sess.InputHeadFor(client)
		switch {
		case msg.Offset > head:
			_ = writeTerminalJSON(conn, writeMu, TerminalMessage{
				Type:            wireproto.MsgTypeStdinAck,
				AcceptedThrough: head,
				Reason:          wireproto.StdinAckReasonOffsetGap,
				Data:            "stdin offset is ahead of the session's accepted prefix",
			})
			return inputDispatchResult{}
		case msg.Offset < head:
			// Only an exact replay of bytes already delivered by this
			// connection is idempotent. A different payload at an old offset
			// is an offset gap and must not receive a success ack.
			if msg.Offset >= accepted || !sess.HasAcceptedInput(client, msg.Offset, []byte(msg.Data)) {
				_ = writeTerminalJSON(conn, writeMu, TerminalMessage{
					Type:            wireproto.MsgTypeStdinAck,
					AcceptedThrough: accepted,
					Reason:          wireproto.StdinAckReasonOffsetGap,
					Data:            "stdin payload does not match the connection's accepted prefix",
				})
				return inputDispatchResult{}
			}
			// The frame was already accepted by this connection. Ack the
			// current prefix without writing it twice.
			_ = writeTerminalJSON(conn, writeMu, TerminalMessage{
				Type:            wireproto.MsgTypeStdinAck,
				Ok:              true,
				AcceptedThrough: accepted,
			})
			return inputDispatchResult{}
		}
		data := []byte(msg.Data)
		if !sess.ReserveInputFor(client, int64(len(data))) {
			return inputDispatchResult{}
		}
		kind := pty.KindKeystroke
		if msg.Intent == wireproto.StdinIntentBulkText {
			kind = pty.KindPaste
		}
		result, enqueueErr := sess.EnqueueInput(data, kind)
		if enqueueErr != nil {
			sess.CompleteInputFor(client, data, enqueueErr)
			s.writeStdinAck(r, conn, writeMu, sess, client, sessionID, enqueueErr)
			return inputDispatchResult{}
		}
		go func() {
			writeErr := <-result
			sess.CompleteInputFor(client, data, writeErr)
			if writeErr == nil {
				// The screen will echo this input; activity must not read the
				// echo as the agent working.
				sess.NoteInput()
			}
			if writeErr == nil && strings.Contains(string(data), "\n") {
				s.emitActivationOnce(context.Background(), activationFirstCommandRun)
			}
			s.writeStdinAck(r, conn, writeMu, sess, client, sessionID, writeErr)
		}()
	case wireproto.MsgTypeHello:
		if msg.WantResume {
			select {
			case resumeCh <- terminalResumeRequest{want: true, renderedThrough: msg.RenderedThrough}:
			default:
			}
		}
		accepted := sess.ClientAcceptedThrough(client)
		if msg.HaveThrough > accepted {
			_ = writeTerminalJSON(conn, writeMu, TerminalMessage{
				Type:            wireproto.MsgTypeStdinAck,
				AcceptedThrough: accepted,
				Reason:          wireproto.StdinAckReasonUnreconcilable,
				Data:            "client reliable-input prefix is ahead of the session",
			})
		}
	case wireproto.MsgTypeControl:
		// Synthetic terminal bytes are intentionally best-effort. They use the
		// same ordered writer as reliable stdin, but are not assigned an offset,
		// acknowledged, or replayed after reconnect.
		if _, err := sess.EnqueueInput([]byte(msg.Data), pty.KindControl); err != nil {
			logTerminalWSFailureCode(r, sessionID, "dependency_unavailable", fmt.Errorf("best-effort control write: %w", err))
		}
	case wireproto.MsgTypeMouseMode:
		mode := strings.TrimSpace(strings.ToLower(msg.Data))
		if mode != "on" && mode != "off" {
			_ = writeTerminalJSON(conn, writeMu, TerminalMessage{Type: wireproto.MsgTypeMouseMode, Data: "unsupported", Reason: "mouse mode must be on or off"})
			break
		}
		enabled := mode == "on"
		if err := sess.SetMouseMode(enabled); err != nil {
			_ = writeTerminalJSON(conn, writeMu, TerminalMessage{Type: wireproto.MsgTypeMouseMode, Data: "unsupported", Reason: err.Error()})
			break
		}
		_ = writeTerminalJSON(conn, writeMu, TerminalMessage{Type: wireproto.MsgTypeMouseMode, Data: mode, Ok: true})
	case wireproto.MsgTypeScroll:
		// Scrolling the backend's own history. Like `control` this is
		// best-effort: it carries no offset, is never acknowledged, and is
		// never replayed after a reconnect, because a scroll position is a
		// view of the present rather than a piece of the input stream.
		if msg.Lines == 0 {
			break
		}
		if err := sess.Scroll(msg.Lines); err != nil {
			// "empty" means the pane simply had nothing above the viewport (a
			// full-screen app with no tmux history); it is not a backend
			// failure, so the client surfaces a hint without the permanent
			// "unsupported" latch and re-enables scroll when the pane returns
			// to a shell with real history.
			data := "unsupported"
			if errors.Is(err, errScrollNoHistory) {
				data = "empty"
			} else if errors.Is(err, errScrollForwardedToApp) {
				// The terminal did scroll (the gesture was forwarded to the
				// full-screen program). Tell the client so it releases the
				// acknowledgement gate and points once at the full transcript in
				// Messages — not a failure.
				data = "forwarded"
			}
			_ = writeTerminalJSON(conn, writeMu, TerminalMessage{
				Type: wireproto.MsgTypeScroll, Data: data, Reason: err.Error(),
			})
			break
		}
		_ = writeTerminalJSON(conn, writeMu, TerminalMessage{
			Type: wireproto.MsgTypeScroll, Lines: msg.Lines, Ok: true,
		})
	case wireproto.MsgTypeReturnToLive:
		// Explicit view recovery: cancel any tmux mode (copy-mode) the pane is
		// stranded in and return it to the live program, without delivering a
		// keystroke. Like `scroll` it is best-effort and carries no offset. It
		// is idempotent on the backend, so it is not lease-gated — any viewer
		// of a pane wedged in copy-mode must be able to free it.
		if err := sess.ReturnToLive(); err != nil {
			_ = writeTerminalJSON(conn, writeMu, TerminalMessage{
				Type: wireproto.MsgTypeReturnToLive, Data: "unsupported", Reason: err.Error(),
			})
			break
		}
		_ = writeTerminalJSON(conn, writeMu, TerminalMessage{
			Type: wireproto.MsgTypeReturnToLive, Ok: true,
		})
	case wireproto.MsgTypeResize:
		if msg.Cols > 0 && msg.Rows > 0 {
			sess.DeclareSize(client, uint16(msg.Cols), uint16(msg.Rows))
			if sess.HoldsLease(client) {
				_ = sess.Resize(client, uint16(msg.Cols), uint16(msg.Rows))
			}
			_ = writeTerminalJSON(conn, writeMu, TerminalMessage{
				Type: wireproto.MsgTypeResizeInfo,
				Cols: msg.Cols,
				Rows: msg.Rows,
			})
			// [REQ:P1-004a] Emit resize event
			s.events.Emit(events.PaneResized, sessionID, map[string]string{
				"cols": fmt.Sprintf("%d", msg.Cols),
				"rows": fmt.Sprintf("%d", msg.Rows),
			})
			s.metrics.ResizeCount.Add(1)
		}
	case wireproto.MsgTypeTakeLease:
		if err := sess.AcquireLease(client, session.LeaseReasonExplicit); err != nil {
			return inputDispatchResult{CloseReason: err.Error(), FailureCode: "session_state_conflict"}
		}
		// Do not make the requester wait for the independent output-forwarder
		// goroutine to drain its size notification. A mobile tap needs an
		// immediate, ordered acknowledgement that it now owns the lease; the
		// broadcast remains responsible for updating every other viewer.
		_ = writeTerminalJSON(conn, writeMu, sizeInfoMessage(sess.SizeLeaseState(client)))
	case wireproto.MsgTypeDeviceState:
		// Presentational only: the leader tells followers that its virtual
		// keyboard covers part of its viewport, and how its window composes the
		// terminal, so they can draw that state rather than infer it from a
		// grid that shrinks for many reasons besides a keyboard.
		sess.SetClientKeyboard(client, msg.KbOpen)
		if msg.Surface != nil {
			sess.SetClientSurface(client, sessionSurface(msg.Surface))
		}
	case wireproto.MsgTypePing:
		_ = writeTerminalJSON(conn, writeMu, TerminalMessage{Type: wireproto.MsgTypePong})
	case wireproto.MsgTypeConversationAck:
		if msg.EventID == "" || msg.Source == "" || msg.Stage == "" {
			return inputDispatchResult{CloseReason: "Invalid TTS acknowledgment", FailureCode: "invalid_body"}
		}
		s.recordTTSAck(TTSClientAck{
			EventID:   msg.EventID,
			Source:    msg.Source,
			SessionID: sessionID,
			Stage:     msg.Stage,
			Backend:   msg.Backend,
			Message:   msg.Data,
		})
	default:
		// Unknown message types are forward-compatible no-ops.
	}
	return inputDispatchResult{}
}

// writeStdinAck is called after the ordered input worker completes. Keeping
// the acknowledgement off the WebSocket read loop means a slow tmux/PTY
// backend cannot prevent the server from accepting subsequent frames.
func (s *Server) writeStdinAck(
	r *http.Request,
	conn *websocket.Conn,
	writeMu *sync.Mutex,
	sess *session.Session,
	client chan []byte,
	sessionID string,
	writeErr error,
) {
	ack := TerminalMessage{Type: wireproto.MsgTypeStdinAck, Ok: writeErr == nil, AcceptedThrough: sess.ClientAcceptedThrough(client)}
	if writeErr != nil {
		ack.Data = writeErr.Error()
		switch {
		case errors.Is(writeErr, errPTYClosed):
			ack.Reason = wireproto.StdinAckReasonPTYClosed
		case errors.Is(writeErr, session.ErrInputQueueFull):
			ack.Reason = wireproto.StdinAckReasonQueueFull
		default:
			ack.Reason = wireproto.StdinAckReasonTmuxFailed
		}
		code := "dependency_unavailable"
		if errors.Is(writeErr, errPTYClosed) || errors.Is(writeErr, session.ErrPTYClosed) {
			code = "session_state_conflict"
		} else if errors.Is(writeErr, session.ErrInputQueueFull) {
			code = "resource_limit_reached"
		}
		logTerminalWSFailureCode(r, sessionID, code, fmt.Errorf("PTY write: %w", writeErr))
	}
	_ = writeTerminalJSON(conn, writeMu, ack)
	if errors.Is(writeErr, session.ErrPTYClosed) || errors.Is(writeErr, errPTYClosed) {
		_ = conn.Close()
	}
}

// decodeInputMessage parses the raw WebSocket frame and increments the
// messages-received counter. Returns false + a typed error string when
// decoding fails so the caller can emit a WS-level error.
func (s *Server) decodeInputMessage(raw []byte) (TerminalMessage, string, bool) {
	var msg TerminalMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return msg, "Invalid message format", false
	}
	s.metrics.WSMessagesReceived.Add(1)
	return msg, "", true
}
