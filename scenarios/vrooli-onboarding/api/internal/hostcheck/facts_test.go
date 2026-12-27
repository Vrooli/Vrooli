package hostcheck

import (
	"context"
	"testing"
	"time"
)

func withHostFactsProbe(t *testing.T, probe func(context.Context) (ComputerFacts, error)) {
	t.Helper()
	hostFactsMu.Lock()
	originalProbe := Probe
	originalCached := cachedHostFacts
	originalCachedAt := cachedHostFactsAt
	Probe = probe
	cachedHostFacts = ComputerFacts{}
	cachedHostFactsAt = time.Time{}
	hostFactsMu.Unlock()
	t.Cleanup(func() {
		hostFactsMu.Lock()
		Probe = originalProbe
		cachedHostFacts = originalCached
		cachedHostFactsAt = originalCachedAt
		hostFactsMu.Unlock()
	})
}

func TestHostFactsHealthyPathIsCached(t *testing.T) {
	calls := 0
	withHostFactsProbe(t, func(context.Context) (ComputerFacts, error) {
		calls++
		cpu := 8
		return ComputerFacts{Available: true, CPUCount: &cpu, Platform: "linux/amd64"}, nil
	})

	for range 2 {
		if facts := Facts(context.Background()); !facts.Available || facts.CPUCount == nil || *facts.CPUCount != 8 {
			t.Fatalf("facts = %+v", facts)
		}
	}
	if calls != 1 {
		t.Fatalf("probe calls = %d, want one cached probe", calls)
	}
}

func TestHostFactsWaitAtMostTwoSeconds(t *testing.T) {
	withHostFactsProbe(t, func(ctx context.Context) (ComputerFacts, error) {
		<-ctx.Done()
		return ComputerFacts{}, ctx.Err()
	})

	started := time.Now()
	if facts := Facts(context.Background()); facts.Available || facts.Reason == "" {
		t.Fatalf("a computer that does not answer = %+v", facts)
	}
	if elapsed := time.Since(started); elapsed > 2500*time.Millisecond {
		t.Fatalf("timeout took %s", elapsed)
	}
}

func TestHostFactsPartialProbeKeepsAvailableFields(t *testing.T) {
	withHostFactsProbe(t, func(context.Context) (ComputerFacts, error) {
		memory := uint64(123)
		return ComputerFacts{Available: true, MemoryTotalBytes: &memory}, context.DeadlineExceeded
	})

	if facts := Facts(context.Background()); !facts.Available || facts.MemoryTotalBytes == nil || *facts.MemoryTotalBytes != 123 {
		t.Fatalf("what was found is lost: %+v", facts)
	}
}
