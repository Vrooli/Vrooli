package duplex

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"audio-tools/internal/session"
)

// RecognizerSession is one streaming recognition turn. Accept consumes PCM16
// frames; Partial returns the current hypothesis; Finish returns the final
// transcript after end-of-turn silence.
type RecognizerSession interface {
	Accept(frame []byte) error
	Partial() string
	Finish() (string, error)
	Close() error
}

// StreamingRecognizer starts recognition sessions for local audio.
type StreamingRecognizer interface {
	Start(ctx context.Context, request Request) (RecognizerSession, error)
}

// SpeechStream yields assistant PCM16 frames in 20 ms units.
type SpeechStream interface {
	Next(ctx context.Context) ([]byte, bool, error)
	Cancel()
	Close() error
}

// StreamingSynthesizer starts a local synthesis stream for response text.
type StreamingSynthesizer interface {
	Start(ctx context.Context, request Request, text string) (SpeechStream, error)
}

// Turn is one completed exchange retained in conversation context so a
// reconnect or a follow-up turn keeps the thread.
type Turn struct {
	User      string    `json:"user"`
	Assistant string    `json:"assistant"`
	At        time.Time `json:"at"`
}

// Responder turns a caller transcript and prior turns into assistant text.
type Responder interface {
	Respond(ctx context.Context, request Request, transcript string, history []Turn) (string, error)
}

// ScriptedResponder returns fixed or prefix-matched replies. It is used by
// the simulated caller suite and as a deterministic local default.
type ScriptedResponder struct {
	Replies map[string]string
	Prefix  string
}

func (r ScriptedResponder) Respond(_ context.Context, _ Request, transcript string, _ []Turn) (string, error) {
	key := strings.ToLower(strings.TrimSpace(transcript))
	if text, ok := r.Replies[key]; ok {
		return text, nil
	}
	if r.Prefix != "" {
		return r.Prefix + transcript, nil
	}
	return "ok " + transcript, nil
}

// BargeInSink is implemented by the coordinator handle so the local chain can
// ask the session to emit a barge-in cancellation after it has already halted
// playback synchronously.
type BargeInSink interface {
	RequestBargeIn(reason session.BargeInReason)
}

// TimelineSink is implemented by the coordinator handle so precise caller
// voice and playback-stop timestamps enter the shared conversation trace.
type TimelineSink interface {
	RecordVoice(at time.Time)
	RecordPlaybackStop(at time.Time)
}

// LocalChainConfig configures the local capture-to-speech chain.
type LocalChainConfig struct {
	VAD                   VADConfig
	Recognizer            StreamingRecognizer
	Synthesizer           StreamingSynthesizer
	Responder             Responder
	ColdStartDelayMs      int
	PlaybackFramePacingMs int
	Clock                 func() time.Time
}

// LocalChain is the free default full-duplex route. It processes real PCM
// frames through a local energy VAD and plugs into any streaming recognizer
// and synthesizer: the in-process local doubles for deterministic proof, or
// the host's local STT/TTS HTTP adapters.
type LocalChain struct {
	cfg       LocalChainConfig
	initOnce  sync.Once
	coldStart time.Duration
	sessions  atomic.Int64
	clock     func() time.Time
}

func NewLocalChain(cfg LocalChainConfig) *LocalChain {
	if cfg.Responder == nil {
		cfg.Responder = ScriptedResponder{Prefix: "ok "}
	}
	if cfg.PlaybackFramePacingMs <= 0 {
		cfg.PlaybackFramePacingMs = localFrameMs
	}
	clock := cfg.Clock
	if clock == nil {
		clock = time.Now
	}
	return &LocalChain{cfg: cfg, clock: clock}
}

func (c *LocalChain) ProviderID() string { return "local-duplex" }
func (c *LocalChain) ModelID() string    { return "local-chain-v1" }
func (c *LocalChain) ColdStartLatency() time.Duration {
	c.initOnce.Do(func() {})
	return c.coldStart
}
func (c *LocalChain) SessionCount() int64 { return c.sessions.Load() }

func (c *LocalChain) Open(ctx context.Context, request Request, sink Sink) (Connection, error) {
	if ctx == nil {
		return nil, ErrNilContext
	}
	if c.cfg.Recognizer == nil || c.cfg.Synthesizer == nil {
		return nil, errors.New("audio-tools/duplex: local chain requires recognizer and synthesizer")
	}
	if sink == nil {
		return nil, errors.New("audio-tools/duplex: local chain requires a sink")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Cold start runs once per chain process: bounded lazy loading of the
	// local models/doubles. Warm sessions do not pay it again.
	var initErr error
	c.initOnce.Do(func() {
		if c.cfg.ColdStartDelayMs <= 0 {
			return
		}
		start := c.clock()
		if err := waitMillis(ctx, c.cfg.ColdStartDelayMs); err != nil {
			initErr = err
			return
		}
		c.coldStart = c.clock().Sub(start)
	})
	if initErr != nil {
		return nil, initErr
	}
	connCtx, cancel := context.WithCancel(ctx)
	conn := &localConn{
		chain: c, ctx: connCtx, cancel: cancel, request: request, sink: sink,
		input: make(chan []byte, 256),
		vad:   NewEnergyVAD(c.cfg.VAD), clock: c.clock,
		responder: c.cfg.Responder,
	}
	conn.wg.Add(1)
	go conn.run()
	c.sessions.Add(1)
	return conn, nil
}

type localConn struct {
	chain     *LocalChain
	ctx       context.Context
	cancel    context.CancelFunc
	request   Request
	sink      Sink
	input     chan []byte
	inputMu   sync.Mutex
	pending   []byte
	inputRate int
	wg        sync.WaitGroup
	vad       *EnergyVAD
	clock     func() time.Time
	responder Responder

	respMu    sync.Mutex
	active    *localActiveResponse
	closed    atomic.Bool
	historyMu sync.Mutex
	history   []Turn
}

// A response owns a context from the moment a caller turn finishes. A new
// turn can interrupt the responder or HTTP request before playback starts.
type localActiveResponse struct {
	id          string
	cancel      context.CancelFunc
	lastFrameAt time.Time // guarded by respMu
}

func (c *localConn) SendAudio(ctx context.Context, frame session.AudioFrame) error {
	if c.closed.Load() {
		return ErrSessionClosed
	}
	if ctx == nil {
		ctx = c.ctx
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(frame.Bytes) == 0 {
		return nil
	}
	// Browser capture chunks are not VAD frames. Buffer only the final
	// fractional frame and resample on exact 20 ms boundaries to avoid
	// accumulating rounding error over long sessions.
	rate := int(frame.SampleRate)
	if rate == 0 {
		rate = localSampleRate
	}
	if (rate != localSampleRate && rate != 24000) || len(frame.Bytes)%2 != 0 ||
		(frame.Format != "" && frame.Format != "pcm16" && frame.Format != "pcm_s16le") {
		return errors.New("audio-tools/duplex: expected PCM16 mono at 16 or 24 kHz")
	}
	c.inputMu.Lock()
	defer c.inputMu.Unlock()
	if len(c.pending) != 0 && c.inputRate != rate {
		return errors.New("audio-tools/duplex: capture rate changed during a partial frame")
	}
	c.inputRate = rate
	frameBytes := rate / 1000 * localFrameMs * 2
	data := frame.Bytes
	for len(data) > 0 {
		var source []byte
		if len(c.pending) != 0 || len(data) < frameBytes {
			n := min(len(data), frameBytes-len(c.pending))
			c.pending = append(c.pending, data[:n]...)
			data = data[n:]
			if len(c.pending) < frameBytes {
				return nil
			}
			source, c.pending = c.pending, c.pending[:0]
		} else {
			source, data = data[:frameBytes], data[frameBytes:]
		}
		// ResamplePCM16Mono also makes an owned copy at native rate.
		payload := ResamplePCM16Mono(source, rate, localSampleRate)
		select {
		case c.input <- payload:
		case <-ctx.Done():
			return ctx.Err()
		case <-c.ctx.Done():
			return ErrSessionClosed
		}
	}
	return nil
}

func (c *localConn) SendText(ctx context.Context, text string) error {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if c.closed.Load() {
		return ErrSessionClosed
	}
	c.startResponse("", text)
	return nil
}

func (c *localConn) Cancel(_ context.Context, _ session.BargeInReason, responseID string) error {
	c.stopActive(responseID)
	return nil
}

func (c *localConn) Close() error {
	if c.closed.Swap(true) {
		return nil
	}
	// The context stops the reader and any pending response. The input
	// channel has concurrent senders, so closing it here would race a send.
	c.cancel()
	c.stopActive("")
	c.wg.Wait()
	return nil
}

func (c *localConn) run() {
	defer c.wg.Done()
	var rec RecognizerSession
	defer func() {
		if rec != nil {
			_ = rec.Close()
		}
	}()
	turnExtended := false
	lastPartial := ""
	var preRoll [][]byte
	var speechOnset time.Time
	for {
		select {
		case <-c.ctx.Done():
			return
		case frame := <-c.input:
			at := c.clock().UTC()
			trans := c.vad.Process(frame, at)
			if !c.vad.Speaking() && trans == nil {
				if c.vad.voicedMs == 0 {
					preRoll = nil
				} else {
					// SendAudio already copied this frame. Retain exactly
					// the onset frames required for VAD confirmation.
					if len(preRoll) == 0 {
						speechOnset = at
					}
					preRoll = append(preRoll, frame)
				}
				continue
			}
			if trans != nil && trans.Kind == "speech_start" {
				if len(preRoll) == 0 {
					speechOnset = at
				}
				turnExtended = false
				lastPartial = ""
				c.emit(session.SessionEvent{Type: session.EventVAD, VAD: &session.VADEvent{State: session.VADSpeechStart, SpeechStartAt: speechOnset, LastVoiceAt: at}, EmittedAt: at})
				// Do not wait for a new recognizer handshake to stop speaking.
				if b, ok := c.sink.(BargeInSink); ok {
					b.RequestBargeIn(session.BargeInVAD)
				}
				c.stopActive("") // also cancel a response awaiting its first frame
				var err error
				rec, err = c.chain.cfg.Recognizer.Start(c.ctx, c.request)
				if err != nil {
					preRoll = nil
					c.providerError(c.ctx, "recognizer", err)
					continue
				}
			}
			if trans != nil && trans.Kind == "speech_end" {
				// Hold one natural pause after a conjunction or comma.
				if !turnExtended && rec != nil && transcriptLooksUnfinished(rec.Partial()) {
					turnExtended = true
					c.vad.Reopen()
				} else {
					c.emit(session.SessionEvent{Type: session.EventVAD, VAD: &session.VADEvent{State: session.VADSpeechEnd, SpeechStartAt: speechOnset, LastVoiceAt: trans.LastVoiceAt}, EmittedAt: at})
					if rec != nil {
						text, err := rec.Finish()
						_ = rec.Close()
						rec = nil
						if err != nil {
							c.providerError(c.ctx, "recognizer", err)
						} else if text = strings.TrimSpace(text); text != "" {
							c.emit(session.SessionEvent{Type: session.EventTranscriptFinal, TranscriptFinal: &session.TranscriptFinal{
								Text: text, DurationSeconds: at.Sub(speechOnset).Seconds(),
							}})
							c.startResponse(text, "")
						}
					}
					continue
				}
			}
			if rec == nil {
				continue
			}
			var acceptErr error
			for _, onset := range preRoll {
				if acceptErr = rec.Accept(onset); acceptErr != nil {
					break
				}
			}
			preRoll = nil
			if acceptErr == nil {
				acceptErr = rec.Accept(frame)
			}
			if acceptErr != nil {
				// A partial input must not become a successful, truncated turn.
				_ = rec.Close()
				rec = nil
				c.providerError(c.ctx, "recognizer", acceptErr)
				continue
			}
			if p := strings.TrimSpace(rec.Partial()); p != "" && p != lastPartial {
				lastPartial = p
				c.emit(session.SessionEvent{Type: session.EventTranscriptDelta, TranscriptDelta: &session.TranscriptDelta{Text: p}})
			}
		}
	}
}

func (c *localConn) providerError(ctx context.Context, source string, err error) {
	if ctx.Err() == nil {
		c.emit(session.SessionEvent{Type: session.EventProviderError, ProviderError: &session.ProviderError{Message: source + ": " + err.Error()}})
	}
}

func transcriptLooksUnfinished(text string) bool {
	t := strings.TrimSpace(strings.ToLower(text))
	if t == "" {
		return false
	}
	if strings.HasSuffix(t, ",") || strings.HasSuffix(t, ";") || strings.HasSuffix(t, ":") || strings.HasSuffix(t, "-") || strings.HasSuffix(t, "—") {
		return true
	}
	if strings.HasSuffix(t, ".") || strings.HasSuffix(t, "?") || strings.HasSuffix(t, "!") {
		return false
	}
	fields := strings.Fields(t)
	if len(fields) == 0 {
		return false
	}
	last := strings.Trim(fields[len(fields)-1], ".,!?;:\"'")
	switch last {
	case "and", "but", "so", "because", "or", "with", "that", "for", "to", "of", "the", "a", "an", "my", "your", "our", "their", "is", "are", "was", "were", "if", "when", "while", "which", "who", "then", "um", "uh":
		return true
	}
	return false
}

func (c *localConn) stopPending() {
	c.respMu.Lock()
	defer c.respMu.Unlock()
	if c.active != nil && c.active.lastFrameAt.IsZero() {
		c.active.cancel()
		c.active = nil
	}
}

func (c *localConn) stopActive(responseID string) {
	c.respMu.Lock()
	active := c.active
	if active == nil || (responseID != "" && active.id != responseID) {
		c.respMu.Unlock()
		return
	}
	c.active = nil
	c.respMu.Unlock()
	active.cancel()
	if tl, ok := c.sink.(TimelineSink); ok && !active.lastFrameAt.IsZero() {
		tl.RecordPlaybackStop(active.lastFrameAt)
	}
}

func (c *localConn) emit(evt session.SessionEvent) {
	if evt.EventID == "" {
		evt.EventID = uuid.NewString()
	}
	if evt.EmittedAt.IsZero() {
		evt.EmittedAt = c.clock().UTC()
	}
	c.sink.Emit(Event{Value: evt})
}

func (c *localConn) startResponse(transcript, fixedText string) {
	c.respMu.Lock()
	defer c.respMu.Unlock()
	if c.closed.Load() || c.ctx.Err() != nil {
		return
	}
	if c.active != nil {
		c.active.cancel()
	}
	ctx, cancel := context.WithCancel(c.ctx)
	active := &localActiveResponse{id: uuid.NewString(), cancel: cancel}
	c.active = active
	c.wg.Add(1)
	go c.respond(ctx, active, transcript, fixedText)
}

func (c *localConn) respond(ctx context.Context, active *localActiveResponse, transcript, text string) {
	defer c.wg.Done()
	defer active.cancel()
	started := false
	status := "failed"
	defer func() {
		c.respMu.Lock()
		if c.active == active {
			c.active = nil
		}
		c.respMu.Unlock()
		if !started {
			return
		}
		if ctx.Err() != nil {
			status = "interrupted"
		}
		if status == "complete" || status == "interrupted" {
			c.historyMu.Lock()
			c.history = append(c.history, Turn{User: transcript, Assistant: text, At: c.clock().UTC()})
			c.historyMu.Unlock()
		}
		c.emit(session.SessionEvent{Type: session.EventAudioResponseFinished, AudioResponseFinished: &session.AudioResponse{ResponseID: active.id, Status: status}})
	}()
	if text == "" {
		var err error
		text, err = c.responder.Respond(ctx, c.request, transcript, c.History())
		if err != nil {
			c.providerError(ctx, "responder", err)
			return
		}
	}
	text = strings.TrimSpace(text)
	if text == "" || ctx.Err() != nil {
		return
	}
	stream, err := c.chain.cfg.Synthesizer.Start(ctx, c.request, text)
	if err != nil {
		c.providerError(ctx, "synthesizer", err)
		return
	}
	defer stream.Close()
	outputRate := int32(localSampleRate)
	if reporter, ok := stream.(interface{ SampleRate() int32 }); ok {
		if reported := reporter.SampleRate(); reported > 0 {
			outputRate = reported
		}
	}
	pacing := time.Duration(c.chain.cfg.PlaybackFramePacingMs) * time.Millisecond
	timer := time.NewTimer(pacing)
	defer timer.Stop()
	for seq := uint64(0); ; seq++ {
		frame, more, err := stream.Next(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			c.providerError(ctx, "synthesizer", err)
			return
		}
		if !more {
			if started {
				status = "complete"
			} else {
				c.providerError(ctx, "synthesizer", errors.New("no audio returned"))
			}
			return
		}
		// Response latency includes synthesis through the first playable frame.
		if !started {
			started = true
			c.emit(session.SessionEvent{Type: session.EventAssistantDelta, AssistantDelta: &session.AssistantDelta{Text: text}})
			c.emit(session.SessionEvent{Type: session.EventAudioResponseStarted, AudioResponseStarted: &session.AudioResponse{ResponseID: active.id}})
			c.emit(session.SessionEvent{Type: session.EventAssistantFinal, AssistantFinal: &session.AssistantFinal{Text: text, HadAudio: true}})
		}
		c.respMu.Lock()
		if c.active != active {
			c.respMu.Unlock()
			return
		}
		active.lastFrameAt = c.clock().UTC()
		c.emit(session.SessionEvent{
			Type:        session.EventAudioOutput,
			AudioOutput: &session.AudioFrame{Bytes: append([]byte(nil), frame...), Format: "pcm16", SampleRate: outputRate, Sequence: seq, ResponseID: active.id},
		})
		c.respMu.Unlock()
		timer.Reset(pacing)
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}

// History returns a copy of the retained conversation context for evidence.
func (c *localConn) History() []Turn {
	c.historyMu.Lock()
	defer c.historyMu.Unlock()
	return append([]Turn(nil), c.history...)
}
