package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// [REQ:GCT-P1-011] Status-cache metrics report request/load errors, hit age,
// and freshness data without inferring unobserved cache behavior.
func TestRepoStatusCacheMetricsReportFreshHitsAgeAndLoadFailures(t *testing.T) {
	cache := NewRepoStatusCache(time.Minute)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	cache.now = func() time.Time { return now }
	loads := 0
	load := func(context.Context) (*RepoStatus, error) {
		loads++
		return &RepoStatus{Branch: RepoBranchStatus{Head: "main"}}, nil
	}
	if _, err := cache.Get(context.Background(), "/repo\x00hotspots:false", load); err != nil {
		t.Fatal(err)
	}
	now = now.Add(137 * time.Millisecond)
	if _, err := cache.Get(context.Background(), "/repo\x00hotspots:false", load); err != nil {
		t.Fatal(err)
	}
	_, err := cache.Get(context.Background(), "/repo\x00hotspots:true", func(context.Context) (*RepoStatus, error) {
		return nil, errors.New("synthetic failure")
	})
	if err == nil {
		t.Fatal("expected synthetic cache load error")
	}

	got := cache.MetricsSnapshot()
	if got.Requests != 3 || got.FreshHits != 1 || got.Misses != 2 || got.Loads != 2 || got.LoadErrors != 1 {
		t.Fatalf("unexpected cache counters: %+v", got)
	}
	if loads != 1 {
		t.Fatalf("successful loader called %d times, want 1", loads)
	}
	if got.FreshHitAges.Samples != 1 || got.FreshHitAges.Min == nil || *got.FreshHitAges.Min != 137 {
		t.Fatalf("fresh-hit age distribution = %+v", got.FreshHitAges)
	}
	if got.LoadDurations.Samples != 2 || got.LoadDurations.Unknown != 0 {
		t.Fatalf("load-duration coverage = %+v", got.LoadDurations)
	}
}

func TestRepoStatusCacheMetricsConnectProjectionUsesInMemorySensor(t *testing.T) {
	cache := NewRepoStatusCache(time.Minute)
	cache.metrics.recordStatusCommandDuration(42 * time.Millisecond)
	cache.metrics.recordPostStatusDuration(7 * time.Millisecond)
	_, err := cache.Get(context.Background(), "/private/repo\x00hotspots:false", func(context.Context) (*RepoStatus, error) {
		return &RepoStatus{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = cache.Get(context.Background(), "/private/repo\x00hotspots:false", func(context.Context) (*RepoStatus, error) {
		t.Fatal("cache hit unexpectedly invoked the repository loader")
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err := (&Server{statusCache: cache}).getRepoStatusCacheMetricsConnect(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if response.Requests != 2 || response.FreshHits != 1 || response.Misses != 1 || response.Loads != 1 {
		t.Fatalf("metrics response counters = %+v", response)
	}
	if response.GetPagedSnapshotCache() == nil || response.GetPagedSnapshotCache().GetStartedAt() == "" {
		t.Fatal("metrics response omitted the paged-snapshot cache sensor")
	}
	if response.FreshHitAge.GetSampleCount() != 1 || response.GetFreshHitAge().GetP50Millis() < 0 {
		t.Fatalf("freshness response = %+v", response.FreshHitAge)
	}
	if response.GetStatusCommandDuration().GetSampleCount() != 1 || response.GetStatusCommandDuration().GetP50Millis() != 42 || response.GetPostStatusDuration().GetP50Millis() != 7 {
		t.Fatalf("status phase durations = command %+v post-status %+v", response.GetStatusCommandDuration(), response.GetPostStatusDuration())
	}
	if strings.Contains(response.String(), "/private/repo") {
		t.Fatal("metrics response disclosed an internal repository path")
	}
}

func TestRepoStatusCacheMetricsCountRequestsSharingOneLoad(t *testing.T) {
	cache := NewRepoStatusCache(time.Minute)
	const callers = 8
	started := make(chan struct{})
	release := make(chan struct{})
	var loads int
	var loadMu sync.Mutex
	loader := func(context.Context) (*RepoStatus, error) {
		loadMu.Lock()
		loads++
		loadMu.Unlock()
		close(started)
		<-release
		return &RepoStatus{}, nil
	}
	var workers sync.WaitGroup
	workers.Add(callers)
	for i := 0; i < callers; i++ {
		go func() {
			defer workers.Done()
			if _, err := cache.Get(context.Background(), "/repo\x00hotspots:false", loader); err != nil {
				t.Errorf("coalesced cache get: %v", err)
			}
		}()
	}
	<-started
	deadline := time.Now().Add(time.Second)
	for cache.MetricsSnapshot().Misses < callers && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	close(release)
	workers.Wait()
	got := cache.MetricsSnapshot()
	if loads != 1 || got.Requests != callers || got.Misses != callers || got.SharedLoadRequests != callers {
		t.Fatalf("coalesced metrics: loads=%d snapshot=%+v", loads, got)
	}
}

// [REQ:GCT-P1-011] Page-cache metrics cover reuse, continuation hits, age,
// eviction, and mutation invalidation.
func TestRepoStatusPageCacheMetricsReportHitsAgeEvictionsAndInvalidation(t *testing.T) {
	cache := NewRepoStatusPageCache(1<<20, 8)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	cache.now = func() time.Time { return now }
	full := pagingStatusResponse("/repo", nil, nil, []string{"a.txt", "b.txt"}, nil, nil)
	first, err := cache.Store(context.Background(), "/repo", full, 1)
	if err != nil {
		t.Fatal(err)
	}
	if first.GetPage().GetNextPageToken() == "" {
		t.Fatal("expected a continuation token")
	}
	now = now.Add(137 * time.Millisecond)
	if _, err := cache.Store(context.Background(), "/repo", full, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Continue(context.Background(), "/repo", first.GetPage().GetNextPageToken(), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.FilesSnapshot("/repo", first.GetPage().GetSnapshotId()); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Continue(context.Background(), "/repo", "invalid-token", 1); err == nil {
		t.Fatal("expected invalid cursor error")
	}
	cache.InvalidateRepo("/repo")
	if _, err := cache.Continue(context.Background(), "/repo", first.GetPage().GetNextPageToken(), 1); err == nil {
		t.Fatal("expected expired continuation after invalidation")
	}

	got := cache.MetricsSnapshot()
	if got.StoreCalls != 2 || got.SnapshotsCreated != 1 || got.SnapshotsReused != 1 || got.ContinuationRequests != 3 || got.ContinuationHits != 1 || got.ContinuationExpired != 1 || got.CursorFailures != 1 {
		t.Fatalf("page-cache counters = %+v", got)
	}
	if got.FileSnapshotRequests != 1 || got.FileSnapshotHits != 1 || got.Invalidated != 1 || got.CurrentEntries != 0 || got.CurrentBytes != 0 {
		t.Fatalf("page-cache residency metrics = %+v", got)
	}
	if got.SnapshotAges.Samples != 3 || got.SnapshotAges.Min == nil || *got.SnapshotAges.Min != 137 {
		t.Fatalf("snapshot-age distribution = %+v", got.SnapshotAges)
	}
}

func TestBoundedMillisWithholdsQuantilesUntilSampleThreshold(t *testing.T) {
	var samples boundedMillis
	for i := 0; i < 19; i++ {
		samples.add(time.Duration(i) * time.Millisecond)
	}
	first := samples.distribution()
	if first.P50 == nil || *first.P50 != 9 || first.P95 != nil || first.P99 != nil {
		t.Fatalf("percentiles should follow declared sample thresholds: %+v", first)
	}
	samples.add(19 * time.Millisecond)
	second := samples.distribution()
	if second.P50 == nil || *second.P50 != 9 || second.P95 == nil || *second.P95 != 18 || second.P99 != nil {
		t.Fatalf("quantiles at 20 samples = %+v", second)
	}
	for i := 20; i < 100; i++ {
		samples.add(time.Duration(i) * time.Millisecond)
	}
	third := samples.distribution()
	if third.P99 == nil || *third.P99 != 98 {
		t.Fatalf("p99 at 100 samples = %+v", third)
	}
}

func TestBoundedMillisCapsAndPreservesUnknownSamples(t *testing.T) {
	var samples boundedMillis
	for i := 0; i < repoCacheMetricSampleLimit+2; i++ {
		samples.add(time.Duration(i) * time.Millisecond)
	}
	samples.add(-time.Millisecond)
	got := samples.distribution()
	if got.Samples != repoCacheMetricSampleLimit || !got.Capped || got.Unknown != 1 || got.Max == nil || *got.Max != repoCacheMetricSampleLimit+1 {
		t.Fatalf("bounded distribution = %+v", got)
	}
}
