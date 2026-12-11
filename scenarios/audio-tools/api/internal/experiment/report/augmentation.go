//go:build audio_lab

package report

import (
	"context"
	"fmt"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/audioformat"
	inteval "audio-tools/internal/eval"
	exprecipe "audio-tools/internal/experiment/recipe"
	inttts "audio-tools/internal/tts"

	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/eval"
	experimentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
)

func runAugmentationSpeakerConditionReports(ctx context.Context, evalDeps inteval.RunnerDeps, clips []inteval.Clip, augGroups []exprecipe.ConditionGroup, strategies []*evalv1.EvalStrategy, realtimeRepeats, chunkMs, latencyTailSeconds, droppedSpanThresholdWords int32, realtimeConcurrency int, denoiseEnabled bool, vadProbabilityThresholds []float64, speakerConditions []speakerEvalCondition, speakerEnabled bool, progress *experimentProgress) (inteval.EvalReport, error) {
	opts := inteval.EvalOptions{
		LatencyTailSeconds:        int(latencyTailSeconds),
		DroppedSpanThresholdWords: int(droppedSpanThresholdWords),
		RealtimeConcurrency:       realtimeConcurrency,
		DenoiseEnabled:            denoiseEnabled,
		VADProbabilityThresholds:  vadProbabilityThresholds,
	}
	if len(augGroups) == 0 {
		return runSpeakerConditionReportsWithOptions(ctx, evalDeps, clips, strategies, realtimeRepeats, chunkMs, opts, speakerConditions, "", progress)
	}
	reports := make([]inteval.EvalReport, 0, len(augGroups))
	for _, group := range augGroups {
		var report inteval.EvalReport
		var err error
		scope := "augmentation " + group.ID
		if speakerEnabled {
			report, err = runSpeakerConditionReportsWithOptions(ctx, evalDeps, group.Clips, strategies, realtimeRepeats, chunkMs, opts, speakerConditions, scope, progress)
		} else {
			groupOpts := opts
			if progress != nil {
				groupOpts = progress.options(scope, groupOpts)
			}
			report, err = inteval.RunReportForClipsWithOptions(ctx, evalDeps, group.Clips, strategies, realtimeRepeats, chunkMs, groupOpts)
		}
		if err != nil {
			return inteval.EvalReport{}, err
		}
		for i := range report.PerStrategy {
			row := &report.PerStrategy[i]
			row.ConditionGroup = group.ID
			if row.BaseStrategy == "" {
				row.BaseStrategy = row.Strategy
			}
			row.Strategy = sttchain.StrategyKind(fmt.Sprintf("%s/%s", row.Strategy, group.ID))
			if row.Label == "" {
				row.Label = string(row.Strategy)
			} else {
				row.Label = fmt.Sprintf("%s / %s", row.Label, group.ID)
			}
		}
		reports = append(reports, report)
	}
	combined := inteval.CombineReports(reports...)
	if len(combined.PerStrategy) == 0 {
		return inteval.EvalReport{}, fmt.Errorf("all augmentation experiment conditions were skipped")
	}
	return combined, nil
}

// runProviderCellConditionReports applies the same materialized noise and
// speaker conditions as the legacy runner while keeping provider and strategy
// selection explicit for every replay. Condition materialization is shared;
// only the executor differs.
func runProviderCellConditionReports(ctx context.Context, deps inteval.RunnerDeps, clips []inteval.Clip, augGroups []exprecipe.ConditionGroup, cells []*experimentv1.EvaluationCell, chunkMs int32, opts inteval.EvalOptions, speakerConditions []speakerEvalCondition, progress *experimentProgress) (inteval.EvalReport, error) {
	groups := augGroups
	if len(groups) == 0 {
		groups = []exprecipe.ConditionGroup{{ID: "", Clips: clips}}
	}
	if len(speakerConditions) == 0 {
		speakerConditions = []speakerEvalCondition{{ID: "speaker_off", Note: "speaker extraction and verification disabled"}}
	}
	reports := make([]inteval.EvalReport, 0, len(groups)*len(speakerConditions))
	for _, group := range groups {
		for _, condition := range speakerConditions {
			if condition.Skipped {
				reports = append(reports, inteval.EvalReport{Warnings: []inteval.ReportWarning{speakerConditionSkippedWarning(condition)}})
				continue
			}
			conditionCells := cells
			if condition.ExtractionEnabled || condition.VerificationEnabled {
				conditionCells = cellsSupportingSpeakerStages(cells)
				for _, cell := range cells {
					if cell == nil || !cellUsesBatchPath(cell) {
						continue
					}
					reports = append(reports, inteval.EvalReport{Warnings: []inteval.ReportWarning{speakerStagesBypassedWarning(cell, condition, group.ID)}})
				}
				if len(conditionCells) == 0 {
					continue
				}
			}
			scope := "provider cell"
			if group.ID != "" {
				scope = "augmentation " + group.ID
			}
			if condition.ID != "" {
				scope = conditionScope(scope, "speaker "+condition.ID)
			}
			cellOpts := opts
			if progress != nil {
				cellOpts = progress.options(scope, cellOpts)
			}
			conditionDeps := speakerConditionRunnerDeps(deps, condition)
			report, err := inteval.RunReportForCells(ctx, conditionDeps, group.Clips, conditionCells, chunkMs, cellOpts)
			if err != nil {
				return inteval.EvalReport{}, err
			}
			for i := range report.PerStrategy {
				row := &report.PerStrategy[i]
				if row.BaseStrategy == "" {
					row.BaseStrategy = row.Strategy
				}
				row.ExtractionEnabled = condition.ExtractionEnabled
				row.VerificationEnabled = condition.VerificationEnabled
				row.ConditionGroup = group.ID
				if group.ID != "" {
					row.Strategy = sttchain.StrategyKind(fmt.Sprintf("%s/%s", row.Strategy, group.ID))
					row.Label = fmt.Sprintf("%s / %s", row.Label, group.ID)
				}
				if condition.ID != "" {
					row.Strategy = sttchain.StrategyKind(fmt.Sprintf("%s/%s", row.Strategy, condition.ID))
					row.Label = fmt.Sprintf("%s / %s", row.Label, condition.ID)
				}
			}
			reports = append(reports, report)
		}
	}
	combined := inteval.CombineReports(reports...)
	combined.PromotionVerdicts = inteval.PromotionVerdicts(combined)
	if len(combined.PerStrategy) == 0 {
		return combined, fmt.Errorf("all provider-cell experiment conditions were skipped")
	}
	return combined, nil
}

func cellsSupportingSpeakerStages(cells []*experimentv1.EvaluationCell) []*experimentv1.EvaluationCell {
	supported := make([]*experimentv1.EvaluationCell, 0, len(cells))
	for _, cell := range cells {
		if cell != nil && !cellUsesBatchPath(cell) {
			supported = append(supported, cell)
		}
	}
	return supported
}

func cellUsesBatchPath(cell *experimentv1.EvaluationCell) bool {
	switch cell.GetStrategy() {
	case "batch", "buffered", "buffered_fallback":
		return true
	default:
		return false
	}
}

func speakerStagesBypassedWarning(cell *experimentv1.EvaluationCell, condition speakerEvalCondition, groupID string) inteval.ReportWarning {
	cellLabel := cell.GetLabel()
	if cellLabel == "" {
		cellLabel = cell.GetEngineId() + ":" + cell.GetStrategy()
	}
	if groupID != "" {
		cellLabel += " (condition " + groupID + ")"
	}
	return inteval.ReportWarning{
		Code:     "speaker_stages_bypassed",
		Severity: "warning",
		Message:  fmt.Sprintf("%s: %s skipped for provider cell %s because its batch transcription path bypasses speaker extraction and verification", condition.ID, cellLabel, cell.GetStrategy()),
	}
}

func conditionScope(prefix, scope string) string {
	if prefix == "" {
		return scope
	}
	if scope == "" {
		return prefix
	}
	return prefix + " / " + scope
}

func synthesizeCanonicalVoice(ttsSvc *inttts.Service, audioEngine *audioformat.Engine) func(context.Context, string, string) ([]byte, error) {
	return func(ctx context.Context, voice string, text string) ([]byte, error) {
		if ttsSvc == nil || audioEngine == nil {
			return nil, fmt.Errorf("TTS synthesis is not configured")
		}
		out, err := ttsSvc.Synthesize(ctx, inttts.SynthesizeInput{
			Input:          text,
			Voice:          voice,
			ResponseFormat: string(audioformat.OutputWAV),
			Speed:          1,
		})
		if err != nil {
			return nil, err
		}
		codec, err := audioformat.Detect(audioformat.CodecUnknown, out.Audio)
		if err != nil {
			return nil, err
		}
		pcm, err := audioEngine.Normalize(ctx, codec, out.Audio)
		if err != nil {
			return nil, err
		}
		return pcm, nil
	}
}

func countSkippedConditions(conditions []exprecipe.Condition) int {
	var n int
	for _, c := range conditions {
		if c.Skipped {
			n++
		}
	}
	return n
}
