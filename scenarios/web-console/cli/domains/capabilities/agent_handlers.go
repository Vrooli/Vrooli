package capabilities

import (
	"context"
	"fmt"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	capabilitiesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/capabilities"
	"web-console/cli/internal/support"
)

func (h *handlers) harnesses(rc cliapp.RunContext) error {
	target := rc.Positional("target-id")
	if target == "" {
		return fmt.Errorf("usage: %s capabilities harnesses <target-id>", support.CLIName)
	}
	resp, err := h.client.ListHarnesses(context.Background(), connect.NewRequest(&capabilitiesv1.ListHarnessesRequest{TargetId: target}))
	if err != nil {
		return cliapp.WrapAPIError("capabilities harnesses", err, nil)
	}
	rows := make([]string, 0, len(resp.Msg.GetHarnesses()))
	for _, item := range resp.Msg.GetHarnesses() {
		rows = append(rows, fmt.Sprintf("%s | %s | resource=%s | context=%t usage=%t model=%t provider=%t", item.GetAgentId(), item.GetDisplayName(), item.GetResource(), item.GetSupportsContextLimit(), item.GetSupportsUsageMode(), item.GetSupportsModelSelection(), item.GetSupportsProviderSelection()))
	}
	if len(rows) == 0 {
		rows = []string{"(no harnesses)"}
	}
	report := cliapp.ListReport{Summary: []string{fmt.Sprintf("Harnesses for target %s", target)}, ResultsHeading: "Harnesses", Results: rows}
	if rc.JSON() {
		return cliapp.PrintReportJSON(rc.Stdout(), report)
	}
	return cliapp.RenderListReport(rc.Stdout(), report)
}

func (h *handlers) agentUpdate(rc cliapp.RunContext) error {
	target, agent := rc.Positional("target-id"), rc.Positional("agent-id")
	if target == "" || agent == "" {
		return fmt.Errorf("usage: %s capabilities agent-update <target-id> <agent-id>", support.CLIName)
	}
	resp, err := h.client.AgentUpdate(context.Background(), connect.NewRequest(&capabilitiesv1.AgentUpdateRequest{TargetId: target, AgentId: agent}))
	if err != nil {
		return cliapp.WrapAPIError("capabilities agent-update", err, nil)
	}
	u := resp.Msg
	report := cliapp.OperationalReport{Status: []string{fmt.Sprintf("%s on %s: %s", agent, target, u.GetState())}, Triage: []cliapp.TriageGroup{{Heading: "Versions", Items: []string{fmt.Sprintf("Installed: %s", u.GetInstalled()), fmt.Sprintf("Pinned: %s", u.GetPinned()), fmt.Sprintf("Latest: %s", u.GetLatest()), fmt.Sprintf("Status: %s", u.GetStatus()), fmt.Sprintf("Install: %s; sign-in: %s; update: %s", u.GetInstallState(), u.GetSignInState(), u.GetUpdateState()), fmt.Sprintf("Reason: %s", u.GetReason())}}}}
	for _, check := range u.GetChecks() {
		report.Triage[0].Items = append(report.Triage[0].Items, fmt.Sprintf("Check %s: passed=%t (%s)", check.GetId(), check.GetPassed(), check.GetMessage()))
	}
	if rc.JSON() {
		return cliapp.PrintReportJSON(rc.Stdout(), report)
	}
	return cliapp.RenderOperationalReport(rc.Stdout(), report)
}

func (h *handlers) agentUsage(rc cliapp.RunContext) error {
	target, agent := rc.Positional("target-id"), rc.Positional("agent-id")
	if target == "" || agent == "" {
		return fmt.Errorf("usage: %s capabilities agent-usage <target-id> <agent-id>", support.CLIName)
	}
	resp, err := h.client.AgentUsage(context.Background(), connect.NewRequest(&capabilitiesv1.AgentUsageRequest{TargetId: target, AgentId: agent}))
	if err != nil {
		return cliapp.WrapAPIError("capabilities agent-usage", err, nil)
	}
	u := resp.Msg
	rows := []string{fmt.Sprintf("Match: %s", u.GetMatch()), fmt.Sprintf("Source: %s", u.GetSource()), fmt.Sprintf("Observed: %s", u.GetObservedAt()), fmt.Sprintf("Reason: %s", u.GetReason())}
	for _, w := range u.GetWindows() {
		rows = append(rows, fmt.Sprintf("%s (%dm): %.1f%% used; resets %s; observed %s", w.GetPool(), w.GetWindowMinutes(), w.GetUsedPercent(), w.GetResetsAt(), w.GetObservedAt()))
	}
	report := cliapp.ListReport{Summary: []string{fmt.Sprintf("Usage for %s on %s", agent, target)}, ResultsHeading: "Provider readings", Results: rows}
	if rc.JSON() {
		return cliapp.PrintReportJSON(rc.Stdout(), report)
	}
	return cliapp.RenderListReport(rc.Stdout(), report)
}
