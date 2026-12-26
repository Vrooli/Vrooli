package ttschain_test

import (
	"context"
	"errors"
	"io"
	"log"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/ai/ttschain"
	ttsmocks "audio-tools/testsupport/ai/ttschain/mocks"
	"audio-tools/internal/logx"
	"audio-tools/internal/tts"
)

func TestLocalStockPresetDiscoveryAndStartupKeepOwner(t *testing.T) {
	const preset = "local:kokoro:ff_siwis"
	for _, tc := range []struct {
		name         string
		startErr     error
		missingVoice bool
	}{
		{name: "installed preset"},
		{name: "startup refused", startErr: errors.New("resource refused")},
		{name: "runtime missing stock preset", missingVoice: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ready := false
			calls := 0
			probes := 0
			kaleSvc, kaleInput := newLocalTTSService(t, "available", nil)
			kokoroSvc := tts.NewService(tts.Deps{
				Logger:    logx.Std{L: log.New(io.Discard, "", 0)},
				GetConfig: tts.DefaultConfig,
				KokoroCapability: func(context.Context) (string, string) {
					if ready {
						return "available", "Kokoro"
					}
					return "unavailable", "Kokoro"
				},
				ListVoiceCatalog: func(context.Context) ([]tts.Voice, error) {
					probes++
					if tc.missingVoice {
						return []tts.Voice{{ID: "af_heart"}}, nil
					}
					return []tts.Voice{{ID: "ff_siwis"}}, nil
				},
				SynthesizeAudio: func(_ context.Context, in tts.SynthesizeInput) (io.ReadCloser, string, error) {
					require.Equal(t, "ff_siwis", in.Voice)
					return io.NopCloser(strings.NewReader("audio-bytes")), "audio/mpeg", nil
				},
			})
			kale := ttschain.NewConfiguredLocalProvider(kaleSvc, nil, "kale", "kale", tts.AdapterLocalKale, tts.LocalKaleMapping)
			kokoro := ttschain.NewLocalProvider(kokoroSvc)
			kokoro.SetBackendEnsurer(ttschain.NewBackendEnsurerForTest(func(_ context.Context, resource string) error {
				require.Equal(t, "kokoro", resource)
				calls++
				if tc.startErr != nil {
					return tc.startErr
				}
				ready = true
				return nil
			}, "kokoro"), "kokoro")
			chain := ttschain.NewChain(ttschain.Options{
				Local: ttschain.NewFailoverLocalProvider(kale, kokoro), EnableLocal: true, EnableBYOK: true, EnableVrooli: true,
				BYOK:   ttschain.NewBYOKProvider(map[string]ttschain.BYOKAdapter{"el": &ttsmocks.FakeBYOK{IDStr: "el", Available: true}}),
				Vrooli: ttschain.NewVrooliProvider(&ttsmocks.FakeVrooliClient{Available: true}),
			})
			ctx := t.Context()
			require.Equal(t, []tts.Voice{{ID: preset, Name: "French — Siwis (local Kokoro) · on demand"}}, chain.LocalPresetVoices(ctx))
			require.Zero(t, calls)
			require.Zero(t, probes)
			req := ttschain.Request{Text: "Un texte français.", Voice: preset, BYOKProvider: "el", BYOKKey: "test"}
			response, err := chain.Execute(ctx, req)
			require.Equal(t, 1, calls)
			require.Empty(t, kaleInput.Input)
			if tc.startErr != nil || tc.missingVoice {
				require.ErrorIs(t, err, tts.ErrUnavailable)
				require.Nil(t, response)
				require.Empty(t, chain.LocalPresetVoices(ctx))
			} else {
				require.NoError(t, err)
				require.Equal(t, ttschain.TierLocal, response.Tier)
				require.Equal(t, "ff_siwis", response.VoiceUsed)
				require.Equal(t, []tts.Voice{{ID: preset, Name: "French — Siwis (local Kokoro)"}}, chain.LocalPresetVoices(ctx))
			}
			req.HostedBatch, req.OperationID, req.LPBSToken = true, "test-operation", "test-hosted"
			_, err = chain.Execute(ctx, req)
			require.ErrorIs(t, err, ttschain.ErrUnknownCanonicalVoice)
		})
	}
}

func TestChain_WiresCredentialProviders(t *testing.T) {
	chain := ttschain.NewChain(ttschain.Options{
		EnableBYOK: true, EnableVrooli: true,
		BYOK:   ttschain.NewBYOKProvider(map[string]ttschain.BYOKAdapter{"el": &ttsmocks.FakeBYOK{IDStr: "el", Available: true}}),
		Vrooli: ttschain.NewVrooliProvider(&ttsmocks.FakeVrooliClient{Available: true}),
	})

	byok, err := chain.Execute(context.Background(), ttschain.Request{Text: "hello", BYOKProvider: "el", BYOKKey: "sk", LPBSToken: "tok"})
	require.NoError(t, err)
	require.Equal(t, "byok-audio", string(byok.Audio))

	vrooli, err := chain.Execute(context.Background(), ttschain.Request{Text: "hello", LPBSToken: "tok", HostedBatch: true, OperationID: "fixture-operation"})
	require.NoError(t, err)
	require.Equal(t, "vrooli-audio", string(vrooli.Audio))
}

func TestChain_Stream_BufferedFallbackEmitsFinalFrame(t *testing.T) {
	// No tier declares streaming; fallback path runs Execute and emits
	// one is_final=true frame carrying the buffered audio.
	c := ttschain.NewChain(ttschain.Options{
		EnableBYOK: true,
		BYOK: ttschain.NewBYOKProvider(map[string]ttschain.BYOKAdapter{
			"el": &ttsmocks.FakeBYOK{IDStr: "el", Available: true},
		}),
	})
	frames, err := c.Stream(context.Background(), ttschain.Request{Text: "hi", BYOKProvider: "el", BYOKKey: "sk"})
	require.NoError(t, err)

	var got []ttschain.AudioFrame
	for f := range frames {
		got = append(got, f)
	}
	require.Len(t, got, 1)
	require.True(t, got[0].IsFinal)
	require.Equal(t, "byok-audio", string(got[0].Audio))
}
