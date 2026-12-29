package segmenter

import (
	"bytes"
	"context"
	"testing"

	"audio-tools/internal/stt"
	"audio-tools/internal/stt/chain"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
	"audio-tools/testsupport/stt/ingress/mocks"
	"github.com/stretchr/testify/require"
)

func TestSegmentSeparation(t *testing.T) {
	// Two seconds spans more than one normal extraction window.
	pcm := bytes.Repeat([]byte{12, 17, 3, 15}, 16000)
	clean := bytes.Repeat([]byte{1, 12, 4, 10}, 16000)
	for _, tc := range []struct {
		name   string
		parts  int
		output []byte
		policy string
	}{
		{"one chunk", 1, clean, "applied"},
		{"split", 8, clean, "applied"},
		{"wrong length retains original", 4, clean[:30], "degraded"},
		{"rejection stays private", 8, clean, "rejected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := &overlapSpeaker{match: tc.policy != "rejected"}
			separate := &mocks.FakeTargetExtractor{Transform: func([]byte) []byte { return tc.output }}
			provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
			var heard [][]byte
			provider.TranscribeFn = func(_ context.Context, req sttchain.Request) (*sttchain.Result, error) {
				heard = append(heard, bytes.Clone(req.Audio))
				return &sttchain.Result{Text: "The invoice is ready."}, nil
			}
			chain := sttchain.NewChain(sttchain.Options{LocalEngines: map[string]sttchain.Provider{"whisper-local": provider}, EnableLocal: true})
			seg := New(Deps{Chain: chain, Selector: stt.NewSelector(chain), PrepareSpeaker: fixedSpeaker(probe, separate)})
			cfg := stt.Defaults()
			cfg.EngineID, cfg.RequestEngineID, cfg.SegmentSeparation = "whisper-local", "whisper-local", true
			start := sttchain.StreamStart{InputFormat: "pcm_s16le", SessionID: "test", Generation: 3, Dictation: true}
			cfg.StrategyPreference = stt.PreferenceOverlap
			_, err := seg.Prepare(t.Context(), start, cfg)
			require.ErrorIs(t, err, ErrSegmentSeparationUnavailable)
			cfg.StrategyPreference = stt.PreferenceVAD
			chunks := make(chan sttchain.AudioChunk, tc.parts)
			n := len(pcm) / tc.parts
			for i := 0; i < len(pcm); i += n {
				chunks <- sttchain.AudioChunk{Audio: pcm[i : i+n], Sequence: uint64(i / n), StartSample: int64(i / 2), EndSample: int64((i + n) / 2)}
			}
			close(chunks)
			out := make(chan sttchain.StreamEvent, 128)
			require.NoError(t, seg.Run(t.Context(), start, cfg, chunks, out))
			events := drain(out)
			require.Equal(t, [][]byte{pcm}, separate.Windows)
			want := clean
			if tc.policy == "degraded" {
				want = pcm
			}
			require.Equal(t, [][]byte{want}, heard)
			require.Equal(t, heard, probe.heard)
			var policies []string
			for _, e := range events {
				require.Nil(t, e.Partial)
				if e.SpeakerRejection != nil {
					policies = append(policies, "rejected")
				}
				if s := e.Segment; s != nil {
					policies = append(policies, s.SpeakerPolicy)
					require.Empty(t, s.Audio)
					require.Zero(t, s.StartSample)
					require.Equal(t, int64(len(pcm)/2), s.EndSample)
				}
			}
			require.Equal(t, []string{tc.policy}, policies)
			require.Equal(t, probe.match, doneOf(t, events).FinalText != "")
		})
	}
}
