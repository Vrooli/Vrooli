package catalog

import (
	"fmt"
	"net/url"
	"os"
	"strings"

	"api-library/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

// Register exposes `catalog` subcommands for browsing metadata that's global
// to the library: categories, tags, and configured APIs.
func Register(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	withoutAPI := false
	return cliapp.SubcommandGroup{
		Name:        "catalog",
		Description: "Browse global catalog metadata",
		NeedsAPI:    true,
		Subcommands: []cliapp.Command{
			{Name: "registry", Description: "Send a public term to the MCP Registry for unreviewed listings", Usage: "api-library catalog registry <public term> [--limit 1-20] [--cursor TOKEN] [--json]", NeedsAPIOverride: &withoutAPI, RefreshBeforeRun: true, Run: func(args []string) error { return runRegistry(args, os.Stdout, nil) }},
			{Name: "sources", Description: "Check directory freshness and upstream changes", Usage: "api-library catalog sources [--check] [--json]", Run: func(args []string) error { return sources(core, args, os.Stdout) }},
			{Name: "rates", Description: "Search saved OpenRouter token rates and changes", Usage: "api-library catalog rates [model] [--changes] [--json]", Run: func(args []string) error { return modelRates(core, args, os.Stdout) }},
			{Name: "integrations", Description: "Find Hub connectors, MCP servers and community API leads", Run: func(args []string) error { return runIntegrations(core, args) }},
			{Name: "categories", Description: "List categories with counts", Run: func(args []string) error { return runCategories(core, args) }},
			{Name: "tags", Description: "List tags with counts", Run: func(args []string) error { return runTags(core, args) }},
			{Name: "configured", Description: "List APIs with configured credentials", Run: func(args []string) error { return runConfigured(core, args) }},
		},
	}
}

func runCategories(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("catalog categories")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	raw, err := core.Get("/categories", nil)
	if err != nil {
		return err
	}
	var cats []support.CategoryCount
	if err := support.Decode(raw, &cats); err != nil {
		return err
	}
	rows := make([]string, 0, len(cats))
	for _, c := range cats {
		rows = append(rows, fmt.Sprintf("%s -- %d", c.Category, c.Count))
	}
	if len(rows) == 0 {
		rows = []string{"(no categories)"}
	}
	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Categories: %d", len(cats))},
		ResultsHeading: "Categories",
		Results:        rows,
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderListReport(os.Stdout, report)
}

func runTags(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("catalog tags")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	raw, err := core.Get("/tags", nil)
	if err != nil {
		return err
	}
	var tags []support.TagCount
	if err := support.Decode(raw, &tags); err != nil {
		return err
	}
	rows := make([]string, 0, len(tags))
	for _, t := range tags {
		rows = append(rows, fmt.Sprintf("%s -- %d", t.Tag, t.Count))
	}
	if len(rows) == 0 {
		rows = []string{"(no tags)"}
	}
	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Tags: %d", len(tags))},
		ResultsHeading: "Tags",
		Results:        rows,
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderListReport(os.Stdout, report)
}

func runConfigured(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("catalog configured")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	raw, err := core.Get("/configured", nil)
	if err != nil {
		return err
	}
	var list []support.ConfiguredAPI
	if err := support.Decode(raw, &list); err != nil {
		return err
	}
	rows := make([]string, 0, len(list))
	for _, c := range list {
		ts := ""
		if c.ConfigurationDate != nil {
			ts = support.FormatTimeValue(*c.ConfigurationDate)
		}
		rows = append(rows, fmt.Sprintf("%s (%s) | env=%s | configured=%s", c.Name, support.ShortID(c.ID), c.Environment, ts))
	}
	if len(rows) == 0 {
		rows = []string{"(no configured APIs)"}
	}
	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Configured APIs: %d", len(list))},
		ResultsHeading: "Configured APIs",
		Results:        rows,
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderListReport(os.Stdout, report)
}

func runIntegrations(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("catalog integrations")
	asJSON := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	raw, err := core.Get("/integrations", url.Values{"q": {strings.Join(fs.Args(), " ")}})
	if err != nil {
		return err
	}
	if *asJSON {
		fmt.Println(string(raw))
		return nil
	}
	var out support.IntegrationDirectory
	if err := support.Decode(raw, &out); err != nil {
		return err
	}
	fmt.Printf("%d integrations\n", len(out.Results))
	community := false
	for _, e := range out.Results {
		fmt.Printf("%s [%s] %s\n", e.Name, e.Kind, e.Description)
		if e.Kind == "hub" || e.Kind == "oauth" {
			fmt.Printf("  Accounts · integration-hub status --connections-only --connector %s\n", e.ID)
		}
		switch e.Kind {
		case "hub":
			if e.ID == "openrouter" {
				fmt.Println("  Model rates · api-library catalog rates [model] [--changes]")
			}
			fmt.Printf("  Key management · scope %s · integration-hub create --connector %s --id ID --credential-stdin\n", e.Scope, e.ID)
			if e.BoundSearch {
				fmt.Printf("  Bind · integration-hub bind --id ID --connector %s --scenario web-search --context live-search --required-scope %s\n", e.ID, e.Scope)
				fmt.Printf("  Search · web-search search connected %q --connection ID --provider %s --limit 5\n", "public query", e.ID)
			}
			if e.ProviderCheck != "" {
				fmt.Printf("  Check %s · integration-hub verify --connector %s --id ID\n", e.ProviderCheck, e.ID)
			}
		case "oauth":
			fmt.Println("  integration-hub google candidate-list")
		case "scholarly":
			fmt.Printf("  Public queries only · inspect coverage in the response · web-search scholarly %s %q --provider %s --limit 5 --json\n", e.Scholarly, "cycle double cover", e.ID)
		case "mcp":
			fmt.Printf("  Built-in server · integration-hub status --mcp-only --connector %s\n", e.ID)
			tools := e.Tools
			if len(e.ToolMatches) > 0 {
				tools = nil
				for _, match := range e.ToolMatches {
					tools = append(tools, match.Name)
					fmt.Printf("  %s · %s\n", match.Name, match.Purpose)
					if e.PublicMCP != "" {
						fmt.Printf("  Local evidence · integration-hub status --connector %s --tool %s\n", e.ID, match.Name)
					}
				}
			} else {
				fmt.Printf("  Expected tools · %s\n", strings.Join(e.Tools, ", "))
			}
			if e.PublicMCP != "" {
				fmt.Printf("  Public tools · %s · integration-hub mcp tools %s\n", e.PublicMCP, e.ID)
				for _, tool := range tools {
					fmt.Printf("  integration-hub mcp call %s %s < arguments.json\n", e.ID, tool)
				}
			}
		case "openapi":
			fmt.Println("  APIs.guru · unreviewed OpenAPI specification")
		case "community":
			community = true
			fmt.Printf("  Unreviewed · reported offer %s %s\n", e.Offer, strings.Join(e.Warnings, ", "))
		}
		if e.URL != "" {
			fmt.Println(" ", e.URL)
		}
	}
	if community {
		fmt.Println(out.Attribution, out.Source, out.License)
	}
	return nil
}
