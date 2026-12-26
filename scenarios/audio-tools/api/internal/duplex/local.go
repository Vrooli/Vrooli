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
		input: make(chan []byte, 256), done: make(chan struct{}),
		vad: NewEnergyVAD(c.cfg.VAD), clock: c.clock,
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
	done      chan struct{}
	wg        sync.WaitGroup
	vad       *EnergyVAD
	clock     func() time.Time
	recMu     sync.Mutex
	rec       RecognizerSession
	responder Responder

	respMu    sync.Mutex
	active    *localActiveResponse
	respSeq   int
	closed    atomic.Bool
	historyMu sync.Mutex
	history   []Turn

	// lastFrameAt is the timestamp of the most recent emitted assistant frame.
	lastFrameMu sync.Mutex
	lastFrameAt time.Time
}

type localActiveResponse struct {
	gen       uint64
	id        string
	cancel    chan struct{}
	stream    SpeechStream
	closeOnce sync.Once
}

func (a *localActiveResponse) stop() {
	a.closeOnce.Do(func() { close(a.cancel) })
	if a.stream != nil {
		a.stream.Cancel()
	}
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
	payload := append([]byte(nil), frame.Bytes...)
	select {
	case c.input <- payload:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-c.ctx.Done():
		return ErrSessionClosed
	}
}

func (c *localConn) SendText(ctx context.Context, text string) error {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if c.closed.Load() {
		return ErrSessionClosed
	}
	go c.respond("", text)
	return nil
}

func (c *localConn) Cancel(_ context.Context, reason session.BargeInReason, _ string) error {
	c.stopActive(reason)
	return nil
}

func (c *localConn) Close() error {
	if c.closed.Swap(true) {
		return nil
	}
	c.cancel()
	c.stopActive(session.BargeInExplicit)
	close(c.input)
	<-c.done
	c.recMu.Lock()
	if c.rec != nil {
		_ = c.rec.Close()
		c.rec = nil
	}
	c.recMu.Unlock()
	return nil
}

func (c *localConn) run() {
	defer c.wg.Done()
	defer close(c.done)
	inTurn := false
	turnExtended := false
	lastPartial := ""
	var preRoll [][]byte
	var preRollStart time.Time
	var speechOnset time.Time
	for {
		select {
		case <-c.ctx.Done():
			return
		case frame, ok := <-c.input:
			if !ok {
				return
			}
			at := c.clock().UTC()
			voiced := c.vad.VoicedFrame(frame)
			if !inTurn && !c.vad.Speaking() {
				if voiced {
					if len(preRoll) == 0 {
						preRollStart = at
					}
					preRoll = append(preRoll, append([]byte(nil), frame...))
					if len(preRoll) > 8 {
						preRoll = preRoll[len(preRoll)-8:]
					}
				} else {
					preRoll = nil
					preRollStart = time.Time{}
				}
			}
			trans := c.vad.Process(frame, at)
			fedCurrent := false
			if trans != nil {
				switch trans.Kind {
				case "speech_start":
					hadActive := c.hasActive()
					rec, err := c.chain.cfg.Recognizer.Start(c.ctx, c.request)
					if err != nil {
						c.emit(session.SessionEvent{Type: session.EventProviderError, ProviderError: &session.ProviderError{Message: "recognizer: " + err.Error()}})
						continue
					}
					c.recMu.Lock()
					if c.rec != nil {
						_ = c.rec.Close()
					}
					c.rec = rec
					c.recMu.Unlock()
					// Feed the voiced pre-roll frames captured before VAD
					// confirmation so the recognizer sees the utterance from
					// its true first frame.
					for _, pf := range preRoll {
						_ = rec.Accept(pf)
					}
					onset := preRollStart
					if onset.IsZero() {
						onset = at
					}
					speechOnset = onset
					preRoll = nil
					preRollStart = time.Time{}
					inTurn = true
					turnExtended = false
					fedCurrent = true
					lastPartial = ""
					c.emit(session.SessionEvent{Type: session.EventVAD, VAD: &session.VADEvent{State: session.VADSpeechStart, SpeechStartAt: onset, LastVoiceAt: at}, EmittedAt: trans.At})
					if hadActive {
						if b, ok := c.sink.(BargeInSink); ok {
							b.RequestBargeIn(session.BargeInVAD)
						}
						// Idempotent fallback: ensure playback stops even if
						// the session had no in-flight marker.
						c.stopActive(session.BargeInVAD)
					}
				case "speech_end":
					// Continuation-aware endpointing: a natural pause after a comma or
					// conjunction is not the end of the caller's turn. Hold the turn
					// open once and wait a full silence window for the continuation.
					if !turnExtended && c.holdForContinuation() {
						turnExtended = true
						c.vad.Reopen()
						trans = nil
						break
					}
					c.emit(session.SessionEvent{Type: session.EventVAD, VAD: &session.VADEvent{State: session.VADSpeechEnd, SpeechStartAt: speechOnset, LastVoiceAt: trans.LastVoiceAt}, EmittedAt: trans.At})
				}
			}
			if inTurn && c.vad.Speaking() && !fedCurrent {
				c.recMu.Lock()
				rec := c.rec
				c.recMu.Unlock()
				if rec != nil {
					_ = rec.Accept(frame)
					if p := strings.TrimSpace(rec.Partial()); p != "" && p != lastPartial {
						lastPartial = p
						c.emit(session.SessionEvent{Type: session.EventTranscriptDelta, TranscriptDelta: &session.TranscriptDelta{Text: p}})
					}
				}
			}
			if trans != nil && trans.Kind == "speech_end" {
				inTurn = false
				preRoll = nil
				c.recMu.Lock()
				rec := c.rec
				c.rec = nil
				c.recMu.Unlock()
				if rec != nil {
					text, err := rec.Finish()
					_ = rec.Close()
					if err != nil && !errors.Is(err, context.Canceled) {
						c.emit(session.SessionEvent{Type: session.EventProviderError, ProviderError: &session.ProviderError{Message: err.Error()}})
						continue
					}
					text = strings.TrimSpace(text)
					if text != "" {
						c.emit(session.SessionEvent{Type: session.EventTranscriptFinal, TranscriptFinal: &session.TranscriptFinal{
							Text: text, DurationSeconds: trans.At.Sub(c.vad.speechStartAt).Seconds(),
						}})
						go c.respond(text, "")
					}
				}
			}
		}
	}
}

// holdForContinuation reports whether the recognizer's current partial looks
// mid-utterance (trailing comma/conjunction) so one silence transition should
// be deferred rather than cutting the caller off mid-sentence.
func (c *localConn) holdForContinuation() bool {
	c.recMu.Lock()
	rec := c.rec
	c.recMu.Unlock()
	if rec == nil {
		return false
	}
	return transcriptLooksUnfinished(rec.Partial())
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

func (c *localConn) hasActive() bool {
	c.respMu.Lock()
	defer c.respMu.Unlock()
	return c.active != nil
}

func (c *localConn) stopActive(reason session.BargeInReason) {
	c.respMu.Lock()
	active := c.active
	c.active = nil
	c.respMu.Unlock()
	if active != nil {
		active.stop()
		c.lastFrameMu.Lock()
		last := c.lastFrameAt
		c.lastFrameMu.Unlock()
		if last.IsZero() {
			last = c.clock().UTC()
		}
		if tl, ok := c.sink.(TimelineSink); ok {
			tl.RecordPlaybackStop(last)
		}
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

func (c *localConn) respond(transcript string, fixedText string) {
	if c.ctx.Err() != nil || c.closed.Load() {
		return
	}
	text := fixedText
	if text == "" {
		c.historyMu.Lock()
		hist := append([]Turn(nil), c.history...)
		c.historyMu.Unlock()
		var err error
		text, err = c.responder.Respond(c.ctx, c.request, transcript, hist)
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				c.emit(session.SessionEvent{Type: session.EventProviderError, ProviderError: &session.ProviderError{Message: "responder: " + err.Error()}})
			}
			return
		}
	}
	text = strings.TrimSpace(text)
	if text == "" || c.ctx.Err() != nil || c.closed.Load() {
		return
	}
	// A new response supersedes any prior generation still playing.
	if c.hasActive() {
		c.stopActive(session.BargeInExplicit)
	}
	stream, err := c.chain.cfg.Synthesizer.Start(c.ctx, c.request, text)
	if err != nil {
		c.emit(session.SessionEvent{Type: session.EventProviderError, ProviderError: &session.ProviderError{Message: "synthesizer: " + err.Error()}})
		return
	}
	c.respMu.Lock()
	c.respSeq++
	active := &localActiveResponse{id: uuid.NewString(), gen: uint64(c.respSeq), cancel: make(chan struct{}), stream: stream}
	c.active = active
	c.respMu.Unlock()

	c.emit(session.SessionEvent{Type: session.EventAssistantDelta, AssistantDelta: &session.AssistantDelta{Text: text}})
	c.lastFrameMu.Lock()
	c.lastFrameAt = time.Time{}
	c.lastFrameMu.Unlock()

	// Wait for the first synthesized frame before announcing response start:
	// response latency must include the synthesizer's first-frame delay.
	first, ok, err := stream.Next(c.ctx)
	if err != nil || !ok {
		c.finishResponse(active, text, transcript, "failed")
		return
	}
	select {
	case <-active.cancel:
		c.finishResponse(active, text, transcript, "interrupted")
		return
	case <-c.ctx.Done():
		c.finishResponse(active, text, transcript, "closed")
		return
	default:
	}
	c.emit(session.SessionEvent{Type: session.EventAudioResponseStarted, AudioResponseStarted: &session.AudioResponse{ResponseID: active.id}})
	c.emit(session.SessionEvent{Type: session.EventAssistantFinal, AssistantFinal: &session.AssistantFinal{Text: text, HadAudio: true}})

	pacing := time.Duration(c.chain.cfg.PlaybackFramePacingMs) * time.Millisecond
	outputRate := int32(localSampleRate)
	if reporter, ok := stream.(interface{ SampleRate() int32 }); ok {
		if reported := reporter.SampleRate(); reported > 0 {
			outputRate = reported
		}
	}
	seq := uint64(0)
	frame := first
	status := "complete"
	emitFrame := func(b []byte) bool {
		c.respMu.Lock()
		defer c.respMu.Unlock()
		if c.active != active {
			return false
		}
		at := c.clock().UTC()
		c.lastFrameMu.Lock()
		c.lastFrameAt = at
		c.lastFrameMu.Unlock()
		c.emit(session.SessionEvent{
			Type:        session.EventAudioOutput,
			AudioOutput: &session.AudioFrame{Bytes: append([]byte(nil), b...), Format: "pcm16", SampleRate: outputRate, Sequence: seq, IsFinal: false, ResponseID: active.id},
		})
		seq++
		return true
	}
	timer := time.NewTimer(pacing)
	defer timer.Stop()
	for {
		// Check cancellation immediately before emitting each frame.
		select {
		case <-active.cancel:
			status = "interrupted"
			goto done
		case <-c.ctx.Done():
			status = "closed"
			goto done
		default:
		}
		if !emitFrame(frame) {
			status = "interrupted"
			goto done
		}
		// Wait the frame duration while watching for barge-in so playback
		// stops promptly rather than after the next frame boundary.
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(pacing)
		select {
		case <-active.cancel:
			status = "interrupted"
			goto done
		case <-c.ctx.Done():
			status = "closed"
			goto done
		case <-timer.C:
		}
		next, more, err2 := stream.Next(c.ctx)
		if err2 != nil {
			status = "failed"
			goto done
		}
		if !more {
			break
		}
		frame = next
	}
done:
	c.finishResponse(active, text, transcript, status)
}

func (c *localConn) finishResponse(active *localActiveResponse, text, transcript, status string) {
	// Only the still-active generation may emit its terminal event; an older
	// superseded generation must not clobber the current one.
	c.respMu.Lock()
	if c.active == active {
		c.active = nil
	}
	c.respMu.Unlock()
	if active.stream != nil {
		_ = active.stream.Close()
	}
	c.emit(session.SessionEvent{Type: session.EventAudioResponseFinished, AudioResponseFinished: &session.AudioResponse{ResponseID: active.id, Status: status}})
	if status == "complete" || status == "interrupted" {
		c.historyMu.Lock()
		if transcript != "" || text != "" {
			c.history = append(c.history, Turn{User: transcript, Assistant: text, At: c.clock().UTC()})
		}
		c.historyMu.Unlock()
	}
}

// History returns a copy of the retained conversation context for evidence.
func (c *localConn) History() []Turn {
	c.historyMu.Lock()
	defer c.historyMu.Unlock()
	return append([]Turn(nil), c.history...)
}
