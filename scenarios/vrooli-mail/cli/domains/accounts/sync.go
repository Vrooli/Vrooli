package accounts

import (
	"context"
	"fmt"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts"
)

func (h *handlers) startSync(ctx cliapp.OperationContext) (*accountsv1.SyncResponse, error) {
	mode := ctx.Flag("mode")
	if mode != "full" && mode != "incremental" {
		return nil, fmt.Errorf("mode must be full or incremental")
	}
	response, err := h.client.StartSync(context.Background(), connect.NewRequest(&accountsv1.StartSyncRequest{AccountId: ctx.Flag("account"), Mode: mode}))
	if err != nil {
		return nil, cliapp.WrapAPIError("start synchronization", err, nil)
	}
	if response == nil || response.Msg == nil {
		return nil, fmt.Errorf("server returned no synchronization status")
	}
	return response.Msg, nil
}

func (h *handlers) advanceSync(ctx cliapp.OperationContext) (*accountsv1.SyncResponse, error) {
	response, err := h.client.AdvanceSync(context.Background(), connect.NewRequest(&accountsv1.AdvanceSyncRequest{AccountId: ctx.Flag("account")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("advance synchronization", err, nil)
	}
	if response == nil || response.Msg == nil {
		return nil, fmt.Errorf("server returned no synchronization status")
	}
	return response.Msg, nil
}

func (h *handlers) syncStatus(ctx cliapp.OperationContext) (*accountsv1.SyncResponse, error) {
	response, err := h.client.GetSyncStatus(context.Background(), connect.NewRequest(&accountsv1.GetSyncStatusRequest{AccountId: ctx.Flag("account")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("read synchronization status", err, nil)
	}
	if response == nil || response.Msg == nil {
		return nil, fmt.Errorf("server returned no synchronization status")
	}
	return response.Msg, nil
}

func syncDetails(msg *accountsv1.SyncResponse) []string {
	lines := []string{fmt.Sprintf("Phase: %s", msg.Phase), fmt.Sprintf("Captured messages: %d", msg.CapturedCount)}
	if msg.UpdatedUnixMs > 0 {
		lines = append(lines, "Updated: "+time.UnixMilli(msg.UpdatedUnixMs).UTC().Format(time.RFC3339))
	}
	if msg.ReconcilingFullScan {
		lines = append(lines, "Full-scan reconciliation is in progress.")
	}
	return lines
}

func (*handlers) syncMutationReport(_ cliapp.OperationContext, msg *accountsv1.SyncResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: syncDetails(msg)}
}
func (*handlers) syncStatusReport(_ cliapp.OperationContext, msg *accountsv1.SyncResponse) cliapp.ListReport {
	return cliapp.ListReport{Summary: []string{"Mailbox synchronization status."}, ResultsHeading: "Status", Results: syncDetails(msg)}
}
