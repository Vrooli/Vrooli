package performance

import (
	"context"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/vrooli/cli-core/cliutil"

	deploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"

	"scenario-to-cloud/cli/internal/protoout"
)

// Commands is the deployment performance command group.
type Commands struct {
	Client *Client
}

// Run executes performance subcommands.
func (c Commands) Run(args []string) error {
	if len(args) == 0 {
		return printUsage()
	}
	switch args[0] {
	case "duration":
		return c.runDuration(args[1:])
	case "downtime":
		return c.runDowntime(args[1:])
	case "summary":
		return c.runSummary(args[1:])
	case "help", "-h", "--help":
		return printUsage()
	default:
		return fmt.Errorf("unknown subcommand: %s\n\nRun 'scenario-to-cloud performance help' for usage", args[0])
	}
}

func printUsage() error {
	fmt.Println(`Usage: scenario-to-cloud performance <command> [--window TOKEN] [--environment ENV] [--scenario-id SCENARIO]

Deployment performance measures. Each command answers the same declared
Measure (deployment.duration, deployment.downtime, deployment.summary) over a
time window of terminal deployment operations.

Commands:
  duration   Average total deployment time (ms) in the window
  downtime   Average measured downtime (ms) in the window (unknown runs excluded)
  summary    Count, average, minimum and maximum for time and downtime

Flags:
  --window TOKEN        this_week | last_7d | last_30d | this_month | last_month | this_quarter (default this_month)
  --environment ENV     Optional environment filter, e.g. production
  --scenario-id ID      Optional scenario filter
  --json                Output proto JSON

A first deploy has no predecessor to stop, so its downtime is reported as
unknown (not zero) and excluded from the downtime average; downtime_unknown_count
records how many runs were excluded.`)
	return nil
}

func (c Commands) runDuration(args []string) error {
	opts, jsonOut, err := parseArgs("performance duration", args)
	if err != nil {
		return err
	}
	summary, err := c.Client.Duration(context.Background(), opts.window, opts.environment, opts.scenarioID)
	if err != nil {
		return err
	}
	if jsonOut {
		return protoout.Print(summary)
	}
	printHeader(summary)
	if stats := summary.GetDuration(); stats.GetCount() > 0 {
		fmt.Printf("average deployment time: %s over %d run(s)\n", formatMs(stats.GetAvgMs()), stats.GetCount())
	} else {
		fmt.Println("average deployment time: unknown (no terminal deployments in the window)")
	}
	return nil
}

func (c Commands) runDowntime(args []string) error {
	opts, jsonOut, err := parseArgs("performance downtime", args)
	if err != nil {
		return err
	}
	summary, err := c.Client.Downtime(context.Background(), opts.window, opts.environment, opts.scenarioID)
	if err != nil {
		return err
	}
	if jsonOut {
		return protoout.Print(summary)
	}
	printHeader(summary)
	if stats := summary.GetDowntime(); stats.GetCount() > 0 {
		fmt.Printf("average downtime: %s over %d measured run(s)\n", formatMs(stats.GetAvgMs()), stats.GetCount())
	} else {
		fmt.Println("average downtime: unknown (no measured downtime window in the window)")
	}
	if summary.GetDowntimeUnknownCount() > 0 {
		fmt.Printf("  %d run(s) had unknown downtime (first deploy or a stop without a restart)\n", summary.GetDowntimeUnknownCount())
	}
	return nil
}

func (c Commands) runSummary(args []string) error {
	opts, jsonOut, err := parseArgs("performance summary", args)
	if err != nil {
		return err
	}
	summary, err := c.Client.Summary(context.Background(), opts.window, opts.environment, opts.scenarioID)
	if err != nil {
		return err
	}
	if jsonOut {
		return protoout.Print(summary)
	}
	printHeader(summary)
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "METRIC\tCOUNT\tAVG\tMIN\tMAX")
	printStats(w, "deployment time", summary.GetDuration())
	printStats(w, "downtime", summary.GetDowntime())
	_ = w.Flush()
	if summary.GetDowntimeUnknownCount() > 0 {
		fmt.Printf("downtime unknown for %d run(s) (excluded from the downtime statistics)\n", summary.GetDowntimeUnknownCount())
	}
	return nil
}

func printStats(w *tabwriter.Writer, label string, s *deploymentsv1.DeploymentDurationStats) {
	if s == nil || s.GetCount() == 0 {
		fmt.Fprintf(w, "%s\t0\tunknown\t-\t-\n", label)
		return
	}
	fmt.Fprintf(w, "%s\t%d\t%s\t%s\t%s\n", label, s.GetCount(), formatMs(s.GetAvgMs()), formatMs(float64(s.GetMinMs())), formatMs(float64(s.GetMaxMs())))
}

func printHeader(summary *deploymentsv1.DeploymentPerformanceSummary) {
	fmt.Printf("window: %s .. %s  runs: %d\n", summary.GetWindowFrom(), summary.GetWindowTo(), summary.GetRunCount())
}

type options struct {
	window      string
	environment string
	scenarioID  string
}

func parseArgs(name string, args []string) (options, bool, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	opts := options{}
	fs.StringVar(&opts.window, "window", DefaultWindow, "Time window token")
	fs.StringVar(&opts.environment, "environment", "", "Environment filter")
	fs.StringVar(&opts.scenarioID, "scenario-id", "", "Scenario filter")
	jsonOut := fs.Bool("json", false, "Output proto JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return options{}, false, err
	}
	if fs.NArg() != 0 {
		return options{}, false, fmt.Errorf("usage: scenario-to-cloud %s [--window TOKEN] [--environment ENV] [--scenario-id SCENARIO]", name)
	}
	return opts, *jsonOut, nil
}
