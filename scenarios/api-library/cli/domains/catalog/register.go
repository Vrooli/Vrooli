package catalog

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"

	"api-library/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/cli-core/keycatalog"
	"github.com/vrooli/cli-core/mcpcatalog"
)

// Register exposes `catalog` subcommands for browsing metadata that's global
// to the library: categories, tags, and configured APIs.
func Register(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	withoutAPI := false
	latencyBoundCatalog := func(name, description string, run func([]string) error) cliapp.Command {
		return cliapp.Command{Name: name, Description: description, LatencyBound: true, Run: run}
	}
	return cliapp.SubcommandGroup{
		Name:        "catalog",
		Description: "Browse global catalog metadata",
		NeedsAPI:    true,
		Subcommands: []cliapp.Command{
			{Name: "registry", Description: "Send a public term to the MCP Registry for unreviewed listings", Usage: "api-library catalog registry <public term> [--limit 1-20] [--cursor TOKEN] [--json]", NeedsAPIOverride: &withoutAPI, RefreshBeforeRun: true, Run: func(args []string) error { return runRegistry(args, os.Stdout, nil) }},
			{Name: "sources", Description: "Check directory freshness and upstream changes", Usage: "api-library catalog sources [--check] [--json]", NeedsAPIOverride: &withoutAPI, LatencyBound: true, Run: func(args []string) error { return sources(core, args, os.Stdout) }},
			{Name: "mpp", Description: "Search unreviewed paid API listings and advertised prices without paying", Usage: "api-library catalog mpp [query] [--json]", NeedsAPIOverride: &withoutAPI, Run: runMPP},
			{Name: "payments", Description: "Check OpenRouter crypto credit offers without creating a purchase", Usage: "api-library catalog payments openrouter", NeedsAPIOverride: &withoutAPI, Run: paymentOffers},
			{Name: "rates", Description: "Search saved OpenRouter token rates and changes", Usage: "api-library catalog rates [model] [--changes] [--json]", NeedsAPIOverride: &withoutAPI, LatencyBound: true, Run: func(args []string) error { return modelRates(core, args, os.Stdout) }},
			latencyBoundCatalog("integrations", "Search Hub connectors, MCP tools and unreviewed API leads", func(args []string) error { return runIntegrations(core, args) }),
			latencyBoundCatalog("categories", "List categories with counts", func(args []string) error { return runCategories(core, args) }),
			latencyBoundCatalog("tags", "List tags with counts", func(args []string) error { return runTags(core, args) }),
			latencyBoundCatalog("configured", "List APIs with configured credentials", func(args []string) error { return runConfigured(core, args) }),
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
	for _, arg := range fs.Args() {
		if strings.HasPrefix(arg, "-") {
			return fmt.Errorf("unknown option %q; use search terms or --json", arg)
		}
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
	for _, e := range out.Results {
		printIntegrationEntry(e)
	}
	return nil
}

func printIntegrationEntry(e support.IntegrationEntry) {
	printIntegrationEntryTo(os.Stdout, e)
}

func printIntegrationEntryTo(out io.Writer, e support.IntegrationEntry) {
	fmt.Fprintf(out, "%s [%s] %s\n", e.Name, e.Kind, e.Description)
	if e.Kind == "hub" || e.Kind == "oauth" {
		fmt.Fprintf(out, "  Provider health · integration-hub status --provider %s\n", e.ID)
	}
	printIntegrationKind(out, e)
	printIntegrationProvenance(out, e)
	if e.URL != "" {
		fmt.Fprintln(out, " ", e.URL)
	}
}

func printIntegrationKind(out io.Writer, e support.IntegrationEntry) {
	switch e.Kind {
	case "hub":
		printHubInstructionsTo(out, e)
	case "oauth":
		fmt.Fprintln(out, "  integration-hub google candidate-list")
		if e.ProviderCheckNote != "" {
			fmt.Fprintf(out, "  Check unavailable · %s\n", e.ProviderCheckNote)
		}
	case "scholarly":
		fmt.Fprintf(out, "  Public queries only · inspect coverage in the response · web-search scholarly %s %q --provider %s --limit 5 --json\n", e.Scholarly, "cycle double cover", e.ID)
	case "mcp":
		printMCPInstructionsTo(out, e)
	case "openapi":
		fmt.Fprintln(out, "  APIs.guru · unreviewed OpenAPI specification")
	case "community":
		fmt.Fprintf(out, "  Unreviewed · reported offer %s %s\n", e.Offer, strings.Join(e.Warnings, ", "))
	case "awesome-mcp":
		fmt.Fprintf(out, "  Unreviewed MCP repository · category %s · inspect project license and security before installation; API Library does not install this listing\n", e.Category)
	}
}

func printIntegrationProvenance(out io.Writer, e support.IntegrationEntry) {
	if e.Trust != "" {
		fmt.Fprintf(out, "  Trust · %s\n", strings.ReplaceAll(e.Trust, "_", " "))
	}
	if e.SourceName != "" {
		fmt.Fprintf(out, "  Source · %s", e.SourceName)
		if e.SourceURL != "" {
			fmt.Fprintf(out, " · %s", e.SourceURL)
		}
		fmt.Fprintln(out)
	}
	if e.LicenseURL != "" {
		fmt.Fprintf(out, "  Listing license · %s\n", e.LicenseURL)
	}
	if e.RightsNote != "" {
		fmt.Fprintf(out, "  Rights · %s\n", e.RightsNote)
	}
}

func printHubInstructionsTo(out io.Writer, e support.IntegrationEntry) {
	fmt.Fprintf(out, "  Paid API directory · api-library catalog mpp %s (unreviewed)\n", e.ID)
	if e.ID == "openrouter" {
		fmt.Fprintln(out, "  Model rates · api-library catalog rates [model] [--changes]")
		fmt.Fprintln(out, "  Credit reload options · api-library catalog payments openrouter")
	}
	if c, ok := keycatalog.Lookup(e.ID); ok && e.Trust == "built_in" && e.KeyPage != "" && e.KeyPage == c.KeyPage {
		fmt.Fprintf(out, "  Get API key · %s\n  Connect · scope %s · integration-hub connect %s\n", c.KeyPage, c.Scope, c.ID)
	} else if e.Trust != "unreviewed" {
		fmt.Fprintf(out, "  Key management · scope %s · integration-hub create --connector %s --id ID --credential-stdin\n", e.Scope, e.ID)
	}
	if e.BoundSearch {
		fmt.Fprintf(out, "  Bind · integration-hub bind --id ID --connector %s --scenario web-search --context live-search --required-scope %s\n", e.ID, e.Scope)
		fmt.Fprintf(out, "  Search · web-search search connected %q --connection ID --provider %s --limit 5\n", "public query", e.ID)
	}
	if e.ProviderCheck != "" {
		fmt.Fprintf(out, "  Check %s · integration-hub verify --connector %s --id ID\n", e.ProviderCheck, e.ID)
		if e.ProviderCheckDocs != "" {
			fmt.Fprintf(out, "  Check docs · %s\n", e.ProviderCheckDocs)
		}
	} else if e.ProviderCheckNote != "" {
		fmt.Fprintf(out, "  Check unavailable · %s\n", e.ProviderCheckNote)
	} else {
		fmt.Fprintln(out, "  No provider health check is declared; a saved credential remains unverified.")
	}
}

func printMCPInstructionsTo(out io.Writer, e support.IntegrationEntry) {
	fmt.Fprintf(out, "  Built-in server · integration-hub status --mcp-only --connector %s\n", e.ID)
	if e.Trust != "built_in" {
		return
	}
	if e.ProviderID != "" {
		if builtin, err := mcpcatalog.Load(""); err == nil {
			if server, ok := builtin.Lookup(e.ID); ok {
				if provider, mode := server.ProviderRoute(); provider != "" && provider == e.ProviderID && mode == e.AccessMode {
					fmt.Fprintf(out, "  Provider routes · integration-hub connect %s --routes\n", provider)
					if mode == "public" || mode == "oauth" {
						fmt.Fprintf(out, "  Setup · integration-hub connect %s --mcp %s\n", provider, e.ID)
					}
				}
			}
		}
	}
	tools := e.Tools
	if len(e.ToolMatches) > 0 {
		tools = make([]string, 0, len(e.ToolMatches))
		for _, match := range e.ToolMatches {
			tools = append(tools, match.Name)
			fmt.Fprintf(out, "  %s · %s\n", match.Name, match.Purpose)
			if e.PublicMCP != "" {
				fmt.Fprintf(out, "  Local evidence · integration-hub status --connector %s --tool %s\n", e.ID, match.Name)
			}
		}
	} else {
		fmt.Fprintf(out, "  Expected tools · %s\n", strings.Join(e.Tools, ", "))
	}
	if len(e.AgentTools) > 0 {
		fmt.Fprintf(out, "  Account setup · integration-hub mcp login %s\n  Live schemas · integration-hub mcp tools %s\n", e.ID, e.ID)
		for _, tool := range tools {
			if slices.Contains(e.AgentTools, tool) {
				fmt.Fprintf(out, "  integration-hub mcp call %s %s < arguments.json\n", e.ID, tool)
			} else if len(e.ToolMatches) > 0 {
				fmt.Fprintf(out, "  Discovery only · %s\n", tool)
			}
		}
		return
	}
	if e.PublicMCP == "" {
		return
	}
	fmt.Fprintf(out, "  Public tools · %s · integration-hub mcp tools %s\n", e.PublicMCP, e.ID)
	for _, tool := range tools {
		fmt.Fprintf(out, "  integration-hub mcp call %s %s < arguments.json\n", e.ID, tool)
	}
}
