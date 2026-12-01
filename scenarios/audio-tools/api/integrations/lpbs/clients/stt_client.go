package clients

import (
	"context"
	"fmt"
	"strings"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/httpc"
)

// STTClient forwards explicit batch transcription through the LPBS feature
// door. The regular bootstrap constructor leaves the batch route unavailable.
type STTClient struct {
	UnavailableClient
	batch bool
}

const sttBatchPath = "/api/v1/features/audio-tools.stt/batch"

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
	input := struct {
		Audio         []byte `json:"audio"`
		Format        string `json:"format"`
		SampleRateHz  int    `json:"sample_rate_hz"`
		Language      string `json:"language"`
		InitialPrompt string `json:"initial_prompt"`
	}{req.Audio, req.Format, 16000, req.Language, req.InitialPrompt}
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
	if output.ReceiptID == "" || output.Provider == "" || output.Model == "" || output.ProcessedSamples <= 0 || output.ProcessedSamples > int64(len(req.Audio)/2) {
		return nil, fmt.Errorf("lpbs-stt: invalid batch delivery receipt")
	}
	if err := c.batchCall(ctx, sttBatchPath+"/ack", lpbsToken, req.OperationID, map[string]string{"receipt_id": output.ReceiptID}, nil, sttchain.ErrInsufficientCredits); err != nil {
		return nil, err
	}
	return &sttchain.Result{
		Text: output.Text, DetectedLanguage: output.Language, ProviderID: output.Provider, ModelID: output.Model,
		DurationSeconds: float64(output.ProcessedSamples) / 16000,
	}, nil
}
