package collectors

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

func TestCachedSnapshotProvider_OneProbePerCycle(t *testing.T) {
	var calls int32
	now := time.Unix(0, 0)
	p := &CachedSnapshotProvider{
		ttl: 5 * time.Second,
		now: func() time.Time { return now },
		collect: func(context.Context) (hostinventory.Snapshot, error) {
			atomic.AddInt32(&calls, 1)
			return hostinventory.Snapshot{OS: "linux"}, nil
		},
	}

	// Three collectors (cpu/memory/gpu) within one cycle share the provider:
	// only the first probe should hit collect.
	for i := 0; i < 3; i++ {
		if _, err := p.Snapshot(context.Background()); err != nil {
			t.Fatalf("snapshot: %v", err)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("collect called %d times within TTL, want 1", got)
	}

	// After the TTL elapses, the next probe refreshes.
	now = now.Add(6 * time.Second)
	if _, err := p.Snapshot(context.Background()); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("collect called %d times after TTL, want 2", got)
	}
}

func TestCachedSnapshotProvider_LabelsCachedSnapshotStaleOnRefreshError(t *testing.T) {
	var fail bool
	now := time.Unix(0, 0)
	p := &CachedSnapshotProvider{
		ttl: time.Second,
		now: func() time.Time { return now },
		collect: func(context.Context) (hostinventory.Snapshot, error) {
			if fail {
				return hostinventory.Snapshot{}, context.DeadlineExceeded
			}
			return hostinventory.Snapshot{OS: "linux", Arch: "amd64"}, nil
		},
	}
	if _, err := p.Snapshot(context.Background()); err != nil {
		t.Fatalf("warm-up: %v", err)
	}
	now = now.Add(2 * time.Second) // expire cache
	fail = true
	snap, err := p.Snapshot(context.Background())
	if !errors.Is(err, ErrStaleHostSnapshot) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("refresh error = %v, want stale marker and original timeout", err)
	}
	if snap.Arch != "amd64" {
		t.Fatalf("expected stale snapshot served, got %+v", snap)
	}
}

func TestCachedSnapshotProviderDoesNotTreatClockRollbackAsFreshness(t *testing.T) {
	now := time.Unix(100, 0)
	fail := false
	p := &CachedSnapshotProvider{
		ttl: time.Second,
		now: func() time.Time { return now },
		collect: func(context.Context) (hostinventory.Snapshot, error) {
			if fail {
				return hostinventory.Snapshot{}, context.DeadlineExceeded
			}
			return hostinventory.Snapshot{OS: "linux"}, nil
		},
	}
	if _, err := p.Snapshot(context.Background()); err != nil {
		t.Fatal(err)
	}
	now = now.Add(-time.Second)
	fail = true
	if _, err := p.Snapshot(context.Background()); !errors.Is(err, ErrStaleHostSnapshot) {
		t.Fatalf("refresh error after clock rollback = %v, want stale marker", err)
	}
}

func TestCachedSnapshotProviderBacksOffRepeatedRefreshFailures(t *testing.T) {
	now := time.Unix(100, 0)
	fail := false
	calls := 0
	p := &CachedSnapshotProvider{
		ttl:        time.Second,
		retryAfter: 2 * time.Second,
		now:        func() time.Time { return now },
		collect: func(context.Context) (hostinventory.Snapshot, error) {
			calls++
			if fail {
				return hostinventory.Snapshot{}, context.DeadlineExceeded
			}
			return hostinventory.Snapshot{OS: "linux", Arch: "amd64"}, nil
		},
	}
	if _, err := p.Snapshot(context.Background()); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	fail = true
	for i := 0; i < 3; i++ {
		snapshot, err := p.Snapshot(context.Background())
		if !errors.Is(err, ErrStaleHostSnapshot) || snapshot.Arch != "amd64" {
			t.Fatalf("attempt %d returned snapshot=%+v error=%v, want stale cached facts", i+1, snapshot, err)
		}
	}
	if calls != 2 {
		t.Fatalf("collect called %d times before retry interval, want one failed refresh", calls)
	}
	now = now.Add(2 * time.Second)
	if _, err := p.Snapshot(context.Background()); !errors.Is(err, ErrStaleHostSnapshot) {
		t.Fatalf("retry error = %v, want stale cached facts", err)
	}
	if calls != 3 {
		t.Fatalf("collect called %d times after retry interval, want one retry", calls)
	}
}

func TestCachedSnapshotProviderBacksOffColdFailuresAndRecovers(t *testing.T) {
	now := time.Unix(100, 0)
	fail := true
	calls := 0
	p := &CachedSnapshotProvider{
		ttl:        time.Second,
		retryAfter: time.Second,
		now:        func() time.Time { return now },
		collect: func(context.Context) (hostinventory.Snapshot, error) {
			calls++
			if fail {
				return hostinventory.Snapshot{}, context.DeadlineExceeded
			}
			return hostinventory.Snapshot{OS: "linux"}, nil
		},
	}
	for i := 0; i < 3; i++ {
		if _, err := p.Snapshot(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("cold attempt %d error = %v, want original error", i+1, err)
		}
	}
	if calls != 1 {
		t.Fatalf("cold failure probe count = %d, want 1", calls)
	}
	now = now.Add(time.Second)
	fail = false
	snapshot, err := p.Snapshot(context.Background())
	if err != nil || snapshot.OS != "linux" {
		t.Fatalf("recovery snapshot=%+v error=%v", snapshot, err)
	}
	if calls != 2 {
		t.Fatalf("probe count after recovery = %d, want 2", calls)
	}
}

func TestCachedSnapshotProviderStartsBackoffAfterSlowFailureCompletes(t *testing.T) {
	now := time.Unix(100, 0)
	calls := 0
	p := &CachedSnapshotProvider{
		ttl:        time.Second,
		retryAfter: time.Second,
		now:        func() time.Time { return now },
		collect: func(context.Context) (hostinventory.Snapshot, error) {
			calls++
			now = now.Add(2 * time.Second) // The failed native probe outlasts the retry interval.
			return hostinventory.Snapshot{}, context.DeadlineExceeded
		},
	}
	for i := 0; i < 2; i++ {
		if _, err := p.Snapshot(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("attempt %d error = %v, want original probe failure", i+1, err)
		}
	}
	if calls != 1 {
		t.Fatalf("slow failed probe repeated %d times inside post-failure backoff, want once", calls)
	}
}
