package apis

import (
	"fmt"
	"os"
	"strings"

	"api-library/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

// Register builds the `apis` subcommand group covering the /apis CRUD surface
// plus per-API adjuncts (notes, configure, versions, tags, status, snippets,
// recipes, usage, analytics, endpoints).
func Register(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{
		Name:        "apis",
		Description: "Manage API entries and their metadata",
		NeedsAPI:    true,
		Subcommands: []cliapp.Command{
			{Name: "list", Aliases: []string{"ls"}, Description: "List APIs", Run: func(args []string) error { return runList(core, args) }},
			{Name: "get", Aliases: []string{"show"}, Description: "Show one API with its notes", Run: func(args []string) error { return runGet(core, args) }},
			{Name: "create", Description: "Create a new API (requires --body-file)", Run: func(args []string) error { return runCreate(core, args) }},
			{Name: "update", Description: "Update an API (requires --body-file)", Run: func(args []string) error { return runUpdate(core, args) }},
			{Name: "delete", Description: "Delete an API", Run: func(args []string) error { return runDelete(core, args) }},
			{Name: "endpoints", Description: "List endpoints for an API", Run: func(args []string) error { return runEndpoints(core, args) }},
			{Name: "notes", Description: "List notes for an API", Run: func(args []string) error { return runNotes(core, args) }},
			{Name: "add-note", Description: "Add a note to an API", Run: func(args []string) error { return runAddNote(core, args) }},
			{Name: "configure", Description: "Mark an API as configured", Run: func(args []string) error { return runConfigure(core, args) }},
			{Name: "versions", Description: "List version history for an API", Run: func(args []string) error { return runVersions(core, args) }},
			{Name: "add-version", Description: "Record a new version for an API (requires --body-file)", Run: func(args []string) error { return runAddVersion(core, args) }},
			{Name: "update-status", Description: "Update API lifecycle status", Run: func(args []string) error { return runUpdateStatus(core, args) }},
			{Name: "update-tags", Description: "Replace tags on an API", Run: func(args []string) error { return runUpdateTags(core, args) }},
			{Name: "snippets", Description: "List integration snippets for an API", Run: func(args []string) error { return runSnippets(core, args) }},
			{Name: "add-snippet", Description: "Create a new integration snippet (requires --body-file)", Run: func(args []string) error { return runAddSnippet(core, args) }},
			{Name: "recipes", Description: "List integration recipes for an API", Run: func(args []string) error { return runRecipes(core, args) }},
			{Name: "add-recipe", Description: "Create a new integration recipe (requires --body-file)", Run: func(args []string) error { return runAddRecipe(core, args) }},
			{Name: "usage", Description: "Record usage for an API (requires --body-file)", Run: func(args []string) error { return runUsage(core, args) }},
			{Name: "analytics", Description: "Show analytics for an API", Run: func(args []string) error { return runAnalytics(core, args) }},
		},
	}
}

func runList(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis list")
	category := fs.String("category", "", "Filter by category")
	status := fs.String("status", "", "Filter by status")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}

	query := support.BuildQuery(map[string]string{
		"category": *category,
		"status":   *status,
	})
	raw, err := core.Get("/apis", query)
	if err != nil {
		return err
	}
	var list []support.API
	if err := support.Decode(raw, &list); err != nil {
		return err
	}

	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("APIs: %d", len(list))},
		ResultsHeading: "APIs",
		Results:        apiRows(list),
		RetrievalHints: []string{
			fmt.Sprintf("%s apis get <id>", support.CLIName),
			fmt.Sprintf("%s search <query>", support.CLIName),
		},
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderListReport(os.Stdout, report)
}

func runGet(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis get")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: apis get <api-id>")
	}
	id := fs.Arg(0)

	raw, err := core.Get("/apis/"+id, nil)
	if err != nil {
		return err
	}
	var resp support.APIDetailResponse
	if err := support.Decode(raw, &resp); err != nil {
		return err
	}

	results := detailRows(resp.API)
	if len(resp.Notes) > 0 {
		results = append(results, "", "Notes:")
		for _, n := range resp.Notes {
			results = append(results, fmt.Sprintf("  [%s] %s -- by %s", strings.ToUpper(n.Type), n.Content, support.OrDash(n.CreatedBy)))
		}
	}

	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("API: %s (%s)", resp.API.Name, support.OrDash(resp.API.Provider))},
		ResultsHeading: "Details",
		Results:        results,
		RetrievalHints: []string{
			fmt.Sprintf("%s apis notes %s", support.CLIName, resp.API.ID),
			fmt.Sprintf("%s apis snippets %s", support.CLIName, resp.API.ID),
			fmt.Sprintf("%s apis recipes %s", support.CLIName, resp.API.ID),
		},
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderListReport(os.Stdout, report)
}

func runCreate(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis create")
	bodyFile := fs.String("body-file", "", "Path to JSON file describing the new API")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	body, err := support.ReadJSONFile(*bodyFile, true)
	if err != nil {
		return err
	}
	raw, err := core.Request("POST", "/apis", nil, body)
	if err != nil {
		return err
	}
	var created support.API
	if err := support.Decode(raw, &created); err != nil {
		return err
	}
	report := cliapp.MutationReport{
		Result:      []string{fmt.Sprintf("Created API %s (%s)", created.Name, created.ID)},
		Changes:     []string{"POST /apis"},
		NextCommand: []string{fmt.Sprintf("%s apis get %s", support.CLIName, created.ID)},
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderMutationReport(os.Stdout, report)
}

func runUpdate(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis update")
	bodyFile := fs.String("body-file", "", "Path to JSON file with the updated fields")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: apis update <api-id> --body-file PATH")
	}
	id := fs.Arg(0)
	body, err := support.ReadJSONFile(*bodyFile, true)
	if err != nil {
		return err
	}
	if _, err := core.Request("PUT", "/apis/"+id, nil, body); err != nil {
		return err
	}
	report := cliapp.MutationReport{
		Result:      []string{fmt.Sprintf("Updated API %s", id)},
		Changes:     []string{fmt.Sprintf("PUT /apis/%s", id)},
		NextCommand: []string{fmt.Sprintf("%s apis get %s", support.CLIName, id)},
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderMutationReport(os.Stdout, report)
}

func runDelete(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis delete")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: apis delete <api-id>")
	}
	id := fs.Arg(0)
	if _, err := core.Request("DELETE", "/apis/"+id, nil, nil); err != nil {
		return err
	}
	report := cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Deleted API %s", id)},
		Changes: []string{fmt.Sprintf("DELETE /apis/%s", id)},
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderMutationReport(os.Stdout, report)
}
