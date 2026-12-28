package strategy_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/strategy"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
	"audio-tools/testsupport/stt/segmenter/testaudio"
)

// recorderProvider captures every Request the segmenter dispatches so
// boundary-accuracy tests can assert on the audio bytes and prompts
// sent to Whisper.
type recorderProvider struct {
	mu       sync.Mutex
	requests []sttchain.Request
	replies  []string
	idx      int
}

func (r *recorderProvider) Transcribe(_ context.Context, req sttchain.Request) (*sttchain.Result, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests = append(r.requests, req)
	text := "seg"
	if r.idx < len(r.replies) {
		text = r.replies[r.idx]
	}
	r.idx++
	return &sttchain.Result{Text: text, Tier: sttchain.TierLocal, ProviderID: "fake", ModelID: "fake"}, nil
}
func (r *recorderProvider) Type() sttchain.ProviderTier      { return sttchain.TierLocal }
func (r *recorderProvider) IsAvailable(context.Context) bool { return true }
func (r *recorderProvider) Model() string                    { return "fake" }
func (r *recorderProvider) Traits() sttchain.ProviderTraits {
	return sttchain.ProviderTraits{Batch: true}
}

func (r *recorderProvider) TranscribeStreaming(context.Context, sttchain.StreamStart, <-chan sttchain.AudioChunk) (<-chan sttchain.StreamEvent, error) {
	return nil, nil
}

var _ sttchain.Provider = (*recorderProvider)(nil)

const sampleBytes = 2

func TestVADSegmenter_DefaultEnergyFloorRetainsQuietVoicedFrames(t *testing.T) {
	prov := &recorderProvider{}
	strat := &strategy.VADSegmenter{Provider: prov}
	audio := testaudio.VoicedSamples(200, 16)
	audio = append(audio, testaudio.SilenceSamples(300)...)

	_ = runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, chunksFrom(audio))

	require.Len(t, prov.requests, 1, "the default energy floor should retain low-amplitude voiced frames")
}

// TestVADSegmenter_PreRollOverlapsBetweenSegments asserts that
// segment N+1's audio begins PreRollMs before the start of voiced
// content — i.e., the new segment overlaps the trailing PCM of the
// previous one.
func TestVADSegmenter_PreRollOverlapsBetweenSegments(t *testing.T) {
	prov := &recorderProvider{replies: []string{"hello", "world"}}
	strat := &strategy.VADSegmenter{
		Provider:      prov,
		SilenceMs:     200,
		PreRollMs:     300,
		TrailingPadMs: 0,
		SilenceRMS:    100,
	}
	// 100ms tone | 400ms silence | 100ms tone | trailing 400ms silence.
	audio := testaudio.SineSamples(440, 100)
	audio = append(audio, testaudio.SilenceSamples(400)...)
	audio = append(audio, testaudio.SineSamples(660, 100)...)
	audio = append(audio, testaudio.SilenceSamples(400)...)

	_ = runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, chunksFrom(audio))

	require.GreaterOrEqual(t, len(prov.requests), 2, "expected ≥2 segments, got %d", len(prov.requests))
	// Segment 2's audio length should exceed the voiced 100ms (=3200 bytes)
	// by roughly PreRollMs * 32 bytes/ms = 9600 bytes. Allow slack for
	// frame quantisation and trailing-pad zero-fill.
	seg2 := prov.requests[1].Audio
	require.Greater(t, len(seg2), 100*16000/1000*sampleBytes,
		"segment 2 should be larger than the bare 100ms voiced window when PreRollMs=300")
}

// TestVADSegmenter_TrailingPadKeepsRealSilence asserts that segment N's
// emitted audio extends past the last voiced frame by TrailingPadMs of
// silence — Whisper deals with natural decay better than a flush cut.
func TestVADSegmenter_TrailingPadKeepsRealSilence(t *testing.T) {
	prov := &recorderProvider{replies: []string{"x"}}
	strat := &strategy.VADSegmenter{
		Provider:      prov,
		SilenceMs:     200,
		TrailingPadMs: 200,
		PreRollMs:     0,
		SilenceRMS:    100,
	}
	audio := testaudio.SineSamples(440, 100)
	audio = append(audio, testaudio.SilenceSamples(600)...)
	_ = runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, chunksFrom(audio))

	require.Len(t, prov.requests, 1)
	// Voiced is ~100ms = 3200 bytes; with TrailingPadMs=200 the segment
	// should reach at least ~300ms = 9600 bytes (allow small slack).
	require.GreaterOrEqual(t, len(prov.requests[0].Audio), 8000,
		"trailing pad should extend the segment past the voiced edge; got %d bytes", len(prov.requests[0].Audio))
}

// TestVADSegmenter_InitialPromptRolloverAndDedup asserts that segment 2
// receives the previous segment's last-K words as initial_prompt AND
// that the emitted SegmentEvent.Text for segment 2 is deduped against
// what was already committed.
func TestVADSegmenter_InitialPromptRolloverAndDedup(t *testing.T) {
	// Provider returns overlapping text: "hello world" then "world goodbye".
	// After dedup, segment 2 should emit only "goodbye".
	prov := &recorderProvider{replies: []string{"hello world", "world goodbye"}}
	strat := &strategy.VADSegmenter{
		Provider:           prov,
		SilenceMs:          200,
		PreRollMs:          0,
		TrailingPadMs:      0,
		InitialPromptWords: 5,
		SilenceRMS:         100,
	}
	audio := testaudio.SineSamples(440, 100)
	audio = append(audio, testaudio.SilenceSamples(400)...)
	audio = append(audio, testaudio.SineSamples(660, 100)...)
	audio = append(audio, testaudio.SilenceSamples(400)...)

	events := runStrategy(t, context.Background(), strat, sttchain.StreamStart{InitialPrompt: ""}, chunksFrom(audio))

	require.GreaterOrEqual(t, len(prov.requests), 2)
	// Segment 2's initial_prompt should include the last words of segment 1.
	require.Contains(t, prov.requests[1].InitialPrompt, "hello world",
		"segment 2 initial_prompt should carry segment 1's tail; got %q", prov.requests[1].InitialPrompt)

	// Walk emitted SegmentEvents and concatenate; full result should be
	// "hello world goodbye" — "world" must appear once, not twice.
	var emitted []string
	for _, ev := range events {
		if ev.Kind == sttchain.StreamEventSegment && ev.Segment != nil {
			emitted = append(emitted, ev.Segment.Text)
		}
	}
	require.GreaterOrEqual(t, len(emitted), 2)
	joined := strings.Join(emitted, " ")
	require.Equal(t, 1, strings.Count(strings.ToLower(joined), "world"),
		"dedup should remove the duplicate 'world'; got %q", joined)
}

func TestVADSegmenter_DoesNotTreatARepeatedPhraseAsPreRoll(t *testing.T) {
	phrase := "alpha beta gamma delta epsilon zeta"
	prov := &recorderProvider{replies: []string{phrase, phrase + " new"}}
	strat := &strategy.VADSegmenter{
		Provider:           prov,
		SilenceMs:          200,
		PreRollMs:          0,
		TrailingPadMs:      0,
		InitialPromptWords: 0,
		SilenceRMS:         100,
	}
	audio := testaudio.SineSamples(440, 100)
	audio = append(audio, testaudio.SilenceSamples(400)...)
	audio = append(audio, testaudio.SineSamples(660, 100)...)
	audio = append(audio, testaudio.SilenceSamples(400)...)

	events := runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, chunksFrom(audio))
	var emitted []string
	for _, ev := range events {
		if ev.Kind == sttchain.StreamEventSegment && ev.Segment != nil {
			emitted = append(emitted, ev.Segment.Text)
		}
	}
	joined := strings.Join(emitted, " ")
	require.Equal(t, 2, strings.Count(strings.ToLower(joined), "alpha"),
		"a repeated phrase is real speech when no audio pre-roll exists: %q", joined)
	require.Contains(t, joined, "new")
}

// TestVADSegmenter_InitialPromptHonorsOperatorPrefix asserts that the
// operator-supplied StreamStart.InitialPrompt stays in front of the
// rolling tail.
func TestVADSegmenter_InitialPromptHonorsOperatorPrefix(t *testing.T) {
	prov := &recorderProvider{replies: []string{"alpha beta"}}
	strat := &strategy.VADSegmenter{
		Provider:           prov,
		SilenceMs:          200,
		InitialPromptWords: 5,
		SilenceRMS:         100,
	}
	// Above the 2 s short-segment floor so the caller prompt is eligible.
	audio := testaudio.SineSamples(440, 2200)
	audio = append(audio, testaudio.SilenceSamples(400)...)
	_ = runStrategy(t, context.Background(), strat, sttchain.StreamStart{InitialPrompt: "domain hint"}, chunksFrom(audio))

	require.Len(t, prov.requests, 1)
	require.Equal(t, "domain hint", prov.requests[0].InitialPrompt,
		"first segment above the short-fragment floor should see the caller prompt; got %q", prov.requests[0].InitialPrompt)
}

func TestVADSegmenter_ShortSegmentWithholdsCallerGlossaryPrompt(t *testing.T) {
	prov := &recorderProvider{replies: []string{"with Siobhan"}}
	strat := &strategy.VADSegmenter{
		Provider:           prov,
		SilenceMs:          200,
		InitialPromptWords: 0,
		SilenceRMS:         100,
	}
	// 1.6 s of speech is below callerPromptMinSegmentMs (2000 ms); the
	// glossary prompt must be withheld so a noisy fragment cannot be
	// rewritten into another glossary term.
	audio := testaudio.SineSamples(440, 1600)
	audio = append(audio, testaudio.SilenceSamples(400)...)
	_ = runStrategy(t, context.Background(), strat, sttchain.StreamStart{InitialPrompt: "Technical glossary: Sherpa ONNX, Siobhan"}, chunksFrom(audio))

	require.Len(t, prov.requests, 1)
	require.Equal(t, "", prov.requests[0].InitialPrompt,
		"short fragments should not receive the caller glossary prompt; got %q", prov.requests[0].InitialPrompt)
}

// TestVADSegmenter_DisabledLevers reproduces the pre-fix baseline.
// With all three new tunables at zero, behavior should match the
// pre-existing hard-cut + no-context strategy: segment 2 carries no
// audio overlap, no trailing pad, no initial_prompt rollover.
func TestVADSegmenter_DisabledLevers(t *testing.T) {
	prov := &recorderProvider{replies: []string{"a", "b"}}
	strat := &strategy.VADSegmenter{
		Provider:           prov,
		SilenceMs:          200,
		PreRollMs:          0,
		TrailingPadMs:      0,
		InitialPromptWords: 0,
		SilenceRMS:         100,
	}
	_ = sttmocks.NewFakeProvider // import keep
	audio := testaudio.SineSamples(440, 100)
	audio = append(audio, testaudio.SilenceSamples(400)...)
	audio = append(audio, testaudio.SineSamples(660, 100)...)
	audio = append(audio, testaudio.SilenceSamples(400)...)
	_ = runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, chunksFrom(audio))

	require.GreaterOrEqual(t, len(prov.requests), 2)
	require.Equal(t, "", prov.requests[1].InitialPrompt,
		"zero initial_prompt_words should suppress rollover")
}

// TestVADSegmenter_SilenceBoundaryNeverCarriesPreviousSpeech asserts the
// regression that lost whole utterances in paused long turns: the next
// segment after a silence cut must begin with silence/pre-roll before its own
// speech, never with the previous utterance's speech tail. Whisper emits only
// that leading tail when a pause follows it, silently dropping the new speech.
func TestVADSegmenter_SilenceBoundaryNeverCarriesPreviousSpeech(t *testing.T) {
	prov := &recorderProvider{replies: []string{"first utterance", "second utterance"}}
	strat := &strategy.VADSegmenter{
		Provider:      prov,
		SilenceMs:     200,
		PreRollMs:     300,
		TrailingPadMs: 0,
		SilenceRMS:    100,
	}
	// 100ms tone | 1200ms silence | 100ms tone | trailing silence.
	audio := testaudio.SineSamples(440, 100)
	audio = append(audio, testaudio.SilenceSamples(1200)...)
	audio = append(audio, testaudio.SineSamples(660, 100)...)
	audio = append(audio, testaudio.SilenceSamples(400)...)

	_ = runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, chunksFrom(audio))
	require.GreaterOrEqual(t, len(prov.requests), 2, "expected two segments, got %d", len(prov.requests))

	// The second request must not start with the previous utterance's voiced
	// tail: its leading frame is silence, and its audio still contains the
	// second tone after that.
	seg2 := prov.requests[1].Audio
	require.NotEmpty(t, seg2)
	lead := seg2[:min(len(seg2), 20*16000/1000*sampleBytes)]
	require.Less(t, framePeak(lead), 100.0, "second segment must open in silence pre-roll, not previous speech")
	require.GreaterOrEqual(t, len(seg2), 300*16000/1000*sampleBytes,
		"second segment should include silence pre-roll before its own voiced onset")
}

func framePeak(pcm []byte) float64 {
	var peak float64
	for i := 0; i+1 < len(pcm); i += 2 {
		v := float64(int16(uint16(pcm[i]) | uint16(pcm[i+1])<<8))
		if v < 0 {
			v = -v
		}
		if v > peak {
			peak = v
		}
	}
	return peak
}

func TestOverlapPauseCrossingMaxWindowPreservesTail(t *testing.T) {
	audio := testaudio.SineSamples(440, 9600)
	audio = append(audio, testaudio.SilenceSamples(500)...)
	provider := &recorderProvider{replies: []string{"First sentence.", "Last word."}}
	strat := &strategy.OverlapAgree{Provider: provider, Trigger: strategy.TriggerVAD, WindowMs: 2000, CommitRuns: 2, MaxWindowMs: 10000, SilenceMs: 500}
	events := runStrategy(t, t.Context(), strat, sttchain.StreamStart{}, chunksFrom(audio))
	_, _, final := segmentsAndFinal(t, events)
	require.Equal(t, "First sentence. Last word.", final)
	require.Len(t, provider.requests, 2)
	require.Len(t, provider.requests[1].Audio, 9600)
}

func TestVADPausePreservesFullyRepeatedSpeech(t *testing.T) {
	provider := &recorderProvider{replies: []string{"Go.", "Go.", "Never replace eight dollars.", "Replace eight dollars."}}
	strat := &strategy.VADSegmenter{Provider: provider, SilenceMs: 1200, PreRollMs: 800, TrailingPadMs: 200, InitialPromptWords: 20}
	var audio []byte
	for i := 0; i < 4; i++ {
		audio = append(audio, testaudio.SineSamples(440, 600)...)
		audio = append(audio, testaudio.SilenceSamples(1600)...)
	}
	events := runStrategy(t, t.Context(), strat, sttchain.StreamStart{}, chunksFrom(audio))
	_, _, final := segmentsAndFinal(t, events)
	require.Equal(t, "Go. Go. Never replace eight dollars. Replace eight dollars.", final)
}

func TestVADOnlyForcedCutsOfferHistoryRetry(t *testing.T) {
	prov := &recorderProvider{replies: []string{"first", "second", "last"}}
	strat := &strategy.VADSegmenter{Provider: prov, MaxSegmentMs: 2400, InitialPromptWords: 5}
	runStrategy(t, t.Context(), strat, sttchain.StreamStart{InitialPrompt: "Vrooli"}, chunksFrom(testaudio.SineSamples(440, 5500)))
	require.Len(t, prov.requests, 3)
	require.Nil(t, prov.requests[0].PromptWithoutHistory)
	require.Equal(t, "Vrooli first", prov.requests[1].InitialPrompt)
	require.NotNil(t, prov.requests[1].PromptWithoutHistory)
	require.Equal(t, "Vrooli", *prov.requests[1].PromptWithoutHistory)
	require.Nil(t, prov.requests[2].PromptWithoutHistory)
}

func TestDictationRepeatedPrefixUsesActualAudioOverlap(t *testing.T) {
	for _, tc := range []struct {
		name    string
		pause   bool
		preRoll int
		want    string
	}{
		{"pause with configured padding", true, 400, "check the lock again"},
		{"continuous without shared samples", false, 0, "check the lock again"},
		{"short overlap cannot explain three words", false, 100, "check the lock again"},
		{"continuous shared audio", false, 400, "again"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			audio := testaudio.SineSamples(440, 2200)
			if tc.pause {
				audio = append(audio, testaudio.SilenceSamples(700)...)
			}
			audio = append(audio, testaudio.SineSamples(660, 2100)...)
			prov := &recorderProvider{replies: []string{"check the lock", "check the lock again"}}
			strat := &strategy.VADSegmenter{Provider: prov, MaxSegmentMs: 4000, SilenceMs: 600, TrailingPadMs: 300, PreRollMs: tc.preRoll, InitialPromptWords: 5}
			events := runStrategy(t, t.Context(), strat, sttchain.StreamStart{Dictation: true}, chunksFrom(audio))
			var segments []*sttchain.SegmentEvent
			var final string
			for _, e := range events {
				if e.Segment != nil {
					segments = append(segments, e.Segment)
				}
				if e.Done != nil {
					final = e.Done.FinalText
				}
			}
			require.Len(t, segments, 2)
			require.Equal(t, !tc.pause && tc.preRoll > 0, segments[1].StartSample < segments[0].EndSample)
			require.Equal(t, tc.want, segments[1].Text)
			require.Equal(t, "check the lock "+tc.want, final)
		})
	}
}

func TestDictationOverlapRespectsNewWordTiming(t *testing.T) {
	for _, tc := range []struct {
		name    string
		start   float64
		partial bool
		want    string
	}{
		{"shared echo", .05, false, "again"},
		{"independent repeat", .45, false, "cancel again"},
		{"incomplete timing", .45, true, "again"},
		{"outside audio", 8, false, "again"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
			calls := 0
			p.TranscribeFn = func(context.Context, sttchain.Request) (*sttchain.Result, error) {
				calls++
				if calls == 1 {
					return &sttchain.Result{Text: "Never cancel"}, nil
				}
				return &sttchain.Result{Text: "cancel again", WordTimingsPartial: tc.partial, Words: []sttchain.TimedWord{
					{Word: "cancel", Start: tc.start, End: tc.start + .1},
					{Word: "again", Start: tc.start + .12, End: tc.start + .25},
				}}, nil
			}
			strat := &strategy.VADSegmenter{Provider: p, MaxSegmentMs: 4000, PreRollMs: 400}
			events := runStrategy(t, t.Context(), strat, sttchain.StreamStart{Dictation: true}, chunksFrom(testaudio.SineSamples(440, 4500)))
			segments, _, final := segmentsAndFinal(t, events)
			require.Equal(t, []string{"Never cancel", tc.want}, segments)
			require.Equal(t, "Never cancel "+tc.want, final)
		})
	}
}

func TestVADDoesNotPrimeNextSegmentWithSingleWordLoop(t *testing.T) {
	first := "Check the " + strings.TrimSpace(strings.Repeat("office Office. ", 10))
	prov := &recorderProvider{replies: []string{first, "Check the garden."}}
	strat := &strategy.VADSegmenter{Provider: prov, MaxSegmentMs: 2400, InitialPromptWords: 20}
	events := runStrategy(t, t.Context(), strat, sttchain.StreamStart{InitialPrompt: "Vrooli", Dictation: true}, chunksFrom(testaudio.SineSamples(440, 4800)))
	_, _, final := segmentsAndFinal(t, events)
	require.Equal(t, first+" Check the garden.", final)
	require.Len(t, prov.requests, 2)
	require.Equal(t, "Vrooli", prov.requests[1].InitialPrompt)
	require.Nil(t, prov.requests[1].PromptWithoutHistory)
}
