package access

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/cli-core/cliapp"
)

func (h *handlers) repairCall(ctx cliapp.OperationContext) (*accessv1.RepairAccessResponse, error) {
	resp, err := h.access.RepairAccess(context.Background(), connect.NewRequest(&accessv1.RepairAccessRequest{
		DryRun: ctx.BoolFlag("dry-run"), Hostname: strings.TrimSpace(ctx.Positional("hostname")),
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("repair access", err, nil)
	}
	return resp.Msg, nil
}

func (h *handlers) repairReport(ctx cliapp.OperationContext, msg *accessv1.RepairAccessResponse) cliapp.MutationReport {
	return repairReport(ctx.BoolFlag("dry-run"), msg)
}

func repairReport(dryRun bool, msg *accessv1.RepairAccessResponse) cliapp.MutationReport {
	report := cliapp.MutationReport{Result: auditReport(msg.GetAudit()).Summary}
	for _, s := range msg.GetSteps() {
		report.Changes = append(report.Changes, formatStep(s))
	}
	switch {
	case len(report.Changes) == 0:
		report.Result = append(report.Result, "Nothing to repair.")
	case dryRun:
		report.Result = append(report.Result, "Only a plan; nothing was changed.")
	}
	return report
}

var actionWords = map[accessv1.RepairAction]string{
	accessv1.RepairAction_REPAIR_ACTION_REMOVE_APPLICATION: "remove its Access application",
	accessv1.RepairAction_REPAIR_ACTION_PUT_BACK_WILDCARD:  "put the wildcard application back",
	accessv1.RepairAction_REPAIR_ACTION_CLOSE_ADDRESS:      "take it off the tunnel",
	accessv1.RepairAction_REPAIR_ACTION_REOPEN_ADDRESS:     "put it back on the tunnel",
}

var outcomeWords = map[accessv1.RepairOutcome]string{
	accessv1.RepairOutcome_REPAIR_OUTCOME_PLANNED: "planned",
	accessv1.RepairOutcome_REPAIR_OUTCOME_WAITING: "waits for a second look",
	accessv1.RepairOutcome_REPAIR_OUTCOME_DONE:    "done",
	accessv1.RepairOutcome_REPAIR_OUTCOME_FAILED:  "failed",
}

func formatStep(s *accessv1.RepairStep) string {
	who := s.GetHostname()
	if who == "" {
		who = "All addresses"
	}
	line := fmt.Sprintf("%s — %s: %s. %s", who, actionWords[s.GetAction()], outcomeWords[s.GetOutcome()], s.GetDetail())
	if s.GetSavedId() != "" {
		line += fmt.Sprintf(" [saved as %s]", s.GetSavedId())
	}
	if s.GetAgainAt() != nil {
		line += " Next look from " + moment(s.GetAgainAt()) + "."
	}
	return line
}

func (h *handlers) restoreCall(ctx cliapp.OperationContext) (*accessv1.RestoreAccessResponse, error) {
	resp, err := h.access.RestoreAccess(context.Background(), connect.NewRequest(&accessv1.RestoreAccessRequest{
		SavedId: strings.TrimSpace(ctx.Positional("saved_id")),
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("restore the application", err, nil)
	}
	return resp.Msg, nil
}

func (h *handlers) restoreReport(_ cliapp.OperationContext, msg *accessv1.RestoreAccessResponse) cliapp.MutationReport {
	report := cliapp.MutationReport{Result: []string{fmt.Sprintf("The Access application %q (%s) is back.",
		msg.GetSaved().GetApplication().GetName(), msg.GetSaved().GetApplication().GetAddress())}}
	if msg.GetFinding() != nil {
		report.Changes = formatFinding(msg.GetFinding())
	}
	return report
}

func (h *handlers) declareCall(ctx cliapp.OperationContext) (*accessv1.DeclarePublicResponse, error) {
	reason, undo := strings.TrimSpace(ctx.Flag("reason")), ctx.BoolFlag("undo")
	if undo == (reason != "") {
		return nil, errors.New("give either --reason \"why everyone may get in\" or --undo")
	}
	resp, err := h.access.DeclarePublic(context.Background(), connect.NewRequest(&accessv1.DeclarePublicRequest{
		Hostname: strings.TrimSpace(ctx.Positional("hostname")), OpenToEveryone: !undo, Reason: reason,
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("declare the address public", err, nil)
	}
	return resp.Msg, nil
}

func (h *handlers) declareReport(_ cliapp.OperationContext, msg *accessv1.DeclarePublicResponse) cliapp.MutationReport {
	if d := msg.GetDeclaration(); d != nil {
		return cliapp.MutationReport{Result: []string{fmt.Sprintf("%s is declared open to everyone: %s", d.GetHostname(), d.GetReason())},
			Changes: []string{"The check no longer closes it. What Cloudflare Access asks for there is unchanged."}}
	}
	return cliapp.MutationReport{Result: []string{"The address has to ask for the sign-in again."}}
}

func (h *handlers) historyCall(_ cliapp.OperationContext) (*accessv1.GetAccessHistoryResponse, error) {
	resp, err := h.access.GetAccessHistory(context.Background(), connect.NewRequest(&accessv1.GetAccessHistoryRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("read the access history", err, nil)
	}
	return resp.Msg, nil
}

func (h *handlers) historyReport(_ cliapp.OperationContext, msg *accessv1.GetAccessHistoryResponse) cliapp.ListReport {
	return historyReport(msg)
}

func historyReport(msg *accessv1.GetAccessHistoryResponse) cliapp.ListReport {
	report := cliapp.ListReport{ResultsHeading: "On record", RetrievalHints: []string{"`access restore <saved_id>` — put a saved application back"}}
	if last := msg.GetLastAudit(); last != nil {
		report.Summary = append([]string{"Last look: " + moment(last.GetCheckedAt()) + "."}, auditReport(last).Summary...)
	} else {
		report.Summary = []string{"No look since Tunnel Manager started."}
	}
	add := func(format string, args ...any) {
		report.Results = append(report.Results, fmt.Sprintf(format, args...))
	}
	for _, c := range msg.GetClosed() {
		add("Closed since %s: %s. %s %s", moment(c.GetClosedAt()), c.GetHostname(), c.GetReason(), c.GetComesBack())
	}
	for _, d := range msg.GetDeclaredPublic() {
		add("Declared open to everyone %s: %s. %s", moment(d.GetDeclaredAt()), d.GetHostname(), d.GetReason())
	}
	for _, s := range msg.GetSaved() {
		back := ""
		if s.GetRestoredAt() != nil {
			back = ", put back " + moment(s.GetRestoredAt())
		}
		add("Saved %s%s: %q (%s). %s [%s]", moment(s.GetSavedAt()), back, s.GetApplication().GetName(), s.GetApplication().GetAddress(), s.GetReason(), s.GetId())
	}
	for _, e := range msg.GetEvents() {
		add("%s %s: %s", moment(e.GetAt()), e.GetHostname(), e.GetText())
	}
	if len(report.Results) == 0 {
		report.Results = []string{"(nothing yet)"}
	}
	return report
}

func moment(t *timestamppb.Timestamp) string { return t.AsTime().Local().Format(time.DateTime) }
