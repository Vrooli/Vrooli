package bundles

import (
	"deployment-manager/cli/internal/documents"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"deployment-manager/cli/cmdutil"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

// ExportResponse is the response from the export endpoint.
type ExportResponse struct {
	Status      string          `json:"status"`
	Schema      string          `json:"schema"`
	Scenario    string          `json:"scenario"`
	Tier        string          `json:"tier"`
	Manifest    json.RawMessage `json:"manifest"`
	Checksum    string          `json:"checksum"`
	GeneratedAt string          `json:"generated_at"`
}

// Commands provides bundle-related CLI commands.
type Commands struct {
	api *cliutil.APIClient
}

// New creates a new bundle commands instance.
func New(api *cliutil.APIClient) *Commands {
	return &Commands{api: api}
}

// Run dispatches to the appropriate bundle subcommand.
func (c *Commands) Run(args []string) error {
	if len(args) == 0 {
		return c.printHelp()
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "export":
		return c.Export(rest)
	case "help", "-h", "--help":
		return c.printHelp()
	default:
		return fmt.Errorf("unknown bundle subcommand: %s\n\nRun 'deployment-manager bundle help' for usage", sub)
	}
}

func (c *Commands) printHelp() error {
	help := `Bundle Commands - Generate and validate desktop bundle manifests

Usage:
  deployment-manager bundle <command> [arguments]

Commands:
  export      Export a validated bundle manifest with checksum

Examples:
  # Export a validated bundle manifest to a file
  deployment-manager bundle export picker-wheel --output bundle.json

  # Export with profile (inherits swaps, secrets, signing config)
  deployment-manager bundle export picker-wheel --profile my-desktop-profile --output bundle.json

Run 'deployment-manager bundle <command> --help' for command-specific help.
`
	fmt.Print(help)
	return nil
}

// Export generates a validated bundle manifest with checksum.
func (c *Commands) Export(args []string) error {
	fs := flag.NewFlagSet("bundle export", flag.ContinueOnError)
	tier := fs.String("tier", "desktop", "target tier (desktop)")
	profileID := fs.String("profile", "", "profile ID to inherit swaps, secrets, and signing config from")
	includeSecrets := fs.Bool("include-secrets", true, "include secret configuration in manifest")
	format := fs.String("format", "", "output format (json)")
	output := fs.String("output", "", "write manifest to file (recommended)")
	manifestOnly := fs.Bool("manifest-only", false, "output only the manifest without metadata")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, `Export a validated bundle manifest with checksum.

This command generates a complete, validated bundle manifest suitable for
packaging into a desktop application. The output includes:
  - The full manifest (bundle.json content)
  - SHA256 checksum for integrity verification
  - Generation timestamp
  - Schema version

When --profile is specified, the manifest inherits:
  - Dependency swaps configured in the profile
  - Code signing configuration
  - Environment settings

Usage:
  deployment-manager bundle export <scenario> [flags]

Arguments:
  scenario    Name of the scenario to export

Flags:
`)
		fs.PrintDefaults()
		fmt.Fprintf(os.Stderr, `
Examples:
  # Export to file (recommended for bundled apps)
  deployment-manager bundle export picker-wheel --output bundle.json

  # Export with profile (inherits swaps and signing config)
  deployment-manager bundle export picker-wheel --profile my-desktop-profile --output bundle.json

  # Export manifest only (for piping to other tools)
  deployment-manager bundle export picker-wheel --manifest-only > bundle.json

  # Export with full metadata to stdout
  deployment-manager bundle export picker-wheel
`)
	}

	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	remaining := fs.Args()
	if len(remaining) == 0 {
		fs.Usage()
		return errors.New("scenario name is required")
	}
	scenario := remaining[0]

	tierValue := normalizeTier(*tier)

	payload := map[string]interface{}{
		"scenario":        scenario,
		"tier":            tierValue,
		"include_secrets": *includeSecrets,
	}
	if *profileID != "" {
		payload["profile_id"] = *profileID
	}

	body, err := c.api.Request("POST", "/api/v1/bundles/export", nil, payload)
	if err != nil {
		return fmt.Errorf("failed to export bundle: %w", err)
	}

	var resp ExportResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}

	// Pretty-print the manifest
	var manifest interface{}
	if err := json.Unmarshal(resp.Manifest, &manifest); err != nil {
		return fmt.Errorf("failed to parse manifest: %w", err)
	}
	prettyManifest, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to format manifest: %w", err)
	}

	// Write to file if specified
	if *output != "" {
		if err := documents.Write(*output, prettyManifest); err != nil {
			return fmt.Errorf("failed to write file: %w", err)
		}
		return cliapp.RenderMutationReport(os.Stdout, cliapp.MutationReport{
			Result: []string{
				fmt.Sprintf("Bundle manifest exported to %s", *output),
			},
			Changes: []string{
				fmt.Sprintf("Scenario: %s", resp.Scenario),
				fmt.Sprintf("Tier: %s", resp.Tier),
				fmt.Sprintf("Schema: %s", resp.Schema),
				fmt.Sprintf("Checksum: %s", resp.Checksum),
				fmt.Sprintf("Generated: %s", resp.GeneratedAt),
			},
		})
	}

	// Output manifest only (for piping)
	if *manifestOnly {
		fmt.Println(string(prettyManifest))
		return nil
	}

	// Output full response
	cmdutil.PrintByFormat(*format, body)
	return nil
}

// normalizeTier converts user-friendly tier names to API format.
func normalizeTier(tier string) string {
	tier = strings.ToLower(strings.TrimSpace(tier))
	switch tier {
	case "desktop", "2", "tier-2", "tier2":
		return "tier-2-desktop"
	case "mobile", "3", "tier-3", "tier3":
		return "tier-3-mobile"
	case "saas", "cloud", "4", "tier-4", "tier4":
		return "tier-4-saas"
	case "enterprise", "5", "tier-5", "tier5":
		return "tier-5-enterprise"
	default:
		// If already in correct format, return as-is
		if strings.HasPrefix(tier, "tier-") {
			return tier
		}
		return "tier-2-desktop"
	}
}
