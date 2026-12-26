// Package hosted exposes explicit controls for LPBS-backed speech operations.
package hosted

import (
	"context"
	"errors"

	"audio-tools/internal/byok/envelope"
	"audio-tools/internal/modulekit"
	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/lpbsbatch"
	hostedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/hosted"
	hostedconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/hosted/hosted_v1connect"
)

type Canceler interface {
	CancelBatch(ctx context.Context, feature, token, operation string) error
}

type Options struct {
	TranscriptionAvailable bool
	PresetVoiceIDs         []string
}

type OptionsReader func(context.Context) (Options, error)

type handler struct {
	canceler Canceler
	options  OptionsReader
}

func (h handler) GetOptions(ctx context.Context, req *connect.Request[hostedv1.GetOptionsRequest]) (*connect.Response[hostedv1.GetOptionsResponse], error) {
	if _, _, err := envelope.HostedSessionIdentity(ctx, req.Header()); err != nil {
		return nil, err
	}
	options := Options{}
	if h.options != nil {
		var err error
		options, err = h.options(ctx)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, envelope.ErrHostedBatchUnavailable)
		}
	}
	response := connect.NewResponse(&hostedv1.GetOptionsResponse{
		TranscriptionAvailable: options.TranscriptionAvailable,
		PresetVoiceIds:         options.PresetVoiceIDs,
	})
	response.Header().Set("Cache-Control", "no-store")
	return response, nil
}

func (h handler) CancelBatch(ctx context.Context, req *connect.Request[hostedv1.CancelBatchRequest]) (*connect.Response[hostedv1.CancelBatchResponse], error) {
	var feature string
	switch req.Msg.GetFeature() {
	case hostedv1.HostedSpeechFeature_HOSTED_SPEECH_FEATURE_TRANSCRIPTION:
		feature = lpbsbatch.TranscriptionFeature
	case hostedv1.HostedSpeechFeature_HOSTED_SPEECH_FEATURE_PRESET_SYNTHESIS:
		feature = lpbsbatch.PresetSynthesisFeature
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a hosted speech feature is required"))
	}
	operation := req.Msg.GetOperationId()
	token, _, err := envelope.HostedBatchIdentity(ctx, req.Header(), operation)
	if err != nil {
		return nil, err
	}
	if h.canceler == nil {
		return nil, connect.NewError(connect.CodeUnavailable, envelope.ErrHostedBatchUnavailable)
	}
	if err := h.canceler.CancelBatch(ctx, feature, token, operation); err != nil {
		return nil, envelope.MapHostedBatchError(err, nil)
	}
	return connect.NewResponse(&hostedv1.CancelBatchResponse{}), nil
}

func Module(canceler Canceler, options OptionsReader) modulekit.Module {
	path, service := hostedconnect.NewHostedSpeechServiceHandler(handler{canceler: canceler, options: options})
	return modulekit.Module{
		Name: "hosted",
		Mount: func(router *mux.Router) {
			connectx.RegisterServices(router, connectx.ServiceMount{Path: path, Handler: service})
		},
		Endpoints: Endpoints,
	}
}

var Endpoints = []modulekit.EndpointDescriptor{
	{ID: "hosted.get_options", Path: hostedconnect.HostedSpeechServiceGetOptionsProcedure, Method: "POST", Summary: "List configured hosted speech options for the current session", Category: "speech"},
	{ID: "hosted.cancel_batch", Path: hostedconnect.HostedSpeechServiceCancelBatchProcedure, Method: "POST", Summary: "Cancel an unacknowledged hosted speech operation", Category: "speech"},
}
