package execution

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"swarm-manager/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/swarm-manager/v1/api"
	apiconnect "github.com/vrooli/vrooli/packages/proto/gen/go/swarm-manager/v1/api/apiconnect"
)

func Register(deps support.Dependencies) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{
		Name:        "execution",
		Description: "Execution run controls",
		Subcommands: []cliapp.Command{
			support.APICommand("list", "List execution runs", deps.ExecutionList),
			executionSnapshotCommand(),
			support.APICommand("get", "Get execution details (--id ID)", deps.ExecutionGet),
			support.APICommand("create", "Create execution from backlog item (--kind KIND --name NAME)", deps.ExecutionCreate),
			support.APICommand("policy-get", "Get execution policy defaults (via settings)", deps.ExecutionPolicyGet),
			support.APICommand("policy-update", "Update execution policy defaults (--mode MODE --delay-seconds N [--auto-fixup] [--max-fixup-attempts N])", deps.ExecutionPolicyPut),
			support.APICommand("prompt-trace", "Get execution prompt trace (--id ID)", deps.ExecutionPromptTrace),
			support.APICommand("start", "Start an execution (--id ID)", deps.ExecutionStart),
			support.APICommand("cancel", "Cancel an execution (--id ID)", deps.ExecutionCancel),
			support.APICommand("retry", "Retry a failed execution (--id ID)", deps.ExecutionRetry),
			support.APICommand("circuit-breaker-reset", "Reset circuit breaker for an item (--item KIND/NAME)", deps.CircuitBreakerReset),
			support.APICommand("continuation-halt", "Halt unattended continuation for an item (--item KIND/NAME)", deps.ExecutionContinuationHalt),
			support.APICommand("continuation-resume", "Resume unattended continuation for an item (--item KIND/NAME)", deps.ExecutionContinuationResume),
		},
	}
}

func executionSnapshotCommand() cliapp.Command {
	cmd := cliapp.Command{
		Name:        "snapshot",
		NeedsAPI:    true,
		Description: "Read a bounded persisted execution snapshot (--limit 1..100 [--offset N])",
		Args: cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "limit", Description: "Maximum records to return (1..100)", Default: "20"},
			{Name: "offset", Description: "Zero-based offset in newest-first order", Default: "0"},
		}},
	}
	return cmd.WithPrimitive(cliapp.ProtoList(
		func(op cliapp.OperationContext) (*apipb.ListExecutionsResponse, error) {
			limitValue, err := strconv.ParseUint(strings.TrimSpace(op.Flag("limit")), 10, 32)
			if err != nil || limitValue < 1 || limitValue > 100 {
				return nil, fmt.Errorf("--limit must be between 1 and 100")
			}
			offset, err := strconv.ParseUint(strings.TrimSpace(op.Flag("offset")), 10, 64)
			if err != nil {
				return nil, fmt.Errorf("--offset must be a non-negative integer")
			}
			h, base := cliapp.NewConnectHTTPClient(op.Core())
			response, err := apiconnect.NewExecutionServiceClient(h, base).ListExecutions(context.Background(), connect.NewRequest(&apipb.ListExecutionsRequest{
				Limit:  uint32(limitValue),
				Offset: offset,
			}))
			if err != nil {
				return nil, err
			}
			return response.Msg, nil
		},
		func(_ cliapp.OperationContext, response *apipb.ListExecutionsResponse) cliapp.ListReport {
			rows := make([]string, 0, len(response.GetItems()))
			for _, item := range response.GetItems() {
				rows = append(rows, fmt.Sprintf("%s (%s) — %s/%s", item.GetExecutionId(), item.GetStatus(), item.GetBacklogKind(), item.GetBacklogName()))
			}
			return cliapp.ListReport{
				Summary:        []string{fmt.Sprintf("Execution snapshot: %d of %d records (offset %d, limit %d, has_more %t)", len(rows), response.GetTotalCount(), response.GetOffset(), response.GetLimit(), response.GetHasMore()), "Observed at: " + response.GetObservedAt()},
				ResultsHeading: "Executions",
				Results:        rows,
			}
		},
	))
}
