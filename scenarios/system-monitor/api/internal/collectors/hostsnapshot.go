package collectors

// DOC: docs/internal/SEAMS.md#host-snapshot-provider

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

// Load and memory readings expire before the shared hardware inventory does.
// Share one short-lived sample between CPU and memory and keep hardware
// discovery on its own cadence for GPU and profile selection. This also avoids
// walking the full device tree on every CPU cycle on macOS/Windows, where that
// inventory probe is much heavier than reading load and memory counters.
func NewLoadAndMemoryProvider(_ SnapshotProvider) SnapshotProvider {
	p := NewCachedSnapshotProvider(0)
	p.collect = func(context.Context) (hostinventory.Snapshot, error) {
		return hostinventory.SystemCollector().CollectLoadAndMemory(), nil
	}
	return p
}

type SnapshotProvider interface {
	Snapshot(ctx context.Context) (hostinventory.Snapshot, error)
}

// ErrStaleHostSnapshot means the provider could not refresh its cached host
// observations. The accompanying snapshot may be useful for diagnosis, but
// collectors must preserve its original observation times and must not report
// its values as current measurements.
var ErrStaleHostSnapshot = errors.New("cached host snapshot is stale")

// CachedSnapshotProvider memoizes the most recent snapshot for a short TTL so
// collectors that fire within the same cycle (or back-to-back on-demand reads)
// reuse one probe. It is safe for concurrent use.
type CachedSnapshotProvider struct {
	ttl        time.Duration
	retryAfter time.Duration
	collect    func(ctx context.Context) (hostinventory.Snapshot, error)
	now        func() time.Time

	mu            sync.Mutex
	cached        hostinventory.Snapshot
	cachedAt      time.Time
	hasValue      bool
	lastFailureAt time.Time
	lastError     error
	hasError      bool
}

// NewCachedSnapshotProvider builds a provider backed by the real host inventory.
// A non-positive ttl falls back to 5s — long enough to cover one collection
// cycle's collectors, short enough that on-demand reads stay fresh.
func NewCachedSnapshotProvider(ttl time.Duration) *CachedSnapshotProvider {
	if ttl <= 0 {
		ttl = 5 * time.Second
	}
	return &CachedSnapshotProvider{
		ttl:        ttl,
		retryAfter: time.Second,
		collect:    hostinventory.Collect,
		now:        time.Now,
	}
}

// Snapshot returns a cached snapshot when fresh, otherwise collects a new one.
func (p *CachedSnapshotProvider) Snapshot(ctx context.Context) (hostinventory.Snapshot, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.hasValue {
		age := p.now().Sub(p.cachedAt)
		if age >= 0 && age < p.ttl {
			return p.cached, nil
		}
	}
	now := p.now()
	retryAfter := p.retryAfter
	if retryAfter <= 0 {
		retryAfter = time.Second
	}
	if p.hasError && now.Sub(p.lastFailureAt) < retryAfter {
		return p.lastResult()
	}
	snap, err := p.collect(ctx)
	if err != nil {
		p.lastFailureAt = p.now()
		p.lastError = err
		p.hasError = true
		// Retain the last facts for diagnosis, while making staleness explicit
		// so downstream collectors cannot silently relabel them as current.
		if p.hasValue {
			return p.cached, errors.Join(ErrStaleHostSnapshot, err)
		}
		return snap, err
	}
	p.cached = snap
	p.cachedAt = p.now()
	p.hasValue = true
	p.lastError = nil
	p.hasError = false
	return snap, nil
}

func (p *CachedSnapshotProvider) lastResult() (hostinventory.Snapshot, error) {
	if p.hasValue {
		return p.cached, errors.Join(ErrStaleHostSnapshot, p.lastError)
	}
	return hostinventory.Snapshot{}, p.lastError
}

// defaultSnapshotProvider is the per-collector fallback used when no shared
// provider was injected (e.g. a collector constructed directly in a test). It
// caches at the same short TTL so even un-wired collectors don't re-probe on
// every call.
func defaultSnapshotProvider() SnapshotProvider {
	return NewCachedSnapshotProvider(0)
}
