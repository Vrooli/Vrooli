package clients

import (
	"context"
	"encoding/binary"
	"errors"
	"maps"
	"math"
	"strings"
	"unicode/utf8"

	"audio-tools/internal/ai/ttschain"
	"audio-tools/internal/audioformat"
	"audio-tools/internal/httpc"
	"audio-tools/internal/tts"
)

const ttsPresetBatchPath = "/api/v1/features/audio-tools.tts.preset/batch"

type TTSClient struct {
	UnavailableClient
	presets tts.AdapterVoiceMap
}

func NewTTSClient(baseURL string) *TTSClient {
	return &TTSClient{UnavailableClient: newUnavailableClient(baseURL)}
}

// NewTTSPresetBatchClient binds declared voice presets to an LPBS deployment
// that has mounted the hosted synthesis feature. Normal bootstrap uses the
// unavailable constructor until that deployment qualifies.
func NewTTSPresetBatchClient(baseURL string, presets tts.AdapterVoiceMap) *TTSClient {
	return &TTSClient{
		UnavailableClient: UnavailableClient{BaseURL: baseURL, Doer: httpc.NoRedirectDoer(0)},
		presets:           maps.Clone(presets),
	}
}

func (c *TTSClient) IsAvailable(context.Context) bool {
	return c != nil && len(c.presets) != 0 && strings.TrimSpace(c.BaseURL) != "" && c.Doer != nil
}

func (c *TTSClient) Synthesize(ctx context.Context, lpbsToken, _ string, req ttschain.Request) (*ttschain.Result, error) {
	if !c.IsAvailable(ctx) {
		return nil, Unimplemented("tts")
	}
	if !req.HostedBatch || req.OperationID == "" || lpbsToken == "" {
		return nil, errors.New("lpbs-tts: an explicit batch, operation ID, and verified account session are required")
	}
	voice := c.presets[req.Voice]
	if voice == "" {
		return nil, ttschain.ErrUnknownCanonicalVoice
	}
	speed := req.Speed
	if speed == 0 {
		speed = 1
	}
	units := utf8.RuneCountInString(req.Text)
	if strings.TrimSpace(req.Text) == "" || units > 5000 || !utf8.ValidString(req.Text) ||
		req.ResponseFormat != "wav" || len(req.VoiceOverrides) != 0 || math.IsNaN(speed) || speed < 0.5 || speed > 4 {
		return nil, errors.New("lpbs-tts: invalid bounded preset synthesis")
	}
	input := struct {
		Text     string  `json:"text"`
		Voice    string  `json:"voice"`
		Language string  `json:"language"`
		Speed    float64 `json:"speed"`
		Format   string  `json:"format"`
	}{Text: req.Text, Voice: voice, Speed: speed, Format: req.ResponseFormat}
	var output struct {
		Audio          []byte `json:"audio"`
		Format         string `json:"format"`
		Voice          string `json:"voice"`
		Model          string `json:"model"`
		Provider       string `json:"provider"`
		ReceiptID      string `json:"receipt_id"`
		ProcessedUnits int    `json:"processed_units"`
	}
	if err := c.batchCall(ctx, ttsPresetBatchPath, lpbsToken, req.OperationID, input, &output, ttschain.ErrInsufficientCredits); err != nil {
		return nil, err
	}
	codec, err := audioformat.Detect(audioformat.CodecUnknown, output.Audio)
	if err != nil || codec != audioformat.CodecWAV || len(output.Audio) <= 44 ||
		uint64(binary.LittleEndian.Uint32(output.Audio[4:8]))+8 != uint64(len(output.Audio)) ||
		output.Format != "wav" || output.Voice != voice || output.ReceiptID == "" ||
		output.Model == "" || output.Provider == "" || output.ProcessedUnits != units {
		return nil, errors.New("lpbs-tts: invalid or incomplete audio delivery")
	}
	if err := c.batchCall(ctx, ttsPresetBatchPath+"/ack", lpbsToken, req.OperationID, map[string]string{"receipt_id": output.ReceiptID}, nil, ttschain.ErrInsufficientCredits); err != nil {
		return nil, err
	}
	return &ttschain.Result{Audio: output.Audio, ContentType: "audio/wav", VoiceUsed: output.Voice, ProviderID: output.Provider, ModelID: output.Model}, nil
}
