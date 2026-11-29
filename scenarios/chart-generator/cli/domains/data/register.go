package data

import (
	"fmt"
	"os"
	"strings"

	"chart-generator/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

// Register builds the `data` subcommand group wrapping /api/v1/data/transform
// and /api/v1/data/aggregate. Transforms are composable and carry arbitrary
// shape, so the transform subcommand takes a --body-file instead of trying to
// hand-build the JSON from flags. Aggregate exposes flags because its input is
// a small, stable shape.
func Register(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{
		Name:        "data",
		Description: "Transform and aggregate chart input data",
		NeedsAPI:    true,
		Subcommands: []cliapp.Command{
			{Name: "transform", Description: "Apply a data transformation pipeline from a JSON body file", Run: func(args []string) error { return runTransform(core, args) }},
			{Name: "aggregate", Description: "Aggregate data by field with optional group_by", Run: func(args []string) error { return runAggregate(core, args) }},
		},
	}
}

func runTransform(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("data transform")
	bodyFile := fs.String("body-file", "", "Path to JSON body with {data, transform}, or '-' for stdin (required)")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*bodyFile) == "" {
		return fmt.Errorf("--body-file is required (path to JSON with data + transform, or '-' for stdin)")
	}

	raw, err := support.ReadJSONFile(*bodyFile, true)
	if err != nil {
		return err
	}

	body, err := core.Request("POST", "/data/transform", nil, raw)
	if err != nil {
		return err
	}
	var resp support.DataTransformResponse
	if err := support.Decode(body, &resp); err != nil {
		return err
	}

	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Transformed records: %d", resp.Count)},
		ResultsHeading: "Data",
		Results:        recordRows(resp.Data),
		RetrievalHints: []string{
			fmt.Sprintf("%s data aggregate --field <name> --method sum", support.CLIName),
		},
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderListReport(os.Stdout, report)
}

func runAggregate(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("data aggregate")
	dataFile := fs.String("data", "", "Path to JSON array of records, or '-' for stdin (required)")
	method := fs.String("method", "", "Aggregation method (sum, avg, min, max, count) (required)")
	field := fs.String("field", "", "Field to aggregate (required)")
	groupBy := fs.String("group-by", "", "Optional field to group by")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*dataFile) == "" {
		return fmt.Errorf("--data is required (JSON file path or '-' for stdin)")
	}
	if strings.TrimSpace(*method) == "" {
		return fmt.Errorf("--method is required (sum, avg, min, max, count)")
	}
	if strings.TrimSpace(*field) == "" {
		return fmt.Errorf("--field is required")
	}

	rawData, err := support.ReadJSONFile(*dataFile, true)
	if err != nil {
		return err
	}

	payload := map[string]interface{}{
		"data":   rawData,
		"method": *method,
		"field":  *field,
	}
	if strings.TrimSpace(*groupBy) != "" {
		payload["group_by"] = *groupBy
	}

	body, err := core.Request("POST", "/data/aggregate", nil, payload)
	if err != nil {
		return err
	}
	var resp support.DataAggregateResponse
	if err := support.Decode(body, &resp); err != nil {
		return err
	}

	// Server returns the aggregated rows under either `result` or `data`; prefer
	// `result`, fall back to `data`.
	rows := resp.Result
	if len(rows) == 0 {
		rows = resp.Data
	}

	summary := []string{fmt.Sprintf("Aggregated: method=%s field=%s", *method, *field)}
	if strings.TrimSpace(*groupBy) != "" {
		summary = append(summary, fmt.Sprintf("Group by: %s", *groupBy))
	}
	summary = append(summary, fmt.Sprintf("Rows: %d", len(rows)))

	report := cliapp.ListReport{
		Summary:        summary,
		ResultsHeading: "Result",
		Results:        recordRows(rows),
		RetrievalHints: []string{
			fmt.Sprintf("%s data transform --body-file transform.json", support.CLIName),
		},
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderListReport(os.Stdout, report)
}

func recordRows(records []map[string]interface{}) []string {
	if len(records) == 0 {
		return []string{"(no records)"}
	}
	rows := make([]string, 0, len(records))
	for _, r := range records {
		rows = append(rows, support.RenderValue(r))
	}
	return rows
}
