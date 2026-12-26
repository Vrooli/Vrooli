// Stream-config administration handlers (Get/Update) backed by the
// JSON-singleton stream-config store. Also exposes the projection
// the TranscribeStream handler uses to derive selector StreamConfig.
package stt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"audio-tools/internal/protomap"
	sttpkg "audio-tools/internal/stt"

	"audio-tools/internal/catalog"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

// resolveStreamPipelineConfig loads the persisted StreamConfig and
// projects the streaming-pipeline lever subset into the selector's
// StreamConfig shape, falling back to documented defaults when fields
// are missing.
func ResolveStreamPipelineConfig(ctx context.Context, repo STTStreamConfigRepository) (sttpkg.StreamConfig, error) {
	h := &connectHandler{deps: Deps{StreamConfig: repo}}
	return h.resolveStreamPipelineConfig(ctx)
}

func (h *connectHandler) resolveStreamPipelineConfig(ctx context.Context) (sttpkg.StreamConfig, error) {
	d, err := h.loadStreamCfg(ctx)
	if err == nil {
		err = errors.Join(validateStreamingMode(d.StreamingMode), validateStrategyPreference(d.StrategyPreference))
	}
	if err != nil {
		logStreamHandlerFailure(h.deps.Logger, "load_stream_settings", err)
		return sttpkg.StreamConfig{}, sttpkg.ErrStreamSettingsUnavailable
	}
	cfg := sttpkg.Defaults()
	if d.StreamingMode != "" {
		cfg.Mode = sttpkg.StreamingMode(d.StreamingMode)
	}
	if d.StrategyPreference != "" {
		cfg.StrategyPreference = sttpkg.StrategyPreference(d.StrategyPreference)
	}
	if d.EngineID != "" {
		cfg.EngineID = d.EngineID
	}
	if d.VadSilenceMs != 0 {
		cfg.VADSilenceMs = int(d.VadSilenceMs)
	}
	if d.SegmentSilenceMs > 0 {
		cfg.SegmentSilenceMs = int(d.SegmentSilenceMs)
	}
	if d.OverlapWindowMs != 0 {
		cfg.OverlapWindowMs = int(d.OverlapWindowMs)
	}
	if d.OverlapCommitRuns != 0 {
		cfg.OverlapCommitRuns = int(d.OverlapCommitRuns)
	}
	// Stall-fallback: presence-tracked, so an explicit 0 (disabled) is
	// honored rather than overwritten by the default. loadStreamCfg has
	// already backfilled nil → default, so non-nil here is authoritative.
	if d.OverlapMaxStallRejects != nil {
		cfg.OverlapMaxStallRejects = int(*d.OverlapMaxStallRejects)
	}
	// Egress-gate levers. loadStreamCfg has already backfilled the *bool
	// toggles and zero thresholds, so these reads are authoritative.
	cfg.HallucinationFilterEnabled = boolOrTrue(d.HallucinationFilterEnabled)
	cfg.VADFilterEnabled = boolOrTrue(d.VADFilterEnabled)
	if d.NoSpeechThreshold != 0 {
		cfg.NoSpeechThreshold = d.NoSpeechThreshold
	}
	if d.LogProbThreshold != 0 {
		cfg.LogProbThreshold = d.LogProbThreshold
	}
	// Ingress denoise: plain bool, default off — read directly.
	cfg.DenoiseEnabled = d.DenoiseEnabled
	return cfg, nil
}

func validateStreamingLevers(d streamCfgDoc) error {
	if err := validateStreamingMode(d.StreamingMode); err != nil {
		return err
	}
	if err := validateStrategyPreference(d.StrategyPreference); err != nil {
		return err
	}
	if err := validateStreamingTiming(d); err != nil {
		return err
	}
	if err := validateOverlapStallRejects(d.OverlapMaxStallRejects); err != nil {
		return err
	}
	return validateEgressThresholds(d.NoSpeechThreshold, d.LogProbThreshold)
}

func validateStreamingMode(mode string) error {
	switch mode {
	case "", "auto", "off":
		return nil
	default:
		return fmt.Errorf("streaming_mode must be \"auto\" or \"off\", got %q", mode)
	}
}

func validateStrategyPreference(preference string) error {
	switch preference {
	case "", "auto", "vad", "overlap", "passthrough":
		return nil
	default:
		return fmt.Errorf("strategy_preference must be one of auto|vad|overlap|passthrough, got %q", preference)
	}
}

func validateStreamingTiming(d streamCfgDoc) error {
	if d.VadSilenceMs != 0 && (d.VadSilenceMs < 200 || d.VadSilenceMs > 3000) {
		return fmt.Errorf("vad_silence_ms must be in [200, 3000], got %d", d.VadSilenceMs)
	}
	if d.OverlapWindowMs != 0 && (d.OverlapWindowMs < 1000 || d.OverlapWindowMs > 5000) {
		return fmt.Errorf("overlap_window_ms must be in [1000, 5000], got %d", d.OverlapWindowMs)
	}
	if d.OverlapCommitRuns != 0 && (d.OverlapCommitRuns < 2 || d.OverlapCommitRuns > 4) {
		return fmt.Errorf("overlap_commit_runs must be in [2, 4], got %d", d.OverlapCommitRuns)
	}
	return nil
}

func validateOverlapStallRejects(value *int32) error {
	// overlap_max_stall_rejects: presence-tracked. 0 is a valid setting
	// (disables the fallback); the active operator range is [1,10]. A nil
	// pointer (absent) is fine — it backfills to the default.
	if value != nil && (*value < 0 || *value > 10) {
		return fmt.Errorf("overlap_max_stall_rejects must be in [0, 10] (0 disables), got %d", *value)
	}
	return nil
}

func validateEgressThresholds(noSpeech, logProb float64) error {
	// Egress-gate thresholds: 0 means "use default" (backfilled), so only
	// non-zero values are range-checked. no_speech_prob is a probability;
	// avg_logprob is negative (log of a probability).
	if noSpeech != 0 && (noSpeech < 0 || noSpeech > 1) {
		return fmt.Errorf("no_speech_threshold must be in (0, 1], got %f", noSpeech)
	}
	if logProb != 0 && (logProb < -10 || logProb > 0) {
		return fmt.Errorf("logprob_threshold must be in [-10, 0), got %f", logProb)
	}
	return nil
}

func (h *connectHandler) loadStreamCfg(ctx context.Context) (streamCfgDoc, error) {
	if h.deps.StreamConfig == nil {
		return defaultStreamCfg(), nil
	}
	raw, ok, err := h.deps.StreamConfig.Get(ctx)
	if err != nil {
		return streamCfgDoc{}, err
	}
	if !ok {
		return defaultStreamCfg(), nil
	}
	var d *streamCfgDoc
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return streamCfgDoc{}, fmt.Errorf("decode saved stream settings: %w", err)
	}
	if d == nil {
		return streamCfgDoc{}, errors.New("saved stream settings must be an object")
	}
	return backfillStreamCfgDefaults(*d), nil
}

// backfillStreamCfgDefaults replaces any zero-valued field with its
// defaultStreamCfg() value. Critical for docs persisted before a field
// existed: without this, an old doc returns 0 for new fields, which
// causes server-side resolveStreamPipelineConfig to fall back to
// sttpkg.Defaults() while toProto() ships 0 to the client — the two
// sides then disagree on the timing the user can see (mic-button ring
// vs server-side VAD cut). All zero-as-meaningful fields are bool, so
// they cannot use this backfill pattern; here only numeric/string
// timing levers are restored.
func backfillStreamCfgDefaults(d streamCfgDoc) streamCfgDoc {
	def := defaultStreamCfg()
	d = backfillLegacyStreamCfgDefaults(d, def)
	d = backfillStreamingStreamCfgDefaults(d, def)
	return backfillEgressStreamCfgDefaults(d, def)
}

func backfillLegacyStreamCfgDefaults(d, def streamCfgDoc) streamCfgDoc {
	if d.FlushIntervalMs == 0 {
		d.FlushIntervalMs = def.FlushIntervalMs
	}
	if d.MinDeltaBytes == 0 {
		d.MinDeltaBytes = def.MinDeltaBytes
	}
	if d.OverlapBytes == 0 {
		d.OverlapBytes = def.OverlapBytes
	}
	if d.WakeWordThreshold == 0 {
		d.WakeWordThreshold = def.WakeWordThreshold
	}
	if d.SegmentSilenceMs == 0 {
		d.SegmentSilenceMs = def.SegmentSilenceMs
	}
	return d
}

func backfillStreamingStreamCfgDefaults(d, def streamCfgDoc) streamCfgDoc {
	if d.StreamingMode == "" {
		d.StreamingMode = def.StreamingMode
	}
	if d.StrategyPreference == "" {
		d.StrategyPreference = def.StrategyPreference
	}
	if d.VadSilenceMs == 0 {
		d.VadSilenceMs = def.VadSilenceMs
	}
	if d.OverlapWindowMs == 0 {
		d.OverlapWindowMs = def.OverlapWindowMs
	}
	if d.OverlapCommitRuns == 0 {
		d.OverlapCommitRuns = def.OverlapCommitRuns
	}
	// Stall-fallback: presence-backfill (nil = absent → default), matching
	// the *bool egress toggles. An explicit 0 (disabled) is preserved.
	if d.OverlapMaxStallRejects == nil {
		d.OverlapMaxStallRejects = def.OverlapMaxStallRejects
	}
	return d
}

func backfillEgressStreamCfgDefaults(d, def streamCfgDoc) streamCfgDoc {
	// Egress-gate levers. The *bool toggles backfill via presence (nil =
	// absent → default true); the thresholds backfill zero → default.
	if d.HallucinationFilterEnabled == nil {
		d.HallucinationFilterEnabled = def.HallucinationFilterEnabled
	}
	if d.VADFilterEnabled == nil {
		d.VADFilterEnabled = def.VADFilterEnabled
	}
	if d.NoSpeechThreshold == 0 {
		d.NoSpeechThreshold = def.NoSpeechThreshold
	}
	if d.LogProbThreshold == 0 {
		d.LogProbThreshold = def.LogProbThreshold
	}
	return d
}

func (h *connectHandler) GetStreamConfig(ctx context.Context, _ *connect.Request[sttv1.GetStreamConfigRequest]) (*connect.Response[sttv1.GetStreamConfigResponse], error) {
	d, err := h.loadStreamCfg(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&sttv1.GetStreamConfigResponse{Config: d.toProto()}), nil
}

var streamConfigAllowedPaths = map[string]struct{}{
	"flush_interval_ms":         {},
	"min_delta_bytes":           {},
	"overlap_bytes":             {},
	"persistent_mode":           {},
	"wake_word_enabled":         {},
	"wake_word_threshold":       {},
	"segment_silence_ms":        {},
	"streaming_mode":            {},
	"strategy_preference":       {},
	"engine_id":                 {},
	"vad_silence_ms":            {},
	"overlap_window_ms":         {},
	"overlap_commit_runs":       {},
	"overlap_max_stall_rejects": {},

	"hallucination_filter_enabled": {},
	"vad_filter_enabled":           {},
	"no_speech_threshold":          {},
	"logprob_threshold":            {},
	"denoise_enabled":              {},
}

func (h *connectHandler) UpdateStreamConfig(ctx context.Context, req *connect.Request[sttv1.UpdateStreamConfigRequest]) (*connect.Response[sttv1.UpdateStreamConfigResponse], error) {
	d, err := h.loadStreamCfg(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	mask := req.Msg.GetUpdateMask()
	if err := validateStreamConfigUpdateMask(mask); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := applyStreamConfigUpdate(&d, req.Msg.GetConfig(), mask, h.deps.Registry); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := validateStreamingLevers(d); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if h.deps.StreamConfig != nil {
		raw, _ := json.Marshal(d)
		if err := h.deps.StreamConfig.Set(ctx, string(raw)); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	return connect.NewResponse(&sttv1.UpdateStreamConfigResponse{Config: d.toProto()}), nil
}

func validateStreamConfigUpdateMask(mask *fieldmaskpb.FieldMask) error {
	if mask == nil || len(mask.GetPaths()) == 0 {
		return errors.New("update_mask required")
	}
	if bad := protomap.MaskPathsOutsideAllowed(mask, streamConfigAllowedPaths); len(bad) > 0 {
		return fmt.Errorf("unknown update_mask paths: %v", bad)
	}
	return nil
}

func applyStreamConfigUpdate(d *streamCfgDoc, cfg *sttv1.StreamConfig, mask *fieldmaskpb.FieldMask, registry *catalog.EngineRegistry) error {
	applyLegacyStreamConfigUpdate(d, cfg, mask)
	if err := applyPipelineStreamConfigUpdate(d, cfg, mask, registry); err != nil {
		return err
	}
	applyEgressStreamConfigUpdate(d, cfg, mask)
	return nil
}

func applyLegacyStreamConfigUpdate(d *streamCfgDoc, cfg *sttv1.StreamConfig, mask *fieldmaskpb.FieldMask) {
	if protomap.MaskHas(mask, "flush_interval_ms") {
		d.FlushIntervalMs = cfg.GetFlushIntervalMs()
	}
	if protomap.MaskHas(mask, "min_delta_bytes") {
		d.MinDeltaBytes = cfg.GetMinDeltaBytes()
	}
	if protomap.MaskHas(mask, "overlap_bytes") {
		d.OverlapBytes = cfg.GetOverlapBytes()
	}
	if protomap.MaskHas(mask, "persistent_mode") {
		d.PersistentMode = cfg.GetPersistentMode()
	}
	if protomap.MaskHas(mask, "wake_word_enabled") {
		d.WakeWordEnabled = cfg.GetWakeWordEnabled()
	}
	if protomap.MaskHas(mask, "wake_word_threshold") {
		d.WakeWordThreshold = cfg.GetWakeWordThreshold()
	}
	if protomap.MaskHas(mask, "segment_silence_ms") {
		d.SegmentSilenceMs = cfg.GetSegmentSilenceMs()
	}
}

func applyPipelineStreamConfigUpdate(d *streamCfgDoc, cfg *sttv1.StreamConfig, mask *fieldmaskpb.FieldMask, registry *catalog.EngineRegistry) error {
	if protomap.MaskHas(mask, "streaming_mode") {
		d.StreamingMode = protomap.StreamingModeFromProto(cfg.GetStreamingMode())
	}
	if protomap.MaskHas(mask, "strategy_preference") {
		d.StrategyPreference = protomap.StrategyPreferenceFromProto(cfg.GetStrategyPreference())
	}
	if protomap.MaskHas(mask, "engine_id") {
		engineID := cfg.GetEngineId()
		if engineID != "" && registry != nil {
			if _, ok := registry.Engine(engineID); !ok {
				return fmt.Errorf("unknown engine_id %q (see ListEngines)", engineID)
			}
		}
		d.EngineID = engineID
	}
	if protomap.MaskHas(mask, "vad_silence_ms") {
		d.VadSilenceMs = cfg.GetVadSilenceMs()
	}
	if protomap.MaskHas(mask, "overlap_window_ms") {
		d.OverlapWindowMs = cfg.GetOverlapWindowMs()
	}
	if protomap.MaskHas(mask, "overlap_commit_runs") {
		d.OverlapCommitRuns = cfg.GetOverlapCommitRuns()
	}
	if protomap.MaskHas(mask, "overlap_max_stall_rejects") {
		// Presence-track the operator's explicit value (including 0 =
		// disabled) so it survives backfill on the next load.
		d.OverlapMaxStallRejects = int32Ptr(cfg.GetOverlapMaxStallRejects())
	}
	return nil
}

func applyEgressStreamConfigUpdate(d *streamCfgDoc, cfg *sttv1.StreamConfig, mask *fieldmaskpb.FieldMask) {
	if protomap.MaskHas(mask, "hallucination_filter_enabled") {
		d.HallucinationFilterEnabled = boolPtr(cfg.GetHallucinationFilterEnabled())
	}
	if protomap.MaskHas(mask, "vad_filter_enabled") {
		d.VADFilterEnabled = boolPtr(cfg.GetVadFilterEnabled())
	}
	if protomap.MaskHas(mask, "no_speech_threshold") {
		d.NoSpeechThreshold = cfg.GetNoSpeechThreshold()
	}
	if protomap.MaskHas(mask, "logprob_threshold") {
		d.LogProbThreshold = cfg.GetLogprobThreshold()
	}
	if protomap.MaskHas(mask, "denoise_enabled") {
		d.DenoiseEnabled = cfg.GetDenoiseEnabled()
	}
}
