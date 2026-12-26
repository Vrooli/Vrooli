package workflow

import (
	"context"
	"fmt"

	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	autocontracts "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	executionwriter "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/execution-writer"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/replay"
)

// committedCursor accepts only a durable store matching the last successful
// timeline entry. A later uncertain browser effect prevents automatic replay.
func (s *WorkflowService) committedCursor(ctx context.Context, execution *database.ExecutionIndex) (*executionwriter.Checkpoint, error) {
	if execution.ResultPath == "" {
		return nil, ErrNoCheckpointAvailable
	}
	timeline, err := replay.NewTimelineLoader(s.repo).LoadTimelineProto(ctx, execution.ID)
	if err != nil {
		return nil, fmt.Errorf("read timeline: %w", err)
	}

	var last *bastimeline.TimelineEntry
	lastSuccessPosition := -1
	for position, entry := range timeline.Entries {
		if entry != nil && entry.GetContext().GetSuccess() {
			last = entry
			lastSuccessPosition = position
		}
	}
	for _, entry := range timeline.Entries[lastSuccessPosition+1:] {
		if entry == nil || entry.GetContext().GetErrorCode() != autocontracts.FailureCodeInstructionOutcomeUncertain {
			continue
		}
		return nil, ErrResumeUncertainOutcome
	}
	if last == nil {
		return nil, ErrNoCheckpointAvailable
	}
	committed, err := executionwriter.ReadCheckpoint(execution.ResultPath, execution.ID, execution.WorkflowID)
	if err != nil {
		return nil, fmt.Errorf("%w: committed state unavailable: %v", ErrExecutionNotResumable, err)
	}
	if last.StepIndex == nil || committed.LastStepIndex != int(*last.StepIndex) || committed.NodeID != last.GetNodeId() {
		return nil, fmt.Errorf("%w: committed state disagrees with successful outcome", ErrExecutionNotResumable)
	}
	return committed, nil
}
