package lpbsbatch

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"strings"
	"unicode/utf8"
)

const (
	SpeechApp                   = "audio-tools"
	TranscriptionFeature        = "audio-tools.stt"
	PCM16Format                 = "pcm_s16le"
	TranscriptionRate           = 16_000
	MaxTranscriptionSeconds     = 30
	MaxTranscriptionPCMBytes    = MaxTranscriptionSeconds * TranscriptionRate * 2
	MaxTranscriptionPromptBytes = 4 << 10
	MaxSpeechLanguageBytes      = 64
	PresetWAVFormat             = "wav"
	PresetWAVRate               = 24_000
	MaxPresetTextUnits          = 5_000
	MaxGatewayRequestBytes      = 4*((MaxTranscriptionPCMBytes+2)/3) + (32 << 10)
	MaxLPBSRequestBytes         = MaxGatewayRequestBytes - (2 << 10)
)

type TranscriptionInput struct {
	Audio         []byte `json:"audio"`
	Format        string `json:"format"`
	SampleRateHz  int    `json:"sample_rate_hz"`
	Language      string `json:"language"`
	InitialPrompt string `json:"initial_prompt"`
}

// Units is the number of complete canonical mono PCM16 samples.
func (input TranscriptionInput) Units() (int, error) {
	if input.Format != PCM16Format || input.SampleRateHz != TranscriptionRate ||
		len(input.Audio) == 0 || len(input.Audio) > MaxTranscriptionPCMBytes || len(input.Audio)%2 != 0 ||
		!validLanguage(input.Language) || len(input.InitialPrompt) > MaxTranscriptionPromptBytes || !utf8.ValidString(input.InitialPrompt) {
		return 0, errors.New("invalid canonical PCM transcription window")
	}
	return len(input.Audio) / 2, nil
}

type PresetSynthesisInput struct {
	Text     string  `json:"text"`
	Voice    string  `json:"voice"`
	Language string  `json:"language"`
	Speed    float64 `json:"speed"`
	Format   string  `json:"format"`
}

// Units counts Unicode scalars. The owner independently approves the preset.
func (input PresetSynthesisInput) Units() (int, error) {
	if input.Format != PresetWAVFormat || !ValidPresetID(input.Voice) ||
		math.IsNaN(input.Speed) || input.Speed < 0.5 || input.Speed > 4 ||
		!validLanguage(input.Language) || len(input.Text) > utf8.UTFMax*MaxPresetTextUnits ||
		!utf8.ValidString(input.Text) || strings.TrimSpace(input.Text) == "" {
		return 0, errors.New("invalid preset synthesis request")
	}
	units := utf8.RuneCountInString(input.Text)
	if units > MaxPresetTextUnits {
		return 0, errors.New("preset synthesis text exceeds its unit limit")
	}
	return units, nil
}

func validLanguage(language string) bool {
	return len(language) <= MaxSpeechLanguageBytes && utf8.ValidString(language)
}

func ValidPresetID(preset string) bool {
	return preset != "" && len(preset) <= 128 && strings.TrimSpace(preset) == preset && utf8.ValidString(preset)
}

func DecodeTranscriptionInput(raw []byte) (TranscriptionInput, error) {
	var input TranscriptionInput
	err := decodeSpeechInput(raw, &input)
	return input, err
}

func DecodePresetSynthesisInput(raw []byte) (PresetSynthesisInput, error) {
	var input PresetSynthesisInput
	err := decodeSpeechInput(raw, &input)
	return input, err
}

func decodeSpeechInput(raw []byte, input any) error {
	if len(raw) > MaxLPBSRequestBytes || !utf8.Valid(raw) {
		return errors.New("batch speech request exceeds its wire limit or contains invalid UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(input); err != nil {
		return err
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return errors.New("expected exactly one batch speech request")
	}
	return nil
}

// ValidPresetWAV checks the complete canonical 24 kHz mono PCM16 result.
func ValidPresetWAV(audio []byte) bool {
	const header = 44
	if len(audio) < header+2 || len(audio) > MaxPresetWAVBytes || len(audio)%2 != 0 {
		return false
	}
	order := binary.LittleEndian
	return string(audio[:4]) == "RIFF" && order.Uint32(audio[4:8]) == uint32(len(audio)-8) &&
		string(audio[8:16]) == "WAVEfmt " && order.Uint32(audio[16:20]) == 16 &&
		order.Uint16(audio[20:22]) == 1 && order.Uint16(audio[22:24]) == 1 &&
		order.Uint32(audio[24:28]) == PresetWAVRate && order.Uint32(audio[28:32]) == 2*PresetWAVRate &&
		order.Uint16(audio[32:34]) == 2 && order.Uint16(audio[34:36]) == 16 &&
		string(audio[36:40]) == "data" && order.Uint32(audio[40:44]) == uint32(len(audio)-header)
}
