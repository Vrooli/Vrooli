package strategy

import (
	"context"
	"strings"
	"time"

	"audio-tools/internal/logx"
	"audio-tools/internal/stt/chain"

	"github.com/vrooli/api-core/schedule"
)

// vadRunState owns all mutable data for one Run call. VADSegmenter itself is
// reusable configuration; this state is deliberately never shared by sessions.
type vadRunState struct {
	v      *VADSegmenter
	ctx    context.Context
	start  sttchain.StreamStart
	chunks <-chan sttchain.AudioChunk
	events chan<- sttchain.StreamEvent
	cursor *sttchain.ConsumptionCursor
	logger logx.Logger
	clk    schedule.Clock

	frameBytes, silenceFramesNeeded int
	silenceTimeoutMs                int64
	preRollBytes, trailingPadBytes  int
	maxTextOverlapWords             int

	buf                []byte
	bufStartSample     int64
	committedEndSample int64
	neural             *neuralVADSession
	neuralFinalDrain   bool
	segStart           int
	nextFrame          int
	silentFrames       int
	hasVoiced          bool
	lastPauseCut       int // buffer offset of a completed dictation pause

	committed, lastPromptText        string
	segmentOrdinal                   int
	lastTier                         sttchain.ProviderTier
	lastProviderID, lastModelID      string
	totalLatencyMs                   float64
	chunkCount                       int
	retryStepBytes, nextFlushAttempt int

	tickSeq           uint64
	lastEmitFrameIdx  int
	lastEmittedVoiced bool
	anyTickEmitted    bool
	sawVoice          bool
	scannedFromStart  bool

	previewCancel        context.CancelFunc
	previewResult        <-chan *sttchain.Result
	lastPreview          string
	previewRepeated      bool
	previewVoicedBytes   int
	previewIntervalBytes int
	previewWindowBytes   int
}

func (s *vadRunState) openNeuralScorer() {
	if strings.TrimSpace(s.v.SpeechActivityURL) == "" {
		s.logger.Printf("[stt-vad] speech activity source=energy fallback (endpoint not configured)")
		return
	}
	client, err := openNeuralVAD(s.ctx, s.v.SpeechActivityURL)
	if err != nil {
		s.logger.Printf("[stt-vad] speech activity source=energy fallback (neural unavailable): %v", err)
		return
	}
	s.neural = client
	s.logger.Printf("[stt-vad] speech activity source=neural threshold=%.2f frame_samples=%d", s.v.neuralThreshold(), speechActivityFrameSamples)
}

func (s *vadRunState) closeNeuralScorer(ctx context.Context) {
	if s.neural == nil {
		return
	}
	if discarded := s.neural.close(ctx); discarded > 0 {
		s.logger.Printf("[stt-vad] neural VAD close discarded incomplete_samples=%d", discarded)
	}
	s.neural = nil
}

func newVADRunState(ctx context.Context, v *VADSegmenter, start sttchain.StreamStart, chunks <-chan sttchain.AudioChunk, events chan<- sttchain.StreamEvent, cursor *sttchain.ConsumptionCursor, logger logx.Logger) *vadRunState {
	const sampleBytes = 2
	frameBytes := v.SampleRate * v.FrameMs / 1000 * sampleBytes
	silenceFramesNeeded := v.SilenceMs / v.FrameMs
	if silenceFramesNeeded < 1 {
		silenceFramesNeeded = 1
	}
	maxTextOverlapWords := (v.PreRollMs + v.TrailingPadMs + 99) / 100
	if maxTextOverlapWords < 1 {
		maxTextOverlapWords = 1
	}
	retryStepBytes := v.SampleRate / 4 * sampleBytes
	if retryStepBytes <= 0 {
		retryStepBytes = frameBytes
	}
	clk := v.Clock
	if clk == nil {
		clk = schedule.System()
	}
	return &vadRunState{
		v: v, ctx: ctx, start: start, chunks: chunks, events: events, cursor: cursor, logger: logger, clk: clk,
		frameBytes: frameBytes, silenceFramesNeeded: silenceFramesNeeded,
		silenceTimeoutMs:    int64(silenceFramesNeeded * v.FrameMs),
		preRollBytes:        v.SampleRate * v.PreRollMs / 1000 * sampleBytes,
		trailingPadBytes:    v.SampleRate * v.TrailingPadMs / 1000 * sampleBytes,
		maxTextOverlapWords: maxTextOverlapWords, retryStepBytes: retryStepBytes,
		previewIntervalBytes: v.SampleRate * v.PreviewIntervalMs / 1000 * sampleBytes,
		previewWindowBytes:   v.SampleRate * v.PreviewWindowMs / 1000 * sampleBytes,
	}
}

// maybePreview launches one bounded, replaceable hypothesis asynchronously.
func (s *vadRunState) maybePreview() {
	if !s.hasVoiced || s.previewResult != nil {
		return
	}
	window, ok := s.nextPreviewWindow()
	if !ok {
		return
	}
	req := s.recognitionRequest(window, previewBoundary)
	// A stale preview must not keep the sole speculative slot occupied.
	ctx, cancel := context.WithTimeout(s.ctx, time.Second)
	result := make(chan *sttchain.Result, 1)
	s.previewCancel, s.previewResult = cancel, result
	go func() {
		response, err := s.v.Provider.Transcribe(ctx, req)
		if err != nil || ctx.Err() != nil {
			response = nil
		}
		result <- response
	}()
}

func (s *vadRunState) resetSegmentPreview() {
	s.previewVoicedBytes = 0
	s.lastPreview = ""
	s.previewRepeated = false
}

// Keep the fast cadence for the opening second and until the first nonempty
// preview. Then allow more speech between revisions of a dictation. Audio
// arriving during inference counts toward the interval. Finals never wait.
func (s *vadRunState) nextPreviewWindow() ([]byte, bool) {
	if s.v.PreviewIntervalMs <= 0 {
		return nil, false
	}
	required := s.previewIntervalBytes
	established := s.start.Dictation && s.lastPreview != "" && len(s.buf)-s.segStart >= s.v.SampleRate*2
	if (established || s.previewRepeated) && s.v.PreviewIntervalMs <= 250 {
		required *= 2
	}
	if s.previewVoicedBytes < required {
		return nil, false
	}
	s.previewVoicedBytes = 0
	s.previewRepeated = false
	end := len(s.buf)
	windowStart := s.segStart
	if s.previewWindowBytes > 0 && end-windowStart > s.previewWindowBytes {
		windowStart = end - s.previewWindowBytes
	}
	window := make([]byte, end-windowStart)
	copy(window, s.buf[windowStart:end])
	return window, true
}

// Only the stream loop publishes preview results, so a result from a
// canceled hypothesis cannot overtake the segment that replaced it.
func (s *vadRunState) acceptPreview(res *sttchain.Result) {
	s.previewResult = nil
	if s.previewCancel == nil {
		return
	}
	s.retirePreview()
	if s.ctx.Err() != nil || res == nil {
		return
	}
	text := strings.TrimSpace(res.Text)
	if text == "" {
		return
	}
	if text == s.lastPreview {
		s.previewRepeated = true
		return
	}
	s.lastPreview = text
	select {
	case s.events <- sttchain.StreamEvent{Kind: sttchain.StreamEventPartial, Partial: &sttchain.PartialEvent{
		Text: text, SegmentLocal: true,
	}}:
	case <-s.ctx.Done():
	}
}

func (s *vadRunState) retirePreview() {
	if s.previewCancel != nil {
		s.previewCancel()
		s.previewCancel = nil
	}
}

func (s *vadRunState) drainPreviews() {
	s.retirePreview()
	if s.previewResult != nil {
		<-s.previewResult
		s.previewResult = nil
	}
}
