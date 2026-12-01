package tts_test

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	ttsH "audio-tools/handlers/tts"
	"audio-tools/integrations/lpbs/clients"
	"audio-tools/internal/ai/ttschain"
	"audio-tools/internal/byok/envelope"
	"audio-tools/internal/httpc"
	inttts "audio-tools/internal/tts"
	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/identity"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	ttsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/tts"
)

func TestHostedPresetTTSJourneyClient(t *testing.T) {
	base := os.Getenv("VROOLI_JOURNEY_PRESET_TTS_DOOR")
	if base == "" {
		t.Skip("helper invoked by the isolated LPBS batch journey")
	}
	target, err := url.Parse(base)
	require.NoError(t, err)
	require.Equal(t, "http", target.Scheme)
	require.True(t, net.ParseIP(target.Hostname()).IsLoopback(), "fixture door must be on loopback")
	bearer := os.Getenv("VROOLI_JOURNEY_BATCH_STT_TOKEN")
	operation := os.Getenv("VROOLI_JOURNEY_PRESET_TTS_OPERATION")
	issuer := os.Getenv("VROOLI_JOURNEY_BATCH_STT_ISSUER")
	jwks, err := os.ReadFile(os.Getenv("VROOLI_JOURNEY_BATCH_STT_JWKS"))
	require.NoError(t, err)
	keys, err := consumeridentity.ParseJWKS(jwks)
	require.NoError(t, err)
	verifier := consumeridentity.NewVerifier(keys, issuer, 0)
	hosted := clients.NewTTSPresetBatchClient(base, inttts.AdapterVoiceMap{"voice.neutral.default": "af_heart"})
	journeyCase := os.Getenv("VROOLI_JOURNEY_PRESET_TTS_CASE")
	large := journeyCase == "maximum-wav"
	drops := &presetResponseLoss{Doer: hosted.Doer}
	if journeyCase != "expired-preparation" && journeyCase != "different-funding-mode" {
		hosted.Doer = drops
	}
	cache := inttts.NewCache(1024 * 1024)
	runtime := newServerWithMiddleware(t, ttsH.Deps{
		Chain: ttschain.NewChain(ttschain.Options{EnableVrooli: true, Vrooli: ttschain.NewVrooliProvider(hosted)}),
		Cache: cache,
		DefaultCredential: func(context.Context, string) (string, string, bool) {
			t.Error("explicit hosted synthesis resolved a BYOK credential")
			return "", "", false
		},
	}, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, err := verifier.Verify(consumeridentity.RequestAccessToken(r))
			if err == nil && claims.Credit == nil {
				r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{
					Kind: identity.ActorHuman, Subject: claims.Subject, Source: identity.SourceConsumerAccessToken, Verified: true,
				}))
			}
			next.ServeHTTP(w, r)
		})
	})
	request := func(text, voice string) *connect.Request[ttsv1.SynthesizeRequest] {
		req := connect.NewRequest(&ttsv1.SynthesizeRequest{
			Text: text, Voice: voice, ResponseFormat: commonv1.ResponseFormat_RESPONSE_FORMAT_WAV, EventId: "shared-cache-must-stay-empty",
		})
		req.Header().Set(envelope.HeaderProcessingDestination, "vrooli")
		req.Header().Set("X-Audio-Operation-ID", operation)
		req.Header().Set("Authorization", "Bearer "+bearer)
		return req
	}
	const voice = "voice.neutral.default"
	text := "Café prêt"
	if large {
		text = "maximum preset clip"
	}
	if journeyCase == "different-funding-mode" {
		res, err := runtime.Synthesize(context.Background(), request(text, voice))
		require.Nil(t, res)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
		require.Zero(t, cache.Stats().EntryCount)
		return
	}
	if journeyCase == "expired-preparation" {
		res, err := runtime.Synthesize(context.Background(), request(text, voice))
		require.Nil(t, res)
		require.Equal(t, connect.CodeUnavailable.String(), connect.CodeOf(err).String())
		res, err = runtime.Synthesize(context.Background(), request(text, voice))
		require.Nil(t, res)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
		require.Zero(t, cache.Stats().EntryCount)
		return
	}
	for range 2 {
		_, err := runtime.Synthesize(context.Background(), request(text, voice))
		require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	}
	res, err := runtime.Synthesize(context.Background(), request(text, voice))
	require.NoError(t, err)
	require.Equal(t, "audio/wav", res.Msg.GetContentType())
	require.Equal(t, "af_heart", res.Msg.GetVoiceUsed())
	require.Equal(t, "fixture-tts", res.Msg.GetProviderId())
	require.Equal(t, "fixture-preset-tts-v1", res.Msg.GetModelId())
	require.Greater(t, len(res.Msg.GetAudio()), 44)
	require.Equal(t, "RIFF", string(res.Msg.GetAudio()[:4]))
	if large {
		require.Len(t, res.Msg.GetAudio(), 2<<20)
		require.EqualValues(t, 24_000, binary.LittleEndian.Uint32(res.Msg.GetAudio()[24:28]))
		require.EqualValues(t, (2<<20)-44, binary.LittleEndian.Uint32(res.Msg.GetAudio()[40:44]))
	}
	require.Empty(t, res.Header().Get("x-audio-tools-fallback"))
	require.EqualValues(t, 2, drops.losses.Load())
	again, err := runtime.Synthesize(context.Background(), request(text, voice))
	require.NoError(t, err)
	require.Equal(t, sha256.Sum256(res.Msg.GetAudio()), sha256.Sum256(again.Msg.GetAudio()))
	require.Equal(t, 0, cache.Stats().EntryCount)

	_, err = runtime.Synthesize(context.Background(), request("contradictory input", voice))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = runtime.Synthesize(context.Background(), request(text, "undeclared-voice"))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	stream, err := runtime.SynthesizeStream(context.Background(), request(text, voice))
	if err == nil {
		require.False(t, stream.Receive())
		err = stream.Err()
	}
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

type presetResponseLoss struct {
	httpc.Doer
	losses atomic.Int32
}

func (d *presetResponseLoss) Do(r *http.Request) (*http.Response, error) {
	resp, err := d.Doer.Do(r)
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == http.StatusOK && strings.HasSuffix(r.URL.Path, "/batch") && d.losses.CompareAndSwap(0, 1):
	case resp.StatusCode == http.StatusNoContent && strings.HasSuffix(r.URL.Path, "/ack") && d.losses.CompareAndSwap(1, 2):
	default:
		return resp, nil
	}
	_ = resp.Body.Close()
	return nil, io.ErrUnexpectedEOF
}
