package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"web-console/backends/codex"
	"web-console/internal/wireproto"
)

// handleManagedCodexWS is the browser transport for an app-server-owned
// session. It intentionally speaks only the stable terminal envelope: the
// actual output is projected through the conversation event stream, while
// line-oriented input becomes a native turn and never a second PTY writer.
func (s *Server) handleManagedCodexWS(w http.ResponseWriter, r *http.Request, sessionID string, owner *codex.ManagedOwner) {
	upgrader := websocket.Upgrader{ReadBufferSize: 64 * 1024, WriteBufferSize: 64 * 1024, CheckOrigin: func(*http.Request) bool { return true }}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	unregister, accepted := s.webSockets.Register(conn)
	if !accepted {
		return
	}
	defer unregister()
	var writeMu sync.Mutex
	write := func(message TerminalMessage) error {
		return writeTerminalJSON(conn, &writeMu, message)
	}
	if err := write(TerminalMessage{Type: wireproto.MsgTypeSessionReady, ProtocolVersion: wireproto.ProtocolVersion, Gen: time.Now().UnixNano()}); err != nil {
		logTerminalWSFailure(r, sessionID, fmt.Errorf("write session_ready: %w", err))
		return
	}
	var pending strings.Builder
	var acceptedThrough int64
	for {
		if err := conn.SetReadDeadline(time.Now().Add(2 * time.Duration(wsPingPeriod.Load()))); err != nil {
			return
		}
		var message TerminalMessage
		if err := conn.ReadJSON(&message); err != nil {
			return
		}
		switch message.Type {
		case wireproto.MsgTypePing:
			if err := write(TerminalMessage{Type: wireproto.MsgTypePong}); err != nil {
				return
			}
		case wireproto.MsgTypeHello:
			if err := write(TerminalMessage{Type: wireproto.MsgTypeHistoryEnd}); err != nil {
				return
			}
		case wireproto.MsgTypeResize:
			if err := write(TerminalMessage{Type: wireproto.MsgTypeResizeInfo, Cols: message.Cols, Rows: message.Rows}); err != nil {
				return
			}
		case wireproto.MsgTypeControl:
			if strings.EqualFold(strings.TrimSpace(message.Data), "interrupt") {
				turnID := owner.ActiveTurnID()
				if turnID == "" {
					_ = write(TerminalMessage{Type: wireproto.MsgTypeError, Reason: "no_active_turn"})
					continue
				}
				if err := owner.Interrupt(r.Context(), turnID); err != nil {
					_ = write(TerminalMessage{Type: wireproto.MsgTypeError, Reason: err.Error()})
				}
			}
		case wireproto.MsgTypeStdin:
			if !submitsManagedCodexInput(message) {
				pending.WriteString(message.Data)
				acceptedThrough = message.Offset + int64(len(message.Data))
				_ = write(TerminalMessage{Type: wireproto.MsgTypeStdinAck, Ok: true, AcceptedThrough: acceptedThrough})
				continue
			}
			if text := strings.TrimSpace(pending.String() + message.Data); text != "" {
				if _, err := owner.StartTurn(r.Context(), text); err != nil {
					logTerminalWSFailure(r, sessionID, fmt.Errorf("start managed Codex turn: %w", err))
					_ = write(TerminalMessage{Type: wireproto.MsgTypeStdinAck, Reason: err.Error(), AcceptedThrough: acceptedThrough})
					continue
				}
			}
			pending.Reset()
			acceptedThrough = message.Offset + int64(len(message.Data))
			_ = write(TerminalMessage{Type: wireproto.MsgTypeStdinAck, Ok: true, AcceptedThrough: acceptedThrough})
		}
	}
}

func submitsManagedCodexInput(message TerminalMessage) bool {
	// The Messages composer stages bulk text verbatim, then sends Enter on
	// the typing lane. Terminal Enter is CR. Older untagged clients use LF.
	switch message.Intent {
	case wireproto.StdinIntentBulkText:
		return false
	case "":
		return strings.Contains(message.Data, "\n") || strings.HasSuffix(message.Data, "\r")
	default:
		return strings.HasSuffix(message.Data, "\r") || strings.HasSuffix(message.Data, "\n")
	}
}
