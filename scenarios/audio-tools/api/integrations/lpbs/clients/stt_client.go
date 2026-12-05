package clients

import (
	"context"
	"fmt"
	"strings"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/byok/envelope"
	"audio-tools/internal/httpc"
	"github.com/vrooli/api-core/lpbsbatch"
)

// STTClient forwards explicit batch transcription through the LPBS feature
// door. The regular bootstrap constructor leaves the batch route unavailable.
type STTClient struct {
	UnavailableClient
	batch bool
}

const sttBatchPath = "/api/v1/features/" + lpbsbatch.TranscriptionFeature + "/batch"

func NewSTTClient(baseURL string) *STTClient {
	return &STTClient{UnavailableClient: newUnavailableClient(baseURL)}
}

// NewSTTBatchClient composes a client for an LPBS deployment that explicitly
// mounts the feature's prepared-delivery contract.
func NewSTTBatchClient(baseURL string) *STTClient {
	return &STTClient{
		UnavailableClient: UnavailableClient{BaseURL: baseURL, Doer: httpc.NoRedirectDoer(0)},
		batch:             true,
	}
}

func (c *STTClient) IsAvailable(context.Context) bool {
	return c != nil && c.batch && strings.TrimSpace(c.BaseURL) != "" && c.Doer != nil
}

func (c *STTClient) Transcribe(ctx context.Context, lpbsToken, _ string, req sttchain.Request) (*sttchain.Result, error) {
	if !c.IsAvailable(ctx) {
		return nil, Unimplemented("stt")
	}
	if !req.HostedBatch || req.OperationID == "" || lpbsToken == "" {
		return nil, fmt.Errorf("lpbs-stt: an explicit batch, operation ID, and verified account session are required")
	}
	input := lpbsbatch.TranscriptionInput{
		Audio: req.Audio, Format: req.Format, SampleRateHz: lpbsbatch.TranscriptionRate,
		Language: req.Language, InitialPrompt: req.InitialPrompt,
	}
	units, err := input.Units()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", envelope.ErrHostedBatchInvalid, err)
	}
	var output struct {
		Text             string `json:"text"`
		Language         string `json:"language"`
		Model            string `json:"model"`
		Provider         string `json:"provider"`
		ReceiptID        string `json:"receipt_id"`
		ProcessedSamples int64  `json:"processed_samples"`
	}
	if err := c.batchCall(ctx, sttBatchPath, lpbsToken, req.OperationID, input, &output, sttchain.ErrInsufficientCredits); err != nil {
		return nil, err
	}
	if output.ReceiptID == "" || output.Provider == "" || output.Model == "" || output.ProcessedSamples <= 0 || output.ProcessedSamples > int64(units) {
		return nil, fmt.Errorf("lpbs-stt: invalid batch delivery receipt")
	}
	if err := c.batchCall(ctx, sttBatchPath+"/ack", lpbsToken, req.OperationID, map[string]string{"receipt_id": output.ReceiptID}, nil, sttchain.ErrInsufficientCredits); err != nil {
		return nil, err
	}
	return &sttchain.Result{
		Text: output.Text, DetectedLanguage: output.Language, ProviderID: output.Provider, ModelID: output.Model,
		DurationSeconds: float64(output.ProcessedSamples) / lpbsbatch.TranscriptionRate,
	}, nil
}
