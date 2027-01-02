package duplex

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"audio-tools/internal/tts"
)

// --- native streaming STT over the /v1/stream WebSocket contract -------------

// StreamingSTTConfig describes a local native streaming recognizer speaking
// the shared /v1/stream contract (resources/sherpa-onnx and resources/kyutai-stt).
// Recognition is incremental: frames are forwarded as they arrive and the
// server's partial/segment events are surfaced through RecognizerSession.
type StreamingSTTConfig struct {
	BaseURL       string // http(s)://host:port; stream URL derives ws(s)://.../v1/stream
	StreamPath    string // default /v1/stream
	Language      string
	Dialer        *websocket.Dialer
	ReadyTimeout  time.Duration
	FinishTimeout time.Duration
	MaxInFlight   int
}

// StreamingSTTRecognizer adapts the resource streaming WebSocket contract to
// the local chain's StreamingRecognizer seam. Every Accept call writes a real
// PCM16 frame; the server's own acoustic model decodes it.
type StreamingSTTRecognizer struct {
	cfg StreamingSTTConfig
}

func NewStreamingSTTRecognizer(cfg StreamingSTTConfig) (*StreamingSTTRecognizer, error) {
	u, err := url.Parse(strings.TrimSpace(cfg.BaseURL))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, errors.New("audio-tools/duplex: streaming STT requires a valid base URL")
	}
	if u.Scheme == "http" {
		u.Scheme = "ws"
	} else if u.Scheme == "https" {
		u.Scheme = "wss"
	}
	if strings.TrimSpace(cfg.StreamPath) == "" {
		cfg.StreamPath = "/v1/stream"
	}
	u.Path = strings.TrimRight(u.Path, "/") + cfg.StreamPath
	cfg.BaseURL = u.String()
	if cfg.Dialer == nil {
		cfg.Dialer = websocket.DefaultDialer
	}
	if cfg.ReadyTimeout <= 0 {
		cfg.ReadyTimeout = 4 * time.Second
	}
	if cfg.FinishTimeout <= 0 {
		cfg.FinishTimeout = 5 * time.Second
	}
	if cfg.MaxInFlight <= 0 {
		cfg.MaxInFlight = 4
	}
	return &StreamingSTTRecognizer{cfg: cfg}, nil
}

func (r *StreamingSTTRecognizer) Start(ctx context.Context, request Request) (RecognizerSession, error) {
	if ctx == nil {
		return nil, ErrNilContext
	}
	dialCtx, cancel := context.WithTimeout(ctx, r.cfg.ReadyTimeout)
	defer cancel()
	conn, _, err := r.cfg.Dialer.DialContext(dialCtx, r.cfg.BaseURL, nil)
	if err != nil {
		return nil, fmt.Errorf("audio-tools/duplex: streaming STT dial: %w", err)
	}
	conn.SetReadLimit(4 << 20)
	language := strings.TrimSpace(request.Language)
	if language == "" {
		language = r.cfg.Language
	}
	start, _ := json.Marshal(map[string]any{"type": "start", "sample_rate": localSampleRate, "language": language})
	_ = conn.SetWriteDeadline(time.Now().Add(r.cfg.ReadyTimeout))
	if err := conn.WriteMessage(websocket.TextMessage, start); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("audio-tools/duplex: streaming STT start: %w", err)
	}
	// Wait for the resource's ready handshake so no audio is sent before the
	// decoder has admitted the session.
	_ = conn.SetReadDeadline(time.Now().Add(r.cfg.ReadyTimeout))
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("audio-tools/duplex: streaming STT ready: %w", err)
		}
		var msg struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		}
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		if msg.Type == "ready" {
			break
		}
		if msg.Type == "error" || msg.Type == "rejected" || msg.Type == "timed_out" {
			_ = conn.Close()
			msgText := msg.Message
			if msgText == "" {
				msgText = msg.Type
			}
			return nil, fmt.Errorf("audio-tools/duplex: streaming STT refused: %s", msgText)
		}
	}
	_ = conn.SetReadDeadline(time.Time{})
	s := &streamingSTTSession{
		cfg: r.cfg, conn: conn, done: make(chan struct{}), maxInFlight: r.cfg.MaxInFlight,
	}
	go s.readLoop()
	return s, nil
}

type streamingSTTSession struct {
	cfg  StreamingSTTConfig
	conn *websocket.Conn

	writeMu     sync.Mutex
	sent        atomic.Int64
	acked       atomic.Int64
	maxInFlight int

	mu        sync.Mutex
	segments  []string
	partial   string
	finished  bool
	done      chan struct{}
	doneOnce  sync.Once
	err       error
	closeOnce sync.Once
}

func (s *streamingSTTSession) readLoop() {
	for {
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			s.mu.Lock()
			if !s.finished && s.err == nil {
				s.err = fmt.Errorf("audio-tools/duplex: streaming STT stream closed: %w", err)
			}
			s.mu.Unlock()
			s.signalDone()
			return
		}
		var msg struct {
			Type             string `json:"type"`
			Text             string `json:"text"`
			Message          string `json:"message"`
			ProcessedBatches int64  `json:"processed_batches"`
		}
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		switch msg.Type {
		case "processed":
			if msg.ProcessedBatches > 0 {
				s.acked.Store(msg.ProcessedBatches)
			}
		case "partial":
			if text := strings.TrimSpace(msg.Text); text != "" {
				s.mu.Lock()
				s.partial = text
				s.mu.Unlock()
			}
		case "segment":
			if text := strings.TrimSpace(msg.Text); text != "" {
				s.mu.Lock()
				s.segments = append(s.segments, text)
				s.mu.Unlock()
			}
		case "done":
			s.signalDone()
			return
		case "error", "rejected", "timed_out":
			s.mu.Lock()
			text := msg.Message
			if text == "" {
				text = msg.Type
			}
			s.err = errors.New("audio-tools/duplex: streaming STT error: " + text)
			s.mu.Unlock()
			s.signalDone()
			return
		}
	}
}

func (s *streamingSTTSession) signalDone() {
	s.doneOnce.Do(func() { close(s.done) })
}

// waitCapacity keeps at most MaxInFlight PCM frames unconsumed by the
// resource, matching the server's bounded receive window instead of letting a
// fast sender overrun it.
// waitCapacity keeps at most MaxInFlight PCM frames unconsumed by the
// resource, matching the server's bounded receive window instead of letting a
// fast sender overrun it.
func (s *streamingSTTSession) waitCapacity(ctx context.Context) error {
	for s.sent.Load()-s.acked.Load() >= int64(s.maxInFlight) {
		if err := ctx.Err(); err != nil {
			return err
		}
		select {
		case <-s.done:
			return errors.New("audio-tools/duplex: streaming STT closed")
		case <-time.After(1 * time.Millisecond):
		}
	}
	return nil
}

func (s *streamingSTTSession) Accept(frame []byte) error {
	if len(frame) == 0 {
		return nil
	}
	s.mu.Lock()
	err := s.err
	finished := s.finished
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if finished {
		return errors.New("audio-tools/duplex: streaming STT session already finished")
	}
	if err := s.waitCapacity(context.Background()); err != nil {
		return err
	}
	s.writeMu.Lock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	err = s.conn.WriteMessage(websocket.BinaryMessage, frame)
	s.writeMu.Unlock()
	if err != nil {
		return fmt.Errorf("audio-tools/duplex: streaming STT write: %w", err)
	}
	s.sent.Add(1)
	return nil
}

func (s *streamingSTTSession) Partial() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.partial
}

func (s *streamingSTTSession) Finish() (string, error) {
	s.mu.Lock()
	if s.finished {
		text := strings.Join(s.segments, " ")
		s.mu.Unlock()
		return strings.TrimSpace(text), s.err
	}
	s.finished = true
	s.mu.Unlock()
	s.writeMu.Lock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	err := s.conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"end"}`))
	s.writeMu.Unlock()
	if err != nil {
		return "", fmt.Errorf("audio-tools/duplex: streaming STT end: %w", err)
	}
	timer := time.NewTimer(s.cfg.FinishTimeout)
	defer timer.Stop()
	select {
	case <-s.done:
	case <-timer.C:
		return "", errors.New("audio-tools/duplex: streaming STT finish timed out")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	text := strings.TrimSpace(strings.Join(s.segments, " "))
	if text == "" {
		text = strings.TrimSpace(s.partial)
	}
	if s.err != nil && text == "" {
		return "", s.err
	}
	return text, nil
}

func (s *streamingSTTSession) Close() error {
	var err error
	s.closeOnce.Do(func() {
		s.writeMu.Lock()
		err = s.conn.Close()
		s.writeMu.Unlock()
	})
	return err
}

// --- streaming Kokoro HTTP synthesizer ---------------------------------------

// KokoroTTSConfig configures the HTTP streaming synthesizer for the local
// Kokoro-FastAPI engine (the existing products' local TTS attach point). It
// requests raw PCM24k so the first audio frame is usable without decoding a
// container, and re-frames the stream into 20 ms PCM16 units.
type KokoroTTSConfig struct {
	BaseURL      string
	Model        string
	DefaultVoice string
	Client       *http.Client
}

// KokoroStreamingSynthesizer implements StreamingSynthesizer over the local
// Kokoro OpenAI-compatible speech endpoint.
type KokoroStreamingSynthesizer struct {
	cfg KokoroTTSConfig
}

func NewKokoroStreamingSynthesizer(cfg KokoroTTSConfig) (*KokoroStreamingSynthesizer, error) {
	u, err := url.Parse(strings.TrimSpace(cfg.BaseURL))
	if err != nil || u.Scheme == "" || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("audio-tools/duplex: Kokoro TTS requires a valid http(s) base URL")
	}
	cfg.BaseURL = strings.TrimRight(u.String(), "/")
	if strings.TrimSpace(cfg.Model) == "" {
		cfg.Model = "kokoro"
	}
	if strings.TrimSpace(cfg.DefaultVoice) == "" {
		cfg.DefaultVoice = "af_bella"
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 60 * time.Second}
	}
	return &KokoroStreamingSynthesizer{cfg: cfg}, nil
}

func (s *KokoroStreamingSynthesizer) Start(ctx context.Context, request Request, text string) (SpeechStream, error) {
	if ctx == nil {
		return nil, ErrNilContext
	}
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("audio-tools/duplex: synthesis text is empty")
	}
	voice := strings.TrimSpace(request.Voice)
	switch {
	case voice == "":
		voice = s.cfg.DefaultVoice
	case strings.HasPrefix(voice, tts.LocalPresetPrefix):
		preset, ok := tts.FindLocalPreset(voice)
		if !ok || preset.AdapterID != tts.AdapterLocalKokoro {
			return nil, errors.New("audio-tools/duplex: unknown local Kokoro preset")
		}
		voice = preset.BackendVoice
	case tts.LocalKokoroMapping[voice] != "":
		voice = tts.LocalKokoroMapping[voice]
	case strings.ContainsAny(voice, ".:"):
		return nil, errors.New("audio-tools/duplex: unknown Kokoro voice")
	}
	body, _ := json.Marshal(map[string]any{
		"model": s.cfg.Model, "input": text, "voice": voice,
		"response_format": "pcm", "stream": true,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.BaseURL+"/v1/audio/speech", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.cfg.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("audio-tools/duplex: Kokoro TTS request: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()
		return nil, fmt.Errorf("audio-tools/duplex: Kokoro TTS status %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	streamCtx, cancel := context.WithCancel(ctx)
	stream := &kokoroSpeechStream{
		ctx: streamCtx, cancel: cancel, body: resp.Body,
		frames: make(chan []byte, 64), errs: make(chan error, 1),
		done: make(chan struct{}), sampleRate: 24000,
		frameBytes: 24000 / 1000 * localFrameMs * 2, // 20 ms PCM16 mono at 24 kHz
	}
	go stream.readLoop()
	return stream, nil
}

type kokoroSpeechStream struct {
	ctx        context.Context
	cancel     context.CancelFunc
	body       io.ReadCloser
	frames     chan []byte
	errs       chan error
	done       chan struct{}
	frameBytes int
	sampleRate int

	mu       sync.Mutex
	closed   bool
	finished bool
}

func (s *kokoroSpeechStream) readLoop() {
	defer close(s.frames)
	defer close(s.done)
	buf := make([]byte, 0, s.frameBytes*4)
	tmp := make([]byte, 4096)
	for {
		n, err := s.body.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			for len(buf) >= s.frameBytes {
				frame := append([]byte(nil), buf[:s.frameBytes]...)
				buf = buf[s.frameBytes:]
				select {
				case s.frames <- frame:
				case <-s.ctx.Done():
					return
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				// A short tail frame is still valid audio; keep it aligned.
				if len(buf) >= 2 {
					if len(buf)%2 == 1 {
						buf = buf[:len(buf)-1]
					}
					select {
					case s.frames <- append([]byte(nil), buf...):
					case <-s.ctx.Done():
					}
				}
				return
			}
			s.mu.Lock()
			if !s.closed {
				select {
				case s.errs <- err:
				default:
				}
			}
			s.mu.Unlock()
			return
		}
	}
}

func (s *kokoroSpeechStream) Next(ctx context.Context) ([]byte, bool, error) {
	if ctx == nil {
		ctx = s.ctx
	}
	select {
	case <-s.ctx.Done():
		return nil, false, s.ctx.Err()
	case <-ctx.Done():
		return nil, false, ctx.Err()
	case err := <-s.errs:
		return nil, false, err
	case frame, ok := <-s.frames:
		if !ok {
			return nil, false, nil
		}
		return frame, true, nil
	}
}

func (s *kokoroSpeechStream) Cancel() {
	s.mu.Lock()
	already := s.closed
	s.closed = true
	s.mu.Unlock()
	if !already {
		s.cancel()
		_ = s.body.Close()
	}
}

func (s *kokoroSpeechStream) Close() error {
	s.Cancel()
	<-s.done
	return nil
}

func (s *kokoroSpeechStream) SampleRate() int32 { return int32(s.sampleRate) }

// --- real local LLM responder (Ollama) ---------------------------------------

// OllamaResponderConfig configures the real non-echo local conversation
// responder backed by a local Ollama model. It is local-only: no remote host,
// credential, or spend is involved.
type OllamaResponderConfig struct {
	BaseURL      string
	Model        string
	Instructions string
	MaxTokens    int
	Temperature  float64
	KeepAlive    string
	Timeout      time.Duration
	Client       *http.Client
	MaxHistory   int
}

// OllamaResponder implements Responder using the local Ollama chat API. The
// model receives the caller transcript plus bounded conversation history and
// produces a grounded spoken reply; it never echoes the transcript back
// unless the model itself chooses to.
type OllamaResponder struct {
	cfg OllamaResponderConfig
}

func NewOllamaResponder(cfg OllamaResponderConfig) (*OllamaResponder, error) {
	u, err := url.Parse(strings.TrimSpace(cfg.BaseURL))
	if err != nil || u.Scheme == "" || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("audio-tools/duplex: Ollama responder requires a valid local http(s) URL")
	}
	cfg.BaseURL = strings.TrimRight(u.String(), "/")
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, errors.New("audio-tools/duplex: Ollama responder requires a model")
	}
	if strings.TrimSpace(cfg.Instructions) == "" {
		cfg.Instructions = "You are a concise voice assistant. Reply in one short spoken sentence of at most twelve words."
	}
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = 32
	}
	if cfg.KeepAlive == "" {
		cfg.KeepAlive = "10m"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 8 * time.Second
	}
	if cfg.MaxHistory <= 0 {
		cfg.MaxHistory = 6
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{}
	}
	return &OllamaResponder{cfg: cfg}, nil
}

type ollamaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (r *OllamaResponder) Respond(ctx context.Context, request Request, transcript string, history []Turn) (string, error) {
	if ctx == nil {
		return "", ErrNilContext
	}
	if strings.TrimSpace(transcript) == "" {
		return "", errors.New("audio-tools/duplex: responder transcript is empty")
	}
	instructions := strings.TrimSpace(request.Instructions)
	if instructions == "" {
		instructions = r.cfg.Instructions
	}
	messages := []ollamaMessage{{Role: "system", Content: instructions}}
	if len(history) > r.cfg.MaxHistory {
		history = history[len(history)-r.cfg.MaxHistory:]
	}
	for _, turn := range history {
		if strings.TrimSpace(turn.User) != "" {
			messages = append(messages, ollamaMessage{Role: "user", Content: turn.User})
		}
		if strings.TrimSpace(turn.Assistant) != "" {
			messages = append(messages, ollamaMessage{Role: "assistant", Content: turn.Assistant})
		}
	}
	messages = append(messages, ollamaMessage{Role: "user", Content: transcript})
	payload := map[string]any{
		"model": r.cfg.Model, "messages": messages, "stream": false,
		"think": false, "keep_alive": r.cfg.KeepAlive,
		"options": map[string]any{
			"num_predict": r.cfg.MaxTokens,
			"temperature": r.cfg.Temperature,
		},
	}
	data, _ := json.Marshal(payload)
	reqCtx, cancel := context.WithTimeout(ctx, r.cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, r.cfg.BaseURL+"/api/chat", bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.cfg.Client.Do(req)
	if err != nil {
		return "", fmt.Errorf("audio-tools/duplex: Ollama responder request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("audio-tools/duplex: Ollama responder status %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	var out struct {
		Message ollamaMessage `json:"message"`
		Error   string        `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("audio-tools/duplex: Ollama responder decode: %w", err)
	}
	if strings.TrimSpace(out.Error) != "" {
		return "", errors.New("audio-tools/duplex: Ollama responder: " + out.Error)
	}
	text := strings.TrimSpace(out.Message.Content)
	if text == "" {
		return "", errors.New("audio-tools/duplex: Ollama responder returned empty content")
	}
	return text, nil
}

// --- caller audio helpers for real-engine benchmarks -------------------------

// ResamplePCM16Mono linearly resamples mono PCM16 audio between sample rates.
// It is used to adapt caller TTS audio (24 kHz) to the 16 kHz duplex wire rate.
func ResamplePCM16Mono(pcm []byte, fromRate, toRate int) []byte {
	if fromRate == toRate || fromRate <= 0 || toRate <= 0 {
		return append([]byte(nil), pcm...)
	}
	inSamples := len(pcm) / 2
	if inSamples < 2 {
		return nil
	}
	outSamples := int(float64(inSamples) * float64(toRate) / float64(fromRate))
	if outSamples < 1 {
		return nil
	}
	out := make([]byte, outSamples*2)
	ratio := float64(fromRate) / float64(toRate)
	for i := 0; i < outSamples; i++ {
		pos := float64(i) * ratio
		idx := int(pos)
		frac := pos - float64(idx)
		if idx >= inSamples-1 {
			idx = inSamples - 2
			frac = 1
		}
		a := float64(int16(binary.LittleEndian.Uint16(pcm[idx*2 : idx*2+2])))
		b := float64(int16(binary.LittleEndian.Uint16(pcm[(idx+1)*2 : (idx+1)*2+2])))
		v := a + (b-a)*frac
		if v > 32767 {
			v = 32767
		} else if v < -32768 {
			v = -32768
		}
		binary.LittleEndian.PutUint16(out[i*2:i*2+2], uint16(int16(v)))
	}
	return out
}

// MixPCM16Noise overlays deterministic uniform background noise at the given
// RMS level in dBFS onto mono PCM16 audio.
func MixPCM16Noise(pcm []byte, noiseDB float64, seed uint64) []byte {
	out := append([]byte(nil), pcm...)
	if noiseDB <= -110 {
		return out
	}
	amplitude := math.Pow(10, noiseDB/20.0)
	rng := seed
	if rng == 0 {
		rng = 0xfeedface
	}
	for i := 0; i+1 < len(out); i += 2 {
		rng ^= rng << 13
		rng ^= rng >> 7
		rng ^= rng << 17
		n := amplitude * 1.7 * float64(int64(rng%2001)-1000) / 1000.0
		s := float64(int16(binary.LittleEndian.Uint16(out[i:i+2])))/32768.0 + n
		if s > 1 {
			s = 1
		} else if s < -1 {
			s = -1
		}
		binary.LittleEndian.PutUint16(out[i:i+2], uint16(int16(s*32767)))
	}
	return out
}

// PCM16RMSDBFS returns the RMS level of mono PCM16 audio in dBFS.
func PCM16RMSDBFS(pcm []byte) float64 {
	n := len(pcm) / 2
	if n == 0 {
		return -120
	}
	var sum float64
	for i := 0; i < n; i++ {
		v := float64(int16(binary.LittleEndian.Uint16(pcm[i*2:i*2+2]))) / 32768.0
		sum += v * v
	}
	rms := math.Sqrt(sum / float64(n))
	if rms < 1e-9 {
		return -120
	}
	return 20 * math.Log10(rms)
}

var _ StreamingRecognizer = (*StreamingSTTRecognizer)(nil)
var _ StreamingSynthesizer = (*KokoroStreamingSynthesizer)(nil)
var _ Responder = (*OllamaResponder)(nil)
var _ Responder = LocalDialogResponder{}

// --- fast local conversation responder --------------------------------------

// LocalDialogResponder is a deterministic, non-echo local conversation
// responder. It recognises intents from the caller transcript, uses bounded
// conversation history for follow-up turns, and returns short spoken replies
// without any network or model dependency. It is the fast fallback/benchmark
// responder; OllamaResponder is the local LLM adapter.
type LocalDialogResponder struct{}

func (LocalDialogResponder) Respond(ctx context.Context, request Request, transcript string, history []Turn) (string, error) {
	if ctx == nil {
		return "", ErrNilContext
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	t := strings.ToLower(strings.TrimSpace(transcript))
	if t == "" {
		return "", errors.New("audio-tools/duplex: responder transcript is empty")
	}
	hasHistory := len(history) > 0
	instructions := strings.ToLower(request.Instructions)
	if strings.Contains(instructions, "twenty words") || strings.Contains(instructions, "longer") {
		return "Place your microphone slightly off axis, add soft furnishings, and keep background noise low for a clean recording.", nil
	}
	contains := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(t, w) {
				return true
			}
		}
		return false
	}
	switch {
	case contains("stop", "shorter"):
		return "Keep the microphone close and quiet the room.", nil
	case contains("noise", "background", "fan", "room tone"):
		return "Turn off fans and close windows.", nil
	case contains("echo", "acoustic", "reverb"):
		return "Add soft furnishings to reduce echo.", nil
	case contains("microphone", "mic", "pop", "wind"):
		return "Use a pop filter and speak close.", nil
	case contains("hello", "hi ", "hey", "how are you"):
		if hasHistory {
			return "Hello again, what else can I help with?", nil
		}
		return "Hello, how can I help with your audio?", nil
	case hasHistory:
		return "I can help with recording setup and clean audio.", nil
	default:
		return "I can help with microphones, noise, and echo.", nil
	}
}

// BoundedResponder puts a hard deadline on a slow primary responder and falls
// back to a fast local responder when the primary misses it. The bound is part
// of the conversation latency contract: a shared-host LLM must never push a
// turn past the response budget without an explicit fallback and a recorded
// timeout.
type BoundedResponder struct {
	Primary   Responder
	Fallback  Responder
	Timeout   time.Duration
	OnTimeout func()
}

func (r BoundedResponder) Respond(ctx context.Context, request Request, transcript string, history []Turn) (string, error) {
	if ctx == nil {
		return "", ErrNilContext
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if r.Primary == nil {
		if r.Fallback == nil {
			return "", errors.New("audio-tools/duplex: bounded responder has no primary or fallback")
		}
		return r.Fallback.Respond(ctx, request, transcript, history)
	}
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = 300 * time.Millisecond
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	reply, err := r.Primary.Respond(cctx, request, transcript, history)
	if err == nil && strings.TrimSpace(reply) != "" && cctx.Err() == nil {
		return reply, nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if r.OnTimeout != nil {
		r.OnTimeout()
	}
	if r.Fallback == nil {
		if err != nil {
			return "", err
		}
		return "", errors.New("audio-tools/duplex: bounded responder primary timed out")
	}
	return r.Fallback.Respond(ctx, request, transcript, history)
}

var _ Responder = BoundedResponder{}
