package graph

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type stubProjector struct {
	mu        sync.Mutex
	calls     map[Lens]int
	responses map[Lens]GraphResponse
	err       error
	block     chan struct{}
}

func (s *stubProjector) Project(_ context.Context, params ProjectionParams) (GraphResponse, error) {
	if s.block != nil {
		<-s.block
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.calls == nil {
		s.calls = make(map[Lens]int)
	}
	s.calls[params.Lens]++
	if s.err != nil {
		return GraphResponse{}, s.err
	}
	if resp, ok := s.responses[params.Lens]; ok {
		return resp, nil
	}
	return NewGraphResponse(params.Lens, nil, nil), nil
}

func TestProjectionCacheCachesPerLens(t *testing.T) {
	projector := &stubProjector{
		responses: map[Lens]GraphResponse{
			LensTopology: NewGraphResponse(LensTopology, []Node{{ID: "n1"}}, nil),
		},
	}
	cache := NewProjectionCache(ProjectionCacheConfig{
		Projector: projector,
		TTL:       time.Minute,
	})

	first, err := cache.Project(context.Background(), ProjectionParams{Lens: LensTopology})
	if err != nil {
		t.Fatalf("first project failed: %v", err)
	}
	second, err := cache.Project(context.Background(), ProjectionParams{Lens: LensTopology})
	if err != nil {
		t.Fatalf("second project failed: %v", err)
	}

	if got := projector.calls[LensTopology]; got != 1 {
		t.Fatalf("expected 1 projector call, got %d", got)
	}
	if first.Meta.GeneratedAt != second.Meta.GeneratedAt {
		t.Fatal("expected cached response to be reused")
	}
}

func TestProjectionCacheInvalidateForcesRebuild(t *testing.T) {
	projector := &stubProjector{
		responses: map[Lens]GraphResponse{
			LensTopology: NewGraphResponse(LensTopology, []Node{{ID: "n1"}}, nil),
		},
	}
	cache := NewProjectionCache(ProjectionCacheConfig{
		Projector: projector,
		TTL:       time.Minute,
	})

	if _, err := cache.Project(context.Background(), ProjectionParams{Lens: LensTopology}); err != nil {
		t.Fatalf("first project failed: %v", err)
	}

	cache.Invalidate(LensTopology)
	if _, err := cache.Project(context.Background(), ProjectionParams{Lens: LensTopology}); err != nil {
		t.Fatalf("second project failed: %v", err)
	}

	if got := projector.calls[LensTopology]; got != 2 {
		t.Fatalf("expected 2 projector calls after invalidation, got %d", got)
	}
}

func TestProjectionCacheCoalescesConcurrentBuilds(t *testing.T) {
	projector := &stubProjector{
		responses: map[Lens]GraphResponse{
			LensTopology: NewGraphResponse(LensTopology, []Node{{ID: "n1"}}, nil),
		},
		block: make(chan struct{}),
	}
	cache := NewProjectionCache(ProjectionCacheConfig{
		Projector: projector,
		TTL:       time.Minute,
	})

	var wg sync.WaitGroup
	wg.Add(2)

	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			defer wg.Done()
			_, err := cache.Project(context.Background(), ProjectionParams{Lens: LensTopology})
			errs <- err
		}()
	}

	close(projector.block)
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("project failed: %v", err)
		}
	}
	if got := projector.calls[LensTopology]; got != 1 {
		t.Fatalf("expected 1 projector call, got %d", got)
	}
}

type invalidateDuringBuildProjector struct {
	started chan struct{}
	release chan struct{}
	mu      sync.Mutex
	calls   int
}

func (p *invalidateDuringBuildProjector) Project(_ context.Context, params ProjectionParams) (GraphResponse, error) {
	p.mu.Lock()
	p.calls++
	call := p.calls
	p.mu.Unlock()

	if call == 1 {
		close(p.started)
		<-p.release
		return NewGraphResponse(params.Lens, []Node{{ID: "before-invalidation"}}, nil), nil
	}
	return NewGraphResponse(params.Lens, []Node{{ID: "after-invalidation"}}, nil), nil
}

func TestProjectionCacheInvalidationDoesNotReuseOrCacheInFlightBuild(t *testing.T) {
	projector := &invalidateDuringBuildProjector{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	cache := NewProjectionCache(ProjectionCacheConfig{Projector: projector, TTL: time.Minute})

	firstResult := make(chan GraphResponse, 1)
	firstError := make(chan error, 1)
	go func() {
		response, err := cache.Project(context.Background(), ProjectionParams{Lens: LensTopology})
		firstResult <- response
		firstError <- err
	}()
	<-projector.started

	cache.Invalidate(LensTopology)

	secondResult := make(chan GraphResponse, 1)
	secondError := make(chan error, 1)
	go func() {
		response, err := cache.Project(context.Background(), ProjectionParams{Lens: LensTopology})
		secondResult <- response
		secondError <- err
	}()

	var second GraphResponse
	select {
	case second = <-secondResult:
		if err := <-secondError; err != nil {
			t.Fatalf("post-invalidation project failed: %v", err)
		}
	case <-time.After(time.Second):
		close(projector.release)
		<-firstResult
		<-firstError
		t.Fatal("post-invalidation request waited on the pre-invalidation build")
	}

	if len(second.Nodes) != 1 || second.Nodes[0].ID != "after-invalidation" {
		close(projector.release)
		<-firstResult
		<-firstError
		t.Fatalf("post-invalidation request got stale projection: %#v", second.Nodes)
	}

	close(projector.release)
	if err := <-firstError; err != nil {
		t.Fatalf("original project failed: %v", err)
	}
	<-firstResult

	cached, err := cache.Project(context.Background(), ProjectionParams{Lens: LensTopology})
	if err != nil {
		t.Fatalf("cached project failed: %v", err)
	}
	if len(cached.Nodes) != 1 || cached.Nodes[0].ID != "after-invalidation" {
		t.Fatalf("old in-flight result replaced fresh cache entry: %#v", cached.Nodes)
	}
	projector.mu.Lock()
	calls := projector.calls
	projector.mu.Unlock()
	if calls != 2 {
		t.Fatalf("expected one pre- and one post-invalidation build, got %d", calls)
	}
}

func TestProjectionCacheServesStaleResponseOnRebuildError(t *testing.T) {
	projector := &stubProjector{
		responses: map[Lens]GraphResponse{
			LensTopology: NewGraphResponse(LensTopology, []Node{{ID: "n1"}}, nil),
		},
	}
	cache := NewProjectionCache(ProjectionCacheConfig{
		Projector: projector,
		TTL:       time.Minute,
	})
	cache.now = func() time.Time { return time.Unix(100, 0) }

	initial, err := cache.Project(context.Background(), ProjectionParams{Lens: LensTopology})
	if err != nil {
		t.Fatalf("initial project failed: %v", err)
	}

	projector.err = errors.New("boom")
	cache.now = func() time.Time { return time.Unix(1000, 0) }

	stale, err := cache.Project(context.Background(), ProjectionParams{Lens: LensTopology})
	if err != nil {
		t.Fatalf("expected stale response instead of error: %v", err)
	}
	if stale.Meta.GeneratedAt != initial.Meta.GeneratedAt {
		t.Fatal("expected stale cached response to be served")
	}
}
