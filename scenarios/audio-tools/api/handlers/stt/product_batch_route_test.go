package stt

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"audio-tools/internal/stt/chain"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

func TestTranscribeExplicitBatchEngineReachesConfiguredProvider(t *testing.T) {
	const digest = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	var transcribed bool
	var credentialLookup bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz/offline-stt":
			_, _ = io.WriteString(w, `{"composition_sha256":"`+digest+`"}`)
		case "/v1/audio/transcriptions":
			transcribed = true
			_, _ = io.WriteString(w, `{"text":"Product route reached the batch provider.","composition_sha256":"`+digest+`"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	provider := sttchain.NewBatchProvider("sherpa-stt", &sttchain.SherpaBatchBackend{
		Endpoint: srv.URL, ModelID: "sherpa-offline-fixture", Composition: digest,
	}, nil)
	chain := sttchain.NewChain(sttchain.Options{
		Local:       sttchain.NewLocalProvider(nil),
		BatchModels: map[string]sttchain.Provider{"sherpa-offline-fixture": provider},
		EnableLocal: true,
	})
	client := newSTTRuntimeClient(t, Deps{
		Chain: chain,
		DefaultCredential: func(context.Context, string) (string, string, bool) {
			credentialLookup = true
			return "openai", "fixture-key", true
		},
	})
	req := connect.NewRequest(&sttv1.TranscribeRequest{
		Audio:                   []byte{1, 0, 2, 0},
		Format:                  commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE,
		Language:                "en",
		SkipSpeakerVerification: true,
	})
	req.Header().Set("X-Audio-Model-ID", "sherpa-offline-fixture")
	res, err := client.Transcribe(context.Background(), req)
	require.NoError(t, err)
	require.True(t, transcribed)
	require.False(t, credentialLookup, "explicit model routing must not resolve unrelated BYOK credentials")
	require.Equal(t, "Product route reached the batch provider.", res.Msg.GetText())
	require.Equal(t, "sherpa-stt", res.Msg.GetProviderId())
	require.Equal(t, "sherpa-offline-fixture", res.Msg.GetModelId())
}

func TestTranscribeRejectsIncompleteLocalRouteBeforeResolvingCredentials(t *testing.T) {
	client := newSTTRuntimeClient(t, Deps{
		Chain: sttchain.NewChain(sttchain.Options{Local: sttchain.NewLocalProvider(nil), EnableLocal: true}),
		DefaultCredential: func(context.Context, string) (string, string, bool) {
			t.Error("an incomplete local route reached credential selection")
			return "", "", false
		},
	})
	for _, tc := range []struct {
		name    string
		headers map[string]string
	}{
		{"tier without model", map[string]string{"X-Audio-Provider-Tier": "local"}},
		{"provider without tier or model", map[string]string{"X-Audio-Provider-ID": "whisper-stt"}},
		{"empty explicit model", map[string]string{"X-Audio-Model-ID": " "}},
		{"inconsistent tier", map[string]string{"X-Audio-Provider-Tier": "byok", "X-Audio-Model-ID": "whisper-small"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := connect.NewRequest(&sttv1.TranscribeRequest{
				Audio: []byte{1, 0, 2, 0}, Format: commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE,
				SkipSpeakerVerification: true,
			})
			for key, value := range tc.headers {
				req.Header().Set(key, value)
			}
			_, err := client.Transcribe(context.Background(), req)
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		})
	}
}

func TestTranscribeSherpaBatchReportsServedComposition(t *testing.T) {
	const digest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz/offline-stt":
			_, _ = io.WriteString(w, `{"composition_sha256":"`+digest+`"}`)
		case "/v1/audio/transcriptions":
			if r.Header.Get("X-Sherpa-Composition-SHA256") != digest {
				w.WriteHeader(http.StatusPreconditionFailed)
				return
			}
			_, _ = io.WriteString(w, `{"text":"Offline fixture.","composition_sha256":"`+digest+`"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	model := "sherpa-offline-test"
	provider := sttchain.NewBatchProvider("sherpa-stt", &sttchain.SherpaBatchBackend{
		Endpoint: srv.URL, ModelID: model, Composition: digest,
	}, nil)
	client := newSTTRuntimeClient(t, Deps{Chain: sttchain.NewChain(sttchain.Options{
		EnableLocal: true, BatchModels: map[string]sttchain.Provider{model: provider},
	})})
	req := connect.NewRequest(&sttv1.TranscribeRequest{
		Audio: []byte{1, 0, 2, 0}, Format: commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE,
		Language: "en", SkipSpeakerVerification: true,
	})
	req.Header().Set("X-Audio-Model-ID", model)
	res, err := client.Transcribe(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, "Offline fixture.", res.Msg.GetText())
	require.Equal(t, model, res.Msg.GetModelId())
	require.Equal(t, digest, res.Header().Get("X-Audio-Composition-SHA256"))
	require.Equal(t, 2.0/16000, res.Msg.GetDurationSeconds())
}
