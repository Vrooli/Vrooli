package segmenter

import (
	"bytes"
	"testing"

	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/egress"
	"audio-tools/internal/stt/ingress"
	"audio-tools/testsupport/stt/ingress/mocks"
)

func TestExtractionReviewTracksOnlyAffectedAudio(t *testing.T) {
	// The middle window returns truncated audio. Its original samples must
	// survive with their original duration and with degraded identity status.
	ext := &mocks.FakeTargetExtractor{Transform: func(p []byte) []byte {
		if p[0] == 2 {
			return p[:2]
		}
		return p
	}}
	input := make(chan sttchain.AudioChunk, 1)
	want := []byte{1, 0, 1, 0, 2, 0, 2, 0, 3, 0, 3, 0}
	input <- sttchain.AudioChunk{Audio: bytes.Clone(want)}
	close(input)
	audio, stop, err := (ingress.ExtractionEnhancer{Extractor: ext, WindowBytes: 4}).Process(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	cov := &transformedCoverage{}
	chunks, drained := trackChunkDrain(t.Context(), audio, cov)
	var pcm []byte
	for ch := range chunks {
		pcm = append(pcm, ch.Audio...)
	}
	if (<-drained).endSample != 6 || !bytes.Equal(pcm, want) {
		t.Fatalf("duration or PCM changed: %v", pcm)
	}
	gate := egress.NewGate(egress.SpeakerStage{Isolation: previewSpeakerPolicy{match: true}})
	for _, tc := range []struct {
		start, end int64
		want       string
	}{
		{0, 2, "applied"}, {1, 3, "degraded"}, {2, 4, "degraded"}, {3, 6, "degraded"}, {4, 6, "applied"},
	} {
		in, out := make(chan sttchain.StreamEvent, 2), make(chan sttchain.StreamEvent, 3)
		in <- sttchain.StreamEvent{Kind: sttchain.StreamEventSegment, Segment: &sttchain.SegmentEvent{Text: "test phrase", StartSample: tc.start, EndSample: tc.end, Audio: pcm[2*tc.start : 2*tc.end]}}
		close(in)
		runEgress(t.Context(), false, gate, nil, in, out, nil, cov, make(chan error, 1))
		close(out)
		ev := <-out
		if ev.Segment == nil || ev.Segment.SpeakerPolicy != tc.want {
			t.Fatalf("%v: %+v", tc, ev.Segment)
		}
	}
}

func TestExtractionCoverageEvictsConservatively(t *testing.T) {
	c := &transformedCoverage{}
	for start := int64(0); start < 2000; start += 4 {
		c.recordFallback(start, start+1)
		c.recordFallback(start+1, start+2)
	}
	if len(c.failed) >= 500 || !c.extractionFailed(0, 1) || !c.extractionFailed(1997, 1998) || c.extractionFailed(1998, 2000) {
		t.Fatal("eviction lost evidence or marked adjacent audio")
	}
}
