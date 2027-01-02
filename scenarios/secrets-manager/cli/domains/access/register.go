// Package access exposes the access-control surface: the names-free summary a
// locked vault can show, and "Everyone out", one action that ends every grant
// and live session. It lets Vrooli check and act on access from a script.
package access

import (
	"fmt"
	"strings"

	"secrets-manager/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
)

type summaryView struct {
	InsideAgents int `json:"inside_agents"`
	PendingAsks  int `json:"pending_asks"`
	ActiveGrants int `json:"active_grants"`
	OpenSessions int `json:"open_sessions"`
}

type exitReport struct {
	RevokedGrants  int `json:"revoked_grants"`
	ClosedSessions int `json:"closed_sessions"`
}

func Register(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{
		Name:        "access",
		Description: "Show what is waiting and open, or send everyone out",
		Subcommands: []cliapp.Command{
			{Name: "ask", NeedsAPI: true, Description: "Ask with --kind, --reason and the required --places or --origin and --username", Run: func(args []string) error { return runJob(core, args, "ask") }},
			{Name: "wait", NeedsAPI: true, Description: "Wait for an answer with --id and optional --timeout-seconds", Run: func(args []string) error { return runJob(core, args, "wait") }},
			{Name: "finish", NeedsAPI: true, Description: "Finish an approved job with --id and optional --report text", Run: func(args []string) error { return runJob(core, args, "finish") }},
			{Name: "summary", NeedsAPI: true, Description: "Show counts of waiting asks, open grants, and live sessions (no names)", Run: func(args []string) error { return runSummary(core, args) }},
			{Name: "exit-all", Aliases: []string{"everyone-out"}, NeedsAPI: true, Description: "End every grant and live session; works while the vault is locked", Run: func(args []string) error { return runExitAll(core, args) }},
		},
	}
}

func runSummary(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("access summary")
	jsonFlag, format := support.JSONFlags(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	jsonOutput, err := support.ResolveJSONOutput(*jsonFlag, *format)
	if err != nil {
		return err
	}
	var view summaryView
	if err := support.GetJSON(core, "/access/summary", nil, &view); err != nil {
		return err
	}
	return support.PrintOperational(jsonOutput, view, cliapp.OperationalReport{
		Status: []string{
			fmt.Sprintf("Waiting: %d", view.PendingAsks),
			fmt.Sprintf("Open grants: %d", view.ActiveGrants),
			fmt.Sprintf("Agents inside: %d", view.InsideAgents),
			fmt.Sprintf("Live sessions: %d", view.OpenSessions),
		},
		NextSteps: []string{
			support.CLIName + " access exit-all --yes",
		},
	})
}

func runExitAll(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("access exit-all")
	yes := fs.Bool("yes", false, "confirm ending every grant and live session")
	jsonFlag, format := support.JSONFlags(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	jsonOutput, err := support.ResolveJSONOutput(*jsonFlag, *format)
	if err != nil {
		return err
	}
	if !*yes {
		return fmt.Errorf("access exit-all requires --yes")
	}
	var report exitReport
	if err := support.RequestJSON(core, "POST", "/access/exit-all", nil, nil, &report); err != nil {
		return err
	}
	return support.PrintMutation(jsonOutput, report, cliapp.MutationReport{
		Result: []string{strings.TrimSpace(fmt.Sprintf("Everyone out: %d grant(s) revoked, %d live session(s) closed", report.RevokedGrants, report.ClosedSessions))},
	})
}
