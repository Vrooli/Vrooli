package tts_test

import (
	"context"
	"io"
	"strings"
	"testing"

	ttsH "audio-tools/handlers/tts"
	"audio-tools/internal/ai/ttschain"
	"audio-tools/internal/logx"
	inttts "audio-tools/internal/tts"
	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	ttsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/tts"
)

func TestEventReplayKeepsOriginalParagraphAfterResolvedVoiceMatch(t *testing.T) {
	cache := inttts.NewCache(1 << 20)
	const backend, voice = "kokoro", "af_heart"
	cache.Put(inttts.CacheKey{EventID: "event", Backend: backend, Voice: voice, Speed: 1, Version: "active"},
		[]byte("ambiguous older paragraph zero"), "audio/mpeg")
	svc := inttts.NewService(inttts.Deps{
		Logger: logx.Std{}, CacheBackend: backend, PutCache: cache.Put,
		KokoroCapability: func(context.Context) (string, string) { return "available", "" },
		SynthesizeAudio: func(_ context.Context, in inttts.SynthesizeInput) (io.ReadCloser, string, error) {
			return io.NopCloser(strings.NewReader(in.Input)), "audio/mpeg", nil
		},
	})
	local := ttschain.NewLocalProvider(svc)
	local.SetCacheBackend(backend)
	chain := ttschain.NewChain(ttschain.Options{Local: local, EnableLocal: true, LocalFirst: true})
	client := newServer2(t, ttsH.Deps{Cache: cache, CacheBackend: backend, Chain: chain})
	get := func(event string, index int32) *ttsv1.GetCacheResponse {
		t.Helper()
		resp, err := client.GetCache(t.Context(), connect.NewRequest(&ttsv1.GetCacheRequest{EventId: event, Voice: voice, Speed: 1, ChunkIndex: index}))
		require.NoError(t, err)
		return resp.Msg
	}
	require.False(t, get("event", 0).GetHit(), "misindexed legacy bytes must not replay")
	for _, streaming := range []bool{false, true} {
		event := "event"
		if streaming {
			event = "stream"
		}
		for i, words := range []string{"first paragraph", "different second paragraph"} {
			request := connect.NewRequest(&ttsv1.SynthesizeRequest{
				Text: words, EventId: event, Voice: voice, Speed: 1, ChunkIndex: int32(i),
			})
			if streaming {
				stream, err := client.SynthesizeStream(t.Context(), request)
				require.NoError(t, err)
				require.True(t, stream.Receive())
				require.Equal(t, words, string(stream.Msg().GetAudio()))
				require.False(t, stream.Receive())
				require.NoError(t, stream.Err())
				require.NoError(t, stream.Close())
			} else {
				resp, err := client.Synthesize(t.Context(), request)
				require.NoError(t, err)
				require.Equal(t, words, string(resp.Msg.GetAudio()))
			}
		}
		require.Equal(t, "first paragraph", string(get(event, 0).GetAudio()))
		require.Equal(t, "different second paragraph", string(get(event, 1).GetAudio()))
	}
}
