package tts_test

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ttsh "audio-tools/handlers/tts"
	"audio-tools/internal/ai/ttschain"
	"audio-tools/internal/audio"
	"audio-tools/internal/byok"
	"audio-tools/internal/byok/envelope"
	"audio-tools/internal/providercatalog"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	ttsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/tts"
)

func TestOpenAIRealtimeBYOKPublicSynthesis(t *testing.T) {
	const key = "realtime-fixture-key"
	pcm := make([]byte, 0, 48000)
	for i := 0; i < 24000; i++ {
		sample := int16(2000 * math.Sin(2*math.Pi*450*float64(i)/24000))
		pcm = binary.LittleEndian.AppendUint16(pcm, uint16(sample))
	}
	for _, tc := range []struct {
		name, contentType, magic   string
		format                     commonv1.ResponseFormat
		speed                      float64
		voice, wantVoice, override string
		rejectVoice, omitKey       bool
	}{
		{name: "native WAV", contentType: "audio/wav", magic: "RIFF", format: commonv1.ResponseFormat_RESPONSE_FORMAT_WAV, speed: 1},
		{name: "four-times paced WAV", contentType: "audio/wav", magic: "RIFF", format: commonv1.ResponseFormat_RESPONSE_FORMAT_WAV, speed: 4},
		{name: "half-speed FLAC", contentType: "audio/flac", magic: "fLaC", format: commonv1.ResponseFormat_RESPONSE_FORMAT_FLAC, speed: 0.5},
		{
			name: "Ogg Opus", contentType: "audio/ogg", magic: "OggS", format: commonv1.ResponseFormat_RESPONSE_FORMAT_OPUS, speed: 1,
			voice: "voice.feminine.neutral", wantVoice: "coral",
		},
		{
			name: "MP3", contentType: "audio/mpeg", magic: "ID3", format: commonv1.ResponseFormat_RESPONSE_FORMAT_MP3, speed: 1,
			voice: "voice.masculine.warm", wantVoice: "cedar",
		},
		{
			name: "shared feminine preset keeps its alias", contentType: "audio/wav", magic: "RIFF", format: commonv1.ResponseFormat_RESPONSE_FORMAT_WAV,
			voice: "voice.feminine.warm", wantVoice: "shimmer",
		},
		{
			name: "shared masculine preset keeps its alias", contentType: "audio/wav", magic: "RIFF", format: commonv1.ResponseFormat_RESPONSE_FORMAT_WAV,
			voice: "voice.masculine.neutral", wantVoice: "echo",
		},
		{
			name: "supported explicit override wins", contentType: "audio/wav", magic: "RIFF", format: commonv1.ResponseFormat_RESPONSE_FORMAT_WAV,
			voice: "voice.feminine.neutral", override: "marin", wantVoice: "marin",
		},
		{
			name: "retired explicit nova is rejected", format: commonv1.ResponseFormat_RESPONSE_FORMAT_WAV,
			voice: "voice.feminine.neutral", override: "nova", rejectVoice: true,
		},
		{
			name: "retired explicit onyx is rejected", format: commonv1.ResponseFormat_RESPONSE_FORMAT_WAV,
			voice: "voice.masculine.warm", override: "onyx", rejectVoice: true,
		},
		{
			name: "preset alone cannot dispatch BYOK", format: commonv1.ResponseFormat_RESPONSE_FORMAT_WAV,
			voice: "voice.feminine.neutral", omitKey: true,
		},
		{name: "incomplete"},
		{name: "disconnect"},
		{name: "cancellation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.speed > 0 && (tc.speed != 1 || tc.format != commonv1.ResponseFormat_RESPONSE_FORMAT_WAV) && !audio.HasFfmpeg() {
				t.Skip("ffmpeg is required for this format or speed")
			}

			dispatched := make(chan struct{})
			disconnected := make(chan struct{})
			var supplierCalls atomic.Int32
			wantVoice := tc.wantVoice
			if wantVoice == "" {
				wantVoice = "alloy"
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				supplierCalls.Add(1)
				assert.Equal(t, "/v1/realtime", r.URL.Path)
				assert.Equal(t, "gpt-realtime-2.1-mini", r.URL.Query().Get("model"))
				assert.Equal(t, "Bearer "+key, r.Header.Get("Authorization"))
				upgrader := websocket.Upgrader{}
				conn, err := upgrader.Upgrade(w, r, nil)
				if !assert.NoError(t, err) {
					return
				}
				defer conn.Close()
				_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
				_ = conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
				write := func(raw string) {
					assert.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(raw)))
				}
				write(`{"type":"session.created","session":{"type":"realtime","model":"gpt-realtime-2.1-mini"}}`)
				var requestJSON struct {
					Type     string
					Response struct {
						Conversation     string
						OutputModalities []string `json:"output_modalities"`
						ToolChoice       string   `json:"tool_choice"`
						MaxOutputTokens  int      `json:"max_output_tokens"`
						Audio            struct {
							Output struct {
								Voice  string
								Format struct {
									Type string
									Rate int
								}
							}
						}
						Input []struct {
							Role    string
							Content []struct{ Type, Text string }
						}
					}
				}
				if !assert.NoError(t, conn.ReadJSON(&requestJSON)) {
					return
				}
				assert.Equal(t, "response.create", requestJSON.Type)
				response := requestJSON.Response
				assert.Equal(t, "none", response.Conversation)
				assert.Equal(t, "none", response.ToolChoice)
				assert.Equal(t, 4096, response.MaxOutputTokens)
				assert.Equal(t, []string{"audio"}, response.OutputModalities)
				assert.Equal(t, wantVoice, response.Audio.Output.Voice)
				assert.Equal(t, "audio/pcm", response.Audio.Output.Format.Type)
				assert.Equal(t, 24000, response.Audio.Output.Format.Rate)
				if assert.Len(t, response.Input, 1) && assert.Len(t, response.Input[0].Content, 1) {
					assert.Equal(t, "user", response.Input[0].Role)
					assert.Equal(t, "input_text", response.Input[0].Content[0].Type)
					assert.Equal(t, "Read “café prêt.”", response.Input[0].Content[0].Text)
				}

				write(fmt.Sprintf(`{"type":"response.created","response":{"id":"resp_tts","status":"in_progress","audio":{"output":{"voice":%q,"format":{"type":"audio/pcm","rate":24000}}}}}`, wantVoice))
				for _, chunk := range [][]byte{pcm[:14000], pcm[14000:]} {
					write(`{"type":"response.output_audio.delta","response_id":"resp_tts","item_id":"item_tts","output_index":0,"content_index":0,"delta":"` + base64.StdEncoding.EncodeToString(chunk) + `"}`)
				}
				if tc.name == "cancellation" {
					close(dispatched)
					_, _, readErr := conn.ReadMessage()
					if assert.Error(t, readErr) {
						if ne, ok := readErr.(interface{ Timeout() bool }); !ok || !ne.Timeout() {
							close(disconnected)
						}
					}
					return
				}
				write(`{"type":"response.output_audio.done","response_id":"resp_tts","item_id":"item_tts"}`)
				switch tc.name {
				case "disconnect":
					return
				case "incomplete":
					write(`{"type":"response.done","response":{"id":"resp_tts","status":"incomplete"}}`)
				default:
					write(`{"type":"response.done","response":{"id":"resp_tts","status":"completed","output":[{"id":"item_tts","type":"message","role":"assistant","content":[{"type":"output_audio"}]}]}}`)
				}
			}))
			defer srv.Close()

			declared, ok := providercatalog.ByID("openai-tts")
			require.True(t, ok)
			require.Equal(t, "tts.openai-speech-v1", declared.BYOKAdapterID, "default remains the existing contract")
			declared.BYOKAdapterID = "tts.openai-realtime-v1"
			require.Equal(t, "nova", declared.VoiceAliases["voice.feminine.neutral"])
			require.Equal(t, "onyx", declared.VoiceAliases["voice.masculine.warm"])
			// The opt-in catalog explicitly chooses these fixture replacements.
			declared.VoiceAliases["voice.feminine.neutral"] = "coral"
			declared.VoiceAliases["voice.masculine.warm"] = "cedar"
			shipped, ok := providercatalog.ByID(declared.ID)
			require.True(t, ok)
			require.Equal(t, "nova", shipped.VoiceAliases["voice.feminine.neutral"])
			require.Equal(t, "onyx", shipped.VoiceAliases["voice.masculine.warm"])
			registry, err := byok.NewRegistriesForProviders([]providercatalog.Provider{declared})
			require.NoError(t, err)
			adapter, ok := registry.TTS[declared.ID].(*byok.OpenAIRealtimeTTS)
			require.True(t, ok)
			adapter.Endpoint = "ws" + strings.TrimPrefix(srv.URL, "http") + "/v1/realtime?model=gpt-realtime-2.1-mini"
			chain := ttschain.NewChain(ttschain.Options{BYOK: ttschain.NewBYOKProvider(registry.TTS), EnableBYOK: true})
			client := newServer(t, ttsh.Deps{Chain: chain})
			voice := tc.voice
			if voice == "" {
				voice = "voice.neutral.default"
			}
			message := &ttsv1.SynthesizeRequest{
				Text: "Read “café prêt.”", Voice: voice, Speed: tc.speed,
				ResponseFormat: tc.format,
			}
			if tc.override != "" {
				message.VoiceOverrides = []*ttsv1.AdapterMapping{{
					Tier: commonv1.ProviderTier_PROVIDER_TIER_BYOK, ProviderId: declared.ID, BackendVoiceId: tc.override,
				}}
			}
			req := connect.NewRequest(message)
			req.Header().Set(envelope.HeaderProvider, declared.ID)
			if !tc.omitKey {
				req.Header().Set(envelope.HeaderKey, key)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			if tc.name == "cancellation" {
				go func() {
					select {
					case <-dispatched:
						cancel()
					case <-ctx.Done():
					}
				}()
			}
			result, err := client.Synthesize(ctx, req)
			if tc.rejectVoice {
				require.ErrorContains(t, err, "selected voice is unavailable in OpenAI Realtime")
				require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
				require.Nil(t, result)
				require.Zero(t, supplierCalls.Load())
				return
			}
			if tc.contentType == "" {
				require.Error(t, err)
				require.Nil(t, result)
				if tc.omitKey {
					require.Zero(t, supplierCalls.Load())
				}
				if tc.name == "cancellation" {
					require.Equal(t, connect.CodeCanceled, connect.CodeOf(err))
					select {
					case <-disconnected:
					case <-time.After(2 * time.Second):
						t.Fatal("canceled RPC did not close provider socket")
					}
				}
				return
			}
			require.NoError(t, err)
			require.Equal(t, "openai-tts", result.Msg.GetProviderId())
			require.Equal(t, "gpt-realtime-2.1-mini", result.Msg.GetModelId())
			require.Equal(t, wantVoice, result.Msg.GetVoiceUsed())
			require.Equal(t, commonv1.ProviderTier_PROVIDER_TIER_BYOK, result.Msg.GetProviderTier())
			require.Equal(t, tc.contentType, result.Msg.GetContentType())
			require.True(t, strings.HasPrefix(string(result.Msg.GetAudio()), tc.magic))
			require.EqualValues(t, 1, supplierCalls.Load())
			if tc.format == commonv1.ResponseFormat_RESPONSE_FORMAT_OPUS {
				require.GreaterOrEqual(t, len(result.Msg.GetAudio()), 64)
				require.Contains(t, string(result.Msg.GetAudio()[:64]), "OpusHead")
				if audio.HasFfprobe() {
					metadata, err := audio.Probe(ctx, result.Msg.GetAudio())
					require.NoError(t, err)
					require.Equal(t, "ogg", metadata.Format)
					require.Equal(t, "opus", metadata.Codec)
					require.EqualValues(t, 1, metadata.Channels)
				}
			}
			if tc.name == "native WAV" {
				wav := result.Msg.GetAudio()
				require.Len(t, wav, 44+len(pcm))
				require.EqualValues(t, 24000, binary.LittleEndian.Uint32(wav[24:28]))
				require.Equal(t, pcm, wav[44:])
			}
			if tc.name == "four-times paced WAV" {
				wav := result.Msg.GetAudio()
				require.Greater(t, len(wav), 44)
				require.Less(t, len(wav), len(pcm)/2)
				require.EqualValues(t, len(wav)-8, binary.LittleEndian.Uint32(wav[4:8]))
			}
		})
	}
}
