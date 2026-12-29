package segmenter

import (
	"bytes"
	"context"
	"testing"

	"audio-tools/internal/stt"
	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/egress"
	"audio-tools/internal/stt/strategy"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
	"github.com/stretchr/testify/require"
)

type overlapSpeaker struct {
	match bool
	heard [][]byte
}

func (*overlapSpeaker) AllowMissingAudio() bool { return false }
func (p *overlapSpeaker) Evaluate(_ context.Context, pcm []byte) egress.SpeakerVerdict {
	p.heard = append(p.heard, bytes.Clone(pcm))
	return egress.SpeakerVerdict{Allowed: p.match, Applied: true, Matched: p.match}
}

func TestOverlapSpeakerRelease(t *testing.T) {
	const text = "The invoice is ready."
	for _, tc := range []struct {
		name  string
		match bool
		want  string
	}{
		{"approved", true, text}, {"rejected", false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &overlapSpeaker{match: tc.match}
			provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
			var recognized [][]byte
			provider.TranscribeFn = func(_ context.Context, req sttchain.Request) (*sttchain.Result, error) {
				recognized = append(recognized, bytes.Clone(req.Audio))
				return &sttchain.Result{Text: text}, nil
			}
			chain := sttchain.NewChain(sttchain.Options{LocalEngines: map[string]sttchain.Provider{"whisper-local": provider}, EnableLocal: true, LocalFirst: true})
			seg := New(Deps{Chain: chain, Selector: stt.NewSelector(&sttmocks.FakeBatchExecutor{}), PrepareSpeaker: fixedSpeaker(p, nil)})
			cfg := stt.Defaults()
			cfg.EngineID = "whisper-local"
			cfg.StrategyPreference = stt.PreferenceOverlap
			start := sttchain.StreamStart{InputFormat: "pcm_s16le", SessionID: "test", Generation: 3, Dictation: true}
			chunks := make(chan sttchain.AudioChunk, 2)
			pcm := bytes.Repeat([]byte{12, 17, 3, 15}, 4000)
			for i := int64(0); i < 2; i++ {
				chunks <- sttchain.AudioChunk{Audio: pcm[i*8000 : (i+1)*8000], StartSample: 100 + i*4000, EndSample: 4100 + i*4000}
			}
			close(chunks)
			out := make(chan sttchain.StreamEvent, 16)
			require.NoError(t, seg.Run(t.Context(), start, cfg, chunks, out))
			events := drain(out)
			require.Len(t, recognized, 1)
			require.Equal(t, pcm, recognized[0])
			require.Len(t, p.heard, 1)
			require.Equal(t, pcm, p.heard[0])
			require.Equal(t, tc.want, doneOf(t, events).FinalText)
			approved, rejected := 0, 0
			for _, ev := range events {
				require.Nil(t, ev.Partial)
				if ev.SpeakerRejection != nil {
					rejected++
				}
				if s := ev.Segment; s != nil {
					approved++
					require.Empty(t, s.Audio)
					require.Equal(t, int64(100), s.StartSample)
					require.Equal(t, int64(8100), s.EndSample)
					require.Equal(t, start.Generation, s.Generation)
					require.NotEmpty(t, s.SegmentID)
				}
			}
			require.Equal(t, 1, approved+rejected)
			require.Equal(t, tc.match, approved == 1)
		})
	}
}

type selectiveSpeaker struct {
	overlapSpeaker
	target []byte
}

func (s *selectiveSpeaker) Evaluate(ctx context.Context, audio []byte) egress.SpeakerVerdict {
	s.match = bytes.Equal(audio, s.target)
	return s.overlapSpeaker.Evaluate(ctx, audio)
}

func TestOverlapSpeakerGrowingWindow(t *testing.T) {
	first := bytes.Repeat([]byte{1, 20}, 16000)
	second := bytes.Repeat([]byte{2, 30}, 16000)
	for _, tc := range []struct {
		name         string
		target       []byte
		want         string
		partial      bool
		onset        float64
		releaseShift bool
	}{
		{"prefix only", first, "alpha", false, 1, false},
		{"suffix only", second, "bravo", false, 1, false},
		{"incomplete timings", second, "", true, 1, false},
		{"overlapping words", second, "", false, .9, false},
		{"release overlaps previous speaker", second, "", false, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &selectiveSpeaker{target: tc.target}
			provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
			calls := 0
			provider.TranscribeFn = func(_ context.Context, req sttchain.Request) (*sttchain.Result, error) {
				calls++
				r := &sttchain.Result{Text: "alpha", Words: []sttchain.TimedWord{{Word: "alpha", End: 1}}}
				if len(req.Audio) > len(first) {
					r.Text = "alpha bravo"
					r.WordTimingsPartial = tc.partial
					r.Words = append(r.Words, sttchain.TimedWord{Word: "bravo", Start: tc.onset, End: 2})
					// On release both words are locally valid, but the boundary
					// shifted into audio already checked for the first speaker.
					if tc.releaseShift && calls == 3 {
						r.Words[0].End = .9
						r.Words[1].Start = .9
					}
				}
				return r, nil
			}
			strat := strategy.OverlapAgree{Provider: provider, Trigger: strategy.TriggerStopwatch, WindowMs: 1000, AdvanceMs: 1000, CommitRuns: 2}
			chunks := make(chan sttchain.AudioChunk, 2)
			chunks <- sttchain.AudioChunk{StartSample: 100, EndSample: 16100, Audio: first}
			chunks <- sttchain.AudioChunk{StartSample: 16100, EndSample: 32100, Audio: second}
			close(chunks)
			in, out := make(chan sttchain.StreamEvent, 16), make(chan sttchain.StreamEvent, 16)
			require.NoError(t, strat.Run(t.Context(), sttchain.StreamStart{InputFormat: "pcm_s16le"}, chunks, in, &sttchain.ConsumptionCursor{}))
			close(in)
			runEgress(t.Context(), true, egress.NewGate(egress.SpeakerStage{Isolation: p}), nil, in, out, nil, nil, make(chan error, 1))
			close(out)
			events := drain(out)
			require.Equal(t, tc.want, doneOf(t, events).FinalText)
			if tc.releaseShift {
				require.Equal(t, 3, calls)
				require.Len(t, p.heard, 1)
				require.Equal(t, first, p.heard[0])
				return
			}
			if tc.want == "" {
				require.Empty(t, p.heard)
				return
			}
			require.Len(t, p.heard, 2)
			require.Equal(t, first, p.heard[0])
			require.Equal(t, second, p.heard[1])
			for _, ev := range events {
				require.Nil(t, ev.Partial)
				if seg := ev.Segment; seg != nil {
					require.Equal(t, tc.want, seg.Text)
					require.Empty(t, seg.Audio)
					start := int64(100)
					if tc.want == "bravo" {
						start += 16000
					}
					require.Equal(t, start, seg.StartSample)
					require.Equal(t, start+16000, seg.EndSample)
					require.Len(t, seg.Words, 1)
					require.Zero(t, seg.Words[0].Start)
					require.Equal(t, 1., seg.Words[0].End)
				}
			}
		})
	}
}
