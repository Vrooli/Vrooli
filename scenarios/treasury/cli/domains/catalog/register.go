// Package catalog exposes read-only ownership summaries for Treasury domains
// whose records are reached through a workflow RPC rather than a standalone
// service. These commands remain useful during an API outage and render the
// same operational report shape in human and --json modes.
package catalog

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
)

var descriptions = map[string]string{
	"book":     "Operator-owned source-of-funds boundary and book registry",
	"rail":     "Registered payment adapters and their execution boundary",
	"evidence": "Append-only spend-attempt evidence and retention contract",
	"ledger":   "Exactly-once Money Ledger emission outbox",
	"identity": "Fail-closed Agent Manager identity verification boundary",
}

func Register(name string) (cliapp.SubcommandGroup, error) {
	description, exists := descriptions[name]
	if !exists || name == "ledger" {
		return cliapp.SubcommandGroup{}, fmt.Errorf("Treasury catalog does not own group %q", name)
	}
	group := cliapp.SubcommandGroup{
		Name: name, Description: description,
		Subcommands: []cliapp.Command{{
			Name: "describe", Description: "Describe this domain's owned financial boundary",
			RunCtx: Describe(name),
		}},
	}
	if name == "rail" {
		group.Subcommands = append(group.Subcommands, cliapp.Command{Name: "tempo-launch", Description: "Start a local owner Treasury readiness run without paying", Usage: launchUsage, Run: tempoLaunch})
		group.Subcommands = append(group.Subcommands, cliapp.Command{Name: "tempo-commission", Description: "Preview or commission a single capped Tempo sample", Usage: commissionUsage, Run: tempoCommission})
		group.Subcommands = append(group.Subcommands, cliapp.Command{Name: "tempo-reconcile", Description: "Match wallet activity to mainnet OUSD receipts and fees without paying", Usage: "treasury rail tempo-reconcile [--json]", Run: tempoReconcile})
		group.Subcommands = append(group.Subcommands, cliapp.Command{Name: "tempo-plan", Description: "Prepare a request under an OUSD mandate without paying", Usage: tempoPlanUsage, Run: tempoPlan})
		group.Subcommands = append(group.Subcommands, cliapp.Command{Name: "tempo-status", Description: "Check sample prices, wallet and recent trial charges without paying", Usage: "treasury rail tempo-status [--json]", Run: tempoStatus})
		group.Subcommands = append(group.Subcommands, cliapp.Command{Name: "tempo-setup", Description: "Preview a pay-per-request API and connect a capped Tempo wallet. No purchases.", Usage: "treasury rail tempo-setup [openrouter|firecrawl] [--preview|--renew]", Run: tempoSetup})
		group.Subcommands = append(group.Subcommands, cliapp.Command{Name: "openrouter-quote", Description: "Create an unpaid pending OpenRouter order and inspect Tempo charges", Usage: "treasury rail openrouter-quote USD UUID < billing-key", Run: quoteCommand})
		group.Subcommands = append(group.Subcommands, cliapp.Command{Name: "openrouter-status", Description: "Check a purchase by ID with a billing-only management key on stdin", Usage: "treasury rail openrouter-status pi_ID < billing-key", Run: purchaseStatus})
	}
	return group, nil
}

func Describe(name string) func(cliapp.RunContext) error {
	return func(ctx cliapp.RunContext) error {
		return ctx.RenderOperational(cliapp.OperationalReport{
			Status:    []string{descriptions[name]},
			NextSteps: []string{"Use `treasury safety invariants --json` to inspect the cross-domain safety contract."},
		})
	}
}
