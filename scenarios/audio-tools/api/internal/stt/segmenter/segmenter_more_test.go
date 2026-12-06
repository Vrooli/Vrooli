package segmenter

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"audio-tools/internal/ai/sttchain"
	sttmocks "audio-tools/internal/ai/sttchain/mocks"
	"audio-tools/internal/stt"
	"audio-tools/internal/sttengine"
)

// drain pulls events into a slice until the channel closes.
func drain(events <-chan sttchain.StreamEvent) []sttchain.StreamEvent {
	var out []sttchain.StreamEvent
	for ev := range events {
		out = append(out, ev)
	}
	return out
}

func TestAutomaticRouteSelectsFirstApplicableEngine(t *testing.T) {
	registry := sttengine.Default()
	native := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Stream: true})
	batch := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
	executor := &sttmocks.FakeBatchExecutor{}
	for _, tt := range []struct {
		name, language, pinned, expected string
		preference                       stt.StrategyPreference
		nemotronUp                       bool
		cpuOnly                          bool
		whisperDown                      bool
		wantError                        error
	}{
		{name: "quality-ranked local engine available", language: "en-US", nemotronUp: true, expected: "whisper-local"},
		{name: "quality-ranked local engine wins on CPU placement", language: "en-US", nemotronUp: true, cpuOnly: true, expected: "whisper-local"},
		{name: "quality-ranked local engine available without accelerator", language: "en-US", expected: "whisper-local"},
		{name: "fallback when quality-ranked engine is unavailable", language: "en-US", whisperDown: true, expected: "sherpa-streaming"},
		{name: "language bypasses English fallback", language: "es-ES", expected: "whisper-local"},
		{name: "strategy bypasses ineligible streaming engines", nemotronUp: true, preference: stt.PreferenceVAD, expected: "whisper-local"},
		{name: "explicit pin stays fixed", pinned: "sherpa-streaming", nemotronUp: true, expected: "sherpa-streaming"},
		{name: "explicit incompatible pin fails", pinned: "sherpa-streaming", nemotronUp: true, preference: stt.PreferenceVAD, expected: "sherpa-streaming", wantError: stt.ErrIncompatibleStrategyProvider},
	} {
		t.Run(tt.name, func(t *testing.T) {
			engines := map[string]sttchain.Provider{"sherpa-streaming": native, "whisper-local": batch}
			if tt.whisperDown {
				delete(engines, "whisper-local")
			}
			if tt.nemotronUp {
				engines["nemotron-streaming"] = native
			}
			chain := sttchain.NewChain(sttchain.Options{LocalEngines: engines, EnableLocal: true, LocalFirst: true})
			resolver := sttengine.NewLiveResolver(func(_ context.Context, args ...string) ([]byte, error) {
				mode := "cpu"
				if !tt.cpuOnly && strings.Contains(strings.Join(args, " "), "nemotron-stt") {
					mode = "vulkan"
				}
				if args[1] == "acceleration" {
					return []byte(`{"selected":"` + mode + `","placement":{"state":"ok","observed":"` + mode + `"}}`), nil
				}
				return []byte(`{"installed":true,"running":true,"healthy":true,"resource":{"observed_mode":"` + mode + `","status_code":"ok"}}`), nil
			}, time.Minute)
			resolver.SetAvailability(func(_ context.Context, id string) bool { return engines[id] != nil })
			if _, err := resolver.Resolve(t.Context(), registry); err != nil {
				t.Fatal(err)
			}
			seg := New(Deps{Chain: chain, Registry: registry, EngineResolver: resolver, Selector: stt.NewSelectorWithRegistry(executor, nil, registry)})
			_, id, err := seg.selectRoute(context.Background(),
				sttchain.StreamStart{Language: tt.language}, stt.StreamConfig{EngineID: tt.pinned, StrategyPreference: tt.preference}, false)
			if !errors.Is(err, tt.wantError) || id != tt.expected {
				t.Fatalf("route = %q, error = %v; want %q, %v", id, err, tt.expected, tt.wantError)
			}
		})
	}
}

// TestSegmenter_NilGuard asserts the nil-Deps guard fires and emits a
// terminal Error+Done pair before returning. This is the early-return
// path that protects transports from a misconfigured factory.
func TestSegmenter_NilGuard(t *testing.T) {
	seg := New(Deps{})
	chunks := make(chan sttchain.AudioChunk)
	close(chunks)
	events := make(chan sttchain.StreamEvent, 4)
	err := seg.Run(context.Background(), sttchain.StreamStart{}, stt.StreamConfig{}, chunks, events)
	if err == nil {
		t.Fatal("expected error from nil-Deps guard")
	}
	out := drain(events)
	if len(out) != 2 {
		t.Fatalf("want 2 terminal events, got %d (%+v)", len(out), out)
	}
	if out[0].Kind != sttchain.StreamEventError || out[1].Kind != sttchain.StreamEventDone {
		t.Fatalf("want Error then Done; got %v / %v", out[0].Kind, out[1].Kind)
	}
}

// TestSegmenter_ContextCancel_PropagatesToStrategy confirms that when
// the supplied ctx is cancelled before chunks close, the BufferedFallback
// strategy observes it and emits Error(ctx.Err)+Done.
func TestSegmenter_ContextCancel_PropagatesToStrategy(t *testing.T) {
	exec := &sttmocks.FakeBatchExecutor{Result: &sttchain.Result{Text: "ignored"}}
	chain := sttchain.NewChain(sttchain.Options{})
	seg := New(Deps{Chain: chain, Selector: stt.NewSelector(exec)})

	ctx, cancel := context.WithCancel(context.Background())
	chunks := make(chan sttchain.AudioChunk) // never closed → strategy blocks
	events := make(chan sttchain.StreamEvent, 4)

	runDone := make(chan error, 1)
	go func() {
		runDone <- seg.Run(ctx, sttchain.StreamStart{}, stt.StreamConfig{Mode: stt.ModeOff}, chunks, events)
	}()

	cancel()

	select {
	case err := <-runDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("want ctx.Canceled, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancel")
	}

	out := drain(events)
	if len(out) != 2 {
		t.Fatalf("expected exactly Error+Done with nonterminal events suppressed, got %d (%+v)", len(out), out)
	}
	if out[0].Kind != sttchain.StreamEventError {
		t.Fatalf("first event should be Error, got %v", out[0].Kind)
	}
	if out[len(out)-1].Kind != sttchain.StreamEventDone {
		t.Fatalf("last event should be Done, got %v", out[len(out)-1].Kind)
	}
}

// TestSegmenter_ExecutorError surfaces as a StreamEventError followed by
// a terminal Done(FellBackToUnary=true) — proving the strategy's error
// path is plumbed through the segmenter's caller-visible channel.
func TestSegmenter_ExecutorError(t *testing.T) {
	exec := &sttmocks.FakeBatchExecutor{Err: errors.New("provider blew up")}
	chain := sttchain.NewChain(sttchain.Options{})
	seg := New(Deps{Chain: chain, Selector: stt.NewSelector(exec)})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	chunks := make(chan sttchain.AudioChunk, 1)
	chunks <- sttchain.AudioChunk{Audio: []byte{0x00}}
	close(chunks)

	events := make(chan sttchain.StreamEvent, 4)
	_ = seg.Run(ctx, sttchain.StreamStart{}, stt.StreamConfig{Mode: stt.ModeOff}, chunks, events)
	out := drain(events)
	if len(out) != 2 {
		t.Fatalf("want Error+Done, got %d (%+v)", len(out), out)
	}
	if out[0].Kind != sttchain.StreamEventError {
		t.Fatalf("first event should be Error, got %v", out[0].Kind)
	}
	if out[1].Kind != sttchain.StreamEventDone {
		t.Fatalf("second event should be Done, got %v", out[1].Kind)
	}
	if out[1].Done == nil || !out[1].Done.FellBackToUnary {
		t.Fatalf("Done.FellBackToUnary should be true on buffered-fallback error path: %+v", out[1].Done)
	}
}

// TestSegmenter_ModeOffShortCircuit confirms that StreamConfig.Mode=off
// drives the selector to BufferedFallback even when the chain has no
// providers, and the executor's canned Result reaches the consumer.
func TestSegmenter_ModeOffShortCircuit(t *testing.T) {
	exec := &sttmocks.FakeBatchExecutor{Result: &sttchain.Result{Text: "tldr"}}
	chain := sttchain.NewChain(sttchain.Options{})
	seg := New(Deps{Chain: chain, Selector: stt.NewSelector(exec)})

	chunks := make(chan sttchain.AudioChunk, 1)
	chunks <- sttchain.AudioChunk{Audio: []byte{0x01}}
	close(chunks)
	events := make(chan sttchain.StreamEvent, 4)

	_ = seg.Run(context.Background(), sttchain.StreamStart{}, stt.StreamConfig{Mode: stt.ModeOff}, chunks, events)
	out := drain(events)
	if len(out) == 0 {
		t.Fatal("expected events from mode=off short-circuit")
	}
	last := out[len(out)-1]
	if last.Kind != sttchain.StreamEventDone || last.Done == nil || last.Done.FinalText != "tldr" {
		t.Fatalf("want Done.FinalText=tldr, got %+v", last)
	}
}

func TestSegmenter_AutoFailsClosedWithoutStreamingProvider(t *testing.T) {
	run := false
	exec := &sttmocks.FakeBatchExecutor{ExecuteFn: func(context.Context, sttchain.Request) (*sttchain.Result, error) {
		run = true
		return &sttchain.Result{Text: "must not run"}, nil
	}}
	chain := sttchain.NewChain(sttchain.Options{})
	seg := New(Deps{Chain: chain, Selector: stt.NewSelector(exec)})

	chunks := make(chan sttchain.AudioChunk)
	close(chunks)
	events := make(chan sttchain.StreamEvent, 4)
	err := seg.Run(context.Background(), sttchain.StreamStart{}, stt.StreamConfig{Mode: stt.ModeAuto}, chunks, events)
	if !errors.Is(err, stt.ErrNoEligibleProvider) {
		t.Fatalf("want ErrNoEligibleProvider, got %v", err)
	}
	out := drain(events)
	if len(out) != 2 || out[0].Kind != sttchain.StreamEventError || out[1].Kind != sttchain.StreamEventDone {
		t.Fatalf("want Error+Done, got %+v", out)
	}
	if out[1].Done == nil || out[1].Done.FellBackToUnary {
		t.Fatalf("strict auto failure must not claim unary fallback: %+v", out[1].Done)
	}
	if run {
		t.Fatal("strict auto failure must not invoke unary executor")
	}
}
