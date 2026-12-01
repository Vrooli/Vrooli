package stt

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"

	lpbsclients "audio-tools/integrations/lpbs/clients"
	"audio-tools/internal/ai/sttchain"
	sttmocks "audio-tools/internal/ai/sttchain/mocks"
	"audio-tools/internal/byok/envelope"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

// TestTranscribe_FallbackHeader_SetWhenLowerTierServes asserts that
// x-audio-tools-fallback is emitted on Transcribe when the first-priority
// tier (BYOK) fails and a lower tier (local) succeeds.
func TestTranscribe_FallbackHeader_SetWhenLowerTierServes(t *testing.T) {
	chain := sttchain.NewChain(sttchain.Options{
		EnableBYOK:   true,
		EnableLocal:  true,
		EnableVrooli: true,
		Local:        &sttchain.LocalProvider{BatchProvider: *sttchain.NewBatchProvider("fixture-local", fixtureLocalBatch{}, nil)},
		BYOK: sttchain.NewBYOKProvider(map[string]sttchain.BYOKAdapter{
			"openrouter": &sttmocks.FakeBYOK{IDStr: "openrouter", Available: true, Err: errors.New("upstream timeout")},
		}),
		Vrooli: sttchain.NewVrooliProvider(&sttmocks.FakeVrooliClient{
			Available: true,
			TranscribeFn: func(context.Context, string, string, sttchain.Request) (*sttchain.Result, error) {
				t.Error("automatic route attempted hosted processing")
				return nil, errors.New("unexpected hosted route")
			},
		}),
	})
	c := newSTTRuntimeClient(t, Deps{Chain: chain})
	req := connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")})
	req.Header().Set(envelope.HeaderBYOKKey, "sk-1")
	req.Header().Set(envelope.HeaderProvider, "openrouter")
	req.Header().Set(envelope.HeaderLPBSToken, "tok")
	res, err := c.Transcribe(context.Background(), req)
	require.NoError(t, err)
	got := res.Header().Get("x-audio-tools-fallback")
	require.Contains(t, got, "from=byok")
	require.Contains(t, got, "to=local")
	require.Contains(t, got, "reason=")
}

type fixtureLocalBatch struct{}

func (fixtureLocalBatch) IsAvailable(context.Context) bool { return true }
func (fixtureLocalBatch) Model() string                    { return "fixture-local-model" }
func (fixtureLocalBatch) Transcribe(context.Context, sttchain.Request) (sttchain.BatchResult, error) {
	return sttchain.BatchResult{Text: "local text"}, nil
}

// TestTranscribe_FallbackHeader_AbsentWhenFirstTierServes asserts the
// header is NOT set when the first-priority tier handles the request.
func TestTranscribe_FallbackHeader_AbsentWhenFirstTierServes(t *testing.T) {
	chain := sttchain.NewChain(sttchain.Options{
		EnableBYOK: true,
		BYOK: sttchain.NewBYOKProvider(map[string]sttchain.BYOKAdapter{
			"fixture": &sttmocks.FakeBYOK{IDStr: "fixture", Available: true, Result: &sttchain.Result{Text: "hello"}},
		}),
	})
	c := newSTTRuntimeClient(t, Deps{Chain: chain})
	req := connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")})
	req.Header().Set(envelope.HeaderProvider, "fixture")
	req.Header().Set(envelope.HeaderBYOKKey, "fixture-key")
	res, err := c.Transcribe(context.Background(), req)
	require.NoError(t, err)
	require.Empty(t, res.Header().Get("x-audio-tools-fallback"))
}

func TestTranscribeHostedBatchPinsRouteAndRetryIdentity(t *testing.T) {
	const operationID = "3d17ac53-055c-4e4d-9769-561f2c8cad68"
	cases := []struct {
		name      string
		configure func(http.Header)
		available bool
		stub      bool
		upstream  error
		wantCode  connect.Code
		wantCalls int
	}{
		{name: "verified hosted retry", available: true, wantCalls: 2},
		{name: "old token and spoofed actor cannot authorize", available: true, wantCode: connect.CodeUnauthenticated, configure: func(h http.Header) { h.Del("Authorization") }},
		{name: "missing retry key", available: true, wantCode: connect.CodeInvalidArgument, configure: func(h http.Header) { h.Del("X-Audio-Operation-ID") }},
		{name: "local model conflict", available: true, wantCode: connect.CodeInvalidArgument, configure: func(h http.Header) { h.Set("X-Audio-Model-ID", "local") }},
		{name: "BYOK conflict", available: true, wantCode: connect.CodeInvalidArgument, configure: func(h http.Header) { h.Set(envelope.HeaderBYOKKey, "key") }},
		{name: "authority unavailable", wantCode: connect.CodeUnavailable},
		{name: "production LPBS stub blocks execution", stub: true, wantCode: connect.CodeUnavailable},
		{name: "insufficient balance", available: true, upstream: sttchain.ErrInsufficientCredits, wantCode: connect.CodeResourceExhausted, wantCalls: 2},
		{name: "upstream details stay private", available: true, upstream: errors.New("gateway leaked fixture-bearer"), wantCode: connect.CodeUnavailable, wantCalls: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := make(chan sttchain.Request, 2)
			var hosted sttchain.VrooliClient = &sttmocks.FakeVrooliClient{
				Available: tc.available,
				TranscribeFn: func(_ context.Context, _ string, _ string, req sttchain.Request) (*sttchain.Result, error) {
					calls <- req
					if tc.upstream != nil {
						return nil, tc.upstream
					}
					return &sttchain.Result{Text: "fixture transcript", ProviderID: "fixture-hosted"}, nil
				},
			}
			if tc.stub {
				hosted = lpbsclients.NewSTTClient("http://127.0.0.1:1")
			}
			chain := sttchain.NewChain(sttchain.Options{
				EnableLocal: true, LocalFirst: true, EnableVrooli: true,
				Local:  &sttchain.LocalProvider{BatchProvider: *sttchain.NewBatchProvider("fixture-local", fixtureLocalBatch{}, nil)},
				Vrooli: sttchain.NewVrooliProvider(hosted),
			})
			c := newSTTRuntimeClientWithMiddleware(t, Deps{
				Chain: chain,
				DefaultCredential: func(context.Context, string) (string, string, bool) {
					t.Error("hosted route resolved a BYOK credential")
					return "", "", false
				},
			}, func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Header.Get("Authorization") == "Bearer fixture-bearer" {
						r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{
							Kind: identity.ActorHuman, Subject: "verified-actor", Source: identity.SourceConsumerAccessToken, Verified: true,
						}))
					}
					next.ServeHTTP(w, r)
				})
			})
			for range 2 {
				req := connect.NewRequest(&sttv1.TranscribeRequest{
					Audio: []byte{1, 0, 2, 0}, Format: commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE, SkipSpeakerVerification: true,
				})
				req.Header().Set(envelope.HeaderProcessingDestination, "vrooli")
				req.Header().Set("Authorization", "Bearer fixture-bearer")
				req.Header().Set(envelope.HeaderLPBSToken, "untrusted-other-token")
				req.Header().Set(envelope.HeaderUserIdentity, "untrusted-other-actor")
				req.Header().Set("X-Audio-Operation-ID", operationID)
				if tc.configure != nil {
					tc.configure(req.Header())
				}
				res, err := c.Transcribe(context.Background(), req)
				if tc.wantCode != 0 {
					require.Error(t, err)
					require.Equal(t, tc.wantCode, connect.CodeOf(err))
					require.NotContains(t, err.Error(), "fixture-bearer")
					continue
				}
				require.NoError(t, err)
				require.Equal(t, "fixture-hosted", res.Msg.GetProviderId())
				require.Empty(t, res.Header().Get("x-audio-tools-fallback"))
			}
			require.Len(t, calls, tc.wantCalls)
			for range tc.wantCalls {
				call := <-calls
				require.True(t, call.HostedBatch)
				require.Equal(t, operationID, call.OperationID)
				require.Equal(t, "fixture-bearer", call.LPBSToken)
				require.Equal(t, "verified-actor", call.UserIdentity)
				require.Equal(t, []byte{1, 0, 2, 0}, call.Audio)
			}
		})
	}
}

func TestTranscribe_UsesConfiguredDefaultBYOKCredential(t *testing.T) {
	chain := sttchain.NewChain(sttchain.Options{
		EnableLocal: true, EnableBYOK: true, LocalFirst: true,
		BYOK: sttchain.NewBYOKProvider(map[string]sttchain.BYOKAdapter{
			"openai-whisper": &sttmocks.FakeBYOK{IDStr: "openai-whisper", Available: true, Result: &sttchain.Result{Text: "cloud text"}},
		}),
	})
	c := newSTTRuntimeClient(t, Deps{
		Chain: chain,
		DefaultCredential: func(context.Context, string) (string, string, bool) {
			return "openai-whisper", "secret-is-not-returned", true
		},
	})
	res, err := c.Transcribe(context.Background(), connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
	require.NoError(t, err)
	require.Equal(t, "cloud text", res.Msg.GetText())
	require.Equal(t, "openai-whisper", res.Msg.GetProviderId())
}
