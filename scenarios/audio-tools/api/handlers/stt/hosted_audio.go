package stt

import (
	"context"
	"errors"
	"fmt"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/byok/envelope"
	"connectrpc.com/connect"
	"github.com/vrooli/api-core/lpbsbatch"
)

// Normalize the submitted window before speaker policy can change its audio.
// The canonical format also lets speaker policy reuse the decoded samples.
func (h *connectHandler) normalizeHostedAudio(ctx context.Context, format audioformat.Codec, audio []byte) ([]byte, error) {
	engine := h.deps.Engine
	if engine == nil {
		engine = audioformat.New()
	}
	pcm, err := engine.NormalizeBounded(ctx, format, audio, lpbsbatch.MaxTranscriptionPCMBytes)
	switch {
	case ctx.Err() != nil:
		return nil, envelope.MapHostedBatchError(ctx.Err(), nil)
	case errors.Is(err, audioformat.ErrPCMOutputLimit):
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("hosted transcription accepts up to %d seconds of audio", lpbsbatch.MaxTranscriptionSeconds))
	case errors.Is(err, audioformat.ErrFfmpegRequired):
		return nil, connect.NewError(connect.CodeFailedPrecondition, audioformat.ErrFfmpegRequired)
	case err != nil || len(pcm) == 0 || len(pcm)%audioformat.CanonicalBytesPerSample != 0:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("could not decode a complete audio recording for hosted transcription"))
	default:
		return pcm, nil
	}
}
