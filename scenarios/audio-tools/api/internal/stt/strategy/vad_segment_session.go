package strategy

import (
	"context"
	"strings"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/logx"
	voice "audio-tools/internal/stt/pipeline"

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

	buf              []byte
	bufStartSample   int64
	neural           *neuralVADSession
	neuralFinalDrain bool
	segStart         int
	nextFrame        int
	silentFrames     int
	hasVoiced        bool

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
	firstVoicedLogged bool

	previewCancel        context.CancelFunc
	previewResult        <-chan *sttchain.Result
	previewRetry         bool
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
	req := s.previewRequest(window)
	ctx, cancel := context.WithCancel(s.ctx)
	result := make(chan *sttchain.Result, 1)
	s.previewCancel, s.previewResult = cancel, result
	go func() {
		response, err := s.v.Provider.Transcribe(ctx, req)
		if err != nil {
			response = nil
		}
		result <- response
	}()
}

// nextPreviewWindow preserves the interval, retry, and single-flight gates.
func (s *vadRunState) nextPreviewWindow() ([]byte, bool) {
	if s.v.PreviewIntervalMs <= 0 {
		return nil, false
	}
	if s.previewVoicedBytes == 0 || (!s.previewRetry && s.previewVoicedBytes < s.previewIntervalBytes) {
		return nil, false
	}
	s.previewRetry = false
	s.previewVoicedBytes = 0
	end := len(s.buf)
	windowStart := s.segStart
	if s.previewWindowBytes > 0 && end-windowStart > s.previewWindowBytes {
		windowStart = end - s.previewWindowBytes
	}
	window := make([]byte, end-windowStart)
	copy(window, s.buf[windowStart:end])
	return window, true
}

func (s *vadRunState) previewRequest(window []byte) sttchain.Request {
	prompt := s.start.InitialPrompt
	if s.v.InitialPromptWords > 0 && s.lastPromptText != "" {
		prompt = strings.TrimSpace(prompt + " " + voice.LastNWords(s.lastPromptText, s.v.InitialPromptWords))
	}
	return sttchain.Request{
		Audio: window, Format: s.start.InputFormat, Language: s.start.Language, InitialPrompt: prompt,
		SkipSpeakerVerification: s.start.SkipSpeakerVerification, VADFilter: false,
		BYOKProvider: s.start.BYOKProvider, BYOKKey: s.start.BYOKKey, LPBSToken: s.start.LPBSToken, UserIdentity: s.start.UserIdentity,
	}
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
		s.previewRetry = true
		return
	}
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
	s.previewRetry = false
}

func (s *vadRunState) drainPreviews() {
	s.retirePreview()
	if s.previewResult != nil {
		<-s.previewResult
		s.previewResult = nil
	}
}
