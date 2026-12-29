package duplex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"audio-tools/internal/session"
)

// RealtimeShape names the vendor wire dialect translated by the one hosted
// realtime adapter. OpenAI Realtime is the native shape; Gemini Live shares
// the same normalized events and is selectable as a separate ceiling route.
type RealtimeShape string

const (
	ShapeOpenAIRealtime RealtimeShape = "openai-realtime"
	ShapeGeminiLive     RealtimeShape = "gemini-live"
)

const (
	realtimeMaxMessage      = 4 << 20
	realtimeIOTimeout       = 10 * time.Second
	realtimeHandshake       = 15 * time.Second
	realtimeOpenAIURL       = "wss://api.openai.com/v1/realtime"
	realtimeGeminiURL       = "wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent"
	realtimeGeminiAudioRate = 24000
	realtimeOpenAIAudioRate = 24000
)

// KeySource resolves a provider credential from the approved credential
// authority. It never reads environment variables or stores keys itself.
type KeySource interface {
	Key(ctx context.Context) (string, error)
}

type KeySourceFunc func(ctx context.Context) (string, error)

func (f KeySourceFunc) Key(ctx context.Context) (string, error) { return f(ctx) }

// RealtimePricing prices an elapsed hosted session for wallet settlement.
type RealtimePricing struct {
	ActiveMicrosPerMinute  uint64 `json:"active_micros_per_minute"`
	StandbyMicrosPerMinute uint64 `json:"standby_micros_per_minute"`
}

// RealtimeAdapter is the single hosted adapter for the OpenAI-realtime shape
// and the Gemini Live ceiling route. It owns no consent, capacity or wallet
// logic: admission runs before Open and settlement reads Usage() on Close.
type RealtimeAdapter struct {
	ProviderID       string
	Model            string
	Shape            RealtimeShape
	URL              string
	Keys             KeySource
	Pricing          *RealtimePricing
	Dialer           *websocket.Dialer
	Clock            func() time.Time
	Reconnect        bool
	MaxReconnects    int
	ReconnectBackoff time.Duration
	QueryKeyParam    string  // Gemini Live authenticates with ?key=
	VoiceFloorDB     float64 // voiced frame floor for latency timestamps; 0 uses -34 dBFS
	// SessionCapSeconds, when positive, bounds a hosted session from budget
	// pricing so a wallet hold cannot be outrun. Zero leaves admission as the
	// only ceiling (the route's BudgetMicros remains the reservation bound).
	SessionCapSeconds float64
}

func NewOpenAIRealtimeAdapter(providerID, model string, keys KeySource) *RealtimeAdapter {
	return &RealtimeAdapter{
		ProviderID: providerID, Model: model, Shape: ShapeOpenAIRealtime, URL: realtimeOpenAIURL,
		Keys: keys, Clock: time.Now, Reconnect: true, MaxReconnects: 2, ReconnectBackoff: 50 * time.Millisecond,
	}
}

func NewGeminiLiveAdapter(providerID, model string, keys KeySource) *RealtimeAdapter {
	return &RealtimeAdapter{
		ProviderID: providerID, Model: model, Shape: ShapeGeminiLive, URL: realtimeGeminiURL,
		Keys: keys, Clock: time.Now, Reconnect: true, MaxReconnects: 2, ReconnectBackoff: 50 * time.Millisecond,
		QueryKeyParam: "key",
	}
}

func (a *RealtimeAdapter) clock() time.Time {
	if a.Clock != nil {
		return a.Clock()
	}
	return time.Now()
}

func (a *RealtimeAdapter) voiceFloorDB() float64 {
	if a != nil && a.VoiceFloorDB != 0 {
		return a.VoiceFloorDB
	}
	return -34
}

func (a *RealtimeAdapter) Open(ctx context.Context, request Request, sink Sink) (Connection, error) {
	if ctx == nil || sink == nil || a == nil || a.Keys == nil {
		return nil, errors.New("audio-tools/duplex: invalid realtime provider configuration")
	}
	if a.Shape != ShapeOpenAIRealtime && a.Shape != ShapeGeminiLive {
		return nil, fmt.Errorf("audio-tools/duplex: unsupported realtime shape %q", a.Shape)
	}
	key, err := a.Keys.Key(ctx)
	if err != nil || strings.TrimSpace(key) == "" {
		return nil, errors.New("audio-tools/duplex: hosted realtime credential is unavailable")
	}
	model := strings.TrimSpace(request.Model)
	if model == "" {
		model = a.Model
	}
	conn := &realtimeConn{
		adapter: a, request: request, sink: sink, model: model, apiKey: key,
		done: make(chan struct{}), activeResponses: make(map[string]struct{}),
		startedAt: a.clock().UTC(),
	}
	conn.ctx, conn.cancel = context.WithCancel(context.Background())
	if err := conn.dialAndHandshake(ctx); err != nil {
		conn.cancel()
		return nil, err
	}
	go conn.readLoop()
	if a.SessionCapSeconds > 0 {
		go conn.enforceSpendCap(time.Duration(a.SessionCapSeconds * float64(time.Second)))
	}
	return conn, nil
}

// enforceSpendCap bounds a hosted session to its reserved budget window. When
// the cap elapses the provider socket is closed and an error is propagated so
// the coordinator closes the session and settles or conservatively retains the
// wallet hold. No further provider audio can be billed after the cap.
func (c *realtimeConn) enforceSpendCap(cap time.Duration) {
	timer := time.NewTimer(cap)
	defer timer.Stop()
	select {
	case <-c.ctx.Done():
		return
	case <-timer.C:
	}
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	// The coordinator owns session teardown: emitting an error closes the
	// handle synchronously, which closes this provider and settles or retains
	// the wallet hold with the terminal usage computed exactly once.
	c.sink.Emit(Event{Err: errors.New("audio-tools/duplex: hosted session spend cap reached")})
}

type realtimeConn struct {
	adapter *RealtimeAdapter
	request Request
	sink    Sink
	model   string
	apiKey  string
	ctx     context.Context
	cancel  context.CancelFunc

	writeMu sync.Mutex

	mu                sync.Mutex
	ws                *websocket.Conn
	closing           bool
	done              chan struct{}
	activeResponses   map[string]struct{}
	activeResponse    string
	lastVoicedAt      time.Time
	speechOnsetAt     time.Time
	responseStarted   bool
	responseText      strings.Builder
	audioSeq          uint64
	interrupted       bool
	reconnects        int
	history           []replayItem
	pendingTranscript strings.Builder
	startedAt         time.Time
	endedAt           time.Time
	usage             ProviderUsage
}

type replayItem struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

func (c *realtimeConn) dialAndHandshake(ctx context.Context) error {
	target := c.adapter.URL
	if target == "" {
		if c.adapter.Shape == ShapeGeminiLive {
			target = realtimeGeminiURL
		} else {
			target = realtimeOpenAIURL
		}
	}
	header := http.Header{}
	switch c.adapter.Shape {
	case ShapeOpenAIRealtime:
		// OpenAI Realtime takes the model as a query parameter; merged with
		// an already-present query when a gateway endpoint is configured.
		u, err := url.Parse(target)
		if err != nil {
			return errors.New("audio-tools/duplex: invalid realtime URL")
		}
		q := u.Query()
		if q.Get("model") == "" && c.model != "" {
			q.Set("model", c.model)
		}
		u.RawQuery = q.Encode()
		target = u.String()
		header.Set("Authorization", "Bearer "+c.apiKey)
	case ShapeGeminiLive:
		u, err := url.Parse(target)
		if err != nil {
			return errors.New("audio-tools/duplex: invalid realtime URL")
		}
		param := c.adapter.QueryKeyParam
		if param == "" {
			param = "key"
		}
		q := u.Query()
		q.Set(param, c.apiKey)
		u.RawQuery = q.Encode()
		target = u.String()
	}
	dialer := c.adapter.Dialer
	if dialer == nil {
		dialer = websocket.DefaultDialer
	}
	dialCtx, cancel := context.WithTimeout(ctx, realtimeHandshake)
	defer cancel()
	ws, resp, err := dialer.DialContext(dialCtx, target, header)
	if err != nil {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return errors.New("audio-tools/duplex: hosted realtime WebSocket connection failed")
	}
	ws.SetReadLimit(realtimeMaxMessage)
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		_ = ws.Close()
		return ErrSessionClosed
	}
	old := c.ws
	c.ws = ws
	c.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	_ = ws.SetReadDeadline(time.Now().Add(realtimeHandshake))
	if err := c.handshake(ws); err != nil {
		_ = ws.Close()
		return err
	}
	_ = ws.SetReadDeadline(time.Time{})
	return nil
}

func (c *realtimeConn) handshake(ws *websocket.Conn) error {
	switch c.adapter.Shape {
	case ShapeOpenAIRealtime:
		if err := c.writeJSON(map[string]any{
			"type": "session.update",
			"session": map[string]any{
				"modalities":                []string{"audio", "text"},
				"instructions":              c.request.Instructions,
				"voice":                     defaultVoice(c.request.Voice),
				"input_audio_format":        "pcm16",
				"output_audio_format":       "pcm16",
				"input_audio_transcription": map[string]any{"model": "whisper-1"},
				"turn_detection": map[string]any{
					"type": "server_vad", "threshold": 0.5, "prefix_padding_ms": 300, "silence_duration_ms": 500,
				},
			},
		}); err != nil {
			return errors.New("audio-tools/duplex: realtime session update failed")
		}
		for {
			event, err := c.readEvent(ws)
			if err != nil {
				return errors.New("audio-tools/duplex: realtime startup handshake failed")
			}
			if event.Type == "session.updated" || event.Type == "session.created" {
				if event.Type == "session.updated" {
					break
				}
				continue
			}
			if event.Type == "error" {
				return errors.New("audio-tools/duplex: realtime session rejected")
			}
		}
		// Replay retained context after a reconnect so the conversation thread
		// survives a dropped socket.
		for _, item := range c.snapshotHistory() {
			_ = c.writeJSON(map[string]any{
				"type": "conversation.item.create",
				"item": map[string]any{
					"type": "message", "role": item.Role,
					"content": []map[string]any{{"type": "input_text", "text": item.Text}},
				},
			})
		}
	case ShapeGeminiLive:
		setup := map[string]any{
			"setup": map[string]any{
				"model": "models/" + c.model,
				"generationConfig": map[string]any{
					"responseModalities":       []string{"AUDIO"},
					"inputAudioTranscription":  map[string]any{},
					"outputAudioTranscription": map[string]any{},
					"speechConfig": map[string]any{"voiceConfig": map[string]any{
						"prebuiltVoiceConfig": map[string]any{"voiceName": defaultVoice(c.request.Voice)},
					}},
				},
				"systemInstruction": map[string]any{"parts": []map[string]any{{"text": c.request.Instructions}}},
			},
		}
		if err := c.writeJSON(setup); err != nil {
			return errors.New("audio-tools/duplex: gemini setup failed")
		}
		for {
			event, err := c.readEvent(ws)
			if err != nil {
				return errors.New("audio-tools/duplex: gemini startup handshake failed")
			}
			if event.SetupComplete != nil {
				break
			}
			if event.Error != nil {
				return errors.New("audio-tools/duplex: gemini setup rejected")
			}
		}
	}
	return nil
}

func defaultVoice(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "marin"
	}
	return v
}

func (c *realtimeConn) snapshotHistory() []replayItem {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]replayItem(nil), c.history...)
}

// Snapshot the socket under the same lock as Close and reconnect. Keep
// blocking I/O outside it so shutdown can interrupt a pending read or write.
func (c *realtimeConn) socket() *websocket.Conn {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ws
}

func (c *realtimeConn) writeJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	ws := c.socket()
	if ws == nil {
		return errors.New("audio-tools/duplex: realtime socket is closed")
	}
	_ = ws.SetWriteDeadline(time.Now().Add(realtimeIOTimeout))
	return ws.WriteMessage(websocket.TextMessage, data)
}

func (c *realtimeConn) readEvent(ws *websocket.Conn) (realtimeEvent, error) {
	var event realtimeEvent
	_, data, err := ws.ReadMessage()
	if err != nil {
		return event, err
	}
	if len(data) > realtimeMaxMessage {
		return event, errors.New("audio-tools/duplex: realtime message too large")
	}
	if err := json.Unmarshal(data, &event); err != nil {
		return event, err
	}
	return event, nil
}

type realtimeEvent struct {
	Type       string `json:"type"`
	EventID    string `json:"event_id"`
	ResponseID string `json:"response_id"`
	Transcript string `json:"transcript"`
	Delta      string `json:"delta"`
	Audio      string `json:"audio"`
	Text       string `json:"text"`
	Error      *struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"error"`
	Response *struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Usage  *struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
			TotalTokens  int `json:"total_tokens"`
		} `json:"usage"`
	} `json:"response"`
	// Gemini Live shape.
	SetupComplete *struct{} `json:"setupComplete"`
	ServerContent *struct {
		ModelTurn *struct {
			Parts []struct {
				InlineData *struct {
					MimeType string `json:"mimeType"`
					Data     string `json:"data"`
				} `json:"inlineData"`
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"modelTurn"`
		TurnComplete       bool `json:"turnComplete"`
		Interrupted        bool `json:"interrupted"`
		InputTranscription *struct {
			Text     string `json:"text"`
			Finished bool   `json:"finished"`
		} `json:"inputTranscription"`
		OutputTranscription *struct {
			Text string `json:"text"`
		} `json:"outputTranscription"`
	} `json:"serverContent"`
	GoAway *struct {
		TimeLeft string `json:"timeLeft"`
	} `json:"goAway"`
}

func (c *realtimeConn) readLoop() {
	defer close(c.done)
	for {
		ws := c.socket()
		if ws == nil {
			return
		}
		event, err := c.readEvent(ws)
		if err != nil {
			c.mu.Lock()
			closing := c.closing
			c.mu.Unlock()
			if closing {
				return
			}
			if !c.reconnect(err) {
				c.emitError(err)
				return
			}
			continue
		}
		c.handleEvent(event)
	}
}

func (c *realtimeConn) reconnect(cause error) bool {
	c.mu.Lock()
	closing := c.closing
	attempts := c.reconnects
	c.mu.Unlock()
	if closing || !c.adapter.Reconnect || attempts >= c.adapter.MaxReconnects {
		return false
	}
	backoff := c.adapter.ReconnectBackoff
	if backoff <= 0 {
		backoff = 50 * time.Millisecond
	}
	for attempt := attempts; attempt < c.adapter.MaxReconnects; attempt++ {
		c.mu.Lock()
		c.reconnects++
		attemptNo := c.reconnects
		c.mu.Unlock()
		c.emitProviderNotice(fmt.Sprintf("transport reconnect attempt %d/%d", attemptNo, c.adapter.MaxReconnects))
		select {
		case <-time.After(backoff):
		case <-c.ctx.Done():
			return false
		}
		ctx, cancel := context.WithTimeout(c.ctx, realtimeHandshake+realtimeIOTimeout)
		err := c.dialAndHandshake(ctx)
		cancel()
		if err == nil {
			return true
		}
		cause = err
	}
	_ = cause
	return false
}

func (c *realtimeConn) emitProviderNotice(message string) {
	c.sink.Emit(Event{Value: session.SessionEvent{
		EventID: uuid.NewString(), EmittedAt: c.adapter.clock().UTC(),
		Type: session.EventProviderError, ProviderError: &session.ProviderError{Message: message},
	}})
}

func (c *realtimeConn) emitError(err error) {
	c.sink.Emit(Event{Err: err})
}

func (c *realtimeConn) emit(kind session.EventType, evt session.SessionEvent) {
	evt.EventID = uuid.NewString()
	evt.Type = kind
	evt.EmittedAt = c.adapter.clock().UTC()
	if evt.SessionID == "" {
		evt.SessionID = c.adapter.ProviderID
	}
	c.sink.Emit(Event{Value: evt})
}

func (c *realtimeConn) handleEvent(event realtimeEvent) {
	if c.adapter.Shape == ShapeOpenAIRealtime {
		c.handleOpenAI(event)
	} else {
		c.handleGemini(event)
	}
}

func (c *realtimeConn) handleOpenAI(event realtimeEvent) {
	switch event.Type {
	case "input_audio_buffer.speech_started":
		c.mu.Lock()
		onset := c.speechOnsetAt
		if onset.IsZero() {
			onset = c.adapter.clock().UTC()
		}
		lastVoice := c.lastVoicedAt
		playing := c.responseStarted
		c.mu.Unlock()
		c.emit(session.EventVAD, session.SessionEvent{VAD: &session.VADEvent{State: session.VADSpeechStart, SpeechStartAt: onset, LastVoiceAt: lastVoice}})
		if playing {
			if b, ok := c.sink.(BargeInSink); ok {
				b.RequestBargeIn(session.BargeInVAD)
			}
		}
	case "input_audio_buffer.speech_stopped":
		c.mu.Lock()
		onset := c.speechOnsetAt
		lastVoice := c.lastVoicedAt
		c.mu.Unlock()
		c.emit(session.EventVAD, session.SessionEvent{VAD: &session.VADEvent{State: session.VADSpeechEnd, SpeechStartAt: onset, LastVoiceAt: lastVoice}})
		c.mu.Lock()
		c.speechOnsetAt = time.Time{}
		c.mu.Unlock()
	case "conversation.item.input_audio_transcription.completed":
		text := strings.TrimSpace(event.Transcript)
		if text != "" {
			c.emit(session.EventTranscriptFinal, session.SessionEvent{TranscriptFinal: &session.TranscriptFinal{Text: text}})
			c.mu.Lock()
			c.pendingTranscript.Reset()
			c.history = append(c.history, replayItem{Role: "user", Text: text})
			c.mu.Unlock()
		}
	case "response.created":
		if event.Response != nil {
			c.mu.Lock()
			c.activeResponse = event.Response.ID
			c.responseStarted = false
			c.responseText.Reset()
			c.interrupted = false
			c.activeResponses[event.Response.ID] = struct{}{}
			c.mu.Unlock()
		}
	case "response.audio_transcript.delta", "response.output_text.delta":
		if event.Delta != "" {
			c.mu.Lock()
			c.responseText.WriteString(event.Delta)
			c.mu.Unlock()
			c.emit(session.EventAssistantDelta, session.SessionEvent{AssistantDelta: &session.AssistantDelta{Text: event.Delta}})
		}
	case "response.audio.delta":
		c.handleAudioDelta(event.ResponseID, event.Audio, realtimeOpenAIAudioRate)
	case "response.done":
		c.finishResponse(event)
	case "error":
		message := "realtime provider error"
		if event.Error != nil && event.Error.Message != "" {
			message = event.Error.Message
		}
		c.emit(session.EventProviderError, session.SessionEvent{ProviderError: &session.ProviderError{Message: message}})
	}
}

func (c *realtimeConn) handleGemini(event realtimeEvent) {
	if event.SetupComplete != nil {
		return
	}
	if event.GoAway != nil {
		c.emit(session.EventProviderError, session.SessionEvent{ProviderError: &session.ProviderError{Message: "gemini session going away"}})
		return
	}
	if event.Error != nil {
		msg := event.Error.Message
		if msg == "" {
			msg = "gemini provider error"
		}
		c.emit(session.EventProviderError, session.SessionEvent{ProviderError: &session.ProviderError{Message: msg}})
		return
	}
	sc := event.ServerContent
	if sc == nil {
		return
	}
	if sc.InputTranscription != nil {
		text := sc.InputTranscription.Text
		if text != "" {
			c.emit(session.EventTranscriptDelta, session.SessionEvent{TranscriptDelta: &session.TranscriptDelta{Text: text}})
			c.mu.Lock()
			c.pendingTranscript.WriteString(text)
			c.mu.Unlock()
		}
		if sc.InputTranscription.Finished || len(text) > 0 {
			c.mu.Lock()
			final := strings.TrimSpace(c.pendingTranscript.String())
			if sc.InputTranscription.Finished {
				c.pendingTranscript.Reset()
			}
			c.mu.Unlock()
			if sc.InputTranscription.Finished && final != "" {
				c.emit(session.EventTranscriptFinal, session.SessionEvent{TranscriptFinal: &session.TranscriptFinal{Text: final}})
				c.mu.Lock()
				c.history = append(c.history, replayItem{Role: "user", Text: final})
				c.mu.Unlock()
			}
		}
	}
	if sc.Interrupted {
		c.mu.Lock()
		c.interrupted = true
		c.responseStarted = false
		c.mu.Unlock()
		if b, ok := c.sink.(BargeInSink); ok {
			b.RequestBargeIn(session.BargeInVAD)
		}
		c.emit(session.EventAudioResponseFinished, session.SessionEvent{AudioResponseFinished: &session.AudioResponse{ResponseID: c.currentResponseID(), Status: "interrupted"}})
		return
	}
	if sc.ModelTurn != nil {
		for _, part := range sc.ModelTurn.Parts {
			if part.InlineData != nil && part.InlineData.Data != "" {
				c.handleAudioDelta("", part.InlineData.Data, realtimeGeminiAudioRate)
			}
			if part.Text != "" {
				c.mu.Lock()
				c.responseText.WriteString(part.Text)
				c.mu.Unlock()
				c.emit(session.EventAssistantDelta, session.SessionEvent{AssistantDelta: &session.AssistantDelta{Text: part.Text}})
			}
		}
	}
	if sc.OutputTranscription != nil && sc.OutputTranscription.Text != "" {
		c.mu.Lock()
		c.responseText.WriteString(sc.OutputTranscription.Text)
		c.mu.Unlock()
		c.emit(session.EventAssistantDelta, session.SessionEvent{AssistantDelta: &session.AssistantDelta{Text: sc.OutputTranscription.Text}})
	}
	if sc.TurnComplete {
		c.finishResponse(realtimeEvent{Response: &struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Usage  *struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
				TotalTokens  int `json:"total_tokens"`
			} `json:"usage"`
		}{ID: c.currentResponseID(), Status: "completed"}})
	}
}

func (c *realtimeConn) currentResponseID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.activeResponse
}

func (c *realtimeConn) handleAudioDelta(responseID, audioBase64 string, sampleRate int) {
	raw, err := base64.StdEncoding.DecodeString(audioBase64)
	if err != nil || len(raw) == 0 {
		return
	}
	c.mu.Lock()
	if c.interrupted {
		c.mu.Unlock()
		return
	}
	if responseID == "" {
		responseID = c.activeResponse
	}
	if responseID == "" {
		responseID = uuid.NewString()
		c.activeResponse = responseID
	}
	first := !c.responseStarted
	c.responseStarted = true
	seq := c.audioSeq
	c.audioSeq++
	c.mu.Unlock()
	if first {
		c.emit(session.EventAudioResponseStarted, session.SessionEvent{AudioResponseStarted: &session.AudioResponse{ResponseID: responseID}})
	}
	c.emit(session.EventAudioOutput, session.SessionEvent{AudioOutput: &session.AudioFrame{
		Bytes: raw, Format: "pcm16", SampleRate: int32(sampleRate), Sequence: seq, IsFinal: false, ResponseID: responseID,
	}})
}

func (c *realtimeConn) finishResponse(event realtimeEvent) {
	c.mu.Lock()
	id := c.activeResponse
	status := "complete"
	if event.Response != nil {
		if event.Response.ID != "" {
			id = event.Response.ID
		}
		if event.Response.Status != "" && event.Response.Status != "completed" {
			status = event.Response.Status
		}
		if event.Response.Usage != nil && (event.Response.Usage.TotalTokens > 0 || event.Response.Usage.InputTokens+event.Response.Usage.OutputTokens > 0) {
			c.usage.Confirmed = true
			c.usage.PromptTokens += event.Response.Usage.InputTokens
			c.usage.CompletionTokens += event.Response.Usage.OutputTokens
			c.usage.ProviderReceiptID = id
		}
	}
	started := c.responseStarted
	text := c.responseText.String()
	if text != "" {
		c.history = append(c.history, replayItem{Role: "assistant", Text: text})
	}
	c.responseText.Reset()
	c.responseStarted = false
	c.activeResponse = ""
	c.interrupted = false
	delete(c.activeResponses, id)
	c.mu.Unlock()
	if started {
		c.emit(session.EventAudioResponseFinished, session.SessionEvent{AudioResponseFinished: &session.AudioResponse{ResponseID: id, Status: status}})
	}
	c.emit(session.EventAssistantFinal, session.SessionEvent{AssistantFinal: &session.AssistantFinal{Text: text, HadAudio: started}})
}

func (c *realtimeConn) SendAudio(ctx context.Context, frame session.AudioFrame) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if len(frame.Bytes) == 0 {
		return nil
	}
	if RMSDBFS(frame.Bytes) >= c.adapter.voiceFloorDB() {
		now := c.adapter.clock().UTC()
		c.mu.Lock()
		if c.speechOnsetAt.IsZero() {
			c.speechOnsetAt = now
		}
		c.lastVoicedAt = now
		c.mu.Unlock()
	}
	// Gemini's input contract is 16 kHz. Browser capture is 24 kHz,
	// which is already the native OpenAI input rate.
	if c.adapter.Shape == ShapeGeminiLive && frame.SampleRate == 24000 {
		frame.Bytes = ResamplePCM16Mono(frame.Bytes, 24000, localSampleRate)
	}
	encoded := base64.StdEncoding.EncodeToString(frame.Bytes)
	switch c.adapter.Shape {
	case ShapeOpenAIRealtime:
		return c.writeJSON(map[string]any{"type": "input_audio_buffer.append", "audio": encoded})
	case ShapeGeminiLive:
		return c.writeJSON(map[string]any{"realtimeInput": map[string]any{"mediaChunks": []map[string]any{{
			"mimeType": "audio/pcm;rate=16000", "data": encoded,
		}}}})
	}
	return errors.New("audio-tools/duplex: unknown realtime shape")
}

func (c *realtimeConn) SendText(ctx context.Context, text string) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if strings.TrimSpace(text) == "" {
		return nil
	}
	c.mu.Lock()
	c.history = append(c.history, replayItem{Role: "user", Text: text})
	c.mu.Unlock()
	switch c.adapter.Shape {
	case ShapeOpenAIRealtime:
		if err := c.writeJSON(map[string]any{
			"type": "conversation.item.create",
			"item": map[string]any{"type": "message", "role": "user", "content": []map[string]any{{"type": "input_text", "text": text}}},
		}); err != nil {
			return err
		}
		return c.writeJSON(map[string]any{"type": "response.create"})
	case ShapeGeminiLive:
		return c.writeJSON(map[string]any{"clientContent": map[string]any{
			"turns": []map[string]any{{"role": "user", "parts": []map[string]any{{"text": text}}}}, "turnComplete": true,
		}})
	}
	return nil
}

func (c *realtimeConn) Cancel(ctx context.Context, reason session.BargeInReason, eventID string) error {
	c.mu.Lock()
	c.interrupted = true
	id := c.activeResponse
	c.mu.Unlock()
	if tl, ok := c.sink.(TimelineSink); ok {
		tl.RecordPlaybackStop(c.adapter.clock().UTC())
	}
	switch c.adapter.Shape {
	case ShapeOpenAIRealtime:
		payload := map[string]any{"type": "response.cancel"}
		if id != "" {
			payload["response_id"] = id
		}
		_ = c.writeJSON(payload)
	case ShapeGeminiLive:
		// Gemini Live interrupts server-side; marking the generation
		// interrupted stops any remaining frames from entering the session.
	}
	return nil
}

func (c *realtimeConn) Close() error {
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		return nil
	}
	c.closing = true
	c.endedAt = c.adapter.clock().UTC()
	ws := c.ws
	c.ws = nil
	c.mu.Unlock()
	c.cancel()
	if ws != nil {
		_ = ws.Close()
	}
	select {
	case <-c.done:
	case <-time.After(2 * time.Second):
	}
	// Close terminal usage is tracked separately from confirmed provider
	// usage; settlement requires provider confirmation.
	c.mu.Lock()
	if c.usage.Confirmed {
		seconds := uint64(c.endedAt.Sub(c.startedAt).Seconds())
		if seconds == 0 {
			seconds = 1
		}
		c.usage.ActiveSeconds = seconds
		c.usage.Model = c.model
		c.usage.Provider = c.adapter.ProviderID
		if c.adapter.Pricing != nil {
			c.usage.CostMicros = c.adapter.Pricing.ActiveMicrosPerMinute * seconds / 60
		}
	}
	c.mu.Unlock()
	return nil
}

// Usage reports terminal provider usage for shared wallet settlement.
func (c *realtimeConn) Usage() ProviderUsage {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.usage
}

// ReconnectCount reports completed transport reconnects for evidence.
func (c *realtimeConn) ReconnectCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reconnects
}

// Ensure the compile-time Wiring still references the default OpenAI URL in a
// way that makes the shape explicit for readers.
var _ = realtimeOpenAIURL
var _ = url.Parse
