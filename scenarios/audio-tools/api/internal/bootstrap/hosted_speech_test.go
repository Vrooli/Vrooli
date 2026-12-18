package bootstrap_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/lpbsbatch"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/bootstrap"
	"audio-tools/internal/byok/envelope"
	"audio-tools/internal/server"
	"audio-tools/internal/store"
	"audio-tools/internal/tts"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	hostedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/hosted"
	hostedconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/hosted/hosted_v1connect"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	sttconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
	ttsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/tts"
	ttsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/tts/tts_v1connect"
)

func TestBuildWithHostedSpeechUsesOnlyDeclaredClients(t *testing.T) {
	const (
		bearer  = "Bearer local-fixture-token"
		sttPath = "/api/v1/features/audio-tools.stt/batch"
		ttsPath = "/api/v1/features/audio-tools.tts.preset/batch"
		voice   = "voice.neutral.default"
	)
	for _, tc := range []struct {
		name       string
		stt        bool
		tts        bool
		policyFile bool
	}{
		{name: "default"},
		{name: "STT only", stt: true},
		{name: "TTS only", tts: true},
		{name: "both", stt: true, tts: true},
		{name: "policy STT only", stt: true, policyFile: true},
		{name: "policy TTS only", tts: true, policyFile: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sttPosts, ttsPosts atomic.Int32
			sttID, ttsID := uuid.NewString(), uuid.NewString()
			lpbs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.Header.Get("Authorization") != bearer {
					t.Error("LPBS fixture received an unauthorized or unexpected request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case sttPath, sttPath + "/ack":
					sttPosts.Add(1)
					if r.Header.Get("Idempotency-Key") != sttID {
						t.Error("STT lost the operation ID")
					}
					if r.URL.Path == sttPath {
						var in lpbsbatch.TranscriptionInput
						if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
							t.Errorf("invalid STT request: %v", err)
							w.WriteHeader(http.StatusBadRequest)
							return
						}
						samples, err := in.Units()
						if err != nil || samples != lpbsbatch.MaxTranscriptionSeconds*lpbsbatch.TranscriptionRate || !bytes.Contains(in.Audio, []byte{0, 1}) {
							t.Error("STT lost the canonical audio at the maximum window")
							w.WriteHeader(http.StatusBadRequest)
							return
						}
						_ = json.NewEncoder(w).Encode(map[string]any{
							"text": "prepared transcript", "provider": "fixture", "model": "speech-v1",
							"receipt_id": "stt-receipt", "processed_samples": samples,
						})
						return
					}
					w.WriteHeader(http.StatusNoContent)
				case ttsPath, ttsPath + "/ack":
					ttsPosts.Add(1)
					if r.Header.Get("Idempotency-Key") != ttsID {
						t.Error("TTS lost the operation ID")
					}
					if r.URL.Path == ttsPath {
						var in struct{ Voice string }
						if json.NewDecoder(r.Body).Decode(&in) != nil || in.Voice != "fixture-preset" {
							t.Error("TTS lost the qualified preset mapping")
						}
						_ = json.NewEncoder(w).Encode(map[string]any{
							"audio": testPCM16WAV(), "format": "wav", "voice": "fixture-preset",
							"provider": "fixture", "model": "preset-v1", "receipt_id": "tts-receipt", "processed_units": 5,
						})
						return
					}
					w.WriteHeader(http.StatusNoContent)
				default:
					t.Errorf("unexpected LPBS route %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer lpbs.Close()
			dir := t.TempDir()
			t.Setenv("VROOLI_STORAGE_ROOT", dir)
			t.Setenv("VROOLI_HOME", filepath.Join(dir, "runtime"))
			t.Setenv("AUDIO_TOOLS_DB_KEY_PATH", filepath.Join(dir, "byok.key"))
			t.Setenv("AUDIO_LPBS_BASE_URL", lpbs.URL)
			t.Setenv("AUDIO_AI_ENABLE_VROOLI", "true")
			t.Setenv("AUDIO_AI_ENABLE_BYOK", "false")
			t.Setenv("AUDIO_AI_ENABLE_LOCAL", "false")
			t.Setenv("AUDIO_TTS_BACKEND", "kokoro")
			t.Setenv(lpbsbatch.HostedSpeechPolicyPathEnv, "")
			for _, key := range []string{
				"AUDIO_KALE_URL", "AUDIO_KOKORO_URL", "AUDIO_KYUTAI_URL", "AUDIO_SHERPA_URL", "AUDIO_WHISPER_URL", "AUDIO_OLLAMA_URL",
			} {
				t.Setenv(key, "http://127.0.0.1:1")
			}
			decl := bootstrap.HostedSpeech{BatchSTT: tc.stt}
			if tc.tts {
				decl.PresetVoices = tts.AdapterVoiceMap{voice: "fixture-preset"}
			}
			build := bootstrap.BuildWithDeps
			if tc.policyFile {
				t.Setenv(lpbsbatch.HostedSpeechPolicyPathEnv, writeHostedSpeechPolicy(t, dir, lpbs.URL, voice, tc.stt, tc.tts))
			} else if tc.stt || tc.tts {
				build = func(ctx context.Context) (*server.Server, *bootstrap.Deps, func() error, error) {
					return bootstrap.BuildWithHostedSpeech(ctx, decl)
				}
			}
			srv, deps, cleanup, err := build(t.Context())
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, cleanup()) })
			audio := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") == bearer {
					ctx := identity.WithPrincipal(r.Context(), identity.Principal{
						Kind: identity.ActorHuman, Subject: "fixture", Source: identity.SourceConsumerAccessToken, Verified: true,
					})
					r = r.WithContext(ctx)
				}
				srv.Handler().ServeHTTP(w, r)
			}))
			defer audio.Close()
			options := hostedconnect.NewHostedSpeechServiceClient(audio.Client(), audio.URL)
			_, err = options.GetOptions(t.Context(), connect.NewRequest(&hostedv1.GetOptionsRequest{}))
			require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
			readOptions := func() *hostedv1.GetOptionsResponse {
				req := connect.NewRequest(&hostedv1.GetOptionsRequest{})
				req.Header().Set("Authorization", bearer)
				response, err := options.GetOptions(t.Context(), req)
				require.NoError(t, err)
				require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
				return response.Msg
			}
			initial := readOptions()
			require.Equal(t, tc.stt, initial.GetTranscriptionAvailable())
			if tc.tts {
				require.Equal(t, []string{voice}, initial.GetPresetVoiceIds())
			} else {
				require.Empty(t, initial.GetPresetVoiceIds())
			}
			setHeaders := func(h http.Header, id string) {
				h.Set("Authorization", bearer)
				h.Set("X-Audio-Operation-ID", id)
				h.Set(envelope.HeaderProcessingDestination, "vrooli")
			}
			stt := sttconnect.NewSTTServiceClient(audio.Client(), audio.URL)
			transcribe := func(media []byte, format commonv1.AudioFormat) (*connect.Response[sttv1.TranscribeResponse], error) {
				req := connect.NewRequest(&sttv1.TranscribeRequest{
					Audio: media, Format: format, Language: "en", SkipSpeakerVerification: true,
				})
				setHeaders(req.Header(), sttID)
				return stt.Transcribe(t.Context(), req)
			}
			raw := commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE
			wav := commonv1.AudioFormat_AUDIO_FORMAT_WAV
			waveDecoderAvailable := tc.stt && audioformat.New().HasFfmpeg()
			if tc.stt {
				for _, broken := range [][]byte{nil, {1}, make([]byte, lpbsbatch.MaxTranscriptionPCMBytes+2)} {
					_, err := transcribe(broken, raw)
					require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
				}
				if waveDecoderAvailable {
					_, err := transcribe([]byte("malformed wave"), wav)
					require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
					oversized := audioformat.WAVFromCanonicalPCM(make([]byte, lpbsbatch.MaxTranscriptionPCMBytes+2))
					_, err = transcribe(oversized, wav)
					require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
					require.ErrorContains(t, err, "up to 30 seconds")
				}
				require.Zero(t, sttPosts.Load(), "invalid audio must be refused before LPBS")
			}
			var transcript *connect.Response[sttv1.TranscribeResponse]
			var sttErr error
			if waveDecoderAvailable {
				const sourceRate = 48_000
				input := bytes.Repeat([]byte{0, 1}, sourceRate*lpbsbatch.MaxTranscriptionSeconds)
				transcript, sttErr = transcribe(audioformat.WAVFromPCM16Mono(input, sourceRate), wav)
			} else {
				transcript, sttErr = transcribe(bytes.Repeat([]byte{0, 1}, lpbsbatch.MaxTranscriptionPCMBytes/2), raw)
			}
			if tc.stt {
				require.NoError(t, sttErr)
				require.Equal(t, "prepared transcript", transcript.Msg.GetText())
				require.EqualValues(t, lpbsbatch.MaxTranscriptionSeconds, transcript.Msg.GetDurationSeconds())
				require.EqualValues(t, 2, sttPosts.Load())
			} else {
				require.Equal(t, connect.CodeUnavailable, connect.CodeOf(sttErr))
				require.Zero(t, sttPosts.Load())
			}
			ttsClient := ttsconnect.NewTTSServiceClient(audio.Client(), audio.URL)
			ttsReq := connect.NewRequest(&ttsv1.SynthesizeRequest{Text: "hello", Voice: voice})
			setHeaders(ttsReq.Header(), ttsID)
			synth, ttsErr := ttsClient.Synthesize(t.Context(), ttsReq)
			if tc.tts {
				require.NoError(t, ttsErr)
				require.Equal(t, testPCM16WAV(), synth.Msg.GetAudio())
				require.EqualValues(t, 2, ttsPosts.Load())
			} else {
				require.Equal(t, connect.CodeUnavailable, connect.CodeOf(ttsErr))
				require.Zero(t, ttsPosts.Load())
			}
			disabled := false
			_, err = deps.Stores.ProviderConfig.Update(t.Context(), store.ProviderConfigPatch{VrooliEnabled: &disabled})
			require.NoError(t, err)
			afterDisable := readOptions()
			require.False(t, afterDisable.GetTranscriptionAvailable())
			require.Empty(t, afterDisable.GetPresetVoiceIds())
		})
	}
}

func TestBuildWithDepsRejectsInvalidHostedSpeechPolicy(t *testing.T) {
	for _, test := range []struct {
		name, endpoint, voice, wantError string
	}{
		{name: "unreadable policy file", wantError: "load hosted speech deployment policy"},
		{name: "hostless LPBS origin", endpoint: "https://", voice: "voice.neutral.default", wantError: "requires an LPBS base origin"},
		{name: "nonlocal cleartext LPBS origin", endpoint: "http://fixture.invalid", voice: "voice.neutral.default", wantError: "requires HTTPS or loopback HTTP"},
		{name: "noncanonical voice", endpoint: "http://127.0.0.1:1", voice: "voice.fixture.unknown", wantError: "invalid hosted speech preset mapping"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "missing.json")
			if test.voice != "" {
				path = writeHostedSpeechPolicy(t, dir, "http://127.0.0.1:1", test.voice, false, true)
			}
			t.Setenv(lpbsbatch.HostedSpeechPolicyPathEnv, path)
			t.Setenv("AUDIO_LPBS_BASE_URL", test.endpoint)
			t.Setenv("AUDIO_TTS_BACKEND", "kokoro")
			t.Setenv("VROOLI_HOME", filepath.Join(dir, "runtime"))
			t.Setenv("VROOLI_STORAGE_ROOT", filepath.Join(dir, "storage"))
			srv, deps, cleanup, err := bootstrap.BuildWithDeps(t.Context())
			require.ErrorContains(t, err, test.wantError)
			require.Nil(t, srv)
			require.Nil(t, deps)
			require.Nil(t, cleanup)
		})
	}
}

func writeHostedSpeechPolicy(t *testing.T, dir, origin, voice string, stt, tts bool) string {
	t.Helper()
	feature := func(model string) map[string]any {
		return map[string]any{
			"provider": "fixture", "model": model, "receipt_origin": origin, "meter_version": "fixture-v1",
			"units_per_credit": 8000, "max_cost_micros": 100,
			"work_timeout_seconds": 10, "delivery_window_seconds": 60,
		}
	}
	policy := map[string]any{"version": 1}
	if stt {
		policy["transcription"] = feature("speech-v1")
	}
	if tts {
		preset := feature("preset-v1")
		preset["voices"] = map[string]string{voice: "fixture-preset"}
		policy["preset_synthesis"] = preset
	}
	path := filepath.Join(dir, "hosted-speech.json")
	raw, err := json.Marshal(policy)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, raw, 0o600))
	return path
}
