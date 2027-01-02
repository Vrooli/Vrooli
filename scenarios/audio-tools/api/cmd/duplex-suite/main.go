// Command duplex-suite runs the AU9 simulated-caller suite on this host and
// writes the complete timestamped report as JSON.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	qual "audio-tools/cmd/duplex-suite/qual"
)

func main() {
	out := flag.String("out", "", "path to write the JSON report")
	pretty := flag.Bool("pretty", true, "indent JSON output")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	report := qual.RunSimulatedCallerSuite(ctx)
	data, err := json.Marshal(report)
	if err != nil {
		fmt.Fprintln(os.Stderr, "marshal:", err)
		os.Exit(1)
	}
	if *pretty {
		var v any
		_ = json.Unmarshal(data, &v)
		data, _ = json.MarshalIndent(v, "", "  ")
	}
	if *out != "" {
		if err := os.WriteFile(*out, data, 0o600); err != nil {
			fmt.Fprintln(os.Stderr, "write:", err)
			os.Exit(1)
		}
	}
	fmt.Printf("duplex-suite: %d scenarios, %d passed, %d failed\n", report.Total, report.Passed, report.Failed)
	for _, sc := range report.Scenarios {
		status := "PASS"
		if !sc.Passed {
			status = "FAIL"
		}
		fmt.Printf("  %s %-32s %.0fms\n", status, sc.Name, sc.DurationMs)
		for _, f := range sc.Failures {
			fmt.Printf("      - %s\n", f)
		}
	}
	if report.DirectComparison != nil {
		fmt.Printf("direct comparison: %s win_rate=%.2f local=%d hosted=%d\n",
			report.DirectComparison.Verdict, report.DirectComparison.WinRate,
			report.DirectComparison.LocalPassed, report.DirectComparison.HostedPassed)
	}
	if report.Failed > 0 {
		os.Exit(2)
	}
}
