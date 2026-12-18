package stagedmessages

import (
	"context"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

func (s *Service) ReadWorktreeSelectionTimeline(ctx context.Context, repo, selectionID string) (*v1.WorktreeSelectionTimeline, error) {
	receipt, err := s.store.ReadWorktreeSelectionTimeline(ctx, repo, selectionID)
	if err != nil {
		return nil, err
	}
	return &v1.WorktreeSelectionTimeline{
		SelectionId:                 selectionID,
		EntryId:                     receipt.EntryID,
		QueueAcceptedAt:             receipt.QueueAcceptedAt,
		FirstStagedAt:               receipt.FirstStagedAt,
		StageApplyStartedAt:         receipt.StageApplyStartedAt,
		StageApplyReturnedAt:        receipt.StageApplyReturnedAt,
		SuggestionAuthorizedAt:      receipt.AuthorizedAt,
		JobId:                       receipt.JobID,
		JobCreatedAt:                receipt.JobCreatedAt,
		ProviderStartCallStartedAt:  receipt.ProviderStartCallStartedAt,
		ProviderStartCallReturnedAt: receipt.ProviderStartCallReturnedAt,
		ExecutionStarted:            receipt.ExecutionStarted,
		JobState:                    receipt.JobState,
		TerminalJobUpdatedAt:        receipt.TerminalJobUpdatedAt,
	}, nil
}
