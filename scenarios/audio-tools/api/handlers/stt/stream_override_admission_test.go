package stt

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"audio-tools/internal/byok/envelope"
	"audio-tools/internal/logx"
	sttpkg "audio-tools/internal/stt"
	"audio-tools/internal/stt/chain"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
	"audio-tools/testsupport/stt/segmenter/testaudio"
	"audio-tools/internal/stt/session"

	"audio-tools/internal/catalog"
	"connectrpc.com/connect"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	sttconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
	"google.golang.org/protobuf/proto"
)

func TestStreamOverrideAdmissionTransports(t *testing.T) {
	for _, transport := range []string{"connect", "websocket"} {
		t.Run(transport, func(t *testing.T) {
			for _, mode := range []string{"ready-shifted-engine", "unavailable", "same-engine-incompatible", "explicit-disabled"} {
				t.Run(mode, func(t *testing.T) {
					whisper := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
					whisper.TranscribeFn = func(_ context.Context, req sttchain.Request) (*sttchain.Result, error) {
						if req.BYOKKey != "" || req.BYOKProvider != "" {
							t.Error("explicit local processing must not receive BYOK credentials")
						}
						return &sttchain.Result{Text: "whisper override", ProviderID: "whisper-local", ModelID: "whisper-small", Tier: sttchain.TierLocal}, nil
					}
					var remoteCalls atomic.Int32
					remote := sttchain.NewBYOKProvider(map[string]sttchain.BYOKAdapter{"openai": &sttmocks.FakeBYOK{
						IDStr: "openai", Available: true,
						TranscribeFn: func(context.Context, string, sttchain.Request) (*sttchain.Result, error) {
							remoteCalls.Add(1)
							return &sttchain.Result{Text: "unexpected remote processing"}, nil
						},
					}})
					alternate := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Stream: true})
					locals := map[string]sttchain.Provider{"sherpa-streaming": alternate}
					if mode != "unavailable" {
						locals["whisper-local"] = whisper
					}
					cfg := staticStreamConfig{raw: `{"engine_id":"sherpa-streaming","strategy_preference":"passthrough"}`}
					if mode == "same-engine-incompatible" {
						cfg.raw = `{"engine_id":"whisper-local","strategy_preference":"passthrough"}`
					} else if mode == "explicit-disabled" {
						cfg.raw = `{"streaming_mode":"off","engine_id":"sherpa-streaming","strategy_preference":"passthrough"}`
					}
					chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, LocalEngines: locals, EnableBYOK: true, BYOK: remote})
					registry := catalog.DefaultEngines()
					sessions := session.NewRegistry(0)
					deps := Deps{Chain: chain, Selector: sttpkg.NewSelectorWithRegistry(chain, nil, registry),
						Registry: registry, Sessions: sessions, StreamConfig: cfg, Logger: logx.Std{}, Clock: schedule.System()}
					send, receive := openOverrideTestWire(t, deps, transport, http.Header{
						envelope.HeaderProvider: {"openai"}, envelope.HeaderBYOKKey: {"fixture-key"},
					})
					start := startMsg("engine-override", "same-private-token")
					start.GetStart().Config = &sttv1.StreamConfig{EngineId: "whisper-local"}
					start.GetStart().InputFormat = commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE
					start.GetStart().InputSampleRateHz = 16000
					require.NoError(t, send(start))
					event, err := receive()
					if mode != "ready-shifted-engine" {
						want := connect.CodeFailedPrecondition
						if mode == "unavailable" {
							want = connect.CodeUnavailable
						}
						if transport == "connect" {
							require.Nil(t, event)
							require.Equal(t, want, connect.CodeOf(err))
						} else {
							require.NoError(t, err)
							require.Equal(t, "stream_"+want.String(), event.GetError().GetCode())
							_, err = receive()
							require.Error(t, err)
						}
						ledger, _, err := sessions.Open("engine-override", "same-private-token")
						require.NoError(t, err)
						require.EqualValues(t, -1, ledger.Snapshot().ReceivedSequence)
						require.Zero(t, whisper.CallCount())
						require.Zero(t, remoteCalls.Load())
						return
					}
					require.NoError(t, err)
					require.Equal(t, "accepted", event.GetSessionStatus().GetState())
					audio := testaudio.SpeechTonePauseTone3s()
					chunk := chunkMsg(0, audio)
					chunk.GetAudioChunk().EndSample = int64(len(audio) / 2)
					require.NoError(t, send(chunk))
					require.NoError(t, send(&sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_End{End: &sttv1.StreamEnd{}}}))
					for {
						event, err = receive()
						require.NoError(t, err)
						require.Nil(t, event.GetError())
						if done := event.GetDone(); done != nil {
							require.Equal(t, "completed", done.GetTerminalReason())
							require.Equal(t, "whisper override", done.GetFinalText())
							require.Equal(t, commonv1.ProviderTier_PROVIDER_TIER_LOCAL, done.GetProviderTier())
							require.Equal(t, "whisper-stt", done.GetProviderId())
							require.Equal(t, "whisper-small", done.GetModelId())
							require.EqualValues(t, len(audio)/2, done.GetProcessedEndSample())
							break
						}
					}
					require.Greater(t, whisper.CallCount(), 0)
					require.Zero(t, remoteCalls.Load())
					saved, err := ResolveStreamPipelineConfig(context.Background(), cfg)
					require.NoError(t, err)
					require.Equal(t, "sherpa-streaming", saved.EngineID)
					require.Equal(t, sttpkg.PreferencePassthrough, saved.StrategyPreference)
				})
			}
		})
	}
}

func openOverrideTestWire(t *testing.T, deps Deps, transport string, headers http.Header) (func(*sttv1.TranscribeStreamRequest) error, func() (*sttv1.TranscribeStreamEvent, error)) {
	t.Helper()
	h := NewConnectHandler(deps)
	if transport == "websocket" {
		srv := httptest.NewServer(http.HandlerFunc(h.serveTranscribeStreamWebSocket))
		t.Cleanup(srv.Close)
		conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), headers)
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })
		require.NoError(t, conn.SetReadDeadline(time.Now().Add(20*time.Second)))
		return func(req *sttv1.TranscribeStreamRequest) error {
				bytes, err := proto.Marshal(req)
				if err != nil {
					return err
				}
				return conn.WriteMessage(websocket.BinaryMessage, bytes)
			}, func() (*sttv1.TranscribeStreamEvent, error) {
				_, bytes, err := conn.ReadMessage()
				if err != nil {
					return nil, err
				}
				var event sttv1.TranscribeStreamEvent
				return &event, proto.Unmarshal(bytes, &event)
			}
	}
	path, handler := sttconnect.NewSTTServiceHandler(h)
	router := http.NewServeMux()
	router.Handle(path, handler)
	srv := httptest.NewUnstartedServer(router)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	stream := sttconnect.NewSTTServiceClient(srv.Client(), srv.URL).TranscribeStream(ctx)
	for name, values := range headers {
		for _, value := range values {
			stream.RequestHeader().Add(name, value)
		}
	}
	return stream.Send, stream.Receive
}
