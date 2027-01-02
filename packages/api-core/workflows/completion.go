package workflows

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	workflowv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
)

// CheckCompletion verifies the ordered evidence for the path actually taken.
// Completion status and progress alone cannot prove that an assertion ran.
// Loop and subflow owners record their result after their child observations.
func CheckCompletion(def *workflowv1.WorkflowDefinitionV2, executionID string, result *timeline.ExecutionTimeline) error {
	graph, err := checkGraph(def)
	if err != nil {
		return err
	}
	if graph == nil {
		return fmt.Errorf("empty workflow has no verifiable actions")
	}
	if strings.TrimSpace(executionID) == "" || result.GetExecutionId() != executionID {
		return fmt.Errorf("missing or unrelated execution timeline")
	}
	if result.GetStatus() != base.ExecutionStatus_EXECUTION_STATUS_COMPLETED {
		return fmt.Errorf("timeline status is %s", result.GetStatus())
	}
	expected := graph.entry
	entries := result.GetEntries()
	for i, entry := range entries {
		ctx := entry.GetContext()
		id, kind := entry.GetNodeId(), entry.GetAction().GetType()
		if ctx.GetExecutionId() != executionID || id == "" || kind == actions.ActionType_ACTION_TYPE_UNSPECIFIED {
			return fmt.Errorf("missing or unrelated step evidence at position %d", i+1)
		}
		if expected == "" {
			return fmt.Errorf("unexpected step %q after workflow completion", id)
		}
		want := graph.nodes[expected].GetAction().GetType()
		if (want == actions.ActionType_ACTION_TYPE_LOOP || want == actions.ActionType_ACTION_TYPE_SUBFLOW) && id != expected {
			// The owner records children in the same execution before its
			// aggregate result. A child cannot stand in for that result.
			continue
		}
		if id != expected || kind != want {
			return fmt.Errorf("expected %q (%s) at position %d, got %q (%s)", expected, want, i+1, id, kind)
		}
		branch := "success"
		if !ctx.GetSuccess() || ctx.GetError() != "" {
			if i+1 < len(entries) && entries[i+1].GetNodeId() == id {
				continue // A later attempt must still succeed.
			}
			if graph.branches[[2]string{id, "failure"}] == "" || ctx.Success == nil {
				return fmt.Errorf("no successful result for node %q", id)
			}
			branch = "failure"
		} else if kind == actions.ActionType_ACTION_TYPE_CONDITIONAL {
			if ctx.GetCondition() == nil {
				return fmt.Errorf("missing condition result for node %q", id)
			}
			branch = strconv.FormatBool(ctx.GetCondition().GetOutcome())
		}
		if kind == actions.ActionType_ACTION_TYPE_ASSERT && !ctx.GetAssertion().GetSuccess() {
			return fmt.Errorf("missing or failed assertion for node %q", id)
		}
		expected = graph.branches[[2]string{id, branch}]
	}
	if expected != "" {
		return fmt.Errorf("missing step evidence for node %q", expected)
	}
	return nil
}
