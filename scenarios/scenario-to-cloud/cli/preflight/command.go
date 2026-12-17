package preflight

import (
	"flag"
	"fmt"

	"scenario-to-cloud/cli/internal/sizefmt"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliutil"

	internalmanifest "scenario-to-cloud/cli/internal/manifest"
)

// Run executes preflight subcommands.
func Run(client *Client, args []string) error {
	if len(args) == 0 {
		return printUsage()
	}

	switch args[0] {
	case "run":
		return runPreflight(client, args[1:])
	case "capacity":
		return runCapacity(client, args[1:])
	case "requirements":
		return runRequirements(client, args[1:])
	case "mail-dns-diff":
		return runMailDNSDiff(args[1:])
	case "mail-dns-apply":
		return runMailDNSApply(args[1:])
	case "fix-firewall":
		return runFixFirewall(client, args[1:])
	case "fix-processes":
		return runFixProcesses(client, args[1:])
	case "help", "-h", "--help":
		return printUsage()
	default:
		return fmt.Errorf("unknown subcommand: %s\n\nRun 'scenario-to-cloud preflight help' for usage", args[0])
	}
}

func printUsage() error {
	fmt.Println(`Usage: scenario-to-cloud preflight <command> [arguments]

Commands:
  run <manifest.json>    Run VPS preflight checks for a cloud manifest
  mail-dns-diff <manifest.json>  Show desired versus published mail DNS; never writes
  mail-dns-apply <manifest.json> Apply reviewed mail DNS with --confirm
  requirements           Show VPS requirements and verification worker sizing
  capacity <offer_id> <instance_id>  Review a rental in the verified desktop session
  fix-firewall           Open required firewall ports
  fix-processes          Stop stale scenario processes on target VPS

Selector flags for target-dependent commands:
  --host <host> | --domain <domain> | --target <domain-or-host>
  [--scenario <id>] [--user <ssh-user>] [--ssh-port <n>]

Run 'scenario-to-cloud preflight <command> -h' for command-specific options.`)
	return nil
}

func runPreflight(client *Client, args []string) error {
	jsonOutput := false
	var manifestPath string
	for _, arg := range args {
		switch arg {
		case "-h", "--help":
			fmt.Println(`Usage: scenario-to-cloud preflight run <manifest.json> [flags]

Run VPS preflight checks for a cloud manifest.

Flags:
  --json    Output raw JSON

Exit codes: 0 when no check failed (warnings do not fail), 1 on a failing
check. Warnings are printed and are never fatal.`)
			return nil
		case "--json":
			jsonOutput = true
		default:
			if strings.HasPrefix(arg, "-") {
				return fmt.Errorf("unknown flag: %s", arg)
			}
			if manifestPath != "" {
				return fmt.Errorf("usage: scenario-to-cloud preflight run <manifest.json>")
			}
			manifestPath = arg
		}
	}
	if manifestPath == "" {
		return fmt.Errorf("usage: scenario-to-cloud preflight run <manifest.json>")
	}
	manifest, err := internalmanifest.ReadJSONFile(manifestPath)
	if err != nil {
		return err
	}
	body, resp, err := client.Run(manifest)
	if err != nil {
		return err
	}
	if jsonOutput {
		cliutil.PrintJSON(body)
	} else {
		printPreflightReport(resp)
	}
	return preflightVerdict(resp)
}

// printPreflightReport renders the checks as three named groups. Warnings
// were previously invisible in a terminal: the command printed raw JSON, so
// an operator scanning output had nothing to read.
func printPreflightReport(resp Response) {
	failed, warned, passed := groupChecks(resp.Checks)

	fmt.Printf("Preflight: %d passed  |  %d warning  |  %d failed\n", len(passed), len(warned), len(failed))
	printCheckGroup("Failed", failed)
	printCheckGroup("Warnings", warned)

	for _, issue := range resp.Issues {
		fmt.Printf("  [%s] %s: %s\n", issue.Severity, issue.Path, issue.Message)
		if strings.TrimSpace(issue.Hint) != "" {
			fmt.Printf("      hint: %s\n", issue.Hint)
		}
	}
	if len(failed) == 0 && len(warned) == 0 {
		fmt.Println("Every check passed.")
	}
}

func printCheckGroup(label string, checks []Check) {
	if len(checks) == 0 {
		return
	}
	fmt.Printf("\n%s:\n", label)
	for _, check := range checks {
		title := strings.TrimSpace(check.Title)
		if title == "" {
			title = check.ID
		}
		fmt.Printf("  %s — %s\n", title, strings.TrimSpace(check.Details))
		if strings.TrimSpace(check.Hint) != "" {
			fmt.Printf("      hint: %s\n", check.Hint)
		}
	}
}

func groupChecks(checks []Check) (failed, warned, passed []Check) {
	for _, check := range checks {
		switch check.Status {
		case CheckFail:
			failed = append(failed, check)
		case CheckWarn:
			warned = append(warned, check)
		default:
			passed = append(passed, check)
		}
	}
	return failed, warned, passed
}

// preflightVerdict makes the exit code follow the report. A failing check
// used to exit 0, so a scripted deploy could not tell a clean target from a
// broken one. Warnings deliberately keep the exit code at 0.
func preflightVerdict(resp Response) error {
	failed, _, _ := groupChecks(resp.Checks)
	if len(failed) == 0 {
		return nil
	}
	names := make([]string, 0, len(failed))
	for _, check := range failed {
		names = append(names, check.ID)
	}
	return fmt.Errorf("preflight failed: %s", strings.Join(names, ", "))
}

func runRequirements(client *Client, args []string) error {
	jsonOutput := false
	for _, arg := range args {
		switch arg {
		case "-h", "--help":
			fmt.Println(`Usage: scenario-to-cloud preflight requirements [flags]

Show canonical VPS requirements used by preflight/runtime checks.

Flags:
  --json    Output raw JSON`)
			return nil
		case "--json":
			jsonOutput = true
		default:
			if strings.HasPrefix(arg, "-") {
				return fmt.Errorf("unknown flag: %s", arg)
			}
			return fmt.Errorf("usage: scenario-to-cloud preflight requirements")
		}
	}

	body, resp, err := client.Requirements()
	if err != nil {
		return err
	}
	if jsonOutput {
		cliutil.PrintJSON(body)
		return nil
	}

	fmt.Println("VPS Requirements")
	fmt.Println(strings.Repeat("-", 50))
	fmt.Printf("OS: %s %s (compatible: %s)\n",
		resp.VPS.OS.RequiredID,
		resp.VPS.OS.RecommendedVersion,
		strings.Join(resp.VPS.OS.CompatibleVersions, ", "),
	)
	fmt.Printf("RAM: min %s, recommended %s\n",
		sizefmt.FormatBytes(resp.VPS.Resources.MinRAMBytes),
		sizefmt.FormatBytes(resp.VPS.Resources.RecommendedRAMBytes),
	)
	fmt.Printf("Disk: min free %s\n", sizefmt.FormatBytes(resp.VPS.Resources.MinDiskFreeBytes))
	fmt.Printf("Inbound ports: %s\n", joinPorts(resp.VPS.Network.RequiredInboundPorts))
	fmt.Printf("Auth: %s (bootstrap: %s)\n",
		resp.VPS.Authentication.RequiredMethod,
		resp.VPS.Authentication.BootstrapFlow,
	)
	for _, w := range resp.Workloads {
		if w.GetOfferId() == "" {
			continue
		}
		fmt.Printf("\n%s from %s needs %d millicores and %d MiB for %d browser slot(s).\n", w.OfferId, w.Scenario, w.CpuMillis, w.MemoryMib, w.BrowserSlots)
		fmt.Printf("Review a selected rental with scenario-to-cloud preflight capacity %s <instance_id>\n", w.OfferId)
	}
	return nil
}

func runFixFirewall(client *Client, args []string) error {
	fs := flag.NewFlagSet("preflight fix-firewall", flag.ContinueOnError)
	targetFlags := registerPreflightTargetFlags(fs)
	var ports intListFlag
	fs.Var(&ports, "port", "Open specific port (repeatable; default 80,443)")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}

	target, err := targetFlags.resolve(client, fs.Args())
	if err != nil {
		return err
	}

	req := FixFirewallRequest{
		Host:  target.Host,
		Port:  target.Port,
		User:  target.User,
		Ports: ports.Values,
	}

	body, resp, err := client.FixFirewall(req)
	if err != nil {
		return err
	}

	if *jsonOutput {
		cliutil.PrintJSON(body)
		return nil
	}

	if resp.OK {
		fmt.Println("Firewall rules updated successfully.")
		fmt.Printf("Ports: %s\n", joinPorts(resp.Ports))
		if strings.TrimSpace(resp.Status) != "" {
			fmt.Printf("Status:\n%s\n", strings.TrimSpace(resp.Status))
		}
		return nil
	}

	fmt.Printf("Failed to update firewall: %s\n", resp.Message)
	return nil
}

func runFixProcesses(client *Client, args []string) error {
	fs := flag.NewFlagSet("preflight fix-processes", flag.ContinueOnError)
	targetFlags := registerPreflightTargetFlags(fs)
	scenarioID := fs.String("scenario-id", "", "Override scenario ID for targeted stop")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}

	target, err := targetFlags.resolve(client, fs.Args())
	if err != nil {
		return err
	}

	req := FixProcessesRequest{
		Host:       target.Host,
		Port:       target.Port,
		User:       target.User,
		Workdir:    target.Workdir,
		ScenarioID: target.ScenarioID,
	}
	if v := strings.TrimSpace(*scenarioID); v != "" {
		req.ScenarioID = v
	}

	body, resp, err := client.FixProcesses(req)
	if err != nil {
		return err
	}

	if *jsonOutput {
		cliutil.PrintJSON(body)
		return nil
	}

	if resp.OK {
		fmt.Printf("Process cleanup succeeded (%s).\n", resp.Action)
		if strings.TrimSpace(resp.Output) != "" {
			fmt.Printf("%s\n", strings.TrimSpace(resp.Output))
		}
		return nil
	}

	fmt.Printf("Process cleanup failed (%s): %s\n", resp.Action, resp.Message)
	if strings.TrimSpace(resp.Output) != "" {
		fmt.Printf("%s\n", strings.TrimSpace(resp.Output))
	}
	return nil
}

func joinPorts(ports []int) string {
	if len(ports) == 0 {
		return "-"
	}
	values := make([]string, 0, len(ports))
	for _, p := range ports {
		values = append(values, strconv.Itoa(p))
	}
	return strings.Join(values, ", ")
}

type intListFlag struct {
	Values []int
}

func (f *intListFlag) String() string {
	if len(f.Values) == 0 {
		return ""
	}
	parts := make([]string, 0, len(f.Values))
	for _, v := range f.Values {
		parts = append(parts, strconv.Itoa(v))
	}
	return strings.Join(parts, ",")
}

func (f *intListFlag) Set(value string) error {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return fmt.Errorf("invalid integer %q", value)
	}
	f.Values = append(f.Values, n)
	return nil
}

func runCapacity(client *Client, args []string) error {
	const usage = "scenario-to-cloud preflight capacity <offer_id> <instance_id> [--json]"
	fs := flag.NewFlagSet("preflight capacity", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Printf("Usage: %s\nReview one rental through the verified local desktop session. No purchase or deployment.\n", usage)
	}
	jsonOutput := cliutil.JSONFlag(fs)
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if fs.NArg() != 2 {
		return fmt.Errorf("usage: %s", usage)
	}
	for _, v := range fs.Args() {
		if v == "" || len(v) > 128 || strings.TrimSpace(v) != v || strings.ContainsAny(v, "/\\\n\r\t\x00") {
			return fmt.Errorf("usage: %s", usage)
		}
	}
	body, review, err := client.Capacity(fs.Arg(0), fs.Arg(1))
	if err != nil {
		return err
	}
	if *jsonOutput {
		cliutil.PrintJSON(body)
	} else {
		fmt.Printf("%s  %s\n%s\n", review.Workload.OfferId, review.State, review.NextAction)
		if review.AdmitBefore != "" {
			fmt.Printf("Stop admitting checks at %s. Lease ends at %s.\n", review.AdmitBefore, review.LeaseEndsAt)
		}
	}
	if review.State != "eligible_for_deployment_review" {
		return fmt.Errorf("capacity review blocked (%s)", review.State)
	}
	return nil
}
