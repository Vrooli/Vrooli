package resources

import (
	"fmt"

	"secrets-manager/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

func Register(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{
		Name:        "resources",
		Description: "Resource-level secret metadata",
		Subcommands: []cliapp.Command{
			{Name: "get", NeedsAPI: true, Description: "Show one resource's secret inventory", Run: func(args []string) error { return runGet(core, args) }},
			{Name: "update-secret", NeedsAPI: true, Description: "Update secret metadata on one resource", Run: func(args []string) error { return runUpdateSecret(core, args) }},
		},
	}
}

func runGet(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("resources get")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: resources get <resource>")
	}

	var resp support.ResourceDetail
	if err := support.GetJSON(core, "/resources/"+fs.Arg(0), nil, &resp); err != nil {
		return err
	}

	results := make([]string, 0, len(resp.Secrets))
	for _, secret := range resp.Secrets {
		results = append(results, fmt.Sprintf("%s | %s | required=%t | %s | validation=%s",
			secret.SecretKey, secret.Classification, secret.Required, secret.SecretType, secret.ValidationState))
	}

	report := cliapp.ListReport{
		Summary: []string{
			fmt.Sprintf("Resource: %s", resp.ResourceName),
			fmt.Sprintf("Valid secrets: %d/%d", resp.ValidSecrets, resp.TotalSecrets),
			fmt.Sprintf("Missing secrets: %d", resp.MissingSecrets),
		},
		ResultsHeading: "Resource Details",
		Results:        results,
		RetrievalHints: []string{support.CLIName + " resources update-secret " + resp.ResourceName + " <secret> --description \"...\""},
	}
	return support.PrintList(*jsonOutput, resp, report)
}

func runUpdateSecret(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("resources update-secret")
	classification := fs.String("classification", "", "Classification: infrastructure|service|user")
	description := fs.String("description", "", "Secret description")
	required := fs.String("required", "", "Set required to true or false")
	ownerTeam := fs.String("owner-team", "", "Owning team")
	ownerContact := fs.String("owner-contact", "", "Owning contact")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 2 {
		return fmt.Errorf("usage: resources update-secret <resource> <secret> [flags]")
	}

	payload := map[string]any{}
	if *classification != "" {
		payload["classification"] = *classification
	}
	if *description != "" {
		payload["description"] = *description
	}
	if *required != "" {
		payload["required"] = *required == "true"
	}
	if *ownerTeam != "" {
		payload["owner_team"] = *ownerTeam
	}
	if *ownerContact != "" {
		payload["owner_contact"] = *ownerContact
	}
	if len(payload) == 0 {
		return fmt.Errorf("at least one update flag is required")
	}

	resource, secret := fs.Arg(0), fs.Arg(1)
	var resp support.ResourceSecretDetail
	if err := support.RequestJSON(core, "PATCH", "/resources/"+resource+"/secrets/"+secret, nil, payload, &resp); err != nil {
		return err
	}

	report := cliapp.MutationReport{
		Result: []string{"Secret metadata updated", fmt.Sprintf("Resource/secret: %s/%s", resource, resp.SecretKey)},
		Changes: []string{
			"Classification: " + resp.Classification,
			fmt.Sprintf("Required: %t", resp.Required),
			"Owner team: " + support.Fallback(resp.OwnerTeam, "unset"),
			"Owner contact: " + support.Fallback(resp.OwnerContact, "unset"),
		},
		NextCommand: []string{support.CLIName + " resources get " + resource},
	}
	return support.PrintMutation(*jsonOutput, resp, report)
}
