package speaker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"audio-tools/internal/stt/ingress"
	"audio-tools/internal/stt/pipeline"
	"github.com/stretchr/testify/require"
)

type admissionWorker struct {
	listening                  bool
	metadataErr                error
	status                     int
	starts, probes, inferences int
	reply                      pipeline.SpeakerVerifyResult
}

func (w *admissionWorker) Do(r *http.Request) (*http.Response, error) {
	reply := "{}"
	status := http.StatusOK
	if r.Method == http.MethodGet {
		w.probes++
		if w.metadataErr != nil {
			return nil, w.metadataErr
		}
		if w.status != 0 {
			status = w.status
		}
	} else if r.URL.Path == "/v1/verify" {
		w.inferences++
		body, _ := json.Marshal(w.reply)
		reply = string(body)
	} else {
		return nil, errors.New("unexpected endpoint")
	}
	if !w.listening {
		return nil, syscall.ECONNREFUSED
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(reply))}, nil
}

func voicePolicy() pipeline.SpeakerConfig {
	return pipeline.SpeakerConfig{Enabled: true, Mode: "filter", ProfileIDs: []string{"reader"}, Threshold: .5}
}

func proof(score float64, matched, sufficient bool) pipeline.SpeakerVerifyResult {
	return pipeline.SpeakerVerifyResult{NClips: 1, ProfileID: "reader", Score: score, Threshold: .5, Sufficient: sufficient, Matched: matched, VoicedSeconds: 0.4}
}

func TestStrictTurnRequiresProofForEachReleasedSpan(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer pipeline.SpeakerVerifyResult
	}{
		{"short wrong speaker", proof(.12, false, true)},
		{"insufficient voice", proof(0, false, false)},
		{"worker declined a high score", proof(.94, false, true)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			worker := &admissionWorker{listening: true, reply: tc.answer}
			client := &pipeline.SpeakerClient{BaseURL: "http://speaker.test", Doer: worker}
			cfg := voicePolicy()
			audio := make([]byte, 16000)
			check, _ := NewStreamStages(t.Context(), cfg, client, nil)
			got := check.Evaluate(t.Context(), audio)
			require.False(t, got.Allowed, "strict stream cannot emit a failed identity check during warmup")
			require.NotEmpty(t, got.Reason)
			_, batch := EvaluateBatch(t.Context(), cfg, client, audio)
			require.Equal(t, "rejected", batch.Policy())
			worker.reply = proof(.98, true, true)
			require.Equal(t, "applied", check.Evaluate(t.Context(), audio).Policy())
		})
	}
	w := &admissionWorker{listening: true, reply: proof(.99, true, true)}
	cfg := voicePolicy()
	cfg.MinDecisionSeconds = .1
	cfg.ScoreSmoothing = .1
	gate, _ := NewStreamStages(t.Context(), cfg, &pipeline.SpeakerClient{BaseURL: "http://speaker.test", Doer: w}, nil)
	require.Equal(t, "applied", gate.Evaluate(t.Context(), []byte{1, 2}).Policy())
	w.reply = proof(.02, false, true)
	require.Equal(t, "rejected", gate.Evaluate(t.Context(), []byte{1, 2}).Policy(), "a preceding speaker's high score must not mask a speaker change")
}

func (w *admissionWorker) client() *pipeline.SpeakerClient {
	return &pipeline.SpeakerClient{BaseURL: "http://speaker.test", Doer: w, StartWorker: func(context.Context) error {
		w.starts++
		w.listening = true
		return nil
	}}
}

func TestSpeakerAdmissionWakesOnlyOnDemandAndNeverResubmitsAudio(t *testing.T) {
	for _, kind := range []string{"stream", "batch"} {
		for _, extract := range []bool{false, true} {
			cfg := voicePolicy()
			cfg.ExtractionEnabled = extract
			cfg.FallbackWithoutVerification = true
			worker := &admissionWorker{reply: proof(.9, true, true)}
			c := worker.client()
			_, err := c.Ready(t.Context())
			require.Error(t, err)
			_, err = c.Info(t.Context())
			require.Error(t, err)
			require.Zero(t, worker.starts)
			for i := 1; i <= 2; i++ {
				pcm := make([]byte, 16000)
				if kind == "stream" {
					v, _ := NewStreamStages(t.Context(), cfg, c, nil)
					require.Equal(t, i-1, worker.inferences, "no recording transmitted during startup")
					got := v.Evaluate(t.Context(), pcm)
					require.True(t, got.Applied && got.Matched)
				} else {
					_, got := EvaluateBatch(t.Context(), cfg, c, pcm)
					require.True(t, got.Applied && got.Matched)
				}
				require.Equal(t, i, worker.inferences)
				require.Equal(t, 1, worker.starts)
				require.Equal(t, 3+i, worker.probes, "one GET per turn and one confirmation after startup")
			}
		}
	}
}

func TestSpeakerAdmissionSkipsInactiveAndTransientStates(t *testing.T) {
	for _, cfg := range []pipeline.SpeakerConfig{{}, {Enabled: true, Mode: "off", ProfileIDs: []string{"x"}}, {Enabled: true, Mode: "filter"}} {
		w := &admissionWorker{}
		NewStreamStages(t.Context(), cfg, w.client(), nil)
		require.Zero(t, w.starts)
		require.Zero(t, w.probes)
	}
	for _, w := range []*admissionWorker{{listening: true, status: 503}, {listening: true, status: 403}, {metadataErr: context.Canceled}, {metadataErr: context.DeadlineExceeded}, {metadataErr: errors.New("bad metadata")}} {
		NewStreamStages(t.Context(), voicePolicy(), w.client(), nil)
		require.Zero(t, w.starts)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	w := &admissionWorker{}
	NewStreamStages(ctx, voicePolicy(), w.client(), nil)
	require.Zero(t, w.starts)
	require.Zero(t, w.probes)
}

func TestSpeakerAdmissionRespectsStartFailureAndOptionalWaitBudget(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		w := &admissionWorker{}
		cfg := voicePolicy()
		cfg.FallbackWithoutVerification = fallback
		c := w.client()
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		c.StartWorker = func(wait context.Context) error {
			w.starts++
			limit, ok := wait.Deadline()
			require.True(t, ok)
			if fallback {
				require.LessOrEqual(t, time.Until(limit), 250*time.Millisecond)
			} else {
				require.Greater(t, time.Until(limit), time.Second)
			}
			return errors.New("private error must not leave the worker")
		}
		gate, _ := NewStreamStages(ctx, cfg, c, nil)
		got := gate.Evaluate(ctx, make([]byte, 16000))
		cancel()
		require.Equal(t, 1, w.starts)
		require.Equal(t, fallback, got.Allowed)
		require.NotContains(t, got.Reason, "private")
		require.False(t, got.Matched)
	}
}

func TestSpeakerPolicyAgreesOnBatchAndFirstStreamSpan(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		fallback   bool
		answer     pipeline.SpeakerVerifyResult
		want       string
	}{
		{"known nonmatch", "filter", true, proof(.12, false, true), "rejected"},
		{"verifier veto", "filter", true, proof(.97, false, true), "rejected"},
		{"unknown voice", "filter", true, proof(0, false, false), "degraded"},
		{"positive match", "filter", true, proof(.8, true, true), "applied"},
		{"advisory", "advisory", false, proof(.12, false, true), "degraded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			worker := &admissionWorker{listening: true, reply: tc.answer}
			client := &pipeline.SpeakerClient{BaseURL: "http://speaker.test", Doer: worker}
			cfg := voicePolicy()
			cfg.Mode, cfg.FallbackWithoutVerification = tc.mode, tc.fallback
			audio := make([]byte, 16000)
			check, _ := NewStreamStages(t.Context(), cfg, client, nil)
			_, batch := EvaluateBatch(t.Context(), cfg, client, audio)
			require.Equal(t, tc.want, batch.Policy())
			require.Equal(t, tc.want, check.Evaluate(t.Context(), audio).Policy())
		})
	}
}

func TestSessionMismatchTakesPrecedenceOverSeparation(t *testing.T) {
	worker := &admissionWorker{listening: true, reply: proof(.05, false, true)}
	cfg := voicePolicy()
	cfg.ExtractionEnabled, cfg.FallbackWithoutVerification = true, true
	cfg.MinDecisionSeconds, cfg.ScoreSmoothing = .1, .1
	gate, extractor := NewStreamStages(t.Context(), cfg, worker.client(), nil)
	require.Nil(t, extractor)
	audio := make([]byte, 16000)
	require.Equal(t, "rejected", gate.Evaluate(t.Context(), audio).Policy())
	worker.reply = proof(.95, true, true)
	v := gate.Evaluate(t.Context(), audio)
	require.True(t, v.Matched)
	require.Equal(t, "rejected", v.Policy())
	require.Equal(t, "speaker_mismatch", v.PolicyCause().Code())
}

type slowSeparator struct {
	admissionWorker
	device   string
	extracts int
}

func (w *slowSeparator) Do(r *http.Request) (*http.Response, error) {
	switch r.URL.Path {
	case "/v1/info":
		body, _ := json.Marshal(pipeline.SpeakerResourceInfo{Device: w.device, StreamExtractionBatch: true, ExtractionModel: "sepformer", MinVerifyVoicedSeconds: 1})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}, nil
	case "/v1/extract", "/v1/extract-batch":
		w.extracts++
		<-r.Context().Done()
		return nil, context.Cause(r.Context())
	}
	return w.admissionWorker.Do(r)
}

func TestRepeatedSeparationTimeoutDoesNotDelayOrBypassIdentity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &slowSeparator{device: "cpu", admissionWorker: admissionWorker{listening: true, reply: proof(.9, true, true)}}
		c := &pipeline.SpeakerClient{BaseURL: "http://worker", Doer: w}
		cfg := voicePolicy()
		cfg.ExtractionEnabled, cfg.FallbackWithoutVerification = true, true
		pcm := bytes.Repeat([]byte{1, 2}, 24000)
		timeout := func(ctx context.Context) {
			var logs bytes.Buffer
			_, extractor := NewStreamStages(t.Context(), cfg, c, log.New(&logs, "", 0))
			require.NotNil(t, extractor)
			got, failed := ingress.ExtractPCM(ctx, extractor, pcm)
			require.True(t, failed)
			require.Equal(t, pcm, got)
			require.Contains(t, logs.String(), "reason=timeout")
		}
		shorter, cancel := context.WithTimeout(t.Context(), time.Millisecond)
		defer cancel()
		timeout(shorter)
		cfg.ProfileIDs = []string{"reader", "alternate"}
		timeout(t.Context())
		timeout(t.Context())
		cfg.ProfileIDs = []string{"reader"}
		start := time.Now()
		gate, extractor := NewStreamStages(t.Context(), cfg, c, nil)
		require.Nil(t, extractor, "two full separation deadline misses should skip optional buffering")
		good := gate.Evaluate(t.Context(), pcm)
		require.True(t, good.Matched)
		require.Equal(t, "degraded", good.Policy(), "an unseparated match must still require review")
		require.Equal(t, "separation_unavailable", good.PolicyCause().Code())
		w.reply = proof(.1, false, true)
		require.Equal(t, "rejected", gate.Evaluate(t.Context(), pcm).Policy())
		require.Equal(t, 2, w.inferences)
		require.Zero(t, time.Since(start))
		require.Equal(t, 3, w.extracts)
		cfg.FallbackWithoutVerification = false
		require.NotNil(t, NewExtraction(t.Context(), cfg, c))
		cfg.FallbackWithoutVerification = true
		w.device = "cuda"
		require.NotNil(t, NewExtraction(t.Context(), cfg, c))
		w.device = "cpu"
		require.NotNil(t, NewExtraction(t.Context(), cfg, &pipeline.SpeakerClient{BaseURL: "http://other", Doer: w}))
		time.Sleep(30 * time.Second)
		require.NotNil(t, NewExtraction(t.Context(), cfg, c))
	})
}
