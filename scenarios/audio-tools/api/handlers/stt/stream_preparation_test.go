package stt

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	sttpkg "audio-tools/internal/stt"
	"audio-tools/internal/stt/chain"
	sttpipeline "audio-tools/internal/stt/pipeline"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
	"audio-tools/testsupport/testutil/mocks"
	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

// Stop at the first response. Neither readiness check may consume real audio.
type admissionProbe struct {
	pendingAdmission
	speakerDelay, decoderDelay time.Duration
	ready                      bool
	infoCalls                  int
	probeErr                   error
	stop                       error
}

func (p *admissionProbe) Do(req *http.Request) (*http.Response, error) {
	p.infoCalls++
	select {
	case <-req.Context().Done():
		p.probeErr = req.Context().Err()
		return nil, p.probeErr
	case <-time.After(p.speakerDelay):
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	}
}

func (p *admissionProbe) IsAvailable(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(p.decoderDelay):
		return p.ready
	}
}

func (p *admissionProbe) Send(event *sttv1.TranscribeStreamEvent) error {
	p.events = append(p.events, event)
	return p.stop
}

func TestStreamPreparesSpeakerAndDecoderWithinOneAdmissionBudget(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		speaker, decoder, want         time.Duration
		optional, unavailable, expired bool
	}{
		{name: "strict speaker finishes first", speaker: 3 * time.Second, decoder: 4 * time.Second, want: 4 * time.Second},
		{name: "strict speaker finishes last", speaker: 4 * time.Second, decoder: 3 * time.Second, want: 4 * time.Second},
		{name: "optional probe consumes no decoder budget", speaker: time.Second, decoder: 4900 * time.Millisecond, want: 4900 * time.Millisecond, optional: true},
		{name: "unavailable route cancels speaker probe", speaker: 4 * time.Second, decoder: time.Second, want: time.Second, unavailable: true},
		{name: "slow strict speaker retains deadline", speaker: 6 * time.Second, decoder: 2 * time.Second, want: streamAdmissionTimeout, expired: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				t.Cleanup(resetSpeakerCfg)
				speakerCfgMu.Lock()
				speakerCfg = speakerCfgDoc{Enabled: true, Mode: "filter", ProfileIDs: []string{"reader"}, FallbackWithoutVerification: tc.optional}
				speakerCfgMu.Unlock()
				p := &admissionProbe{speakerDelay: tc.speaker, decoderDelay: tc.decoder, ready: !tc.unavailable, stop: errors.New("admission observed")}
				p.FakeProvider = sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
				chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, LocalEngines: map[string]sttchain.Provider{"whisper-local": p}})
				client := &sttpipeline.SpeakerClient{BaseURL: "http://speaker.test", Doer: p, StartWorker: func(context.Context) error { return errors.New("unexpected start") }}
				h := NewConnectHandler(Deps{Chain: chain, Selector: sttpkg.NewSelector(chain), SpeakerResource: client, Logger: mocks.NewFakeLogger(), Clock: schedule.System()})
				start := time.Now()
				err := h.transcribeStream(t.Context(), p)
				t.Logf("elapsed=%v info=%d events=%d result=%v", time.Since(start), p.infoCalls, len(p.events), err)
				require.Equal(t, tc.want, time.Since(start))
				require.Equal(t, 1, p.infoCalls)
				require.Zero(t, p.CallCount())
				if tc.unavailable || tc.expired {
					require.Error(t, err)
					require.Empty(t, p.events)
				} else {
					require.ErrorIs(t, err, p.stop)
					require.Len(t, p.events, 1)
					require.Equal(t, "accepted", p.events[0].GetSessionStatus().GetState())
				}
				switch {
				case tc.expired || tc.optional:
					require.ErrorIs(t, p.probeErr, context.DeadlineExceeded)
				case tc.unavailable:
					require.ErrorIs(t, p.probeErr, context.Canceled)
				default:
					require.NoError(t, p.probeErr)
				}
			})
		})
	}
}

type separationProbe struct {
	admissionProbe
	input *sttv1.TranscribeStreamRequest
	info  string
	reads int
}

func (p *separationProbe) Receive() (*sttv1.TranscribeStreamRequest, error) {
	p.reads++
	return p.input, nil
}

func (p *separationProbe) Do(req *http.Request) (*http.Response, error) {
	if req.URL.Path == "/v1/profiles" {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"profiles":[{"id":"reader","clip_count":1},{"id":"empty","clip_count":0}]}`))}, nil
	}
	p.infoCalls++
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(p.info))}, nil
}

func TestSegmentSeparationAdmission(t *testing.T) {
	for _, name := range []string{"ready", "automatic", "verification skipped", "no profiles", "deleted profile", "empty profile", "advisory", "disabled", "no model", "vocals only", "no client"} {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(resetSpeakerCfg)
			p := &separationProbe{input: startMsg("trial", "token"), info: `{"device":"cpu","extraction_model":"sepformer"}`}
			p.FakeProvider = sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
			p.ready, p.stop = true, errors.New("stop at acceptance")
			start := p.input.GetStart()
			start.SegmentSeparation = true
			start.Config = &sttv1.StreamConfig{EngineId: "whisper-local"}
			cfg := speakerCfgDoc{Enabled: true, Mode: "filter", ExtractionEnabled: true, ProfileIDs: []string{"reader"}, FallbackWithoutVerification: true}
			client := &sttpipeline.SpeakerClient{BaseURL: "http://speaker.test", Doer: p}
			switch name {
			case "automatic":
				start.Config = nil
			case "verification skipped":
				start.SkipSpeakerVerification = true
			case "no profiles":
				cfg.ProfileIDs = nil
			case "deleted profile":
				cfg.ProfileIDs = []string{"reader", "expired"}
			case "empty profile":
				cfg.ProfileIDs = []string{"empty"}
			case "advisory":
				cfg.Mode = "advisory"
			case "disabled":
				cfg.ExtractionEnabled = false
			case "no model":
				p.info = "{}"
			case "vocals only":
				p.info = `{"extraction_model":"spleeter-2stems-fp16"}`
			case "no client":
				client = nil
			}
			speakerCfgMu.Lock()
			speakerCfg = cfg
			speakerCfgMu.Unlock()
			chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, LocalEngines: map[string]sttchain.Provider{"whisper-local": p}})
			h := NewConnectHandler(Deps{Chain: chain, Selector: sttpkg.NewSelector(chain), SpeakerResource: client, Logger: mocks.NewFakeLogger(), Clock: schedule.System()})
			err := h.transcribeStream(t.Context(), p)
			require.Equal(t, 1, p.reads)
			require.Zero(t, p.CallCount())
			if name != "ready" {
				require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "%v", err)
				require.Empty(t, p.events)
				return
			}
			require.ErrorIs(t, err, p.stop)
			require.Equal(t, 1, p.infoCalls)
			require.Len(t, p.events, 1)
			status := p.events[0].GetSessionStatus()
			require.Equal(t, "accepted", status.GetState())
			require.True(t, status.GetSegmentSeparation())
		})
	}
}
