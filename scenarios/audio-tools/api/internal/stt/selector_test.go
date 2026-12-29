package stt_test

import (
	"context"
	"testing"
	"time"

	"audio-tools/internal/catalog"
	"audio-tools/internal/stt"
	"audio-tools/internal/stt/chain"
	sttstrategy "audio-tools/internal/stt/strategy"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
)

// TestSelectorMatrix asserts every cell of the compatibility matrix
// from docs/domains/stt/streaming-pipeline.md returns the documented
// (kind, error) pair. Adding a new strategy or trait shape requires
// adding a row here — the test is the source of truth for the matrix.
func TestSelectorMatrix(t *testing.T) {
	sel := stt.NewSelector(&sttmocks.FakeBatchExecutor{})

	cases := []struct {
		name     string
		traits   sttchain.ProviderTraits
		pref     stt.StrategyPreference
		mode     stt.StreamingMode
		wantKind sttchain.StrategyKind
		wantErr  error
	}{
		{
			// Auto prefers VADSegment on batch providers even when OverlapAgree
			// is whitelisted. VADSegment is the seamless default; OverlapAgree
			// remains reachable only via the explicit `overlap` preference while
			// its low-latency UX is being honed (2026-05-29).
			name:     "auto local batch with overlap eligible -> vad_segment (default 2026-05-29)",
			traits:   sttchain.ProviderTraits{Batch: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyVADSegment, sttchain.StrategyOverlapAgree}},
			pref:     stt.PreferenceAuto,
			mode:     stt.ModeAuto,
			wantKind: sttchain.StrategyVADSegment,
		},
		{
			name:     "auto local batch without overlap -> vad_segment",
			traits:   sttchain.ProviderTraits{Batch: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyVADSegment}},
			pref:     stt.PreferenceAuto,
			mode:     stt.ModeAuto,
			wantKind: sttchain.StrategyVADSegment,
		},
		{
			name:     "auto native stream -> passthrough",
			traits:   sttchain.ProviderTraits{Batch: true, Stream: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyVADSegment, sttchain.StrategyPassthrough}},
			pref:     stt.PreferenceAuto,
			mode:     stt.ModeAuto,
			wantKind: sttchain.StrategyPassthrough,
		},
		{
			name:     "explicit overlap on batch provider with whitelist",
			traits:   sttchain.ProviderTraits{Batch: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyVADSegment, sttchain.StrategyOverlapAgree}},
			pref:     stt.PreferenceOverlap,
			mode:     stt.ModeAuto,
			wantKind: sttchain.StrategyOverlapAgree,
		},
		{
			name:     "explicit vad on batch provider",
			traits:   sttchain.ProviderTraits{Batch: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyVADSegment}},
			pref:     stt.PreferenceVAD,
			mode:     stt.ModeAuto,
			wantKind: sttchain.StrategyVADSegment,
		},
		{
			name:     "mode=off forces BufferedFallback",
			traits:   sttchain.ProviderTraits{Batch: true, Stream: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyPassthrough}},
			pref:     stt.PreferenceAuto,
			mode:     stt.ModeOff,
			wantKind: sttchain.StrategyBuffered,
		},
		{
			name:     "passthrough requested on batch-only provider -> incompatible",
			traits:   sttchain.ProviderTraits{Batch: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyVADSegment}},
			pref:     stt.PreferencePassthrough,
			mode:     stt.ModeAuto,
			wantKind: sttchain.StrategyBuffered,
			wantErr:  stt.ErrIncompatibleStrategyProvider,
		},
		{
			name:     "overlap requested on streaming-only provider whitelist -> incompatible",
			traits:   sttchain.ProviderTraits{Batch: true, Stream: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyPassthrough}},
			pref:     stt.PreferenceOverlap,
			mode:     stt.ModeAuto,
			wantKind: sttchain.StrategyBuffered,
			wantErr:  stt.ErrIncompatibleStrategyProvider,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provs := []stt.ProviderEligibility{
				{Provider: sttmocks.NewFakeProvider(sttchain.TierLocal, tc.traits), Tier: sttchain.TierLocal, Available: true},
			}
			cfg := stt.StreamConfig{Mode: tc.mode, StrategyPreference: tc.pref}
			out, err := sel.Select(context.Background(), cfg, sttchain.StreamStart{}, provs)
			if tc.wantErr != nil && err != tc.wantErr {
				t.Fatalf("err: got=%v want=%v", err, tc.wantErr)
			}
			if tc.wantErr == nil && err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if out.Kind != tc.wantKind {
				t.Fatalf("kind: got=%s want=%s", out.Kind, tc.wantKind)
			}
		})
	}
}

func TestSelectorPassesExperimentNeuralVADThresholdIncludingZero(t *testing.T) {
	selector := stt.NewSelector(&sttmocks.FakeBatchExecutor{})
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{
		Batch: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyVADSegment},
	})
	selection, err := selector.Select(context.Background(), stt.StreamConfig{
		Mode: stt.ModeAuto, StrategyPreference: stt.PreferenceVAD,
		NeuralVADProbabilityThresholdSet: true, NeuralVADProbabilityThreshold: 0,
	}, sttchain.StreamStart{}, []stt.ProviderEligibility{{Provider: provider, Tier: sttchain.TierLocal, Available: true}})
	if err != nil {
		t.Fatal(err)
	}
	vad, ok := selection.Strategy.(*sttstrategy.VADSegmenter)
	if !ok {
		t.Fatalf("selected strategy = %T, want *VADSegmenter", selection.Strategy)
	}
	if !vad.SpeechActivityThresholdSet || vad.SpeechActivityThreshold != 0 {
		t.Fatalf("selected threshold = %g (set=%t), want explicitly set zero", vad.SpeechActivityThreshold, vad.SpeechActivityThresholdSet)
	}
}

// TestSelectorNoEligibleProvider asserts the selector returns
// BufferedFallback + ErrNoEligibleProvider when no provider is
// available — the Segmenter still produces a degraded event sequence
// rather than hanging.
func TestSelectorNoEligibleProvider(t *testing.T) {
	sel := stt.NewSelector(&sttmocks.FakeBatchExecutor{})
	cfg := stt.StreamConfig{Mode: stt.ModeAuto, StrategyPreference: stt.PreferenceAuto}
	out, err := sel.Select(context.Background(), cfg, sttchain.StreamStart{}, nil)
	if err != stt.ErrNoEligibleProvider {
		t.Fatalf("err: got=%v want=ErrNoEligibleProvider", err)
	}
	if out.Kind != sttchain.StrategyBuffered {
		t.Fatalf("kind: got=%s want=buffered_fallback", out.Kind)
	}
	if out.Strategy == nil {
		t.Fatalf("expected non-nil fallback strategy")
	}
}

// TestSelectorHonorsCanceledContextDuringEngineResolution pins the cancellation
// boundary: strategy eligibility asks the live resolver which engine is active,
// and that probe must inherit the session context. With a Background context it
// could keep probing for up to the resolver's 10s bound after the caller left.
func TestSelectorHonorsCanceledContextDuringEngineResolution(t *testing.T) {
	probeStarted := make(chan struct{}, 8)
	resolver := catalog.NewLiveResolver(func(ctx context.Context, _ ...string) ([]byte, error) {
		select {
		case probeStarted <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}, time.Hour)

	sel := stt.NewSelectorWithRegistry(&sttmocks.FakeBatchExecutor{}, nil, catalog.DefaultEngines())
	sel.EngineResolver = resolver

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = sel.Select(ctx, stt.StreamConfig{Mode: stt.ModeAuto}, sttchain.StreamStart{}, []stt.ProviderEligibility{
			{Provider: sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyVADSegment}}), Tier: sttchain.TierLocal, Available: true},
		})
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Select blocked on engine resolution after the session context was canceled")
	}
}

func TestSelectorLocalOnlySkipsRemoteAndMislabeledTiers(t *testing.T) {
	s := stt.NewSelector(&sttmocks.FakeBatchExecutor{})
	provider := func(tier sttchain.ProviderTier) sttchain.Provider {
		return sttmocks.NewFakeProvider(tier, sttchain.ProviderTraits{Batch: true})
	}
	bad := provider(sttchain.TierBYOK)
	local := provider(sttchain.TierLocal)
	candidates := []stt.ProviderEligibility{
		{Provider: bad, Tier: sttchain.TierBYOK, Available: true},
		{Provider: bad, Tier: sttchain.TierLocal, Available: true},
	}
	start := sttchain.StreamStart{LocalOnly: true}
	if _, err := s.Select(t.Context(), stt.Defaults(), start, candidates); err != stt.ErrNoEligibleProvider {
		t.Fatalf("remote candidate on local-only stream: %v", err)
	}
	candidates = append(candidates, stt.ProviderEligibility{Provider: local, Tier: sttchain.TierLocal, Available: true})
	got, err := s.Select(t.Context(), stt.Defaults(), start, candidates)
	if err != nil || got.Provider != local {
		t.Fatalf("expected local provider: %v, %v", got, err)
	}
}
