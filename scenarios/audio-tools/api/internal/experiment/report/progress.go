//go:build audio_lab

package report

import (
	"context"
	"fmt"
	"math"
	"strings"

	intcorpus "audio-tools/internal/corpus"
	inteval "audio-tools/internal/eval"
	exprecipe "audio-tools/internal/experiment/recipe"

	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/eval"
	experimentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
)

func newExperimentProgress(total int64, emit func(int, string)) *experimentProgress {
	if total <= 0 || emit == nil {
		return nil
	}
	return &experimentProgress{total: total, emit: emit}
}

func (p *experimentProgress) options(scope string, opts inteval.EvalOptions) inteval.EvalOptions {
	opts.ProgressScope = scope
	opts.Progress = p.step
	return opts
}

func (p *experimentProgress) step(update inteval.EvalProgress) {
	done := p.completed.Add(1)
	if done > p.total {
		done = p.total
	}
	progress := 5 + int(done*85/p.total)
	if progress > 94 {
		progress = 94
	}
	p.emit(progress, experimentProgressMessage(done, p.total, update))
}

func experimentProgressMessage(done, total int64, update inteval.EvalProgress) string {
	scope := strings.TrimSpace(update.Scope)
	if scope == "" {
		scope = "condition default"
	}
	phase := update.Phase
	if phase == "" {
		phase = "eval"
	}
	strategy := update.Strategy
	if strategy == "" {
		strategy = "strategy"
	}
	clip := update.ClipID
	if clip == "" {
		clip = "clip"
	}
	message := fmt.Sprintf("running %d/%d %s %s: strategy %s %d/%d, clip %s %d/%d",
		done, total, scope, phase, strategy, update.StrategyIndex, update.StrategyTotal, clip, update.ClipIndex, update.ClipTotal)
	if update.RepeatTotal > 0 {
		message += fmt.Sprintf(", repeat %d/%d", update.RepeatIndex, update.RepeatTotal)
	}
	return message
}

func experimentWorkUnits(clips []inteval.Clip, augGroups []exprecipe.ConditionGroup, strategies []*evalv1.EvalStrategy, realtimeRepeats int32, speakerConditions []speakerEvalCondition, speakerEnabled bool, thresholdGrids ...[]float64) int64 {
	if len(augGroups) == 0 {
		return saturatingMul(evalWorkUnits(len(clips), strategies, realtimeRepeats, thresholdGrids...), int64(evaluatedSpeakerConditionCount(speakerConditions, speakerEnabled)))
	}
	var total int64
	for _, group := range augGroups {
		units := saturatingMul(evalWorkUnits(len(group.Clips), strategies, realtimeRepeats, thresholdGrids...), int64(evaluatedSpeakerConditionCount(speakerConditions, speakerEnabled)))
		total = saturatingAdd(total, units)
	}
	return total
}

func cellExperimentWorkUnits(clips []inteval.Clip, cells []*experimentv1.EvaluationCell, thresholdGrids ...[]float64) int64 {
	return cellRecipeWorkUnits(len(clips), cells, thresholdGrids...)
}

func providerCellExperimentWorkUnits(clips []inteval.Clip, groups []exprecipe.ConditionGroup, cells []*experimentv1.EvaluationCell, conditions []speakerEvalCondition, speakerEnabled bool, thresholdGrids ...[]float64) int64 {
	if len(groups) == 0 {
		groups = []exprecipe.ConditionGroup{{Clips: clips}}
	}
	if len(conditions) == 0 {
		conditions = []speakerEvalCondition{{}}
	}
	var total int64
	for _, condition := range conditions {
		if condition.Skipped {
			continue
		}
		conditionCells := cells
		if speakerEnabled && (condition.ExtractionEnabled || condition.VerificationEnabled) {
			conditionCells = cellsSupportingSpeakerStages(cells)
		}
		for _, group := range groups {
			total = saturatingAdd(total, cellRecipeWorkUnits(len(group.Clips), conditionCells, thresholdGrids...))
		}
	}
	return total
}

func cellRecipeWorkUnits(clipCount int, cells []*experimentv1.EvaluationCell, thresholdGrids ...[]float64) int64 {
	if clipCount <= 0 || len(cells) == 0 {
		return 0
	}
	var total int64
	thresholdVariants := thresholdVariantCount(thresholdGrids...)
	for _, cell := range cells {
		if cell == nil || cell.GetRepeatCount() < 1 {
			continue
		}
		units := int64(cell.GetRepeatCount())
		if cell.GetReplayLane() == experimentv1.ReplayLane_REPLAY_LANE_REALTIME {
			units++ // deterministic quality pass plus paced latency repeats
		}
		cellUnits := saturatingMul(int64(clipCount), units)
		if isVADBasedStrategy(cell.GetStrategy()) {
			cellUnits = saturatingMul(cellUnits, thresholdVariants)
		}
		total = saturatingAdd(total, cellUnits)
	}
	return total
}

func evaluatedSpeakerConditionCount(conditions []speakerEvalCondition, speakerEnabled bool) int {
	if !speakerEnabled || len(conditions) == 0 {
		return 1
	}
	count := 0
	for _, cond := range conditions {
		if !cond.Skipped {
			count++
		}
	}
	return count
}

func evalWorkUnits(clipCount int, strategies []*evalv1.EvalStrategy, realtimeRepeats int32, thresholdGrids ...[]float64) int64 {
	if clipCount <= 0 {
		return 0
	}
	strategyCount := int64(len(strategies))
	vadStrategyCount := int64(0)
	if strategyCount == 0 {
		strategyCount = 3
		vadStrategyCount = 2 // default strategy trio includes VAD and overlap-agree.
	} else {
		for _, strategy := range strategies {
			if strategy != nil && isVADBasedStrategy(strategy.GetKind()) {
				vadStrategyCount++
			}
		}
	}
	repeats := int64(realtimeRepeats)
	if repeats < 0 {
		repeats = 0
	}
	workPerStrategy := saturatingMul(int64(clipCount), saturatingAdd(1, repeats))
	work := saturatingMul(workPerStrategy, strategyCount)
	extraVariants := thresholdVariantCount(thresholdGrids...) - 1
	if extraVariants > 0 && vadStrategyCount > 0 {
		extra := saturatingMul(saturatingMul(workPerStrategy, vadStrategyCount), extraVariants)
		work = saturatingAdd(work, extra)
	}
	return work
}

func thresholdVariantCount(grids ...[]float64) int64 {
	if len(grids) == 0 || len(grids[0]) == 0 {
		return 1
	}
	return int64(len(grids[0]))
}

func isVADBasedStrategy(strategy string) bool {
	switch strings.ToLower(strings.TrimSpace(strategy)) {
	case "vad_segment", "vad", "overlap_agree", "overlap":
		return true
	default:
		return false
	}
}

func saturatingAdd(a, b int64) int64 {
	if a < 0 || b < 0 || a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

func saturatingMul(a, b int64) int64 {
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

func estimateClipSeconds(corpusSvc *intcorpus.Service) func(context.Context, []string) (int32, error) {
	if corpusSvc == nil {
		return nil
	}
	return func(ctx context.Context, clipIDs []string) (int32, error) {
		var clips []intcorpus.Clip
		var err error
		if len(clipIDs) == 0 {
			clips, err = corpusSvc.ListClips(ctx, intcorpus.ListFilter{})
			if err != nil {
				return 0, err
			}
		} else {
			clips = make([]intcorpus.Clip, 0, len(clipIDs))
			for _, id := range clipIDs {
				clip, err := corpusSvc.GetClip(ctx, id)
				if err != nil {
					return 0, err
				}
				clips = append(clips, clip)
			}
		}
		var totalMs int64
		for _, clip := range clips {
			if clip.DurationMs > 0 {
				totalMs += clip.DurationMs
			}
		}
		if totalMs <= 0 {
			return 0, nil
		}
		return int32((totalMs + 999) / 1000), nil
	}
}

// EstimateClipSeconds exposes the report queue-budget estimator to composition.

func EstimateClipSeconds(corpusSvc *intcorpus.Service) func(context.Context, []string) (int32, error) {
	return estimateClipSeconds(corpusSvc)
}
