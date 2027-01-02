package message

import (
	"context"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

func timeline(ctx cliapp.OperationContext) (*v1.WorktreeSelectionTimeline, error) {
	selection := strings.TrimSpace(ctx.Positional("selection"))
	repo := strings.TrimSpace(ctx.Flag("repo-id"))
	if selection == "" || repo == "" {
		return nil, fmt.Errorf("a selection ID and --repo-id are required")
	}
	response, err := clientFactory(ctx.Core()).GetWorktreeSelectionTimeline(context.Background(), connect.NewRequest(&v1.GetWorktreeSelectionTimelineRequest{
		RepositoryId: repo,
		SelectionId:  selection,
	}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func timelineReport(_ cliapp.OperationContext, receipt *v1.WorktreeSelectionTimeline) cliapp.OperationalReport {
	status := []string{"Selection: " + receipt.GetSelectionId(), "Entry: " + receipt.GetEntryId()}
	for _, field := range []struct{ label, value string }{
		{"Queue accepted", receipt.GetQueueAcceptedAt()},
		{"First confirmed stage", receipt.GetFirstStagedAt()},
		{"Background stage apply began", receipt.GetStageApplyStartedAt()},
		{"Background stage apply returned", receipt.GetStageApplyReturnedAt()},
		{"Quick authorized", receipt.GetSuggestionAuthorizedAt()},
		{"Attached job", receipt.GetJobId()},
		{"Job created", receipt.GetJobCreatedAt()},
		{"Provider start call began", receipt.GetProviderStartCallStartedAt()},
		{"Provider start call returned", receipt.GetProviderStartCallReturnedAt()},
		{"Job state", receipt.GetJobState()},
		{"Terminal job last updated", receipt.GetTerminalJobUpdatedAt()},
	} {
		value := field.value
		if value == "" {
			value = "unavailable"
		}
		status = append(status, field.label+": "+value)
	}
	execution := "unknown"
	if receipt.ExecutionStarted != nil {
		execution = "confirmed no start"
		if receipt.GetExecutionStarted() {
			execution = "confirmed started"
		}
	}
	return cliapp.OperationalReport{Status: append(status, "Execution start evidence: "+execution)}
}
