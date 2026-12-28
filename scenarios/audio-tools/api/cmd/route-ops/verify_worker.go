package main

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"audio-tools/internal/catalog"
	"audio-tools/internal/diagnostics/smokedata"
	"audio-tools/internal/routes"
	"connectrpc.com/connect"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	models "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/models"
	modelrpc "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/models/models_v1connect"
	stt "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	sttrpc "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
)

type workerCheck struct {
	Model            string            `json:"model"`
	Mode             string            `json:"mode"`
	Digest           string            `json:"model_sha256"`
	Generation       string            `json:"generation"`
	Speech           string            `json:"speech"`
	SilenceFiltered  bool              `json:"silence_filtered"`
	SpeakerPolicy    string            `json:"ordinary_speaker_policy"`
	SpeakerEvidence  map[string]string `json:"ordinary_speaker_evidence,omitempty"`
	OrdinaryFiltered bool              `json:"ordinary_filtered"`
}

// Only bundled non-personal fixtures are used. No settings are written.
// Assess recognition separately from the configured speaker's eligibility.
func verifyWorker(args []string) (workerCheck, error) {
	var out workerCheck
	fs, err := parseFlags("verify-worker", args)
	if err != nil {
		return out, err
	}
	requireSpeaker := fs.Bool("require-speaker", false, "require verification without fallback on the ordinary request")
	condition := fs.String("condition", "gpu", "expected worker placement")
	if err := fs.Parse(args); err != nil {
		return out, err
	}
	if fs.NArg() != 0 || (*condition != "gpu" && *condition != "cpu") {
		return out, fmt.Errorf("expected --condition cpu or gpu and no positional arguments")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	probe := newHostProbe(defaultWhisperURL, defaultOllamaURL)
	probe.condition = *condition
	raw, err := probe.plane.Run(ctx, "scenario", "port", "audio-tools", "API_PORT")
	if err != nil {
		return out, err
	}
	port, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 16)
	if err != nil || port == 0 {
		return out, fmt.Errorf("invalid Audio Tools port")
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resolved, err := modelrpc.NewModelRegistryServiceClient(client, base).ResolveModel(ctx, connect.NewRequest(&models.ResolveModelRequest{Capability: "stt", Language: "en", EngineId: "whisper-local", RequireLocalBatch: true}))
	if err != nil {
		return out, err
	}
	out.Model = resolved.Msg.GetModel().GetId()
	m, ok := catalog.DefaultModels().ByID(out.Model)
	if !ok || !contains(m.ProviderIDs, "whisper-stt") {
		return out, fmt.Errorf("unknown Whisper route %q", out.Model)
	}
	if ok, reason := probe.ArtifactPresent(routes.New(m)); !ok {
		return out, fmt.Errorf("resolved %s unavailable: %s", out.Model, reason)
	}
	out.Mode = probe.whisperStatus.Resource.ObservedMode
	out.Digest = probe.whisperStatus.Resource.Raw.SelectedData.SHA256
	fixture, err := loadSpeechFixture("", "", true)
	if err != nil {
		return out, err
	}
	svc := sttrpc.NewSTTServiceClient(client, base)
	for _, phase := range []string{"speech", "silence", "ordinary"} {
		audio := fixture.audio
		if phase == "silence" {
			audio = smokedata.QualitySilenceWAV()
		}
		req := connect.NewRequest(&stt.TranscribeRequest{Audio: audio, Format: common.AudioFormat_AUDIO_FORMAT_WAV, Language: "en", SkipSpeakerVerification: phase != "ordinary"})
		req.Header().Set("X-Audio-Provider-Tier", "local")
		req.Header().Set("X-Audio-Provider-ID", "whisper-stt")
		req.Header().Set("X-Audio-Model-ID", out.Model)
		reply, err := svc.Transcribe(ctx, req)
		if err != nil {
			return out, fmt.Errorf("%s: %w", phase, err)
		}
		if err := out.observe(phase, reply.Msg, fixture); err != nil {
			return out, fmt.Errorf("%s: %w", phase, err)
		}
	}
	if *requireSpeaker && !out.speakerVerified() {
		return out, fmt.Errorf("ordinary request lacked a speaker decision without fallback (policy %q)", out.SpeakerPolicy)
	}
	return out, nil
}

func (w workerCheck) speakerVerified() bool {
	return w.SpeakerEvidence["speaker_verification_applied"] == "true" &&
		w.SpeakerEvidence["speaker_fallback_used"] == "false" &&
		(w.SpeakerPolicy == "applied" || w.SpeakerPolicy == "rejected")
}

func (w *workerCheck) observe(phase string, r *stt.TranscribeResponse, f speechFixture) error {
	policy := r.PolicyDetails["speaker_policy"]
	if phase == "ordinary" {
		w.OrdinaryFiltered = r.Filtered
		w.SpeakerPolicy = policy
		// Never include free-form errors, which can contain profile identifiers.
		w.SpeakerEvidence = make(map[string]string)
		for _, key := range []string{"speaker_verification_applied", "speaker_extraction_applied", "speaker_fallback_used", "speaker_score", "speaker_threshold"} {
			if value, ok := r.PolicyDetails[key]; ok {
				w.SpeakerEvidence[key] = value
			}
		}
		if policy == "rejected" && r.Filtered && r.Text == "" && r.ModelId == "" && r.ProviderId == "" && r.ProviderTier == 0 {
			return nil
		}
	}
	if r.ModelId != w.Model || r.ProviderId != "whisper-stt" || r.ProviderTier != common.ProviderTier_PROVIDER_TIER_LOCAL {
		return fmt.Errorf("unexpected provider or model")
	}
	generation := r.PolicyDetails["managed_whisper_generation"]
	digest := r.PolicyDetails["managed_whisper_selected_model_sha256"]
	// VAD may finish silence without invoking the recognizer.
	if phase == "silence" {
		if r.Text != "" {
			return fmt.Errorf("silence emitted text")
		}
		w.SilenceFiltered = r.Filtered
		if generation == "" && digest == "" {
			return nil
		}
	}
	if generation == "" || digest != w.Digest || (w.Generation != "" && w.Generation != generation) {
		return fmt.Errorf("missing or changed worker identity")
	}
	w.Generation = generation
	if phase == "silence" {
		return nil
	}
	if r.Filtered || policy == "rejected" {
		return fmt.Errorf("unexpected transcript suppression")
	}
	if err := f.validate(r.Text); err != nil {
		return err
	}
	if phase == "speech" {
		w.Speech = r.Text
	}
	return nil
}
