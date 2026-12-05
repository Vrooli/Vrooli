package stt

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

// RecordingUploadsService contract limits. The server independently validates
// these sizes. The same buffer is reused for hashing and every upload request.
const (
	recordingChunkBytes = 4 << 20
	maxStagedBytes      = 256 << 20
)

func (h *handlers) stageRecording(ctx context.Context, file *os.File, info os.FileInfo, key string) (string, error) {
	total := info.Size()
	if total > maxStagedBytes {
		return "", fmt.Errorf("recording exceeds the staged upload limit of 256 MiB")
	}
	buffer := make([]byte, recordingChunkBytes)
	hash := sha256.New()
	n, err := io.CopyBuffer(hash, io.NewSectionReader(file, 0, total), buffer)
	if err != nil {
		return "", fmt.Errorf("hash recording: %w", err)
	}
	if n != total {
		return "", errors.New("recording changed while it was being read")
	}
	if err := checkRecordingFile(file, info); err != nil {
		return "", err
	}
	digest := hash.Sum(nil)
	reply, err := h.uploads.BeginRecordingUpload(ctx, connect.NewRequest(&sttv1.BeginRecordingUploadRequest{
		RequestKey: key, TotalBytes: total, Sha256: digest,
	}))
	if err != nil {
		return "", recordingStageError("begin or resume recording upload", key, 0, total, cliapp.WrapAPIError("recording upload", err, nil))
	}
	progress := reply.Msg
	id := progress.GetUploadId()
	if err := checkRecordingProgress(progress, id, total, digest); err != nil {
		return "", err
	}
	if progress.GetSealed() {
		return id, nil
	}

	for progress.GetReceivedBytes() < total {
		offset, sequence := progress.GetReceivedBytes(), progress.GetNextSequence()
		chunk := buffer[:min(recordingChunkBytes, total-offset)]
		if _, err := file.ReadAt(chunk, offset); err != nil {
			return "", recordingStageError("read recording chunk", key, offset, total, err)
		}
		hash := sha256.Sum256(chunk)
		reply, err := h.uploads.AppendRecordingUploadChunk(ctx, connect.NewRequest(&sttv1.AppendRecordingUploadChunkRequest{
			UploadId: id, Sequence: sequence, Data: chunk, Sha256: hash[:],
		}))
		if err != nil {
			return "", recordingStageError("append recording chunk", key, offset, total, cliapp.WrapAPIError("recording upload", err, nil))
		}
		progress = reply.Msg
		if err := checkRecordingProgress(progress, id, total, digest); err != nil {
			return "", err
		}
		if progress.GetReceivedBytes() <= offset {
			return "", fmt.Errorf("recording upload server did not advance past byte %d", offset)
		}
	}
	if err := checkRecordingFile(file, info); err != nil {
		return "", err
	}
	reply, err = h.uploads.SealRecordingUpload(ctx, connect.NewRequest(&sttv1.SealRecordingUploadRequest{UploadId: id}))
	if err != nil {
		return "", recordingStageError("seal recording upload", key, total, total, cliapp.WrapAPIError("recording upload", err, nil))
	}
	if err := checkRecordingProgress(reply.Msg, id, total, digest); err != nil {
		return "", err
	}
	if !reply.Msg.GetSealed() {
		return "", errors.New("recording upload server did not seal the file")
	}
	return id, nil
}

func checkRecordingFile(file *os.File, original os.FileInfo) error {
	current, err := file.Stat()
	if err != nil {
		return fmt.Errorf("inspect recording: %w", err)
	}
	if current.Size() != original.Size() || !current.ModTime().Equal(original.ModTime()) {
		return errors.New("recording changed while it was being read")
	}
	return nil
}

func checkRecordingProgress(upload *sttv1.RecordingUpload, id string, total int64, digest []byte) error {
	next := int64(upload.GetNextSequence())
	count := (total + recordingChunkBytes - 1) / recordingChunkBytes
	received := upload.GetReceivedBytes()
	if id == "" || upload.GetUploadId() != id || upload.GetTotalBytes() != total ||
		!bytes.Equal(upload.GetSha256(), digest) || next < 0 || next > count ||
		received != min(total, next*recordingChunkBytes) ||
		(upload.GetSealed() && received != total) || (upload.GetConsumed() && !upload.GetSealed()) {
		return errors.New("recording upload server returned inconsistent file metadata or progress")
	}
	return nil
}

func recordingStageError(action, key string, received, total int64, err error) error {
	return fmt.Errorf("%s with %d/%d bytes acknowledged. To resume, rerun with the same file and --request-key %s: %w",
		action, received, total, key, err)
}
