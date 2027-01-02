package evidence

import (
	"context"
	"math"
	"path/filepath"
	"testing"
)

func TestFailedProfileRefreshPreservesEarlierBatch(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	p := RouteProfile{RouteID: "fixture", Platform: "linux/amd64", Condition: "cpu", Phase: "cold", LatencyMs: 30, Source: "initial"}
	if err := store.UpsertRouteProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	p.LatencyMs = 1
	if err := store.UpsertRouteProfiles(ctx, []RouteProfile{p, {}}); err == nil {
		t.Fatal("invalid row accepted")
	}
	got, err := store.ListRouteProfiles(ctx)
	if err != nil || len(got) != 1 || got[0].LatencyMs != 30 {
		t.Fatalf("partial refresh: %+v %v", got, err)
	}
}

func TestProfileWriteRejectsUntraceableOrInvalidMeasurement(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "profiles.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	valid := RouteProfile{RouteID: "fixture", Platform: "linux/amd64", Condition: "cpu", Phase: "warm", Source: "test run", LatencyMs: 1}
	for name, mutate := range map[string]func(*RouteProfile){
		"default":  func(p *RouteProfile) { p.Source = "measurement" },
		"blank":    func(p *RouteProfile) { p.Source = " " },
		"nan":      func(p *RouteProfile) { p.LatencyMs = math.NaN() },
		"infinite": func(p *RouteProfile) { p.MemoryMB = math.Inf(1) },
		"future":   func(p *RouteProfile) { p.MeasuredAt = "9999-12-31T00:00:00Z" },
		"negative": func(p *RouteProfile) { p.DiskMB = -1 },
		"zero":     func(p *RouteProfile) { p.LatencyMs = 0 },
	} {
		p := valid
		mutate(&p)
		if err := store.UpsertRouteProfile(context.Background(), p); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}
