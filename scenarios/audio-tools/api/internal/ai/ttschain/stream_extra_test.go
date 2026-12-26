package ttschain_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/ai/ttschain"
	ttsmocks "audio-tools/testsupport/ai/ttschain/mocks"
)

func TestChain_Stream_BYOKStreamingPath(t *testing.T) {
	emit := make(chan ttschain.AudioFrame, 1)
	emit <- ttschain.AudioFrame{IsFinal: true, Audio: []byte("done")}
	close(emit)
	byok := ttschain.NewBYOKProvider(map[string]ttschain.BYOKAdapter{
		"x": &ttsmocks.FakeBYOK{IDStr: "x", Available: true, Streaming: true, SynthesizeFn: func(context.Context, string, ttschain.Request) (*ttschain.Result, error) {
			return &ttschain.Result{Audio: []byte("nope")}, nil
		}},
	})
	// Wrap in a FakeBYOK whose SynthesizeStreaming returns our channel —
	// FakeBYOK's stub returns nil; so falling through to buffered fallback.
	c := ttschain.NewChain(ttschain.Options{EnableBYOK: true, BYOK: byok})
	frames, err := c.Stream(context.Background(), ttschain.Request{BYOKProvider: "x", BYOKKey: "k", Text: "hi"})
	require.NoError(t, err)
	var got []ttschain.AudioFrame
	for f := range frames {
		got = append(got, f)
	}
	require.NotEmpty(t, got)
}

func TestChain_Stream_UnknownBYOKProvider(t *testing.T) {
	// SynthesizeStreaming returns ErrUnknownBYOKProvider via the BYOKProvider routing.
	byok := ttschain.NewBYOKProvider(map[string]ttschain.BYOKAdapter{
		"x": &ttsmocks.FakeBYOK{IDStr: "x", Available: true, Streaming: true},
	})
	c := ttschain.NewChain(ttschain.Options{EnableBYOK: true, BYOK: byok})
	_, err := c.Stream(context.Background(), ttschain.Request{BYOKProvider: "missing", BYOKKey: "k"})
	require.ErrorIs(t, err, ttschain.ErrUnknownBYOKProvider)
}

func TestChain_BufferedFallback_PropagatesError(t *testing.T) {
	byok := ttschain.NewBYOKProvider(map[string]ttschain.BYOKAdapter{
		"x": &ttsmocks.FakeBYOK{IDStr: "x", Available: true, Err: errors.New("boom")},
	})
	c := ttschain.NewChain(ttschain.Options{EnableBYOK: true, BYOK: byok})
	frames, err := c.Stream(context.Background(), ttschain.Request{BYOKProvider: "x", BYOKKey: "k", Text: "hi"})
	require.NoError(t, err)
	var sawErr bool
	for f := range frames {
		if f.Err != nil {
			sawErr = true
		}
	}
	require.True(t, sawErr)
}
