//go:build audio_lab

package experiment

import (
	"context"
	"fmt"
	"math"
	"strings"

	"audio-tools/internal/protoint"
	experimentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
)

func (h *connectHandler) estimateExperimentSeconds(ctx context.Context, recipe *experimentv1.ExperimentRecipe, clientOverride int32) (int32, error) {
	if recipe == nil {
		if clientOverride > experimentMaxEstimatedSeconds {
			return 0, experimentDurationLimitError(int64(clientOverride))
		}
		return clientOverride, nil
	}
	durationSeconds, err := h.estimateRecipeSeconds(ctx, recipe)
	if err != nil {
		return 0, err
	}
	if durationSeconds <= 0 {
		if clientOverride > experimentMaxEstimatedSeconds {
			return 0, experimentDurationLimitError(int64(clientOverride))
		}
		return clientOverride, nil
	}
	total := estimateRecipeWorkSeconds(recipe, durationSeconds)
	// The recipe-derived duration is authoritative. A caller may reserve more
	// time for a known external setup cost, but it may not shrink the derived
	// budget and turn a long run into a misleadingly short one.
	if clientOverride > 0 && int64(clientOverride) > total {
		total = int64(clientOverride)
	}
	if total > int64(experimentMaxEstimatedSeconds) {
		return 0, experimentDurationLimitError(total)
	}
	return protoint.FromInt64(total), nil
}

func (h *connectHandler) estimateRecipeSeconds(ctx context.Context, recipe *experimentv1.ExperimentRecipe) (int32, error) {
	durationSeconds := estimatedRecipeDurationSeconds(recipe)
	if durationSeconds > 0 || h.deps.EstimateClipSeconds == nil {
		return durationSeconds, nil
	}
	return h.deps.EstimateClipSeconds(ctx, recipe.GetClipIds())
}

func estimateRecipeWorkSeconds(recipe *experimentv1.ExperimentRecipe, durationSeconds int32) int64 {
	conditions := estimatedConditionCount(recipe)
	vadThresholdVariants := estimatedVADThresholdVariantCount(recipe)
	// Cells are independent provider/strategy/lane work units. Their
	// repeat_count must contribute to admission cost; counting only the number
	// of cells would let a repeated real-time recipe understate its duration.
	var total int64
	if cells := recipe.GetCells(); len(cells) > 0 {
		for _, cell := range cells {
			cellSeconds := estimateCellWorkSeconds(cell, durationSeconds, conditions)
			if isVADBasedStrategy(cell.GetStrategy()) {
				cellSeconds = saturatedMul(cellSeconds, vadThresholdVariants)
			}
			total = saturatedAdd(total, cellSeconds)
		}
	} else {
		total = estimateLegacyRecipeWorkSeconds(recipe, durationSeconds, conditions, vadThresholdVariants)
	}
	if total < 1 {
		total = 1
	}
	return total
}

func estimateCellWorkSeconds(cell *experimentv1.EvaluationCell, durationSeconds int32, conditions int64) int64 {
	repeats := cell.GetRepeatCount()
	if repeats < 1 {
		repeats = 1
	}
	if cell.GetReplayLane() != experimentv1.ReplayLane_REPLAY_LANE_REALTIME {
		return saturatedMul(saturatedMul(int64(durationSeconds), int64(repeats)), conditions)
	}
	// Realtime cells reserve a separate unpaced quality pass before latency repeats.
	qualitySeconds := int64(durationSeconds) / 4
	if qualitySeconds < 1 {
		qualitySeconds = 1
	}
	// Native passthrough quality is itself paced at 1x. It cannot use the
	// unpaced batch-quality assumption above, so reserve one full audio pass
	// before adding the requested real-time repeats.
	if strings.EqualFold(strings.TrimSpace(cell.GetStrategy()), "passthrough") {
		qualitySeconds = int64(durationSeconds)
	}
	return saturatedMul(saturatedAdd(saturatedMul(int64(durationSeconds), int64(repeats)), qualitySeconds), conditions)
}

func estimateLegacyRecipeWorkSeconds(recipe *experimentv1.ExperimentRecipe, durationSeconds int32, conditions, vadThresholdVariants int64) int64 {
	strategies := estimatedLegacyStrategyRuns(recipe, vadThresholdVariants)
	repeats := int64(recipe.GetRealtimeRepeats()) + 1
	if repeats < 1 {
		repeats = 1
	}
	return saturatedMul(saturatedMul(saturatedMul(int64(durationSeconds), strategies), repeats), conditions)
}

func estimatedLegacyStrategyRuns(recipe *experimentv1.ExperimentRecipe, vadThresholdVariants int64) int64 {
	if vadThresholdVariants < 1 {
		vadThresholdVariants = 1
	}
	strategies := recipe.GetStrategies()
	if len(strategies) == 0 {
		// The default legacy matrix is batch, VAD, and overlap-agree.
		return saturatedAdd(3, saturatedMul(2, vadThresholdVariants-1))
	}
	runs := int64(len(strategies))
	extraVariants := vadThresholdVariants - 1
	if extraVariants <= 0 {
		return runs
	}
	var vadStrategies int64
	for _, strategy := range strategies {
		if strategy != nil && isVADBasedStrategy(strategy.GetKind()) {
			vadStrategies = saturatedAdd(vadStrategies, 1)
		}
	}
	return saturatedAdd(runs, saturatedMul(vadStrategies, extraVariants))
}

func estimatedVADThresholdVariantCount(recipe *experimentv1.ExperimentRecipe) int64 {
	variants := int64(len(recipe.GetVadProbabilityThresholds()))
	if variants < 1 {
		return 1
	}
	return variants
}

func isVADBasedStrategy(strategy string) bool {
	switch strings.ToLower(strings.TrimSpace(strategy)) {
	case "vad_segment", "vad", "overlap_agree", "overlap":
		return true
	default:
		return false
	}
}

func experimentDurationLimitError(seconds int64) error {
	return fmt.Errorf("estimated experiment duration %ds exceeds the %ds qualification ceiling; split the matrix into explicit provider cells", seconds, experimentMaxEstimatedSeconds)
}

func estimatedRecipeDurationSeconds(recipe *experimentv1.ExperimentRecipe) int32 {
	if recipe.GetRealizedDurationMs() > 0 {
		return protoint.FromInt64((recipe.GetRealizedDurationMs() + 999) / 1000)
	}
	longForm := recipe.GetLongForm()
	if longForm == nil {
		return 0
	}
	if sweep := longForm.GetSweepDurationsSeconds(); len(sweep) > 0 {
		var total int32
		for _, seconds := range sweep {
			if seconds > 0 {
				total += seconds
			}
		}
		return total
	}
	if longForm.GetEnabled() && longForm.GetTargetDurationSeconds() > 0 {
		return longForm.GetTargetDurationSeconds()
	}
	return 0
}

func estimatedConditionCount(recipe *experimentv1.ExperimentRecipe) int64 {
	count := int64(1)
	if realized := len(recipe.GetRealizedAugmentationConditions()); realized > 0 {
		count = saturatedMul(count, int64(realized))
	} else {
		count = saturatedMul(count, augmentationConditionCount(recipe.GetAugmentation()))
	}
	if realized := len(recipe.GetRealizedSpeakerConditions()); realized > 0 {
		count = saturatedMul(count, int64(realized))
	} else {
		count = saturatedMul(count, speakerConditionCount(recipe.GetSpeaker()))
	}
	if count < 1 {
		return 1
	}
	return count
}

func augmentationConditionCount(augmentation *experimentv1.AugmentationRecipe) int64 {
	if augmentation == nil {
		return 1
	}

	// ApplyAugmentation always materializes clean clips. Gain-only, noise, and
	// competing-voice variants are sibling condition groups; only each group's
	// own dimensions form a product. Noise/SNR/gain crosses are opt-in.
	count := int64(1)
	gains := int64(len(augmentation.GetInputGainDb()))
	count = saturatedAdd(count, gains)
	noise := int64(len(augmentation.GetNoiseTypes()))
	voices := int64(len(augmentation.GetCompetingVoiceIds()))
	snr := int64(len(augmentation.GetSnrDb()))
	if snr == 0 {
		snr = 1 // ApplyAugmentation defaults to one 12 dB SNR condition.
	}
	noiseConditions := saturatedMul(noise, snr)
	count = saturatedAdd(count, noiseConditions)
	if augmentation.GetCrossNoiseWithInputGain() {
		count = saturatedAdd(count, saturatedMul(noiseConditions, gains))
	}
	count = saturatedAdd(count, saturatedMul(voices, snr))
	return count
}

func speakerConditionCount(speaker *experimentv1.SpeakerExperimentRecipe) int64 {
	if speaker != nil && speaker.GetAblationEnabled() {
		return 4
	}
	return 1
}

func saturatedAdd(a, b int64) int64 {
	if a < 0 || b < 0 || a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

func saturatedMul(a, b int64) int64 {
	if a < 0 || b < 0 {
		return math.MaxInt64
	}
	if a == 0 || b == 0 {
		return 0
	}
	if a > math.MaxInt64/b {
		return math.MaxInt64
	}
	return a * b
}
