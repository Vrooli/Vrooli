// vrooli-substrate is the operator and agent surface over the canonical
// execution-substrate model. It answers, as JSON, what substrates exist, what
// this machine offers, how a guest launch is planned, and whether the catalogue
// is internally consistent.
//
// It is deliberately read-only: Device Control owns device and guest operation.
// This command only queries and checks the shared model in
// github.com/vrooli/platform-go/substrate, so the same facts an operator can
// read are the facts placement resolves against.
//
// Usage:
//
//	vrooli-substrate                 # full report (catalogue + probe + machine)
//	vrooli-substrate report          # full report
//	vrooli-substrate catalogue       # the data-driven substrate table
//	vrooli-substrate probe           # what this machine offers, probed
//	vrooli-substrate machine         # the machine profile launch decisions read
//	vrooli-substrate check           # validate the catalogue; non-zero if invalid
//	vrooli-substrate doctor          # per-kind gap + remedy; non-zero if not ready
//	vrooli-substrate providers       # providers linked into this process
//	vrooli-substrate plan <kind>     # the derived launch plan for a guest kind
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/vrooli/platform-go/substrate"
)

func main() {
	if len(os.Args) < 2 {
		emit(substrate.BuildReport(context.Background()))
		return
	}
	switch os.Args[1] {
	case "report":
		emit(substrate.BuildReport(context.Background()))
	case "catalogue":
		emit(substrate.Catalogue())
	case "probe":
		emit(substrate.Detect())
	case "machine":
		emit(substrate.CurrentMachine())
	case "check":
		runCheck()
	case "doctor":
		runDoctor()
	case "providers":
		runProviders()
	case "plan":
		runPlan(os.Args[2:])
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q (want report, catalogue, probe, machine, check, doctor, providers, plan)\n", os.Args[1])
		os.Exit(2)
	}
}

func runDoctor() {
	report := substrate.Doctor(context.Background())
	emit(report)
	if !report.Ready {
		os.Exit(1)
	}
}

func runProviders() {
	declarations := make([]substrate.ProviderDeclaration, 0)
	for _, provider := range substrate.Providers() {
		declarations = append(declarations, provider.Describe(context.Background()))
	}
	emit(declarations)
}

func runCheck() {
	report := substrate.Check()
	emit(report)
	if !report.OK {
		os.Exit(1)
	}
}

func runPlan(args []string) {
	flags := flag.NewFlagSet("plan", flag.ExitOnError)
	headless := flags.Bool("headless", true, "plan a headless guest")
	accel := flags.String("accel", "", "force accelerator mode (on|off)")
	gpu := flags.String("gpu", "", "force gpu mode (host|guest|swiftshader_indirect)")
	cores := flags.Int("cores", 0, "force cpu cores")
	memory := flags.Int("memory", 0, "force guest memory in MB")
	_ = flags.Parse(args)
	if flags.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: vrooli-substrate plan <substrate-kind> [--headless] [--accel] [--gpu] [--cores] [--memory]")
		os.Exit(2)
	}
	kind := substrate.SubstrateKind(strings.TrimSpace(flags.Arg(0)))
	if _, known := substrate.Lookup(kind); !known {
		fmt.Fprintf(os.Stderr, "unknown substrate kind %q\n", kind)
		os.Exit(2)
	}
	plan := substrate.PlanLaunch(kind, substrate.CurrentMachine(), substrate.LaunchOptions{
		Headless: *headless,
		Accel:    substrate.AccelMode(*accel),
		GPU:      substrate.GPUMode(*gpu),
		Cores:    *cores,
		MemoryMB: *memory,
	})
	emit(plan)
}

func emit(value any) {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		fmt.Fprintf(os.Stderr, "encode: %v\n", err)
		os.Exit(1)
	}
}
