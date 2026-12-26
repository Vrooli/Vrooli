package routing

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
)

func TestAdmissionSeparatesSweepsAndSharesOnlyActiveWork(t *testing.T) {
	r, doer, p := sharedReadFixture()
	r.foregroundPool = make(workSlots, 1)
	r.backgroundPool = make(workSlots, 1)
	var waits atomic.Int64
	ctx, cancel := context.WithTimeout(context.WithValue(t.Context(), queueObservationKey{}, &waits), 3*time.Second)
	defer cancel()
	run := func(ctx context.Context, query string) <-chan *routingv1.ProviderResultGroup {
		done := make(chan *routingv1.ProviderResultGroup, 1)
		go func() { done <- r.runProvider(ctx, p, query, 1, true, "", false) }()
		return done
	}
	calls := func() int { doer.mu.Lock(); defer doer.mu.Unlock(); return doer.calls }
	first := run(ctx, "same")
	select {
	case <-doer.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	duplicate := run(ctx, "same")
	waitForProviderWaiters(t, r, 2)
	sweep := run(WithRoutingEvaluation(ctx), "same")
	require.Eventually(t, func() bool { return calls() == 2 }, time.Second, time.Millisecond)
	require.Zero(t, waits.Load())
	abandoned, stop := context.WithCancel(ctx)
	queued := run(abandoned, "abandoned")
	next := run(ctx, "next")
	background := run(WithBackgroundEvaluation(ctx), "suite")
	require.Eventually(t, func() bool { return waits.Load() == 3 }, time.Second, time.Millisecond)
	require.Equal(t, 2, calls())
	stop()
	interrupted := <-queued
	require.True(t, providerFailed(interrupted))
	require.False(t, supplementalOutcomeHasCircuitEvidence(ctx, interrupted))
	require.Equal(t, "query_cancelled", interrupted.GetDegradations()[0].Reason)
	close(doer.release)
	for _, ch := range []<-chan *routingv1.ProviderResultGroup{first, duplicate, sweep, next, background} {
		require.Len(t, (<-ch).GetHits(), 1)
	}
	require.Equal(t, 4, calls(), "duplicate and cancelled work must not reach the owner")
	require.Eventually(t, func() bool {
		r.providerCallMu.Lock()
		defer r.providerCallMu.Unlock()
		return len(r.providerCalls) == 0 && len(r.foregroundPool) == 0 && len(r.backgroundPool) == 0
	}, time.Second, time.Millisecond)
}

func TestLastWaiterCancellationReleasesOwnerSlot(t *testing.T) {
	r, doer, p := sharedReadFixture()
	r.foregroundPool = make(workSlots, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); r.runProvider(ctx, p, "one", 1, true, "", false) }()
	select {
	case <-doer.started:
	case <-time.After(time.Second):
		t.Fatal("owner never called")
	}
	cancel()
	<-done
	require.Eventually(t, func() bool { return len(r.foregroundPool) == 0 }, time.Second, time.Millisecond)
	close(doer.release)
	require.Len(t, r.runProvider(t.Context(), p, "one", 1, true, "", false).GetHits(), 1)
}

func TestQueuedTimeoutIsNotProviderHealthEvidence(t *testing.T) {
	r, doer, p := sharedReadFixture()
	r.foregroundPool = make(workSlots, 1)
	require.True(t, r.foregroundPool.acquire(t.Context()))
	defer r.foregroundPool.release()
	r.deps.PerProviderTimeout = 100 * time.Millisecond
	g := r.runProvider(t.Context(), p, "queued", 1, true, "", true)
	require.Equal(t, "provider_queue_deadline_exhausted", g.GetDegradations()[0].Reason)
	require.False(t, supplementalOutcomeHasCircuitEvidence(t.Context(), g))
	require.Equal(t, "provider_queue_deadline_exhausted", classifyGroupDegradeReason(g))
	doer.mu.Lock()
	defer doer.mu.Unlock()
	require.Zero(t, doer.calls)
}

func TestFederationReservesReplyTimeWithoutResettingCallerDeadline(t *testing.T) {
	for _, budget := range []time.Duration{200 * time.Millisecond, 10 * time.Second} {
		parent, cancel := context.WithTimeout(t.Context(), budget)
		work, stop := federationContext(parent, 20*time.Second)
		end, _ := parent.Deadline()
		cutoff, _ := work.Deadline()
		require.InDelta(t, float64(min(defaultResponseCushion, budget/10)), float64(end.Sub(cutoff)), float64(time.Millisecond))
		stop()
		cancel()
	}
	capped, cancel := federationContext(t.Context(), time.Millisecond)
	defer cancel()
	<-capped.Done()
	require.ErrorIs(t, context.Cause(capped), errFederationBudget)
}

func TestModelCapacityFallsBackWithoutClaimingProbe(t *testing.T) {
	now := time.Now()
	r := NewRouter(Deps{Concurrency: 1, Reranker: probeReranker{}, Now: func() time.Time { return now }, RerankBreaker: RerankBreakerConfig{FailureThreshold: 1, Cooldown: time.Second}})
	r.rerankBreaker.recordFailure(now)
	now = now.Add(2 * time.Second)
	groups := []*routingv1.ProviderResultGroup{{Hits: []*routingv1.SearchHit{{Id: "a"}}}, {Hits: []*routingv1.SearchHit{{Id: "b"}}}}
	require.True(t, r.foregroundModels.tryAcquire(t.Context()))
	ranking := r.maybeRerank(t.Context(), "q", groups, nil)
	require.True(t, ranking.degraded)
	require.Equal(t, "reranker_capacity_exhausted", ranking.reason)
	require.Equal(t, "a", groups[0].Hits[0].Id)
	_, result := r.semanticShortlist(t.Context(), ProviderDescriptionQuery{}, nil)
	require.Equal(t, "routing_index_capacity_exhausted", result.Reason)
	require.True(t, r.modelSlots(WithRoutingEvaluation(t.Context())).tryAcquire(t.Context()))
	r.backgroundModels.release()
	r.foregroundModels.release()
	ranking = r.maybeRerank(t.Context(), "q", groups, nil)
	require.True(t, ranking.reranked)
	require.Empty(t, r.foregroundModels)
}

type burstResolver string

func (r burstResolver) ResolveScenarioURL(context.Context, string) (string, error) {
	return string(r), nil
}

func TestBurstAdmissionDrainsHTTPAndMakesProgress(t *testing.T) {
	const width = 2
	const callers = 12
	before := runtime.NumGoroutine()
	var active, peak, started atomic.Int64
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_, _ = io.Copy(io.Discard, req.Body)
		n := active.Add(1)
		defer active.Add(-1)
		started.Add(1)
		for prev := peak.Load(); prev < n; prev = peak.Load() {
			if peak.CompareAndSwap(prev, n) {
				break
			}
		}
		select {
		case <-release:
			_, _ = io.WriteString(w, `{"results":[{"id":"one","title":"one","score":0.9}]}`)
		case <-req.Context().Done():
		}
	}))
	defer server.Close()
	_, _, p := sharedReadFixture()
	client := server.Client()
	defer client.CloseIdleConnections()
	r := NewRouter(Deps{Concurrency: width, Doer: client, Resolver: burstResolver(server.URL), PerProviderTimeout: 5 * time.Second})
	var waits atomic.Int64
	ctx, cancel := context.WithTimeout(context.WithValue(t.Context(), queueObservationKey{}, &waits), 5*time.Second)
	defer cancel()
	results := make(chan *routingv1.ProviderResultGroup, callers)
	for i := range callers {
		go func() { results <- r.runProvider(ctx, p, fmt.Sprint(i), 1, true, "", false) }()
	}
	require.Eventually(t, func() bool { return started.Load() == width && waits.Load() == callers-width }, 2*time.Second, time.Millisecond)
	close(release)
	for range callers {
		require.Len(t, (<-results).GetHits(), 1)
	}
	require.EqualValues(t, width, peak.Load())
	require.EqualValues(t, callers, started.Load())
	require.Eventually(t, func() bool { return active.Load() == 0 && len(r.foregroundPool) == 0 }, time.Second, time.Millisecond)
	server.Close()
	require.Eventually(t, func() bool {
		r.providerCallMu.Lock()
		defer r.providerCallMu.Unlock()
		return len(r.providerCalls) == 0
	}, time.Second, time.Millisecond)
	t.Logf("callers=%d peak=%d queued=%d completed=%d active=%d goroutines_before=%d goroutines_after=%d", callers, peak.Load(), waits.Load(), started.Load(), active.Load(), before, runtime.NumGoroutine())
}

type blockedRanker struct {
	probeReranker
	entered chan struct{}
}

func (b blockedRanker) Rerank(ctx context.Context, _ string, _ []*routingv1.SearchHit) ([]*routingv1.SearchHit, error) {
	close(b.entered)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestCancellationDrainsConnectionAndModel(t *testing.T) {
	before := runtime.NumGoroutine()
	var open atomic.Int64
	owner := make(chan struct{})
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_, _ = io.Copy(io.Discard, req.Body)
		close(owner)
		<-req.Context().Done()
	}))
	s.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			open.Add(1)
		case http.StateClosed:
			open.Add(-1)
		}
	}
	s.Start()
	defer s.Close()
	ranker := blockedRanker{entered: make(chan struct{})}
	r := NewRouter(Deps{Concurrency: 1, Doer: s.Client(), Resolver: burstResolver(s.URL), Reranker: ranker, RerankBreaker: RerankBreakerConfig{FailureThreshold: 1}})
	_, _, p := sharedReadFixture()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	httpDone, rankDone := make(chan struct{}), make(chan struct{})
	go func() { defer close(httpDone); r.runProvider(ctx, p, "test", 1, true, "", false) }()
	go func() {
		defer close(rankDone)
		r.maybeRerank(ctx, "test", []*routingv1.ProviderResultGroup{{Hits: []*routingv1.SearchHit{{Id: "a"}}}, {Hits: []*routingv1.SearchHit{{Id: "b"}}}}, nil)
	}()
	for _, entered := range []chan struct{}{owner, ranker.entered} {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	require.EqualValues(t, 1, open.Load())
	cancel()
	<-httpDone
	<-rankDone
	require.Eventually(t, func() bool { return open.Load() == 0 && len(r.foregroundPool) == 0 && len(r.foregroundModels) == 0 }, time.Second, time.Millisecond)
	ok, _ := r.rerankBreaker.allow(time.Now())
	require.True(t, ok, "caller cancellation must not open the model circuit")
	s.Close()
	t.Logf("after cancellation open=%d models=%d transports=%d goroutines_before=%d goroutines_after=%d", open.Load(), len(r.foregroundModels), len(r.foregroundPool), before, runtime.NumGoroutine())
}
