package bundle

import (
	"context"
	"flag"
	"fmt"

	"scenario-to-cloud/cli/internal/sizefmt"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliutil"

	internalmanifest "scenario-to-cloud/cli/internal/manifest"
	"scenario-to-cloud/cli/internal/selector"
)

// Run executes bundle subcommands.
func Run(client *Client, args []string) error {
	if len(args) == 0 {
		return printUsage()
	}

	switch args[0] {
	case "build":
		return runBuild(client, args[1:])
	case "list":
		return runList(client, args[1:])
	case "stats":
		return runStats(client, args[1:])
	case "delete":
		return runDelete(client, args[1:])
	case "cleanup":
		return runCleanup(client, args[1:])
	case "vps-list":
		return runVPSList(client, args[1:])
	case "vps-gc":
		return runVPSGC(client, args[1:])
	case "help", "-h", "--help":
		return printUsage()
	default:
		return fmt.Errorf("unknown subcommand: %s\n\nRun 'scenario-to-cloud bundle help' for usage", args[0])
	}
}

const usageLine = "scenario-to-cloud bundle <command> [arguments]"

const usageText = `Usage: ` + usageLine + `

Commands:
  build <manifest.json>       Build a mini-Vrooli tarball for deployment
  list                        List standalone local archives
  stats                       Show bundle storage statistics
  delete <sha256>             Delete a bundle by SHA256
  cleanup                     Remove old standalone archives and retain releases
  vps-list <selector>         List bundles retained on the deployment's target
  vps-gc                      Garbage-collect VPS bundle cache by deployment selector

A bundle is built from this API host's working tree in place. Use
'scenario-to-cloud release build --source-revision <commit>' when the release
must record a clean, pinned revision.

Run 'scenario-to-cloud bundle <command> -h' for command-specific options.`

// UsageText returns the bundle group's command reference without the leading
// usage line, so the registry can print it under its own Usage line.
func UsageText() string {
	return strings.TrimLeft(strings.TrimPrefix(usageText, "Usage: "+usageLine+"\n"), "\n")
}

// UsageLine returns the bundle group's one-line usage.
func UsageLine() string { return usageLine }

func printUsage() error {
	fmt.Print(usageText)
	return nil
}

func runBuild(client *Client, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: scenario-to-cloud bundle build <manifest.json>")
	}
	manifest, err := internalmanifest.ReadJSONFile(args[0])
	if err != nil {
		return err
	}
	body, _, err := client.Build(manifest)
	if err != nil {
		return err
	}
	cliutil.PrintJSON(body)
	return nil
}

func runList(client *Client, args []string) error {
	jsonOutput := false

	for _, arg := range args {
		switch arg {
		case "-h", "--help":
			fmt.Println(`Usage: scenario-to-cloud bundle list [flags]

Flags:
  --json    Output raw JSON`)
			return nil
		case "--json":
			jsonOutput = true
		}
	}

	body, resp, err := client.List()
	if err != nil {
		return err
	}

	if jsonOutput {
		cliutil.PrintJSON(body)
		return nil
	}

	// Pretty print
	if len(resp.Bundles) == 0 {
		fmt.Println("No standalone bundles found. Use bundle stats for local releases.")
		return nil
	}

	fmt.Printf("Bundles: %d\n", len(resp.Bundles))
	fmt.Println(strings.Repeat("-", 100))
	fmt.Printf("%-20s %-12s %-15s %-10s %s\n", "SHA256", "SIZE", "SCENARIO", "FILE", "CREATED")

	for _, b := range resp.Bundles {
		sha := b.Sha256
		if len(sha) > 16 {
			sha = sha[:16] + "..."
		}
		fmt.Printf("%-20s %-12s %-15s %-10s %s\n", sha, sizefmt.FormatBytes(b.SizeBytes), truncate(b.ScenarioID, 15), truncate(b.Filename, 10), b.CreatedAt)
	}

	return nil
}

func runStats(client *Client, args []string) error {
	jsonOutput := false

	for _, arg := range args {
		switch arg {
		case "-h", "--help":
			fmt.Println(`Usage: scenario-to-cloud bundle stats [flags]

Flags:
  --json    Output raw JSON`)
			return nil
		case "--json":
			jsonOutput = true
		}
	}

	body, resp, err := client.Stats()
	if err != nil {
		return err
	}

	if jsonOutput {
		cliutil.PrintJSON(body)
		return nil
	}

	// Pretty print
	fmt.Println("Bundle Storage Statistics")
	fmt.Println(strings.Repeat("-", 40))
	fmt.Printf("Standalone bundles: %d (%s)\n", resp.Stats.TotalCount, sizefmt.FormatBytes(resp.Stats.TotalSizeBytes))
	printReleaseStats(resp.Stats.Releases)
	if resp.Stats.StoreSizeBytes > 0 {
		fmt.Printf("Local store: %s\n", sizefmt.FormatBytes(resp.Stats.StoreSizeBytes))
	}
	if resp.Stats.OldestCreatedAt != "" {
		fmt.Printf("Oldest Created:   %s\n", resp.Stats.OldestCreatedAt)
	}
	if resp.Stats.NewestCreatedAt != "" {
		fmt.Printf("Newest Created:   %s\n", resp.Stats.NewestCreatedAt)
	}
	if len(resp.Stats.ByScenario) > 0 {
		fmt.Printf("Scenarios:        %d\n", len(resp.Stats.ByScenario))
	}

	return nil
}

func printReleaseStats(stats ReleaseStorageStats) {
	if stats.Count == 0 && stats.SizeBytes == 0 {
		return
	}
	fmt.Printf("Retained local releases: %d (%s)\n", stats.Count, sizefmt.FormatBytes(stats.SizeBytes))
	fmt.Printf("Leases: %d active, %d expired, %d unknown\n", stats.ActiveLeases, stats.ExpiredLeases, stats.UnknownLeases)
	if stats.NextExpiry != "" {
		fmt.Printf("Next lease expiry: %s\n", stats.NextExpiry)
	}
	fmt.Println("Cleanup preserves release sets even after lease expiry.")
}

func runDelete(client *Client, args []string) error {
	var sha256 string
	jsonOutput := false

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-h", "--help":
			fmt.Println(`Usage: scenario-to-cloud bundle delete <sha256> [flags]

Flags:
  --json    Output raw JSON`)
			return nil
		case "--json":
			jsonOutput = true
		default:
			if !strings.HasPrefix(args[i], "-") && sha256 == "" {
				sha256 = args[i]
			}
		}
	}

	if sha256 == "" {
		return fmt.Errorf("usage: scenario-to-cloud bundle delete <sha256>")
	}

	body, resp, err := client.Delete(sha256)
	if err != nil {
		return err
	}

	if jsonOutput {
		cliutil.PrintJSON(body)
		return nil
	}

	if resp.OK {
		fmt.Printf("Deleted bundle (%s)\n", sizefmt.FormatBytes(resp.FreedBytes))
	} else if resp.Message != "" {
		fmt.Printf("Delete failed: %s\n", resp.Message)
	}

	return nil
}

func runCleanup(client *Client, args []string) error {
	req := CleanupRequest{KeepLatest: 3}
	jsonOutput := false

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-h", "--help":
			fmt.Println(`Usage: scenario-to-cloud bundle cleanup [flags]

Flags:
  --scenario <id>     Only clean standalone archives for one scenario
  --keep <n>          Keep N newest bundles (default: 3)
  --json              Output raw JSON`)
			return nil
		case "--scenario":
			i++
			if i >= len(args) || strings.TrimSpace(args[i]) == "" || strings.HasPrefix(strings.TrimSpace(args[i]), "-") {
				return fmt.Errorf("--scenario requires a scenario ID")
			}
			req.ScenarioID = strings.TrimSpace(args[i])
		case "--keep":
			i++
			if i >= len(args) {
				return fmt.Errorf("--keep requires a positive integer")
			}
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 {
				return fmt.Errorf("--keep requires a positive integer")
			}
			req.KeepLatest = n
		case "--json":
			jsonOutput = true
		default:
			return fmt.Errorf("unsupported bundle cleanup option %q, use bundle stats to inspect storage", args[i])
		}
	}

	body, resp, err := client.Cleanup(req)
	if err != nil {
		return err
	}

	if jsonOutput {
		cliutil.PrintJSON(body)
		return nil
	}

	if resp.OK {
		fmt.Printf("Deleted %d local bundle(s) (%s)\n", len(resp.LocalDeleted), sizefmt.FormatBytes(resp.LocalFreedBytes))
		printReleaseStats(resp.RetainedReleases)
		if len(resp.LocalDeleted) > 0 && len(resp.LocalDeleted) <= 10 {
			fmt.Println("Deleted:")
			for _, b := range resp.LocalDeleted {
				fmt.Printf("  %s\n", b.Filename)
			}
		}
	} else if resp.Message != "" {
		fmt.Printf("Cleanup failed: %s\n", resp.Message)
	}

	return nil
}

func runVPSList(client *Client, args []string) error {
	// Selector mode: scenario-to-cloud bundle vps-list <selector> [--json]
	fs := flag.NewFlagSet("bundle vps-list", flag.ContinueOnError)
	selFlags := selector.Register(fs)
	jsonOutput := fs.Bool("json", false, "Output raw JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	sel, err := selFlags.Selector(fs.Args())
	if err != nil {
		return err
	}
	deploymentID, err := selector.ResolveID(context.Background(), client.Deployments, sel)
	if err != nil {
		return err
	}

	body, resp, err := client.DeploymentVPSList(deploymentID)
	if err != nil {
		return err
	}
	if *jsonOutput {
		cliutil.PrintJSON(body)
		return nil
	}

	fmt.Printf("VPS Bundles (deployment: %s)\n", deploymentID)
	fmt.Println(strings.Repeat("-", 100))
	if len(resp.Bundles) == 0 {
		fmt.Println("No bundles found on VPS.")
		return nil
	}
	fmt.Printf("%-20s %-25s %-12s %s\n", "SHA256", "SCENARIO", "SIZE", "MODIFIED")
	for _, b := range resp.Bundles {
		sha := b.Sha256
		if len(sha) > 16 {
			sha = sha[:16] + "..."
		}
		fmt.Printf("%-20s %-25s %-12s %s\n", sha, truncate(b.ScenarioID, 25), sizefmt.FormatBytes(b.SizeBytes), b.ModTime)
	}
	fmt.Printf("\nTotal: %s\n", sizefmt.FormatBytes(resp.TotalSizeBytes))
	return nil
}

func runVPSGC(client *Client, args []string) error {
	fs := flag.NewFlagSet("bundle vps-gc", flag.ContinueOnError)
	selFlags := selector.Register(fs)
	keep := fs.Int("keep", 2, "Keep N newest bundles per scenario (default: 2)")
	dryRun := fs.Bool("dry-run", false, "Report plan only; do not delete")
	jsonOutput := fs.Bool("json", false, "Output raw JSON")

	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}

	sel, err := selFlags.Selector(fs.Args())
	if err != nil {
		return err
	}
	ref, err := selector.Resolve(context.Background(), client.Deployments, sel)
	if err != nil {
		return err
	}

	body, resp, err := client.DeploymentVPSGC(ref.GetId(), VPSBundleGCRequest{
		ScenarioID: ref.GetScenarioId(),
		KeepLatest: *keep,
		DryRun:     *dryRun,
	})
	if err != nil {
		return err
	}

	if *jsonOutput {
		cliutil.PrintJSON(body)
		return nil
	}

	action := "Deleted"
	if resp.DryRun {
		action = "Would delete"
	}
	if !resp.OK {
		return fmt.Errorf("vps-gc failed: %s", resp.Error)
	}

	fmt.Printf("%s %d bundle(s) (%s)\n", action, resp.DeletedCount, sizefmt.FormatBytes(resp.DeletedBytes))
	if resp.DeletedCount > 0 && resp.DeletedCount <= 10 {
		fmt.Println("Deleted:")
		for _, b := range resp.Deleted {
			fmt.Printf("  %s\n", b.Filename)
		}
	}
	return nil
}

// truncate shortens a string to maxLen characters.
func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}
