package duplex_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/duplex"
	"audio-tools/internal/session"
	"audio-tools/testsupport/duplexfixture"
)

type blockingSynth struct {
	started  chan struct{}
	finished chan struct{}
}

func (s blockingSynth) Start(ctx context.Context, _ duplex.Request, _ string) (duplex.SpeechStream, error) {
	close(s.started)
	<-ctx.Done()
	close(s.finished)
	return nil, ctx.Err()
}

type rejectingRecognizer struct{ starts atomic.Int32 }

func (r *rejectingRecognizer) Start(context.Context, duplex.Request) (duplex.RecognizerSession, error) {
	r.starts.Add(1)
	return nil, errors.New("recognizer offline")
}

// A new utterance must abort the old answer even before the first audio
// frame, including when opening the next recognizer fails.
func TestVoiceOnsetInterruptsPendingSynthesisBeforeRecognizerStartup(t *testing.T) {
	synth := blockingSynth{make(chan struct{}), make(chan struct{})}
	rec := new(rejectingRecognizer)
	chain := duplex.NewLocalChain(duplex.LocalChainConfig{Recognizer: rec, Synthesizer: synth})
	events := make(journeyEvents, 32)
	conn, err := chain.Open(t.Context(), duplex.Request{}, events)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SendText(t.Context(), "pending"))
	select {
	case <-synth.started:
	case <-time.After(time.Second):
		t.Fatal("synthesis never started")
	}
	for _, frame := range duplexfixture.EncodeToneSpeech("interrupt", -120, 0.25) {
		require.NoError(t, conn.SendAudio(t.Context(), session.AudioFrame{Bytes: frame}))
	}
	select {
	case <-synth.finished:
	case <-time.After(time.Second):
		t.Fatal("caller speech did not abort pending synthesis")
	}
	require.Eventually(t, func() bool { return rec.starts.Load() == 1 }, time.Second, time.Millisecond)
	require.NoError(t, conn.Close())
	for len(events) > 0 {
		event := <-events
		require.NotEqual(t, session.EventAudioOutput, event.Value.Type)
		if err := event.Value.ProviderError; err != nil {
			require.NotContains(t, err.Message, "context canceled")
		}
	}
}

func TestExplicitInterruptStopsUnheardTurn(t *testing.T) {
	synth := blockingSynth{make(chan struct{}), make(chan struct{})}
	chain := duplex.NewLocalChain(duplex.LocalChainConfig{Recognizer: duplexfixture.NewToneRecognizer(), Synthesizer: synth})
	route := chain.Route()
	registry, err := duplex.NewProviderRegistry(route.Registration(chain))
	require.NoError(t, err)
	coord, err := duplex.NewCoordinator(duplex.CoordinatorConfig{Registry: registry, Routes: []duplex.Route{route}})
	require.NoError(t, err)
	handle, err := coord.Open(t.Context(), duplex.Request{})
	require.NoError(t, err)
	defer handle.Close("test")
	require.NoError(t, handle.SendText(t.Context(), "pending"))
	select {
	case <-synth.started:
	case <-time.After(time.Second):
		t.Fatal("synthesis never started")
	}
	handle.BargeIn(session.BargeInExplicit)
	select {
	case <-synth.finished:
	case <-time.After(time.Second):
		t.Fatal("explicit stop did not abort pending synthesis")
	}
}
