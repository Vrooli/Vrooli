//go:build audio_lab

package experiment

import (
	"errors"
	"fmt"
	"math"
	"strings"

	exprecipe "audio-tools/internal/experiment/recipe"

	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/eval"
	experimentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
)

// ErrSpeakerProfileRequired names the policy failure distinct from malformed
// input: callers render it as a failed precondition with enrollment guidance.
var ErrSpeakerProfileRequired = errors.New("speaker experiments require a target_profile_id; enroll a voice profile with `audio-tools stt speaker-enroll --file <clip> --activate true` and list profile ids with `audio-tools stt speaker-status`")

const (
	minSNRDB                    = -80.0
	maxSNRDB                    = 80.0
	maxNoiseGainCrossConditions = 16
)

// ValidateRecipe rejects experiment inputs that would otherwise queue only to
// fail or skip every condition. It belongs to the experiment domain so every
// transport can enforce the same policy before scheduling work.
func ValidateRecipe(recipe *experimentv1.ExperimentRecipe) error {
	if err := validateRecipeLimits(recipe); err != nil {
		return err
	}
	if err := validateStrategies(recipe.GetStrategies()); err != nil {
		return err
	}
	if err := validateCells(recipe); err != nil {
		return err
	}
	if err := validateSpeakerCellCompatibility(recipe); err != nil {
		return err
	}
	if err := validateLongForm(recipe.GetLongForm()); err != nil {
		return err
	}
	if err := validateAugmentation(recipe.GetAugmentation()); err != nil {
		return err
	}
	return validateSpeaker(recipe.GetSpeaker())
}

func validateRecipeLimits(recipe *experimentv1.ExperimentRecipe) error {
	switch recipe.GetReportRetentionMode() {
	case experimentv1.ReportRetentionMode_REPORT_RETENTION_MODE_UNSPECIFIED,
		experimentv1.ReportRetentionMode_REPORT_RETENTION_MODE_PRESERVE_TRANSCRIPTS,
		experimentv1.ReportRetentionMode_REPORT_RETENTION_MODE_METRICS_ONLY:
	default:
		return fmt.Errorf("report_retention_mode %d is not supported", recipe.GetReportRetentionMode())
	}
	if recipe.GetRealtimeRepeats() < 0 {
		return errors.New("realtime_repeats must be non-negative")
	}
	if recipe.GetChunkMs() < 0 {
		return errors.New("chunk_ms must be non-negative")
	}
	if recipe.GetSeed() < 0 {
		return errors.New("seed must be non-negative")
	}
	if recipe.GetDroppedSpanThresholdWords() < 0 {
		return errors.New("dropped_span_threshold_words must be non-negative")
	}
	if recipe.GetLatencyTailSeconds() < 0 {
		return errors.New("latency_tail_seconds must be non-negative")
	}
	seenVADThresholds := make(map[float64]struct{}, len(recipe.GetVadProbabilityThresholds()))
	for i, threshold := range recipe.GetVadProbabilityThresholds() {
		if math.IsNaN(threshold) || math.IsInf(threshold, 0) || threshold < 0 || threshold > 1 {
			return fmt.Errorf("vad_probability_thresholds[%d] must be finite and in [0,1]", i)
		}
		if _, exists := seenVADThresholds[threshold]; exists {
			return fmt.Errorf("vad_probability_thresholds[%d] duplicates threshold %g", i, threshold)
		}
		seenVADThresholds[threshold] = struct{}{}
	}
	return nil
}

func validateStrategies(strategies []*evalv1.EvalStrategy) error {
	for i, strategy := range strategies {
		switch strategy.GetKind() {
		case "", "batch", "vad_segment", "overlap_agree":
		default:
			return fmt.Errorf("strategies[%d].kind %q is not supported", i, strategy.GetKind())
		}
		if strategy.GetOverlapWindowMs() < 0 {
			return fmt.Errorf("strategies[%d].overlap_window_ms must be non-negative", i)
		}
		if strategy.GetOverlapCommitRuns() < 0 {
			return fmt.Errorf("strategies[%d].overlap_commit_runs must be non-negative", i)
		}
		if strategy.GetVadSilenceMs() < 0 {
			return fmt.Errorf("strategies[%d].vad_silence_ms must be non-negative", i)
		}
		if strategy.GetOverlapMaxWindowMs() < 0 {
			return fmt.Errorf("strategies[%d].overlap_max_window_ms must be non-negative", i)
		}
	}
	return nil
}

func validateCells(recipe *experimentv1.ExperimentRecipe) error {
	for i, cell := range recipe.GetCells() {
		if strings.TrimSpace(cell.GetEngineId()) == "" {
			return fmt.Errorf("cells[%d].engine_id is required", i)
		}
		switch cell.GetStrategy() {
		case "batch", "buffered", "buffered_fallback", "vad_segment", "vad", "overlap_agree", "overlap", "passthrough":
		default:
			return fmt.Errorf("cells[%d].strategy %q is not supported", i, cell.GetStrategy())
		}
		switch cell.GetReplayLane() {
		case experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, experimentv1.ReplayLane_REPLAY_LANE_REALTIME, experimentv1.ReplayLane_REPLAY_LANE_PRODUCT_PATH:
		default:
			return fmt.Errorf("cells[%d].replay_lane is required", i)
		}
		if cell.GetRepeatCount() < 1 {
			return fmt.Errorf("cells[%d].repeat_count must be at least 1", i)
		}
		if cell.GetReplayLane() == experimentv1.ReplayLane_REPLAY_LANE_PRODUCT_PATH {
			return fmt.Errorf("cells[%d].replay_lane product_path must run through the browser qualification harness", i)
		}
		if strings.TrimSpace(cell.GetFaultProfile()) != "" {
			return fmt.Errorf("cells[%d].fault_profile requires the dedicated fault harness", i)
		}
		if strings.TrimSpace(cell.GetPolicyProfile()) != "" {
			return fmt.Errorf("cells[%d].policy_profile requires the policy evaluation harness", i)
		}
		if cell.GetWarmStart() {
			return fmt.Errorf("cells[%d].warm_start is not executable yet", i)
		}
		if cell.GetReplayLane() == experimentv1.ReplayLane_REPLAY_LANE_REALTIME && recipe.GetLatencyTailSeconds() > 0 {
			return fmt.Errorf("cells[%d] realtime evidence cannot use latency_tail_seconds", i)
		}
	}
	return nil
}

func validateSpeakerCellCompatibility(recipe *experimentv1.ExperimentRecipe) error {
	speaker := recipe.GetSpeaker()
	if len(recipe.GetCells()) == 0 || (speaker.GetTargetProfileId() == "" && !speaker.GetExtractionEnabled() && !speaker.GetVerificationEnabled() && !speaker.GetAblationEnabled()) {
		return nil
	}
	for i, cell := range recipe.GetCells() {
		switch cell.GetStrategy() {
		case "batch", "buffered", "buffered_fallback":
			return fmt.Errorf("cells[%d].strategy %q bypasses speaker stages; use a streaming strategy for speaker conditions", i, cell.GetStrategy())
		}
	}
	return nil
}

func validateLongForm(longForm *experimentv1.LongFormRecipe) error {
	if longForm != nil {
		if longForm.GetTargetDurationSeconds() < 0 {
			return errors.New("long_form.target_duration_seconds must be non-negative")
		}
		if longForm.GetGapMs() < 0 {
			return errors.New("long_form.gap_ms must be non-negative")
		}
		for i, duration := range longForm.GetSweepDurationsSeconds() {
			if duration < 0 {
				return fmt.Errorf("long_form.sweep_durations_seconds[%d] must be non-negative", i)
			}
		}
	}
	return nil
}

func validateAugmentation(augmentation *experimentv1.AugmentationRecipe) error {
	if augmentation != nil {
		if augmentation.GetCrossNoiseWithInputGain() {
			if len(augmentation.GetNoiseTypes()) == 0 || len(augmentation.GetInputGainDb()) == 0 {
				return errors.New("augmentation.cross_noise_with_input_gain requires noise_types and input_gain_db")
			}
			snrCount := len(augmentation.GetSnrDb())
			if snrCount == 0 {
				snrCount = 1 // ApplyAugmentation defaults to 12 dB.
			}
			crossCount := len(augmentation.GetNoiseTypes())
			if crossCount > maxNoiseGainCrossConditions/len(augmentation.GetInputGainDb()) {
				return fmt.Errorf("augmentation cross-condition expands to more than %d noise/SNR/gain combinations", maxNoiseGainCrossConditions)
			}
			crossCount *= len(augmentation.GetInputGainDb())
			if crossCount > maxNoiseGainCrossConditions/snrCount {
				return fmt.Errorf("augmentation cross-condition expands to more than %d noise/SNR/gain combinations", maxNoiseGainCrossConditions)
			}
		}
		for i, snr := range augmentation.GetSnrDb() {
			if math.IsNaN(snr) || math.IsInf(snr, 0) {
				return fmt.Errorf("augmentation.snr_db[%d] must be a finite number", i)
			}
			if snr < minSNRDB || snr > maxSNRDB {
				return fmt.Errorf("augmentation.snr_db[%d]=%g is out of range (%g..%g dB)", i, snr, minSNRDB, maxSNRDB)
			}
		}
		for i, gainDB := range augmentation.GetInputGainDb() {
			if math.IsNaN(gainDB) || math.IsInf(gainDB, 0) {
				return fmt.Errorf("augmentation.input_gain_db[%d] must be a finite number", i)
			}
			if gainDB < -80 || gainDB > 24 {
				return fmt.Errorf("augmentation.input_gain_db[%d]=%g is out of range (-80..24 dB)", i, gainDB)
			}
		}
		for i, noiseType := range augmentation.GetNoiseTypes() {
			if strings.TrimSpace(noiseType) != "" && !exprecipe.IsKnownNoiseType(noiseType) {
				return fmt.Errorf("augmentation.noise_types[%d] %q is not a supported noise bed; use one of: %s", i, noiseType, strings.Join(exprecipe.KnownNoiseTypes(), ", "))
			}
		}
	}
	return nil
}

func validateSpeaker(speaker *experimentv1.SpeakerExperimentRecipe) error {
	if speaker != nil && (speaker.GetExtractionEnabled() || speaker.GetVerificationEnabled() || speaker.GetAblationEnabled()) && speaker.GetTargetProfileId() == "" {
		return ErrSpeakerProfileRequired
	}
	return nil
}
