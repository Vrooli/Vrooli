package handlers

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/identity"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	apiconnect "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

// Waiting and reading a tree only observe runs. Any verified run identity may
// use them, whether or not it is parked, a parent of the target, or launched
// by Agent Manager.
func TestNestedRunReadsAreOpenToAnyVerifiedRun(t *testing.T) {
	principal := identity.Principal{Kind: identity.ActorAgent, Subject: "unrelated-run", Verified: true, Source: identity.SourceAgentProvenance}
	for _, procedure := range []string{apiconnect.AgentManagerServiceWaitRunProcedure, apiconnect.AgentManagerServiceWaitRunChildrenProcedure, apiconnect.AgentManagerServiceGetRunTreeProcedure, apiconnect.AgentManagerServiceGetRunTreeByWebConsoleThreadProcedure, apiconnect.AgentManagerServiceGetRunTreeEffortWindowProcedure} {
		request := httptest.NewRequest(http.MethodPost, procedure, strings.NewReader(`{}`))
		request = request.WithContext(identity.WithPrincipal(request.Context(), principal))
		passed := false
		recorder := httptest.NewRecorder()
		AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { passed = true; w.WriteHeader(http.StatusNoContent) })).ServeHTTP(recorder, request)
		if !passed {
			t.Fatalf("%s refused a verified run identity: %d", procedure, recorder.Code)
		}
	}
}

func TestRunTreeEffortWindowProtoKeepsWindowAndCoverageOptional(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(time.Hour)
	active := int64(1234)
	node := &orchestration.RunTreeNode{
		Run: &domain.Run{ID: uuid.New()}, EffortActiveMS: &active,
		EffortCoverage: "partial", EffortFreshness: "fresh", EffortReason: "transcript_incomplete",
	}
	got := runTreeToProto(&orchestration.RunTree{
		Root: node, EffortFrom: &from, EffortTo: &to, EffortActiveMS: &active,
		EffortCoverage: "partial", EffortFreshness: "mixed", EffortReason: "incomplete_hierarchy_coverage",
	})
	if got.EffortFrom == nil || !got.GetEffortFrom().AsTime().Equal(from) || got.EffortTo == nil || !got.GetEffortTo().AsTime().Equal(to) ||
		got.EffortActiveMs == nil || got.GetEffortActiveMs() != active || got.GetEffortCoverage() != "partial" || got.GetEffortFreshness() != "mixed" {
		t.Fatalf("windowed tree projection = %+v", got)
	}
	if got.GetRoot().EffortActiveMs == nil || got.GetRoot().GetEffortActiveMs() != active || got.GetRoot().GetEffortCoverage() != "partial" || got.GetRoot().GetEffortReason() != "transcript_incomplete" {
		t.Fatalf("windowed node projection = %+v", got.GetRoot())
	}
	unknown := runTreeToProto(&orchestration.RunTree{Root: node, EffortCoverage: "unknown"})
	if unknown.EffortActiveMs != nil {
		t.Fatalf("unknown effort encoded as a numeric zero: %+v", unknown)
	}
}

func TestRunTreeResolutionProtoKeepsAmbiguityWithoutSelectingARoot(t *testing.T) {
	for _, tc := range []struct {
		state string
		want  apipb.RunTreeResolution
	}{
		{orchestration.RunTreeResolutionExact, apipb.RunTreeResolution_RUN_TREE_RESOLUTION_EXACT},
		{orchestration.RunTreeResolutionNoMatch, apipb.RunTreeResolution_RUN_TREE_RESOLUTION_NO_MATCH},
		{orchestration.RunTreeResolutionAmbiguous, apipb.RunTreeResolution_RUN_TREE_RESOLUTION_AMBIGUOUS},
	} {
		if got := runTreeResolutionToProto(tc.state); got != tc.want {
			t.Fatalf("resolution %q mapped to %v, want %v", tc.state, got, tc.want)
		}
	}
}

func TestRunTreeProtoCarriesLineageUsageAndOrphans(t *testing.T) {
	rootID, childID := uuid.New(), uuid.New()
	started := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	authority := started.Add(30 * time.Hour)
	root := &orchestration.RunTreeNode{Run: &domain.Run{ID: rootID, Status: domain.RunStatusCancelled, ResolvedConfig: &domain.RunConfig{RunnerType: domain.RunnerTypeCodex}, RequestedModel: "gpt-5"}}
	root.Children = []*orchestration.RunTreeNode{{
		Run:            &domain.Run{ID: childID, ParentRunID: &rootID, Depth: 1, Status: domain.RunStatusRunning, ActualModel: "gpt-5-mini", GoalDelivery: "native_verified", StartedAt: &started, CharterPath: "/work/CHARTER.md", OwnerExpiresAt: &authority},
		WeightedTokens: 1200, WeightedTokensKnown: true, ElapsedSeconds: 90, Orphaned: true,
	}}
	got := runTreeNodeToProto(root)
	if got.GetRunner() != "codex" || got.GetModel() != "gpt-5" || got.ParentRunId != nil || got.GetDepth() != 0 {
		t.Fatalf("root node = %+v", got)
	}
	child := got.GetChildren()[0]
	if child.GetParentRunId() != rootID.String() || child.GetDepth() != 1 || child.GetStatus() != domainpb.RunStatus_RUN_STATUS_RUNNING ||
		child.GetModel() != "gpt-5-mini" || child.GetGoalDelivery() != "native_verified" || !child.GetOrphaned() ||
		child.GetWeightedTokens() != 1200 || !child.GetWeightedTokensKnown() || child.GetElapsedSeconds() != 90 || child.GetCharterPath() != "/work/CHARTER.md" ||
		!child.GetStartedAt().AsTime().Equal(started) || !child.GetOwnerExpiresAt().AsTime().Equal(authority) || got.OwnerExpiresAt != nil {
		t.Fatalf("child node = %+v", child)
	}
}

func TestRunTreeProtoCarriesDwellCoverageAndTruncation(t *testing.T) {
	runID := uuid.New()
	active, wall := int64(42_000), int64(90_000)
	node := &orchestration.RunTreeNode{
		Run:    &domain.Run{ID: runID, GoalID: "goal:exact"},
		GoalID: "goal:exact", GoalIdentityKnown: true,
		UsageModeID: "mode:exact", UsageModeRelation: "applied", UsageModeSource: "exact", UsageModeBasis: "selection_reason",
		ActiveMS: &active, WallMS: &wall, LedgerFreshness: "fresh", MeasurementCoverage: "complete",
	}
	got := runTreeNodeToProto(node)
	if got.GetGoalId() != "goal:exact" || !got.GetGoalIdentityKnown() || got.GetUsageModeId() != "mode:exact" || got.GetUsageModeSource() != "exact" ||
		got.GetUsageModeRelation() != "applied" || got.GetUsageModeBasis() != "selection_reason" || got.GetLedgerFreshness() != "fresh" ||
		got.GetMeasurementCoverage() != "complete" || got.ActiveMs == nil || got.GetActiveMs() != active || got.WallMs == nil || got.GetWallMs() != wall {
		t.Fatalf("hierarchy measurement proto = %+v", got)
	}
	tree := runTreeToProto(&orchestration.RunTree{Root: node, NodeCount: 500, Truncated: true, MaxChildDepth: 4})
	if !tree.GetTruncated() || tree.GetNodeCount() != 500 || tree.GetRoot().GetRunId() != runID.String() {
		t.Fatalf("bounded tree projection = %+v", tree)
	}
}

func TestRunTreeProtoCarriesOpaqueAdmissionContractAndBinding(t *testing.T) {
	rootID, childID := uuid.New(), uuid.New()
	raw := []byte("{\"target\": \"exact\"}\n")
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	root := &orchestration.RunTreeNode{Run: &domain.Run{ID: rootID, AdmissionContracts: []domain.AdmissionContractSnapshot{{ContractID: "research:topic:stream", JSONSnapshot: raw, SHA256: digest}}}}
	root.Children = []*orchestration.RunTreeNode{{Run: &domain.Run{ID: childID, ParentRunID: &rootID, AdmissionContractBinding: &domain.AdmissionContractBinding{ParentRunID: rootID.String(), ContractID: "research:topic:stream", SHA256: digest}}}}
	got := runTreeNodeToProto(root)
	if len(got.GetAdmissionContracts()) != 1 || string(got.GetAdmissionContracts()[0].GetJsonSnapshot()) != string(raw) || got.GetAdmissionContracts()[0].GetSha256() != digest {
		t.Fatalf("declared contracts disappeared from tree: %+v", got)
	}
	binding := got.GetChildren()[0].GetAdmissionContractBinding()
	if binding == nil || binding.GetParentRunId() != rootID.String() || binding.GetContractId() != "research:topic:stream" || binding.GetSha256() != digest {
		t.Fatalf("child binding disappeared from tree: %+v", got.GetChildren()[0])
	}
}

func TestChildrenWaitProtoMatchesTheParkWakeShape(t *testing.T) {
	ended := time.Date(2026, 11, 6, 12, 5, 0, 0, time.UTC)
	result := &orchestration.ChildrenWaitResult{
		WakeReason: orchestration.ChildrenWakeEnded,
		Ended:      []orchestration.ChildRunSummary{{RunID: uuid.New(), Status: domain.RunStatusNeedsReview, EndedAt: &ended}},
		Active:     []orchestration.ChildRunSummary{{RunID: uuid.New(), Status: domain.RunStatusParked}},
		ObservedAt: ended.Add(time.Second),
	}
	got := childrenWaitResultToProto(result)
	if got.GetWakeReason() != "child_run_ended" || got.GetEnded()[0].GetStatus() != "needs_review" || !got.GetEnded()[0].GetEndedAt().AsTime().Equal(ended) ||
		got.GetActive()[0].GetStatus() != "parked" || got.GetActive()[0].EndedAt != nil || !got.GetObservedAt().AsTime().Equal(result.ObservedAt) {
		t.Fatalf("children wait response = %+v", got)
	}
}
