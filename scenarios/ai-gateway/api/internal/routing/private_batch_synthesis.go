package routing

import (
	"context"
	"encoding/binary"
	"math"
	"strings"
	"unicode/utf8"
)

const (
	PrivateBatchSynthesisFeature  = "audio-tools.tts.preset"
	PrivateBatchSynthesisVoice    = "af_heart"
	PrivateBatchSynthesisFormat   = "wav"
	PrivateBatchSynthesisRate     = 24_000
	PrivateBatchSynthesisMaxUnits = 5_000
	privateBatchSynthesisMaxBytes = 2 << 20
)

type PrivateBatchSynthesisInput struct {
	Text     string  `json:"text"`
	Voice    string  `json:"voice"`
	Language string  `json:"language"`
	Speed    float64 `json:"speed"`
	Format   string  `json:"format"`
}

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
	SynthesizeBatch(ctx context.Context, operationID string, input PrivateBatchSynthesisInput) (PrivateBatchSynthesisResult, error)
}

// PrivateBatchSynthesisRoute returns complete PCM16 mono WAV at 24 kHz for one
// authorized preset request. LPBS owns durable delivery, replay and settlement.
type PrivateBatchSynthesisRoute struct {
	Provider      string
	Model         string
	MaxCostMicros int64
	Synthesizer   PrivateBatchSpeechSynthesizer
}

func (route PrivateBatchSynthesisRoute) Dispatch(ctx context.Context, scope PrivateBatchSpeechScope, input PrivateBatchSynthesisInput) (PrivateBatchSynthesisResult, error) {
	if !scope.permits(PrivateBatchSynthesisFeature) ||
		input.Voice != PrivateBatchSynthesisVoice || input.Format != PrivateBatchSynthesisFormat ||
		math.IsNaN(input.Speed) || input.Speed < 0.5 || input.Speed > 4 ||
		len(input.Language) > 64 || !utf8.ValidString(input.Language) ||
		len(input.Text) > utf8.UTFMax*PrivateBatchSynthesisMaxUnits || !utf8.ValidString(input.Text) || strings.TrimSpace(input.Text) == "" ||
		route.Synthesizer == nil || !validPrivateBatchID(route.Provider) || !validPrivateBatchID(route.Model) || route.MaxCostMicros <= 0 {
		return PrivateBatchSynthesisResult{}, ErrPrivateBatchSpeechRefused
	}
	units := utf8.RuneCountInString(input.Text)
	if units > PrivateBatchSynthesisMaxUnits {
		return PrivateBatchSynthesisResult{}, ErrPrivateBatchSpeechRefused
	}
	ctx, cancel := context.WithTimeout(ctx, privateBatchSpeechTimeout)
	defer cancel()
	if ctx.Err() != nil {
		return PrivateBatchSynthesisResult{}, ErrPrivateBatchSpeechPending
	}
	result, err := route.Synthesizer.SynthesizeBatch(ctx, scope.OperationID, input)
	if err != nil || ctx.Err() != nil || !validPrivateBatchID(result.ReceiptID) ||
		result.ProcessedUnits != units || result.CostMicros < 0 || result.CostMicros > route.MaxCostMicros ||
		result.Format != input.Format || result.Voice != input.Voice ||
		len(result.Language) > 64 || result.Language == "" || !utf8.ValidString(result.Language) ||
		(input.Language != "" && result.Language != input.Language) || !validPrivateBatchSynthesisWAV(result.Audio) {
		return PrivateBatchSynthesisResult{}, ErrPrivateBatchSpeechPending
	}
	result.Provider, result.Model = route.Provider, route.Model
	return result, nil
}

// The route exchanges a canonical PCM WAV with one format chunk and one data
// chunk. Check both chunk sizes so truncated provider payloads cannot settle.
func validPrivateBatchSynthesisWAV(audio []byte) bool {
	const wavHeaderSize = 44
	if len(audio) < wavHeaderSize+2 || len(audio) > privateBatchSynthesisMaxBytes || len(audio)%2 != 0 {
		return false
	}
	order := binary.LittleEndian
	return string(audio[:4]) == "RIFF" && order.Uint32(audio[4:8]) == uint32(len(audio)-8) &&
		string(audio[8:16]) == "WAVEfmt " && order.Uint32(audio[16:20]) == 16 &&
		order.Uint16(audio[20:22]) == 1 && order.Uint16(audio[22:24]) == 1 &&
		order.Uint32(audio[24:28]) == PrivateBatchSynthesisRate && order.Uint32(audio[28:32]) == 2*PrivateBatchSynthesisRate &&
		order.Uint16(audio[32:34]) == 2 && order.Uint16(audio[34:36]) == 16 &&
		string(audio[36:40]) == "data" && order.Uint32(audio[40:44]) == uint32(len(audio)-wavHeaderSize)
}
