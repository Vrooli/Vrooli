package runs

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect"

	"test-genie/internal/orchestrator"
	"test-genie/internal/orchestrator/phases"
	sharedruns "test-genie/internal/shared/runs"

	freshness "github.com/vrooli/freshness-go"
	"github.com/vrooli/freshness-go/treedigest"
	runspb "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
)

// digestFn computes the scenario's current tree digest (seam for tests).
var digestFn = treedigest.Compute

// CheckFreshness reports, per phase, whether some recorded run executed that
// phase (status passed) against the scenario's CURRENT working-tree digest.
// Empty phases default to phases.FreshnessRequired: a stable repo-wide evidence
// contract that is deliberately independent from adaptive quick/smoke profile
// planning and not per-scenario configurable. Read-only. The verdict semantics
// live in the shared freshness-go package; this RPC only resolves inputs and
// converts the report to the wire shape.
func (s *Service) CheckFreshness(ctx context.Context, req *connect.Request[runspb.CheckFreshnessRequest]) (*connect.Response[runspb.CheckFreshnessResponse], error) {
	sourceDir, artifactDir, err := s.targetDirs(req.Msg.GetTarget())
	if err != nil {
		return nil, err
	}

	digest, err := digestFn(sourceDir)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("compute tree digest: %w", err))
	}

	records, err := sharedruns.NewIndex(artifactDir).List()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	requested := freshness.NormalizePhases(req.Msg.GetPhases())
	if len(requested) == 0 {
		// Only discard explicit non-applicability. Adaptive omissions (e.g.
		// budget) do not excuse required evidence.
		if s.planner == nil {
			return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("freshness requires a phase planner"))
		}
		plan := orchestrator.SuiteExecutionRequest{ScenarioName: req.Msg.GetTarget(), Preset: phases.PresetQuick.String()}
		if strings.Contains(plan.ScenarioName, ":") {
			plan.Target = plan.ScenarioName
		}
		preview, err := s.planner.Preview(ctx, plan)
		if err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("resolve phase applicability: %w", err))
		}
		if preview == nil {
			return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("phase planner returned no preview"))
		}
		requested = slices.DeleteFunc(phases.FreshnessRequired(), func(name string) bool {
			for _, phase := range preview.NotApplicablePhases {
				if phase.Name == name {
					return true
				}
			}
			return false
		})
	}

	report := freshness.Check(records, digest, requested)
	resp := toFreshnessResponse(report)
	resp.Target = strings.TrimSpace(req.Msg.GetTarget())
	resp.SuggestedCommand = freshness.SuggestedCommand(resp.Target, report.Phases, false)
	return connect.NewResponse(resp), nil
}

// toFreshnessResponse converts the shared verdict report to the wire shape.
func toFreshnessResponse(report freshness.Report) *runspb.CheckFreshnessResponse {
	out := make([]*runspb.PhaseFreshness, 0, len(report.Phases))
	for _, v := range report.Phases {
		out = append(out, &runspb.PhaseFreshness{
			Phase:              v.Phase,
			Status:             v.Status,
			LastRunId:          v.LastRunID,
			LastRunCompletedAt: v.LastRunCompletedAt,
		})
	}
	return &runspb.CheckFreshnessResponse{TreeDigest: report.TreeDigest, Phases: out}
}
