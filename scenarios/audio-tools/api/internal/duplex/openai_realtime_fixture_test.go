package duplex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"audio-tools/internal/session"
	"github.com/gorilla/websocket"
)

const (
	realtimeFixtureProvider        = "openai-realtime-duplex-fixture"
	realtimeFixtureModel           = "gpt-realtime-2.1-mini"
	realtimeFixtureConsent         = "audio-tools-openai-realtime-2-1-mini"
	realtimeFixtureCap             = 250
	realtimeFixtureContextDeadline = 2 * time.Second
)

type realtimeFixtureEvent struct {
	Type         string  `json:"type"`
	EventID      string  `json:"event_id"`
	ResponseID   string  `json:"response_id"`
	ItemID       string  `json:"item_id"`
	ContentIndex *int32  `json:"content_index"`
	AudioEndMs   *uint32 `json:"audio_end_ms"`
	Delta        string  `json:"delta"`
	Error        *struct {
		EventID string `json:"event_id"`
	} `json:"error"`
	Item     *realtimeFixtureItem `json:"item"`
	Response struct {
		ID, Status string
		Usage      json.RawMessage
	} `json:"response"`
}

type realtimeFixtureItem struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Status    string `json:"status"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type realtimeFixtureCall struct {
	ResponseID string
	Item       realtimeFixtureItem
}

// realtimeFixtureAdapter qualifies the Realtime wire separately from GPT-Live.
// This test-only adapter has no supplier credential or authoritative terminal
// usage receipt. Its upstream is confined to an explicit loopback WebSocket.
type realtimeFixtureAdapter struct {
	endpoint      string
	call          chan<- realtimeFixtureCall
	usage         chan<- json.RawMessage
	playback      bool
	cancel        bool
	contextCutoff bool
}

func (p realtimeFixtureAdapter) validateSessionBudget(req Request) error {
	if req.ProviderID != realtimeFixtureProvider || req.Model != realtimeFixtureModel {
		return ErrProviderUnavailable
	}
	if req.BudgetMicros != realtimeFixtureCap {
		return errors.New("unexpected isolated Realtime hold")
	}
	return nil
}

func (p realtimeFixtureAdapter) Open(ctx context.Context, req Request, sink Sink) (Connection, error) {
	if err := p.validateSessionBudget(req); err != nil {
		return nil, err
	}
	target, err := url.Parse(p.endpoint)
	if err != nil || target.Scheme != "ws" || target.User != nil || target.Port() == "" ||
		!net.ParseIP(target.Hostname()).IsLoopback() || target.Path != "/v1/realtime" ||
		target.RawQuery != "model="+realtimeFixtureModel {
		return nil, errors.New("isolated Realtime upstream must be a pinned loopback endpoint")
	}
	dialer := websocket.Dialer{HandshakeTimeout: time.Second}
	ws, _, err := dialer.DialContext(ctx, target.String(), nil)
	if err != nil {
		return nil, err
	}
	conn := &realtimeFixtureConnection{ws: ws, sink: sink, call: p.call, usage: p.usage, done: make(chan struct{}), playback: p.playback, cancel: p.cancel, contextCutoff: p.contextCutoff}
	ws.SetReadLimit(64 * 1024)
	_ = ws.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := conn.expect("session.created"); err != nil {
		_ = ws.Close()
		return nil, err
	}
	format := map[string]any{"type": "audio/pcm", "rate": 24000}
	if err := conn.write(map[string]any{"type": "session.update", "session": map[string]any{
		"type": "realtime", "output_modalities": []string{"audio"},
		"audio": map[string]any{
			"input":  map[string]any{"format": format, "turn_detection": nil},
			"output": map[string]any{"format": format, "voice": "marin"},
		},
		"tools": []any{}, "tool_choice": "none",
	}}); err != nil {
		_ = ws.Close()
		return nil, err
	}
	if err := conn.expect("session.updated"); err != nil {
		_ = ws.Close()
		return nil, err
	}
	_ = ws.SetReadDeadline(time.Time{})
	go conn.read(ctx)
	return conn, nil
}

type realtimeFixtureConnection struct {
	ws                                                     *websocket.Conn
	sink                                                   Sink
	call                                                   chan<- realtimeFixtureCall
	usage                                                  chan<- json.RawMessage
	done                                                   chan struct{}
	writeMu                                                sync.Mutex
	sent                                                   bool
	playback                                               bool
	cancel                                                 bool
	contextCutoff                                          bool
	contextResponse, contextItem                           string
	contextSamples                                         uint64
	contextAmbiguous, contextInterrupted, contextConfirmed bool
	pendingCutoff                                          *PlaybackCutoff
	contextTimer                                           *time.Timer
	contextTerminal                                        bool
	contextFailure                                         string
	cancelable                                             string
	cancelEvents                                           map[string]string
	committed                                              int
	pendingPCM                                             int
	completed                                              atomic.Int32
}

func (c *realtimeFixtureConnection) SupportsResponseScopedPlayback() bool { return c.playback }
func (c *realtimeFixtureConnection) SupportsResponseCancellation() bool {
	return c.playback && c.cancel && !c.contextCutoff
}
func (c *realtimeFixtureConnection) SupportsResponseContextInterruption() bool {
	return c.playback && c.cancel && c.contextCutoff
}

func (c *realtimeFixtureConnection) expect(eventType string) error {
	var event realtimeFixtureEvent
	if err := c.ws.ReadJSON(&event); err != nil {
		return err
	}
	if event.Type != eventType {
		return fmt.Errorf("isolated Realtime expected %s", eventType)
	}
	return nil
}

func (c *realtimeFixtureConnection) write(event map[string]any) error {
	_ = c.ws.SetWriteDeadline(time.Now().Add(time.Second))
	return c.ws.WriteJSON(event)
}

func (c *realtimeFixtureConnection) SendAudio(ctx context.Context, frame session.AudioFrame) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.playback {
		if frame.Format != "pcm_s16le" || frame.SampleRate != 24000 || len(frame.Bytes) == 0 || len(frame.Bytes) > 12000 || len(frame.Bytes)%2 != 0 {
			return errors.New("invalid isolated Realtime capture frame")
		}
		if err := c.write(map[string]any{"type": "input_audio_buffer.append", "audio": base64.StdEncoding.EncodeToString(frame.Bytes)}); err != nil {
			return err
		}
		c.pendingPCM += len(frame.Bytes)
		if c.committed == 2 || int(c.completed.Load()) != c.committed || c.pendingPCM < 4800 {
			return nil
		}
		if c.contextCutoff && c.committed > 0 && (!c.contextConfirmed || c.contextAmbiguous) {
			return nil
		}
		c.pendingPCM = 0
		c.committed++
		if err := c.write(map[string]any{"type": "input_audio_buffer.commit"}); err != nil {
			return err
		}
		return c.write(map[string]any{"type": "response.create", "response": map[string]any{"max_output_tokens": 128}})
	}
	if c.sent || frame.Format != "pcm_s16le" || frame.SampleRate != 24000 ||
		len(frame.Bytes) < 4800 || len(frame.Bytes) > 12000 || len(frame.Bytes)%2 != 0 {
		return errors.New("isolated Realtime requires one bounded PCM input")
	}
	c.sent = true
	for _, event := range []map[string]any{
		{"type": "input_audio_buffer.append", "audio": base64.StdEncoding.EncodeToString(frame.Bytes)},
		{"type": "input_audio_buffer.commit"},
		{"type": "response.create", "response": map[string]any{"max_output_tokens": 128}},
	} {
		if err := c.write(event); err != nil {
			return err
		}
	}
	return nil
}

func (*realtimeFixtureConnection) SendText(context.Context, string) error {
	return ErrTextInputUnsupported
}

func (*realtimeFixtureConnection) Cancel(context.Context, session.BargeInReason, string) error {
	return errors.New("isolated Realtime fixture has no interruption control")
}

func (c *realtimeFixtureConnection) CancelResponse(ctx context.Context, id string) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !c.SupportsResponseCancellation() {
		return errors.New("isolated Realtime response cancellation unavailable")
	}
	return c.cancelCurrentResponse(id)
}

// cancelCurrentResponse is called with writeMu held.
func (c *realtimeFixtureConnection) cancelCurrentResponse(id string) error {
	if id == "" || id != c.cancelable {
		return nil
	}
	c.cancelable = ""
	eventID := "cancel_" + id
	if c.cancelEvents == nil {
		c.cancelEvents = make(map[string]string, 2)
	}
	c.cancelEvents[eventID] = id
	return c.write(map[string]any{"type": "response.cancel", "event_id": eventID, "response_id": id})
}

func (c *realtimeFixtureConnection) InterruptResponse(ctx context.Context, id string, cutoff *PlaybackCutoff) error {
	c.writeMu.Lock()
	var failure *session.AudioResponse
	defer func() {
		c.writeMu.Unlock()
		c.emitContextFailure(failure)
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !c.SupportsResponseContextInterruption() {
		return errors.New("isolated Realtime context interruption unavailable")
	}
	if id == "" || id != c.contextResponse || c.contextInterrupted {
		return nil
	}
	if cutoff != nil && (c.contextAmbiguous || cutoff.ContentIndex != 0 || cutoff.ItemID == "" ||
		cutoff.ItemID != c.contextItem || uint64(cutoff.AudioEndMs)*24 > c.contextSamples) {
		cutoff = nil
	}
	c.contextInterrupted = true
	if err := c.cancelCurrentResponse(id); err != nil {
		return err
	}
	c.contextTimer = time.AfterFunc(realtimeFixtureContextDeadline, func() {
		c.writeMu.Lock()
		var outcome *session.AudioResponse
		if c.contextResponse == id {
			outcome = c.finishContext(true)
		}
		c.writeMu.Unlock()
		c.emitContextFailure(outcome)
	})
	if cutoff == nil {
		c.contextFailure = "unavailable"
		failure = c.finishContext(false)
		return nil
	}
	c.pendingCutoff = cutoff
	return c.write(map[string]any{"type": "conversation.item.truncate", "event_id": "truncate_" + id,
		"item_id": cutoff.ItemID, "content_index": cutoff.ContentIndex, "audio_end_ms": cutoff.AudioEndMs})
}

// finishContext is called with writeMu held. A failed interruption cannot
// reopen its conversation even if an acknowledgment arrives later.
func (c *realtimeFixtureConnection) finishContext(timedOut bool) *session.AudioResponse {
	if c.contextTimer == nil {
		return nil
	}
	if c.contextAmbiguous && c.contextFailure == "" {
		c.contextFailure = "unavailable"
	}
	if !timedOut && (!c.contextTerminal || !c.contextConfirmed && c.contextFailure == "") {
		return nil
	}
	c.contextTimer.Stop()
	c.contextTimer = nil
	if c.contextTerminal && c.contextConfirmed && c.contextFailure == "" {
		return nil
	}
	if c.contextFailure == "" {
		c.contextFailure = "timed_out"
	}
	c.contextConfirmed, c.pendingCutoff = false, nil
	return &session.AudioResponse{ResponseID: c.contextResponse, Status: c.contextFailure}
}

func (c *realtimeFixtureConnection) emitContextFailure(failure *session.AudioResponse) {
	if failure != nil {
		c.sink.Emit(Event{Value: session.SessionEvent{
			Type: session.EventAudioResponseContextUnconfirmed, AudioResponseContextUnconfirmed: failure,
		}})
	}
}

func (c *realtimeFixtureConnection) takeCancelFailure(event realtimeFixtureEvent) string {
	if event.Error == nil {
		return ""
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	id := c.cancelEvents[event.Error.EventID]
	delete(c.cancelEvents, event.Error.EventID)
	return id
}

func (c *realtimeFixtureConnection) Close() error {
	c.writeMu.Lock()
	if c.contextTimer != nil {
		c.contextTimer.Stop()
		c.contextTimer = nil
	}
	c.writeMu.Unlock()
	err := c.ws.Close()
	<-c.done
	return err
}

func (c *realtimeFixtureConnection) read(ctx context.Context) {
	defer close(c.done)
	var activeResponse string
	var responseDone bool
	var seen *realtimeFixtureCall
	var responses []string
	for {
		var event realtimeFixtureEvent
		if err := c.ws.ReadJSON(&event); err != nil {
			if ctx.Err() == nil {
				c.sink.Emit(Event{Err: errors.New("isolated Realtime upstream closed")})
			}
			return
		}
		switch event.Type {
		case "response.created":
			if c.playback && responseDone && len(responses) == 1 && responses[0] != event.Response.ID {
				activeResponse, responseDone, seen = "", false, nil
			}
			if activeResponse != "" || !validDelegationID(event.Response.ID) {
				c.sink.Emit(Event{Err: errors.New("unexpected Realtime response identity")})
				return
			}
			activeResponse = event.Response.ID
			if c.playback {
				c.writeMu.Lock()
				c.cancelable = activeResponse
				c.contextResponse, c.contextItem, c.contextSamples = activeResponse, "", 0
				c.contextAmbiguous, c.contextInterrupted, c.contextConfirmed, c.pendingCutoff = false, false, false, nil
				c.contextTerminal, c.contextFailure = false, ""
				c.writeMu.Unlock()
				responses = append(responses, activeResponse)
				c.sink.Emit(Event{Value: session.SessionEvent{
					EventID: event.EventID, Type: session.EventAudioResponseStarted,
					AudioResponseStarted: &session.AudioResponse{ResponseID: activeResponse},
				}})
			}
		case "response.output_audio.delta":
			if !c.playback {
				continue
			}
			known := false
			for _, id := range responses {
				known = known || id == event.ResponseID
			}
			pcm, err := base64.StdEncoding.DecodeString(event.Delta)
			if !known || !validDelegationID(event.ItemID) || err != nil || len(pcm) == 0 || len(pcm)%2 != 0 || len(pcm) > 48000 {
				c.sink.Emit(Event{Err: errors.New("invalid Realtime audio output identity or PCM")})
				return
			}
			if c.contextCutoff && event.ResponseID == activeResponse && !responseDone {
				c.writeMu.Lock()
				if c.contextItem == "" {
					c.contextItem = event.ItemID
				}
				c.contextAmbiguous = c.contextAmbiguous || c.contextItem != event.ItemID || event.ContentIndex == nil || *event.ContentIndex != 0
				c.contextSamples += uint64(len(pcm) / 2)
				c.writeMu.Unlock()
			}
			c.sink.Emit(Event{Value: session.SessionEvent{
				EventID: event.EventID, Type: session.EventAudioOutput,
				AudioOutput: &session.AudioFrame{Bytes: pcm, Format: "pcm_s16le", SampleRate: 24000, ResponseID: event.ResponseID,
					ItemID: event.ItemID, ContentIndex: event.ContentIndex},
			}})
		case "conversation.item.truncated":
			c.writeMu.Lock()
			if cutoff := c.pendingCutoff; cutoff != nil && event.ItemID == cutoff.ItemID && event.ContentIndex != nil &&
				*event.ContentIndex == cutoff.ContentIndex && event.AudioEndMs != nil && *event.AudioEndMs == cutoff.AudioEndMs {
				c.contextConfirmed, c.pendingCutoff = true, nil
			}
			failure := c.finishContext(false)
			c.writeMu.Unlock()
			c.emitContextFailure(failure)
		case "response.output_item.done":
			if responseDone || event.Item == nil || event.Item.Type != "function_call" || event.Item.Status != "completed" {
				continue
			}
			call, ok := parseRealtimeFixtureCall(event, activeResponse)
			if !ok || (seen != nil && *seen != call) {
				c.sink.Emit(Event{Err: errors.New("invalid typed Realtime function request")})
				return
			}
			if seen != nil {
				continue
			}
			seen = &call
			select {
			case c.call <- call:
			case <-ctx.Done():
				return
			}
			// The fixture has no approved binding. Use the same browser event as
			// GPT-Live and keep all supplier-supplied arguments inside the adapter.
			c.sink.Emit(Event{Value: session.SessionEvent{
				Type: session.EventTool, Tool: &session.ToolEvent{Name: handoffUnavailable, PayloadJSON: "{}"},
			}})
		case "response.done":
			if responseDone || activeResponse == "" || event.Response.ID != activeResponse {
				c.sink.Emit(Event{Err: errors.New("unexpected Realtime response completion")})
				return
			}
			responseDone = true
			if c.playback {
				c.writeMu.Lock()
				c.cancelable = ""
				if event.Response.Status == "cancelled" {
					delete(c.cancelEvents, "cancel_"+activeResponse)
				}
				c.writeMu.Unlock()
				c.sink.Emit(Event{Value: session.SessionEvent{
					EventID: event.EventID, Type: session.EventAudioResponseFinished,
					AudioResponseFinished: &session.AudioResponse{ResponseID: activeResponse, Status: event.Response.Status},
				}})
			}
			if event.Response.Status == "completed" || (c.cancel && event.Response.Status == "cancelled") {
				// This response usage is not a terminal session receipt.
				select {
				case c.usage <- event.Response.Usage:
				case <-ctx.Done():
					return
				}
			}
			c.writeMu.Lock()
			c.contextTerminal = true
			failure := c.finishContext(false)
			c.completed.Add(1)
			c.writeMu.Unlock()
			c.emitContextFailure(failure)
		case "error":
			c.writeMu.Lock()
			if c.pendingCutoff != nil && event.Error != nil && event.Error.EventID == "truncate_"+c.contextResponse {
				c.pendingCutoff, c.contextFailure = nil, "rejected"
				failure := c.finishContext(false)
				c.writeMu.Unlock()
				c.emitContextFailure(failure)
				continue
			}
			c.writeMu.Unlock()
			if id := c.takeCancelFailure(event); id != "" {
				c.sink.Emit(Event{Value: session.SessionEvent{
					EventID: event.EventID, Type: session.EventAudioResponseCancelFailed,
					AudioResponseCancelFailed: &session.AudioResponse{ResponseID: id},
				}})
				continue
			}
			c.sink.Emit(Event{Err: errors.New("isolated Realtime supplier rejected the request")})
			return
		}
	}
}

func parseRealtimeFixtureCall(event realtimeFixtureEvent, responseID string) (realtimeFixtureCall, bool) {
	item := event.Item
	if responseID == "" || event.ResponseID != responseID ||
		len(item.ID) > 32 || !validDelegationID(item.ID) ||
		len(item.CallID) > 32 || len(item.Name) > 64 ||
		!validDelegationID(item.CallID) || !validDelegationID(item.Name) ||
		len(item.Arguments) > 4096 || !strings.HasPrefix(strings.TrimSpace(item.Arguments), "{") ||
		!json.Valid([]byte(item.Arguments)) {
		return realtimeFixtureCall{}, false
	}
	return realtimeFixtureCall{ResponseID: responseID, Item: *item}, true
}
