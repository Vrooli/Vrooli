package capacity

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/testenv"
)

func TestFootprintIsMonotonicAndIsolatedByTunablesKey(t *testing.T) {
	ctx := context.Background()
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(ctx, Config{DBPath: path})
	})
	at := time.Date(2026, 9, 4, 12, 0, 0, 0, time.UTC)
	keyTwo := "num_parallel=2"
	keyFour := "num_parallel=4"
	for _, observation := range []FootprintObservation{
		{Resource: "ollama", Rung: "qwen3.5:9b", TunablesKey: keyTwo, Bytes: 11 << 30, Source: FootprintSourceMeasured, ObservedAt: at},
		{Resource: "ollama", Rung: "qwen3.5:9b", TunablesKey: keyTwo, Bytes: 10 << 30, Source: FootprintSourceMeasured, ObservedAt: at.Add(time.Hour)},
		{Resource: "ollama", Rung: "qwen3.5:9b", TunablesKey: keyFour, Bytes: 14 << 30, Source: FootprintSourceMeasured, ObservedAt: at.Add(2 * time.Hour)},
	} {
		if _, err := store.RecordFootprint(ctx, observation); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := store.ListFootprints(ctx, FootprintFilter{Resource: "ollama", TunablesKey: &keyTwo})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].PeakBytes != 11<<30 || rows[0].Source != FootprintSourceMeasured || rows[0].Samples != 2 {
		t.Fatalf("num_parallel=2 rows = %+v, want the 11 GiB high-water mark over two samples; a smaller sample does not lower it", rows)
	}
	if rows[0].LastSeenAt.Sub(rows[0].FirstSeenAt) != time.Hour {
		t.Fatalf("footprint did not outlive sampling half-life: %+v", rows[0])
	}
}

func TestClaimGCDoesNotDeleteFootprints(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "capacity.db")
	store, err := NewSQLiteStore(ctx, Config{DBPath: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	at := time.Date(2026, 9, 4, 12, 0, 0, 0, time.UTC)
	if _, err := store.RecordFootprint(ctx, FootprintObservation{Resource: "ollama", Rung: "small", Bytes: 4 << 30, Source: FootprintSourceMeasured, ObservedAt: at}); err != nil {
		t.Fatal(err)
	}
	claim, err := store.CreateClaim(ctx, sampleClaim(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReleaseClaim(ctx, claim.ClaimID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GCTerminalClaims(ctx, time.Now().UTC().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	rows, err := store.ListFootprints(ctx, FootprintFilter{})
	if err != nil || len(rows) != 1 {
		t.Fatalf("footprints after claim GC = %+v, err=%v; want one durable row", rows, err)
	}
}

// A reset clears exactly what it names: one rung under one tunables key, one
// rung under every key, or a whole resource. Other resources are untouched.
func TestResetFootprintsClearsExactlyTheNamedRows(t *testing.T) {
	ctx := context.Background()
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(ctx, Config{DBPath: path})
	})
	for _, o := range []FootprintObservation{
		{Resource: "ollama", Rung: "gemma4:12b", TunablesKey: "num_parallel=1"},
		{Resource: "ollama", Rung: "gemma4:12b", TunablesKey: "num_parallel=2"},
		{Resource: "ollama", Rung: "qwen3.5:9b", TunablesKey: "num_parallel=2"},
		{Resource: "ollama", Rung: "qwen3.5:4b", TunablesKey: "num_parallel=2"},
		{Resource: "reranker", Rung: "gemma4:12b"},
	} {
		o.Bytes, o.Source, o.ObservedAt = 1, FootprintSourceMeasured, time.Now()
		if _, err := store.RecordFootprint(ctx, o); err != nil {
			t.Fatal(err)
		}
	}
	remaining := func() []string {
		t.Helper()
		rows, err := store.ListFootprints(ctx, FootprintFilter{})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, row := range rows {
			out = append(out, row.Resource+"/"+row.Rung+"/"+row.TunablesKey)
		}
		sort.Strings(out)
		return out
	}
	key := "num_parallel=2"
	for _, step := range []struct {
		filter FootprintFilter
		reset  int64
		left   []string
	}{
		{FootprintFilter{Resource: "ollama", Rung: "gemma4:12b", TunablesKey: &key}, 1,
			[]string{"ollama/gemma4:12b/num_parallel=1", "ollama/qwen3.5:4b/num_parallel=2", "ollama/qwen3.5:9b/num_parallel=2", "reranker/gemma4:12b/"}},
		{FootprintFilter{Resource: "ollama", Rung: "qwen3.5:9b"}, 1,
			[]string{"ollama/gemma4:12b/num_parallel=1", "ollama/qwen3.5:4b/num_parallel=2", "reranker/gemma4:12b/"}},
		{FootprintFilter{Resource: "ollama"}, 2, []string{"reranker/gemma4:12b/"}},
	} {
		reset, err := store.ResetFootprints(ctx, step.filter)
		if err != nil || reset != step.reset {
			t.Fatalf("ResetFootprints(%+v) = %d, %v; want %d", step.filter, reset, err, step.reset)
		}
		if got := remaining(); strings.Join(got, ",") != strings.Join(step.left, ",") {
			t.Fatalf("after reset %+v rows = %v, want %v", step.filter, got, step.left)
		}
	}
}

// A seed is a declared amount, not evidence. The first measurement replaces a
// seed row outright, and a seed never changes a measured row. The last case is
// the one that happened on a live ledger: a binary older than the sizing rule
// wrote a claim's sized amount as a seed over the measurement it came from.
func TestMeasurementReplacesASeedAndASeedNeverHidesAMeasurement(t *testing.T) {
	ctx := context.Background()
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) { return NewSQLiteStore(ctx, Config{DBPath: path}) })
	at := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	record := func(bytes int64, source string) Footprint {
		t.Helper()
		f, err := store.RecordFootprint(ctx, FootprintObservation{Resource: "model", Rung: "gpu", Bytes: bytes, Source: source, ObservedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		at = at.Add(time.Minute)
		return f
	}
	seeded := record(12*gib, FootprintSourceManifestDefault)
	if seeded.Samples != 0 || seeded.Source != FootprintSourceManifestDefault {
		t.Fatalf("manifest seed counted as measurement: %+v", seeded)
	}
	first := record(4*gib, FootprintSourceMeasured)
	if first.PeakBytes != 4*gib || first.Source != FootprintSourceMeasured || first.Samples != 1 {
		t.Fatalf("first measurement did not replace the seed: %+v", first)
	}
	higher := record(5*gib, FootprintSourceMeasured)
	lower := record(3*gib, FootprintSourceMeasured)
	if higher.PeakBytes != 5*gib || lower.PeakBytes != 5*gib || lower.Samples != 3 {
		t.Fatalf("measurements are not a high-water mark: %+v then %+v", higher, lower)
	}
	for _, seed := range []int64{4 * gib, 9 * gib} {
		after := record(seed, FootprintSourceManifestDefault)
		if after.PeakBytes != 5*gib || after.Source != FootprintSourceMeasured || after.Samples != 3 {
			t.Fatalf("a %d-byte seed changed measured evidence: %+v", seed, after)
		}
	}
}

// An older binary writes its seed with its own statement, which lets a larger
// seed take the peak and the label while keeping the measured sample count.
// The next measurement must not inherit that count: one sample is one sample.
func TestMeasurementAfterAnOlderBinarysSeedStartsCountingAgain(t *testing.T) {
	ctx := context.Background()
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) { return NewSQLiteStore(ctx, Config{DBPath: path}) })
	at := time.Date(2026, 12, 10, 11, 45, 0, 0, time.UTC)
	if _, err := store.db.ExecContext(ctx, `
INSERT INTO capacity_footprints(resource, rung, tunables_key, gpu_index, peak_bytes, samples, first_seen_at, last_seen_at, source)
VALUES ('whisper', 'vulkan', '', 0, ?, 451534, ?, ?, 'manifest_default')`, int64(4303460762), formatTime(at), formatTime(at)); err != nil {
		t.Fatal(err)
	}
	got, err := store.RecordFootprint(ctx, FootprintObservation{Resource: "whisper", Rung: "vulkan", Bytes: 3 * gib, Source: FootprintSourceMeasured, ObservedAt: at.Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if got.PeakBytes != 3*gib || got.Source != FootprintSourceMeasured || got.Samples != 1 {
		t.Fatalf("measurement after an overwritten row = %+v, want the measurement alone with one sample", got)
	}
}
