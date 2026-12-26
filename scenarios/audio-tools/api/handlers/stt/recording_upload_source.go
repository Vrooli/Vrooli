package stt

import (
	"context"
	"errors"

	"audio-tools/internal/recordingjobs"
	"audio-tools/internal/recordinguploads"
	sttpipeline "audio-tools/internal/stt/pipeline"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

func validateRecordingSource(inline []byte, uploadID string) error {
	if uploadID == "" {
		if len(inline) == 0 || len(inline) > sttpipeline.MaxAudioSize {
			return connect.NewError(connect.CodeInvalidArgument, errors.New("inline recording must contain audio up to 10 MiB"))
		}
		return nil
	}
	id, err := uuid.Parse(uploadID)
	if len(inline) != 0 || err != nil || id == uuid.Nil || id.String() != uploadID {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("supply a sealed upload UUID and leave inline audio empty"))
	}
	return nil
}

func (h *connectHandler) transcribeStagedRecording(ctx context.Context, work recordingjobs.Work, input *sttv1.TranscribeRequest) ([]byte, string) {
	if h.deps.RecordingUploads == nil || work.Checkpoint == nil {
		return nil, "recording_upload_unavailable"
	}
	var result []byte
	var failure string
	err := h.deps.RecordingUploads.WithJobSource(ctx, work.Owner, work.UploadID, work.ID, func(meta recordinguploads.Metadata, source recordinguploads.Source) error {
		result, failure = h.transcribeCheckpointedSource(ctx, work, input, source, source, meta.TotalBytes)
		return nil
	})
	if err != nil {
		return nil, "recording_upload_unavailable"
	}
	return result, failure
}
