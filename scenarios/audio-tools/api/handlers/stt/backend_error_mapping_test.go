package stt

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"

	"audio-tools/internal/catalog"
	sttpkg "audio-tools/internal/stt"
	"audio-tools/internal/stt/chain"
	sttpipeline "audio-tools/internal/stt/pipeline"

	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

// A transient backend-down maps to Unavailable; an operator-action one to
// FailedPrecondition. Neither leaks transport detail (plan L2).
func TestMapChainErrorBackendDown(t *testing.T) {
	transient := &sttpipeline.STTBackendError{Resource: "whisper", Transient: true, Message: "Speech backend (whisper) is starting — please try again in a moment."}
	if code := connect.CodeOf(mapChainError(transient)); code != connect.CodeUnavailable {
		t.Errorf("transient backend-down code = %s, want Unavailable", code)
	}
	operator := &sttpipeline.STTBackendError{Resource: "whisper", Transient: false, Message: "Speech backend (whisper) is unavailable — run `vrooli resource start whisper` and try again."}
	if code := connect.CodeOf(mapChainError(operator)); code != connect.CodeFailedPrecondition {
		t.Errorf("operator-action backend-down code = %s, want FailedPrecondition", code)
	}
	degraded := &sttpipeline.STTBackendError{Resource: "whisper", Transient: true, State: sttpipeline.STTBackendStateDegraded, Message: "Speech backend (whisper) is slow or degraded — please try again shortly."}
	if code := connect.CodeOf(mapChainError(degraded)); code != connect.CodeUnavailable {
		t.Errorf("degraded backend code = %s, want Unavailable", code)
	}
	for _, e := range []error{transient, operator, degraded} {
		if msg := mapChainError(e).Error(); strings.Contains(msg, "dial") || strings.Contains(msg, "tcp") {
			t.Errorf("mapped connect error leaked transport detail: %q", msg)
		}
	}
}

func TestResponseFromResultProjectsProviderAndPolicyDetails(t *testing.T) {
	h := &connectHandler{}
	res := &sttchain.Result{Text: "hello", DetectedLanguage: "en", DurationSeconds: 2, ProviderID: "whisper-local", ModelID: "small", Tier: sttchain.TierLocal, Latency: 1500 * time.Microsecond, Confidence: &sttchain.Confidence{}, Words: []sttchain.TimedWord{{Word: "hello", Start: 0.2, End: 0.6, Prob: 0.91}}}
	resp := h.responseFromResult(context.Background(), res, []byte("audio"), sttpkg.StreamConfig{EngineID: "kyutai-stt"}, true)
	if resp.GetText() != "hello" || resp.GetProviderId() != "whisper-stt" || resp.GetModelId() != "small" || resp.GetLatencyMs() != 1.5 {
		t.Fatalf("response = %+v", resp)
	}
	if len(resp.GetWordTimestamps()) != 1 || resp.GetWordTimestamps()[0].GetStartSeconds() != 0.2 || resp.GetWordTimestamps()[0].GetEndSeconds() != 0.6 || resp.GetWordTimestamps()[0].GetProbability() != 0.91 {
		t.Fatalf("word timestamps = %+v", resp.GetWordTimestamps())
	}
	if resp.GetPolicyDetails()["selected_engine"] != "kyutai-stt" || resp.GetPolicyDetails()["engine_substitution"] != "true" {
		t.Fatalf("policy details = %#v", resp.GetPolicyDetails())
	}
}

func TestResponseFromResultOmitsTimingsWhenSourceCoordinatesChanged(t *testing.T) {
	h := &connectHandler{}
	res := &sttchain.Result{Text: "hello", Tier: sttchain.TierLocal, Words: []sttchain.TimedWord{{Word: "hello", Start: 0.2, End: 0.6}}}
	resp := h.responseFromResult(context.Background(), res, []byte("transformed audio"), sttpkg.StreamConfig{}, false)
	if len(resp.GetWordTimestamps()) != 0 {
		t.Fatalf("word timestamps = %+v, want omitted for transformed coordinates", resp.GetWordTimestamps())
	}
}

func TestResponseFromResultLabelsPartialWordTimings(t *testing.T) {
	h := &connectHandler{}
	res := &sttchain.Result{
		Text: "I have more", Tier: sttchain.TierLocal, WordTimingsPartial: true,
		PartialWords: []sttchain.TimedWord{{Word: " have", Start: 34, End: 34.2}, {Word: " more", Start: 34.2, End: 34.5}},
	}
	resp := h.responseFromResult(context.Background(), res, []byte("audio"), sttpkg.StreamConfig{}, true)
	if resp.GetPolicyDetails()["word_timing"] != "partial" {
		t.Fatalf("policy details = %#v", resp.GetPolicyDetails())
	}
	if got := resp.GetWordTimestamps(); len(got) != 2 || got[0].GetWord() != " have" || got[1].GetWord() != " more" {
		t.Fatalf("partial timings = %+v", got)
	}
}

// The streaming-error event carries a distinct code and a clean message for the
// typed backend error (the UI keys off the code for a "starting…" affordance).
func TestProtoForEventBackendDown(t *testing.T) {
	transient := &sttpipeline.STTBackendError{Resource: "whisper", Transient: true, Message: "Speech backend (whisper) is starting — please try again in a moment."}
	ev := protoForEvent(sttchain.StreamEvent{Kind: sttchain.StreamEventError, Error: transient})
	se := ev.GetError()
	if se == nil {
		t.Fatal("expected a StreamError event")
	}
	if se.GetCode() != "backend_starting" {
		t.Errorf("code = %q, want backend_starting", se.GetCode())
	}
	if strings.Contains(se.GetMessage(), "dial") || strings.Contains(se.GetMessage(), "tcp") {
		t.Errorf("stream error message leaked transport detail: %q", se.GetMessage())
	}

	operator := &sttpipeline.STTBackendError{Resource: "whisper", Transient: false, Message: "Speech backend (whisper) is unavailable — run `vrooli resource start whisper` and try again."}
	ev2 := protoForEvent(sttchain.StreamEvent{Kind: sttchain.StreamEventError, Error: operator})
	if got := ev2.GetError().GetCode(); got != "backend_unavailable" {
		t.Errorf("code = %q, want backend_unavailable", got)
	}
	degraded := &sttpipeline.STTBackendError{Resource: "whisper", Transient: true, State: sttpipeline.STTBackendStateDegraded, Message: "Speech backend (whisper) is slow or degraded — please try again shortly."}
	ev3 := protoForEvent(sttchain.StreamEvent{Kind: sttchain.StreamEventError, Error: degraded})
	if got := ev3.GetError().GetCode(); got != "backend_degraded" {
		t.Errorf("code = %q, want backend_degraded", got)
	}

	// A generic provider error keeps the legacy code (no regression).
	generic := protoForEvent(sttchain.StreamEvent{Kind: sttchain.StreamEventError, Error: errString("boom")})
	if got := generic.GetError().GetCode(); got != "provider_failure" {
		t.Errorf("generic error code = %q, want provider_failure", got)
	}
}

// errString is a minimal error wrapper used to assert non-typed errors fall
// through to the legacy code.
type errString string

func (e errString) Error() string { return string(e) }

// guard against unused import when proto helpers change shape.
var _ = sttv1.StreamError{}

func TestRepeatedDraftReportsRuleWithoutText(t *testing.T) {
	h := &connectHandler{}
	res := &sttchain.Result{Text: strings.Repeat("save the file\n", 8), Words: []sttchain.TimedWord{{Word: "save"}}}
	resp := h.responseFromResult(context.Background(), res, nil, sttpkg.Defaults(), true)
	if !resp.Filtered || resp.FilterReason != "hallucination" || resp.PolicyDetails["suppression_rule"] != "dominant_repetition" || resp.Text != "" || len(resp.WordTimestamps) != 0 {
		t.Fatalf("unexpected repeated draft response: %v", resp)
	}
	res.Text = "save the file"
	resp = h.responseFromResult(context.Background(), res, nil, sttpkg.Defaults(), true)
	if resp.Filtered || resp.PolicyDetails["suppression_rule"] != "" || resp.Text != res.Text {
		t.Fatalf("unexpected ordinary response: %v", resp)
	}
}

func TestMapChainContextErrors(t *testing.T) {
	for cause, want := range map[error]connect.Code{context.Canceled: connect.CodeCanceled, context.DeadlineExceeded: connect.CodeDeadlineExceeded} {
		got := mapChainError(fmt.Errorf("private transport detail: %w", cause))
		if connect.CodeOf(got) != want || strings.Contains(got.Error(), "private transport detail") {
			t.Errorf("expected sanitized %s, got %v", want, got)
		}
	}
}

func TestManagedWhisperResultReportsOnlyMatchingPlacement(t *testing.T) {
	resolver := catalog.NewLiveResolver(func(_ context.Context, args ...string) ([]byte, error) {
		if args[1] == "acceleration" {
			return []byte(`{"selected":"vulkan","placement":{"state":"ok","observed":"vulkan"}}`), nil
		}
		return []byte(`{"installed":true,"running":true,"healthy":true,"resource":{"serving":true,"observed_mode":"vulkan","raw":{"pid":88,"artifact_sha256":"runtime","selected_data":{"name":"small-model","sha256":"weights"}}}}`), nil
	}, time.Minute)
	registry := catalog.NewEngineRegistry(catalog.Manifest{Engines: []catalog.Engine{{ID: "whisper-local", Kind: catalog.EngineKindLocalResource, Resource: "whisper"}}})
	_, err := resolver.Resolve(t.Context(), registry)
	require.NoError(t, err)
	h := &connectHandler{deps: Deps{EngineResolver: resolver}}
	id := activityedge.WhisperInferenceIdentity{OwnerPID: 88, Sequence: 3, Generation: "launch", SelectedModelArtifact: "small-model", SelectedModelSHA256: "weights", RuntimeSHA256: "runtime"}
	res := &sttchain.Result{Text: "spoken", ProviderID: "whisper-local", ModelID: "whisper-small", Tier: sttchain.TierLocal, ManagedWhisper: &id}
	details := func() map[string]string {
		return h.responseFromResult(t.Context(), res, nil, sttpkg.Defaults(), true).PolicyDetails
	}
	d := details()
	require.Equal(t, evidenceHostPlatform(), d["evidence_platform"])
	require.Equal(t, "gpu", d["evidence_condition"])
	require.Equal(t, "vulkan", d["managed_whisper_mode"])
	require.Equal(t, "3", d["managed_whisper_sequence"])
	require.Equal(t, "launch", d[managedWhisperGenerationKey])
	require.Equal(t, "runtime", d[managedWhisperRuntimeDigestKey])
	require.Equal(t, "weights", d[managedWhisperModelDigestKey])
	for _, change := range []func(*activityedge.WhisperInferenceIdentity){
		func(actual *activityedge.WhisperInferenceIdentity) { actual.OwnerPID++ },
		func(actual *activityedge.WhisperInferenceIdentity) { actual.SelectedModelSHA256 = "other" },
		func(actual *activityedge.WhisperInferenceIdentity) { actual.RuntimeSHA256 = "other" },
		func(actual *activityedge.WhisperInferenceIdentity) { actual.SelectedModelArtifact = "other" },
		func(actual *activityedge.WhisperInferenceIdentity) { resolver.Invalidate() },
	} {
		actual := id
		change(&actual)
		res.ManagedWhisper = &actual
		d := details()
		require.Equal(t, "unobserved", d["evidence_condition"])
		require.NotContains(t, d, "managed_whisper_mode")
	}
	res.ManagedWhisper = nil
	require.NotContains(t, details(), "evidence_condition")
}
