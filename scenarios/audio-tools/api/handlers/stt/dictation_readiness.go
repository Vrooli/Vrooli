package stt

import (
	"context"
	"errors"
	"slices"
	"time"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/audioformat"
	"audio-tools/internal/capabilities"
	"audio-tools/internal/providercatalog"
	"audio-tools/internal/stt"
	"audio-tools/internal/stt/segmenter"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
)

const dictationReadinessTimeout = 750 * time.Millisecond

// DictationStreamReadiness observes the route used by a browser sending
// canonical PCM to the default stream. Request-specific route overrides and
// account credentials are handled by stream admission.
func DictationStreamReadiness(d Deps) func(context.Context, []capabilities.State) capabilities.DictationStream {
	h := &connectHandler{deps: d}
	seg := segmenter.New(segmenter.Deps{Chain: d.Chain, Selector: d.Selector, Engine: d.Engine, Registry: d.Registry, EngineResolver: d.EngineResolver})
	return func(ctx context.Context, states []capabilities.State) capabilities.DictationStream {
		ctx, cancel := context.WithTimeout(ctx, dictationReadinessTimeout)
		defer cancel()

		cfg, configErr := h.resolveStreamPipelineConfig(ctx)
		if configErr != nil {
			return capabilities.DictationStream{Status: capabilities.StatusUnknown, Reason: configErr.Error()}
		}
		if cfg.Mode == stt.ModeOff {
			return capabilities.DictationStream{Status: capabilities.StatusUnavailable, Reason: "Streaming is disabled in Audio Tools settings"}
		}
		start := sttchain.StreamStart{InputFormat: audioformat.CodecPCMS16LE.String(), InputSampleRate: 16000}
		healthyBYOK := make(map[string]struct{})
		for _, state := range states {
			if capabilities.TierForProviderID(state.ID) == commonv1.ProviderTier_PROVIDER_TIER_BYOK && state.Status == capabilities.StatusAvailable && slices.Contains(state.Features, "voice-streaming") {
				healthyBYOK[state.ID] = struct{}{}
			}
		}
		if len(healthyBYOK) > 0 {
			// A stored BYOK route can only count if it is the actual default
			// credential for STT and its specific adapter supports streaming.
			provider, key := h.applyDefaultCredential(ctx, "stt", "", "")
			if _, ok := healthyBYOK[provider]; ok {
				start.BYOKProvider, start.BYOKKey = provider, key
			}
		}
		choice, engineID, err := seg.ObserveRoute(ctx, start, cfg)
		if ctx.Err() != nil {
			return capabilities.DictationStream{Status: capabilities.StatusUnknown, Reason: "Dictation readiness check timed out"}
		}
		id, _ := providercatalog.ProviderIDForEngine(engineID)
		if choice.Tier == sttchain.TierBYOK {
			id = start.BYOKProvider
		}
		if err == nil && choice.Kind != sttchain.StrategyBuffered && choice.Provider != nil {
			return capabilities.DictationStream{Status: capabilities.StatusAvailable, ProviderID: id}
		}
		reading := capabilities.DictationStream{Status: capabilities.StatusUnavailable, ProviderID: id, Reason: "No eligible server dictation stream is ready"}
		if err != nil {
			reading.Reason = err.Error()
		}
		var mismatch *sttchain.StreamCompositionError
		if provider, ok := providercatalog.ByID(id); ok && !errors.As(err, &mismatch) {
			reading.OperatorCommand = provider.OperatorCommand
		}
		return reading
	}
}
