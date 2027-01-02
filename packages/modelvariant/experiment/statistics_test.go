package experiment

import (
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

// [REQ:MS-STATS-001]
func TestPairedStatisticsCountsAndBootstrap(t *testing.T) {
	cases := []modelvariant.CaseResult{
		{CaseID: "a", BasePassed: false, Passed: true},
		{CaseID: "b", BasePassed: true, Passed: true},
		{CaseID: "c", BasePassed: true, Passed: false},
		{CaseID: "d", BasePassed: false, Passed: false},
		{CaseID: "e", BasePassed: true, Passed: true},
	}
	stats := pairedStatistics(cases, 42)
	if stats == nil {
		t.Fatal("no statistics")
	}
	if stats.CaseCount != 5 || stats.Wins != 1 || stats.Losses != 1 || stats.Ties != 3 {
		t.Fatalf("statistics = %+v", stats)
	}
	if stats.BasePassRate != 0.6 || stats.CandidatePassRate != 0.6 || stats.Delta != 0 {
		t.Fatalf("rates = %+v", stats)
	}
	if len(stats.DeltaCI95) != 2 || stats.DeltaCI95[0] > stats.DeltaCI95[1] {
		t.Fatalf("CI = %+v", stats.DeltaCI95)
	}
	again := pairedStatistics(cases, 42)
	if len(again.DeltaCI95) != 2 || again.DeltaCI95[0] != stats.DeltaCI95[0] || again.DeltaCI95[1] != stats.DeltaCI95[1] {
		t.Fatalf("bootstrap is not deterministic: %+v vs %+v", stats.DeltaCI95, again.DeltaCI95)
	}
}

func TestPairedStatisticsImprovementAndEdgeCases(t *testing.T) {
	cases := []modelvariant.CaseResult{
		{CaseID: "a", BasePassed: false, Passed: true},
		{CaseID: "b", BasePassed: false, Passed: true},
		{CaseID: "c", BasePassed: true, Passed: true},
	}
	stats := pairedStatistics(cases, 7)
	if stats.Delta <= 0 || stats.Wins != 2 || stats.Losses != 0 || stats.Ties != 1 {
		t.Fatalf("statistics = %+v", stats)
	}
	if stats.DeltaCI95[0] > 0 {
		t.Fatalf("three-case CI should remain wide: %+v", stats.DeltaCI95)
	}
	if pairedStatistics(nil, 1) != nil {
		t.Fatal("empty cases produced statistics")
	}
	one := pairedStatistics([]modelvariant.CaseResult{{CaseID: "a", Passed: true}}, 1)
	if one == nil || len(one.DeltaCI95) != 2 || one.DeltaCI95[0] != 1 || one.DeltaCI95[1] != 1 {
		t.Fatalf("one-case statistics = %+v", one)
	}
}

func TestCompareAttachesPairedStatistics(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	job := testJob(t, "exp-stats", "arm-lora", "job-stats", "pass_rate", 0.5, 0.8, true)
	job.Result.Evaluation.Cases = []modelvariant.CaseResult{
		{CaseID: "a", BasePassed: false, Passed: true},
		{CaseID: "b", BasePassed: true, Passed: true},
		{CaseID: "c", BasePassed: false, Passed: false},
	}
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store.Now = func() time.Time { return now }
	if _, err := store.Create(t.Context(), job, "", "stats", nil); err != nil {
		t.Fatal(err)
	}
	comparison, err := store.Compare(t.Context(), "exp-stats", fakeJobs{jobs: map[string]modelvariant.JobRecord{"job-stats": job}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(comparison.Arms) != 1 || comparison.Arms[0].Statistics == nil {
		t.Fatalf("comparison = %+v", comparison)
	}
	stats := comparison.Arms[0].Statistics
	if stats.Wins != 1 || stats.Losses != 0 || stats.Ties != 2 || stats.Delta <= 0 {
		t.Fatalf("stats = %+v", stats)
	}
}
