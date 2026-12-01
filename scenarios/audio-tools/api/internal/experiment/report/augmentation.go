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
)

func runAugmentationSpeakerConditionReports(ctx context.Context, evalDeps inteval.RunnerDeps, clips []inteval.Clip, augGroups []exprecipe.ConditionGroup, strategies []*evalv1.EvalStrategy, realtimeRepeats, chunkMs, latencyTailSeconds, droppedSpanThresholdWords int32, realtimeConcurrency int, speakerConditions []speakerEvalCondition, speakerEnabled bool, progress *experimentProgress) (inteval.EvalReport, error) {
	opts := inteval.EvalOptions{
		LatencyTailSeconds:        int(latencyTailSeconds),
		DroppedSpanThresholdWords: int(droppedSpanThresholdWords),
		RealtimeConcurrency:       realtimeConcurrency,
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
