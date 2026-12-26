package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestResolvePrefersAvailableNativeStreamingEngine(t *testing.T) {
	r := NewEngineRegistry(Manifest{Engines: []Engine{
		{ID: "buffered", Provides: Provides{NativeStreaming: false}},
		{ID: "native", Provides: Provides{NativeStreaming: true}},
	}, SelectionPolicy: EngineSelectionPolicy{RankedPreferences: []string{"native_streaming"}}})
	resolution, err := r.Resolve(func(string) bool { return true })
	if err != nil || resolution.Selected != "native" {
		t.Fatalf("resolution = %+v, err=%v; want native", resolution, err)
	}
	if !resolution.Candidates[1].Selected || resolution.Candidates[0].Verdict != "candidate" {
		t.Fatalf("candidates = %+v, want selected and retained candidate", resolution.Candidates)
	}
}

func TestResolvePrefersDeclaredRecognitionQualityBeforeNativeStreaming(t *testing.T) {
	registry := NewEngineRegistry(Manifest{
		Engines: []Engine{
			{ID: "whisper-local", Kind: EngineKindLocalResource},
			{ID: "sherpa-streaming", Kind: EngineKindLocalResource, Provides: Provides{NativeStreaming: true}},
		},
		SelectionPolicy: EngineSelectionPolicy{
			RankedPreferences:       []string{"recognition_quality", "native_streaming"},
			RecognitionQualityOrder: []string{"whisper-local", "sherpa-streaming"},
		},
	})

	serviceable := EngineFacts{PlatformSupported: true, Installed: true, Running: true, Healthy: true, WorkloadCapable: true}
	resolution, err := registry.ResolveFacts(map[string]EngineFacts{
		"whisper-local":    serviceable,
		"sherpa-streaming": serviceable,
	})
	require.NoError(t, err)
	require.Equal(t, "whisper-local", resolution.Selected)
	require.Contains(t, resolution.Candidates[0].Reason, "recognition_quality")
}

func TestResolveFallsBackWhenHighestQualityEngineIsUnavailable(t *testing.T) {
	registry := NewEngineRegistry(Manifest{
		Engines: []Engine{
			{ID: "whisper-local", Kind: EngineKindLocalResource},
			{ID: "sherpa-streaming", Kind: EngineKindLocalResource, Provides: Provides{NativeStreaming: true}},
		},
		SelectionPolicy: EngineSelectionPolicy{
			RankedPreferences:       []string{"recognition_quality", "native_streaming"},
			RecognitionQualityOrder: []string{"whisper-local", "sherpa-streaming"},
		},
	})

	serviceable := EngineFacts{PlatformSupported: true, Installed: true, Running: true, Healthy: true, WorkloadCapable: true}
	resolution, err := registry.ResolveFacts(map[string]EngineFacts{
		"whisper-local":    {},
		"sherpa-streaming": serviceable,
	})
	require.NoError(t, err)
	require.Equal(t, "sherpa-streaming", resolution.Selected)
}

func TestResolveRejectsUnavailableAndReturnsTypedNoEngine(t *testing.T) {
	r := NewEngineRegistry(Manifest{Engines: []Engine{{ID: "only"}}})
	resolution, err := r.Resolve(func(string) bool { return false })
	if !errors.Is(err, ErrNoServiceableEngine) {
		t.Fatalf("err = %v, want ErrNoServiceableEngine", err)
	}
	if resolution.Candidates[0].Verdict != "rejected" || resolution.Candidates[0].Reason == "" {
		t.Fatalf("candidates = %+v, want rejected reason", resolution.Candidates)
	}
	require.Equal(t, "not_serviceable: provider health reports unavailable", resolution.Candidates[0].Reason)
	require.NotContains(t, resolution.Candidates[0].Reason, "not_installed")
}

func TestResolveFactsWorkedExamples(t *testing.T) {
	r := NewEngineRegistry(Manifest{
		Engines: []Engine{
			{ID: "buffered", Provides: Provides{NativeStreaming: false}},
			{ID: "native", Provides: Provides{NativeStreaming: true}},
		},
		SelectionPolicy: EngineSelectionPolicy{
			HardFilters:       []string{"platform_supported", "resource_serviceable"},
			RankedPreferences: []string{"accelerated"},
			TiebreakRank:      []string{"manifest_order"},
		},
	})
	base := map[string]EngineFacts{
		"buffered": {PlatformSupported: true, Installed: true, Running: true, Healthy: true},
		"native":   {PlatformSupported: true, Installed: true, Running: true, Healthy: true, Accelerated: true},
	}
	resolution, err := r.ResolveFacts(base)
	require.NoError(t, err)
	require.Equal(t, "native", resolution.Selected)

	noGPU := map[string]EngineFacts{
		"buffered": base["buffered"],
		"native":   base["native"],
	}
	noGPU["native"] = EngineFacts{PlatformSupported: true, Installed: true, Running: true, Healthy: true}
	resolution, err = r.ResolveFacts(noGPU)
	require.NoError(t, err)
	require.Equal(t, "buffered", resolution.Selected, "manifest order is the tiebreak when neither candidate is accelerated")

	windows := map[string]EngineFacts{
		"buffered": {PlatformSupported: true, Installed: true, Running: true, Healthy: true, Accelerated: true},
		"native":   {PlatformSupported: false, Installed: true, Running: true, Healthy: true, Accelerated: true},
	}
	resolution, err = r.ResolveFacts(windows)
	require.NoError(t, err)
	require.Equal(t, "buffered", resolution.Selected)
	require.Contains(t, resolution.Candidates[1].Reason, "platform_unsupported")

	macOS := map[string]EngineFacts{
		"buffered": {PlatformSupported: false},
		"native":   {PlatformSupported: false},
	}
	_, err = r.ResolveFacts(macOS)
	require.ErrorIs(t, err, ErrNoServiceableEngine)
}

func TestResolveFactsAppliesDeclaredWorkloadFilter(t *testing.T) {
	r := NewEngineRegistry(Manifest{
		Engines:         []Engine{{ID: "stream-only"}, {ID: "batch"}},
		SelectionPolicy: EngineSelectionPolicy{HardFilters: []string{"workload_capable"}},
	})
	resolution, err := r.ResolveFacts(map[string]EngineFacts{
		"stream-only": {WorkloadCapable: false},
		"batch":       {WorkloadCapable: true},
	})
	require.NoError(t, err)
	require.Equal(t, "batch", resolution.Selected)
	require.Contains(t, resolution.Candidates[0].Reason, "workload_capable=false")
}

func TestLiveResolverCachesControlPlaneFacts(t *testing.T) {
	var calls atomic.Int32
	r := NewLiveResolver(func(context.Context, ...string) ([]byte, error) {
		calls.Add(1)
		return []byte(`{"installed":true,"running":true,"healthy":true,"status_code":"ok","resource":{"observed_mode":"cpu"}}`), nil
	}, time.Minute)
	registry := NewEngineRegistry(Manifest{Engines: []Engine{{ID: "engine", Kind: EngineKindLocalResource, Resource: "resource"}}})
	_, err := r.Resolve(context.Background(), registry)
	require.NoError(t, err)
	_, err = r.Resolve(context.Background(), registry)
	require.NoError(t, err)
	require.Equal(t, int32(2), calls.Load(), "one status and one accelerator observation per engine")
	r.Invalidate()
	_, err = r.Resolve(context.Background(), registry)
	require.NoError(t, err)
	require.Equal(t, int32(4), calls.Load())
}

func TestLiveResolverAdmissionDoesNotWaitForColdInventory(t *testing.T) {
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	resolver := NewLiveResolver(func(ctx context.Context, args ...string) ([]byte, error) {
		started <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if len(args) > 1 && args[1] == "acceleration" {
			return []byte(`{"selected":"cpu","placement":{"state":"ok"}}`), nil
		}
		return []byte(`{"installed":true,"running":true,"healthy":true,"status_code":"ok","resource":{"observed_mode":"cpu"}}`), nil
	}, time.Minute)
	registry := NewEngineRegistry(Manifest{Engines: []Engine{{ID: "engine", Kind: EngineKindLocalResource, Resource: "resource"}}})

	startedAt := time.Now()
	resolution, err := resolver.ResolveForAdmission(context.Background(), registry)
	if !errors.Is(err, ErrNoServiceableEngine) {
		t.Fatalf("cold admission error = %v, want ErrNoServiceableEngine", err)
	}
	if resolution.Selected != "" {
		t.Fatalf("cold admission selected %q before inventory was known", resolution.Selected)
	}
	if elapsed := time.Since(startedAt); elapsed > 100*time.Millisecond {
		t.Fatalf("cold admission blocked for %s", elapsed)
	}
	for range 2 {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("coalesced cold inventory probes did not start")
		}
	}
	close(release)

	deadline := time.Now().Add(time.Second)
	for {
		resolution, err = resolver.ResolveForAdmission(context.Background(), registry)
		if err == nil && resolution.Selected == "engine" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("refreshed admission = %+v, %v", resolution, err)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestLiveResolverCachesPartialManagedInventory(t *testing.T) {
	registry := DefaultEngines()
	resolver := NewLiveResolver(func(_ context.Context, args ...string) ([]byte, error) {
		if args[1] == "acceleration" {
			return []byte(`{"selected":"cpu","placement":{"state":"ok"}}`), nil
		}
		switch args[2] {
		case "nemotron-stt":
			return []byte(`{"installed":true,"running":true,"healthy":true,"status_code":"ok","resource":{"observed_mode":"vulkan"}}`), nil
		case "whisper":
			return []byte(`{"installed":`), nil
		default:
			return nil, errors.New("resource inventory unavailable")
		}
	}, time.Minute)
	resolver.SetAvailability(func(context.Context, string) bool { return true })

	// The initial admission can use Sherpa while the managed inventory warms.
	resolution, err := resolver.ResolveForAdmission(t.Context(), registry)
	require.NoError(t, err)
	require.Equal(t, "sherpa-streaming", resolution.Selected)

	require.Eventually(t, func() bool {
		resolution, err = resolver.ResolveForAdmission(t.Context(), registry)
		return err == nil && resolution.Selected == "nemotron-streaming"
	}, time.Second, time.Millisecond)
	require.Equal(t, []string{"nemotron-streaming", "sherpa-streaming"}, resolution.RankedEngineIDs)
}

func TestLiveResolverKeepsManagedInventoryFreshWhileIdle(t *testing.T) {
	const ttl = 50 * time.Millisecond
	var blockStatus atomic.Bool
	blocked, canceled := make(chan struct{}), make(chan struct{})
	resolver := NewLiveResolver(func(ctx context.Context, args ...string) ([]byte, error) {
		if args[1] == "acceleration" {
			return []byte(`{"selected":"cpu","placement":{"state":"ok"}}`), nil
		}
		if args[2] == "nemotron-stt" && blockStatus.Load() {
			close(blocked)
			<-ctx.Done()
			close(canceled)
			return nil, ctx.Err()
		}
		return []byte(`{"installed":true,"running":true,"healthy":true,"status_code":"ok","resource":{"observed_mode":"vulkan"}}`), nil
	}, ttl)
	resolver.SetAvailability(func(_ context.Context, id string) bool {
		return id == "nemotron-streaming" || id == "sherpa-streaming"
	})
	registry := DefaultEngines()
	lifetime, stop := context.WithCancel(t.Context())
	defer stop()
	resolver.StartInventoryRefresh(lifetime, registry)

	require.Eventually(t, func() bool {
		resolver.mu.Lock()
		defer resolver.mu.Unlock()
		return !resolver.checked.IsZero()
	}, time.Second, time.Millisecond)
	// Stay idle past the stale admission bound before the first request.
	time.Sleep((staleInventoryMaxAge + 1) * ttl)
	resolution, err := resolver.ResolveForAdmission(t.Context(), registry)
	require.NoError(t, err)
	require.Equal(t, "nemotron-streaming", resolution.Selected)

	require.Eventually(t, func() bool {
		resolver.mu.Lock()
		defer resolver.mu.Unlock()
		return !resolver.refreshing
	}, time.Second, time.Millisecond)
	blockStatus.Store(true)
	select {
	case <-blocked:
	case <-time.After(time.Second):
		t.Fatal("periodic inventory probe did not start")
	}
	stop()
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("inventory probe outlived the service")
	}
}

func TestLiveResolverRejectsNilRequestContext(t *testing.T) {
	registry := NewEngineRegistry(Manifest{Engines: []Engine{{ID: "engine"}}})
	if _, err := NewLiveResolver(nil, time.Minute).Resolve(nil, registry); err == nil {
		t.Fatal("Resolve(nil) unexpectedly substituted an uncancelable context")
	}
}

func TestLiveResolverUsesBoundedProviderLivenessWhileExpiredInventoryRefreshes(t *testing.T) {
	var calls atomic.Int32
	refreshStarted := make(chan struct{}, 2)
	releaseRefresh := make(chan struct{})
	defer close(releaseRefresh)
	resolver := NewLiveResolver(func(ctx context.Context, args ...string) ([]byte, error) {
		if calls.Add(1) > 2 {
			refreshStarted <- struct{}{}
			select {
			case <-releaseRefresh:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if len(args) > 1 && args[0] == "resource" && args[1] == "acceleration" {
			return []byte(`{"selected":"cpu","placement":{"state":"ok"}}`), nil
		}
		return []byte(`{"installed":true,"running":true,"healthy":true,"status_code":"ok","resource":{"observed_mode":"cpu"}}`), nil
	}, 100*time.Millisecond)
	resolver.SetAvailability(func(context.Context, string) bool { return true })
	registry := NewEngineRegistry(Manifest{Engines: []Engine{{ID: "engine", Kind: EngineKindLocalResource, Resource: "resource", Strategies: []string{"passthrough"}}}})

	if resolution, err := resolver.Resolve(context.Background(), registry); err != nil || resolution.Selected != "engine" {
		t.Fatalf("initial Resolve() = %+v, %v", resolution, err)
	}
	resolver.mu.Lock()
	resolver.checked = time.Now().Add(-150 * time.Millisecond)
	resolver.mu.Unlock()

	started := time.Now()
	if resolution, err := resolver.Resolve(context.Background(), registry); err != nil || resolution.Selected != "engine" {
		t.Fatalf("stale Resolve() = %+v, %v", resolution, err)
	}
	for range 2 {
		select {
		case <-refreshStarted:
		case <-time.After(time.Second):
			resolver.mu.Lock()
			defer resolver.mu.Unlock()
			t.Fatalf("background inventory refresh did not start (calls=%d age=%s refreshing=%t cached=%t)", calls.Load(), time.Since(resolver.checked), resolver.refreshing, resolver.facts != nil)
		}
	}
	for range 5 {
		if resolution, err := resolver.Resolve(context.Background(), registry); err != nil || resolution.Selected != "engine" {
			t.Fatalf("coalesced stale Resolve() = %+v, %v", resolution, err)
		}
	}
	if elapsed := time.Since(started); elapsed > 400*time.Millisecond {
		t.Fatalf("expired-cache admission blocked for %s", elapsed)
	}
	if got := calls.Load(); got != 4 {
		t.Fatalf("control-plane probe count = %d, want one coalesced two-probe refresh plus the initial probes", got)
	}
}

func TestLiveResolverSelectsDegradedProviderConfirmedEngineWhenInventoryExceedsFreshnessBound(t *testing.T) {
	var calls atomic.Int32
	refreshStarted := make(chan struct{}, 2)
	releaseRefresh := make(chan struct{})
	resolver := NewLiveResolver(func(ctx context.Context, args ...string) ([]byte, error) {
		if calls.Add(1) > 2 {
			refreshStarted <- struct{}{}
			select {
			case <-releaseRefresh:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if len(args) > 1 && args[1] == "acceleration" {
			return []byte(`{"selected":"cpu","placement":{"state":"ok"}}`), nil
		}
		return []byte(`{"installed":true,"running":true,"healthy":true,"status_code":"ok","resource":{"observed_mode":"cpu"}}`), nil
	}, time.Minute)
	resolver.SetAvailability(func(context.Context, string) bool { return true })
	registry := NewEngineRegistry(Manifest{Engines: []Engine{{ID: "engine", Kind: EngineKindLocalResource, Resource: "resource", Strategies: []string{"passthrough"}}}})
	if initial, err := resolver.Resolve(context.Background(), registry); err != nil || initial.Selected != "engine" || initial.Degraded {
		t.Fatalf("initial Resolve() = %+v, %v; want fresh non-degraded engine", initial, err)
	}
	resolver.mu.Lock()
	resolver.checked = time.Now().Add(-3 * time.Minute)
	resolver.mu.Unlock()

	started := time.Now()
	resolution, err := resolver.Resolve(context.Background(), registry)
	if err != nil {
		t.Fatalf("over-age Resolve() error = %v, want degraded provider-confirmed selection", err)
	}
	if resolution.Selected != "engine" || !resolution.Degraded {
		t.Fatalf("over-age Resolve() selected %q degraded=%t, want engine degraded", resolution.Selected, resolution.Degraded)
	}
	require.Contains(t, resolution.Candidates[0].Reason, "degraded")
	require.Contains(t, resolution.Candidates[0].Reason, "provider liveness confirmed")
	if elapsed := time.Since(started); elapsed > 100*time.Millisecond {
		t.Fatalf("over-age admission synchronously waited for inventory refresh: %s", elapsed)
	}
	for range 2 {
		select {
		case <-refreshStarted:
		case <-time.After(time.Second):
			t.Fatal("over-age inventory refresh did not start asynchronously")
		}
	}
	close(releaseRefresh)
	deadline := time.Now().Add(time.Second)
	for {
		resolver.mu.Lock()
		fresh := resolver.checked.After(time.Now().Add(-time.Minute))
		resolver.mu.Unlock()
		if fresh {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("released inventory refresh did not publish fresh facts")
		}
		time.Sleep(time.Millisecond)
	}
	resolution, err = resolver.Resolve(context.Background(), registry)
	if err != nil || resolution.Selected != "engine" || resolution.Degraded {
		t.Fatalf("fresh Resolve() = %+v, %v; want non-degraded engine selected after refresh", resolution, err)
	}
}

func TestLiveResolverStaleInventoryPrefersLiveManagedEngineOverAttachOnlyFallback(t *testing.T) {
	var calls atomic.Int32
	refreshStarted := make(chan struct{}, 8)
	releaseRefresh := make(chan struct{})
	resolver := NewLiveResolver(func(ctx context.Context, args ...string) ([]byte, error) {
		if calls.Add(1) > 6 {
			select {
			case refreshStarted <- struct{}{}:
			default:
			}
			select {
			case <-releaseRefresh:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if len(args) > 1 && args[1] == "acceleration" {
			return []byte(`{"selected":"cpu","placement":{"state":"ok"}}`), nil
		}
		return []byte(`{"installed":true,"running":true,"healthy":true,"status_code":"ok","resource":{"observed_mode":"cpu"}}`), nil
	}, time.Minute)
	resolver.SetAvailability(func(context.Context, string) bool { return true })
	registry := DefaultEngines()

	initial, err := resolver.Resolve(context.Background(), registry)
	require.NoError(t, err)
	require.Equal(t, "whisper-local", initial.Selected)
	require.False(t, initial.Degraded)

	resolver.mu.Lock()
	resolver.checked = time.Now().Add(-3 * time.Minute)
	resolver.mu.Unlock()

	// Stale control-plane facts must not silently promote the attach-only
	// Sherpa fallback while the higher-ranked managed Whisper engine is still
	// live; the choice is kept, marked degraded, and a refresh is backgrounded.
	resolution, err := resolver.Resolve(context.Background(), registry)
	require.NoError(t, err)
	require.Equal(t, "whisper-local", resolution.Selected)
	require.True(t, resolution.Degraded)
	var whisperCandidate Candidate
	for _, candidate := range resolution.Candidates {
		if candidate.Engine.ID == "whisper-local" {
			whisperCandidate = candidate
		}
	}
	require.Equal(t, "selected", whisperCandidate.Verdict)
	require.Contains(t, whisperCandidate.Reason, "degraded")
	require.Contains(t, whisperCandidate.Reason, "stale")
	for range 2 {
		select {
		case <-refreshStarted:
		case <-time.After(time.Second):
			t.Fatal("over-age inventory refresh did not start asynchronously")
		}
	}
	close(releaseRefresh)
}

func TestLiveResolverStaleInventoryFailsClosedWithoutProviderLiveness(t *testing.T) {
	var calls atomic.Int32
	refreshStarted := make(chan struct{}, 8)
	releaseRefresh := make(chan struct{})
	resolver := NewLiveResolver(func(ctx context.Context, args ...string) ([]byte, error) {
		if calls.Add(1) > 8 {
			select {
			case refreshStarted <- struct{}{}:
			default:
			}
			select {
			case <-releaseRefresh:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if len(args) > 1 && args[1] == "acceleration" {
			return []byte(`{"selected":"cpu","placement":{"state":"ok"}}`), nil
		}
		return []byte(`{"installed":true,"running":true,"healthy":true,"status_code":"ok","resource":{"observed_mode":"cpu"}}`), nil
	}, time.Minute)
	registry := DefaultEngines()
	if _, err := resolver.Resolve(context.Background(), registry); err != nil {
		t.Fatal(err)
	}
	resolver.mu.Lock()
	resolver.checked = time.Now().Add(-3 * time.Minute)
	resolver.mu.Unlock()

	resolution, err := resolver.Resolve(context.Background(), registry)
	require.ErrorIs(t, err, ErrNoServiceableEngine, "stale inventory without provider liveness must fail closed")
	require.Empty(t, resolution.Selected)
	for range 2 {
		select {
		case <-refreshStarted:
		case <-time.After(time.Second):
			t.Fatal("over-age inventory refresh did not start asynchronously")
		}
	}
	close(releaseRefresh)
}

func TestLiveResolverStaleInventoryRejectsManagedEngineWhoseProviderLivenessFails(t *testing.T) {
	var calls atomic.Int32
	refreshStarted := make(chan struct{}, 8)
	releaseRefresh := make(chan struct{})
	resolver := NewLiveResolver(func(ctx context.Context, args ...string) ([]byte, error) {
		if calls.Add(1) > 6 {
			select {
			case refreshStarted <- struct{}{}:
			default:
			}
			select {
			case <-releaseRefresh:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if len(args) > 1 && args[1] == "acceleration" {
			return []byte(`{"selected":"cpu","placement":{"state":"ok"}}`), nil
		}
		return []byte(`{"installed":true,"running":true,"healthy":true,"status_code":"ok","resource":{"observed_mode":"cpu"}}`), nil
	}, time.Minute)
	var whisperLive atomic.Bool
	whisperLive.Store(true)
	resolver.SetAvailability(func(_ context.Context, id string) bool {
		if id == "whisper-local" {
			return whisperLive.Load()
		}
		return true
	})
	registry := DefaultEngines()
	initial, err := resolver.Resolve(context.Background(), registry)
	require.NoError(t, err)
	require.Equal(t, "whisper-local", initial.Selected)

	resolver.mu.Lock()
	resolver.checked = time.Now().Add(-3 * time.Minute)
	resolver.mu.Unlock()
	whisperLive.Store(false)

	resolution, err := resolver.Resolve(context.Background(), registry)
	require.NoError(t, err)
	require.Equal(t, "sherpa-streaming", resolution.Selected, "a stale managed engine must not be kept after provider liveness fails")
	require.False(t, resolution.Degraded, "attach-only fallback admitted on live provider evidence is not degraded")
	for range 2 {
		select {
		case <-refreshStarted:
		case <-time.After(time.Second):
			t.Fatal("over-age inventory refresh did not start asynchronously")
		}
	}
	close(releaseRefresh)
}

func TestLiveResolverInvalidationWinsOverInFlightBackgroundRefresh(t *testing.T) {
	refreshStarted := make(chan struct{}, 2)
	releaseRefresh := make(chan struct{})
	var ordinaryCalls atomic.Int32
	resolver := NewLiveResolver(func(ctx context.Context, args ...string) ([]byte, error) {
		isRefresh, _ := ctx.Value("background-refresh").(bool)
		if isRefresh {
			refreshStarted <- struct{}{}
			select {
			case <-releaseRefresh:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if len(args) > 1 && args[0] == "resource" && args[1] == "acceleration" {
			mode := "cuda"
			if isRefresh {
				mode = "cpu"
			}
			return []byte(fmt.Sprintf(`{"selected":%q,"placement":{"state":"ok"}}`, mode)), nil
		}
		ordinaryCalls.Add(1)
		return []byte(`{"installed":true,"running":true,"healthy":true,"status_code":"ok","resource":{"observed_mode":"cuda"}}`), nil
	}, time.Minute)
	resolver.SetAvailability(func(context.Context, string) bool { return true })
	registry := NewEngineRegistry(Manifest{Engines: []Engine{{ID: "engine", Kind: EngineKindLocalResource, Resource: "resource", Strategies: []string{"passthrough"}}}})
	require.NoError(t, func() error { _, err := resolver.Resolve(context.Background(), registry); return err }())

	// Age the snapshot and trigger a held background refresh. Invalidation and
	// the next cold Resolve then publish a newer snapshot before that refresh ends.
	resolver.mu.Lock()
	resolver.checked = time.Now().Add(-90 * time.Second)
	resolver.mu.Unlock()
	refreshCtx := context.WithValue(context.Background(), "background-refresh", true)
	_, err := resolver.Resolve(refreshCtx, registry)
	require.NoError(t, err)
	for range 2 {
		select {
		case <-refreshStarted:
		case <-time.After(time.Second):
			t.Fatal("background refresh probes did not start")
		}
	}

	resolver.Invalidate()
	_, err = resolver.Resolve(context.Background(), registry)
	require.NoError(t, err)
	resolver.mu.Lock()
	require.True(t, resolver.facts["engine"].Accelerated, "post-invalidation observation should publish CUDA facts")
	resolver.mu.Unlock()

	close(releaseRefresh)
	deadline := time.Now().Add(time.Second)
	for {
		resolver.mu.Lock()
		refreshing := resolver.refreshing
		accelerated := resolver.facts["engine"].Accelerated
		resolver.mu.Unlock()
		if !refreshing {
			require.True(t, accelerated, "obsolete refresh must not overwrite post-invalidation facts")
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("background refresh did not finish")
		}
		time.Sleep(time.Millisecond)
	}
	require.GreaterOrEqual(t, ordinaryCalls.Load(), int32(2), "initial and cold observations should each run a control-plane status probe")
}

func TestLiveResolverAcceptsHealthyLifecycleStatusWhenStatusCodeIsAbsent(t *testing.T) {
	var calls atomic.Int32
	r := NewLiveResolver(func(_ context.Context, args ...string) ([]byte, error) {
		calls.Add(1)
		if args[0] == "resource" && args[1] == "acceleration" {
			return []byte(`{"selected":"cuda","placement":{"state":"ok"}}`), nil
		}
		return []byte(`{"installed":true,"running":true,"healthy":true,"status":"healthy","resource":{"observed_mode":"cuda"}}`), nil
	}, time.Minute)
	registry := NewEngineRegistry(Manifest{Engines: []Engine{{ID: "engine", Kind: EngineKindLocalResource, Resource: "resource", Strategies: []string{"passthrough"}}}})
	resolution, err := r.Resolve(context.Background(), registry)
	require.NoError(t, err)
	require.Equal(t, "engine", resolution.Selected)
}

func TestResolverSourceDoesNotBranchOnEngineIdentifiers(t *testing.T) {
	raw, err := os.ReadFile("engine_registry.go")
	require.NoError(t, err)
	source := string(raw)
	for _, id := range []string{"whisper-local", "kyutai"} {
		require.NotContains(t, source, "\""+id+"\"", "resolver must remain manifest-driven")
	}
}

// TestEmbeddedManifestValid asserts the checked-in manifest loads + passes the
// cross-field invariants.
func TestEmbeddedManifestValid(t *testing.T) {
	r := DefaultEngines()
	require.NotEmpty(t, r.Engines())
	_, _, ok := r.ActiveSpeakerMethod()
	require.True(t, ok, "active speaker method must resolve")
}

// TestEmbeddedManifestDeclaresSherpaStreaming pins the native streaming engine
// the provider catalogue represents as sherpa-stt.
func TestEmbeddedManifestDeclaresSherpaStreaming(t *testing.T) {
	engine, ok := DefaultEngines().Engine("sherpa-streaming")
	require.True(t, ok, "manifest must declare sherpa-streaming")
	require.Equal(t, EngineKindLocalResource, engine.Kind)
	require.Equal(t, "sherpa-onnx", engine.Resource)
	require.True(t, engine.Provides.NativeStreaming)
	require.True(t, engine.Provides.LowFootprint)
	require.False(t, engine.Provides.BuiltinVad)
	require.Empty(t, engine.Provides.ConfidenceSignals)
	require.False(t, engine.Provides.WordTimestamps)
	require.True(t, engine.Requires.PCM16kMono)
	require.Equal(t, []string{"passthrough"}, engine.Strategies)
}

// TestSchemaJSONIsValidJSON guards against a malformed schema doc.
func TestSchemaJSONIsValidJSON(t *testing.T) {
	var v any
	require.NoError(t, json.Unmarshal(engineSchemaJSON, &v))
}

// TestManifestStrategiesAreKnown asserts every strategy every engine lists is a
// real StrategyKind.
func TestManifestStrategiesAreKnown(t *testing.T) {
	r := DefaultEngines()
	for _, e := range r.Engines() {
		for _, s := range e.Strategies {
			_, ok := knownStrategies[s]
			require.Truef(t, ok, "engine %q lists unknown strategy %q", e.ID, s)
		}
	}
}

// TestLocalResourceEnginesDeclaredInServiceJSON asserts lifecycle-managed
// local_resource engines appear in dependencies.resources. Explicit attach-only
// runtimes are externally managed and must remain outside scenario lifecycle.
func TestLocalResourceEnginesDeclaredInServiceJSON(t *testing.T) {
	declared := serviceResourceDeps(t)
	for _, e := range DefaultEngines().Engines() {
		if e.Kind != EngineKindLocalResource {
			continue
		}
		_, ok := declared[e.Resource]
		if e.AttachOnly {
			require.Falsef(t, ok, "attach-only engine %q resource %q must not be started by scenario lifecycle", e.ID, e.Resource)
			continue
		}
		require.Truef(t, ok, "engine %q resource %q not declared in .vrooli/service.json dependencies.resources", e.ID, e.Resource)
	}
}

// TestEligibleStrategiesUnknownEngine returns nil so the selector falls back to
// provider traits.
func TestEligibleStrategiesUnknownEngine(t *testing.T) {
	require.Nil(t, DefaultEngines().EligibleStrategies("does-not-exist"))
}

func TestValidateRejectsNativeStreamingNonPassthrough(t *testing.T) {
	m := Manifest{
		Engines: []Engine{{
			ID: "bad", DisplayName: "Bad", Kind: EngineKindLocalResource, Resource: "x",
			Provides:   Provides{NativeStreaming: true},
			Strategies: []string{"vad_segment"},
		}},
		SpeakerIsolation: SpeakerIsolation{Active: "verification", Methods: map[string]SpeakerMethod{"verification": {}}},
	}
	require.Error(t, NewEngineRegistry(m).Validate())
}

func TestValidateRejectsUnknownSelectionSignal(t *testing.T) {
	m := Manifest{Engines: []Engine{{ID: "e", Kind: EngineKindLocalResource, Resource: "x", Strategies: []string{"passthrough"}}}, SelectionPolicy: EngineSelectionPolicy{HardFilters: []string{"invented"}}, SpeakerIsolation: SpeakerIsolation{Active: "off", Methods: map[string]SpeakerMethod{"off": {}}}}
	require.ErrorContains(t, NewEngineRegistry(m).Validate(), "unknown signal")
}

func TestValidateRecognitionQualityOrderRequiresPreferenceAndLocalEngines(t *testing.T) {
	base := Manifest{
		Engines:          []Engine{{ID: "engine", Kind: EngineKindLocalResource, Resource: "resource", Strategies: []string{"vad_segment"}}},
		SpeakerIsolation: SpeakerIsolation{Active: "off", Methods: map[string]SpeakerMethod{"off": {}}},
	}
	base.SelectionPolicy.RecognitionQualityOrder = []string{"engine"}
	require.ErrorContains(t, NewEngineRegistry(base).Validate(), "recognition_quality requires")

	base.SelectionPolicy.RankedPreferences = []string{"recognition_quality"}
	base.Engines[0].Kind = EngineKindBYOKAPI
	base.Engines[0].Resource = ""
	require.ErrorContains(t, NewEngineRegistry(base).Validate(), "must name a local resource engine")
}

func TestValidateRejectsUndeclaredActiveSpeakerMethod(t *testing.T) {
	m := Manifest{
		Engines: []Engine{{
			ID: "e", DisplayName: "E", Kind: EngineKindLocalResource, Resource: "x",
			Strategies: []string{"vad_segment"},
		}},
		SpeakerIsolation: SpeakerIsolation{Active: "ghost", Methods: map[string]SpeakerMethod{"verification": {}}},
	}
	require.Error(t, NewEngineRegistry(m).Validate())
}

// serviceResourceDeps reads dependencies.resources from the scenario's
// .vrooli/service.json (three dirs up from this package).
func serviceResourceDeps(t *testing.T) map[string]any {
	t.Helper()
	path := filepath.Join("..", "..", "..", ".vrooli", "service.json")
	raw, err := os.ReadFile(path)
	require.NoError(t, err, "read service.json at %s", path)
	var doc struct {
		Dependencies struct {
			Resources map[string]any `json:"resources"`
		} `json:"dependencies"`
	}
	require.NoError(t, json.Unmarshal(raw, &doc))
	return doc.Dependencies.Resources
}

// TestResolveFactsPrefersLowFootprintStreamingOverAccelerated pins the
// resource-conscious policy: a lightweight native-streaming engine wins over a
// GPU streamer even though the GPU engine reports acceleration. Footprint is a
// product decision, not an accident of whichever engine happens to be up.
func TestResolveFactsPrefersLowFootprintStreamingOverAccelerated(t *testing.T) {
	registry := &EngineRegistry{manifest: Manifest{
		SelectionPolicy: EngineSelectionPolicy{
			HardFilters:       []string{"platform_supported", "resource_serviceable"},
			RankedPreferences: []string{"native_streaming", "low_footprint", "accelerated"},
		},
		Engines: []Engine{
			{ID: "sherpa", Provides: Provides{NativeStreaming: true, LowFootprint: true}},
			{ID: "kyutai", Provides: Provides{NativeStreaming: true}},
		},
	}}
	serviceable := EngineFacts{PlatformSupported: true, Installed: true, Running: true, Healthy: true, WorkloadCapable: true}
	gpu := serviceable
	gpu.Accelerated = true
	resolution, err := registry.ResolveFacts(map[string]EngineFacts{
		"sherpa": serviceable,
		"kyutai": gpu,
	})
	require.NoError(t, err)
	require.Equal(t, "sherpa", resolution.Selected)
	require.Contains(t, resolution.Candidates[0].Reason, "native_streaming=true")
}

// The shipped selection policy ranks the strongest diagnostic transcription
// engine first, while preserving deterministic fallback order.
func TestShippedPolicyPrefersWhisperForRecognitionQuality(t *testing.T) {
	registry := DefaultEngines()
	serviceable := EngineFacts{PlatformSupported: true, Installed: true, Running: true, Healthy: true, WorkloadCapable: true}
	resolution, err := registry.ResolveFacts(map[string]EngineFacts{
		"whisper-local":    serviceable,
		"kyutai":           serviceable,
		"sherpa-streaming": serviceable,
	})
	require.NoError(t, err)
	require.Equal(t, "whisper-local", resolution.Selected)
}

func TestShippedDictationOrderReturnsEligibleFallbacks(t *testing.T) {
	registry := DefaultEngines()
	serviceable := EngineFacts{PlatformSupported: true, Installed: true, Running: true, Healthy: true, WorkloadCapable: true}
	facts := map[string]EngineFacts{
		"nemotron-streaming": serviceable,
		"sherpa-streaming":   serviceable,
		"kyutai":             serviceable,
		"whisper-local":      serviceable,
	}
	nemotron := facts["nemotron-streaming"]
	nemotron.ObservedMode = "vulkan"
	facts["nemotron-streaming"] = nemotron
	resolution, err := registry.ResolveFacts(facts)
	require.NoError(t, err)
	require.Equal(t, "whisper-local", resolution.Selected)
	require.Equal(t, []string{"whisper-local", "nemotron-streaming", "sherpa-streaming", "kyutai"}, resolution.RankedEngineIDs)

	// Capacity or runtime liveness failures exclude the preferred engine
	// without changing the order of the remaining eligible candidates.
	facts["nemotron-streaming"] = EngineFacts{PlatformSupported: true, ServiceabilityObserved: true, WorkloadCapable: true}
	resolution, err = registry.ResolveFacts(facts)
	require.NoError(t, err)
	require.Equal(t, "whisper-local", resolution.Selected)
	require.Equal(t, []string{"whisper-local", "sherpa-streaming", "kyutai"}, resolution.RankedEngineIDs)
}

func TestLiveResolverUsesObservedPlacementForAutoAdmissionAndCachedPicker(t *testing.T) {
	registry := DefaultEngines()
	for _, tc := range []struct {
		name, statusMode, placementMode, want string
	}{
		{"accelerated status", "vulkan", "", "nemotron-streaming"},
		{"accelerated placement", "", "vulkan", "nemotron-streaming"},
		{"advertised acceleration only", "", "", "sherpa-streaming"},
		{"CPU placement", "cpu", "cpu", "sherpa-streaming"},
		{"conflicting observations", "vulkan", "cpu", "sherpa-streaming"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var probeCalls atomic.Int32
			resolver := NewLiveResolver(func(_ context.Context, args ...string) ([]byte, error) {
				probeCalls.Add(1)
				if args[1] == "acceleration" {
					return []byte(fmt.Sprintf(`{"selected":"vulkan","placement":{"state":"ok","observed":%q}}`, tc.placementMode)), nil
				}
				return []byte(fmt.Sprintf(`{"installed":true,"running":true,"healthy":true,"status_code":"ok","resource":{"observed_mode":%q}}`, tc.statusMode)), nil
			}, time.Minute)
			serviceable := func(id string) bool { return id == "nemotron-streaming" || id == "sherpa-streaming" }
			resolver.SetAvailability(func(_ context.Context, id string) bool { return serviceable(id) })
			_, ok := resolver.ResolveCached(registry, serviceable)
			require.False(t, ok)
			require.Zero(t, probeCalls.Load())

			resolution, err := resolver.Resolve(t.Context(), registry)
			require.NoError(t, err)
			require.Equal(t, tc.want, resolution.Selected)
			probed := probeCalls.Load()

			resolution, ok = resolver.ResolveCached(registry, serviceable)
			require.True(t, ok)
			require.Equal(t, tc.want, resolution.Selected)
			require.Equal(t, probed, probeCalls.Load())

			resolver.mu.Lock()
			resolver.checked = time.Now().Add(-(staleInventoryMaxAge + 1) * resolver.ttl)
			resolver.mu.Unlock()
			_, ok = resolver.ResolveCached(registry, serviceable)
			require.False(t, ok)
			require.Equal(t, probed, probeCalls.Load())
		})
	}
}

// TestLiveResolverAcceptsAttachedProvider covers attach-only operation: the
// operator runs a qualified adapter outside Vrooli's lifecycle, and the
// provider's own health probe proves it works. The control plane still reports
// the managed artifact as uninstalled/unsupported, which must not hide a
// deliberately attached server.
func TestLiveResolverAcceptsAttachedProvider(t *testing.T) {
	r := NewLiveResolver(func(_ context.Context, args ...string) ([]byte, error) {
		if len(args) > 1 && args[0] == "resource" && args[1] == "acceleration" {
			return []byte(`{"selected":"cpu","placement":{"state":"ok"}}`), nil
		}
		return []byte(`{"installed":false,"running":false,"healthy":false,"status_code":"unsupported_platform"}`), nil
	}, time.Minute)
	r.SetAvailability(func(context.Context, string) bool { return true })
	registry := NewEngineRegistry(Manifest{Engines: []Engine{{
		ID: "sherpa-streaming", Kind: EngineKindLocalResource, Resource: "sherpa-onnx",
		Provides: Provides{NativeStreaming: true, LowFootprint: true}, Strategies: []string{"passthrough"},
	}}})

	resolution, err := r.Resolve(context.Background(), registry)
	require.NoError(t, err)
	require.Equal(t, "sherpa-streaming", resolution.Selected)
	require.True(t, resolution.Candidates[0].Reason != "", "attached selection must explain itself")
	require.Contains(t, resolution.Candidates[0].Reason, "attached")
}

func TestLiveResolverAdmitsLiveExplicitAttachmentWithoutInventory(t *testing.T) {
	var attached, probeCalled atomic.Bool
	r := NewLiveResolver(func(context.Context, ...string) ([]byte, error) {
		probeCalled.Store(true)
		return nil, errors.New("control-plane inventory unavailable")
	}, time.Minute)
	r.SetAvailability(func(ctx context.Context, id string) bool {
		_, hasDeadline := ctx.Deadline()
		return hasDeadline && id == "external" && attached.Load()
	})
	registry := NewEngineRegistry(Manifest{Engines: []Engine{{
		ID: "external", Kind: EngineKindLocalResource, Resource: "external",
		AttachOnly: true, Strategies: []string{"passthrough"},
	}}})

	attached.Store(true)
	resolution, err := r.ResolveForAdmission(context.Background(), registry)
	require.NoError(t, err)
	require.Equal(t, "external", resolution.Selected)
	resolution, err = r.Resolve(context.Background(), registry)
	require.NoError(t, err)
	require.Equal(t, "external", resolution.Selected)
	require.False(t, probeCalled.Load())

	attached.Store(false)
	_, err = r.ResolveForAdmission(context.Background(), registry)
	require.ErrorIs(t, err, ErrNoServiceableEngine)
}

// TestLiveResolverRejectsUnhealthyAttachedProvider proves the other side of
// attach-only: a control-plane record alone cannot keep a dead server
// serviceable when the provider health probe fails.
func TestLiveResolverRejectsUnhealthyAttachedProvider(t *testing.T) {
	r := NewLiveResolver(func(_ context.Context, args ...string) ([]byte, error) {
		if len(args) > 1 && args[0] == "resource" && args[1] == "acceleration" {
			return []byte(`{"selected":"cpu","placement":{"state":"ok"}}`), nil
		}
		return []byte(`{"installed":true,"running":true,"healthy":true,"status_code":"ok"}`), nil
	}, time.Minute)
	r.SetAvailability(func(context.Context, string) bool { return false })
	registry := NewEngineRegistry(Manifest{Engines: []Engine{{
		ID: "sherpa-streaming", Kind: EngineKindLocalResource, Resource: "sherpa-onnx", Strategies: []string{"passthrough"},
	}}})

	_, err := r.Resolve(context.Background(), registry)
	require.ErrorIs(t, err, ErrNoServiceableEngine)
}

func TestObservedDeviceClassRequiresRecentMatchingPlacement(t *testing.T) {
	r := NewLiveResolver(nil, time.Minute)
	require.Equal(t, "unobserved", r.ObservedDeviceClass("worker"))
	r.checked = time.Now()
	r.facts = map[string]EngineFacts{"worker": {Running: true, ObservedMode: "cpu", Accelerated: true}}
	require.Equal(t, "cpu", r.ObservedDeviceClass("worker"))
	r.facts["worker"] = EngineFacts{Running: true, ObservedMode: "vulkan"}
	require.Equal(t, "unobserved", r.ObservedDeviceClass("worker"))
	r.facts["worker"] = EngineFacts{Running: true, ObservedMode: "vulkan", Accelerated: true}
	require.Equal(t, "gpu", r.ObservedDeviceClass("worker"))
	r.checked = time.Now().Add(-2 * time.Minute)
	require.Equal(t, "unobserved", r.ObservedDeviceClass("worker"))
}
