package strategy_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/strategy"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
	"audio-tools/testsupport/stt/segmenter/testaudio"
)

// TestVADSegmenter_RetainsAudioAfterProviderFailure proves a failed boundary
// does not advance the segment cursor. The next boundary retries the same
// speech plus the newly arrived audio, and the recovered transcript reaches
// the consumer instead of the first utterance disappearing silently.
func TestVADSegmenter_RetainsAudioAfterProviderFailure(t *testing.T) {
	var calls int
	prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	prov.TranscribeFn = func(context.Context, sttchain.Request) (*sttchain.Result, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("temporary provider outage")
		}
		return &sttchain.Result{Text: "recovered speech", Tier: sttchain.TierLocal, ProviderID: "fake", ModelID: "fake"}, nil
	}
	strat := &strategy.VADSegmenter{Provider: prov, SilenceMs: 200, PreRollMs: 0, TrailingPadMs: 0}
	audio := append(testaudio.SineSamples(440, 200), testaudio.SilenceSamples(240)...)
	audio = append(audio, testaudio.SineSamples(440, 200)...)
	audio = append(audio, testaudio.SilenceSamples(240)...)
	got := runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, chunksFrom(audio))

	var segments []string
	var retries int
	for _, ev := range got {
		switch ev.Kind {
		case sttchain.StreamEventSegment:
			segments = append(segments, ev.Segment.Text)
		case sttchain.StreamEventError:
			t.Fatalf("browser would terminate a recoverable turn: %v", ev.Error)
		case sttchain.StreamEventSessionStatus:
			require.Equal(t, "retrying", ev.SessionStatus.State)
			require.NotContains(t, ev.SessionStatus.RecoveryGuidance, "temporary provider outage")
			retries++
		}
	}
	require.GreaterOrEqual(t, calls, 2, "a later VAD boundary must retry the retained segment")
	require.Equal(t, 1, retries, "a retained attempt must be visible as a status")
	require.Contains(t, segments, "recovered speech", "retained audio must reach the consumer after retry")
}

func TestVADSegmenterFallsBackWhenNeuralEndpointIsUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "resource unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	provider.TranscribeFn = func(context.Context, sttchain.Request) (*sttchain.Result, error) {
		return &sttchain.Result{Text: "energy fallback worked", Tier: sttchain.TierLocal}, nil
	}
	segmenter := &strategy.VADSegmenter{Provider: provider, SpeechActivityURL: server.URL, SilenceMs: 200, PreRollMs: 0, TrailingPadMs: 0}
	audio := append(testaudio.SineSamples(440, 250), testaudio.SilenceSamples(240)...)
	events := runStrategy(t, context.Background(), segmenter, sttchain.StreamStart{}, chunksFrom(audio))
	var segments int
	for _, event := range events {
		if event.Kind == sttchain.StreamEventSegment && event.Segment != nil && event.Segment.Text == "energy fallback worked" {
			segments++
		}
	}
	require.Equal(t, 1, segments, "unavailable neural scoring must retain the energy VAD path")
}

func TestVADSegmenter_EmitsDistinctAbsoluteSegmentIdentity(t *testing.T) {
	prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	var call int
	prov.TranscribeFn = func(context.Context, sttchain.Request) (*sttchain.Result, error) {
		call++
		return &sttchain.Result{Text: fmt.Sprintf("segment %d", call), Tier: sttchain.TierLocal, ProviderID: "fake", ModelID: "fake"}, nil
	}
	strat := &strategy.VADSegmenter{Provider: prov, SilenceMs: 200, PreRollMs: 0, TrailingPadMs: 0}
	audio := testaudio.SineSamples(440, 250)
	audio = append(audio, testaudio.SilenceSamples(250)...)
	audio = append(audio, testaudio.SineSamples(440, 250)...)
	audio = append(audio, testaudio.SilenceSamples(250)...)
	audio = append(audio, testaudio.SineSamples(440, 250)...)
	audio = append(audio, testaudio.SilenceSamples(250)...)
	got := runStrategy(t, context.Background(), strat, sttchain.StreamStart{SessionID: "identity-test"}, chunksFrom(audio))

	var segments []*sttchain.SegmentEvent
	for _, ev := range got {
		if ev.Kind == sttchain.StreamEventSegment && ev.Segment != nil {
			segments = append(segments, ev.Segment)
		}
	}
	require.GreaterOrEqual(t, len(segments), 3)
	seen := make(map[string]struct{}, len(segments))
	for i, segment := range segments {
		require.NotEmpty(t, segment.SegmentID)
		_, duplicate := seen[segment.SegmentID]
		require.False(t, duplicate, "segment %d reused id %q", i, segment.SegmentID)
		seen[segment.SegmentID] = struct{}{}
		require.Greater(t, segment.EndSample, segment.StartSample)
		if i > 0 {
			require.GreaterOrEqual(t, segment.StartSample, segments[i-1].EndSample)
		}
	}
}

func TestVADSegmenter_PreservesOnlyNewWordTimingsWithAbsoluteSegmentOffset(t *testing.T) {
	var call int
	prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	prov.TranscribeFn = func(context.Context, sttchain.Request) (*sttchain.Result, error) {
		call++
		if call == 1 {
			return &sttchain.Result{Text: "alpha beta", Words: []sttchain.TimedWord{
				{Word: "alpha", Start: .05, End: .2}, {Word: "beta", Start: .25, End: .4},
			}, Tier: sttchain.TierLocal, ProviderID: "fake", ModelID: "whisper-large-v3-turbo"}, nil
		}
		return &sttchain.Result{Text: "beta gamma", Words: []sttchain.TimedWord{
			{Word: "beta", Start: .05, End: .2}, {Word: "gamma", Start: .25, End: .4},
		}, Tier: sttchain.TierLocal, ProviderID: "fake", ModelID: "whisper-large-v3-turbo"}, nil
	}
	strat := &strategy.VADSegmenter{Provider: prov, SilenceMs: 200, PreRollMs: 0, TrailingPadMs: 0}
	audio := testaudio.SineSamples(440, 250)
	audio = append(audio, testaudio.SilenceSamples(250)...)
	audio = append(audio, testaudio.SineSamples(440, 250)...)
	audio = append(audio, testaudio.SilenceSamples(250)...)
	events := runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, chunksFrom(audio))

	var segments []*sttchain.SegmentEvent
	for _, event := range events {
		if event.Kind == sttchain.StreamEventSegment && event.Segment != nil {
			segments = append(segments, event.Segment)
		}
	}
	require.Len(t, segments, 2)
	require.Equal(t, "whisper-large-v3-turbo", segments[0].ModelID)
	require.Equal(t, "whisper-large-v3-turbo", segments[1].ModelID)
	require.Equal(t, "alpha beta", segments[0].Text)
	require.Len(t, segments[0].Words, 2)
	require.Equal(t, "gamma", segments[1].Text)
	require.Equal(t, []sttchain.TimedWord{{Word: "gamma", Start: .25, End: .4}}, segments[1].Words,
		"the repeated beta word must not be counted twice or shift later lexical alignment")
	require.Greater(t, segments[1].StartSample, int64(0))
	absoluteStartSeconds := float64(segments[1].StartSample)/16000 + segments[1].Words[0].Start
	require.Greater(t, absoluteStartSeconds, segments[1].Words[0].Start,
		"provider-relative word interval becomes recording-relative when the evaluator adds StartSample")
}

// vadStateEvents extracts the VadState ticks from a strategy event run.
func vadStateEvents(events []sttchain.StreamEvent) []*sttchain.VadStateEvent {
	var out []*sttchain.VadStateEvent
	for _, ev := range events {
		if ev.Kind == sttchain.StreamEventVadState && ev.VadState != nil {
			out = append(out, ev.VadState)
		}
	}
	return out
}

// TestVADSegmenter_EmitsVadStateOnTransition asserts that a speech→silence
// transition produces at least one vad-state tick with Voiced=false, and
// that voiced frames produce at least one Voiced=true tick.
func TestVADSegmenter_EmitsVadStateOnTransition(t *testing.T) {
	prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	prov.TranscribeFn = func(context.Context, sttchain.Request) (*sttchain.Result, error) {
		return &sttchain.Result{Text: "segment", Tier: sttchain.TierLocal, ProviderID: "fake", ModelID: "fake", Latency: time.Millisecond}, nil
	}
	strat := &strategy.VADSegmenter{Provider: prov}
	got := runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, chunksFrom(testaudio.SpeechTonePauseTone3s()))

	ticks := vadStateEvents(got)
	require.NotEmpty(t, ticks, "expected at least one vad-state tick on a speech→silence run")

	var voicedSeen, silenceSeen bool
	var prevSeq uint64
	for i, ev := range ticks {
		if ev.Voiced {
			voicedSeen = true
		} else {
			silenceSeen = true
		}
		require.Equal(t, int64(1200), ev.SilenceTimeoutMs, "tick #%d must echo SilenceMs=1200 default", i)
		// Monotonic per-stream tick sequence.
		require.Greater(t, ev.TickSeq, prevSeq, "tick #%d sequence must be strictly increasing", i)
		prevSeq = ev.TickSeq
	}
	require.False(t, got[len(got)-1].Done.NoSpeechDetected)
	require.True(t, voicedSeen, "expected at least one Voiced=true tick during sine-tone segment")
	require.True(t, silenceSeen, "expected at least one Voiced=false tick during the 700 ms silence segment")
}

// TestVADSegmenter_NoVadStateBeforeFirstVoice asserts that pure-silence
// input produces zero vad-state events — the plan §8 contract:
// "no event before first speech in a segment".
func TestVADSegmenter_NoVadStateBeforeFirstVoice(t *testing.T) {
	prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	strat := &strategy.VADSegmenter{Provider: prov}
	got := runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, chunksFrom(testaudio.Silence1s()))

	ticks := vadStateEvents(got)
	require.True(t, got[len(got)-1].Done.NoSpeechDetected)
	require.Empty(t, ticks, "pure-silence input must not emit any vad-state ticks before first voiced frame")
}

// TestVADSegmenter_VadStateThrottledInSilence asserts the throttle ceiling
// for sustained silence: at most ~one tick per ~50 ms of silence (the
// throttle is wall-clock, so we tolerate small jitter from CI machines).
// The fixture is 100 ms sine + 1000 ms silence — that's 50 silent frames at
// 20 ms/frame. We assert the silence-side tick count stays modest.
func TestVADSegmenter_VadStateThrottledInSilence(t *testing.T) {
	prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	prov.TranscribeFn = func(context.Context, sttchain.Request) (*sttchain.Result, error) {
		return &sttchain.Result{Text: "x", Tier: sttchain.TierLocal, ProviderID: "fake", ModelID: "fake"}, nil
	}
	// Use a long SilenceMs so the segment doesn't flush mid-run; we just
	// want to count emission cadence.
	strat := &strategy.VADSegmenter{Provider: prov, SilenceMs: 5000}
	audio := append(testaudio.SineSamples(440, 100), testaudio.SilenceSamples(1000)...)
	got := runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, chunksFrom(audio))

	ticks := vadStateEvents(got)
	// 1000 ms of silence at ≤20 Hz max ceiling = ≤20 silence ticks. Allow
	// a small headroom for the leading voiced tick + the transition tick.
	require.LessOrEqual(t, len(ticks), 25, "throttle ceiling exceeded: got %d ticks", len(ticks))
}

// TestVADSegmenter_VadStateBeforeFlushReachesTimeout asserts that the last
// vad-state tick before a segment flush carries SilenceElapsedMs close to
// SilenceMs (within one frame). This is the property the UI ring relies on
// to visibly complete at the segment-cut moment.
func TestVADSegmenter_VadStateBeforeFlushReachesTimeout(t *testing.T) {
	prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	prov.TranscribeFn = func(context.Context, sttchain.Request) (*sttchain.Result, error) {
		return &sttchain.Result{Text: "seg", Tier: sttchain.TierLocal, ProviderID: "fake", ModelID: "fake"}, nil
	}
	// 700 ms is the default; the SpeechTonePauseTone3s fixture has exactly 700 ms of
	// silence between two tones, so the first silence run is what we want.
	strat := &strategy.VADSegmenter{Provider: prov}
	got := runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, chunksFrom(testaudio.SpeechTonePauseTone3s()))

	// Find the last silence tick that came before the first Segment event.
	var lastSilenceBeforeSeg *sttchain.VadStateEvent
	for _, ev := range got {
		if ev.Kind == sttchain.StreamEventSegment {
			break
		}
		if ev.Kind == sttchain.StreamEventVadState && ev.VadState != nil && !ev.VadState.Voiced {
			lastSilenceBeforeSeg = ev.VadState
		}
	}
	require.NotNil(t, lastSilenceBeforeSeg, "expected at least one silence tick before the segment flush")
	// Allow one frame of slack (20 ms).
	require.GreaterOrEqual(t, lastSilenceBeforeSeg.SilenceElapsedMs, int64(700-20),
		"last silence tick must reach close to SilenceMs (got %d)", lastSilenceBeforeSeg.SilenceElapsedMs)
}

// TestVADSegmenter_EmitsTickAtOrPastTimeout is the auto-stop SSOT regression.
// The client's decideAutoStop fires ONLY on a tick with
// SilenceElapsedMs >= SilenceTimeoutMs. The emit throttle once skipped that
// exact threshold-crossing tick (the last emitted elapsed landed a frame
// short, e.g. 2960 of 3000) while the segment cut reset the silence counter on
// the same frame — so the client never observed the threshold and the
// auto-stop ring hung visually full without ever stopping. Unlike
// "...ReachesTimeout" above (which only checks "close to"), this asserts the
// strict >= contract the decision boundary depends on.
func TestVADSegmenter_EmitsTickAtOrPastTimeout(t *testing.T) {
	prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	prov.TranscribeFn = func(context.Context, sttchain.Request) (*sttchain.Result, error) {
		return &sttchain.Result{Text: "seg", Tier: sttchain.TierLocal, ProviderID: "fake", ModelID: "fake"}, nil
	}
	strat := &strategy.VADSegmenter{Provider: prov, SilenceMs: 1000}
	// 100 ms tone, then 1400 ms silence — well past the 1000 ms threshold, so
	// the silence counter crosses silenceFramesNeeded and the cut fires.
	audio := append(testaudio.SineSamples(440, 100), testaudio.SilenceSamples(1400)...)
	got := runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, chunksFrom(audio))

	ticks := vadStateEvents(got)
	require.NotEmpty(t, ticks, "expected vad-state ticks")
	reached := false
	for _, ev := range ticks {
		require.Greater(t, ev.SilenceTimeoutMs, int64(0), "timeout must be positive")
		if ev.SilenceElapsedMs >= ev.SilenceTimeoutMs {
			reached = true
		}
	}
	require.True(t, reached,
		"auto-stop contract: a vad-state tick must reach SilenceElapsedMs >= SilenceTimeoutMs at the silence threshold (decideAutoStop depends on it)")
}

// TestVADSegmenter_SetsSilenceTimedOutAtTimeout is the latch-signal contract.
// The client latches one-shot auto-stop on the self-describing SilenceTimedOut
// flag rather than re-deriving the threshold from a float compare inside a
// 250 ms freshness window (the old wedge: the single threshold tick aged out
// of the window before the RAF loop consumed it, and no further ticks arrive
// after the segment cut). This asserts the server sets SilenceTimedOut exactly
// on the threshold-crossing tick, and never before the threshold is reached.
func TestVADSegmenter_SetsSilenceTimedOutAtTimeout(t *testing.T) {
	prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	prov.TranscribeFn = func(context.Context, sttchain.Request) (*sttchain.Result, error) {
		return &sttchain.Result{Text: "seg", Tier: sttchain.TierLocal, ProviderID: "fake", ModelID: "fake"}, nil
	}
	strat := &strategy.VADSegmenter{Provider: prov, SilenceMs: 1000}
	audio := append(testaudio.SineSamples(440, 100), testaudio.SilenceSamples(1400)...)
	got := runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, chunksFrom(audio))

	ticks := vadStateEvents(got)
	require.NotEmpty(t, ticks, "expected vad-state ticks")
	timedOutSeen := false
	for i, ev := range ticks {
		if ev.SilenceTimedOut {
			timedOutSeen = true
			require.GreaterOrEqual(t, ev.SilenceElapsedMs, ev.SilenceTimeoutMs,
				"tick #%d set SilenceTimedOut but elapsed (%d) is below timeout (%d)",
				i, ev.SilenceElapsedMs, ev.SilenceTimeoutMs)
		} else {
			require.Less(t, ev.SilenceElapsedMs, ev.SilenceTimeoutMs,
				"tick #%d left SilenceTimedOut=false but elapsed (%d) already reached timeout (%d)",
				i, ev.SilenceElapsedMs, ev.SilenceTimeoutMs)
		}
	}
	require.True(t, timedOutSeen,
		"auto-stop latch contract: exactly one threshold-crossing tick must carry SilenceTimedOut=true")
}

// TestVADSegmenter_TimedOutTickAfterMultipleSegmentCuts asserts that the
// threshold-crossing tick fires after a segment cut has already reset the
// hasVoiced flag, when silence continues past the threshold a SECOND time.
// Regression: the prior implementation gated ALL VAD-state emits behind
// `if hasVoiced`. After flushSegment reset hasVoiced=false, subsequent silence
// accumulation produced zero ticks — so the client never observed the
// SilenceTimedOut latch in continued-silence cases and the one-shot mic hung
// with the progress ring visually full but no stop firing. The fix hoists the
// timedOut emit out of the hasVoiced gate. Scripts: tone, long silence so
// threshold is crossed once (cut fires + latched tick), then more silence so
// the threshold is crossed AGAIN with hasVoiced=false — at least two ticks
// with SilenceTimedOut=true must be observed.
func TestVADSegmenter_TimedOutTickAfterMultipleSegmentCuts(t *testing.T) {
	prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	prov.TranscribeFn = func(context.Context, sttchain.Request) (*sttchain.Result, error) {
		return &sttchain.Result{Text: "seg", Tier: sttchain.TierLocal, ProviderID: "fake", ModelID: "fake"}, nil
	}
	// Short SilenceMs so we can cross the threshold twice in a reasonable
	// fixture: 100 ms tone + 1400 ms silence (cut + first timedOut tick) +
	// 1400 ms more silence (no new voicing → second timedOut tick must still
	// fire even though hasVoiced was reset by the cut).
	strat := &strategy.VADSegmenter{Provider: prov, SilenceMs: 600}
	audio := append(testaudio.SineSamples(440, 100), testaudio.SilenceSamples(1400)...)
	audio = append(audio, testaudio.SilenceSamples(1400)...)
	got := runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, chunksFrom(audio))

	ticks := vadStateEvents(got)
	require.NotEmpty(t, ticks, "expected vad-state ticks")
	timedOutCount := 0
	for _, ev := range ticks {
		if ev.SilenceTimedOut {
			timedOutCount++
		}
	}
	require.GreaterOrEqual(t, timedOutCount, 2,
		"continued-silence contract: expected at least 2 SilenceTimedOut=true ticks "+
			"(one at the cut, one in subsequent silence after hasVoiced was reset), got %d",
		timedOutCount)
}

func TestDictationPauseKeepsOneDecodeUntilRelease(t *testing.T) {
	for _, pause := range []int{600, 2500, 5000} {
		t.Run(fmt.Sprint(pause), func(t *testing.T) {
			audio := append(testaudio.SineSamples(440, 400), testaudio.SilenceSamples(pause)...)
			audio = append(audio, testaudio.SineSamples(660, 400)...)
			prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
			var inputs [][]byte
			prov.TranscribeFn = func(_ context.Context, r sttchain.Request) (*sttchain.Result, error) {
				inputs = append(inputs, r.Audio)
				return &sttchain.Result{Text: "Keep going.", Tier: sttchain.TierLocal}, nil
			}
			events := runStrategy(t, t.Context(), &strategy.VADSegmenter{Provider: prov, SilenceMs: 600}, sttchain.StreamStart{Dictation: true}, chunksFrom(audio))
			require.Len(t, inputs, 1)
			require.Equal(t, audio, inputs[0])
			segments := 0
			var timeout bool
			for _, e := range events {
				if e.Segment != nil {
					segments++
					require.Equal(t, int64(len(audio)/2), e.Segment.EndSample)
				}
				if e.VadState != nil && e.VadState.SilenceTimedOut {
					timeout = true
				}
			}
			require.True(t, timeout, "the silence tick remains observable")
			require.Equal(t, 1, segments)
			require.Equal(t, "Keep going.", events[len(events)-1].Done.FinalText)
		})
	}
}

func TestDictationPreservesBoundOnContinuousSpeech(t *testing.T) {
	prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	var sizes []int
	prov.TranscribeFn = func(_ context.Context, r sttchain.Request) (*sttchain.Result, error) {
		sizes = append(sizes, len(r.Audio))
		return &sttchain.Result{Text: fmt.Sprint(len(sizes)), Tier: sttchain.TierLocal}, nil
	}
	runStrategy(t, t.Context(), &strategy.VADSegmenter{Provider: prov, MaxSegmentMs: 1000}, sttchain.StreamStart{Dictation: true}, chunksFrom(testaudio.SineSamples(440, 2400)))
	require.Equal(t, []int{32000, 32000, 12800}, sizes)
}

func TestDictationLimitUsesPreviousPauseWithoutLosingVoicedSuffix(t *testing.T) {
	audio := append(testaudio.SineSamples(440, 2200), testaudio.SilenceSamples(700)...)
	audio = append(audio, testaudio.SineSamples(660, 1100)...)
	prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	var inputs [][]byte
	prov.TranscribeFn = func(_ context.Context, r sttchain.Request) (*sttchain.Result, error) {
		inputs = append(inputs, r.Audio)
		return &sttchain.Result{Text: fmt.Sprint(len(inputs)), Tier: sttchain.TierLocal}, nil
	}
	runStrategy(t, t.Context(), &strategy.VADSegmenter{Provider: prov, MaxSegmentMs: 4000, SilenceMs: 600}, sttchain.StreamStart{Dictation: true}, chunksFrom(audio))
	require.Equal(t, 2, len(inputs))
	require.GreaterOrEqual(t, len(inputs[0]), 2200*32)
	require.LessOrEqual(t, len(inputs[0]), 2900*32)
	require.Equal(t, audio, append(inputs[0], inputs[1]...))
}

func TestDictationRetainedAttemptTerminatesOnlyAtRelease(t *testing.T) {
	for _, recoverAtRelease := range []bool{false, true} {
		t.Run(fmt.Sprint(recoverAtRelease), func(t *testing.T) {
			audio := testaudio.SineSamples(440, 1020)
			prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
			var attempts [][]byte
			prov.TranscribeFn = func(_ context.Context, req sttchain.Request) (*sttchain.Result, error) {
				attempts = append(attempts, req.Audio)
				if len(attempts) == 1 {
					return nil, nil
				}
				if !recoverAtRelease {
					return nil, errors.New("still unavailable")
				}
				return &sttchain.Result{Text: "whole turn"}, nil
			}
			events, err := runStrategyResult(t, t.Context(), &strategy.VADSegmenter{Provider: prov, MaxSegmentMs: 1000}, sttchain.StreamStart{SessionID: "turn", Generation: 2, Dictation: true}, chunksFrom(audio))
			require.Equal(t, recoverAtRelease, err == nil, "unexpected release result: %v", err)
			require.Equal(t, 2, len(attempts))
			require.Equal(t, audio, attempts[1])
			var sequence []string
			for _, event := range events {
				switch event.Kind {
				case sttchain.StreamEventSessionStatus:
					require.Equal(t, "turn", event.SessionStatus.SessionID)
					require.EqualValues(t, 2, event.SessionStatus.Generation)
					sequence = append(sequence, event.SessionStatus.State)
				case sttchain.StreamEventError:
					sequence = append(sequence, "failed")
				case sttchain.StreamEventSegment:
					sequence = append(sequence, event.Segment.Text)
				case sttchain.StreamEventDone:
					sequence = append(sequence, "done")
				}
			}
			outcome := "failed"
			if recoverAtRelease {
				outcome = "whole turn"
			}
			require.Equal(t, []string{"retrying", outcome, "done"}, sequence)
		})
	}
}

func TestVADNoSpeechRequiresFullTurnAndEvaluatedFrames(t *testing.T) {
	prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	strat := &strategy.VADSegmenter{Provider: prov}
	for name, chunk := range map[string]sttchain.AudioChunk{
		"suffix":        {Audio: testaudio.Silence1s(), StartSample: 1600},
		"partial frame": {Audio: make([]byte, 2)},
	} {
		t.Run(name, func(t *testing.T) {
			ch := make(chan sttchain.AudioChunk, 1)
			ch <- chunk
			close(ch)
			got := runStrategy(t, context.Background(), strat, sttchain.StreamStart{}, ch)
			require.False(t, got[len(got)-1].Done.NoSpeechDetected)
		})
	}
}

func TestDictationLimitPrefersPaddedGapWithoutEarlyTimeout(t *testing.T) {
	for _, tc := range []struct {
		name       string
		gap, limit int
		dictation  bool
		first      int
	}{
		{"padding on both sides", 400, 4000, true, 2400},
		{"too short to pad", 380, 4000, true, 4000},
		{"no forced cut", 400, 5000, true, 4400},
		{"conversation keeps original boundary", 400, 4000, false, 4000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			audio := append(testaudio.SineSamples(440, 2200), testaudio.SilenceSamples(tc.gap)...)
			audio = append(audio, testaudio.SineSamples(660, 2200-tc.gap)...)
			prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
			var inputs [][]byte
			prov.TranscribeFn = func(_ context.Context, r sttchain.Request) (*sttchain.Result, error) {
				inputs = append(inputs, r.Audio)
				return &sttchain.Result{Text: fmt.Sprint(len(inputs)), Tier: sttchain.TierLocal}, nil
			}
			events := runStrategy(t, t.Context(), &strategy.VADSegmenter{Provider: prov, MaxSegmentMs: tc.limit, SilenceMs: 1200, TrailingPadMs: 200}, sttchain.StreamStart{Dictation: tc.dictation}, chunksFrom(audio))
			require.NotEmpty(t, inputs)
			require.Len(t, inputs[0], tc.first*32)
			var decoded []byte
			for _, b := range inputs {
				decoded = append(decoded, b...)
			}
			require.Equal(t, audio, decoded)
			for _, ev := range events {
				if ev.VadState != nil {
					require.False(t, ev.VadState.SilenceTimedOut)
				}
			}
		})
	}
}

func TestDictationFailedPauseRetriesWithResumedSpeech(t *testing.T) {
	audio := append(testaudio.SineSamples(440, 2200), testaudio.SilenceSamples(400)...)
	audio = append(audio, testaudio.SineSamples(660, 2300)...)
	prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	var inputs [][]byte
	prov.TranscribeFn = func(_ context.Context, req sttchain.Request) (*sttchain.Result, error) {
		inputs = append(inputs, req.Audio)
		if len(req.Audio) == 2400*32 {
			return &sttchain.Result{}, nil
		}
		return &sttchain.Result{Text: "accepted", Tier: sttchain.TierLocal}, nil
	}
	segmenter := &strategy.VADSegmenter{Provider: prov, MaxSegmentMs: 4000, SilenceMs: 1200, TrailingPadMs: 200}
	runStrategy(t, t.Context(), segmenter, sttchain.StreamStart{Dictation: true}, chunksFrom(audio))
	require.GreaterOrEqual(t, len(inputs), 2)
	require.Len(t, inputs[0], 2400*32)
	require.Greater(t, len(inputs[1]), 4000*32, "retry must include speech recorded after the failed pause")
	require.Len(t, inputs, 3)
	require.Equal(t, audio, append(inputs[1], inputs[2]...))
}

func TestDictationDecoderPauseCapPreservesOriginalClock(t *testing.T) {
	tone := testaudio.SineSamples(440, 1000)
	gap := testaudio.SilenceSamples(2000)
	audio := append(append(append(append(append([]byte{}, tone...), gap...), tone...), gap...), tone...)
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	var sent []byte
	calls := 0
	provider.TranscribeFn = func(_ context.Context, r sttchain.Request) (*sttchain.Result, error) {
		calls++
		sent = r.Audio
		return &sttchain.Result{Text: "one two three", Words: []sttchain.TimedWord{
			{Word: "one", Start: 0, End: 0.9}, {Word: "two", Start: 1.9, End: 2.7}, {Word: "three", Start: 3.7, End: 4.5},
		}}, nil
	}
	v := &strategy.VADSegmenter{Provider: provider, DecodePauseMs: 800, SilenceMs: 1200}
	events := runStrategy(t, t.Context(), v, sttchain.StreamStart{Dictation: true}, chunksFrom(audio))
	require.Equal(t, 1, calls)
	require.Len(t, sent, 4600*32)
	for i := range 3 {
		require.Equal(t, tone, sent[i*1800*32:(i*1800+1000)*32])
	}
	_, _, final := segmentsAndFinal(t, events)
	var segments []*sttchain.SegmentEvent
	for _, ev := range events {
		if ev.Segment != nil {
			segments = append(segments, ev.Segment)
		}
	}
	require.Equal(t, "one two three", final)
	require.Len(t, segments, 1)
	require.Equal(t, audio, segments[0].Audio)
	require.Equal(t, int64(len(audio)/2), segments[0].EndSample)
	require.Len(t, segments[0].Words, 3)
	for i, w := range segments[0].Words {
		require.InDelta(t, []float64{0, 3.1, 6.1}[i], w.Start, 0.00001)
		require.InDelta(t, []float64{0.9, 3.9, 6.9}[i], w.End, 0.00001)
	}
}
