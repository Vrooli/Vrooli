package routing

import (
	"context"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/vrooli/api-core/lpbsbatch"
)

const (
	PrivateBatchSynthesisFeature  = lpbsbatch.PresetSynthesisFeature
	PrivateBatchSynthesisVoice    = "af_heart"
	PrivateBatchSynthesisFormat   = lpbsbatch.PresetWAVFormat
	PrivateBatchSynthesisRate     = lpbsbatch.PresetWAVRate
	PrivateBatchSynthesisMaxUnits = lpbsbatch.MaxPresetTextUnits
)

type PrivateBatchSynthesisInput = lpbsbatch.PresetSynthesisInput

type PrivateBatchSynthesisResult struct {
	Audio          []byte `json:"audio"`
	Format         string `json:"format"`
	Voice          string `json:"voice"`
	Language       string `json:"language"`
	Provider       string `json:"provider"`
	Model          string `json:"model"`
	ReceiptID      string `json:"receipt_id"`
	ProcessedUnits int    `json:"processed_units"`
	CostMicros     int64  `json:"cost_micros"`
}

type PrivateBatchSpeechSynthesizer interface {
	SynthesizeBatch(ctx context.Context, operationID string, maxCostMicros int64, input PrivateBatchSynthesisInput) (PrivateBatchSynthesisResult, error)
}

// PrivateBatchSynthesisRoute returns complete PCM16 mono WAV at 24 kHz for one
// authorized preset request. LPBS owns durable delivery, replay and settlement.
type PrivateBatchSynthesisRoute struct {
	Provider      string
	Model         string
	MaxCostMicros int64
	WorkTimeout   time.Duration
	Presets       []string
	Synthesizer   PrivateBatchSpeechSynthesizer
}

// Configured reports whether the route declares a bounded, executable destination.
func (route PrivateBatchSynthesisRoute) Configured() bool {
	if len(route.Presets) == 0 || !validPrivateBatchRoute(route.Synthesizer, route.Provider, route.Model, route.MaxCostMicros) {
		return false
	}
	for _, preset := range route.Presets {
		if !lpbsbatch.ValidPresetID(preset) {
			return false
		}
	}
	return true
}

func (route PrivateBatchSynthesisRoute) Dispatch(ctx context.Context, scope PrivateBatchSpeechScope, input PrivateBatchSynthesisInput) (PrivateBatchSynthesisResult, error) {
	if !scope.permits(PrivateBatchSynthesisFeature) || !route.Configured() || !slices.Contains(route.Presets, input.Voice) {
		return PrivateBatchSynthesisResult{}, ErrPrivateBatchSpeechRefused
	}
	units, err := input.Units()
	if err != nil {
		return PrivateBatchSynthesisResult{}, ErrPrivateBatchSpeechRefused
	}
	ctx, cancel := context.WithTimeout(ctx, batchSpeechWorkTimeout(route.WorkTimeout))
	defer cancel()
	if ctx.Err() != nil {
		return PrivateBatchSynthesisResult{}, ErrPrivateBatchSpeechPending
	}
	maxCostMicros := min(scope.MaxCostMicros, route.MaxCostMicros)
	result, err := route.Synthesizer.SynthesizeBatch(ctx, scope.OperationID, maxCostMicros, input)
	if err != nil || ctx.Err() != nil || !validPrivateBatchID(result.ReceiptID) ||
		result.ProcessedUnits != units || result.CostMicros < 0 || result.CostMicros > maxCostMicros ||
		result.Format != input.Format || result.Voice != input.Voice ||
		len(result.Language) > lpbsbatch.MaxSpeechLanguageBytes || result.Language == "" || !utf8.ValidString(result.Language) ||
		(input.Language != "" && result.Language != input.Language) || !lpbsbatch.ValidPresetWAV(result.Audio) {
		return PrivateBatchSynthesisResult{}, ErrPrivateBatchSpeechPending
	}
	result.Provider, result.Model = route.Provider, route.Model
	return result, nil
}
