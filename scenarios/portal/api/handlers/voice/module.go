package voice

import (
	"context"
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/endpoints"
	audioConnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
	ttsConnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/tts/tts_v1connect"

	"portal/internal/module"
	"portal/internal/integrations/baseurl"
	"portal/internal/integrations/registry"
	"portal/internal/voicesession"
)

const (
	prefix          = voicesession.Path
	StreamPath      = prefix + "/transcribe-stream-v2"
	ownerStreamPath = "/ws/stt/transcribe-stream-v2"
	healthPath      = prefix + "/health"
	transcribePath  = prefix + audioConnect.STTServiceTranscribeProcedure
	configPath      = prefix + audioConnect.STTAdminServiceGetStreamConfigProcedure
	synthesizePath  = prefix + ttsConnect.TTSServiceSynthesizeProcedure
	playbackPath    = prefix + ttsConnect.TTSServiceRecordPlaybackEventProcedure
)

func Module(mode string, auth authn.Config) module.Module {
	probe := registry.ScenarioProbe{Slug: "audio-tools", EnvVar: "AUDIO_TOOLS_API_URL"}
	return voiceModule(mode, auth, func(ctx context.Context) (string, error) {
		base, err := probe.ResolveBaseURL(ctx)
		if err != nil {
			return "", err
		}
		return baseurl.Normalize(base)
	})
}

func voiceModule(mode string, auth authn.Config, resolve func(context.Context) (string, error)) module.Module {
	stream := apihttp.NewFixedWebSocketProxy(func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return resolve(ctx)
	}, ownerStreamPath, apihttp.MatchesWebSocketOrigin)

	return module.Module{
		Name: "voice",
		Mount: func(r *mux.Router) {
			r.Handle(StreamPath, authorize(mode, auth, stream)).Methods(http.MethodGet)
			r.Handle(healthPath, authorize(mode, auth, unaryProxy(resolve, "/health"))).Methods(http.MethodGet)
			r.Handle(transcribePath, authorize(mode, auth, unaryProxy(resolve, audioConnect.STTServiceTranscribeProcedure))).Methods(http.MethodPost)
			r.Handle(configPath, authorize(mode, auth, unaryProxy(resolve, audioConnect.STTAdminServiceGetStreamConfigProcedure))).Methods(http.MethodPost)
			r.Handle(synthesizePath, authorize(mode, auth, unaryProxy(resolve, ttsConnect.TTSServiceSynthesizeProcedure))).Methods(http.MethodPost)
			r.Handle(playbackPath, authorize(mode, auth, unaryProxy(resolve, ttsConnect.TTSServiceRecordPlaybackEventProcedure))).Methods(http.MethodPost)
		},
		Endpoints: Endpoints,
	}
}

func authorize(mode string, auth authn.Config, next http.Handler) http.Handler {
	if voicesession.RequiresAccount(mode) {
		relay := next
		next = authn.Middleware(auth)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			human, err := authn.RequireHuman(r.Context())
			if err != nil {
				http.Error(w, "Voice authentication required", http.StatusUnauthorized)
				return
			}
			if _, err := authn.RequireCapability(r.Context(), "portal:write"); err != nil {
				http.Error(w, "Voice access denied", http.StatusForbidden)
				return
			}
			if !human.ExpiresAt.IsZero() {
				ctx, cancel := context.WithDeadline(r.Context(), human.ExpiresAt)
				defer cancel()
				r = r.WithContext(ctx)
			}
			relay.ServeHTTP(w, r)
		}))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if len(r.Header.Values("Origin")) != 0 && !apihttp.MatchesWebSocketOrigin(r) {
			http.Error(w, "Voice origin denied", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Forward only the wire headers needed for the fixed owner operation. The
// Audio Tools service applies its own defaults and never sees Portal tokens.
func unaryProxy(resolve func(context.Context) (string, error), path string) http.Handler {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			for key := range r.Out.Header {
				switch key {
				case "Content-Type", "Accept", "Accept-Encoding", "Connect-Protocol-Version", "Connect-Timeout-Ms":
				case "X-Audio-Model-Id":
					if path != audioConnect.STTServiceTranscribeProcedure {
						r.Out.Header.Del(key)
					}
				default:
					r.Out.Header.Del(key)
				}
			}
			r.Out.Header.Set("User-Agent", "")
		},
		ModifyResponse: func(response *http.Response) error {
			if response.StatusCode >= http.StatusMultipleChoices && response.StatusCode < http.StatusBadRequest {
				return errors.New("Audio Tools voice endpoint redirected")
			}
			response.Header.Del("Set-Cookie")
			response.Header.Set("Cache-Control", "no-store")
			return nil
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		base, err := resolve(ctx)
		if err != nil {
			http.Error(w, "Audio Tools unavailable", http.StatusServiceUnavailable)
			return
		}
		target, err := url.Parse(base)
		if err != nil {
			http.Error(w, "Audio Tools unavailable", http.StatusServiceUnavailable)
			return
		}
		out := r.Clone(r.Context())
		out.URL = &url.URL{Scheme: target.Scheme, Host: target.Host, Path: strings.TrimRight(target.Path, "/") + path}
		out.Host = target.Host
		proxy.ServeHTTP(w, out)
	})
}

func browserUnaryEndpoint(id, path, summary, request, response string) module.EndpointDescriptor {
	return module.EndpointDescriptor{
		ID: id, Path: path, Method: http.MethodPost, Summary: summary, Category: "voice",
		RESTException: &module.RESTException{
			Reason: endpoints.RESTReasonBrowserSurface,
			Note:   "The Portal voice ingress applies its deployment policy and relays this fixed Audio Tools Connect procedure.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{ProtoFullName: request, Transport: "json", Conformance: "protojson"},
				Response: module.RESTPayload{ProtoFullName: response, Transport: "json", Conformance: "protojson"},
				Error:    module.RESTPayload{Transport: "json", Conformance: "none"},
			},
		},
	}
}

var Endpoints = []module.EndpointDescriptor{
	{
		ID: "voice.health", Path: healthPath, Method: http.MethodGet, Summary: "Check the Audio Tools owner for Portal voice", Category: "voice",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonOpsProbe,
			Note:   "Relay the Audio Tools HTTP health status used by the Portal composer.",
		},
	},
	browserUnaryEndpoint("voice.transcribe", transcribePath, "Transcribe a Portal recording through Audio Tools",
		"vrooli.audio_tools.v1.stt.TranscribeRequest", "vrooli.audio_tools.v1.stt.TranscribeResponse"),
	browserUnaryEndpoint("voice.stream_config", configPath, "Read Audio Tools stream configuration",
		"vrooli.audio_tools.v1.stt.GetStreamConfigRequest", "vrooli.audio_tools.v1.stt.GetStreamConfigResponse"),
	browserUnaryEndpoint("voice.synthesize", synthesizePath, "Synthesize Portal speech through Audio Tools",
		"vrooli.audio_tools.v1.tts.SynthesizeRequest", "vrooli.audio_tools.v1.tts.SynthesizeResponse"),
	browserUnaryEndpoint("voice.record_playback", playbackPath, "Record Portal speech playback through Audio Tools",
		"vrooli.audio_tools.v1.tts.RecordPlaybackEventRequest", "vrooli.audio_tools.v1.tts.RecordPlaybackEventResponse"),
	{
		ID: "voice.transcribe_stream", Path: StreamPath, Method: http.MethodGet,
		Summary: "Relay browser dictation to Audio Tools", Category: "voice",
		RESTException: &module.RESTException{
			Reason: endpoints.RESTReasonStreamUpgrade,
			Note:   "Browser WebSocket upgrade carries the Audio Tools protobuf v2 request and event envelopes.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{ProtoFullName: "vrooli.audio_tools.v1.stt.TranscribeStreamRequest", Transport: "websocket_binary", Conformance: "proto_binary"},
				Response: module.RESTPayload{ProtoFullName: "vrooli.audio_tools.v1.stt.TranscribeStreamEvent", Transport: "websocket_binary", Conformance: "proto_binary"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.audio_tools.v1.stt.TranscribeStreamEvent", Transport: "websocket_binary", Conformance: "proto_binary"},
			},
		},
	},
}
