package sqlite

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
)

func TestQueryProcessSamplesUsesOwnerScopedHalfOpenRangeAndLimit(t *testing.T) {
	repo, err := NewInMemoryRepository()
	if err != nil {
		t.Fatalf("repo: %v", err)
	}
	defer repo.Close()
	ctx := context.Background()
	start := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	end := start.Add(time.Minute)
	if err := repo.SaveProcessSamples(ctx, []repository.ProcessSample{
		{Timestamp: start, PID: 2, Owner: "device-control", Comm: "node", Cmdline: "secret command", Cwd: "/private"},
		{Timestamp: start.Add(5 * time.Second), PID: 3, Owner: "other", Comm: "other"},
		{Timestamp: start.Add(5 * time.Second), PID: 1, Owner: "device-control", Comm: "api"},
		{Timestamp: end, PID: 4, Owner: "device-control", Comm: "outside"},
	}); err != nil {
		t.Fatalf("save samples: %v", err)
	}
	rows, err := repo.QueryProcessSamples(ctx, repository.ProcessSampleQuery{Start: start, End: end, Owner: "device-control", Limit: 2})
	if err != nil {
		t.Fatalf("query samples: %v", err)
	}
	if len(rows) != 2 || rows[0].PID != 2 || rows[1].PID != 1 {
		t.Fatalf("rows = %#v, want owner rows in stable timestamp order", rows)
	}
	if rows[0].Cmdline != "" || rows[0].Cwd != "" {
		t.Fatalf("forensic projection unexpectedly returned sensitive process metadata: %#v", rows[0])
	}
}

func TestProcessTimeline_RanksByCPUAcrossRawRows(t *testing.T) {
	repo, err := NewInMemoryRepository()
	if err != nil {
		t.Fatalf("repo: %v", err)
	}
	defer repo.Close()
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Second)

	samples := []repository.ProcessSample{
		{Timestamp: base, PID: 1, Comm: "osv-scanner", Owner: "security-health", CPUPct: 80, RSSKB: 1000, SwapKB: 200, SwapStatus: "measured", Threads: 4},
		{Timestamp: base.Add(time.Second), PID: 1, Comm: "osv-scanner", Owner: "security-health", CPUPct: 120, RSSKB: 1200, SwapKB: 400, SwapStatus: "measured", Threads: 4},
		{Timestamp: base, PID: 2, Comm: "node", Owner: "web-console", CPUPct: 10, RSSKB: 5000, Threads: 8},
	}
	if err := repo.SaveProcessSamples(ctx, samples); err != nil {
		t.Fatalf("save: %v", err)
	}

	entries, err := repo.QueryProcessTimeline(ctx, repository.ProcessTimelineQuery{
		Start: base.Add(-time.Minute), End: base.Add(time.Minute), Top: 10,
	})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
	// security-health averages (80+120)/2 = 100% > web-console 10% -> ranked first.
	if entries[0].Owner != "security-health" {
		t.Fatalf("rank: first owner = %q, want security-health", entries[0].Owner)
	}
	if entries[0].CPUPct < 99 || entries[0].CPUPct > 101 {
		t.Fatalf("security-health avg CPU = %f, want ~100", entries[0].CPUPct)
	}
	if entries[0].SampleCount != 2 {
		t.Fatalf("sample_count = %d, want 2", entries[0].SampleCount)
	}
	if entries[0].RSSKB != 1100 {
		t.Fatalf("rss = %d, want average 1100", entries[0].RSSKB)
	}
	if entries[0].SwapKB != 300 {
		t.Fatalf("swap = %d, want average 300", entries[0].SwapKB)
	}
}

func TestProcessTimelineRanksSharesOneSelectedUnion(t *testing.T) {
	repo, err := NewInMemoryRepository()
	if err != nil {
		t.Fatalf("repo: %v", err)
	}
	defer repo.Close()
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Second)
	if err := repo.SaveProcessSamples(ctx, []repository.ProcessSample{
		{Timestamp: base, PID: 1, Comm: "cpu", Owner: "owner-cpu", CPUSeconds: 100, RSSKB: 1, SwapKB: 1, SwapStatus: "measured"},
		{Timestamp: base, PID: 2, Comm: "rss", Owner: "owner-rss", CPUSeconds: 1, RSSKB: 100, SwapKB: 1, SwapStatus: "measured"},
		{Timestamp: base, PID: 3, Comm: "swap", Owner: "owner-swap", CPUSeconds: 1, RSSKB: 1, SwapKB: 100, SwapStatus: "measured"},
	}); err != nil {
		t.Fatalf("save samples: %v", err)
	}
	got, err := repo.QueryProcessTimelineRanks(ctx, repository.ProcessTimelineQuery{Start: base.Add(-time.Second), End: base.Add(time.Second), Top: 3}, []string{"cpu_seconds", "rss", "swap"})
	if err != nil {
		t.Fatal(err)
	}
	if got["cpu_seconds"][0].Owner != "owner-cpu" || got["rss"][0].Owner != "owner-rss" || got["swap"][0].Owner != "owner-swap" {
		t.Fatalf("independent rankings=%+v", got)
	}
	if len(got["cpu_seconds"]) != 3 || len(got["rss"]) != 3 || len(got["swap"]) != 3 {
		t.Fatalf("rankings do not share the expected selected union: %+v", got)
	}
}

func TestLM16ProcessTimelineReportsAllAccumulatedGroups(t *testing.T) {
	repo, err := NewInMemoryRepository()
	if err != nil {
		t.Fatalf("repo: %v", err)
	}
	defer repo.Close()
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Second)
	samples := make([]repository.ProcessSample, 0, 12)
	for i := 0; i < 12; i++ {
		samples = append(samples, repository.ProcessSample{
			Timestamp: base, PID: 100 + i, Comm: fmt.Sprintf("worker-%02d", i), Owner: fmt.Sprintf("owner-%02d", i),
			CPUSeconds: float64(i + 1), RSSKB: int64(i + 1), SwapKB: int64(i + 1), SwapStatus: "measured",
		})
	}
	if err := repo.SaveProcessSamples(ctx, samples); err != nil {
		t.Fatalf("save samples: %v", err)
	}
	got, err := repo.QueryProcessTimelineRanks(ctx, repository.ProcessTimelineQuery{
		Start: base.Add(-time.Second), End: base.Add(time.Second), Top: repository.AllProcessTimelineGroups,
	}, []string{"cpu_seconds", "rss", "swap"})
	if err != nil {
		t.Fatalf("query all groups: %v", err)
	}
	for _, rank := range []string{"cpu_seconds", "rss", "swap"} {
		if len(got[rank]) != 12 {
			t.Errorf("%s returned %d groups, want all 12: %+v", rank, len(got[rank]), got[rank])
		}
	}
}

func TestProcessTimeline_OwnerFilter(t *testing.T) {
	repo, _ := NewInMemoryRepository()
	defer repo.Close()
	ctx := context.Background()
	base := time.Now().UTC()

	_ = repo.SaveProcessSamples(ctx, []repository.ProcessSample{
		{Timestamp: base, PID: 1, Comm: "a", Owner: "security-health", CPUPct: 50},
		{Timestamp: base, PID: 2, Comm: "b", Owner: "web-console", CPUPct: 90},
	})

	entries, err := repo.QueryProcessTimeline(ctx, repository.ProcessTimelineQuery{
		Start: base.Add(-time.Minute), End: base.Add(time.Minute), Owner: "security-health", Top: 10,
	})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(entries) != 1 || entries[0].Owner != "security-health" {
		t.Fatalf("owner filter returned %+v", entries)
	}
}

func TestRollupProcessSamples_AggregatesAndPrunesRaw(t *testing.T) {
	repo, _ := NewInMemoryRepository()
	defer repo.Close()
	ctx := context.Background()

	// Two raw rows in the same minute for the same owner+comm.
	minute := time.Date(2026, 6, 24, 10, 30, 0, 0, time.UTC)
	_ = repo.SaveProcessSamples(ctx, []repository.ProcessSample{
		{Timestamp: minute.Add(5 * time.Second), PID: 1, Comm: "osv-scanner", Owner: "security-health", CPUPct: 60, RSSKB: 100, SwapKB: 50, SwapStatus: "measured", GPUVRAMMB: 40},
		{Timestamp: minute.Add(40 * time.Second), PID: 1, Comm: "osv-scanner", Owner: "security-health", CPUPct: 100, RSSKB: 300, SwapKB: 150, SwapStatus: "measured", GPUVRAMMB: 80},
	})

	res, err := repo.RollupProcessSamples(ctx, time.Time{}, minute.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("rollup: %v", err)
	}
	if res.RawRowsConsumed != 2 {
		t.Fatalf("consumed %d raw rows, want 2", res.RawRowsConsumed)
	}
	if res.RollupRows != 1 {
		t.Fatalf("produced %d rollup rows, want 1", res.RollupRows)
	}

	// Raw rows must be gone after rollup.
	raw, _ := repo.QueryProcessTimeline(ctx, repository.ProcessTimelineQuery{
		Start: minute.Add(-time.Minute), End: minute.Add(2 * time.Minute), Top: 10,
	})
	if len(raw) != 1 {
		t.Fatalf("post-rollup entries = %d, want 1 (from rollup)", len(raw))
	}
	e := raw[0]
	if !e.Aggregated {
		t.Fatalf("entry should be marked aggregated")
	}
	// avg of 60 and 100 = 80.
	if e.CPUPct < 79 || e.CPUPct > 81 {
		t.Fatalf("rollup avg CPU = %f, want ~80", e.CPUPct)
	}
	if e.SampleCount != 2 {
		t.Fatalf("rollup sample_count = %d, want 2", e.SampleCount)
	}
	if e.RSSKB != 200 {
		t.Fatalf("rollup average rss = %d, want 200", e.RSSKB)
	}
	if e.SwapKB != 100 {
		t.Fatalf("rollup average swap = %d, want 100", e.SwapKB)
	}
	if e.GPUVRAMMB != 80 {
		t.Fatalf("rollup max GPU VRAM = %.1f, want 80", e.GPUVRAMMB)
	}
}

func TestRollupProcessSamplesResumesAfterLaterWindowFailure(t *testing.T) {
	repo, err := NewInMemoryRepository()
	if err != nil {
		t.Fatalf("repo: %v", err)
	}
	defer repo.Close()
	ctx := context.Background()
	start := time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Hour)
	if err := repo.SaveProcessSamples(ctx, []repository.ProcessSample{
		{Timestamp: start.Add(10 * time.Minute), PID: 1, Comm: "first-window", Owner: "system-monitor", CPUPct: 10},
		{Timestamp: start.Add(time.Hour), PID: 2, Comm: "boundary-window", Owner: "system-monitor", CPUPct: 15},
		{Timestamp: start.Add(time.Hour + 10*time.Minute), PID: 2, Comm: "later-window", Owner: "system-monitor", CPUPct: 20},
		{Timestamp: end, PID: 3, Comm: "at-end", Owner: "system-monitor", CPUPct: 30},
	}); err != nil {
		t.Fatalf("save samples: %v", err)
	}
	if _, err := repo.db.ExecContext(ctx, `CREATE TRIGGER fail_later_rollup
		BEFORE INSERT ON process_sample_rollups
		WHEN NEW.comm = 'later-window'
		BEGIN SELECT RAISE(ABORT, 'seeded later-window failure'); END`); err != nil {
		t.Fatalf("create seeded failure: %v", err)
	}

	partial, err := repo.RollupProcessSamples(ctx, start, end)
	if err == nil || !strings.Contains(err.Error(), "seeded later-window failure") {
		t.Fatalf("rollup error = %v, want seeded later-window failure", err)
	}
	if partial.RawRowsConsumed != 1 || partial.RollupRows != 1 {
		t.Fatalf("committed progress = %+v, want one committed row in the first window", partial)
	}
	assertProcessRollupRows(t, repo, []string{"first-window"})
	assertRawProcessSampleNames(t, repo, []string{"boundary-window", "later-window", "at-end"})

	if _, err := repo.db.ExecContext(ctx, "DROP TRIGGER fail_later_rollup"); err != nil {
		t.Fatalf("remove seeded failure: %v", err)
	}
	retried, err := repo.RollupProcessSamples(ctx, time.Time{}, end)
	if err != nil {
		t.Fatalf("retry rollup: %v", err)
	}
	if retried.RawRowsConsumed != 2 || retried.RollupRows != 2 {
		t.Fatalf("retry progress = %+v, want only the remaining window", retried)
	}
	assertProcessRollupRows(t, repo, []string{"first-window", "boundary-window", "later-window"})
	assertRawProcessSampleNames(t, repo, []string{"at-end"})
}

func TestRollupProcessSamplesEmptyAndCanceledWindows(t *testing.T) {
	repo, err := NewInMemoryRepository()
	if err != nil {
		t.Fatalf("repo: %v", err)
	}
	defer repo.Close()
	start := time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)

	empty, err := repo.RollupProcessSamples(context.Background(), start, start.Add(time.Hour))
	if err != nil || empty.RawRowsConsumed != 0 || empty.RollupRows != 0 {
		t.Fatalf("empty explicit window = %+v, err=%v", empty, err)
	}
	noBacklog, err := repo.RollupProcessSamples(context.Background(), time.Time{}, start.Add(time.Hour))
	if err != nil || noBacklog.RawRowsConsumed != 0 || noBacklog.RollupRows != 0 {
		t.Fatalf("empty backlog = %+v, err=%v", noBacklog, err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := repo.RollupProcessSamples(canceled, start, start.Add(time.Hour)); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled rollup error = %v, want context.Canceled", err)
	}
	noRange, err := repo.RollupProcessSamples(context.Background(), start.Add(time.Hour), start)
	if err != nil || noRange.RawRowsConsumed != 0 || noRange.RollupRows != 0 {
		t.Fatalf("empty interval = %+v, err=%v", noRange, err)
	}
}

func assertProcessRollupRows(t *testing.T, repo *Repository, want []string) {
	t.Helper()
	rows, err := repo.db.QueryContext(context.Background(), "SELECT comm, sample_count FROM process_sample_rollups ORDER BY minute")
	if err != nil {
		t.Fatalf("query rollups: %v", err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var comm string
		var samples int64
		if err := rows.Scan(&comm, &samples); err != nil {
			t.Fatalf("scan rollup: %v", err)
		}
		if samples != 1 {
			t.Fatalf("rollup %q has sample_count=%d, want 1 after retry", comm, samples)
		}
		got = append(got, comm)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read rollups: %v", err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("rollup names = %v, want %v", got, want)
	}
}

func assertRawProcessSampleNames(t *testing.T, repo *Repository, want []string) {
	t.Helper()
	rows, err := repo.db.QueryContext(context.Background(), "SELECT comm FROM process_samples ORDER BY ts")
	if err != nil {
		t.Fatalf("query raw samples: %v", err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var comm string
		if err := rows.Scan(&comm); err != nil {
			t.Fatalf("scan raw sample: %v", err)
		}
		got = append(got, comm)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read raw samples: %v", err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("raw sample names = %v, want %v", got, want)
	}
}

func TestProcessTimelineIncludesOnlyFullyContainedRollupMinutes(t *testing.T) {
	repo, err := NewInMemoryRepository()
	if err != nil {
		t.Fatalf("repo: %v", err)
	}
	defer repo.Close()
	ctx := context.Background()
	start := time.Date(2026, 11, 12, 22, 22, 0, 0, time.UTC)
	var samples []repository.ProcessSample
	for minute := start; minute.Before(start.Add(3 * time.Minute)); minute = minute.Add(time.Minute) {
		for _, offset := range []time.Duration{10 * time.Second, 40 * time.Second} {
			samples = append(samples, repository.ProcessSample{
				Timestamp: minute.Add(offset), PID: 7, Owner: "image-tools", Comm: "sd-cli", CPUPct: 100,
			})
		}
	}
	if err := repo.SaveProcessSamples(ctx, samples); err != nil {
		t.Fatalf("save samples: %v", err)
	}
	if _, err := repo.RollupProcessSamples(ctx, start, start.Add(3*time.Minute)); err != nil {
		t.Fatalf("rollup: %v", err)
	}
	entries, err := repo.QueryProcessTimeline(ctx, repository.ProcessTimelineQuery{
		Start: start.Add(10 * time.Second), End: start.Add(2*time.Minute + 10*time.Second), Top: 10, Rank: "cpu_seconds",
	})
	if err != nil {
		t.Fatalf("query timeline: %v", err)
	}
	if len(entries) != 1 || entries[0].SampleCount != 2 || !entries[0].FirstSeen.Equal(start.Add(time.Minute)) || !entries[0].LastSeen.Equal(start.Add(2*time.Minute)) {
		t.Fatalf("timeline = %+v, want only the fully contained middle-minute rollup", entries)
	}
}

func TestPruneProcessRollupsBefore(t *testing.T) {
	repo, _ := NewInMemoryRepository()
	defer repo.Close()
	ctx := context.Background()

	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	_ = repo.SaveProcessSamples(ctx, []repository.ProcessSample{
		{Timestamp: old.Add(time.Second), PID: 1, Comm: "x", Owner: "a", CPUPct: 5},
	})
	if _, err := repo.RollupProcessSamples(ctx, time.Time{}, old.Add(time.Hour)); err != nil {
		t.Fatalf("rollup: %v", err)
	}
	pruned, err := repo.PruneProcessRollupsBefore(ctx, old.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if pruned != 1 {
		t.Fatalf("pruned %d rollups, want 1", pruned)
	}
}
