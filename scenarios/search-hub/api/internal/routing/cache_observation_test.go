package routing

import (
	"context"
	"io"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/discovery"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	"google.golang.org/protobuf/proto"
)

type cacheObservationDoer struct {
	started chan struct{}
	release chan struct{}
	mu      sync.Mutex
	calls   int
}

func (d *cacheObservationDoer) Do(req *http.Request) (*http.Response, error) {
	d.mu.Lock()
	d.calls++
	if d.calls == 1 {
		close(d.started)
	}
	d.mu.Unlock()
	select {
	case <-req.Context().Done():
		return nil, req.Context().Err()
	case <-d.release:
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"results":[{"id":"one","title":"one","score":0.9}]}`)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	}
}

func sharedReadFixture() (*Router, *cacheObservationDoer, *registryv1.ProviderDescriptor) {
	resolver := discovery.NewResolver(discovery.ResolverConfig{
		CacheTTL: time.Minute,
		CommandRunner: func(context.Context, string, ...string) ([]byte, error) {
			return []byte("4321\n"), nil
		},
	})
	doer := &cacheObservationDoer{started: make(chan struct{}), release: make(chan struct{})}
	router := NewRouter(Deps{Resolver: &discoveryURLResolver{resolver: resolver}, Doer: doer, Now: time.Now, PerProviderTimeout: time.Second})
	provider := &registryv1.ProviderDescriptor{
		ProviderId: "test-provider",
		Type:       "command",
		Endpoint: &registryv1.Endpoint{Kind: &registryv1.Endpoint_HttpJson{HttpJson: &registryv1.HttpJsonEndpoint{
			ScenarioId:   "test-peer",
			Path:         "/search",
			Method:       registryv1.HttpMethod_HTTP_METHOD_POST,
			BodyTemplate: `{"query":"{{query}}","limit":{{limit}}}`,
		}}},
		ResultMapping: &registryv1.ResultMapping{ResultsPath: "results", IdField: "id", TitleField: "title", ScoreField: "score"},
	}

	return router, doer, provider
}

func TestProviderSingleflightKeepsResolverCacheObservationPerCaller(t *testing.T) {
	router, doer, provider := sharedReadFixture()
	firstCtx, firstObservation := discovery.ObserveResolverCache(context.Background())
	firstDone := make(chan struct{})
	go func() {
		defer close(firstDone)
		router.runProvider(firstCtx, provider, "same query", 1, true, "", false)
	}()
	<-doer.started

	secondCtx, secondObservation := discovery.ObserveResolverCache(context.Background())
	secondDone := make(chan struct{})
	go func() {
		defer close(secondDone)
		router.runProvider(secondCtx, provider, "same query", 1, true, "", false)
	}()
	waitForProviderWaiters(t, router, 2)
	close(doer.release)
	<-firstDone
	<-secondDone

	firstHits, firstMisses := firstObservation.Snapshot()
	secondHits, secondMisses := secondObservation.Snapshot()
	if firstHits != 0 || firstMisses != 1 || secondHits != 1 || secondMisses != 0 {
		t.Fatalf("first query cache counts hits:%d misses:%d; second hits:%d misses:%d", firstHits, firstMisses, secondHits, secondMisses)
	}
	doer.mu.Lock()
	defer doer.mu.Unlock()
	if doer.calls != 1 {
		t.Fatalf("shared provider HTTP calls = %d, want 1", doer.calls)
	}
}

func waitForProviderWaiters(t *testing.T, router *Router, want int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		router.providerCallMu.Lock()
		for _, call := range router.providerCalls {
			if call.waiters >= want {
				router.providerCallMu.Unlock()
				return
			}
		}
		router.providerCallMu.Unlock()
		runtime.Gosched()
	}
	t.Fatalf("provider call did not reach %d waiters", want)
}

type discoveryURLResolver struct{ resolver *discovery.Resolver }

func (r *discoveryURLResolver) ResolveScenarioURL(ctx context.Context, scenario string) (string, error) {
	return r.resolver.ResolveScenarioURLDefault(ctx, scenario)
}

func TestChangedRegistrationCannotJoinInflightRead(t *testing.T) {
	r, doer, p := sharedReadFixture()
	updated := proto.CloneOf(p)
	updated.GetEndpoint().GetHttpJson().Path = "/replacement"
	done := make(chan bool, 2)
	for _, provider := range []*registryv1.ProviderDescriptor{p, updated} {
		go func() { done <- r.runProvider(t.Context(), provider, "same", 1, true, "", false).GetDegraded() }()
	}
	require.Eventually(t, func() bool { doer.mu.Lock(); defer doer.mu.Unlock(); return doer.calls == 2 }, 500*time.Millisecond, time.Millisecond)
	close(doer.release)
	require.False(t, <-done)
	require.False(t, <-done)
}

func TestCancelingFirstWaiterPreservesSecondRead(t *testing.T) {
	r, doer, p := sharedReadFixture()
	first, cancel := context.WithCancel(t.Context())
	defer cancel()
	a, b := make(chan bool, 1), make(chan bool, 1)
	go func() { a <- r.runProvider(first, p, "same", 1, true, "", false).GetDegraded() }()
	<-doer.started
	go func() { b <- r.runProvider(t.Context(), proto.CloneOf(p), "same", 1, true, "", false).GetDegraded() }()
	waitForProviderWaiters(t, r, 2)
	cancel()
	require.True(t, <-a)
	close(doer.release)
	require.False(t, <-b)
}

func TestCompletedReadCannotBeReusedByNextCaller(t *testing.T) {
	r, doer, p := sharedReadFixture()
	close(doer.release)
	// A live owner can change between successive requests, even if the
	// resolver still serves an address from cache.
	for i := 1; i <= 64; i++ {
		group := r.runProvider(t.Context(), p, "same", 1, true, "", false)
		require.Len(t, group.GetHits(), 1)
		doer.mu.Lock()
		calls := doer.calls
		doer.mu.Unlock()
		require.Equal(t, i, calls, "only concurrent requests can share an answer")
	}
}
