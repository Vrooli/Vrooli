package orchestration

import (
	"context"
	"errors"
	"testing"

	"agent-manager/internal/domain"
	"agent-manager/internal/outcomeledger"

	"github.com/google/uuid"
)

type hierarchyFactsStub struct {
	facts map[string]outcomeledger.HierarchyFact
	err   error
}

func (s hierarchyFactsStub) HierarchyFacts(_ context.Context, ids []string) (map[string]outcomeledger.HierarchyFact, error) {
	if s.err != nil {
		return nil, s.err
	}
	out := make(map[string]outcomeledger.HierarchyFact, len(ids))
	for _, id := range ids {
		if fact, ok := s.facts[id]; ok {
			out[id] = fact
		}
	}
	return out, nil
}

func TestRunTreeFactsPreserveExactGoalKeysAcrossDifferentRunHomes(t *testing.T) {
	rootID, childID, otherID := uuid.New(), uuid.New(), uuid.New()
	goal := "research:cohort/abc-123"
	root := &RunTreeNode{Run: &domain.Run{ID: rootID, GoalID: goal, ResolvedConfig: &domain.RunConfig{WorkspaceBinding: &domain.RunWorkspaceBinding{ProjectRoot: "/work/parent"}}}}
	child := &RunTreeNode{Run: &domain.Run{ID: childID, ParentRunID: &rootID, GoalID: goal, ResolvedConfig: &domain.RunConfig{WorkspaceBinding: &domain.RunWorkspaceBinding{ProjectRoot: "/work/child"}}}}
	other := &RunTreeNode{Run: &domain.Run{ID: otherID, ParentRunID: &rootID, GoalID: "research:cohort/abc-1234", ResolvedConfig: &domain.RunConfig{WorkspaceBinding: &domain.RunWorkspaceBinding{ProjectRoot: "/work/third"}}}}
	root.Children = []*RunTreeNode{child, other}
	nodes := map[uuid.UUID]*RunTreeNode{rootID: root, childID: child, otherID: other}
	active, wall := int64(90_000), int64(210_000)
	reader := hierarchyFactsStub{facts: map[string]outcomeledger.HierarchyFact{
		rootID.String():  {RunID: rootID.String(), GoalID: goal, UsageModeID: "mode-save", UsageModeRelation: outcomeledger.ModeApplied, UsageModeBasis: outcomeledger.BasisSelection, ActiveMS: active, WallMS: wall, FileFullyRead: true, Fresh: true},
		childID.String(): {RunID: childID.String(), GoalID: goal, UsageModeID: "mode-save", UsageModeRelation: outcomeledger.ModeApplied, UsageModeBasis: outcomeledger.BasisSelection, ActiveMS: active, WallMS: wall, FileFullyRead: true, Fresh: true},
		otherID.String(): {RunID: otherID.String(), GoalID: "research:cohort/abc-1234", UsageModeID: "mode-learn", UsageModeRelation: outcomeledger.ModeOnTarget, UsageModeBasis: outcomeledger.BasisTimeAndModel, ActiveMS: active, WallMS: wall, FileFullyRead: true, Fresh: true},
	}}
	o := &Orchestrator{runTreeFacts: reader}
	o.applyRunTreeFacts(context.Background(), []uuid.UUID{rootID, childID, otherID}, nodes)
	if root.GoalID != child.GoalID || root.GoalID != goal || other.GoalID == root.GoalID {
		t.Fatalf("goal identity grouping changed exact keys: root=%q child=%q other=%q", root.GoalID, child.GoalID, other.GoalID)
	}
	if root.UsageModeSource != "exact" || root.UsageModeID != "mode-save" || child.UsageModeSource != "exact" || child.LedgerFreshness != "fresh" || child.MeasurementCoverage != "complete" || child.ActiveMS == nil || *child.ActiveMS != active || child.WallMS == nil || *child.WallMS != wall {
		t.Fatalf("exact hierarchy facts were not projected: root=%+v child=%+v", root, child)
	}
	if other.UsageModeSource != "inferred" || other.UsageModeBasis != outcomeledger.BasisTimeAndModel || other.UsageModeID != "mode-learn" {
		t.Fatalf("inferred mode provenance was collapsed: %+v", other)
	}
}

func TestRunTreeFactsRepresentMissingStalePartialAndUnavailable(t *testing.T) {
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	nodes := make(map[uuid.UUID]*RunTreeNode, len(ids))
	for _, id := range ids {
		nodes[id] = &RunTreeNode{Run: &domain.Run{ID: id, GoalID: "goal"}}
	}
	active := int64(15_000)
	o := &Orchestrator{runTreeFacts: hierarchyFactsStub{facts: map[string]outcomeledger.HierarchyFact{
		ids[0].String(): {RunID: ids[0].String(), GoalID: "goal", UsageModeID: "mode-exact", UsageModeRelation: outcomeledger.ModeApplied, UsageModeBasis: outcomeledger.BasisSelection, ActiveMS: active, WallMS: 20_000, FileFullyRead: true, Fresh: true},
		ids[1].String(): {RunID: ids[1].String(), GoalID: "goal", UsageModeID: "stale-mode", UsageModeRelation: outcomeledger.ModeApplied, UsageModeBasis: outcomeledger.BasisSelection, ActiveMS: active, WallMS: 20_000, FileFullyRead: true, Fresh: false},
		ids[2].String(): {RunID: ids[2].String(), GoalID: "goal", UsageModeID: "mode-inferred", UsageModeRelation: outcomeledger.ModeOnTarget, UsageModeBasis: outcomeledger.BasisTimeAndModel, ActiveMS: active, WallMS: 20_000, FileStatus: "indexed", FileFullyRead: false, Fresh: true},
		ids[4].String(): {RunID: ids[4].String(), GoalID: "goal", ActiveMS: active, WallMS: 20_000, Fresh: true},
	}}}
	o.applyRunTreeFacts(context.Background(), ids, nodes)
	exact, stale, partial, missing, noTranscript := nodes[ids[0]], nodes[ids[1]], nodes[ids[2]], nodes[ids[3]], nodes[ids[4]]
	if exact.MeasurementCoverage != "complete" || exact.ActiveMS == nil || exact.UsageModeSource != "exact" {
		t.Fatalf("exact = %+v", exact)
	}
	if stale.LedgerFreshness != "stale" || stale.MeasurementCoverage != "unknown" || stale.ActiveMS != nil || stale.UsageModeID != "" || stale.UsageModeSource != "unknown" {
		t.Fatalf("stale facts leaked into the hierarchy: %+v", stale)
	}
	if partial.MeasurementCoverage != "partial" || partial.MeasurementReason != "transcript_incomplete" || partial.ActiveMS == nil || *partial.ActiveMS != active || partial.UsageModeSource != "inferred" {
		t.Fatalf("partial = %+v", partial)
	}
	if missing.LedgerFreshness != "missing" || missing.MeasurementCoverage != "unknown" || missing.MeasurementReason != "ledger_missing" || missing.ActiveMS != nil {
		t.Fatalf("missing = %+v", missing)
	}
	if noTranscript.LedgerFreshness != "fresh" || noTranscript.MeasurementCoverage != "unknown" || noTranscript.MeasurementReason != "transcript_missing" || noTranscript.ActiveMS != nil {
		t.Fatalf("no transcript evidence = %+v", noTranscript)
	}

	o.runTreeFacts = hierarchyFactsStub{err: errors.New("read failed")}
	o.applyRunTreeFacts(context.Background(), ids[:1], nodes)
	if nodes[ids[0]].LedgerFreshness != "unavailable" || nodes[ids[0]].MeasurementCoverage != "unknown" || nodes[ids[0]].ActiveMS != nil {
		t.Fatalf("unavailable source was reported as measured: %+v", nodes[ids[0]])
	}
	o.runTreeFacts = nil
	o.applyRunTreeFacts(context.Background(), ids[:1], nodes)
	if nodes[ids[0]].LedgerFreshness != "unavailable" || nodes[ids[0]].MeasurementReason != "ledger_unavailable" {
		t.Fatalf("unwired ledger was not explicit: %+v", nodes[ids[0]])
	}
}
