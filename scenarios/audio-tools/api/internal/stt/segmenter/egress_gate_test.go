package segmenter

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/stt"
	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/egress"
	"audio-tools/internal/stt/quality"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
)

// runBuffered drives a single-chunk buffered-fallback session (Mode=off)
// with the given canned provider result and StreamConfig, returning the
// drained events.
func runBuffered(t *testing.T, res *sttchain.Result, cfg stt.StreamConfig) []sttchain.StreamEvent {
	t.Helper()
	exec := &sttmocks.FakeBatchExecutor{Result: res}
	chain := sttchain.NewChain(sttchain.Options{})
	seg := New(Deps{Chain: chain, Selector: stt.NewSelector(exec)})

	chunks := make(chan sttchain.AudioChunk, 1)
	chunks <- sttchain.AudioChunk{Audio: []byte{0x01}}
	close(chunks)
	events := make(chan sttchain.StreamEvent, 8)

	cfg.Mode = stt.ModeOff
	_ = seg.Run(context.Background(), sttchain.StreamStart{}, cfg, chunks, events)
	return drain(events)
}

type previewSpeakerPolicy struct {
	allowMissing, match, advisory bool
}

func (s previewSpeakerPolicy) AllowMissingAudio() bool { return s.allowMissing }
func (s previewSpeakerPolicy) Evaluate(context.Context, []byte) egress.SpeakerVerdict {
	return egress.SpeakerVerdict{Allowed: s.match || s.advisory, Applied: true, Matched: s.match}
}

func TestMissingSpeakerAudioCannotClaimMatchOrMismatch(t *testing.T) {
	for _, allow := range []bool{false, true} {
		gate := egress.NewGate(egress.SpeakerStage{Isolation: previewSpeakerPolicy{match: true, allowMissing: allow}})
		in, out := make(chan sttchain.StreamEvent, 1), make(chan sttchain.StreamEvent, 2)
		in <- sttchain.StreamEvent{Kind: sttchain.StreamEventSegment, Segment: &sttchain.SegmentEvent{Text: "words", ExtractionFailed: true}}
		close(in)
		runEgress(t.Context(), false, gate, nil, in, out, nil, nil, make(chan error, 1))
		close(out)
		event := <-out
		if allow {
			require.NotNil(t, event.Segment)
			require.Equal(t, "degraded", event.Segment.SpeakerPolicy)
			require.Equal(t, "verification_unavailable", event.Segment.SpeakerPolicyCause.Code())
		} else {
			require.NotNil(t, event.SpeakerRejection)
			require.Equal(t, "verification_unavailable", event.SpeakerRejection.SpeakerPolicyCause.Code())
		}
	}
}

func TestSpeakerFilterRequiresExactAudioBeforePublishingStreamText(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		policy                       previewSpeakerPolicy
		hasSegment                   bool
		wantPartials, wantRejections int
		wantFinal                    string
	}{
		{"strict rejected", previewSpeakerPolicy{}, true, 0, 1, ""},
		{"strict approved", previewSpeakerPolicy{match: true}, true, 0, 0, "verified words"},
		{"strict terminal only", previewSpeakerPolicy{match: true}, false, 0, 0, ""},
		// Fallback allows a marked segment for review. Neither a raw
		// preview nor a provider's replacement final carries that policy.
		{"fallback approved", previewSpeakerPolicy{allowMissing: true, match: true}, true, 0, 0, "verified words"},
		{"fallback rejected", previewSpeakerPolicy{allowMissing: true}, true, 0, 1, ""},
		{"fallback terminal only", previewSpeakerPolicy{allowMissing: true}, false, 0, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gate := egress.NewGate(egress.SpeakerStage{Isolation: tc.policy})
			in, out := make(chan sttchain.StreamEvent, 3), make(chan sttchain.StreamEvent, 3)
			in <- sttchain.StreamEvent{Kind: sttchain.StreamEventPartial, Partial: &sttchain.PartialEvent{Text: "ungated preview"}}
			if tc.hasSegment {
				in <- sttchain.StreamEvent{Kind: sttchain.StreamEventSegment, Segment: &sttchain.SegmentEvent{Text: "verified words", Audio: []byte{1, 0}}}
			}
			in <- sttchain.StreamEvent{Kind: sttchain.StreamEventDone, Done: &sttchain.DoneEvent{FinalText: "ungated terminal"}}
			close(in)
			runEgress(context.Background(), false, gate, nil, in, out, nil, nil, make(chan error, 1))
			close(out)
			events := drain(out)
			partials, rejections := 0, 0
			for _, event := range events {
				if event.Kind == sttchain.StreamEventPartial {
					partials++
				}
				if event.Kind == sttchain.StreamEventSpeakerRejection {
					rejections++
				}
			}
			if partials != tc.wantPartials || rejections != tc.wantRejections {
				t.Fatalf("got %d previews and %d rejections, want %d and %d", partials, rejections, tc.wantPartials, tc.wantRejections)
			}
			if got := doneOf(t, events).FinalText; got != tc.wantFinal {
				t.Fatalf("terminal text = %q, want %q", got, tc.wantFinal)
			}
		})
	}
}

func TestSegmenterEgressNormalizesProviderFormatting(t *testing.T) {
	out := runBuffered(t,
		&sttchain.Result{Text: " first line\n second line,\n third line.\n"},
		stt.StreamConfig{},
	)
	segs := segmentsOf(out)
	if len(segs) != 1 || segs[0].Text != "first line second line, third line." {
		t.Fatalf("segment texts = %+v, want normalized single line", segs)
	}
	if got := doneOf(t, out).FinalText; got != "first line second line, third line." {
		t.Fatalf("FinalText = %q, want normalized single line", got)
	}
}

func TestRunEgressNormalizesPartialText(t *testing.T) {
	gate := egress.NewGate()
	in, out := make(chan sttchain.StreamEvent, 2), make(chan sttchain.StreamEvent, 2)
	in <- sttchain.StreamEvent{Kind: sttchain.StreamEventPartial, Partial: &sttchain.PartialEvent{Text: " preview one\n preview two "}}
	in <- sttchain.StreamEvent{Kind: sttchain.StreamEventDone, Done: &sttchain.DoneEvent{FinalText: " final one\n final two "}}
	close(in)
	runEgress(context.Background(), false, gate, nil, in, out, nil, nil, make(chan error, 1))
	close(out)
	events := drain(out)
	if len(events) != 2 || events[0].Partial == nil || events[0].Partial.Text != "preview one preview two" {
		t.Fatalf("partial event = %+v, want normalized single line", events)
	}
	if got := doneOf(t, events).FinalText; got != "final one final two" {
		t.Fatalf("FinalText = %q, want normalized single line", got)
	}
}

func segmentsOf(events []sttchain.StreamEvent) []*sttchain.SegmentEvent {
	var segs []*sttchain.SegmentEvent
	for _, ev := range events {
		if ev.Kind == sttchain.StreamEventSegment {
			segs = append(segs, ev.Segment)
		}
	}
	return segs
}

func doneOf(t *testing.T, events []sttchain.StreamEvent) *sttchain.DoneEvent {
	t.Helper()
	last := events[len(events)-1]
	if last.Kind != sttchain.StreamEventDone || last.Done == nil {
		t.Fatalf("last event must be Done, got %+v", last)
	}
	return last.Done
}

// TestSegmenter_EgressDropsHallucination proves the text-domain stage drops
// a "thank you for watching" segment end-to-end and rebuilds FinalText.
func TestSegmenter_EgressDropsHallucination(t *testing.T) {
	out := runBuffered(t,
		&sttchain.Result{Text: "thank you for watching"},
		stt.StreamConfig{HallucinationFilterEnabled: true},
	)
	if segs := segmentsOf(out); len(segs) != 0 {
		t.Fatalf("hallucinated segment should be dropped, got %d segments", len(segs))
	}
	if got := doneOf(t, out).FinalText; got != "" {
		t.Fatalf("FinalText should be rebuilt to empty after drop, got %q", got)
	}
}

// TestSegmenter_EgressDropsLowConfidence proves the signal-domain stage
// drops a segment whose confidence signals cross both thresholds.
func TestSegmenter_EgressDropsLowConfidence(t *testing.T) {
	out := runBuffered(t,
		&sttchain.Result{
			Text:       "phantom words",
			Confidence: &sttchain.Confidence{NoSpeechProb: 0.9, AvgLogProb: -2.0},
		},
		stt.StreamConfig{NoSpeechThreshold: 0.6, LogProbThreshold: -1.0},
	)
	if segs := segmentsOf(out); len(segs) != 0 {
		t.Fatalf("low-confidence segment should be dropped, got %d segments", len(segs))
	}
	if got := doneOf(t, out).FinalText; got != "" {
		t.Fatalf("FinalText should be rebuilt to empty after drop, got %q", got)
	}
}

// TestSegmenter_EgressEmitsConfidentSpeech proves a confident, non-hallucination
// segment survives the gate, and that the gate-only fields are stripped
// before reaching the consumer.
func TestSegmenter_EgressEmitsConfidentSpeech(t *testing.T) {
	out := runBuffered(t,
		&sttchain.Result{
			Text:       "the quick brown fox",
			Confidence: &sttchain.Confidence{NoSpeechProb: 0.1, AvgLogProb: -0.3},
		},
		stt.StreamConfig{HallucinationFilterEnabled: true, NoSpeechThreshold: 0.6, LogProbThreshold: -1.0},
	)
	segs := segmentsOf(out)
	if len(segs) != 1 {
		t.Fatalf("confident speech should survive, got %d segments", len(segs))
	}
	if segs[0].Text != "the quick brown fox" {
		t.Fatalf("unexpected text: %q", segs[0].Text)
	}
	if segs[0].Confidence != nil || segs[0].Audio != nil {
		t.Fatalf("gate-only fields must be stripped before the wire: %+v", segs[0])
	}
	if got := doneOf(t, out).FinalText; got != "the quick brown fox" {
		t.Fatalf("unexpected FinalText %q", got)
	}
}

func TestSinglePhraseReviewRequiresCompletedPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, text                                                  string
		dictation, repeat, low, silence, missing, unknown, rejected bool
		speaker                                                     egress.SpeakerIsolation
		want                                                        string
	}{
		{name: "ordinary phrase", text: "Thank you.", dictation: true, want: "Thank you."},
		{name: "verified", text: "Thanks!", dictation: true, speaker: previewSpeakerPolicy{match: true}, want: "Thanks!"},
		{name: "advisory without match", rejected: true, text: "Thanks!", dictation: true, speaker: previewSpeakerPolicy{advisory: true}},
		{name: "rejected", rejected: true, text: "Thanks!", dictation: true, speaker: previewSpeakerPolicy{}},
		{name: "degraded", rejected: true, text: "Thanks!", dictation: true, missing: true, speaker: previewSpeakerPolicy{allowMissing: true}},
		{name: "not dictation", text: "Thanks!"},
		{name: "noise marker", text: "[BLANK_AUDIO]", dictation: true},
		{name: "empty", text: "...", dictation: true},
		{name: "multiple segments", text: "So.", dictation: true, repeat: true},
		{name: "no confidence", text: "Thanks!", dictation: true, unknown: true},
		{name: "confident phrase on probable silence", text: "Thank you.", dictation: true, silence: true},
		{name: "low confidence", text: "So.", dictation: true, low: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gate := quality.New(stt.Defaults(), nil, tc.speaker).Gate()
			in, out := make(chan sttchain.StreamEvent, 4), make(chan sttchain.StreamEvent, 4)
			seg := &sttchain.SegmentEvent{Text: tc.text, Audio: []byte{1, 0}}
			if !tc.unknown {
				seg.Confidence = &sttchain.Confidence{NoSpeechProb: .1, AvgLogProb: -.5}
			}
			if tc.silence {
				seg.Confidence = &sttchain.Confidence{NoSpeechProb: .832, AvgLogProb: -.428}
			}
			if tc.low {
				seg.Confidence = &sttchain.Confidence{NoSpeechProb: .99, AvgLogProb: -2}
			}
			if tc.missing {
				seg.Audio = nil
			}
			ev := sttchain.StreamEvent{Kind: sttchain.StreamEventSegment, Segment: seg}
			in <- ev
			if tc.repeat {
				in <- ev
			}
			in <- sttchain.StreamEvent{Kind: sttchain.StreamEventDone, Done: &sttchain.DoneEvent{FinalText: tc.text, ReviewText: "untrusted"}}
			close(in)
			runEgress(context.Background(), tc.dictation, gate, nil, in, out, nil, nil, make(chan error, 1))
			close(out)
			var done *sttchain.DoneEvent
			rejected := false
			for event := range out {
				if event.SpeakerRejection != nil {
					rejected = true
				}
				if event.Segment != nil {
					t.Fatal("review leaked as commit")
				}
				if event.Done != nil {
					done = event.Done
				}
			}
			if rejected != tc.rejected {
				t.Fatalf("speaker rejection sent=%t, want %t", rejected, tc.rejected)
			}
			if done == nil || done.FinalText != "" || done.ReviewText != tc.want {
				t.Fatalf("got %+v, want only review %q", done, tc.want)
			}
		})
	}
}

func TestVerifiedSegmentsKeepListBoundaries(t *testing.T) {
	gate := egress.NewGate(egress.SpeakerStage{Isolation: previewSpeakerPolicy{match: true}})
	in, out := make(chan sttchain.StreamEvent, 3), make(chan sttchain.StreamEvent, 3)
	for _, line := range []string{"1. Build", "2. Deploy"} {
		in <- sttchain.StreamEvent{Kind: sttchain.StreamEventSegment, Segment: &sttchain.SegmentEvent{Text: line, Audio: []byte{1, 0}}}
	}
	in <- sttchain.StreamEvent{Kind: sttchain.StreamEventDone, Done: &sttchain.DoneEvent{FinalText: "unverified"}}
	close(in)
	runEgress(context.Background(), false, gate, nil, in, out, nil, nil, make(chan error, 1))
	close(out)
	if got := doneOf(t, drain(out)).FinalText; got != "1. Build\n2. Deploy" {
		t.Fatalf("unexpected verified text %q", got)
	}
}

func TestStrictSpeakerGateSkipsSpeculativeVADDecoding(t *testing.T) {
	for _, match := range []bool{true, false} {
		provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
		provider.Result = &sttchain.Result{Text: "a complete turn"}
		chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, LocalEngines: map[string]sttchain.Provider{"whisper-local": provider}})
		policy := &overlapSpeaker{match: match}
		seg := New(Deps{Chain: chain, Selector: stt.NewSelector(chain), PrepareSpeaker: fixedSpeaker(policy, nil)})
		cfg := stt.Defaults()
		cfg.RequestEngineID = "whisper-local"
		pcm := bytes.Repeat([]byte{4, 12}, 16000)
		chunks := make(chan sttchain.AudioChunk, 1)
		chunks <- sttchain.AudioChunk{Audio: pcm, EndSample: 16000}
		close(chunks)
		out := make(chan sttchain.StreamEvent, 32)
		require.NoError(t, seg.Run(t.Context(), sttchain.StreamStart{InputFormat: "pcm_s16le", Dictation: true}, cfg, chunks, out))
		events := drain(out)
		require.Equal(t, 1, provider.CallCount(), "a hidden preview must not compete with the final")
		require.Equal(t, [][]byte{pcm}, policy.heard)
		for _, ev := range events {
			require.Nil(t, ev.Partial)
		}
		if match {
			require.Equal(t, provider.Result.Text, doneOf(t, events).FinalText)
		} else {
			require.Empty(t, segmentsOf(events))
			require.Empty(t, doneOf(t, events).FinalText)
		}
	}
}
