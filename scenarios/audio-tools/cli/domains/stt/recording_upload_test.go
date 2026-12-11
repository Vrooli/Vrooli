package stt

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

type fakeUploadClient struct {
	begin  func(*sttv1.BeginRecordingUploadRequest) (*sttv1.RecordingUpload, error)
	append func(*sttv1.AppendRecordingUploadChunkRequest) (*sttv1.RecordingUpload, error)
	seal   func(*sttv1.SealRecordingUploadRequest) (*sttv1.RecordingUpload, error)
}

func (f *fakeUploadClient) BeginRecordingUpload(_ context.Context, req *connect.Request[sttv1.BeginRecordingUploadRequest]) (*connect.Response[sttv1.RecordingUpload], error) {
	msg, err := f.begin(req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(msg), nil
}
func (f *fakeUploadClient) AppendRecordingUploadChunk(_ context.Context, req *connect.Request[sttv1.AppendRecordingUploadChunkRequest]) (*connect.Response[sttv1.RecordingUpload], error) {
	msg, err := f.append(req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(msg), nil
}
func (f *fakeUploadClient) SealRecordingUpload(_ context.Context, req *connect.Request[sttv1.SealRecordingUploadRequest]) (*connect.Response[sttv1.RecordingUpload], error) {
	msg, err := f.seal(req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(msg), nil
}
func (*fakeUploadClient) GetRecordingUpload(context.Context, *connect.Request[sttv1.GetRecordingUploadRequest]) (*connect.Response[sttv1.RecordingUpload], error) {
	panic("unexpected GetRecordingUpload")
}
func (*fakeUploadClient) DeleteRecordingUpload(context.Context, *connect.Request[sttv1.DeleteRecordingUploadRequest]) (*connect.Response[sttv1.DeleteRecordingUploadResponse], error) {
	panic("unexpected DeleteRecordingUpload")
}

func uploadProgress(id string, total int64, digest []byte, received int64, sequence int32, sealed bool) *sttv1.RecordingUpload {
	return &sttv1.RecordingUpload{UploadId: id, TotalBytes: total, Sha256: digest, ReceivedBytes: received, NextSequence: sequence, Sealed: sealed}
}

func TestStageRecordingEmptyFileSealsWithoutChunks(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "empty-*.wav")
	require.NoError(t, err)
	defer file.Close()
	info, err := file.Stat()
	require.NoError(t, err)
	digest := sha256.Sum256(nil)
	sealed := false
	h := &handlers{uploads: &fakeUploadClient{
		begin: func(req *sttv1.BeginRecordingUploadRequest) (*sttv1.RecordingUpload, error) {
			require.Equal(t, "request-key", req.GetRequestKey())
			require.Zero(t, req.GetTotalBytes())
			require.Equal(t, digest[:], req.GetSha256())
			return uploadProgress("upload-1", 0, digest[:], 0, 0, false), nil
		},
		seal: func(req *sttv1.SealRecordingUploadRequest) (*sttv1.RecordingUpload, error) {
			require.Equal(t, "upload-1", req.GetUploadId())
			sealed = true
			return uploadProgress("upload-1", 0, digest[:], 0, 0, true), nil
		},
	}}
	id, err := h.stageRecording(context.Background(), file, info, "request-key")
	require.NoError(t, err)
	require.Equal(t, "upload-1", id)
	require.True(t, sealed)
}

func TestStageRecordingValidatesServerProgressAndReportsResumePoint(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "audio-*.wav")
	require.NoError(t, err)
	_, err = file.Write([]byte("audio"))
	require.NoError(t, err)
	info, err := file.Stat()
	require.NoError(t, err)
	digest := sha256.Sum256([]byte("audio"))
	h := &handlers{uploads: &fakeUploadClient{begin: func(*sttv1.BeginRecordingUploadRequest) (*sttv1.RecordingUpload, error) {
		return uploadProgress("upload-1", 99, digest[:], 0, 0, false), nil
	}}}
	_, err = h.stageRecording(context.Background(), file, info, "resume-key")
	require.ErrorContains(t, err, "inconsistent file metadata or progress")

	h.uploads = &fakeUploadClient{begin: func(*sttv1.BeginRecordingUploadRequest) (*sttv1.RecordingUpload, error) {
		return nil, errors.New("offline")
	}}
	_, err = h.stageRecording(context.Background(), file, info, "resume-key")
	require.ErrorContains(t, err, "begin or resume recording upload with 0/5 bytes acknowledged")
	require.ErrorContains(t, err, "--request-key resume-key")
	file.Close()
}

func TestCheckRecordingProgressRejectsInvalidStateCombinations(t *testing.T) {
	digest := sha256.Sum256([]byte("x"))
	for _, tc := range []struct {
		name  string
		state *sttv1.RecordingUpload
	}{
		{"missing id", uploadProgress("", 1, digest[:], 0, 0, false)},
		{"wrong digest", uploadProgress("id", 1, []byte("bad"), 0, 0, false)},
		{"sequence disagrees with bytes", uploadProgress("id", 1, digest[:], 1, 0, false)},
		{"sealed before complete", uploadProgress("id", 1, digest[:], 0, 0, true)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.ErrorContains(t, checkRecordingProgress(tc.state, "id", 1, digest[:]), "inconsistent file metadata or progress")
		})
	}
}
