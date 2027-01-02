package orchestration

import (
	"testing"
	"time"

	"agent-manager/internal/domain"
	"github.com/google/uuid"
)

func TestRunTreeEffortWindowClipsIntervalsAndAddsParallelRuns(t *testing.T) {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	from, to := base.Add(2*time.Minute), base.Add(8*time.Minute)
	root := effortNode("fresh", "complete", base, base.Add(4*time.Minute), base.Add(7*time.Minute))
	child := effortNode("fresh", "complete", base.Add(3*time.Minute), base.Add(6*time.Minute))
	root.Children = []*RunTreeNode{child}
	got := applyRunTreeEffortWindow(&RunTree{Root: root, NodeCount: 2}, from, to)
	// root contributes 2m (2-4) + 3m (4-7); child contributes 3m (3-6).
	if got.EffortActiveMS == nil || *got.EffortActiveMS != int64(8*time.Minute/time.Millisecond) {
		t.Fatalf("additive clipped effort = %v, want 8m", got.EffortActiveMS)
	}
	if root.EffortActiveMS == nil || *root.EffortActiveMS != int64(5*time.Minute/time.Millisecond) ||
		child.EffortActiveMS == nil || *child.EffortActiveMS != int64(3*time.Minute/time.Millisecond) {
		t.Fatalf("run clipped effort root=%v child=%v", root.EffortActiveMS, child.EffortActiveMS)
	}
	if got.EffortCoverage != "complete" || got.EffortFreshness != "fresh" {
		t.Fatalf("coverage/freshness = %s/%s", got.EffortCoverage, got.EffortFreshness)
	}
}

func TestRunTreeEffortWindowUsesFiveMinuteReportGap(t *testing.T) {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	node := effortNode("fresh", "complete", base, base.Add(5*time.Minute), base.Add(10*time.Minute+time.Nanosecond), base.Add(15*time.Minute))
	got := applyRunTreeEffortWindow(&RunTree{Root: node, NodeCount: 1}, base, base.Add(20*time.Minute))
	if got.EffortActiveMS == nil || *got.EffortActiveMS != int64((10*time.Minute-time.Millisecond)/time.Millisecond) {
		t.Fatalf("five-minute gap boundary effort = %v, want 9m59.999999s", got.EffortActiveMS)
	}
}

func TestRunTreeEffortWindowPreservesUnknownStalePartialAndUnavailable(t *testing.T) {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	root := effortNode("fresh", "complete")
	missing := effortNode("missing", "unknown")
	stale := effortNode("stale", "unknown", base, base.Add(time.Minute))
	partial := effortNode("fresh", "partial", base, base.Add(time.Minute), base.Add(2*time.Minute))
	partial.MeasurementReason = "transcript_incomplete"
	unavailable := effortNode("unavailable", "unknown")
	root.Children = []*RunTreeNode{missing, stale, partial, unavailable}
	got := applyRunTreeEffortWindow(&RunTree{Root: root, NodeCount: 5}, base, base.Add(5*time.Minute))
	if got.EffortActiveMS == nil || *got.EffortActiveMS != int64(2*time.Minute/time.Millisecond) {
		if got.EffortActiveMS == nil {
			t.Fatal("known partial lower bound is absent, want 1m")
		}
		t.Fatalf("known partial lower bound = %dms, want 120000ms", *got.EffortActiveMS)
	}
	if got.EffortCoverage != "partial" || got.EffortFreshness != "mixed" {
		t.Fatalf("aggregate coverage/freshness = %s/%s", got.EffortCoverage, got.EffortFreshness)
	}
	for _, tc := range []struct {
		node              *RunTreeNode
		freshness, reason string
	}{{missing, "missing", "ledger_missing"}, {stale, "stale", "ledger_stale"}, {unavailable, "unavailable", "ledger_unavailable"}} {
		if tc.node.EffortActiveMS != nil || tc.node.EffortCoverage != "unknown" || tc.node.EffortFreshness != tc.freshness || tc.node.EffortReason != tc.reason {
			t.Fatalf("node state = %+v, want freshness=%s reason=%s and absent effort", tc.node, tc.freshness, tc.reason)
		}
	}
	if partial.EffortActiveMS == nil || partial.EffortCoverage != "partial" || partial.EffortReason != "transcript_incomplete" {
		t.Fatalf("partial report state = %+v", partial)
	}
}

func TestRunTreeEffortWindowEmptyAndTruncatedNeverClaimCompleteZero(t *testing.T) {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	empty := effortNode("fresh", "complete")
	got := applyRunTreeEffortWindow(&RunTree{Root: empty, NodeCount: 1}, base, base.Add(time.Hour))
	if got.EffortActiveMS != nil || got.EffortCoverage != "unknown" || empty.EffortReason != "usage_reports_missing" {
		t.Fatalf("empty reports claimed effort: %+v node=%+v", got, empty)
	}
	partialOnly := effortNode("fresh", "partial")
	partialOnly.MeasurementReason = "transcript_incomplete"
	got = applyRunTreeEffortWindow(&RunTree{Root: partialOnly, NodeCount: 1}, base, base.Add(time.Hour))
	if got.EffortActiveMS != nil || got.EffortCoverage != "partial" || partialOnly.EffortCoverage != "partial" {
		t.Fatalf("partial empty source lost its coverage state: %+v node=%+v", got, partialOnly)
	}
	complete := effortNode("fresh", "complete", base, base.Add(time.Minute))
	got = applyRunTreeEffortWindow(&RunTree{Root: complete, NodeCount: 500, Truncated: true}, base, base.Add(time.Hour))
	if got.EffortActiveMS == nil || *got.EffortActiveMS != int64(time.Minute/time.Millisecond) || got.EffortCoverage != "partial" || got.EffortReason != "tree_truncated" {
		t.Fatalf("truncated hierarchy state = %+v", got)
	}
}

func TestRunTreeEffortWindowRejectsInvalidAndOversizedWindows(t *testing.T) {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		from, to time.Time
	}{
		{base, base},
		{base.Add(time.Hour), base},
		{time.Time{}, base},
		{base, base.Add(90*24*time.Hour + time.Nanosecond)},
	} {
		if err := validateRunTreeEffortWindow(tc.from, tc.to); err == nil {
			t.Fatalf("accepted invalid window [%s,%s)", tc.from, tc.to)
		}
	}
	if err := validateRunTreeEffortWindow(base, base.Add(90*24*time.Hour)); err != nil {
		t.Fatalf("rejected max-size window: %v", err)
	}
}

func effortNode(freshness, coverage string, reports ...time.Time) *RunTreeNode {
	return &RunTreeNode{
		Run: &domain.Run{ID: uuid.New()}, LedgerFreshness: freshness,
		MeasurementCoverage: coverage, usageReports: reports,
	}
}
