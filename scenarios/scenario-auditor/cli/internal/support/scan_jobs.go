package support

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

// ScanJobs owns the CLI protocol shared by the security and standards commands.
// Each domain supplies its API paths, scan request, and presentation details.
type ScanJobs struct {
	Domain          string
	Label           string
	JobPath         string
	ProgressKey     string
	FindingsCommand string
	DecorateSummary func(map[string]any)
}

type scanStartOptions struct {
	wait, jsonOutput  *bool
	interval, timeout *time.Duration
}

func ScanStartFlags(fs *flag.FlagSet) scanStartOptions {
	return scanStartOptions{
		wait:       fs.Bool("wait", false, "Wait for scan completion"),
		interval:   fs.Duration("interval", 2*time.Second, "Polling interval when --wait is set"),
		timeout:    fs.Duration("timeout", 10*time.Minute, "Maximum wait time when --wait is set"),
		jsonOutput: cliutil.JSONFlag(fs),
	}
}

func (jobs ScanJobs) Start(core *cliapp.ScenarioApp, endpoint, scenario, scanType string, payload map[string]any, options scanStartOptions) error {
	var response map[string]any
	if err := RequestJSON(core, http.MethodPost, endpoint, nil, payload, &response); err != nil {
		return err
	}
	jobID := StringValue(response["job_id"])
	if !*options.wait {
		if *options.jsonOutput {
			return cliapp.PrintReportJSON(os.Stdout, response)
		}
		return PrintMutation(false, cliapp.MutationReport{
			Result:  []string{jobs.Label + " scan started", "Job ID: " + jobID},
			Changes: []string{"Scenario: " + scenario, "Type: " + scanType},
			NextCommand: []string{
				CLIName + " " + jobs.Domain + " status " + jobID,
				CLIName + " " + jobs.Domain + " summary " + jobID,
			},
		})
	}

	ctx, cancel := context.WithTimeout(context.Background(), *options.timeout)
	defer cancel()
	final, err := WaitForStatus(ctx, *options.interval, func() (map[string]any, error) {
		return jobs.fetchStatus(core, jobID)
	}, "status")
	if err != nil {
		return err
	}
	return jobs.printStatus(*options.jsonOutput, final)
}

func (jobs ScanJobs) fetchStatus(core *cliapp.ScenarioApp, jobID string) (map[string]any, error) {
	var response map[string]any
	err := GetJSON(core, jobs.JobPath+jobID, nil, &response)
	return response, err
}

func (jobs ScanJobs) printStatus(jsonOutput bool, response map[string]any) error {
	if jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, response)
	}
	return PrintOperational(false, scanJobStatusReport(jobs.Label+" scan", jobs.Domain, jobs.ProgressKey, response))
}

func (jobs ScanJobs) Status(core *cliapp.ScenarioApp, args []string) error {
	command := jobs.Domain + " status"
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	jsonOutput := cliutil.JSONFlag(fs)
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: %s <job-id> [--json]", command)
	}
	response, err := jobs.fetchStatus(core, fs.Arg(0))
	if err != nil {
		return err
	}
	return jobs.printStatus(*jsonOutput, response)
}

func (jobs ScanJobs) Summary(core *cliapp.ScenarioApp, args []string) error {
	command := jobs.Domain + " summary"
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	limit := fs.Int("limit", 20, "Maximum findings to include")
	minSeverity := fs.String("min-severity", "info", "Minimum severity filter")
	groupBy := fs.String("group-by", "", "Optional grouping (rule)")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: %s <job-id> [--limit N] [--min-severity LEVEL] [--group-by rule] [--json]", command)
	}

	jobID := fs.Arg(0)
	query := url.Values{"limit": {strconv.Itoa(*limit)}, "min_severity": {*minSeverity}}
	if *groupBy != "" {
		query.Set("group_by", *groupBy)
	}
	var response map[string]any
	if err := GetJSON(core, jobs.JobPath+jobID+"/summary", query, &response); err != nil {
		return err
	}

	summary := MapValue(response["summary"])
	if jobs.DecorateSummary != nil {
		jobs.DecorateSummary(summary)
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, response)
	}
	report := cliapp.ListReport{
		Summary:        []string{"Job ID: " + jobID},
		ResultsHeading: "Summary",
		Results:        PrettifyMapLines(summary),
		RetrievalHints: []string{
			CLIName + " " + jobs.Domain + " status " + jobID,
			CLIName + " " + jobs.Domain + " " + jobs.FindingsCommand,
		},
	}
	for _, group := range SliceMaps(response["groups"]) {
		report.Results = append(report.Results, PrettifyMapLines(group)...)
	}
	return PrintList(false, report)
}

func (jobs ScanJobs) Cancel(core *cliapp.ScenarioApp, args []string) error {
	command := jobs.Domain + " cancel"
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	jsonOutput := cliutil.JSONFlag(fs)
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: %s <job-id> [--json]", command)
	}
	jobID := fs.Arg(0)
	var response map[string]any
	if err := RequestJSON(core, http.MethodPost, jobs.JobPath+jobID+"/cancel", nil, map[string]any{}, &response); err != nil {
		return err
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, response)
	}
	return PrintMutation(false, cliapp.MutationReport{
		Result:      []string{jobs.Label + " scan cancellation requested"},
		Changes:     PrettifyMapLines(response),
		NextCommand: []string{CLIName + " " + jobs.Domain + " status " + jobID},
	})
}

// scanJobStatusReport renders the common progress surface shared by security
// and standards scans while retaining their owner-specific progress field.
func scanJobStatusReport(label, command, currentDetailKey string, resp map[string]any) cliapp.OperationalReport {
	return cliapp.OperationalReport{
		Status: []string{
			fmt.Sprintf("%s job: %s", label, StringValue(resp["id"])),
			fmt.Sprintf("Status: %s", StringValue(resp["status"])),
			fmt.Sprintf("Scenario: %s", StringValue(resp["scenario"])),
			fmt.Sprintf("Processed scenarios: %d/%d", IntValue(resp["processed_scenarios"]), IntValue(resp["total_scenarios"])),
		},
		Triage: []cliapp.TriageGroup{{
			Heading: "Progress",
			Items:   FormatKV(resp, "scan_type", "processed_files", "total_files", "current_scenario", currentDetailKey, "message", "error"),
		}},
		NextSteps: []string{
			CLIName + " " + command + " summary " + StringValue(resp["id"]),
			CLIName + " " + command + " cancel " + StringValue(resp["id"]),
		},
	}
}
