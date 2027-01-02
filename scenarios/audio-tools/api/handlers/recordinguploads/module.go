// Package recordinguploads exposes Audio Tools' local recording stage.
package recordinguploads

import (
	"context"
	"errors"

	"audio-tools/internal/modulekit"
	uploads "audio-tools/internal/recordinguploads"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	sttconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// The transport limit allows Connect's JSON/base64 encoding of a 4 MiB
// chunk. The service independently limits the decoded chunk to 4 MiB.
const maxRequestBytes = 6 << 20

var Endpoints = []modulekit.EndpointDescriptor{
	{ID: "stt.begin_recording_upload", Path: sttconnect.RecordingUploadsServiceBeginRecordingUploadProcedure, Method: "POST", Category: "stt"},
	{ID: "stt.get_recording_upload", Path: sttconnect.RecordingUploadsServiceGetRecordingUploadProcedure, Method: "POST", Category: "stt"},
	{ID: "stt.append_recording_upload_chunk", Path: sttconnect.RecordingUploadsServiceAppendRecordingUploadChunkProcedure, Method: "POST", Category: "stt"},
	{ID: "stt.seal_recording_upload", Path: sttconnect.RecordingUploadsServiceSealRecordingUploadProcedure, Method: "POST", Category: "stt"},
	{ID: "stt.delete_recording_upload", Path: sttconnect.RecordingUploadsServiceDeleteRecordingUploadProcedure, Method: "POST", Category: "stt"},
}

func Module(service *uploads.Service) modulekit.Module {
	path, h := sttconnect.NewRecordingUploadsServiceHandler(handler{service}, connect.WithReadMaxBytes(maxRequestBytes))
	return modulekit.Module{
		Name: "recordinguploads",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: h})
		},
		Endpoints: Endpoints,
	}
}

type handler struct{ service *uploads.Service }

func (h handler) BeginRecordingUpload(ctx context.Context, req *connect.Request[sttv1.BeginRecordingUploadRequest]) (*connect.Response[sttv1.RecordingUpload], error) {
	owner, err := h.owner(ctx, req.Header().Get(uploads.OwnerScopeHeader))
	if err != nil {
		return nil, err
	}
	return uploadResponse(h.service.Begin(ctx, owner, req.Msg.GetRequestKey(), req.Msg.GetTotalBytes(), req.Msg.GetSha256()))
}

func (h handler) GetRecordingUpload(ctx context.Context, req *connect.Request[sttv1.GetRecordingUploadRequest]) (*connect.Response[sttv1.RecordingUpload], error) {
	owner, err := h.owner(ctx, req.Header().Get(uploads.OwnerScopeHeader))
	if err != nil {
		return nil, err
	}
	return uploadResponse(h.service.Get(ctx, owner, req.Msg.GetUploadId()))
}

func (h handler) AppendRecordingUploadChunk(ctx context.Context, req *connect.Request[sttv1.AppendRecordingUploadChunkRequest]) (*connect.Response[sttv1.RecordingUpload], error) {
	owner, err := h.owner(ctx, req.Header().Get(uploads.OwnerScopeHeader))
	if err != nil {
		return nil, err
	}
	return uploadResponse(h.service.Append(ctx, owner, req.Msg.GetUploadId(), req.Msg.GetSequence(), req.Msg.GetData(), req.Msg.GetSha256()))
}

func (h handler) SealRecordingUpload(ctx context.Context, req *connect.Request[sttv1.SealRecordingUploadRequest]) (*connect.Response[sttv1.RecordingUpload], error) {
	owner, err := h.owner(ctx, req.Header().Get(uploads.OwnerScopeHeader))
	if err != nil {
		return nil, err
	}
	return uploadResponse(h.service.Seal(ctx, owner, req.Msg.GetUploadId()))
}

func (h handler) DeleteRecordingUpload(ctx context.Context, req *connect.Request[sttv1.DeleteRecordingUploadRequest]) (*connect.Response[sttv1.DeleteRecordingUploadResponse], error) {
	owner, err := h.owner(ctx, req.Header().Get(uploads.OwnerScopeHeader))
	if err != nil {
		return nil, err
	}
	if err := h.service.Delete(ctx, owner, req.Msg.GetUploadId()); err != nil {
		return nil, uploadError(err)
	}
	return noStore(&sttv1.DeleteRecordingUploadResponse{}), nil
}

func (h handler) owner(ctx context.Context, expectedScope string) (string, error) {
	owner, ok := uploads.OwnerKey(ctx)
	if !ok {
		return "", connect.NewError(connect.CodeUnauthenticated, errors.New("sign in to manage recording uploads"))
	}
	if database.IsTestMode(ctx) {
		return "", connect.NewError(connect.CodeFailedPrecondition, errors.New("recording uploads require an isolated API instance for testing"))
	}
	if h.service == nil {
		return "", connect.NewError(connect.CodeUnavailable, errors.New("recording upload service is not configured"))
	}
	if expectedScope != "" && !uploads.MatchesOwnerScope(expectedScope, h.service.OwnerScope(owner)) {
		return "", connect.NewError(connect.CodePermissionDenied, errors.New("recording owner changed"))
	}
	return owner, nil
}

func uploadResponse(m uploads.Metadata, err error) (*connect.Response[sttv1.RecordingUpload], error) {
	if err != nil {
		return nil, uploadError(err)
	}
	return noStore(&sttv1.RecordingUpload{
		UploadId: m.ID, TotalBytes: m.TotalBytes, ReceivedBytes: m.Received, NextSequence: m.NextSequence,
		Sealed: m.Sealed, Consumed: m.Consumed, ExpiresAt: timestamppb.New(m.ExpiresAt), Sha256: m.SHA256,
	}), nil
}

func noStore[T any](message *T) *connect.Response[T] {
	response := connect.NewResponse(message)
	response.Header().Set("Cache-Control", "no-store")
	return response
}

func uploadError(err error) error {
	switch {
	case errors.Is(err, uploads.ErrInvalid), errors.Is(err, uploads.ErrDigest):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, uploads.ErrConflict):
		return connect.NewError(connect.CodeAlreadyExists, err)
	case errors.Is(err, uploads.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, uploads.ErrSequence), errors.Is(err, uploads.ErrIncomplete), errors.Is(err, uploads.ErrHeldByJob):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, uploads.ErrCapacity):
		return connect.NewError(connect.CodeResourceExhausted, err)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	default:
		return connect.NewError(connect.CodeInternal, errors.New("recording upload storage is unavailable"))
	}
}
