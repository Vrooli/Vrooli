package main

import (
	"testing"

	"audio-tools/internal/diagnostics/smokedata"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	stt "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

func TestWorkerCheckSeparatesFilteringAndRecognition(t *testing.T) {
	fixture, err := loadSpeechFixture("", "", true)
	if err != nil {
		t.Fatal(err)
	}
	check := workerCheck{Model: "whisper-small", Digest: "pin"}
	reply := func() *stt.TranscribeResponse {
		return &stt.TranscribeResponse{Text: smokedata.QualitySpeechReference, ProviderId: "whisper-stt", ProviderTier: common.ProviderTier_PROVIDER_TIER_LOCAL, ModelId: check.Model, PolicyDetails: map[string]string{"managed_whisper_generation": "one", "managed_whisper_selected_model_sha256": "pin"}}
	}
	if err := check.observe("speech", reply(), fixture); err != nil {
		t.Fatal(err)
	}
	silence := reply()
	silence.Text = ""
	silence.Filtered = true
	silence.PolicyDetails = nil
	if err := check.observe("silence", silence, fixture); err != nil {
		t.Fatal(err)
	}
	fallback := reply()
	fallback.PolicyDetails["speaker_policy"] = "degraded"
	fallback.PolicyDetails["speaker_fallback_used"] = "true"
	fallback.PolicyDetails["speaker_verification_applied"] = "false"
	fallback.PolicyDetails["speaker_policy_reason"] = "private profile identifier"
	if err := check.observe("ordinary", fallback, fixture); err != nil {
		t.Fatal(err)
	}
	if len(check.SpeakerEvidence) != 2 || check.SpeakerEvidence["speaker_fallback_used"] != "true" || check.SpeakerEvidence["speaker_verification_applied"] != "false" {
		t.Fatalf("unexpected fallback evidence: %v", check.SpeakerEvidence)
	}
	rejected := &stt.TranscribeResponse{Filtered: true, PolicyDetails: map[string]string{"speaker_policy": "rejected"}}
	if err := check.observe("ordinary", rejected, fixture); err != nil {
		t.Fatal(err)
	}
	if len(check.SpeakerEvidence) != 0 || check.Generation != "one" || !check.OrdinaryFiltered || check.SpeakerPolicy != "rejected" || !check.SilenceFiltered || check.Speech != smokedata.QualitySpeechReference {
		t.Fatalf("wrong report %+v", check)
	}
	if err := check.observe("speech", rejected, fixture); err == nil {
		t.Fatal("filter passed as recognition")
	}
	for _, tc := range []struct {
		phase  string
		change func(*stt.TranscribeResponse)
	}{
		{"speech", func(r *stt.TranscribeResponse) { r.ModelId = "whisper-medium" }},
		{"speech", func(r *stt.TranscribeResponse) { r.PolicyDetails = nil }},
		{"speech", func(r *stt.TranscribeResponse) { r.Text = "wrong words" }},
		{"speech", func(r *stt.TranscribeResponse) { r.Filtered = true }},
		{"silence", func(r *stt.TranscribeResponse) { r.Filtered = true }},
		{"silence", func(r *stt.TranscribeResponse) { r.Text = ""; r.PolicyDetails["managed_whisper_generation"] = "two" }},
		{"ordinary", func(r *stt.TranscribeResponse) { r.PolicyDetails["managed_whisper_selected_model_sha256"] = "changed" }},
		{"ordinary", func(r *stt.TranscribeResponse) { r.ProviderTier = 0 }},
	} {
		r := reply()
		tc.change(r)
		if err := check.observe(tc.phase, r, fixture); err == nil {
			t.Errorf("accepted inconsistent %s result %v", tc.phase, r)
		}
	}
}

func TestRequireSpeaker(t *testing.T) {
	for _, tc := range []struct {
		policy, applied, fallback string
		want                      bool
	}{
		{"rejected", "true", "false", true}, {"applied", "true", "false", true},
		{"degraded", "false", "true", false}, {"rejected", "false", "false", false},
		{"applied", "true", "true", false}, {"applied", "true", "", false},
	} {
		w := workerCheck{SpeakerPolicy: tc.policy, SpeakerEvidence: map[string]string{"speaker_verification_applied": tc.applied, "speaker_fallback_used": tc.fallback}}
		if w.speakerVerified() != tc.want {
			t.Errorf("incorrect speaker readiness for %+v", tc)
		}
	}
}
