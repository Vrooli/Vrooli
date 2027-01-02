package tts_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	ttsH "audio-tools/handlers/tts"
	"audio-tools/internal/ai/ttschain"
	ttsmocks "audio-tools/testsupport/ai/ttschain/mocks"
	"audio-tools/internal/byok/envelope"
	"audio-tools/internal/logx"
	inttts "audio-tools/internal/tts"

	ttsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/tts"
)

// TestTTS_Synthesize_FallbackHeader_SetWhenLowerTierServes asserts the
// x-audio-tools-fallback header is emitted when BYOK fails and local synthesis
// serves the response.
func TestTTS_Synthesize_FallbackHeader_SetWhenLowerTierServes(t *testing.T) {
	local := inttts.NewService(inttts.Deps{
		GetConfig:        inttts.DefaultConfig,
		KokoroCapability: func(context.Context) (string, string) { return "available", "" },
		SynthesizeAudio: func(context.Context, inttts.SynthesizeInput) (io.ReadCloser, string, error) {
			return io.NopCloser(strings.NewReader("fixture-local-audio")), "audio/mpeg", nil
		},
		Logger: logx.Std{},
	})
	chain := ttschain.NewChain(ttschain.Options{
		EnableBYOK:   true,
		EnableLocal:  true,
		Local:        ttschain.NewLocalProvider(local),
		EnableVrooli: true,
		BYOK: ttschain.NewBYOKProvider(map[string]ttschain.BYOKAdapter{
			"openrouter": &ttsmocks.FakeBYOK{IDStr: "openrouter", Available: true, Err: errors.New("upstream timeout")},
		}),
		Vrooli: ttschain.NewVrooliProvider(&ttsmocks.FakeVrooliClient{
			Available: true,
			SynthesizeFn: func(context.Context, string, string, ttschain.Request) (*ttschain.Result, error) {
				t.Error("automatic BYOK failure reached hosted synthesis")
				return nil, errors.New("unexpected hosted call")
			},
		}),
	})
	c := newServer(t, ttsH.Deps{Chain: chain})
	req := connect.NewRequest(&ttsv1.SynthesizeRequest{Text: "hi", Voice: "voice.feminine.warm"})
	req.Header().Set(envelope.HeaderBYOKKey, "sk-1")
	req.Header().Set(envelope.HeaderProvider, "openrouter")
	req.Header().Set(envelope.HeaderLPBSToken, "tok")
	res, err := c.Synthesize(context.Background(), req)
	require.NoError(t, err)
	got := res.Header().Get("x-audio-tools-fallback")
	require.Contains(t, got, "from=byok")
	require.Contains(t, got, "to=local")
	require.Contains(t, got, "reason=")
}

// TestTTS_Synthesize_FallbackHeader_AbsentWhenFirstTierServes asserts the
// header is not set when the first-priority tier serves the response.
func TestTTS_Synthesize_FallbackHeader_AbsentWhenFirstTierServes(t *testing.T) {
	chain := byokFixtureChain(&ttschain.Result{Audio: []byte("PCM"), ContentType: "audio/mpeg"}, nil)
	c := newServer(t, ttsH.Deps{Chain: chain})
	req := connect.NewRequest(&ttsv1.SynthesizeRequest{Text: "hi"})
	setBYOKFixture(req)
	res, err := c.Synthesize(context.Background(), req)
	require.NoError(t, err)
	require.Empty(t, res.Header().Get("x-audio-tools-fallback"))
}
