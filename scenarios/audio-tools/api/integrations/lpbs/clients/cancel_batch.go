package clients

import (
	"context"
	"net/http"

	"audio-tools/internal/byok/envelope"
	"audio-tools/internal/httpc"
	"github.com/vrooli/api-core/lpbsbatch"
)

// HostedBatchCancellation forwards an explicit operation release to LPBS.
// It is independent of active provider routing so work started before a
// routing preference changes can still be canceled.
type HostedBatchCancellation struct {
	transport          UnavailableClient
	transcription, tts bool
}

func NewHostedBatchCancellation(baseURL string, transcription, tts bool) *HostedBatchCancellation {
	return &HostedBatchCancellation{
		transport:     UnavailableClient{BaseURL: baseURL, Doer: httpc.NoRedirectDoer(0)},
		transcription: transcription,
		tts:           tts,
	}
}

func (c *HostedBatchCancellation) CancelBatch(ctx context.Context, feature, token, operation string) error {
	if c == nil || c.transport.BaseURL == "" || c.transport.Doer == nil {
		return envelope.ErrHostedBatchUnavailable
	}
	if token == "" || operation == "" {
		return envelope.ErrHostedBatchUnauthenticated
	}
	var path string
	switch feature {
	case lpbsbatch.TranscriptionFeature:
		if c.transcription {
			path = sttBatchPath
		}
	case lpbsbatch.PresetSynthesisFeature:
		if c.tts {
			path = ttsPresetBatchPath
		}
	}
	if path == "" {
		return envelope.ErrHostedBatchUnavailable
	}
	return c.transport.batchRequest(ctx, http.MethodDelete, path, token, operation, nil, nil, nil)
}
