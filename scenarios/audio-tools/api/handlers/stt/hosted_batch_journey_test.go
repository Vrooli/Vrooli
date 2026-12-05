package stt

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"audio-tools/integrations/lpbs/clients"
	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/byok/envelope"
	"audio-tools/internal/httpc"
	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/identity"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	sttconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
)

func TestHostedBatchSTTJourneyClient(t *testing.T) {
	base := os.Getenv("VROOLI_JOURNEY_BATCH_STT_DOOR")
	if base == "" {
		t.Skip("helper invoked by the isolated LPBS batch journey")
	}
	target, err := url.Parse(base)
	require.NoError(t, err)
	require.Equal(t, "http", target.Scheme)
	require.True(t, net.ParseIP(target.Hostname()).IsLoopback(), "fixture door must be on loopback")
	bearer := os.Getenv("VROOLI_JOURNEY_BATCH_STT_TOKEN")
	journeyCase := os.Getenv("VROOLI_JOURNEY_BATCH_STT_CASE")
	cancelCase := journeyCase == "cancel"
	operation := os.Getenv("VROOLI_JOURNEY_BATCH_STT_OPERATION")
	issuer := os.Getenv("VROOLI_JOURNEY_BATCH_STT_ISSUER")
	jwks, err := os.ReadFile(os.Getenv("VROOLI_JOURNEY_BATCH_STT_JWKS"))
	require.NoError(t, err)
	keys, err := consumeridentity.ParseJWKS(jwks)
	require.NoError(t, err)
	verifier := consumeridentity.NewVerifier(keys, issuer, 0)
	hosted := clients.NewSTTBatchClient(base)
	drops := &batchResponseLoss{Doer: hosted.Doer}
	if journeyCase != "transport-server" && journeyCase != "expired-ack" {
		hosted.Doer = drops
	}
	chain := sttchain.NewChain(sttchain.Options{
		EnableVrooli: true,
		Vrooli:       sttchain.NewVrooliProvider(hosted),
	})
	server := newSTTRuntimeServerWithMiddleware(t, Deps{Chain: chain}, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := consumeridentity.RequestAccessToken(r)
			claims, err := verifier.Verify(token)
			if err == nil && claims.Credit == nil {
				r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{
					Kind: identity.ActorHuman, Subject: claims.Subject, Source: identity.SourceConsumerAccessToken, Verified: true,
				}))
			}
			next.ServeHTTP(w, r)
		})
	})
	if journeyCase == "transport-server" {
		fmt.Println("AUDIO_TOOLS_URL=" + server.URL)
		_, err := io.Copy(io.Discard, os.Stdin)
		require.NoError(t, err)
		return
	}
	runtime := sttconnect.NewSTTServiceClient(http.DefaultClient, server.URL)
	send := func(sample byte) (*connect.Response[sttv1.TranscribeResponse], error) {
		samples := 32000
		if cancelCase {
			samples = 48000
		}
		pcm := make([]byte, samples*2)
		pcm[0] = sample
		req := connect.NewRequest(&sttv1.TranscribeRequest{
			Audio: pcm, Format: commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE, Language: "en", SkipSpeakerVerification: true,
		})
		req.Header().Set(envelope.HeaderProcessingDestination, "vrooli")
		req.Header().Set("X-Audio-Operation-ID", operation)
		req.Header().Set("Authorization", "Bearer "+bearer)
		return runtime.Transcribe(context.Background(), req)
	}
	if cancelCase {
		result, err := send(3)
		require.Nil(t, result)
		require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
		result, err = send(3)
		require.Nil(t, result)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
		require.Zero(t, drops.losses.Load())
		return
	}
	if journeyCase == "expired-ack" {
		result, err := send(1)
		require.Nil(t, result)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
		result, err = send(1)
		require.Nil(t, result)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
		return
	}
	for range 2 {
		_, err := send(1)
		require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	}
	res, err := send(1)
	require.NoError(t, err)
	require.Equal(t, "Deterministic hosted transcription.", res.Msg.GetText())
	require.Equal(t, "fixture-stt", res.Msg.GetProviderId())
	require.Equal(t, "fixture-batch-stt-v1", res.Msg.GetModelId())
	require.EqualValues(t, 1, res.Msg.GetDurationSeconds())
	require.Empty(t, res.Header().Get("x-audio-tools-fallback"))
	require.EqualValues(t, 2, drops.losses.Load())
	_, err = send(0)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
}

type batchResponseLoss struct {
	httpc.Doer
	losses atomic.Int32
}

func (d *batchResponseLoss) Do(r *http.Request) (*http.Response, error) {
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
