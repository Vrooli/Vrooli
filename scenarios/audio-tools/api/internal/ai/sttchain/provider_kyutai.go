package sttchain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"audio-tools/internal/httpc"
	"audio-tools/internal/modelcatalog"
	"audio-tools/internal/providercatalog"

	"github.com/vrooli/api-core/schedule"
)

// kyutaiDrainTimeout bounds how long the reader is given to receive the
// server's flush/done after an end marker is sent on a cancelled session. The
// measured kyutai flush lag is ~0.07s (RTF 0.13), so this is generous; it only
// exists so a wedged backend cannot hang teardown forever.
const kyutaiDrainTimeout = 5 * time.Second

// Health metadata is a small local contract; bound it so a malformed resource
// response cannot make routine capability checks grow with an untrusted body.
const kyutaiMaxHealthResponseBytes = 64 << 10

// kyutaiMaxInFlightBatches bounds raw PCM accepted by the resource but not yet
// decoded. It preserves WebSocket control-frame liveness under deterministic
// replay instead of relying on socket-buffer growth as an implicit queue.
const kyutaiMaxInFlightBatches = 8

// KyutaiProvider is the reusable Local-tier adapter for native streaming STT
// engines such as resources/kyutai-stt and sherpa-onnx. Unlike the Whisper
// LocalProvider (batch), native streaming engines declare Traits{Stream:true,
// Strategies:[passthrough]} so the selector pairs it with the Passthrough
// strategy and the Segmenter skips its own VAD chunking. Both engines are
// Local-tier; the chain distinguishes them via StreamStart.EngineID.
//
// The adapter speaks the stable Vrooli WebSocket contract (documented by each
// resource), not an upstream vendor protocol. Contract:
//   - client TEXT  {"type":"start","sample_rate":16000,"language":"en"}
//   - client BINARY frames: canonical PCM s16le, 16 kHz, mono
//   - client TEXT  {"type":"end"}
//   - server TEXT  {"type":"partial","text":...,"segment_local":true}
//     {"type":"segment","text":...,"start_ms":..,"end_ms":..}
//     {"type":"processed","processed_batches":N}
//     {"type":"done"} | {"type":"error","message":...}
//
// seam: KyutaiProvider is a sttchain.Provider (SEAMS.md row
// "sttchain.Provider"). Production wires it from bootstrap with the resource
// base URL resolved via the env discovery exports; tests inject StreamEndpoint
// pointed at internal/testutil/vendorws.NewKyutaiServer.
type KyutaiProvider struct {
	// BaseURL is the resource HTTP base (e.g. http://localhost:8092),
	// resolved from the KYUTAI_STT_URL discovery export. /health and /v1/info
	// are probed on it; the WS stream URL is derived (http->ws + /v1/stream).
	BaseURL string
	// StreamEndpoint overrides the derived ws:// stream URL — tests point it
	// at a vendorws fake (rewritten ws://). Empty uses the derived URL.
	StreamEndpoint string
	// ModelID is the engine model identifier reported by Model(); resolved at
	// construction from the manifest/env. Empty falls back to "kyutai".
	ModelID string
	// ProviderID lets this stable WS adapter serve another native streaming
	// resource without duplicating its bounded backpressure implementation.
	ProviderID           string
	HealthPath           string
	Doer                 httpc.Doer
	Clock                schedule.Clock
	compositionSHA256    string
	segmentLocalPartials bool
}

// sentChunkQueue maps the resource's absolute processed-batches cursor back to
// the captured chunk that owns that coverage. Once the resource acknowledges a
// prefix, the audio bytes in that prefix are no longer needed by the adapter and
// must be released. Keeping the entire session history here turns a long-form
// stream into an unbounded heap, even though the wire protocol has a bounded
// in-flight window.
type sentChunkQueue struct {
	chunks []AudioChunk
	base   int64
}

func (q *sentChunkQueue) append(chunk AudioChunk) {
	q.chunks = append(q.chunks, chunk)
}

func (q *sentChunkQueue) acknowledge(processed int64) (AudioChunk, bool) {
	if processed <= q.base || processed > q.base+int64(len(q.chunks)) {
		return AudioChunk{}, false
	}
	index := int(processed - q.base - 1)
	chunk := q.chunks[index]
	for i := 0; i <= index; i++ {
		q.chunks[i] = AudioChunk{}
	}
	q.chunks = q.chunks[index+1:]
	q.base = processed
	if len(q.chunks) == 0 {
		q.chunks = nil
	}
	return chunk, true
}

func (q *sentChunkQueue) retained() int { return len(q.chunks) }

// NewKyutaiProvider constructs the Kyutai adapter for the given resource base
// URL. baseURL is the http(s) base; the WS stream URL is derived from it.
func NewKyutaiProvider(baseURL string) *KyutaiProvider {
	return &KyutaiProvider{
		BaseURL:    baseURL,
		ModelID:    kyutaiModelID(),
		ProviderID: "kyutai",
		HealthPath: "/health",
		Doer:       httpc.DefaultDoer(),
		Clock:      schedule.System(),
	}
}

// NewSherpaProvider constructs the shared stable streaming adapter for the
// native sherpa-onnx resource. Only resource identity, health path, and model
// provenance vary; the wire contract remains the same Vrooli stream contract.
func NewSherpaProvider(baseURL string) *KyutaiProvider {
	const engineID = "sherpa-streaming"
	catalog := modelcatalog.Default()
	model := strings.TrimSpace(os.Getenv("AUDIO_SHERPA_MODEL_ID"))
	if model == "" {
		declared, err := catalog.DefaultForEngine(modelcatalog.CapabilitySTT, engineID, "", modelcatalog.Platform{})
		if err != nil {
			baseURL = ""
		}
		model = declared.RuntimeModelID
	}
	var composition string
	if declared, ok := catalog.ByEngineModelID(engineID, model); ok && declared.RuntimeCompositionSHA256 != "" {
		model = declared.RuntimeModelID
		composition = declared.RuntimeCompositionSHA256
	}
	id, _ := providercatalog.ProviderIDForEngine(engineID)
	provider, _ := providercatalog.ByID(id)
	var healthPath string
	if provider.HealthProbe != nil {
		healthPath = provider.HealthProbe.LivenessPath
	}
	return &KyutaiProvider{
		BaseURL: baseURL, ModelID: model, ProviderID: engineID,
		HealthPath: healthPath, Doer: httpc.DefaultDoer(), Clock: schedule.System(),
		compositionSHA256:    composition,
		segmentLocalPartials: true,
	}
}

func (p *KyutaiProvider) providerID() string {
	if p == nil || p.ProviderID == "" {
		return "kyutai"
	}
	return p.ProviderID
}

// kyutaiModelID is explicit runtime provenance, not the engine id. Operators
// overriding the resource model must export AUDIO_KYUTAI_MODEL_ID alongside
// the resource configuration; promotion evidence then cannot cross that model
// boundary. The bundled resource's declared default is used otherwise.
func kyutaiModelID() string {
	if raw, configured := os.LookupEnv("AUDIO_KYUTAI_MODEL_ID"); configured && strings.TrimSpace(raw) != "" {
		model := strings.TrimSpace(raw)
		return model
	}
	if raw, configured := os.LookupEnv("KYUTAI_STT_HF_REPO"); configured && strings.TrimSpace(raw) != "" {
		model := strings.TrimSpace(raw)
		return model
	}
	return "kyutai/stt-1b-en_fr"
}

func (p *KyutaiProvider) Type() ProviderTier { return TierLocal }

func (p *KyutaiProvider) Model() string {
	if p == nil || p.ModelID == "" {
		return "kyutai"
	}
	return p.ModelID
}

// StreamCompositionError means an attached recognizer is reachable and has
// loaded a model, but cannot serve the attested model selected by Audio Tools.
type StreamCompositionError struct {
	ModelID            string
	MissingAttestation bool
}

func (e *StreamCompositionError) Error() string {
	if e.MissingAttestation {
		return fmt.Sprintf("The attached recognizer has a model loaded but did not report the required composition for %s. Use an attachment that reports the selected model composition.", e.ModelID)
	}
	return fmt.Sprintf("The attached recognizer loaded a different model composition than %s. Attach the selected model or configure Audio Tools for the loaded model.", e.ModelID)
}

func (p *KyutaiProvider) compositionError(observed string) error {
	return &StreamCompositionError{ModelID: p.Model(), MissingAttestation: observed == ""}
}

func (p *KyutaiProvider) IsAvailable(ctx context.Context) bool {
	return p.streamReadiness(ctx) == nil
}

// streamReadiness uses the same read-only resource probe for availability and
// attestation. Only the catalog-selected model name can leave the probe.
func (p *KyutaiProvider) streamReadiness(ctx context.Context) error {
	if p == nil || p.BaseURL == "" || p.Doer == nil {
		return ErrStreamingUnavailable
	}
	healthPath := p.HealthPath
	if healthPath == "" {
		healthPath = "/health"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.endpoint(healthPath), nil)
	if err != nil {
		return ErrStreamingUnavailable
	}
	resp, err := p.Doer.Do(req)
	if err != nil {
		return ErrStreamingUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ErrStreamingUnavailable
	}
	var body struct {
		Status               string `json:"status"`
		ModelLoaded          bool   `json:"model_loaded"`
		StreamingModelLoaded bool   `json:"streaming_model_loaded"`
		StreamingComposition string `json:"streaming_composition_sha256"`
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, kyutaiMaxHealthResponseBytes+1))
	if err != nil || len(data) > kyutaiMaxHealthResponseBytes {
		return ErrStreamingUnavailable
	}
	if err := json.Unmarshal(data, &body); err != nil {
		return ErrStreamingUnavailable
	}
	if p.compositionSHA256 != "" {
		if !body.StreamingModelLoaded {
			return ErrStreamingUnavailable
		}
		if body.StreamingComposition != p.compositionSHA256 {
			return p.compositionError(body.StreamingComposition)
		}
		return nil
	}
	if !body.StreamingModelLoaded && !body.ModelLoaded {
		return ErrStreamingUnavailable
	}
	return nil
}

// IsServiceable is the read-only liveness probe used by inventory and engine
// selection. Unlike Whisper recovery, this health request never changes the
// backing resource lifecycle.
func (p *KyutaiProvider) IsServiceable(ctx context.Context) bool { return p.IsAvailable(ctx) }

// Transcribe is unsupported: Kyutai is a streaming-only engine. The unary
// chain never reaches it (the Local unary slot is always Whisper); this guards
// against a future caller wiring Kyutai into a batch path by mistake.
func (p *KyutaiProvider) Transcribe(_ context.Context, _ Request) (*Result, error) {
	return nil, fmt.Errorf("audio-tools/sttchain: %s is a streaming-only engine; use TranscribeStreaming", p.providerID())
}

// Traits declares Kyutai as native-streaming, Passthrough-only. The manifest
// (internal/sttengine) is the authority on strategy eligibility; this mirrors
// it so the selector's provider-traits fallback path stays correct when no
// registry is wired (tests).
func (p *KyutaiProvider) Traits() ProviderTraits {
	return ProviderTraits{
		Batch:                   false,
		Stream:                  true,
		Strategies:              []StrategyKind{StrategyPassthrough},
		BackendAcknowledgements: true,
	}
}

// TranscribeStreaming waits for the first canonical-PCM chunk before opening
// the resource WS, then sends the start header, pumps chunks as binary frames,
// sends the end marker when chunks close, and translates the resource's JSON
// event frames into StreamEvents. Zero-audio sessions complete without dialing
// kyutai, so browser pre-connects never contend for the single-session model
// lock.
func (p *KyutaiProvider) TranscribeStreaming(ctx context.Context, start StreamStart, chunks <-chan AudioChunk) (<-chan StreamEvent, error) {
	if p == nil || p.BaseURL == "" {
		return nil, fmt.Errorf("audio-tools/sttchain: %s provider not configured", p.providerID())
	}
	streamURL := p.StreamEndpoint
	if streamURL == "" {
		streamURL = p.streamURL()
	}
	events := make(chan StreamEvent, 16)
	model := p.Model()
	providerID := p.providerID()
	go func() {
		first, ok := awaitFirstAudioChunk(ctx, chunks)
		if !ok {
			events <- StreamEvent{Kind: StreamEventDone, Done: &DoneEvent{
				LockedTier: TierLocal, ProviderID: providerID, ModelID: model,
			}}
			close(events)
			return
		}
		clock := p.Clock
		if clock == nil {
			clock = schedule.System()
		}
		requestStartedAt := clock.Now()
		requestLatencyMs := func() float64 {
			latency := clock.Now().Sub(requestStartedAt).Seconds() * 1000
			if latency < 0 {
				return 0
			}
			return latency
		}

		// Keep request values but deliberately detach cancellation for this short
		// dial. A request can cancel after its first PCM chunk is accepted and
		// before the socket exists; we must still establish the connection long
		// enough to send its terminal drain marker and retain Kyutai's tail.
		dialParent := ctx
		if !start.AbortOnCancel {
			dialParent = context.WithoutCancel(ctx)
		}
		dialCtx, dialCancel := context.WithTimeout(dialParent, kyutaiDrainTimeout)
		conn, _, err := websocket.DefaultDialer.DialContext(dialCtx, streamURL, nil)
		dialCancel()
		if err != nil {
			events <- StreamEvent{Kind: StreamEventError, Error: fmt.Errorf("kyutai: ws dial: %w", p.classifyRecognizerIO(ctx, err))}
			events <- StreamEvent{Kind: StreamEventDone, Done: &DoneEvent{
				LockedTier: TierLocal, ProviderID: providerID, ModelID: model,
			}}
			close(events)
			return
		}

		// The resource contract is fixed at canonical 16 kHz mono s16le and rejects
		// any other rate. Because Kyutai declares requires.pcm16kMono, the Segmenter
		// has already normalized the inbound chunks to canonical PCM before they
		// reach this adapter, so the wire rate is always 16000 regardless of the
		// session's original input rate hint.
		startMsg, _ := json.Marshal(struct {
			Type        string `json:"type"`
			SampleRate  int    `json:"sample_rate"`
			Language    string `json:"language"`
			Composition string `json:"composition_sha256,omitempty"`
		}{"start", 16000, start.Language, p.compositionSHA256})
		if err := conn.WriteMessage(websocket.TextMessage, startMsg); err != nil {
			_ = conn.Close()
			events <- StreamEvent{Kind: StreamEventError, Error: fmt.Errorf("kyutai: write start: %w", p.classifyRecognizerIO(ctx, err))}
			events <- StreamEvent{Kind: StreamEventDone, Done: &DoneEvent{
				LockedTier: TierLocal, ProviderID: providerID, ModelID: model,
			}}
			close(events)
			return
		}

		// streamDone is closed by the reader when it returns; the ctx watcher and
		// the writer select on it so neither outlives the session.
		streamDone := make(chan struct{})
		// The resource accepts the start control frame immediately but may place
		// the session in FIFO admission. Never push PCM while it is queued: the
		// upstream session ledger/browser journal is the replay authority, not a
		// resource socket buffer. The reader closes this only on an explicit
		// `ready` status.
		readyForAudio := make(chan struct{})
		var readyOnce sync.Once

		// DEDICATED WRITER. gorilla forbids concurrent writers, but serializing
		// writes behind a mutex meant a blocked WriteMessage (a stalled consumer)
		// was held WHILE LOCKED, so the cancel path's end marker could never be
		// sent and teardown wedged forever. Instead a single writer goroutine owns
		// all conn writes, fed by a buffered channel. NOTHING is held across a
		// blocking write, so the pump and the cancel watcher always make progress.
		type writeReq struct {
			mt    int
			data  []byte
			chunk *AudioChunk
		}
		writeCh := make(chan writeReq, 16)
		// The resource's processed_batches counter is an absolute count of
		// binary frames it has accepted and decoded. Keep the corresponding
		// chunk identities so the reader can acknowledge coverage only after
		// that backend confirmation, never merely when a local write is queued.
		var sentMu sync.Mutex
		var sentChunks sentChunkQueue
		acknowledgedBatches := int64(0)
		recordAudio := func(chunk AudioChunk) {
			sentMu.Lock()
			sentChunks.append(chunk)
			sentMu.Unlock()
		}
		credits := make(chan struct{}, kyutaiMaxInFlightBatches)
		for range kyutaiMaxInFlightBatches {
			credits <- struct{}{}
		}
		writerGone := make(chan struct{})
		send := func(mt int, data []byte, chunk *AudioChunk) bool {
			select {
			case writeCh <- writeReq{mt: mt, data: data, chunk: chunk}:
				return true
			case <-writerGone:
				return false
			case <-streamDone:
				return false
			}
		}
		var endOnce sync.Once
		sendEnd := func() {
			endOnce.Do(func() { send(websocket.TextMessage, []byte(`{"type":"end"}`), nil) })
		}
		go func(done <-chan struct{}) {
			defer close(writerGone)
			for {
				select {
				case req := <-writeCh:
					if req.chunk != nil {
						select {
						case <-credits:
						case <-done:
							return
						}
						recordAudio(*req.chunk)
					}
					if err := conn.WriteMessage(req.mt, req.data); err != nil {
						return
					}
				case <-done:
					return
				}
			}
		}(streamDone)

		// ctx watcher: DRAIN-THEN-CLOSE. Cancelling the session must not cold-close
		// the socket (that drops kyutai's flush and the trailing segment). Instead
		// enqueue the end marker so the server flushes, give the reader a bounded
		// window to receive that flush/done, and only then close the conn.
		go func() {
			select {
			case <-ctx.Done():
				if start.AbortOnCancel {
					_ = conn.Close()
					return
				}
				sendEnd()
				select {
				case <-streamDone:
				case <-time.After(kyutaiDrainTimeout):
				}
				_ = conn.Close()
			case <-streamDone:
			}
		}()

		// Legacy backends can receive the first chunk once the start header is
		// on the wire. The resource reads it from its bounded websocket receive
		// buffer while it completes admission, removing a readiness round-trip
		// from first-token latency. Hold all subsequent chunks until ready so a
		// queued session never accumulates unbounded audio at the resource.
		waitForReady := func() bool {
			select {
			case <-readyForAudio:
				return true
			case <-ctx.Done():
			case <-streamDone:
			}
			return false
		}
		go func(ctx context.Context) {
			if p.compositionSHA256 != "" && !waitForReady() {
				return
			}
			if !send(websocket.BinaryMessage, first.Audio, &first) {
				return
			}
			if !waitForReady() {
				return
			}
			for {
				select {
				case <-ctx.Done():
					return
				case ch, ok := <-chunks:
					if !ok {
						if !start.AbortOnCancel || ctx.Err() == nil {
							sendEnd()
						}
						return
					}
					if !send(websocket.BinaryMessage, ch.Audio, &ch) {
						return
					}
				}
			}
		}(ctx)

		// Reader: WS JSON frames -> StreamEvents. It intentionally does NOT bail on
		// ctx cancel: after a cancel the watcher has sent the end marker and the
		// server is flushing, so the reader must keep reading to deliver that
		// trailing segment + done. The watcher's bounded drain unblocks this read
		// if the backend wedges.
		defer close(events)
		defer close(streamDone)
		defer conn.Close()
		verified := p.compositionSHA256 == ""
		if !verified {
			_ = conn.SetReadDeadline(time.Now().Add(kyutaiDrainTimeout))
		}
		var finalText strings.Builder
		var resourceRefused bool
		segmentOrdinal := 0
		var processedBatches int64
		grantProcessedBatches := func(processed int64) {
			for processedBatches < processed {
				select {
				case credits <- struct{}{}:
					processedBatches++
				default:
					return
				}
			}
		}
		emitProcessedAcknowledgement := func(processed int64) bool {
			sentMu.Lock()
			if processed <= acknowledgedBatches || processed <= 0 {
				sentMu.Unlock()
				return false
			}
			chunk, ok := sentChunks.acknowledge(processed)
			if !ok {
				sentMu.Unlock()
				return false
			}
			acknowledgedBatches = processed
			sentMu.Unlock()
			events <- StreamEvent{Kind: StreamEventAcknowledgement, Acknowledgement: &AcknowledgementEvent{
				ReceivedSequence: int64(chunk.Sequence), ProcessedSequence: int64(chunk.Sequence),
				ReceivedEndSample: chunk.EndSample, ProcessedEndSample: chunk.EndSample,
			}}
			return true
		}
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				if !resourceRefused {
					err = p.classifyRecognizerIO(ctx, err)
				}
				events <- StreamEvent{Kind: StreamEventError, Error: fmt.Errorf("kyutai: unexpected websocket close before done: %w", err)}
				events <- StreamEvent{Kind: StreamEventDone, Done: &DoneEvent{
					FinalText: strings.TrimSpace(finalText.String()), LockedTier: TierLocal,
					ProviderID: providerID, ModelID: model,
				}}
				return
			}
			var msg struct {
				Type             string `json:"type"`
				Text             string `json:"text"`
				SegmentLocal     bool   `json:"segment_local"`
				StartMs          int64  `json:"start_ms"`
				EndMs            int64  `json:"end_ms"`
				Message          string `json:"message"`
				Code             string `json:"code"`
				Position         int32  `json:"position"`
				ProcessedBatches int64  `json:"processed_batches"`
				Composition      string `json:"composition_sha256"`
			}
			if err := json.Unmarshal(data, &msg); err != nil {
				continue
			}
			if !verified && msg.Type != "ready" && msg.Type != "queued" && msg.Type != "error" {
				events <- StreamEvent{Kind: StreamEventError, Error: fmt.Errorf("%s: recognizer emitted %q before composition verification", providerID, msg.Type)}
				return
			}
			switch msg.Type {
			case "processed":
				if emitProcessedAcknowledgement(msg.ProcessedBatches) {
					grantProcessedBatches(msg.ProcessedBatches)
				}
			case "queued":
				events <- StreamEvent{Kind: StreamEventSessionStatus, SessionStatus: &SessionStatusEvent{
					SessionID: start.SessionID, Generation: start.Generation, State: "queued", QueuePosition: msg.Position,
					RecoveryGuidance: "Audio is retained while waiting for the local decoder.",
				}}
			case "ready":
				if p.compositionSHA256 != "" && msg.Composition != p.compositionSHA256 {
					events <- StreamEvent{Kind: StreamEventError, Error: p.compositionError(msg.Composition)}
					return
				}
				if !verified {
					verified = true
					_ = conn.SetReadDeadline(time.Time{})
				}
				readyOnce.Do(func() { close(readyForAudio) })
				events <- StreamEvent{Kind: StreamEventSessionStatus, SessionStatus: &SessionStatusEvent{
					SessionID: start.SessionID, Generation: start.Generation, State: "ready",
					ProviderID: providerID, ModelID: model, ProviderTier: TierLocal,
				}}
			case "partial":
				if msg.Text != "" {
					// Partials are progress-only and explicitly droppable. Never let a
					// high-rate native stream fill the bounded downstream channel and
					// stop this reader from servicing resource ping/control frames or
					// receiving the following durable segment/done events.
					select {
					case events <- StreamEvent{Kind: StreamEventPartial, Partial: &PartialEvent{
						Text: msg.Text, SegmentLocal: p.segmentLocalPartials || msg.SegmentLocal,
					}}:
					default:
					}
				}
			case "segment":
				if msg.Text == "" {
					continue
				}
				if finalText.Len() > 0 {
					_ = finalText.WriteByte(' ')
				}
				_, _ = finalText.WriteString(msg.Text)
				segmentOrdinal++
				events <- StreamEvent{Kind: StreamEventSegment, Segment: &SegmentEvent{
					Text:             msg.Text,
					SegmentID:        fmt.Sprintf("%s:%d:%s:%d", start.SessionID, start.Generation, providerID, segmentOrdinal),
					Generation:       start.Generation,
					StartMs:          msg.StartMs,
					EndMs:            msg.EndMs,
					StartSample:      first.StartSample + msg.StartMs*16,
					EndSample:        first.StartSample + msg.EndMs*16,
					AlignmentQuality: "approximate",
					DetectedLanguage: start.Language,
					ProviderTier:     TierLocal,
					ProviderID:       providerID,
					ModelID:          model,
					LatencyMs:        requestLatencyMs(),
				}}
			case "error":
				resourceRefused = true
				if p.compositionSHA256 != "" && msg.Code == "composition_mismatch" {
					events <- StreamEvent{Kind: StreamEventError, Error: &StreamCompositionError{ModelID: p.Model()}}
					return
				}
				if msg.Code != "" {
					events <- StreamEvent{Kind: StreamEventError, Error: fmt.Errorf("kyutai: %s: %s", msg.Code, msg.Message)}
				} else {
					events <- StreamEvent{Kind: StreamEventError, Error: fmt.Errorf("kyutai: %s", msg.Message)}
				}
				if !verified {
					return
				}
			case "timed_out", "rejected":
				resourceRefused = true
				events <- StreamEvent{Kind: StreamEventSessionStatus, SessionStatus: &SessionStatusEvent{
					SessionID: start.SessionID, Generation: start.Generation, State: msg.Type,
					RecoveryGuidance: "Retained audio can be replayed through the configured recovery engine.",
				}}
				events <- StreamEvent{Kind: StreamEventError, Error: fmt.Errorf("kyutai: %s: %s", msg.Code, msg.Message)}
			case "done":
				events <- StreamEvent{Kind: StreamEventDone, Done: &DoneEvent{
					FinalText: strings.TrimSpace(finalText.String()), LockedTier: TierLocal,
					ProviderID: providerID, ModelID: model, LatencyMs: requestLatencyMs(),
				}}
				return
			}
		}
	}()
	return events, nil
}

func (p *KyutaiProvider) classifyRecognizerIO(ctx context.Context, err error) error {
	if p.compositionSHA256 == "" || ctx.Err() != nil {
		return err
	}
	var networkError *net.OpError
	if errors.As(err, &networkError) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		websocket.IsCloseError(err, websocket.CloseAbnormalClosure, websocket.CloseGoingAway, websocket.CloseServiceRestart) {
		return errors.Join(ErrNativeRecognizerInterrupted, err)
	}
	return err
}

func awaitFirstAudioChunk(ctx context.Context, chunks <-chan AudioChunk) (AudioChunk, bool) {
	select {
	case <-ctx.Done():
		return AudioChunk{}, false
	case ch, ok := <-chunks:
		if !ok || len(ch.Audio) == 0 {
			return AudioChunk{}, false
		}
		return ch, true
	}
}

func (p *KyutaiProvider) endpoint(path string) string {
	return strings.TrimRight(p.BaseURL, "/") + path
}

// streamURL derives the ws:// stream URL from the http(s) base URL.
func (p *KyutaiProvider) streamURL() string {
	base := strings.TrimRight(p.BaseURL, "/")
	switch {
	case strings.HasPrefix(base, "https://"):
		base = "wss://" + strings.TrimPrefix(base, "https://")
	case strings.HasPrefix(base, "http://"):
		base = "ws://" + strings.TrimPrefix(base, "http://")
	}
	return base + "/v1/stream"
}
