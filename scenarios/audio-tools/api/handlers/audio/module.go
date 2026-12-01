// Package audio hosts the AudioProcessingService Connect-RPC handler.
package audio

import (
	"context"
	"errors"
	"net/http"
	"time"

	intaudio "audio-tools/internal/audio"
	"audio-tools/internal/logx"
	"audio-tools/internal/modulekit"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"

	audioconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/audio/audio_v1connect"
)

type Deps struct {
	Logger logx.Logger
}

// DefaultMaxRequestBytes bounds one transform request before Connect decodes
// it. Audio transforms accept a whole payload in a single unary message, and
// Connect otherwise buffers the entire body: without a ceiling a client can
// exhaust process memory with one upload. 256 MiB covers a ~190 MiB audio file
// after base64 expansion and is generous for the scenario's largest fixture
// (a 112 MiB 61-minute WAV).
const DefaultMaxRequestBytes = 256 << 20

const (
	// Covers a 61-minute mono WAV while bounding compressed expansion.
	DefaultMaxOutputBytes = 128 << 20
	DefaultMaxConcurrent  = 2
	DefaultRequestTimeout = 5 * time.Minute
)

type Limits struct {
	RequestBytes, OutputBytes, Concurrent int
	Timeout                               time.Duration
}

// Module returns the audio domain's contribution to the API.
func Module(logger logx.Logger) modulekit.Module {
	return ModuleWithLimit(logger, DefaultMaxRequestBytes)
}

// ModuleWithLimit keeps the production response and admission limits while
// allowing tests to exercise the request-body ceiling.
func ModuleWithLimit(logger logx.Logger, maxRequestBytes int) modulekit.Module {
	return ModuleWithLimits(logger, Limits{
		RequestBytes: maxRequestBytes, OutputBytes: DefaultMaxOutputBytes,
		Concurrent: DefaultMaxConcurrent, Timeout: DefaultRequestTimeout,
	})
}

// ModuleWithLimits sets the ingress, aggregate audio output, and concurrent
// request limits. Admission covers the entire HTTP request and response.
func ModuleWithLimits(logger logx.Logger, limits Limits) modulekit.Module {
	if logger == nil {
		panic("audio.Module requires logger")
	}
	if limits.RequestBytes <= 0 || limits.OutputBytes <= 0 || limits.Concurrent <= 0 || limits.Timeout <= 0 {
		panic("audio.ModuleWithLimits requires positive limits")
	}
	opts := []connect.HandlerOption{
		connect.WithReadMaxBytes(limits.RequestBytes),
		connect.WithSendMaxBytes(DefaultMaxRequestBytes),
	}
	connectPath, h := audioconnect.NewAudioProcessingServiceHandler(NewConnectHandler(Deps{Logger: logger}), opts...)
	slots := make(chan struct{}, limits.Concurrent)
	writeError := connect.NewErrorWriter(opts...)
	limited := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
			// The shared server's deadlines support long-lived dictation.
			// Keep an upload or slow response from holding a transform slot
			// for the lifetime of that separate traffic class.
			deadline := time.Now().Add(limits.Timeout)
			conn := http.NewResponseController(w)
			_ = conn.SetReadDeadline(deadline)
			_ = conn.SetWriteDeadline(deadline.Add(time.Second))
			ctx, cancel := context.WithDeadline(r.Context(), deadline)
			defer cancel()
			h.ServeHTTP(w, r.WithContext(intaudio.WithOutputLimit(ctx, limits.OutputBytes)))
		default:
			if r.ProtoMajor == 1 {
				w.Header().Set("Connection", "close")
			}
			w.Header().Set("Retry-After", "1")
			_ = writeError.Write(w, r, connect.NewError(connect.CodeResourceExhausted,
				errors.New("audio transforms are busy, retry shortly")))
		}
	})
	return modulekit.Module{
		Name: "audio",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: connectPath, Handler: limited})
		},
		Endpoints: Endpoints,
	}
}

func Schema() string { return "" }

var Endpoints = []modulekit.EndpointDescriptor{
	{ID: "audio.transcode", Path: "/vrooli.audio_tools.v1.audio.AudioProcessingService/Transcode", Method: "POST", Summary: "Transcode audio (Connect-RPC)", Category: "audio"},
	{ID: "audio.trim", Path: "/vrooli.audio_tools.v1.audio.AudioProcessingService/Trim", Method: "POST", Category: "audio"},
	{ID: "audio.merge", Path: "/vrooli.audio_tools.v1.audio.AudioProcessingService/Merge", Method: "POST", Category: "audio"},
	{ID: "audio.split", Path: "/vrooli.audio_tools.v1.audio.AudioProcessingService/Split", Method: "POST", Category: "audio"},
	{ID: "audio.fade", Path: "/vrooli.audio_tools.v1.audio.AudioProcessingService/Fade", Method: "POST", Category: "audio"},
	{ID: "audio.volume", Path: "/vrooli.audio_tools.v1.audio.AudioProcessingService/Volume", Method: "POST", Category: "audio"},
	{ID: "audio.normalize", Path: "/vrooli.audio_tools.v1.audio.AudioProcessingService/Normalize", Method: "POST", Category: "audio"},
	{ID: "audio.extract_metadata", Path: "/vrooli.audio_tools.v1.audio.AudioProcessingService/ExtractMetadata", Method: "POST", Category: "audio"},
}
