package cliutil

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestPortCachePartitionsRuntimeAuthority(t *testing.T) {
	t.Setenv("VROOLI_DESKTOP_MODE", "false")
	t.Setenv("VROOLI_HOME", t.TempDir())
	desktop, peer, registry := desktopPortLookupFn, peerRecordLookupFn, runtimeRegistryLookupFn
	defer func() { desktopPortLookupFn, peerRecordLookupFn, runtimeRegistryLookupFn = desktop, peer, registry }()
	peerRecordLookupFn = func(string, string) ScenarioPortOutcome { return ScenarioPortOutcome{} }
	runtimeRegistryLookupFn = func(context.Context, string, string) ScenarioPortOutcome { return ScenarioPortOutcome{} }
	port := "15001"
	calls := 0
	lookup := func(context.Context, string, string) ScenarioPortOutcome {
		calls++
		if port == "" {
			return ScenarioPortOutcome{Err: &ScenarioPortError{Code: ScenarioPortCodeNotRunning}}
		}
		return ScenarioPortOutcome{Port: port}
	}
	desktopPortLookupFn = lookup
	defer SetPortLookupRunner(lookup)()
	check := func(want string) {
		t.Helper()
		port = want
		before := calls
		for range 2 {
			out := LookupScenarioPort(context.Background(), "svc", "API_PORT", PortCachePolicy{MaxAge: time.Minute, NegativeMaxAge: time.Minute})
			if out.Port != want || (want == "" && !scenarioNotRunningOutcome(out)) {
				t.Errorf("got %+v, want port %q", out, want)
			}
		}
		if calls-before != 1 {
			t.Errorf("lookups=%d, want one per authority", calls-before)
		}
	}
	check("15001")
	t.Setenv("VROOLI_HOME", t.TempDir())
	check("")
	t.Setenv("VROOLI_HOME", t.TempDir())
	check("15002")
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	t.Setenv("APP_DATA_DIR", t.TempDir())
	t.Setenv("BUNDLE_ROOT", t.TempDir())
	check("15003")
	t.Setenv("APP_DATA_DIR", t.TempDir())
	check("15004")
	t.Setenv("BUNDLE_ROOT", t.TempDir())
	check("15005")
	if err := InvalidateScenarioPortCache(context.Background(), "svc", "API_PORT"); err != nil {
		t.Fatal(err)
	}
	check("15006")
}

func TestPortCacheRejectsAuthorityChangeDuringLookup(t *testing.T) {
	t.Setenv("VROOLI_DESKTOP_MODE", "false")
	t.Setenv("VROOLI_HOME", t.TempDir())
	original := os.Getenv("VROOLI_HOME")
	next := t.TempDir()
	calls := 0
	defer SetPortLookupRunner(func(context.Context, string, string) ScenarioPortOutcome {
		calls++
		if calls == 1 {
			t.Setenv("VROOLI_HOME", next)
		}
		return ScenarioPortOutcome{Port: "16000"}
	})()
	lookup := func() ScenarioPortOutcome {
		return LookupScenarioPort(context.Background(), "svc", "API_PORT", PortCachePolicy{MaxAge: time.Minute})
	}
	if out := lookup(); out.Err == nil || out.Resolved() {
		t.Errorf("cross-authority lookup succeeded: %+v", out)
	}
	t.Setenv("VROOLI_HOME", original)
	if out := lookup(); !out.Resolved() || calls != 2 {
		t.Errorf("stale result retained: %+v, calls=%d", out, calls)
	}
}

// Benchmark the warm serving path with an existing request deadline.
func BenchmarkPortCacheWithDeadline(b *testing.B) {
	b.Setenv("VROOLI_DESKTOP_MODE", "false")
	b.Setenv("VROOLI_HOME", b.TempDir())
	oldPeer := peerRecordLookupFn
	b.Cleanup(func() { peerRecordLookupFn = oldPeer; resetPortDetectorCache() })
	peerRecordLookupFn = func(string, string) ScenarioPortOutcome { return ScenarioPortOutcome{Port: "15123"} }
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	policy := PortCachePolicy{MaxAge: time.Minute}
	LookupScenarioPort(ctx, "fixture", "API_PORT", policy)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if out := LookupScenarioPort(ctx, "fixture", "API_PORT", policy); out.Port != "15123" {
			b.Fatal(out)
		}
	}
}
