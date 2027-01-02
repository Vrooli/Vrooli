package main

import (
	"math"
	"sort"
	"sync"
	"time"
)

const repoCacheMetricSampleLimit = 1000

type repoStatusCacheMetrics struct {
	mu                 sync.Mutex
	startedAt          time.Time
	requests           int64
	freshHits          int64
	misses             int64
	sharedLoadRequests int64
	loads              int64
	loadErrors         int64
	invalidatedLoads   int64
	freshHitAges       boundedMillis
	loadDurations      boundedMillis
	statusCommandTimes boundedMillis
	postStatusTimes    boundedMillis
}

type boundedMillis struct {
	values  []int64
	next    int
	capped  bool
	unknown int64
}

type RepoStatusCacheMetricsSnapshot struct {
	StartedAt          time.Time
	Requests           int64
	FreshHits          int64
	Misses             int64
	SharedLoadRequests int64
	Loads              int64
	LoadErrors         int64
	InvalidatedLoads   int64
	FreshHitAges       MillisecondDistribution
	LoadDurations      MillisecondDistribution
	StatusCommandTimes MillisecondDistribution
	PostStatusTimes    MillisecondDistribution
}

type MillisecondDistribution struct {
	Samples int64
	Unknown int64
	Capped  bool
	Min     *int64
	P50     *int64
	P95     *int64
	P99     *int64
	Max     *int64
}

func newRepoStatusCacheMetrics(startedAt time.Time) repoStatusCacheMetrics {
	return repoStatusCacheMetrics{startedAt: startedAt}
}

func (m *repoStatusCacheMetrics) recordRequest() {
	m.mu.Lock()
	m.requests++
	m.mu.Unlock()
}

func (m *repoStatusCacheMetrics) recordFreshHit(age time.Duration) {
	m.mu.Lock()
	m.freshHits++
	m.freshHitAges.add(age)
	m.mu.Unlock()
}

func (m *repoStatusCacheMetrics) recordMiss() {
	m.mu.Lock()
	m.misses++
	m.mu.Unlock()
}

func (m *repoStatusCacheMetrics) recordSharedLoadRequest() {
	m.mu.Lock()
	m.sharedLoadRequests++
	m.mu.Unlock()
}

func (m *repoStatusCacheMetrics) recordLoad() {
	m.mu.Lock()
	m.loads++
	m.mu.Unlock()
}

func (m *repoStatusCacheMetrics) recordLoadError(duration time.Duration) {
	m.mu.Lock()
	m.loadErrors++
	m.loadDurations.add(duration)
	m.mu.Unlock()
}

func (m *repoStatusCacheMetrics) recordLoadDuration(duration time.Duration) {
	m.mu.Lock()
	m.loadDurations.add(duration)
	m.mu.Unlock()
}

func (m *repoStatusCacheMetrics) recordStatusCommandDuration(duration time.Duration) {
	m.mu.Lock()
	m.statusCommandTimes.add(duration)
	m.mu.Unlock()
}

func (m *repoStatusCacheMetrics) recordPostStatusDuration(duration time.Duration) {
	m.mu.Lock()
	m.postStatusTimes.add(duration)
	m.mu.Unlock()
}

func (m *repoStatusCacheMetrics) recordInvalidatedLoad() {
	m.mu.Lock()
	m.invalidatedLoads++
	m.mu.Unlock()
}

func (m *repoStatusCacheMetrics) snapshot() RepoStatusCacheMetricsSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return RepoStatusCacheMetricsSnapshot{
		StartedAt: m.startedAt, Requests: m.requests, FreshHits: m.freshHits,
		Misses: m.misses, SharedLoadRequests: m.sharedLoadRequests, Loads: m.loads,
		LoadErrors: m.loadErrors, InvalidatedLoads: m.invalidatedLoads,
		FreshHitAges: m.freshHitAges.distribution(), LoadDurations: m.loadDurations.distribution(),
		StatusCommandTimes: m.statusCommandTimes.distribution(), PostStatusTimes: m.postStatusTimes.distribution(),
	}
}

func (samples *boundedMillis) add(duration time.Duration) {
	if duration < 0 {
		samples.unknown++
		return
	}
	value := duration.Milliseconds()
	if len(samples.values) < repoCacheMetricSampleLimit {
		samples.values = append(samples.values, value)
		return
	}
	samples.values[samples.next] = value
	samples.next = (samples.next + 1) % repoCacheMetricSampleLimit
	samples.capped = true
}

func (samples boundedMillis) distribution() MillisecondDistribution {
	ordered := append([]int64(nil), samples.values...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })
	out := MillisecondDistribution{Samples: int64(len(ordered)), Unknown: samples.unknown, Capped: samples.capped}
	if len(ordered) == 0 {
		return out
	}
	min, max := ordered[0], ordered[len(ordered)-1]
	out.Min, out.Max = &min, &max
	p50 := percentileMillis(ordered, 0.50)
	out.P50 = &p50
	if len(ordered) >= 20 {
		p95 := percentileMillis(ordered, 0.95)
		out.P95 = &p95
	}
	if len(ordered) >= 100 {
		p99 := percentileMillis(ordered, 0.99)
		out.P99 = &p99
	}
	return out
}

func percentileMillis(ordered []int64, percentile float64) int64 {
	index := int(math.Ceil(float64(len(ordered))*percentile)) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(ordered) {
		index = len(ordered) - 1
	}
	return ordered[index]
}
