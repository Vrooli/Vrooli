package bootstrap_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/lpbsbatch"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/bootstrap"
	"audio-tools/internal/byok/envelope"
	"audio-tools/internal/server"
	"audio-tools/internal/tts"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	hostedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/hosted"
	hostedconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/hosted/hosted_v1connect"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	sttconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
	ttsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/tts"
	ttsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/tts/tts_v1connect"
)

// TestJourneyAudioToolsHostedBootstrap is the Audio Tools process in the
// isolated LPBS hosted speech composition journey.
func TestJourneyAudioToolsHostedBootstrap(t *testing.T) {
	base := os.Getenv("VROOLI_JOURNEY_BATCH_STT_DOOR")
	if base == "" {
		t.Skip("helper invoked by the isolated LPBS composition journey")
	}
	target, err := url.Parse(base)
	require.NoError(t, err)
	require.Equal(t, "http", target.Scheme)
	require.True(t, net.ParseIP(target.Hostname()).IsLoopback(), "fixture door must use a loopback address")

	token := os.Getenv("VROOLI_JOURNEY_BATCH_STT_TOKEN")
	issuer := os.Getenv("VROOLI_JOURNEY_BATCH_STT_ISSUER")
	sttOperation := os.Getenv("VROOLI_JOURNEY_BATCH_STT_OPERATION")
	ttsOperation := os.Getenv("VROOLI_JOURNEY_BATCH_TTS_OPERATION")
	require.NotEmpty(t, token)
	require.NotEmpty(t, issuer)
	require.NotEmpty(t, sttOperation)
	require.NotEmpty(t, ttsOperation)
	require.NotEqual(t, sttOperation, ttsOperation)
	jwks, err := os.ReadFile(os.Getenv("VROOLI_JOURNEY_BATCH_STT_JWKS"))
	require.NoError(t, err)
	_, err = consumeridentity.ParseJWKS(jwks)
	require.NoError(t, err)

	dir := t.TempDir()
	t.Setenv("VROOLI_STORAGE_ROOT", dir)
	t.Setenv("AUDIO_TOOLS_DB_KEY_PATH", filepath.Join(dir, "byok.key"))
	t.Setenv("AUDIO_LPBS_BASE_URL", base)
	t.Setenv("AUDIO_AI_ENABLE_VROOLI", "true")
	t.Setenv("AUDIO_AI_ENABLE_BYOK", "false")
	t.Setenv("AUDIO_AI_ENABLE_LOCAL", "false")
	t.Setenv("AUDIO_TTS_BACKEND", "kokoro")
	for _, key := range []string{"AUDIO_KOKORO_URL", "AUDIO_SHERPA_URL", "AUDIO_WHISPER_URL", "AUDIO_OLLAMA_URL"} {
		t.Setenv(key, "http://127.0.0.1:1")
	}
	build := bootstrap.BuildWithDeps
	deploymentPolicyLoaded := os.Getenv(lpbsbatch.HostedSpeechPolicyPathEnv) != ""
	if !deploymentPolicyLoaded {
		build = func(ctx context.Context) (*server.Server, *bootstrap.Deps, func() error, error) {
			return bootstrap.BuildWithHostedSpeech(ctx, bootstrap.HostedSpeech{
				BatchSTT: true, PresetVoices: tts.AdapterVoiceMap{"voice.neutral.default": "af_heart"},
			})
		}
	}
	srv, _, cleanup, err := build(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, cleanup()) })
	cache := consumeridentity.NewCache(issuer, 0, time.Minute, func(*http.Request) ([]byte, error) { return jwks, nil })
	middleware := server.IdentityMiddleware(authn.Config{Providers: []authn.Provider{consumeridentity.NewRequestProvider(cache)}})
	audio := httptest.NewServer(middleware(srv.Handler()))
	defer audio.Close()
	stt := sttconnect.NewSTTServiceClient(audio.Client(), audio.URL)
	ttsClient := ttsconnect.NewTTSServiceClient(audio.Client(), audio.URL)
	setHeaders := func(headers http.Header, operation, bearer string) {
		headers.Set("Authorization", "Bearer "+bearer)
		headers.Set("X-Audio-Operation-ID", operation)
		headers.Set(envelope.HeaderProcessingDestination, "vrooli")
	}
	transcribeWAV := func(operation string, wave []byte, bearer string) (*connect.Response[sttv1.TranscribeResponse], error) {
		req := connect.NewRequest(&sttv1.TranscribeRequest{
			Audio: wave, Format: commonv1.AudioFormat_AUDIO_FORMAT_WAV, Language: "en", SkipSpeakerVerification: true,
		})
		setHeaders(req.Header(), operation, bearer)
		return stt.Transcribe(t.Context(), req)
	}
	transcribe := func(operation string, marker byte, bearer string) (*connect.Response[sttv1.TranscribeResponse], error) {
		pcm := make([]byte, lpbsbatch.TranscriptionRate*2)
		pcm[0] = marker
		return transcribeWAV(operation, audioformat.WAVFromCanonicalPCM(pcm), bearer)
	}
	synthesize := func(text string) (*connect.Response[ttsv1.SynthesizeResponse], error) {
		req := connect.NewRequest(&ttsv1.SynthesizeRequest{
			Text: text, Voice: "voice.neutral.default", ResponseFormat: commonv1.ResponseFormat_RESPONSE_FORMAT_WAV,
		})
		setHeaders(req.Header(), ttsOperation, token)
		return ttsClient.Synthesize(t.Context(), req)
	}

	_, err = transcribe(sttOperation, 0, "invalid-fixture-token")
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	_, err = transcribeWAV(sttOperation, []byte("broken audio"), token)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	concurrentReplay := os.Getenv("VROOLI_JOURNEY_BATCH_PENDING_REPLAY") == "1"
	firstSTT, replaySTT := joinedHostedReplay(t, concurrentReplay, func() (*connect.Response[sttv1.TranscribeResponse], error) {
		return transcribe(sttOperation, 0, token)
	})
	require.Equal(t, "Deterministic hosted transcription.", firstSTT.Msg.GetText())
	require.Equal(t, "fixture-stt", firstSTT.Msg.GetProviderId())
	require.Equal(t, "fixture-batch-stt-v1", firstSTT.Msg.GetModelId())
	require.EqualValues(t, 1, firstSTT.Msg.GetDurationSeconds())
	require.Equal(t, firstSTT.Msg.GetText(), replaySTT.Msg.GetText())
	require.Equal(t, firstSTT.Msg.GetModelId(), replaySTT.Msg.GetModelId())
	_, err = transcribe(sttOperation, 1, token)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	firstTTS, replayTTS := joinedHostedReplay(t, concurrentReplay, func() (*connect.Response[ttsv1.SynthesizeResponse], error) {
		return synthesize("Café prêt")
	})
	require.Equal(t, "fixture-tts", firstTTS.Msg.GetProviderId())
	require.Equal(t, "fixture-preset-tts-v1", firstTTS.Msg.GetModelId())
	require.Equal(t, "af_heart", firstTTS.Msg.GetVoiceUsed())
	require.Equal(t, "audio/wav", firstTTS.Msg.GetContentType())
	wave := firstTTS.Msg.GetAudio()
	require.True(t, lpbsbatch.ValidPresetWAV(wave))
	require.Equal(t, wave, replayTTS.Msg.GetAudio())
	digest := sha256.Sum256(wave)
	require.Equal(t, "1af5e0debe65238fe2d80a1e5e19c3b126150d2873f6f25650d8e84fb6118522", hex.EncodeToString(digest[:]))
	_, err = synthesize("changed text")
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	receiptData := map[string]any{
		"stt_operation": sttOperation, "stt_samples": lpbsbatch.TranscriptionRate, "stt_input_format": "wav",
		"stt_text": firstSTT.Msg.GetText(), "stt_model": firstSTT.Msg.GetModelId(),
		"tts_operation": ttsOperation, "tts_units": 9, "tts_model": firstTTS.Msg.GetModelId(),
		"tts_voice": firstTTS.Msg.GetVoiceUsed(), "wav_bytes": len(wave), "wav_sha256": hex.EncodeToString(digest[:]),
		"replay_identical": true, "changed_input_refused": true, "deployment_policy_loaded": deploymentPolicyLoaded,
		"concurrent_pending_replay": concurrentReplay,
	}
	canceler := hostedconnect.NewHostedSpeechServiceClient(audio.Client(), audio.URL)
	if operation := os.Getenv("VROOLI_JOURNEY_BATCH_EARLY_CANCEL_OPERATION"); operation != "" {
		for range 2 {
			req := connect.NewRequest(&hostedv1.CancelBatchRequest{
				OperationId: operation, Feature: hostedv1.HostedSpeechFeature_HOSTED_SPEECH_FEATURE_TRANSCRIPTION,
			})
			req.Header().Set("Authorization", "Bearer "+token)
			_, err := canceler.CancelBatch(t.Context(), req)
			require.NoError(t, err)
		}
		_, err := transcribe(operation, 2, token)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
		receiptData["early_canceled_stt_operation"] = operation
	}
	if operation := os.Getenv("VROOLI_JOURNEY_BATCH_CANCEL_OPERATION"); operation != "" {
		assertJoinedHostedCancel(t, canceler, operation, ttsOperation, token, func() error {
			_, err := transcribe(operation, 3, token)
			return err
		})
		receiptData["canceled_stt_operation"] = operation
	}
	receipt, err := json.Marshal(receiptData)
	require.NoError(t, err)
	fmt.Printf("HOSTED_BOOTSTRAP_RECEIPT=%s\n", receipt)
}

func joinedHostedReplay[T any](t *testing.T, concurrent bool, run func() (*connect.Response[T], error)) (*connect.Response[T], *connect.Response[T]) {
	t.Helper()
	if !concurrent {
		first, err := run()
		require.NoError(t, err)
		replay, err := run()
		require.NoError(t, err)
		return first, replay
	}
	type result struct {
		response *connect.Response[T]
		err      error
	}
	done := make(chan result, 1)
	go func() {
		response, err := run()
		done <- result{response, err}
	}()
	replay, err := run()
	first := <-done
	require.NoError(t, first.err)
	require.NoError(t, err)
	return first.response, replay
}

func assertJoinedHostedCancel(t *testing.T, client hostedconnect.HostedSpeechServiceClient, operation, acknowledgedTTS, token string, transcribe func() error) {
	t.Helper()
	gateway, err := url.Parse(os.Getenv("VROOLI_JOURNEY_BATCH_GATEWAY_URL"))
	require.NoError(t, err)
	require.Equal(t, "http", gateway.Scheme)
	require.True(t, net.ParseIP(gateway.Hostname()).IsLoopback(), "Gateway fixture must use a loopback address")
	countsClient := &http.Client{Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	counts := func(key string) int {
		reply, err := countsClient.Get(gateway.JoinPath("__journey", "dispatch-count").String())
		if err != nil {
			return -1
		}
		defer reply.Body.Close()
		var result map[string]int
		if reply.StatusCode != http.StatusOK || json.NewDecoder(reply.Body).Decode(&result) != nil {
			return -1
		}
		return result[key]
	}
	previousDispatches := counts("dispatch_count")
	previousCancellations := counts("speech_context_cancellations")
	require.GreaterOrEqual(t, previousDispatches, 0)
	require.GreaterOrEqual(t, previousCancellations, 0)
	done := make(chan error, 1)
	go func() { done <- transcribe() }()
	require.Eventually(t, func() bool { return counts("dispatch_count") == previousDispatches+1 }, 5*time.Second, 25*time.Millisecond)

	cancel := func(id, bearer string, feature hostedv1.HostedSpeechFeature) error {
		req := connect.NewRequest(&hostedv1.CancelBatchRequest{OperationId: id, Feature: feature})
		req.Header().Set("Authorization", "Bearer "+bearer)
		_, err := client.CancelBatch(t.Context(), req)
		return err
	}
	const transcription = hostedv1.HostedSpeechFeature_HOSTED_SPEECH_FEATURE_TRANSCRIPTION
	const preset = hostedv1.HostedSpeechFeature_HOSTED_SPEECH_FEATURE_PRESET_SYNTHESIS
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(cancel(operation, "invalid-fixture-token", transcription)))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(cancel(acknowledgedTTS, token, preset)))
	require.NoError(t, cancel(operation, token, transcription))
	require.NoError(t, cancel(operation, token, transcription))
	require.Eventually(t, func() bool {
		return counts("speech_context_cancellations") == previousCancellations+1
	}, 3*time.Second, 25*time.Millisecond)
	select {
	case err := <-done:
		require.Error(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("transcription did not stop after explicit cancellation")
	}
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(transcribe()))
}
