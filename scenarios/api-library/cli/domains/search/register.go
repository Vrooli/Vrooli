package search

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"api-library/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

// Register exposes `api-library search <query>` as a flat command. The API
// supports both GET and POST on /search; we always POST so complex filters
// round-trip as JSON.
func Register(core *cliapp.ScenarioApp) cliapp.CommandGroup {
	return cliapp.CommandGroup{
		Title: "Discovery",
		Commands: []cliapp.Command{
			{
				Name:        "search",
				Description: "Search APIs by capability or keyword",
				NeedsAPI:    true,
				Run:         func(args []string) error { return runSearch(core, args) },
			},
		},
	}
}

func runSearch(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("search")
	limit := fs.Int("limit", 10, "Maximum number of results")
	configured := fs.String("configured", "", "Filter by configured status (true/false)")
	configuredOnly := fs.Bool("configured-only", false, "Shortcut for --configured true")
	maxPrice := fs.String("max-price", "", "Maximum price per request, including zero")
	categoryList := fs.String("category", "", "Filter by category (comma-separated for multiple)")
	bodyFile := fs.String("body-file", "", "Path to JSON file with a pre-built search request body")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	body, err := buildSearchRequest(searchRequestOptions{
		limit: *limit, configured: *configured, configuredOnly: *configuredOnly,
		maxPrice: *maxPrice, categories: *categoryList, bodyFile: *bodyFile,
	}, fs.Args())
	if err != nil {
		return err
	}

	raw, err := core.Request("POST", "/search", nil, body)
	if err != nil {
		return err
	}

	var resp support.SearchResponse
	if err := support.Decode(raw, &resp); err != nil {
		return err
	}

	method := resp.Method
	if method == "" {
		method = "keyword"
	}
	report := cliapp.ListReport{
		Summary: []string{
			fmt.Sprintf("Query: %s", resp.Query),
			fmt.Sprintf("Method: %s", method),
			fmt.Sprintf("Found %d results", resp.Count),
		},
		ResultsHeading: "Matches",
		Results:        searchRows(resp.Results),
		RetrievalHints: []string{
			fmt.Sprintf("%s apis get <id>", support.CLIName),
			fmt.Sprintf("%s search <query> --max-price 0.001", support.CLIName),
		},
	}
	appendIntegrationReport(&report, resp.Integrations, resp.Count, len(resp.Results))
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderListReport(os.Stdout, report)
}

type searchRequestOptions struct {
	limit          int
	configured     string
	configuredOnly bool
	maxPrice       string
	categories     string
	bodyFile       string
}

func buildSearchRequest(options searchRequestOptions, args []string) (any, error) {
	if strings.TrimSpace(options.bodyFile) != "" {
		return support.ReadJSONFile(options.bodyFile, true)
	}
	if len(args) == 0 {
		return nil, fmt.Errorf("usage: search <query> [--limit N] [--configured true|false] [--configured-only] [--max-price N] [--category a,b] [--body-file PATH]")
	}
	payload := map[string]any{"query": strings.Join(args, " "), "limit": options.limit}
	filters, err := buildSearchFilters(options)
	if err != nil {
		return nil, err
	}
	if len(filters) > 0 {
		payload["filters"] = filters
	}
	return payload, nil
}

func buildSearchFilters(options searchRequestOptions) (map[string]any, error) {
	filters := map[string]any{}
	switch {
	case options.configuredOnly:
		filters["configured"] = true
	case strings.TrimSpace(options.configured) != "":
		parsed, err := strconv.ParseBool(strings.TrimSpace(options.configured))
		if err != nil {
			return nil, fmt.Errorf("--configured must be true or false: %w", err)
		}
		filters["configured"] = parsed
	}
	if options.maxPrice != "" {
		price, err := strconv.ParseFloat(options.maxPrice, 64)
		if err != nil || price < 0 || math.IsNaN(price) || math.IsInf(price, 0) {
			return nil, fmt.Errorf("--max-price must be a finite, non-negative number")
		}
		filters["max_price"] = price
	}
	if categories := cliutil.ParseCSV(options.categories); len(categories) > 0 {
		filters["categories"] = categories
	}
	return filters, nil
}

func appendIntegrationReport(report *cliapp.ListReport, directory support.IntegrationDirectory, localCount, localRows int) {
	if len(directory.Results) == 0 {
		return
	}
	if localRows == 0 {
		report.Results = nil
	}
	if directory.Total > len(directory.Results) {
		report.Summary[2] = fmt.Sprintf("%d local APIs, showing %d of %d integration matches", localCount, len(directory.Results), directory.Total)
	} else {
		report.Summary[2] = fmt.Sprintf("%d local APIs, %d integration matches", localCount, len(directory.Results))
	}
	community, hasTools := false, false
	for _, item := range directory.Results {
		rows, isCommunity, matchedTools := integrationRows(item)
		report.Results = append(report.Results, rows...)
		community = community || isCommunity
		hasTools = hasTools || matchedTools
	}
	report.RetrievalHints = append(report.RetrievalHints, "api-library catalog integrations <query>")
	if hasTools {
		report.RetrievalHints = append(report.RetrievalHints, "integration-hub mcp find <tool-name>")
	}
	if community {
		report.RetrievalHints = append(report.RetrievalHints, "Review the source and listing license shown on each unreviewed result before use.")
	}
}

func integrationRows(item support.IntegrationEntry) (rows []string, community, hasTools bool) {
	label, community := integrationLabel(item)
	if rows, hasTools := integrationToolRows(item); hasTools {
		return rows, community, true
	}
	rows = append(rows, fmt.Sprintf("%s [%s] %s", item.Name, strings.TrimSuffix(label, " · "), item.Description))
	return appendIntegrationMetadata(rows, item), community, false
}

func integrationLabel(item support.IntegrationEntry) (string, bool) {
	label := item.Kind
	community := false
	switch item.Kind {
	case "openapi":
		label = "APIs.guru · unreviewed specification"
	case "community":
		community = true
		label = "unreviewed community · reported offer " + item.Offer
		if len(item.Warnings) > 0 {
			label += " · " + strings.Join(item.Warnings, ", ")
		}
	}
	return label, community
}

func integrationToolRows(item support.IntegrationEntry) ([]string, bool) {
	if item.Kind != "mcp" || len(item.ToolMatches) == 0 {
		return nil, false
	}
	rows := make([]string, 0, len(item.ToolMatches))
	for _, tool := range item.ToolMatches {
		rows = append(rows, fmt.Sprintf("%s [mcp · %s] %s", tool.Name, item.ID, tool.Purpose))
	}
	return rows, true
}

func appendIntegrationMetadata(rows []string, item support.IntegrationEntry) []string {
	if item.Trust != "" {
		rows = append(rows, "  trust="+item.Trust)
	}
	if item.SourceName != "" {
		rows = append(rows, "  source="+item.SourceName+" "+item.SourceURL)
	}
	if item.LicenseURL != "" {
		rows = append(rows, "  listing_license="+item.LicenseURL)
	}
	if item.RightsNote != "" {
		rows = append(rows, "  rights="+item.RightsNote)
	}
	return rows
}

func searchRows(results []support.SearchResult) []string {
	if len(results) == 0 {
		return []string{"(no matches)"}
	}
	rows := make([]string, 0, len(results))
	for _, r := range results {
		configured := "no"
		if r.Configured {
			configured = "yes"
		}
		pricing := r.PricingSummary
		if pricing == "" {
			pricing = "n/a"
		}
		rows = append(rows,
			fmt.Sprintf("%s (%s) | provider=%s | category=%s | configured=%s | relevance=%.3f | pricing=%s",
				r.Name, support.ShortID(r.ID), r.Provider, support.OrDash(r.Category), configured, r.RelevanceScore, pricing))
	}
	return rows
}
