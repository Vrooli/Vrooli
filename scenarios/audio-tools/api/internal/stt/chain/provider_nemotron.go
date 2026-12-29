package sttchain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"audio-tools/internal/routejobs"

	"github.com/gorilla/websocket"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/httpc"
)

const (
	nemotronProviderID        = "nemotron-asr"
	nemotronProbeLimit        = 64 << 10
	nemotronEventLimit        = 2 << 20
	nemotronIOTimeout         = 5 * time.Second
	nemotronCommitIdleTimeout = 10 * time.Second
	nemotronCommitMaxTimeout  = 30 * time.Second
)

// NemotronProvider adapts the native NeMo-Speech.cpp ASR WebSocket. The
// model displayed by Audio Tools and the model name verified on the wire
// are separate identifiers.
type NemotronProvider struct {
	inferenceGate
	baseURL     *url.URL
	modelID     string
	servedModel string
	probe       httpc.Doer
}

func NewNemotronProvider(baseURL, runtimeModelID, servedModelID string) *NemotronProvider {
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") ||
		base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		base = nil
	}
	return &NemotronProvider{
		baseURL: base, modelID: strings.TrimSpace(runtimeModelID), servedModel: strings.TrimSpace(servedModelID),
		probe: httpc.NoRedirectDoer(3 * time.Second),
	}
}

func (p *NemotronProvider) Type() ProviderTier { return TierLocal }

func (p *NemotronProvider) Model() string { return p.modelID }

func (p *NemotronProvider) Traits() ProviderTraits {
	return ProviderTraits{Stream: true, Strategies: []StrategyKind{StrategyPassthrough}, BackendAcknowledgements: true}
}

func (p *NemotronProvider) Transcribe(_ context.Context, _ Request) (*Result, error) {
	return nil, fmt.Errorf("audio-tools/sttchain: %s requires a streaming session", nemotronProviderID)
}

func (p *NemotronProvider) endpoint(path string) url.URL {
	endpoint := *p.baseURL
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + path
	endpoint.RawPath = ""
	return endpoint
}

func (p *NemotronProvider) IsAvailable(ctx context.Context) bool { return p.IsServiceable(ctx) }

// IsServiceable probes the loaded model without changing resource lifecycle.
func (p *NemotronProvider) IsServiceable(ctx context.Context) bool {
	if p == nil || p.baseURL == nil || p.modelID == "" || p.servedModel == "" || ctx.Err() != nil {
		return false
	}
	endpoint := p.endpoint("/v1/models")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return false
	}
	resp, err := p.probe.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var models struct {
		Data []struct {
			ID         string `json:"id"`
			Capability string `json:"capability"`
			Streaming  bool   `json:"streaming"`
		} `json:"data"`
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, nemotronProbeLimit+1))
	if err != nil || len(body) > nemotronProbeLimit || json.Unmarshal(body, &models) != nil {
		return false
	}
	for _, model := range models.Data {
		if model.ID == p.servedModel && model.Capability == "transcription" && model.Streaming {
			return true
		}
	}
	return false
}

type nemotronMessage struct {
	Type      string   `json:"type"`
	Delta     string   `json:"delta"`
	Text      string   `json:"transcript"`
	Processed *float64 `json:"audio_processed"`
	Words     []struct {
		Text       string  `json:"word"`
		Start      float64 `json:"start"`
		End        float64 `json:"end"`
		Confidence float64 `json:"confidence"`
	} `json:"words"`
	Session struct {
		Model      string `json:"model"`
		SampleRate int    `json:"sample_rate"`
		Format     string `json:"input_audio_format"`
	} `json:"session"`
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func readNemotronMessage(conn *websocket.Conn) (nemotronMessage, error) {
	var message nemotronMessage
	kind, payload, err := conn.ReadMessage()
	if err != nil {
		return message, err
	}
	if kind != websocket.TextMessage || json.Unmarshal(payload, &message) != nil || message.Type == "" {
		return message, errors.New("nemotron: invalid recognizer event")
	}
	if message.Type == "error" {
		return message, fmt.Errorf("nemotron: recognizer error (%s): %s", message.Error.Code, message.Error.Message)
	}
	return message, nil
}

// One checkpoint describes a PCM frame accepted by the socket writer.
// Keep a fixed window of recent boundaries, with no retained PCM. NeMo
// may emit no progress through silence and cannot provide write credits.
type nemotronCheckpoint struct {
	sequence int64
	end      int64
}

type nemotronCoverage struct {
	mu        sync.Mutex
	recent    [1024]nemotronCheckpoint
	first     int
	count     int
	origin    int64
	end       int64
	committed bool
}

func (c *nemotronCoverage) record(chunk AudioChunk, samples int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	unframed := chunk.Sequence == 0 && chunk.StartSample == 0 && chunk.EndSample == 0
	sequence := int64(chunk.Sequence)
	if c.count == 0 {
		c.origin, c.end = chunk.StartSample, chunk.StartSample
	} else {
		last := c.recent[(c.first+c.count-1)%len(c.recent)]
		if unframed {
			sequence = last.sequence + 1
		}
		if sequence != last.sequence+1 {
			return errors.New("nemotron: PCM chunk sequence is not contiguous")
		}
	}
	if !unframed && (sequence < 0 || chunk.StartSample < 0 || chunk.StartSample != c.end ||
		chunk.EndSample-c.end != samples) {
		return errors.New("nemotron: PCM chunk range does not match its audio")
	}
	if c.count == len(c.recent) {
		c.first = (c.first + 1) % len(c.recent)
		c.count--
	}
	c.end += samples
	c.recent[(c.first+c.count)%len(c.recent)] = nemotronCheckpoint{sequence: sequence, end: c.end}
	c.count++
	return nil
}

func (c *nemotronCoverage) observe(samples int64) (covered, latest nemotronCheckpoint) {
	c.mu.Lock()
	defer c.mu.Unlock()
	covered.sequence, latest.sequence = -1, -1
	if c.count == 0 {
		return covered, latest
	}
	latest = c.recent[(c.first+c.count-1)%len(c.recent)]
	target := c.origin + samples
	for offset := c.count - 1; offset >= 0; offset-- {
		item := c.recent[(c.first+offset)%len(c.recent)]
		if item.end <= target {
			return item, latest
		}
	}
	return covered, latest
}

func (c *nemotronCoverage) commit() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.committed = true
}

func (c *nemotronCoverage) isCommitting() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.committed
}

func (p *NemotronProvider) TranscribeStreaming(ctx context.Context, start StreamStart, chunks <-chan AudioChunk) (<-chan StreamEvent, error) {
	if p == nil || p.baseURL == nil || p.modelID == "" || p.servedModel == "" {
		return nil, fmt.Errorf("%w: nemotron endpoint is unavailable", ErrStreamingUnavailable)
	}
	if start.InputFormat != "" && !audioformat.CodecFromString(start.InputFormat).IsCanonicalPCM() {
		return nil, errors.New("nemotron: streaming requires mono 16 kHz PCM16")
	}

	events := make(chan StreamEvent, 16)
	go func() {
		defer close(events)
		emit := func(event StreamEvent) bool {
			select {
			case events <- event:
				return true
			default:
			}
			if event.IsDroppable() {
				return true
			}
			select {
			case events <- event:
				return true
			case <-ctx.Done():
				return false
			}
		}
		done := &DoneEvent{ProviderID: nemotronProviderID, ModelID: p.Model(), LockedTier: TierLocal, ProcessedSequence: -1}
		err := p.stream(ctx, start, chunks, emit, done)
		if ctx.Err() != nil {
			err = ctx.Err()
			done.TerminalReason = "canceled"
		} else if err != nil {
			done.TerminalReason = "pipeline_failed"
		}
		if err != nil {
			emit(StreamEvent{Kind: StreamEventError, Error: err})
		}
		emit(StreamEvent{Kind: StreamEventDone, Done: done})
	}()
	return events, nil
}

func (p *NemotronProvider) openStream(ctx context.Context, start StreamStart) (*websocket.Conn, error) {
	streamURL := p.endpoint("/v1/audio/transcriptions/realtime")
	if streamURL.Scheme == "http" {
		streamURL.Scheme = "ws"
	} else {
		streamURL.Scheme = "wss"
	}
	dialer := *websocket.DefaultDialer
	dialer.HandshakeTimeout = nemotronIOTimeout
	conn, response, err := dialer.DialContext(ctx, streamURL.String(), nil)
	if err != nil {
		if response != nil {
			_ = response.Body.Close()
		}
		return nil, nemotronTransportError(err)
	}

	keep := false
	defer func() {
		if !keep {
			_ = conn.Close()
		}
	}()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	conn.SetReadLimit(nemotronEventLimit)
	_ = conn.SetReadDeadline(time.Now().Add(nemotronIOTimeout))
	created, err := readNemotronMessage(conn)
	if err != nil {
		return nil, nemotronTransportError(err)
	}
	if created.Type != "session.created" || created.Session.SampleRate != audioformat.CanonicalSampleRate ||
		created.Session.Format != "pcm16" {
		return nil, errors.New("nemotron: recognizer did not offer the expected PCM16 session")
	}
	if created.Session.Model != p.servedModel {
		return nil, &StreamCompositionError{ModelID: p.Model(), MissingAttestation: created.Session.Model == ""}
	}

	_ = conn.SetWriteDeadline(time.Now().Add(nemotronIOTimeout))
	session := map[string]any{
		"sample_rate":     audioformat.CanonicalSampleRate,
		"language":        start.Language,
		"prompt":          start.InitialPrompt,
		"word_timestamps": true,
	}
	if start.SegmentSilenceMs > 0 {
		session["endpointing_ms"] = start.SegmentSilenceMs
	}
	err = conn.WriteJSON(map[string]any{"type": "session.update", "session": session})
	if err != nil {
		return nil, nemotronTransportError(err)
	}
	updated, err := readNemotronMessage(conn)
	if err != nil {
		return nil, nemotronTransportError(err)
	}
	if updated.Type != "session.updated" {
		return nil, errors.New("nemotron: recognizer did not accept session configuration")
	}
	_ = conn.SetReadDeadline(time.Time{})
	keep = true
	return conn, nil
}

func (p *NemotronProvider) stream(ctx context.Context, start StreamStart, chunks <-chan AudioChunk, emit func(StreamEvent) bool, done *DoneEvent) error {
	var first AudioChunk
	select {
	case <-ctx.Done():
		return ctx.Err()
	case chunk, ok := <-chunks:
		if !ok {
			return nil
		}
		first = chunk
	}
	return p.runInference(ctx, nemotronProviderID, routejobs.StandardInference, func(work context.Context) error {
		return p.streamAudio(work, start, first, chunks, emit, done)
	})
}

func (p *NemotronProvider) streamAudio(ctx context.Context, start StreamStart, first AudioChunk, chunks <-chan AudioChunk, emit func(StreamEvent) bool, done *DoneEvent) error {
	started := time.Now()
	defer func() { done.LatencyMs = float64(time.Since(started)) / float64(time.Millisecond) }()
	conn, err := p.openStream(ctx, start)
	if err != nil {
		return err
	}
	defer conn.Close()
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(streamCtx, func() { _ = conn.Close() })
	defer stop()
	if !emit(StreamEvent{Kind: StreamEventSessionStatus, SessionStatus: &SessionStatusEvent{
		SessionID: start.SessionID, Generation: start.Generation, State: "ready",
		ProviderTier: TierLocal, ProviderID: nemotronProviderID, ModelID: p.Model(),
	}}) {
		return ctx.Err()
	}

	var coverage nemotronCoverage
	progress := make(chan struct{}, 1)
	writerErrors := make(chan error, 1)
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		if err := writeNemotronAudio(streamCtx, conn, &coverage, first, chunks, progress); err != nil {
			writerErrors <- err
			_ = conn.Close()
		}
	}()
	defer func() {
		cancel()
		_ = conn.Close()
		<-writerDone
	}()

	var preview, transcript strings.Builder
	var segmentStart int64
	var lastProgressSamples int64
	var lastFinalSamples int64 = -1
	for {
		message, err := readNemotronMessage(conn)
		if err != nil {
			select {
			case writeErr := <-writerErrors:
				return writeErr
			default:
				return nemotronTransportError(err)
			}
		}
		switch message.Type {
		case "conversation.item.input_audio_transcription.delta", "conversation.item.input_audio_transcription.completed":
			final := message.Type == "conversation.item.input_audio_transcription.completed"
			if message.Processed == nil || *message.Processed < 0 || *message.Processed > 1e6 {
				return errors.New("nemotron: recognizer event has invalid processed audio coverage")
			}
			reportedSamples := *message.Processed * audioformat.CanonicalSampleRate
			samples := int64(math.Round(reportedSamples))
			// NeMo reports seconds as float32. Absorb only its rounding error
			// when comparing the processed cursor to actual samples on the wire.
			seconds := float32(*message.Processed)
			tolerance := float64(math.Nextafter32(seconds, float32(math.Inf(1)))-seconds) * audioformat.CanonicalSampleRate / 2
			covered, latest := coverage.observe(samples)
			sent := latest.end - first.StartSample
			if latest.sequence < 0 || (samples > sent && reportedSamples-float64(sent) > tolerance) {
				return errors.New("nemotron: recognizer reported more audio than was sent")
			}
			if math.Abs(reportedSamples-float64(sent)) <= tolerance {
				samples, covered = sent, latest
			}
			if samples > lastProgressSamples {
				lastProgressSamples = samples
				select {
				case progress <- struct{}{}:
				default:
				}
			}
			if final {
				if samples < segmentStart {
					return errors.New("nemotron: final audio coverage moved backwards")
				}
				lastFinalSamples = samples
				text := strings.TrimSpace(message.Text)
				if text != "" {
					segment := message.segment(start, p.Model(), first.StartSample, segmentStart, samples, text, started)
					if !emit(StreamEvent{Kind: StreamEventSegment, Segment: segment}) {
						return ctx.Err()
					}
					if transcript.Len() > 0 {
						transcript.WriteByte(' ')
					}
					transcript.WriteString(text)
					done.FinalText = transcript.String()
				}
				segmentStart = samples
				preview.Reset()
			}
			if covered.sequence > done.ProcessedSequence {
				done.ProcessedSequence, done.ProcessedEndSample = covered.sequence, covered.end
				if !emit(StreamEvent{Kind: StreamEventAcknowledgement, Acknowledgement: &AcknowledgementEvent{
					ReceivedSequence: covered.sequence, ProcessedSequence: covered.sequence,
					ReceivedEndSample: covered.end, ProcessedEndSample: covered.end,
				}}) {
					return ctx.Err()
				}
			}
			if !final && message.Delta != "" {
				preview.WriteString(message.Delta)
				emit(StreamEvent{Kind: StreamEventPartial, Partial: &PartialEvent{
					Text: preview.String(), SegmentLocal: true,
				}})
			}
		case "input_audio_buffer.committed":
			_, latest := coverage.observe(0)
			if !coverage.isCommitting() || latest.sequence < 0 || lastFinalSamples != latest.end-first.StartSample {
				return errors.New("nemotron: commit did not confirm all submitted audio")
			}
			return nil
		}
	}
}

func writeNemotronAudio(ctx context.Context, conn *websocket.Conn, coverage *nemotronCoverage, first AudioChunk, chunks <-chan AudioChunk, progress <-chan struct{}) error {
	chunk := first
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(chunk.Audio) == 0 || len(chunk.Audio)%audioformat.CanonicalBytesPerSample != 0 {
			return errors.New("nemotron: invalid PCM16 frame length")
		}
		if err := coverage.record(chunk, int64(len(chunk.Audio)/audioformat.CanonicalBytesPerSample)); err != nil {
			return err
		}
		_ = conn.SetWriteDeadline(time.Now().Add(nemotronIOTimeout))
		if err := conn.WriteMessage(websocket.BinaryMessage, chunk.Audio); err != nil {
			return nemotronTransportError(err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case next, ok := <-chunks:
			if ok {
				chunk = next
				continue
			}
		}

		if err := ctx.Err(); err != nil {
			return err
		}
		coverage.commit()
		_ = conn.SetWriteDeadline(time.Now().Add(nemotronIOTimeout))
		if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"input_audio_buffer.commit"}`)); err != nil {
			return nemotronTransportError(err)
		}
		return waitNemotronCommit(ctx, progress)
	}
}

// A busy CPU can still be decoding buffered PCM after the commit is written.
// Allow verified coverage to keep the drain open within an absolute deadline.
func waitNemotronCommit(ctx context.Context, progress <-chan struct{}) error {
	idle := time.NewTimer(nemotronCommitIdleTimeout)
	defer idle.Stop()
	maxDrain := time.NewTimer(nemotronCommitMaxTimeout)
	defer maxDrain.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-progress:
			idle.Reset(nemotronCommitIdleTimeout)
		case <-idle.C:
			return errors.Join(ErrNativeRecognizerInterrupted, errors.New("nemotron: timed out waiting for audio commit"))
		case <-maxDrain.C:
			return errors.Join(ErrNativeRecognizerInterrupted, errors.New("nemotron: exceeded audio commit deadline"))
		}
	}
}

func nemotronTransportError(err error) error {
	var networkError *net.OpError
	if errors.As(err, &networkError) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseAbnormalClosure, websocket.CloseGoingAway, websocket.CloseServiceRestart) {
		return errors.Join(ErrNativeRecognizerInterrupted, err)
	}
	return err
}

func (m nemotronMessage) segment(start StreamStart, model string, origin, startSample, endSample int64, text string, started time.Time) *SegmentEvent {
	offsetSeconds := float64(startSample) / audioformat.CanonicalSampleRate
	words := make([]TimedWord, 0, len(m.Words))
	for _, word := range m.Words {
		begin := max(0, word.Start-offsetSeconds)
		end := max(begin, word.End-offsetSeconds)
		words = append(words, TimedWord{Word: word.Text, Start: begin, End: end, Prob: word.Confidence})
	}
	return &SegmentEvent{
		Text: text, Words: words,
		SegmentID:   fmt.Sprintf("%s:%d:%s:%d-%d", start.SessionID, start.Generation, nemotronProviderID, origin+startSample, origin+endSample),
		Generation:  start.Generation,
		StartMs:     (origin + startSample) * 1000 / audioformat.CanonicalSampleRate,
		EndMs:       (origin + endSample) * 1000 / audioformat.CanonicalSampleRate,
		StartSample: origin + startSample, EndSample: origin + endSample, AlignmentQuality: "approximate",
		ProviderTier: TierLocal, ProviderID: nemotronProviderID, ModelID: model,
		LatencyMs: float64(time.Since(started)) / float64(time.Millisecond),
	}
}

var _ Provider = (*NemotronProvider)(nil)
