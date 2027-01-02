package qual

import (
	. "audio-tools/internal/duplex"
	. "audio-tools/testsupport/duplexfixture"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// FakeVendorOptions shape the loopback realtime vendor used by tests and the
// simulated-caller suite. It deliberately speaks the real OpenAI Realtime and
// Gemini Live wire shapes so the production adapter is exercised end to end
// without a credential or spend.
type FakeVendorOptions struct {
	ResponseText    func(transcript string) string
	SilenceFrames   int
	FirstChunkDelay time.Duration
	FrameCadence    time.Duration
	VoiceFloorDB    float64
	DropOnResponse  int // close the WebSocket after this many completed responses (0 never)
	HandshakeDelay  time.Duration
}

// FakeVendorEvent is one timestamped vendor-side observation.
type FakeVendorEvent struct {
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"`
	Detail string    `json:"detail,omitempty"`
}

// FakeRealtimeVendor is a loopback httptest server implementing the vendor
// wire shapes for adapter and simulated-caller proof.
type FakeRealtimeVendor struct {
	shape  RealtimeShape
	opts   FakeVendorOptions
	server *httptest.Server

	mu          sync.Mutex
	events      []FakeVendorEvent
	connections int
	responseSeq int
	droppedOnce bool
	dialCount   int
	closed      bool
}

func NewFakeRealtimeVendor(shape RealtimeShape, opts FakeVendorOptions) *FakeRealtimeVendor {
	if opts.SilenceFrames <= 0 {
		opts.SilenceFrames = 15
	}
	if opts.FrameCadence <= 0 {
		opts.FrameCadence = localFrameMs * time.Millisecond
	}
	if opts.VoiceFloorDB == 0 {
		opts.VoiceFloorDB = -34
	}
	if opts.ResponseText == nil {
		opts.ResponseText = func(transcript string) string { return "ok " + transcript }
	}
	v := &FakeRealtimeVendor{shape: shape, opts: opts}
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	v.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		v.mu.Lock()
		v.connections++
		connNo := v.connections
		v.mu.Unlock()
		v.record("ws_open", "connection")
		v.serve(conn, connNo)
	}))
	return v
}

// URL returns the ws:// endpoint for the loopback vendor.
func (v *FakeRealtimeVendor) URL() string {
	return "ws" + strings.TrimPrefix(v.server.URL, "http")
}

func (v *FakeRealtimeVendor) Close() {
	v.mu.Lock()
	v.closed = true
	v.mu.Unlock()
	v.server.Close()
}

func (v *FakeRealtimeVendor) record(kind, detail string) {
	v.mu.Lock()
	v.events = append(v.events, FakeVendorEvent{At: time.Now().UTC(), Kind: kind, Detail: detail})
	v.mu.Unlock()
}

// Events returns the retained vendor-side timeline.
func (v *FakeRealtimeVendor) Events() []FakeVendorEvent {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]FakeVendorEvent(nil), v.events...)
}

// Connections reports how many WebSocket sessions the vendor accepted.
func (v *FakeRealtimeVendor) Connections() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.connections
}

type fakeConn struct {
	v            *FakeRealtimeVendor
	conn         *websocket.Conn
	connNo       int
	writeMu      sync.Mutex
	mu           sync.Mutex
	speech       bool
	lastVoiced   time.Time
	voicedFrames [][]byte
	active       *fakeResponse
	responseNo   int
	handshaked   bool
	closed       bool
}

type fakeResponse struct {
	id   string
	text string
	stop chan struct{}
	once sync.Once
}

func (r *fakeResponse) cancel() { r.once.Do(func() { close(r.stop) }) }

func (v *FakeRealtimeVendor) serve(conn *websocket.Conn, connNo int) {
	fc := &fakeConn{v: v, conn: conn, connNo: connNo}
	defer func() {
		fc.mu.Lock()
		fc.closed = true
		if fc.active != nil {
			fc.active.cancel()
		}
		fc.mu.Unlock()
		v.record("ws_closed", "connection")
	}()
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if kind != websocket.TextMessage {
			continue
		}
		if v.shape == ShapeOpenAIRealtime {
			fc.handleOpenAIMessage(data)
		} else {
			fc.handleGeminiMessage(data)
		}
	}
}

func (fc *fakeConn) writeJSON(payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	fc.writeMu.Lock()
	defer fc.writeMu.Unlock()
	fc.mu.Lock()
	closed := fc.closed
	fc.mu.Unlock()
	if closed {
		return websocket.ErrCloseSent
	}
	_ = fc.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return fc.conn.WriteMessage(websocket.TextMessage, data)
}

func (fc *fakeConn) handleOpenAIMessage(data []byte) {
	var msg struct {
		Type       string `json:"type"`
		Audio      string `json:"audio"`
		ResponseID string `json:"response_id"`
	}
	if json.Unmarshal(data, &msg) != nil {
		return
	}
	switch msg.Type {
	case "session.update":
		fc.mu.Lock()
		name := ""
		if fc.v.opts.HandshakeDelay > 0 {
			name = "delayed"
		}
		fc.mu.Unlock()
		if name == "delayed" {
			time.Sleep(fc.v.opts.HandshakeDelay)
		}
		fc.handshaked = true
		fc.v.record("session.updated", "handshake")
		_ = fc.writeJSON(map[string]any{"type": "session.updated", "session": map[string]any{"id": "sess_fake"}})
	case "conversation.item.create":
		// Replay context after reconnect; no response generated.
	case "input_audio_buffer.append":
		if raw, err := base64.StdEncoding.DecodeString(msg.Audio); err == nil {
			fc.processAudioFrame(raw, "openai")
		}
	case "response.cancel":
		fc.v.record("response.cancel", msg.ResponseID)
		fc.mu.Lock()
		active := fc.active
		fc.mu.Unlock()
		if active != nil {
			active.cancel()
		}
	case "response.create":
		fc.mu.Lock()
		active := fc.active
		fc.mu.Unlock()
		if active == nil {
			fc.startOpenAIResponse("ok")
		}
	}
}

func (fc *fakeConn) handleGeminiMessage(data []byte) {
	var msg struct {
		Setup *struct {
			Model string `json:"model"`
		} `json:"setup"`
		RealtimeInput *struct {
			MediaChunks []struct {
				Data string `json:"data"`
			} `json:"mediaChunks"`
		} `json:"realtimeInput"`
		ClientContent *struct {
			Turns []struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"turns"`
		} `json:"clientContent"`
	}
	if json.Unmarshal(data, &msg) != nil {
		return
	}
	if msg.Setup != nil {
		if fc.v.opts.HandshakeDelay > 0 {
			time.Sleep(fc.v.opts.HandshakeDelay)
		}
		fc.handshaked = true
		fc.v.record("setupComplete", "handshake")
		_ = fc.writeJSON(map[string]any{"setupComplete": map[string]any{}})
		return
	}
	if msg.RealtimeInput != nil {
		for _, chunk := range msg.RealtimeInput.MediaChunks {
			if raw, err := base64.StdEncoding.DecodeString(chunk.Data); err == nil {
				fc.processAudioFrame(raw, "gemini")
			}
		}
	}
	if msg.ClientContent != nil {
		text := ""
		for _, turn := range msg.ClientContent.Turns {
			for _, part := range turn.Parts {
				text += part.Text
			}
		}
		fc.startGeminiResponse(text)
	}
}

func decodeFramesTranscript(frames [][]byte) string {
	var out []byte
	for start := 0; start+localFramesChar <= len(frames); start += localFramesChar {
		block := frames[start : start+localFramesChar]
		bestCh := byte(0)
		bestScore := 0.0
		for ch := localCharMin; ch <= localCharMax; ch++ {
			freq := toneFrequency(byte(ch))
			score := 0.0
			for _, f := range block {
				score += Goertzel(f, freq)
			}
			if score > bestScore {
				bestScore = score
				bestCh = byte(ch)
			}
		}
		energy := 0.0
		for _, f := range block {
			for i := 0; i+1 < len(f); i += 2 {
				v := float64(int16(uint16(f[i])|uint16(f[i+1])<<8)) / 32768.0
				energy += v * v
			}
		}
		energy /= float64(len(block) * (len(block[0]) / 2))
		if energy > 0 && bestScore/float64(localFramesChar)/energy >= 0.18 && bestScore/float64(localFramesChar) >= 0.002 && bestCh != 0 {
			out = append(out, bestCh)
		}
	}
	return strings.TrimSpace(string(out))
}

func (fc *fakeConn) processAudioFrame(frame []byte, shape string) {
	now := time.Now().UTC()
	voiced := RMSDBFS(frame) >= fc.v.opts.VoiceFloorDB
	fc.mu.Lock()
	if voiced {
		fc.lastVoiced = now
		if !fc.speech {
			fc.speech = true
			fc.voicedFrames = [][]byte{append([]byte(nil), frame...)}
			active := fc.active
			fc.mu.Unlock()
			fc.v.record("speech_started", "server_vad")
			if shape == "openai" {
				_ = fc.writeJSON(map[string]any{"type": "input_audio_buffer.speech_started"})
				// Server VAD usually cancels automatically; keep streaming
				// until the client's response.cancel so adapter cancellation is
				// what proves barge-in.
				_ = active
			} else if active != nil {
				active.cancel()
				_ = fc.writeJSON(map[string]any{"serverContent": map[string]any{"interrupted": true}})
			}
			return
		}
		fc.voicedFrames = append(fc.voicedFrames, append([]byte(nil), frame...))
		fc.mu.Unlock()
		return
	}
	if fc.speech && now.Sub(fc.lastVoiced) >= time.Duration(fc.v.opts.SilenceFrames)*fc.v.opts.FrameCadence {
		fc.speech = false
		transcript := decodeFramesTranscript(fc.voicedFrames)
		fc.voicedFrames = nil
		fc.mu.Unlock()
		fc.v.record("speech_stopped", transcript)
		if shape == "openai" {
			_ = fc.writeJSON(map[string]any{"type": "input_audio_buffer.speech_stopped"})
			_ = fc.writeJSON(map[string]any{
				"type": "conversation.item.input_audio_transcription.completed", "transcript": transcript,
			})
			fc.startOpenAIResponse(transcript)
		} else {
			_ = fc.writeJSON(map[string]any{"serverContent": map[string]any{
				"inputTranscription": map[string]any{"text": transcript, "finished": true},
			}})
			fc.startGeminiResponse(transcript)
		}
		return
	}
	fc.mu.Unlock()
}

func (fc *fakeConn) startOpenAIResponse(transcript string) {
	fc.mu.Lock()
	if fc.active != nil {
		fc.mu.Unlock()
		return
	}
	fc.responseNo++
	id := "resp_fake_" + time.Now().UTC().Format("150405") + "_" + shortID(fc.responseNo)
	fc.v.mu.Lock()
	fc.v.responseSeq++
	id = id + "_" + shortID(fc.v.responseSeq)
	fc.v.mu.Unlock()
	responseText := fc.v.opts.ResponseText(transcript)
	active := &fakeResponse{id: id, text: responseText, stop: make(chan struct{})}
	fc.active = active
	fc.mu.Unlock()
	fc.v.record("response.created", id)
	_ = fc.writeJSON(map[string]any{"type": "response.created", "response": map[string]any{"id": id, "status": "in_progress"}})
	go fc.streamOpenAI(active)
}

func (fc *fakeConn) streamOpenAI(active *fakeResponse) {
	if fc.v.opts.FirstChunkDelay > 0 {
		select {
		case <-active.stop:
			fc.finishFakeOpenAI(active, "cancelled")
			return
		case <-time.After(fc.v.opts.FirstChunkDelay):
		}
	}
	frames := EncodeToneSpeech(active.text, -120, 0.2)
	for i, frame := range frames {
		select {
		case <-active.stop:
			fc.finishFakeOpenAI(active, "cancelled")
			return
		default:
		}
		// Emit all frames in small bursts paced by the frame cadence so the
		// client can interrupt mid-response as real audio would play.
		_ = fc.writeJSON(map[string]any{
			"type": "response.audio.delta", "response_id": active.id, "audio": base64.StdEncoding.EncodeToString(frame),
		})
		if i == 0 {
			_ = fc.writeJSON(map[string]any{"type": "response.audio_transcript.delta", "response_id": active.id, "delta": active.text})
		}
		if fc.v.opts.FrameCadence > 0 {
			select {
			case <-active.stop:
				fc.finishFakeOpenAI(active, "cancelled")
				return
			case <-time.After(fc.v.opts.FrameCadence):
			}
		}
	}
	fc.finishFakeOpenAI(active, "completed")
}

func (fc *fakeConn) finishFakeOpenAI(active *fakeResponse, status string) {
	fc.mu.Lock()
	if fc.active != active {
		fc.mu.Unlock()
		return
	}
	fc.active = nil
	fc.mu.Unlock()
	fc.v.record("response.done", status)
	_ = fc.writeJSON(map[string]any{
		"type": "response.done",
		"response": map[string]any{
			"id": active.id, "status": status,
			"usage": map[string]any{"input_tokens": 10, "output_tokens": 12, "total_tokens": 22},
		},
	})
	fc.maybeDrop(status)
}

func (fc *fakeConn) startGeminiResponse(transcript string) {
	fc.mu.Lock()
	if fc.active != nil {
		fc.mu.Unlock()
		return
	}
	fc.responseNo++
	responseText := fc.v.opts.ResponseText(transcript)
	active := &fakeResponse{id: "gem_" + shortID(fc.responseNo), text: responseText, stop: make(chan struct{})}
	fc.active = active
	fc.mu.Unlock()
	fc.v.record("response.created", active.id)
	go fc.streamGemini(active)
}

func (fc *fakeConn) streamGemini(active *fakeResponse) {
	if fc.v.opts.FirstChunkDelay > 0 {
		time.Sleep(fc.v.opts.FirstChunkDelay)
	}
	frames := EncodeToneSpeech(active.text, -120, 0.2)
	_ = fc.writeJSON(map[string]any{"serverContent": map[string]any{
		"outputTranscription": map[string]any{"text": active.text},
	}})
	for _, frame := range frames {
		select {
		case <-active.stop:
			fc.finishFakeGemini(active, "interrupted")
			return
		default:
		}
		_ = fc.writeJSON(map[string]any{"serverContent": map[string]any{
			"modelTurn": map[string]any{"parts": []map[string]any{{
				"inlineData": map[string]any{"mimeType": "audio/pcm;rate=24000", "data": base64.StdEncoding.EncodeToString(frame)},
			}}},
		}})
		if fc.v.opts.FrameCadence > 0 {
			select {
			case <-active.stop:
				fc.finishFakeGemini(active, "interrupted")
				return
			case <-time.After(fc.v.opts.FrameCadence):
			}
		}
	}
	fc.finishFakeGemini(active, "completed")
}

func (fc *fakeConn) finishFakeGemini(active *fakeResponse, status string) {
	fc.mu.Lock()
	if fc.active != active {
		fc.mu.Unlock()
		return
	}
	fc.active = nil
	fc.mu.Unlock()
	fc.v.record("response.done", status)
	if status == "completed" {
		_ = fc.writeJSON(map[string]any{"serverContent": map[string]any{"turnComplete": true}})
	}
	fc.maybeDrop(status)
}

func (fc *fakeConn) maybeDrop(status string) {
	if status != "completed" || fc.v.opts.DropOnResponse <= 0 {
		return
	}
	fc.v.mu.Lock()
	shouldDrop := !fc.v.droppedOnce && fc.responseNo >= fc.v.opts.DropOnResponse
	if shouldDrop {
		fc.v.droppedOnce = true
	}
	fc.v.mu.Unlock()
	if shouldDrop {
		fc.v.record("forced_drop", "dropping websocket after response")
		fc.mu.Lock()
		fc.closed = true
		fc.mu.Unlock()
		_ = fc.conn.Close()
	}
}

func shortID(n int) string {
	const digits = "0123456789abcdefghijklmnopqrstuvwxyz"
	if n <= 0 {
		return "0"
	}
	var buf [8]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = digits[n%len(digits)]
		n /= len(digits)
	}
	return string(buf[i:])
}

// Ensure context import is retained for callers that use the vendor in tests.
var _ = context.Background
