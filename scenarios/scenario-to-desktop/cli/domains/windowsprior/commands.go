// Package windowsprior exposes the read-only preflight for an older Windows
// installation that predates desktop-files.v1. It never removes, installs,
// elevates, prompts or edits the registry.
package windowsprior

import (
	"context"
	"fmt"
	"strings"
	"time"

	"scenario-to-desktop/cli/internal/support"
	internal "scenario-to-desktop/cli/internal/windowsprior"

	"github.com/vrooli/cli-core/cliapp"
)

type Commands struct {
	host internal.Host
	now  func() time.Time
}

func New(deps support.Dependencies) *Commands {
	_ = deps
	return &Commands{host: internal.DefaultHost(), now: time.Now}
}

func Register(deps support.Dependencies) cliapp.SubcommandGroup {
	c := New(deps)
	needsAPIFalse := false
	return cliapp.SubcommandGroup{
		Name:        "windows-prior",
		Description: "Read-only preflight for an older Windows installation before attended separate OS uninstall and reinstall",
		Subcommands: []cliapp.Command{
			(cliapp.Command{
				Name:             "check",
				Description:      "Verify the full prior installed tree, uninstaller, installer and registered identity against an independently approved inventory; never mutates or executes anything",
				Args:             checkSchema(),
				NeedsAPIOverride: &needsAPIFalse,
			}).WithPrimitive(c.checkPrimitive()),
		},
	}
}

func checkSchema() cliapp.ArgSchema {
	return cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "inventory", Required: true, Description: "Approved prior inventory JSON path (exact .6 schema)", LocalOnly: true},
		{Name: "inventory-digest", Required: true, Description: "Independently approved sha256:<64 lowercase hex> digest of the exact inventory file bytes", LocalOnly: true},
		{Name: "installer", Required: true, Description: "Available prior installer .exe drive path", LocalOnly: true},
		{Name: "installer-digest", Required: true, Description: "Approved sha256:<64 lowercase hex> digest of the prior installer", LocalOnly: true},
		{Name: "root", Required: true, Description: "Exact approved prior installation root drive path", LocalOnly: true},
	}}
}

func (c *Commands) checkPrimitive() cliapp.PrimitiveHandler {
	return cliapp.ActionWithExit(
		func(ctx cliapp.OperationContext) (internal.Outcome, error) {
			return internal.Run(context.Background(), internal.Runtime{Host: c.host, Now: c.now}, internal.Request{
				Inventory:       ctx.Flag("inventory"),
				InventoryDigest: ctx.Flag("inventory-digest"),
				Installer:       ctx.Flag("installer"),
				InstallerDigest: ctx.Flag("installer-digest"),
				Root:            ctx.Flag("root"),
			}), nil
		},
		func(_ cliapp.OperationContext, outcome internal.Outcome) cliapp.MutationReport {
			report := cliapp.MutationReport{
				Result: []string{fmt.Sprintf("Prior Windows installation preflight %s.", outcome.Status)},
				Changes: []string{
					fmt.Sprintf("Read-only observation; mutation: %t; proof authority: %t; clean-install proof: %t; in-place update supported: %t",
						outcome.Mutation, outcome.ProofAuthority, outcome.CleanInstallProof, outcome.InPlaceUpdate),
				},
			}
			if outcome.GUID != "" {
				report.Changes = append(report.Changes, fmt.Sprintf("Registered identity: guid=%s; scope=%s; hive=%s; view=%s; version=%s",
					outcome.GUID, outcome.Scope, outcome.Hive, outcome.RegistryView, outcome.Version))
			}
			if outcome.PayloadFiles > 0 {
				report.Changes = append(report.Changes, fmt.Sprintf("Approved payload: %d files; %d bytes; receipt=%s",
					outcome.PayloadFiles, outcome.PayloadBytes, outcome.PayloadReceipt))
			}
			if outcome.TreeFiles > 0 {
				report.Changes = append(report.Changes, fmt.Sprintf("Observed tree: %d files; %d directories; receipt=%s",
					outcome.TreeFiles, outcome.TreeDirectories, outcome.TreeReceipt))
			}
			if len(outcome.Reasons) > 0 {
				report.Changes = append(report.Changes, "Reasons: "+strings.Join(outcome.Reasons, ", "))
			}
			report.NextCommand = []string{"Re-run this read-only preflight immediately before the attended separate OS uninstall and reinstall; do not reuse a saved report."}
			return report
		},
		func(_ cliapp.OperationContext, outcome internal.Outcome) error {
			if outcome.Status == "passed" {
				return nil
			}
			if len(outcome.Reasons) == 0 {
				return fmt.Errorf("prior preflight refused")
			}
			return fmt.Errorf("prior preflight refused: %s", strings.Join(outcome.Reasons, ", "))
		},
	)
}
