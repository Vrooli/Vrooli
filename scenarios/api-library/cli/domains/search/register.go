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

	var body interface{}
	if strings.TrimSpace(*bodyFile) != "" {
		raw, err := support.ReadJSONFile(*bodyFile, true)
		if err != nil {
			return err
		}
		body = raw
	} else {
		if fs.NArg() < 1 {
			return fmt.Errorf("usage: search <query> [--limit N] [--configured true|false] [--configured-only] [--max-price N] [--category a,b] [--body-file PATH]")
		}
		query := strings.Join(fs.Args(), " ")
		payload := map[string]interface{}{
			"query": query,
			"limit": *limit,
		}
		filters := map[string]interface{}{}
		switch {
		case *configuredOnly:
			filters["configured"] = true
		case strings.TrimSpace(*configured) != "":
			parsed, err := strconv.ParseBool(strings.TrimSpace(*configured))
			if err != nil {
				return fmt.Errorf("--configured must be true or false: %w", err)
			}
			filters["configured"] = parsed
		}
		if *maxPrice != "" {
			price, err := strconv.ParseFloat(*maxPrice, 64)
			if err != nil || price < 0 || math.IsNaN(price) || math.IsInf(price, 0) {
				return fmt.Errorf("--max-price must be a finite, non-negative number")
			}
			filters["max_price"] = price
		}
		if cats := cliutil.ParseCSV(*categoryList); len(cats) > 0 {
			filters["categories"] = cats
		}
		if len(filters) > 0 {
			payload["filters"] = filters
		}
		body = payload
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
	if directory := resp.Integrations; len(directory.Results) > 0 {
		if len(resp.Results) == 0 {
			report.Results = nil
		}
		report.Summary[2] = fmt.Sprintf("%d local APIs, %d integration matches", resp.Count, len(directory.Results))
		if directory.Total > len(directory.Results) {
			report.Summary[2] = fmt.Sprintf("%d local APIs, showing %d of %d integration matches", resp.Count, len(directory.Results), directory.Total)
		}
		community := false
		hasTools := false
		for _, item := range directory.Results {
			label := item.Kind
			if item.Kind == "openapi" {
				label = "APIs.guru · unreviewed specification"
			}
			if item.Kind == "community" {
				community = true
				label = "unreviewed community · reported offer " + item.Offer
				if len(item.Warnings) > 0 {
					label += " · " + strings.Join(item.Warnings, ", ")
				}
			}
			if item.Kind == "mcp" && len(item.ToolMatches) > 0 {
				hasTools = true
				for _, tool := range item.ToolMatches {
					report.Results = append(report.Results, fmt.Sprintf("%s [mcp · %s] %s", tool.Name, item.ID, tool.Purpose))
				}
				continue
			}
			report.Results = append(report.Results, fmt.Sprintf("%s [%s] %s", item.Name, strings.TrimSuffix(label, " · "), item.Description))
		}
		report.RetrievalHints = append(report.RetrievalHints, "api-library catalog integrations <query>")
		if hasTools {
			report.RetrievalHints = append(report.RetrievalHints, "integration-hub mcp find <tool-name>")
		}
		if community {
			report.RetrievalHints = append(report.RetrievalHints, directory.Attribution, directory.Source, directory.License)
		}
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderListReport(os.Stdout, report)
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
				r.Name, support.ShortID(r.ID), r.Provider, orDash(r.Category), configured, r.RelevanceScore, pricing))
	}
	return rows
}

func orDash(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "-"
	}
	return value
}
