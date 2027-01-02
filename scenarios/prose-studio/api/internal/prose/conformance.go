package prose

import (
	"context"
	"strings"

	"github.com/vrooli/textmetrics"
)

func conformanceScore(result map[string]any) float64 {
	if result == nil {
		return 0
	}
	verdicts, ok := result["verdicts"].(map[string]map[string]any)
	if !ok || len(verdicts) == 0 {
		if met, ok := result["targets_met"].(bool); ok && met {
			return 1
		}
		return 0
	}
	var met float64
	for _, verdict := range verdicts {
		if value, ok := verdict["met"].(bool); ok && value {
			met++
		}
	}
	return met / float64(len(verdicts))
}

func (s *Service) Conformance(ctx context.Context, styleKey, text string) (map[string]any, error) {
	style, err := s.resolveStyle(ctx, styleKey, map[string]bool{})
	if err != nil {
		return nil, err
	}
	metrics := textmetrics.Analyze(text, style.Lexicon)
	missed := map[string]float64{}
	verdicts := map[string]map[string]any{}
	for key, target := range style.Targets {
		actual, known := targetValue(metrics, key)
		direction := style.targetDirection(key)
		met := known && ((direction == "at_most" && actual <= target) || (direction != "at_most" && actual >= target))
		if !met {
			missed[key] = target
		}
		verdicts[key] = map[string]any{"met": met, "actual": actual, "target": target, "direction": direction, "known": known}
	}
	antiSpans := textmetrics.LexiconSpans(text, style.AntiPatterns)
	return map[string]any{"style": style.Key, "version": style.Version, "targets_met": len(missed) == 0 && len(antiSpans) == 0, "missed": missed, "verdicts": verdicts, "anti_pattern_spans": antiSpans, "preferred_lexicon_spans": metrics.LexiconFlags}, nil
}

func (style Style) targetDirection(key string) string {
	if direction := style.TargetDirections[key]; direction != "" {
		return direction
	}
	return "at_least"
}

func targetValue(metrics textmetrics.Metrics, key string) (float64, bool) {
	switch strings.ToLower(key) {
	case "mattr":
		return metrics.MATTR, true
	case "type_token_ratio":
		return metrics.TypeTokenRatio, true
	case "compression_ratio":
		return metrics.CompressionRatio, true
	case "self_repetition":
		return metrics.SelfRepetition, true
	case "burstiness":
		return metrics.Burstiness, true
	case "flesch_kincaid", "flesch_kincaid_grade", "flesch_kincaid_grade_max":
		return metrics.Readability.FleschKincaid, true
	case "dale_chall":
		return metrics.Readability.DaleChall, true
	case "gunning_fog":
		return metrics.Readability.GunningFog, true
	default:
		return 0, false
	}
}
