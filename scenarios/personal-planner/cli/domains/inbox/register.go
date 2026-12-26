// Package inbox is the CLI for deciding what to do with Inbox items.
package inbox

import (
	"context"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	inboxv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/inbox"
	inboxconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/inbox/inbox_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/shared"
)

const GroupName = "inbox"

type handlers struct {
	client inboxconnect.InboxServiceClient
}

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := handlers{client: inboxconnect.NewInboxServiceClient(cliapp.NewRelativeConnectHTTPClient(core), "")}
	service := inboxv1.File_personal_planner_v1_inbox_inbox_proto.Services().ByName("InboxService").FullName()
	generated, err := cliapp.ProtoPrimitiveBindings(core, service, cliapp.ProtoBindingOptions{}, nil)
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("inbox: proto bindings: %w", err)
	}
	group, err := cliapp.LoadFromManifestPrimitives(manifest, GroupName, map[string]cliapp.PrimitiveHandler{
		"InboxService.ListInbox":        cliapp.ProtoList(h.list, listReport),
		"InboxService.CountInbox":       cliapp.ProtoList(h.count, countReport),
		"InboxService.TriageInboxItem":  generated["InboxService.TriageInboxItem"],
		"InboxService.UndoTriage":       generated["InboxService.UndoTriage"],
		"InboxService.PreviewInboxMove": generated["InboxService.PreviewInboxMove"],
	})
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("inbox: load from manifest: %w", err)
	}
	return group, nil
}

func (h handlers) list(op cliapp.OperationContext) (*inboxv1.ListInboxResponse, error) {
	var view inboxv1.InboxView
	switch op.Flag("view") {
	case "", "inbox":
	case "someday":
		view = inboxv1.InboxView_INBOX_VIEW_SOMEDAY
	default:
		return nil, fmt.Errorf("view must be inbox or someday")
	}
	resp, err := h.client.ListInbox(context.Background(), connect.NewRequest(&inboxv1.ListInboxRequest{View: view}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list the inbox", err, nil)
	}
	return resp.Msg, nil
}

func listReport(_ cliapp.OperationContext, msg *inboxv1.ListInboxResponse) cliapp.ListReport {
	results := make([]string, 0, len(msg.Items))
	for _, item := range msg.Items {
		results = append(results, formatItem(item))
	}
	summary := []string{fmt.Sprintf("%d item(s).", len(msg.Items))}
	switch msg.GetPortfolio().GetState() {
	case sharedv1.PortfolioSyncState_PORTFOLIO_SYNC_STATE_STALE:
		summary = append(summary, "Portfolio rows are out of date (read "+msg.GetPortfolio().GetObservedAt().AsTime().Format("2006-01-02 15:04 MST")+"); Planner keeps retrying.")
	case sharedv1.PortfolioSyncState_PORTFOLIO_SYNC_STATE_UNAVAILABLE:
		summary = append(summary, "Portfolio can't be read right now; Planner keeps retrying.")
	}
	return cliapp.ListReport{Summary: summary, ResultsHeading: "Inbox", Results: results,
		RetrievalHints: []string{"`inbox triage <id> --kind <kind> --action today --idempotency-key <key>` — decide one item"}}
}

func (h handlers) count(_ cliapp.OperationContext) (*inboxv1.CountInboxResponse, error) {
	resp, err := h.client.CountInbox(context.Background(), connect.NewRequest(&inboxv1.CountInboxRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("count the inbox", err, nil)
	}
	return resp.Msg, nil
}

func countReport(_ cliapp.OperationContext, msg *inboxv1.CountInboxResponse) cliapp.ListReport {
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d item(s) waiting for a decision.", msg.Count)}}
}

func formatItem(item *inboxv1.InboxItem) string {
	kind := strings.ToLower(strings.TrimPrefix(item.GetRef().GetKind().String(), "INBOX_ITEM_KIND_"))
	actions := make([]string, 0, len(item.AllowedActions))
	for _, action := range item.AllowedActions {
		actions = append(actions, strings.ToLower(strings.TrimPrefix(action.String(), "TRIAGE_ACTION_")))
	}
	estimate := "no estimate"
	if item.EstimateMinutes != nil {
		estimate = fmt.Sprintf("%d min", *item.EstimateMinutes)
	}
	return fmt.Sprintf("%s — %s [%s from %s, %s, actions: %s]", item.GetRef().GetId(), item.Title, kind, item.SourceLabel, estimate, strings.Join(actions, ", "))
}
