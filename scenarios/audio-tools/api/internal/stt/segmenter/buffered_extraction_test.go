package segmenter

import (
	"context"
	"testing"

	"audio-tools/internal/stt"
	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/egress"
	"audio-tools/internal/stt/ingress"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
)

func fixedSpeaker(isolation egress.SpeakerIsolation, extraction ingress.TargetExtractor) func(context.Context) (egress.SpeakerIsolation, ingress.TargetExtractor) {
	return func(context.Context) (egress.SpeakerIsolation, ingress.TargetExtractor) { return isolation, extraction }
}

type utteranceProbe struct {
	t               *testing.T
	clean, verified string
	calls           int
}

func (p *utteranceProbe) Extract(_ context.Context, pcm []byte) ([]byte, error) {
	p.calls++
	if string(pcm) != "abcd" {
		p.t.Errorf("partial extraction %q", pcm)
	}
	if p.clean == "" {
		return nil, context.DeadlineExceeded
	}
	return []byte(p.clean), nil
}
func (p *utteranceProbe) AllowMissingAudio() bool { return false }
func (p *utteranceProbe) Evaluate(_ context.Context, pcm []byte) egress.SpeakerVerdict {
	p.verified = string(pcm)
	return egress.SpeakerVerdict{Allowed: true, Applied: true, Matched: true}
}

func TestBufferedExtraction(t *testing.T) {
	for _, tc := range []struct{ name, clean, audio, policy string }{
		{"whole", "efgh", "efgh", "applied"},
		{"timeout", "", "abcd", "degraded"},
		{"truncated", "ef", "abcd", "degraded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := &utteranceProbe{t: t, clean: tc.clean}
			var recognized string
			exec := &sttmocks.FakeBatchExecutor{ExecuteFn: func(_ context.Context, req sttchain.Request) (*sttchain.Result, error) {
				recognized = string(req.Audio)
				return &sttchain.Result{Text: "The invoice is ready."}, nil
			}}
			seg := New(Deps{Chain: sttchain.NewChain(sttchain.Options{}), Selector: stt.NewSelector(exec), PrepareSpeaker: fixedSpeaker(probe, probe)})
			chunks := make(chan sttchain.AudioChunk, 2)
			for _, s := range []string{"ab", "cd"} {
				chunks <- sttchain.AudioChunk{Audio: []byte(s)}
			}
			close(chunks)
			events := make(chan sttchain.StreamEvent, 8)
			cfg := stt.Defaults()
			cfg.Mode = stt.ModeOff
			if err := seg.Run(context.Background(), sttchain.StreamStart{InputFormat: "pcm_s16le"}, cfg, chunks, events); err != nil {
				t.Fatal(err)
			}
			var policy string
			for _, ev := range drain(events) {
				if ev.Segment != nil {
					policy = ev.Segment.SpeakerPolicy
				}
			}
			if probe.calls != 1 || recognized != tc.audio || probe.verified != tc.audio || policy != tc.policy {
				t.Fatalf("calls=%d recognized=%q verified=%q policy=%q", probe.calls, recognized, probe.verified, policy)
			}
		})
	}
}
