package routing

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	internalrouting "ai-gateway/internal/routing"
)

const (
	batchSynthesisFixtureProvider = "fixture-tts"
	batchSynthesisFixtureModel    = "fixture-preset-tts-v1"
	batchSynthesisUnitsPerMicro   = 100
)

func batchSynthesisFixtureRoute(provider *batchSynthesisFixture) internalrouting.PrivateBatchSynthesisRoute {
	return internalrouting.PrivateBatchSynthesisRoute{
		Provider: batchSynthesisFixtureProvider, Model: batchSynthesisFixtureModel,
		MaxCostMicros: (internalrouting.PrivateBatchSynthesisMaxUnits + batchSynthesisUnitsPerMicro - 1) / batchSynthesisUnitsPerMicro,
		Presets:       []string{internalrouting.PrivateBatchSynthesisVoice},
		Synthesizer:   provider,
	}
}

type batchSynthesisFixture struct {
	dispatchCount atomic.Int64
}

func (fixture *batchSynthesisFixture) SynthesizeBatch(ctx context.Context, operationID string, _ int64, input internalrouting.PrivateBatchSynthesisInput) (internalrouting.PrivateBatchSynthesisResult, error) {
	fixture.dispatchCount.Add(1)
	units := utf8.RuneCountInString(input.Text)
	switch {
	case strings.HasPrefix(input.Text, "partial "):
		units--
	case strings.HasPrefix(input.Text, "failed "):
		return internalrouting.PrivateBatchSynthesisResult{}, errors.New("synthetic synthesis response lost")
	case strings.HasPrefix(input.Text, "cancel "):
		<-ctx.Done()
		return internalrouting.PrivateBatchSynthesisResult{}, ctx.Err()
	}
	audio := batchSynthesisFixtureWAV(input.Text, units, input.Speed)
	if strings.HasPrefix(input.Text, "bad wav ") {
		audio = audio[:len(audio)-2]
	}
	language := input.Language
	if language == "" {
		language = "en"
	}
	receipt := sha256.Sum256([]byte(operationID))
	return internalrouting.PrivateBatchSynthesisResult{
		Audio: audio, Format: input.Format, Voice: input.Voice, Language: language,
		ReceiptID: fmt.Sprintf("fixture-tts-%x", receipt[:16]), ProcessedUnits: units,
		CostMicros: int64((units + batchSynthesisUnitsPerMicro - 1) / batchSynthesisUnitsPerMicro),
	}, nil
}

// Encode a synthetic tone with a standard PCM WAV header for delivery tests.
func batchSynthesisFixtureWAV(text string, units int, speed float64) []byte {
	const rate = internalrouting.PrivateBatchSynthesisRate
	const headerSize = 44
	samples := 1920 + int(float64(units*24)/speed)
	switch text {
	case "maximum preset clip":
		samples = ((2 << 20) - headerSize) / 2
	case "oversize preset clip":
		samples = ((2<<20)-headerSize)/2 + 1
	}
	audio := make([]byte, headerSize+samples*2)
	order := binary.LittleEndian
	copy(audio, "RIFF")
	order.PutUint32(audio[4:8], uint32(len(audio)-8))
	copy(audio[8:], "WAVEfmt ")
	order.PutUint32(audio[16:20], 16)
	order.PutUint16(audio[20:22], 1) // PCM
	order.PutUint16(audio[22:24], 1) // Mono
	order.PutUint32(audio[24:28], rate)
	order.PutUint32(audio[28:32], rate*2)
	order.PutUint16(audio[32:34], 2)
	order.PutUint16(audio[34:36], 16)
	copy(audio[36:], "data")
	order.PutUint32(audio[40:44], uint32(samples*2))
	seed := sha256.Sum256([]byte(text))
	period := 64 + int(seed[0])%32
	for i := range samples {
		value := int16((i%period - period/2) * 64)
		offset := headerSize + i*2
		order.PutUint16(audio[offset:offset+2], uint16(value))
	}
	return audio
}
