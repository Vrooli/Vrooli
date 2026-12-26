package strategy_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/pipeline"
	"audio-tools/internal/stt/strategy"
	"github.com/stretchr/testify/require"
)

func TestWhisperOverlapCommitsWholeWordsAcrossTokenBoundaries(t *testing.T) {
	for _, advance := range []bool{false, true} {
		t.Run(fmt.Sprintf("advance=%t", advance), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseMultipartForm(1 << 20); err != nil {
					t.Error(err)
					return
				}
				if r.PostFormValue("split_on_word") != "true" {
					t.Error("word splitting disabled")
				}
				const prefix = `{"word":" Type","start":0,"end":0.2},{"word":"Script","start":0.2,"end":0.6}`
				const suffix = `{"word":" 5","start":0.65,"end":0.7},{"word":".","start":0.7,"end":0.8},{"word":"4","start":0.8,"end":0.9}`
				text, pieces := "TypeScript", prefix
				if calls.Add(1) > 2 {
					text, pieces = "TypeScript 5.4", prefix+","+suffix
					if advance {
						text, pieces = "5.4", suffix
					}
				}
				fmt.Fprintf(w, `{"text":%q,"segments":[{"words":[%s]}]}`, text, pieces)
			}))
			defer server.Close()
			provider := sttchain.NewLocalProvider(pipeline.NewWhisperTranscriber(nil, server.URL+"/asr", server.Client(), nil))
			strat := &strategy.OverlapAgree{Provider: provider, Trigger: strategy.TriggerStopwatch, WindowMs: 1000, AdvanceMs: 1000, CommitRuns: 2, MaxWindowMs: 6000, UseWordTimestampAdvance: advance}
			chunks := make(chan sttchain.AudioChunk, 4)
			for i := 0; i < 4; i++ {
				audio := make([]byte, 32000)
				audio[0] = 1
				chunks <- sttchain.AudioChunk{Audio: audio}
			}
			close(chunks)
			events := runStrategy(t, t.Context(), strat, sttchain.StreamStart{InputFormat: "pcm_s16le"}, chunks)
			var segments []*sttchain.SegmentEvent
			for _, ev := range events {
				if ev.Segment != nil {
					segments = append(segments, ev.Segment)
				}
			}
			_, _, final := segmentsAndFinal(t, events)
			require.Equal(t, "TypeScript 5.4", final)
			require.Len(t, segments, 2)
			require.Len(t, segments[0].Words, 1)
			require.Len(t, segments[1].Words, 1)
			require.Equal(t, .6, segments[0].Words[0].End)
			require.Equal(t, " 5.4", segments[1].Words[0].Word)
			if advance {
				require.Equal(t, int64(9600), segments[1].StartSample)
			}
		})
	}
}
