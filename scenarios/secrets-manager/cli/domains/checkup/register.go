// Package checkup exposes the design's "What to put right": logins that share a
// password and logins whose password has not changed in a long time, computed
// from real vault data. It never prints a password.
package checkup

import (
	"fmt"
	"strings"

	"secrets-manager/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
)

type reusedGroup struct {
	ItemIDs []string `json:"item_ids"`
	Count   int      `json:"count"`
}

type report struct {
	BreachCheck       string        `json:"breach_check"`
	BreachedPasswords []string      `json:"breached_passwords"`
	Scanned           int           `json:"scanned"`
	DuplicateAccounts []reusedGroup `json:"duplicate_accounts"`
	ReusedPasswords   []reusedGroup `json:"reused_passwords"`
	OldPasswords      []string      `json:"old_passwords"`
	GeneratedAt       string        `json:"generated_at"`
}

func Register(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{
		Name:        "checkup",
		Description: "Check password age, reuse and local breach list matches",
		Subcommands: []cliapp.Command{
			{Name: "run", Aliases: []string{"show"}, NeedsAPI: true, Description: "Show account and password findings by item ID and local breach check status", Run: func(args []string) error { return runCheckup(core, args) }},
		},
	}
}

func runCheckup(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("checkup run")
	vault := fs.String("vault", "personal", "vault to inspect")
	jsonFlag, format := support.JSONFlags(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	jsonOutput, err := support.ResolveJSONOutput(*jsonFlag, *format)
	if err != nil {
		return err
	}
	var view report
	if err := support.GetJSON(core, "/vaults/"+strings.TrimSpace(*vault)+"/checkup", nil, &view); err != nil {
		return err
	}
	status := []string{
		fmt.Sprintf("Scanned: %d", view.Scanned),
		fmt.Sprintf("Share a password: %d group(s)", len(view.ReusedPasswords)),
		fmt.Sprintf("Duplicate accounts: %d group(s)", len(view.DuplicateAccounts)),
		fmt.Sprintf("Old passwords: %d", len(view.OldPasswords)),
	}
	switch view.BreachCheck {
	case "checked":
		status = append(status, fmt.Sprintf("Local breach list matches: %d", len(view.BreachedPasswords)))
	case "not_configured":
		status = append(status, "Local breach list not configured")
	default:
		status = append(status, "Local breach check unavailable")
	}
	return support.PrintOperational(jsonOutput, view, cliapp.OperationalReport{
		Status:    status,
		NextSteps: []string{support.CLIName + " vault items --json"},
	})
}
