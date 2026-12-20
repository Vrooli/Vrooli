package apis

import (
	"fmt"
	"os"

	"api-library/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

func runUsage(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis usage")
	bodyFile := fs.String("body-file", "", "Path to JSON file with {requests, data_mb, errors, user_id}")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: apis usage <api-id> --body-file PATH")
	}
	id := fs.Arg(0)
	body, err := support.ReadJSONFile(*bodyFile, true)
	if err != nil {
		return err
	}
	if _, err := core.Request("POST", "/apis/"+id+"/usage", nil, body); err != nil {
		return err
	}
	report := cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Tracked usage for %s", id)},
		Changes: []string{fmt.Sprintf("POST /apis/%s/usage", id)},
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderMutationReport(os.Stdout, report)
}

func runAnalytics(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis analytics")
	rangeFlag := fs.String("range", "30d", "Time range: 24h|7d|30d")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: apis analytics <api-id> [--range 24h|7d|30d]")
	}
	id := fs.Arg(0)
	query := support.BuildQuery(map[string]string{"range": *rangeFlag})
	raw, err := core.Get("/apis/"+id+"/analytics", query)
	if err != nil {
		return err
	}
	var resp map[string]interface{}
	if err := support.Decode(raw, &resp); err != nil {
		return err
	}
	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Analytics for %s over %s", id, *rangeFlag)},
		ResultsHeading: "Metrics",
		Results:        support.MapRows(resp),
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderListReport(os.Stdout, report)
}
