// Speaker configuration handlers (Get/Update + Status). The
// in-process speaker config cell lives here and is the single source
// of truth for the audio-tools instance.
package stt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"connectrpc.com/connect"

	"audio-tools/internal/logx"
	"audio-tools/internal/protoint"
	"audio-tools/internal/protomap"
	"audio-tools/internal/stt/egress"
	"audio-tools/internal/stt/ingress"
	sttpipeline "audio-tools/internal/stt/pipeline"
	sttspeaker "audio-tools/internal/stt/speaker"

	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

// loadPersistedSpeakerCfg hydrates the in-process speaker-config cell from the
// persisted row. Best-effort: a missing or corrupt row leaves the defaults.
func loadPersistedSpeakerCfg(ctx context.Context, repo SpeakerConfigRepository, logger logx.Logger) {
	raw, ok, err := repo.Get(ctx)
	if err != nil {
		if logger != nil {
			logger.Printf("speaker-config: load failed, using defaults: %v", err)
		}
		return
	}
	if !ok || raw == "" {
		return
	}
	var d speakerCfgDoc
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		if logger != nil {
			logger.Printf("speaker-config: corrupt persisted config, using defaults: %v", err)
		}
		return
	}
	speakerCfgMu.Lock()
	speakerCfg = d
	speakerCfgMu.Unlock()
}

// In-process speaker config; the single audio-tools instance owns the cell.
var (
	speakerCfgMu sync.Mutex
	speakerCfg   = defaultSpeakerCfg()
)

// persistSpeakerCfgLocked writes the speaker-config doc to the persistent store
// (when configured) and then commits it to the in-process cell. Persist happens
// BEFORE the commit so an I/O failure leaves the cell and the stored row
// consistent (no half-applied config). Callers MUST hold speakerCfgMu. Shared by
// UpdateSpeakerConfig and the enroll handler so the durability invariant lives
// in one place.
func (h *connectHandler) persistSpeakerCfgLocked(ctx context.Context, d speakerCfgDoc) error {
	if h.deps.SpeakerConfig != nil {
		raw, err := json.Marshal(d)
		if err != nil {
			return fmt.Errorf("encode speaker config: %w", err)
		}
		if err := h.deps.SpeakerConfig.Set(ctx, string(raw)); err != nil {
			return fmt.Errorf("persist speaker config: %w", err)
		}
	}
	speakerCfg = d
	return nil
}

// appendUnique returns list with v appended only when absent, in a freshly
// allocated slice so callers never mutate a shared backing array.
func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(append([]string{}, list...), v)
}

func currentSpeakerPolicyConfig() sttpipeline.SpeakerConfig {
	speakerCfgMu.Lock()
	doc := speakerCfg
	speakerCfgMu.Unlock()
	return sttpipeline.SpeakerConfig{
		Enabled:                     doc.Enabled,
		ProfileIDs:                  doc.ProfileIDs,
		Threshold:                   doc.Threshold,
		Mode:                        doc.Mode,
		RejectBehavior:              doc.RejectBehavior,
		FallbackWithoutVerification: doc.FallbackWithoutVerification,
		ExtractionEnabled:           doc.ExtractionEnabled,
		MinDecisionSeconds:          doc.MinDecisionSeconds,
		ScoreSmoothing:              doc.ScoreSmoothing,
	}
}

// Take one snapshot before starting either admission check.
func currentSpeakerStages(d Deps, segmentSeparation bool) func(context.Context) (egress.SpeakerIsolation, ingress.TargetExtractor) {
	cfg := currentSpeakerPolicyConfig()
	if !cfg.Enabled || cfg.Mode == "off" {
		return nil
	}
	client, logger := d.SpeakerResource, d.Logger
	prepare := sttspeaker.NewStreamStages
	if segmentSeparation {
		prepare = sttspeaker.NewSegmentStages
	}
	return func(ctx context.Context) (egress.SpeakerIsolation, ingress.TargetExtractor) {
		return prepare(ctx, cfg, client, logger)
	}
}

func (h *connectHandler) GetSpeakerConfig(_ context.Context, _ *connect.Request[sttv1.GetSpeakerConfigRequest]) (*connect.Response[sttv1.GetSpeakerConfigResponse], error) {
	speakerCfgMu.Lock()
	d := speakerCfg
	speakerCfgMu.Unlock()
	return connect.NewResponse(&sttv1.GetSpeakerConfigResponse{Config: d.toProto()}), nil
}

var speakerConfigAllowedPaths = map[string]struct{}{
	"enabled":                       {},
	"profile_ids":                   {},
	"threshold":                     {},
	"mode":                          {},
	"reject_behavior":               {},
	"fallback_without_verification": {},
	"extraction_enabled":            {},
	"min_decision_seconds":          {},
	"score_smoothing":               {},
}

const speakerStatusProbeTimeout = time.Second

func (h *connectHandler) UpdateSpeakerConfig(ctx context.Context, req *connect.Request[sttv1.UpdateSpeakerConfigRequest]) (*connect.Response[sttv1.UpdateSpeakerConfigResponse], error) {
	m := req.Msg
	mask := m.GetUpdateMask()
	if mask == nil || len(mask.GetPaths()) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("update_mask required"))
	}
	if bad := protomap.MaskPathsOutsideAllowed(mask, speakerConfigAllowedPaths); len(bad) > 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("unknown update_mask paths: %v", bad))
	}
	cfg := m.GetConfig()
	if protomap.MaskHas(mask, "threshold") {
		if err := sttpipeline.ValidateSpeakerThreshold(cfg.GetThreshold()); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}
	// Validate only requested fields before probing extraction. Older rows can
	// contain invalid tuning, which must not block disabling the policy.
	setSeconds := protomap.MaskHas(mask, "min_decision_seconds")
	setSmoothing := protomap.MaskHas(mask, "score_smoothing")
	var seconds, alpha float64
	if setSeconds {
		seconds = cfg.GetMinDecisionSeconds()
	}
	if setSmoothing {
		alpha = cfg.GetScoreSmoothing()
	}
	if err := sttpipeline.ValidateSpeakerSessionTuning(seconds, alpha); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if client := h.deps.SpeakerResource; client != nil && protomap.MaskHas(mask, "extraction_enabled") && cfg.GetExtractionEnabled() {
		probeCtx, cancelProbe := context.WithTimeout(ctx, speakerStatusProbeTimeout)
		info, err := client.Info(probeCtx)
		cancelProbe()
		if err == nil && info.SeparatesVocalStems() {
			return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("target speaker extraction is unavailable with %s", info.ExtractionModel))
		}
	}
	speakerCfgMu.Lock()
	defer speakerCfgMu.Unlock()
	d := speakerCfg
	if protomap.MaskHas(mask, "enabled") {
		d.Enabled = cfg.GetEnabled()
	}
	if protomap.MaskHas(mask, "profile_ids") {
		d.ProfileIDs = append([]string{}, cfg.GetProfileIds()...)
	}
	if protomap.MaskHas(mask, "threshold") {
		d.Threshold = cfg.GetThreshold()
	}
	if protomap.MaskHas(mask, "mode") {
		d.Mode = protomap.SpeakerModeFromProto(cfg.GetMode())
	}
	if protomap.MaskHas(mask, "reject_behavior") {
		d.RejectBehavior = protomap.RejectBehaviorFromProto(cfg.GetRejectBehavior())
	}
	if protomap.MaskHas(mask, "fallback_without_verification") {
		d.FallbackWithoutVerification = cfg.GetFallbackWithoutVerification()
	}
	if protomap.MaskHas(mask, "extraction_enabled") {
		d.ExtractionEnabled = cfg.GetExtractionEnabled()
	}
	if setSeconds {
		d.MinDecisionSeconds = seconds
	}
	if setSmoothing {
		d.ScoreSmoothing = alpha
	}
	// Persist BEFORE committing to the cell so an I/O failure leaves the
	// in-memory state and the stored row consistent (no half-applied config).
	if err := h.persistSpeakerCfgLocked(ctx, d); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&sttv1.UpdateSpeakerConfigResponse{Config: d.toProto()}), nil
}

func (h *connectHandler) GetSpeakerStatus(ctx context.Context, _ *connect.Request[sttv1.GetSpeakerStatusRequest]) (*connect.Response[sttv1.GetSpeakerStatusResponse], error) {
	speakerCfgMu.Lock()
	cfg := speakerCfg
	speakerCfgMu.Unlock()

	var profiles []*sttv1.SpeakerProfile
	if h.deps.Speaker != nil {
		rows, err := h.deps.Speaker.List(ctx)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		for _, p := range rows {
			profiles = append(profiles, speakerProfileToProto(p))
		}
	}
	st := &sttv1.SpeakerStatus{
		Config:                 cfg.toProto(),
		Capability:             "unavailable",
		CapabilityLabel:        "Speaker runtime unavailable",
		ProfileConfigured:      len(cfg.ProfileIDs) > 0,
		ProfileExists:          len(profiles) > 0,
		ProfileCount:           protoint.FromInt(len(profiles)),
		Profiles:               profiles,
		ExtractionAvailability: sttv1.SpeakerExtractionAvailability_SPEAKER_EXTRACTION_AVAILABILITY_UNAVAILABLE,
	}
	if client := h.deps.SpeakerResource; client != nil {
		probeCtx, cancelProbe := context.WithTimeout(ctx, speakerStatusProbeTimeout)
		defer cancelProbe()
		if ready, err := client.Ready(probeCtx); err == nil && ready.Status == "ok" && ready.ModelLoaded {
			st.ResourceReady = true
			st.Capability = "available"
			st.CapabilityLabel = "Speaker model loaded"
			if client.VerificationFailed() {
				st.Capability = "degraded"
				st.CapabilityLabel = "Speaker model loaded, but verification failed. Retry verification."
				st.ResourceReady = false
			}
			if info, err := client.Info(probeCtx); err == nil {
				st.Info = &sttv1.SpeakerResourceInfo{
					Backend: info.Backend, Model: info.Model, Device: info.Device,
					SampleRate: protoint.FromInt(info.SampleRate), Version: info.Version,
					EmbeddingDim: protoint.FromInt(info.EmbeddingDim), ExtractionModel: info.ExtractionModel,
				}
				switch {
				case info.SeparatesVocalStems():
					st.ExtractionAvailability = sttv1.SpeakerExtractionAvailability_SPEAKER_EXTRACTION_AVAILABILITY_UNSUPPORTED
				case info.ExtractionModel != "":
					st.ExtractionAvailability = sttv1.SpeakerExtractionAvailability_SPEAKER_EXTRACTION_AVAILABILITY_AVAILABLE
				}
			}
		}
	}
	st.CheckedAt = protomap.TimeToProto(h.deps.Clock.Now().UTC())
	return connect.NewResponse(&sttv1.GetSpeakerStatusResponse{Status: st}), nil
}
