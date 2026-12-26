package strategy_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/strategy"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
	"audio-tools/testsupport/stt/segmenter/testaudio"
)

// VADSegment is the default strategy on every host without a CUDA GPU, because
// kyutai-stt is the only streaming provider and it requires one. Before the
// preview lane existed this strategy emitted text only at silence boundaries,
// so an operator speaking continuously saw nothing at all until they paused —
// which is every macOS host, every Windows host, and every GPU-less Linux host.
//
// These tests pin the two halves of that fix: previews must appear during
// continuous speech, and their cost must not grow with how long the operator
// has been talking.

// recordingProvider captures every request the strategy issues. Preview calls
// run on their own goroutines, so the recorder is mutex-guarded.
type recordingProvider struct {
	mu              sync.Mutex
	requestsByAudio []recordedRequest
	fail            bool
	unique          bool
	emptyFirst      bool
	requests        int
	count           int
}

type recordedRequest struct {
	audioLen  int
	vadFilter bool
}

func (r *recordingProvider) recordRequest(req sttchain.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requestsByAudio = append(r.requestsByAudio, recordedRequest{audioLen: len(req.Audio), vadFilter: req.VADFilter})
}

func (r *recordingProvider) recordedRequests() []recordedRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]recordedRequest(nil), r.requestsByAudio...)
}

func (r *recordingProvider) resultText(base string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count++
	if r.unique {
		return fmt.Sprintf("%s %d", base, r.count)
	}
	return base
}

func (r *recordingProvider) shouldReturnEmpty() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests++
	return r.emptyFirst && r.requests == 1
}

func (r *recordingProvider) lengths() []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	lengths := make([]int, len(r.requestsByAudio))
	for i, request := range r.requestsByAudio {
		lengths[i] = request.audioLen
	}
	return lengths
}

func newRecordingProvider(t *testing.T, rec *recordingProvider, text string) sttchain.Provider {
	t.Helper()
	prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	prov.TranscribeFn = func(_ context.Context, req sttchain.Request) (*sttchain.Result, error) {
		rec.recordRequest(req)
		if rec.fail {
			return nil, errors.New("provider unavailable")
		}
		if rec.shouldReturnEmpty() {
			return &sttchain.Result{Tier: sttchain.TierLocal, ProviderID: "fake", ModelID: "fake"}, nil
		}
		return &sttchain.Result{Text: rec.resultText(text), Tier: sttchain.TierLocal, ProviderID: "fake", ModelID: "fake"}, nil
	}
	return prov
}

func TestVADSegmenter_RetriesEmptyPreviewOnNextAudio(t *testing.T) {
	rec := &recordingProvider{emptyFirst: true}
	strat := &strategy.VADSegmenter{
		Provider:          newRecordingProvider(t, rec, "live words"),
		SilenceMs:         5000,
		PreviewIntervalMs: 100,
		PreviewWindowMs:   500,
	}
	chunks := make(chan sttchain.AudioChunk)
	go func() {
		defer close(chunks)
		for i := 0; i < 12; i++ {
			chunks <- sttchain.AudioChunk{Audio: testaudio.SineSamples(440, 100)}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	got := runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, chunks)
	require.NotEmpty(t, partialTexts(got), "an empty preview must be retried against fresh audio")
	rec.mu.Lock()
	requests := rec.requests
	rec.mu.Unlock()
	require.GreaterOrEqual(t, requests, 2, "an empty preview must cause a prompt retry")
}

func TestVADSegmenter_PreviewsBypassBackendVADFilter(t *testing.T) {
	rec := &recordingProvider{}
	strat := &strategy.VADSegmenter{
		Provider:          newRecordingProvider(t, rec, "live words"),
		SilenceMs:         5000,
		PreviewIntervalMs: 100,
		PreviewWindowMs:   500,
	}
	_ = runStrategy(t, context.Background(), strat, sttchain.StreamStart{VADFilter: true}, continuousVoiced(10, 100))

	requests := rec.recordedRequests()
	require.NotEmpty(t, requests)
	// The fixture ends with a committed flush, so at least one call must retain
	// the configured final-request policy while every live preview bypasses it.
	var hasCommittedRequest bool
	windowBytes := testaudio.PCMByteCount(testaudio.SampleRateHz, 500)
	for _, request := range requests {
		if request.audioLen <= windowBytes {
			require.False(t, request.vadFilter, "live preview requests must not silence-filter a growing speech window")
		} else if request.vadFilter {
			hasCommittedRequest = true
		}
	}
	require.True(t, hasCommittedRequest, "the committed request must retain the configured VAD policy")
}

func TestVADSegmenterLeadingSilenceCannotTriggerPreview(t *testing.T) {
	rec := &recordingProvider{}
	strat := &strategy.VADSegmenter{
		Provider:          newRecordingProvider(t, rec, "one word"),
		SilenceMs:         2000,
		PreviewIntervalMs: 250,
		PreviewWindowMs:   3000,
	}
	audio := append(make([]byte, testaudio.PCMByteCount(testaudio.SampleRateHz, 900)), testaudio.SineSamples(440, 40)...)
	events := runStrategy(t, t.Context(), strat, sttchain.StreamStart{VADFilter: true}, chunksFrom(audio))
	require.Equal(t, []recordedRequest{{audioLen: len(audio), vadFilter: true}}, rec.recordedRequests())
	require.Equal(t, "one word", events[len(events)-1].Done.FinalText)
	require.Equal(t, audio, events[len(events)-2].Segment.Audio)
}

func TestVADSegmenterRetiresPendingPreviewBeforeFinalInference(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	started, retired := make(chan struct{}), make(chan struct{})
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	audio := testaudio.SineSamples(440, 500)
	provider.TranscribeFn = func(requestCtx context.Context, request sttchain.Request) (*sttchain.Result, error) {
		if !request.VADFilter {
			close(started)
			<-requestCtx.Done()
			close(retired)
			// The supplier may return its stale result even after cancellation.
			return &sttchain.Result{Text: "obsolete preview"}, nil
		}
		select {
		case <-retired:
			return &sttchain.Result{Text: "complete final"}, nil
		case <-requestCtx.Done():
			return nil, requestCtx.Err()
		}
	}
	strat := &strategy.VADSegmenter{
		Provider: provider, SilenceMs: 5000, PreviewIntervalMs: 100, PreviewWindowMs: 150,
	}
	chunks := make(chan sttchain.AudioChunk, 1)
	chunks <- sttchain.AudioChunk{Audio: audio, EndSample: int64(len(audio) / 2)}
	go func() {
		select {
		case <-started:
		case <-ctx.Done():
		}
		close(chunks)
	}()
	events := runStrategy(t, ctx, strat, sttchain.StreamStart{VADFilter: true}, chunks)
	require.Empty(t, partialTexts(events))
	terminal := events[len(events)-1].Done
	require.NotNil(t, terminal)
	require.Equal(t, "complete final", terminal.FinalText)
	require.Equal(t, audio, events[len(events)-2].Segment.Audio)
	require.EqualValues(t, len(audio)/2, events[len(events)-2].Segment.EndSample)
}

func TestVADSegmenter_ForceCutsContinuousSpeechAndCompactsPCM(t *testing.T) {
	rec := &recordingProvider{unique: true}
	strat := &strategy.VADSegmenter{
		Provider:          newRecordingProvider(t, rec, "segment"),
		SilenceMs:         60000,
		PreRollMs:         0,
		MaxSegmentMs:      1000,
		PreviewIntervalMs: 0,
	}
	events := runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, continuousVoiced(1, 3500))

	var segments int
	for _, ev := range events {
		if ev.Kind == sttchain.StreamEventSegment {
			segments++
		}
	}
	require.GreaterOrEqual(t, segments, 3, "continuous speech must commit bounded durable segments before the turn ends")

	maxBytes := testaudio.PCMByteCount(testaudio.SampleRateHz, 1000)
	for _, n := range rec.lengths() {
		require.LessOrEqual(t, n, maxBytes, "forced batch requests must stay within the configured segment bound")
	}
}

func TestVADSegmenter_SimulatedHourKeepsContinuousSpeechBounded(t *testing.T) {
	rec := &recordingProvider{unique: true}
	strat := &strategy.VADSegmenter{
		Provider:          newRecordingProvider(t, rec, "hour segment"),
		SilenceMs:         60000,
		MaxSegmentMs:      15000,
		PreviewIntervalMs: 0,
	}
	events := runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, continuousVoicedRepeated(60, 60000))

	var segments int
	for _, ev := range events {
		if ev.Kind == sttchain.StreamEventSegment {
			segments++
		}
	}
	require.GreaterOrEqual(t, segments, 200, "a continuous simulated hour must commit durable text throughout the turn")

	maxBytes := testaudio.PCMByteCount(testaudio.SampleRateHz, 15000)
	for _, n := range rec.lengths() {
		require.LessOrEqual(t, n, maxBytes, "the simulated-hour batch path must keep every provider request bounded")
	}
}

// continuousVoiced sends n chunks of chunkMs voiced PCM with no silence, so no
// segment boundary can ever fire during the stream.
func continuousVoiced(n, chunkMs int) <-chan sttchain.AudioChunk {
	ch := make(chan sttchain.AudioChunk, n)
	for i := 0; i < n; i++ {
		ch <- sttchain.AudioChunk{Audio: testaudio.SineSamples(440, chunkMs)}
	}
	close(ch)
	return ch
}

func continuousVoicedRepeated(n, chunkMs int) <-chan sttchain.AudioChunk {
	pcm := testaudio.SineSamples(440, chunkMs)
	ch := make(chan sttchain.AudioChunk)
	go func() {
		defer close(ch)
		for i := 0; i < n; i++ {
			ch <- sttchain.AudioChunk{Audio: pcm}
		}
	}()
	return ch
}

func partialTexts(events []sttchain.StreamEvent) []string {
	var out []string
	for _, ev := range events {
		if ev.Kind == sttchain.StreamEventPartial && ev.Partial != nil {
			out = append(out, ev.Partial.Text)
		}
	}
	return out
}

// TestVADSegmenter_EmitsPartialsDuringContinuousSpeech is the regression this
// lane exists for: text must reach the operator before they stop talking.
func TestVADSegmenter_EmitsPartialsDuringContinuousSpeech(t *testing.T) {
	rec := &recordingProvider{}
	strat := &strategy.VADSegmenter{
		Provider:          newRecordingProvider(t, rec, "live words"),
		SilenceMs:         5000,
		PreRollMs:         0,
		TrailingPadMs:     0,
		PreviewIntervalMs: 100,
		PreviewWindowMs:   500,
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	chunks := make(chan sttchain.AudioChunk, 1)
	chunks <- sttchain.AudioChunk{Audio: testaudio.SineSamples(440, 100)}
	defer close(chunks)
	events := make(chan sttchain.StreamEvent, 32)
	go func() { _ = strat.Run(ctx, sttchain.StreamStart{}, chunks, events, nil) }()
	for {
		select {
		case event := <-events:
			if event.Partial != nil {
				require.Equal(t, "live words", event.Partial.Text)
				require.True(t, event.Partial.SegmentLocal)
				return
			}
		case <-ctx.Done():
			t.Fatal("voiced audio without a segment boundary produced no live text")
		}
	}
}

// TestVADSegmenter_NoPartialsWhenPreviewDisabled keeps the lane a lever rather
// than a mandate: an operator trading live text for provider load gets exactly
// the old behaviour back.
func TestVADSegmenter_NoPartialsWhenPreviewDisabled(t *testing.T) {
	rec := &recordingProvider{}
	strat := &strategy.VADSegmenter{
		Provider:          newRecordingProvider(t, rec, "live words"),
		SilenceMs:         5000,
		PreviewIntervalMs: 0,
	}
	got := runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, continuousVoiced(20, 100))

	require.Empty(t, partialTexts(got), "previews must be off when the interval lever is zero")
}

// TestVADSegmenter_PreviewCostStaysBoundedAsSegmentGrows is the anti-quadratic
// gate. During continuous speech no segment commits, so the in-flight buffer
// grows for the whole session; previewing all of it would make per-preview cost
// proportional to elapsed time — the same shape as the retention defects this
// pipeline was repaired for. Every preview must read a bounded trailing window.
func TestVADSegmenter_PreviewCostStaysBoundedAsSegmentGrows(t *testing.T) {
	// One chunk carrying a segment far larger than the preview window. A single
	// chunk keeps the run deterministic: previews are single-flight, so with
	// many pre-buffered chunks how many previews fire depends on how fast the
	// loop drains them, which is scheduler-dependent. Exactly one preview and
	// one end-of-stream flush is enough to prove the clamp.
	const (
		speechMs        = 6000
		previewWindowMs = 500
	)
	rec := &recordingProvider{}
	strat := &strategy.VADSegmenter{
		Provider:          newRecordingProvider(t, rec, "live words"),
		SilenceMs:         60000,
		PreRollMs:         0,
		TrailingPadMs:     0,
		PreviewIntervalMs: 100,
		PreviewWindowMs:   previewWindowMs,
	}
	runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, continuousVoiced(1, speechMs))

	lengths := rec.lengths()
	require.NotEmpty(t, lengths, "the strategy must have called the provider")
	windowBytes := testaudio.PCMByteCount(testaudio.SampleRateHz, previewWindowMs)
	totalBytes := testaudio.PCMByteCount(testaudio.SampleRateHz, speechMs)

	// Previews run asynchronously, so a preview issued before the stream closed
	// can be recorded after the end-of-stream flush. Position therefore proves
	// nothing; size does. Exactly one call — the flush — may exceed the window,
	// because it legitimately transcribes the whole retained segment.
	require.Greater(t, totalBytes, windowBytes, "the fixture must outgrow the preview window for this test to mean anything")

	oversize, atWindow := 0, 0
	for _, n := range lengths {
		if n > windowBytes {
			oversize++
		}
		if n == windowBytes {
			atWindow++
		}
	}
	require.Equalf(t, 1, oversize,
		"only the end-of-stream flush may read more than the %d-byte window; got %d such calls across %v — a preview is reading the whole segment, so its cost grows with session length",
		windowBytes, oversize, lengths)
	// Without this the bound above would pass vacuously on a run where the
	// clamp never had to do anything.
	require.Positivef(t, atWindow,
		"the clamp must actually engage: the segment grew to %d bytes, so some preview must have been cut to exactly %d bytes; got %v",
		totalBytes, windowBytes, lengths)
}

// TestVADSegmenter_PreviewFailureIsInvisible keeps a best-effort lane from
// turning a healthy session into a visibly broken one. A preview that fails
// carries no information the operator can act on — the audio is still retained
// and the segment boundary will transcribe it properly.
func TestVADSegmenter_PreviewFailureIsInvisible(t *testing.T) {
	rec := &recordingProvider{fail: true}
	strat := &strategy.VADSegmenter{
		Provider:          newRecordingProvider(t, rec, ""),
		SilenceMs:         60000,
		PreviewIntervalMs: 100,
		PreviewWindowMs:   500,
	}
	got := runFailingStrategy(t, context.Background(), strat, sttchain.StreamStart{}, continuousVoiced(10, 100))

	require.Empty(t, partialTexts(got), "a failed preview must not emit text")
	// The end-of-stream flush legitimately reports its own failure; previews
	// must not add to that count.
	var errs int
	for _, ev := range got {
		if ev.Kind == sttchain.StreamEventError {
			errs++
		}
	}
	require.LessOrEqual(t, errs, 1, "preview failures must not surface as session errors")
}

// TestVADSegmenter_NoPartialArrivesAfterDone protects the consumer's state
// machine. Interim text that lands after the turn ended can never be settled,
// so it would sit in the composer forever.
func TestVADSegmenter_NoPartialArrivesAfterDone(t *testing.T) {
	rec := &recordingProvider{}
	strat := &strategy.VADSegmenter{
		Provider:          newRecordingProvider(t, rec, "live words"),
		SilenceMs:         60000,
		PreviewIntervalMs: 100,
		PreviewWindowMs:   500,
	}
	got := runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, continuousVoiced(20, 100))

	require.NotEmpty(t, got)
	doneAt := -1
	for i, ev := range got {
		if ev.Kind == sttchain.StreamEventDone {
			doneAt = i
		}
	}
	require.GreaterOrEqual(t, doneAt, 0, "the session must terminate with a done event")
	require.Equal(t, len(got)-1, doneAt, "no event may follow done")
}
