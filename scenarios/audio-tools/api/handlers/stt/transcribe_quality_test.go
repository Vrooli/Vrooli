package stt

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"audio-tools/internal/stt/chain"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"

	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

func hallucinatingChain(seen *sttchain.Request, text string) *sttchain.Chain {
	return sttchain.NewChain(sttchain.Options{
		EnableBYOK: true,
		BYOK: sttchain.NewBYOKProvider(map[string]sttchain.BYOKAdapter{"fixture": &sttmocks.FakeBYOK{
			IDStr:     "fixture",
			Available: true,
			TranscribeFn: func(_ context.Context, _ string, req sttchain.Request) (*sttchain.Result, error) {
				*seen = req
				return &sttchain.Result{
					Text:             text,
					DetectedLanguage: "en",
					Tier:             sttchain.TierBYOK,
					ProviderID:       "fixture",
					ModelID:          "fake",
					Latency:          time.Millisecond,
					Confidence:       &sttchain.Confidence{NoSpeechProb: 0.99, AvgLogProb: -2.5},
				}, nil
			},
		}}),
	})
}

func TestConnectTranscribe_FiltersKnownHallucinationAndSetsVADFilter(t *testing.T) {
	var seen sttchain.Request
	chain := hallucinatingChain(&seen, "Thanks for watching!")
	c := newSTTRuntimeClient(t, Deps{Chain: chain})
	req := connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")})
	req.Header().Set("X-Audio-BYOK-Provider", "fixture")
	req.Header().Set("X-Audio-BYOK-Key", "fixture-key")
	resp, err := c.Transcribe(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, "", resp.Msg.GetText())
	require.True(t, resp.Msg.GetFiltered())
	require.NotEmpty(t, resp.Msg.GetFilterReason())
	require.Empty(t, resp.Msg.GetWordTimestamps(), "filtered transcript must not expose word-level content")
	require.True(t, seen.VADFilter)
}

func TestConnectTranscribe_PreservesLegitimateSpeech(t *testing.T) {
	chain := sttchain.NewChain(sttchain.Options{
		EnableBYOK: true,
		BYOK: sttchain.NewBYOKProvider(map[string]sttchain.BYOKAdapter{"fixture": &sttmocks.FakeBYOK{
			IDStr:     "fixture",
			Available: true,
			Result: &sttchain.Result{
				Text: "hello world", Tier: sttchain.TierBYOK, ProviderID: "fixture", Latency: time.Millisecond,
			},
		}}),
	})
	c := newSTTRuntimeClient(t, Deps{Chain: chain})
	req := connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")})
	req.Header().Set("X-Audio-BYOK-Provider", "fixture")
	req.Header().Set("X-Audio-BYOK-Key", "fixture-key")
	resp, err := c.Transcribe(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, "hello world", resp.Msg.GetText())
	require.False(t, resp.Msg.GetFiltered())
}

func TestConnectTranscribe_NormalizesProviderLineBreaks(t *testing.T) {
	chain := sttchain.NewChain(sttchain.Options{
		EnableBYOK: true,
		BYOK: sttchain.NewBYOKProvider(map[string]sttchain.BYOKAdapter{"fixture": &sttmocks.FakeBYOK{
			IDStr:     "fixture",
			Available: true,
			Result: &sttchain.Result{
				Text: " first line\n second line,\n third line.\n", Tier: sttchain.TierBYOK, ProviderID: "fixture", Latency: time.Millisecond,
			},
		}}),
	})
	c := newSTTRuntimeClient(t, Deps{Chain: chain})
	req := connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")})
	req.Header().Set("X-Audio-BYOK-Provider", "fixture")
	req.Header().Set("X-Audio-BYOK-Key", "fixture-key")
	resp, err := c.Transcribe(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, "first line second line, third line.", resp.Msg.GetText())
	require.False(t, resp.Msg.GetFiltered())
}
