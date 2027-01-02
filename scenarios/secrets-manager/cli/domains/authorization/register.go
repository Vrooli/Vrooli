// Package authorization exposes the Secrets Manager authorization dial: which
// mode decides who may do what, and how to change it. It is the operational
// counterpart to the settings screen, so the product's own policy is something
// Vrooli can query and set from a script.
package authorization

import (
	"fmt"
	"strings"

	"secrets-manager/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
)

type policyView struct {
	Mode              string   `json:"mode"`
	Source            string   `json:"source"`
	SettingsPath      string   `json:"settings_path"`
	OpenModeAvailable bool     `json:"open_mode_available"`
	Modes             []string `json:"modes"`
}

func Register(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{
		Name:        "authorization",
		Description: "Show or set the authorization mode that decides who may do what",
		Subcommands: []cliapp.Command{
			{Name: "show", NeedsAPI: true, Description: "Show the effective authorization mode", Run: func(args []string) error { return runShow(core, args) }},
			{Name: "set", NeedsAPI: true, Description: "Set the authorization mode (strict or open)", Run: func(args []string) error { return runSet(core, args) }},
		},
	}
}

func runShow(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("authorization show")
	jsonFlag, format := support.JSONFlags(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	jsonOutput, err := support.ResolveJSONOutput(*jsonFlag, *format)
	if err != nil {
		return err
	}
	var view policyView
	if err := support.GetJSON(core, "/settings/authorization", nil, &view); err != nil {
		return err
	}
	return support.PrintOperational(jsonOutput, view, cliapp.OperationalReport{
		Status: []string{
			support.JoinNonEmpty("Mode:", view.Mode),
			support.JoinNonEmpty("Source:", view.Source),
		},
		Triage: []cliapp.TriageGroup{
			{Heading: "Meaning", Items: meaning(view.Mode)},
		},
		NextSteps: []string{
			support.CLIName + " authorization set strict",
			support.CLIName + " authorization set open",
		},
	})
}

func runSet(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("authorization set")
	jsonFlag, format := support.JSONFlags(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	jsonOutput, err := support.ResolveJSONOutput(*jsonFlag, *format)
	if err != nil {
		return err
	}
	if len(fs.Args()) != 1 {
		return fmt.Errorf("authorization set requires one mode: strict or open")
	}
	mode := strings.ToLower(strings.TrimSpace(fs.Args()[0]))
	if mode != "strict" && mode != "open" {
		return fmt.Errorf("unknown mode %q; use strict or open", mode)
	}
	var view policyView
	if err := support.RequestJSON(core, "PUT", "/settings/authorization", nil, map[string]string{"mode": mode}, &view); err != nil {
		return err
	}
	return support.PrintMutation(jsonOutput, view, cliapp.MutationReport{
		Result: []string{support.JoinNonEmpty("authorization mode set to", view.Mode)},
	})
}

func meaning(mode string) []string {
	if strings.EqualFold(mode, "open") {
		return []string{
			"Every caller is treated as the owner; no identity is verified.",
			"Every capability is granted, including to agents.",
			"For testing and until the product matures; never the default.",
		}
	}
	return []string{
		"Identities are verified and roles are least-privilege.",
		"Agents may use granted items but never administer the workspace.",
		"This is the default and the safe mode.",
	}
}
