package tts_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"

	ttsH "audio-tools/handlers/tts"
	"audio-tools/internal/ai/ttschain"
	ttsmocks "audio-tools/testsupport/ai/ttschain/mocks"
	"audio-tools/internal/byok/envelope"
	"audio-tools/internal/logx"
	inttts "audio-tools/internal/tts"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	ttsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/tts"
	ttsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/tts/tts_v1connect"
)

func newServer(t *testing.T, deps ttsH.Deps) ttsconnect.TTSServiceClient {
	t.Helper()
	return newServerWithMiddleware(t, deps, func(next http.Handler) http.Handler { return next })
}

func newServerWithMiddleware(t *testing.T, deps ttsH.Deps, wrap func(http.Handler) http.Handler) ttsconnect.TTSServiceClient {
	t.Helper()
	if deps.Logger == nil {
		deps.Logger = logx.Std{}
	}
	if deps.Clock == nil {
		deps.Clock = schedule.System()
	}
	mod := ttsH.Module(deps)
	r := mux.NewRouter()
	mod.Mount(r)
	srv := httptest.NewServer(wrap(r))
	t.Cleanup(srv.Close)
	return ttsconnect.NewTTSServiceClient(http.DefaultClient, srv.URL)
}

func newHostedFixtureServer(t *testing.T, deps ttsH.Deps) ttsconnect.TTSServiceClient {
	t.Helper()
	return newServerWithMiddleware(t, deps, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "Bearer fixture-bearer" {
				r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{
					Kind: identity.ActorHuman, Subject: "fixture-actor", Source: identity.SourceConsumerAccessToken, Verified: true,
				}))
			}
			next.ServeHTTP(w, r)
		})
	})
}

func setHostedFixture(req *connect.Request[ttsv1.SynthesizeRequest]) {
	req.Header().Set("Authorization", "Bearer fixture-bearer")
	req.Header().Set(envelope.HeaderProcessingDestination, "vrooli")
	req.Header().Set("X-Audio-Operation-ID", "3d17ac53-055c-4e4d-9769-561f2c8cad68")
}

func byokFixtureChain(result *ttschain.Result, err error) *ttschain.Chain {
	return ttschain.NewChain(ttschain.Options{
		EnableBYOK: true,
		BYOK: ttschain.NewBYOKProvider(map[string]ttschain.BYOKAdapter{
			"fixture": &ttsmocks.FakeBYOK{IDStr: "fixture", Available: true, Result: result, Err: err},
		}),
	})
}

func setBYOKFixture(req *connect.Request[ttsv1.SynthesizeRequest]) {
	req.Header().Set(envelope.HeaderProvider, "fixture")
	req.Header().Set(envelope.HeaderBYOKKey, "fixture-key")
}

func TestTTS_Synthesize_HappyPathViaVrooli(t *testing.T) {
	chain := ttschain.NewChain(ttschain.Options{
		EnableVrooli: true,
		Vrooli: ttschain.NewVrooliProvider(&ttsmocks.FakeVrooliClient{
			Available: true,
			Result:    &ttschain.Result{Audio: []byte("PCM"), ContentType: "audio/mpeg", ProviderID: "lpbs", ModelID: "tts-model", Latency: 1500 * time.Microsecond},
		}),
	})
	c := newHostedFixtureServer(t, ttsH.Deps{Chain: chain})
	req := connect.NewRequest(&ttsv1.SynthesizeRequest{Text: "hello", Voice: "voice.feminine.warm"})
	setHostedFixture(req)
	res, err := c.Synthesize(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, []byte("PCM"), res.Msg.GetAudio())
	require.Equal(t, commonv1.ProviderTier_PROVIDER_TIER_VROOLI, res.Msg.GetProviderTier())
	require.Equal(t, "lpbs", res.Msg.GetProviderId())
	require.Equal(t, "tts-model", res.Msg.GetModelId())
	require.InDelta(t, 1.5, res.Msg.GetLatencyMs(), 1e-9)
}

func TestTTS_Synthesize_UsesConfiguredDefaultBYOKCredential(t *testing.T) {
	chain := ttschain.NewChain(ttschain.Options{
		EnableLocal: true, EnableBYOK: true, LocalFirst: true,
		BYOK: ttschain.NewBYOKProvider(map[string]ttschain.BYOKAdapter{
			"openai-tts": &ttsmocks.FakeBYOK{IDStr: "openai-tts", Available: true},
		}),
	})
	c := newServer(t, ttsH.Deps{
		Chain: chain,
		DefaultCredential: func(context.Context, string) (string, string, bool) {
			return "openai-tts", "secret-is-not-returned", true
		},
	})
	res, err := c.Synthesize(context.Background(), connect.NewRequest(&ttsv1.SynthesizeRequest{Text: "hello"}))
	require.NoError(t, err)
	require.Equal(t, commonv1.ProviderTier_PROVIDER_TIER_BYOK, res.Msg.GetProviderTier())
	require.Equal(t, "byok-audio", string(res.Msg.GetAudio()))
}

func TestTTS_Synthesize_NoChainReturnsUnavailable(t *testing.T) {
	c := newServer(t, ttsH.Deps{})
	_, err := c.Synthesize(context.Background(), connect.NewRequest(&ttsv1.SynthesizeRequest{Text: "x"}))
	require.Error(t, err)
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
}

func TestTTS_Synthesize_InsufficientCreditsMapsToResourceExhausted(t *testing.T) {
	chain := ttschain.NewChain(ttschain.Options{
		EnableVrooli: true,
		Vrooli: ttschain.NewVrooliProvider(&ttsmocks.FakeVrooliClient{
			Available: true,
			Err:       ttschain.ErrInsufficientCredits,
		}),
	})
	c := newHostedFixtureServer(t, ttsH.Deps{Chain: chain})
	req := connect.NewRequest(&ttsv1.SynthesizeRequest{Text: "x"})
	setHostedFixture(req)
	_, err := c.Synthesize(context.Background(), req)
	require.Error(t, err)
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
}

func TestTTS_ListVoices_ReturnsCanonicalSet(t *testing.T) {
	c := newServer(t, ttsH.Deps{})
	res, err := c.ListVoices(context.Background(), connect.NewRequest(&ttsv1.ListVoicesRequest{}))
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(res.Msg.GetVoices()), 5)
	require.Equal(t, "voice.feminine.warm", res.Msg.GetVoices()[0].GetId())
}

func TestTTS_NormalizeForSpeech_ReturnsString(t *testing.T) {
	c := newServer(t, ttsH.Deps{})
	res, err := c.NormalizeForSpeech(context.Background(), connect.NewRequest(&ttsv1.NormalizeForSpeechRequest{Text: "Dr. Smith"}))
	require.NoError(t, err)
	require.NotEmpty(t, res.Msg.GetText())
}

func TestTTS_SplitParagraphs_NonEmptyForMultilineInput(t *testing.T) {
	c := newServer(t, ttsH.Deps{})
	res, err := c.SplitParagraphs(context.Background(), connect.NewRequest(&ttsv1.SplitParagraphsRequest{Text: "First para.\n\nSecond para."}))
	require.NoError(t, err)
	require.NotEmpty(t, res.Msg.GetParagraphs())
}

func TestTTS_GetCache_MissWithoutCache(t *testing.T) {
	c := newServer(t, ttsH.Deps{})
	res, err := c.GetCache(context.Background(), connect.NewRequest(&ttsv1.GetCacheRequest{EventId: "ev-1", Voice: "voice.feminine.warm"}))
	require.NoError(t, err)
	require.False(t, res.Msg.GetHit())
}

func TestTTS_GetConfig_DefaultsWhenNoStore(t *testing.T) {
	c := newServer(t, ttsH.Deps{})
	res, err := c.GetConfig(context.Background(), connect.NewRequest(&ttsv1.GetConfigRequest{}))
	require.NoError(t, err)
	require.NotNil(t, res.Msg.GetConfig())
}

func TestTTS_GetStatus_UnavailableCapabilityWithoutChain(t *testing.T) {
	c := newServer(t, ttsH.Deps{})
	res, err := c.GetStatus(context.Background(), connect.NewRequest(&ttsv1.GetStatusRequest{}))
	require.NoError(t, err)
	require.Equal(t, "unavailable", res.Msg.GetStatus().GetCapability())
}

func TestTTS_RecordPlaybackEvent_NoopWithoutPlaybackStore(t *testing.T) {
	c := newServer(t, ttsH.Deps{})
	res, err := c.RecordPlaybackEvent(context.Background(), connect.NewRequest(&ttsv1.RecordPlaybackEventRequest{
		Event: &ttsv1.PlaybackEvent{EventId: "ev-1", Stage: "started", Backend: "kokoro"},
	}))
	require.NoError(t, err)
	require.Equal(t, "noop", res.Msg.GetStatus())
}

func TestTTS_Synthesize_ExplicitLocalNeverResolvesOrFallsBackToPaid(t *testing.T) {
	var defaultLookups, paidCalls atomic.Int64
	testDefaultCredential := func(context.Context, string) (string, string, bool) {
		defaultLookups.Add(1)
		return "fixture", "fixture-default", true
	}
	byok := ttschain.NewBYOKProvider(map[string]ttschain.BYOKAdapter{
		"fixture": &ttsmocks.FakeBYOK{IDStr: "fixture", Available: true, SynthesizeFn: func(context.Context, string, ttschain.Request) (*ttschain.Result, error) {
			paidCalls.Add(1)
			return &ttschain.Result{Audio: []byte("paid")}, nil
		}},
	})
	testLocal := inttts.NewService(inttts.Deps{
		Logger: logx.Std{}, KokoroCapability: func(context.Context) (string, string) { return "available", "" },
		SynthesizeAudio: func(_ context.Context, in inttts.SynthesizeInput) (io.ReadCloser, string, error) {
			if in.Input == "fail privately" {
				return nil, "", inttts.ErrUnavailable
			}
			return io.NopCloser(strings.NewReader("local")), "audio/mpeg", nil
		},
	})
	chain := ttschain.NewChain(ttschain.Options{
		EnableBYOK: true, EnableLocal: true, Local: ttschain.NewLocalProvider(testLocal), BYOK: byok,
	})
	c := newServer(t, ttsH.Deps{Chain: chain, DefaultCredential: testDefaultCredential})
	request := func(text string) *connect.Request[ttsv1.SynthesizeRequest] {
		req := connect.NewRequest(&ttsv1.SynthesizeRequest{Text: text, Voice: "voice.feminine.warm"})
		setBYOKFixture(req)
		req.Header().Set(envelope.HeaderProcessingDestination, "local")
		return req
	}
	res, err := c.Synthesize(t.Context(), request("local first paragraph"))
	require.NoError(t, err)
	require.Equal(t, "local", string(res.Msg.GetAudio()))
	require.Equal(t, commonv1.ProviderTier_PROVIDER_TIER_LOCAL, res.Msg.GetProviderTier())
	_, err = c.Synthesize(t.Context(), request("fail privately"))
	require.Error(t, err)
	require.Zero(t, defaultLookups.Load())
	require.Zero(t, paidCalls.Load())
}
