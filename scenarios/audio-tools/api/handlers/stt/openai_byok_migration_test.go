package stt

import (
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/byok"
	"audio-tools/internal/byok/envelope"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

func TestTranscribeOpenAIBYOKMigration(t *testing.T) {
	const providerID = "openai-whisper"
	const fixtureKey = "fixture-batch-byok-key"
	var attempts atomic.Int32
	pcm := []byte{1, 0, 2, 0}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempt := attempts.Add(1)
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/v1/audio/transcriptions", r.URL.Path)
		assert.Equal(t, "Bearer "+fixtureKey, r.Header.Get("Authorization"))
		if !assert.NoError(t, r.ParseMultipartForm(1<<20)) {
			http.Error(w, "multipart required", http.StatusBadRequest)
			return
		}
		assert.Equal(t, "gpt-transcribe", r.FormValue("model"))
		assert.Equal(t, "json", r.FormValue("response_format"))
		assert.Equal(t, "internal project name", r.FormValue("prompt"))
		assert.NotContains(t, r.Form, "language")
		assert.NotContains(t, r.Form, "timestamp_granularities[]")
		file, header, err := r.FormFile("file")
		if !assert.NoError(t, err) {
			http.Error(w, "file required", http.StatusBadRequest)
			return
		}
		defer file.Close()
		wav, err := io.ReadAll(file)
		if assert.NoError(t, err) && assert.Len(t, wav, 44+len(pcm)) {
			assert.Equal(t, "audio.wav", header.Filename)
			assert.Equal(t, "RIFF", string(wav[:4]))
			assert.Equal(t, "WAVE", string(wav[8:12]))
			assert.EqualValues(t, 16000, binary.LittleEndian.Uint32(wav[24:28]))
			assert.Equal(t, pcm, wav[44:])
		}
		w.Header().Set("Content-Type", "application/json")
		switch attempt {
		case 1:
			assert.Equal(t, []string{"en"}, r.Form["languages[]"])
			_, _ = io.WriteString(w, `{"text":"Bonjour.","languages":[{"code":"fr"},{"code":"en"}],"usage":{"type":"duration","seconds":1}}`)
		case 2:
			assert.NotContains(t, r.Form, "languages[]")
			_, _ = io.WriteString(w, `{"text":"","languages":[],"usage":{"type":"tokens","input_tokens":2,"output_tokens":0,"total_tokens":2}}`)
		default:
			http.Error(w, "fixture upstream body", http.StatusUnauthorized)
		}
	}))
	defer srv.Close()

	adapters := byok.NewRegistries().STT
	adapter, ok := adapters[providerID].(*byok.OpenAIFileSTT)
	require.True(t, ok)
	adapter.Endpoint, adapter.Doer = srv.URL+"/v1/audio/transcriptions", srv.Client()
	chain := sttchain.NewChain(sttchain.Options{
		BYOK: sttchain.NewBYOKProvider(adapters), EnableBYOK: true,
	})
	client := newSTTRuntimeClient(t, Deps{Chain: chain})
	transcribe := func(language string) (*connect.Response[sttv1.TranscribeResponse], error) {
		req := connect.NewRequest(&sttv1.TranscribeRequest{
			Audio: pcm, Format: commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE, Language: language,
			InitialPrompt: "internal project name", SkipSpeakerVerification: true,
		})
		req.Header().Set(envelope.HeaderBYOKKey, fixtureKey)
		req.Header().Set(envelope.HeaderProvider, providerID)
		return client.Transcribe(context.Background(), req)
	}

	response, err := transcribe("en")
	require.NoError(t, err)
	require.Equal(t, "Bonjour.", response.Msg.GetText())
	require.Equal(t, "fr", response.Msg.GetDetectedLanguage())
	require.Zero(t, response.Msg.GetDurationSeconds())
	require.Equal(t, providerID, response.Msg.GetProviderId())
	require.Equal(t, "gpt-transcribe", response.Msg.GetModelId())
	require.Equal(t, commonv1.ProviderTier_PROVIDER_TIER_BYOK, response.Msg.GetProviderTier())

	response, err = transcribe("auto")
	require.NoError(t, err)
	require.Empty(t, response.Msg.GetText())
	require.Empty(t, response.Msg.GetDetectedLanguage())
	require.Zero(t, response.Msg.GetDurationSeconds())

	_, err = transcribe("en")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "fixture upstream body")
	require.NotContains(t, err.Error(), fixtureKey)
	require.EqualValues(t, 3, attempts.Load(), "vendor refusal is a single provider attempt")
}
