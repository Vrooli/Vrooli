package projectcli

import (
	"fmt"
	"io"
	"strings"

	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/control"
	"github.com/vrooli/vrooli/internal/onboardinghandoff"
	"github.com/vrooli/vrooli/internal/project"
	projectsetup "github.com/vrooli/vrooli/internal/setup"
)

func parseLifecycleOptions(command string, args []string, helpText string) (projectsetup.Options, error) {
	schema := lifecycleOptionsSchema()
	if command == "develop" {
		schema = developOptionsSchema()
	}
	return parseLifecycleOptionsWithSchema(command, args, helpText, schema)
}

func parseLifecycleOptionsWithSchema(command string, args []string, helpText string, schema commandtree.ArgSchema) (projectsetup.Options, error) {
	parsed, err := commandtree.ParseArgs(command, helpText, schema, args)
	if err != nil {
		return projectsetup.Options{}, err
	}
	opts := projectsetup.Options{DryRun: parsed.HasFlag("--dry-run")}
	opts.BootstrapOnly = parsed.HasFlag("--bootstrap-only")
	opts.RestartAPI = command == "develop" && parsed.HasFlag("--restart-api")
	opts.CredentialPassphraseStdin = parsed.HasFlag("--credential-passphrase-stdin")
	if value := strings.ToLower(strings.TrimSpace(parsed.FlagValue("--sudo-mode"))); value != "" {
		switch value {
		case "ask", "skip", "error":
			opts.SudoMode = value
		default:
			return projectsetup.Options{}, fmt.Errorf("invalid value for --sudo-mode: %s", value)
		}
	}
	if value := strings.TrimSpace(parsed.FlagValue("--profile")); value != "" {
		profile, profileErr := projectsetup.ResolveProfile(value)
		if profileErr != nil {
			return projectsetup.Options{}, profileErr
		}
		opts.Profile = profile.Name
	}
	if value := strings.ToLower(strings.TrimSpace(parsed.FlagValue("--environment"))); value != "" {
		if !projectsetup.ValidEnvironment(value) {
			return projectsetup.Options{}, fmt.Errorf("invalid value for --environment: %s", value)
		}
		opts.Environment = value
	}
	if value := strings.ToLower(strings.TrimSpace(parsed.FlagValue("--resources"))); value != "" {
		opts.Resources = value
	}
	if value := strings.ToLower(strings.TrimSpace(parsed.FlagValue("--scenarios"))); value != "" {
		opts.Scenarios = value
	}
	if value := strings.ToLower(strings.TrimSpace(parsed.FlagValue("--yes"))); value != "" {
		opts.Yes = value
	}
	if value := strings.TrimSpace(parsed.FlagValue("--result-file")); value != "" {
		opts.ResultPath = value
	}
	if value := strings.TrimSpace(parsed.FlagValue("--onboarding")); value != "" {
		mode, modeErr := onboardinghandoff.ParseMode(value)
		if modeErr != nil {
			return projectsetup.Options{}, modeErr
		}
		opts.Onboarding = mode
	}
	if value := strings.TrimSpace(parsed.FlagValue("--selection-b64")); value != "" {
		opts.SelectionB64 = value
	}
	if parsed.HasFlag("--include-optional") {
		opts.IncludeOptional = true
	}
	if parsed.HasFlag("--maintenance-window") {
		opts.MaintenanceWindow = true
	}
	return opts, nil
}

const CleanupHelpText = "vrooli cleanup - Clean up orphaned processes, stale registry claims, and template validation workspaces\n\nUsage:\n  vrooli cleanup orphans [--dry-run]                  Kill orphaned Vrooli processes\n  vrooli cleanup locks                                Expire stale registry leases/claims\n  vrooli cleanup template-validation [options]        Clean marker-backed deep template validation workspaces\n\nOptions:\n  --dry-run                 Preview cleanup without deleting files\n  --older-than <duration>   For `template-validation`: clean broad matches older than this Go duration (default 24h)\n  --include-retained        For `template-validation`: include retained debugging runs in broad cleanup\n  --run <run-id>            For `template-validation`: clean one explicit run id\n  --help, -h                Show this help message\n\nExamples:\n  vrooli cleanup orphans --dry-run                    # Preview which Vrooli processes would be killed\n  vrooli cleanup orphans                              # Kill orphaned Vrooli processes (SIGTERM, then SIGKILL)\n  vrooli cleanup locks                                # Expire stale registry leases and claims\n  vrooli cleanup template-validation --dry-run        # Preview stale template validation workspaces\n  vrooli cleanup template-validation --older-than 24h # Clean stale non-retained validation workspaces\n"

func statusArgSchema() commandtree.ArgSchema {
	return commandtree.ArgSchema{
		Options: []commandtree.OptionArg{
			commandtree.JSONOption(),
			{Name: "--resources", Description: "Show only resources"},
			{Name: "--scenarios", Description: "Show only scenarios"},
			{Name: "--live", Description: "Ask every resource now instead of reading the last known states. Slow"},
		},
	}
}

func stopArgSchema() commandtree.ArgSchema {
	return commandtree.ArgSchema{
		Positionals: []commandtree.PositionalArg{{Name: "target", Repeatable: true}},
		Options:     []commandtree.OptionArg{commandtree.JSONOption()},
	}
}

func diagnosePortArgSchema() commandtree.ArgSchema {
	return commandtree.ArgSchema{
		Positionals: []commandtree.PositionalArg{
			{Name: "port", Required: true},
			{Name: "scenario"},
		},
		Options: []commandtree.OptionArg{commandtree.JSONOption(), {Name: "--repair-file-permissions", Description: "Repair bounded runtime-home ownership mismatches after explicit opt-in"}},
	}
}

// setupSelectionOptions are the selectors shared by setup apply, status, and
// explain. Keeping one declaration prevents an inspection surface from
// silently accepting a narrower profile selector than the flow it explains.
func setupSelectionOptions() []commandtree.OptionArg {
	return []commandtree.OptionArg{
		{Name: "--profile", ValueName: "name", Description: projectsetup.ProfileFlagDescription()},
		{Name: "--environment", Aliases: []string{"--env"}, ValueName: "name", Description: "Environment profile (development|production|minimal)"},
		{Name: "--resources", ValueName: "value", Description: "Resource selection (enabled|none|comma,list)"},
		{Name: "--scenarios", ValueName: "value", Description: "Scenario selection (none|all|comma,list)"},
		{Name: "--include-optional", Description: "Apply optional safeguards too (default: skip optional items)"},
	}
}

func lifecycleOptionsSchema() commandtree.ArgSchema {
	options := []commandtree.OptionArg{
		{Name: "--dry-run", Description: "Preview actions without mutating the host"},
		{Name: "--bootstrap-only", Description: "Apply only host requirements needed to build a native CLI; internal bootstrap use"},
		{Name: "--credential-passphrase-stdin", Description: "Read the credential-store passphrase from standard input; internal automation use"},
		{Name: "--sudo-mode", ValueName: "mode", Description: "Sudo policy (ask|skip|error)"},
		{Name: "--maintenance-window", Description: "Acknowledge graphical/remote-session interruption risk"},
	}
	options = append(options, setupSelectionOptions()...)
	options = append(options,
		commandtree.OptionArg{Name: "--yes", Aliases: []string{"-y"}, ValueName: "value", Description: "Confirmation policy forwarded to setup steps"},
		commandtree.OptionArg{Name: "--result-file", ValueName: "path", Description: "Write the versioned terminal setup result JSON to path"},
		commandtree.OptionArg{Name: "--onboarding", ValueName: "mode", Description: "Configuration handoff (auto|browser|cli|url|none)"},
		commandtree.OptionArg{Name: "--selection-b64", ValueName: "payload", Description: "argv-safe setup/v1 Selection payload from the owner"},
	)
	return commandtree.ArgSchema{Options: options}
}

func developOptionsSchema() commandtree.ArgSchema {
	schema := lifecycleOptionsSchema()
	schema.Options = append(schema.Options, commandtree.OptionArg{Name: "--restart-api", Description: "Restart only the managed project API after rebuilding it; scenarios and resources remain running"})
	return schema
}

func StatusHelpText() string {
	return commandtree.HelpText("", "vrooli status", "Show system health and status overview.", commandtree.Help{}, statusArgSchema())
}

func DoctorHelpText() string {
	return commandtree.HelpText("", "vrooli doctor", "Run environment and tool diagnostics.", commandtree.Help{}, commandtree.ArgSchema{
		Options: []commandtree.OptionArg{commandtree.JSONOption()},
	})
}

func StopHelpText() string {
	return commandtree.HelpText("", "vrooli stop", "Stop all or specific components.", commandtree.Help{}, stopArgSchema())
}

func OrphansHelpText() string {
	return commandtree.HelpText("", "vrooli orphans", "Inspect or clean orphaned Vrooli processes.", commandtree.Help{}, commandtree.ArgSchema{
		Positionals: []commandtree.PositionalArg{{Name: "action"}},
		Options: []commandtree.OptionArg{
			commandtree.JSONOption(),
			{Name: "--dry-run", Description: "With `kill`: list the processes that would be terminated without actually sending signals"},
		},
	})
}

func LocksHelpText() string {
	return commandtree.HelpText("", "vrooli locks", "Inspect runtime registry port claims.", commandtree.Help{}, commandtree.ArgSchema{
		Positionals: []commandtree.PositionalArg{{Name: "action"}},
		Options: []commandtree.OptionArg{
			commandtree.JSONOption(),
			{Name: "--all", Description: "Include expired claims in the table (JSON always includes them)"},
		},
	})
}

func DiagnosePortHelpText() string {
	return commandtree.HelpText("", "vrooli diagnose-port", "Diagnose port conflicts using registry claims, listener evidence, and legacy artifact hints.", commandtree.Help{}, diagnosePortArgSchema())
}

func BuildHelpText() string {
	return commandtree.HelpText("", "vrooli build", "Build the project-level Go binaries into .vrooli/build.", commandtree.Help{}, commandtree.ArgSchema{})
}

func SetupHelpText() string {
	notes := []string{
		"Subcommands:",
		"  vrooli setup status            Inspect host requirements without applying changes",
		"  vrooli setup profiles          List canonical setup profiles (--json for machine output)",
		"  vrooli setup account --profile <name>  Verify the live source checkout and required account tools only",
		"  vrooli setup explain <name>    Show full reasons / notes / declarer for one requirement under the selected profile",
		"  vrooli setup broker            Install/upgrade only the broker and its saved policy",
		"  vrooli setup scenario <name>   Apply only one scenario's declared host requirements",
		"",
		"Privilege & opt-in flags:",
		"  By default setup skips host changes that require privilege.",
		"  --sudo-mode=ask enables supported platform elevation. Linux uses a lazy",
		"    typed session for selected package/repository installs, broker setup,",
		"    onboarding grant, and fixed AppArmor profiles; other safeguards may",
		"    still run separate sudo commands, so one password prompt is not assured.",
		"    macOS retains per-operation sudo; Windows requires Administrator",
		"    PowerShell. Already-elevated setup runs host changes directly.",
		"  --include-optional applies optional safeguards too. By default optional items",
		"    are listed but not installed (visible in the 'Optional' group).",
		"  --maintenance-window acknowledges graphical/remote-session interruption risk",
		"    for safeguards whose apply operation may interrupt the active session.",
		"  --onboarding=auto|browser|cli|url|none selects the configuration handoff; cli is the first day in the terminal.",
		"    `auto` opens a browser only when the invoking session can show one;",
		"    otherwise it prints the URL and an exact resume command.",
		"",
	}
	notes = append(notes, projectsetup.ProfileHelpLines()...)
	notes = append(notes, "", "Pass --verbose (global) to switch the apply / status output to the detailed per-item block format.")
	return commandtree.HelpText("", "vrooli setup", "Initialize the development environment.", commandtree.Help{
		Notes: notes,
	}, lifecycleOptionsSchema())
}

func DevelopHelpText() string {
	return commandtree.HelpText("", "vrooli develop", "Start development servers with optional auto-setup.", commandtree.Help{}, developOptionsSchema())
}

func ProjectPhaseHelpText(phase string) string {
	return commandtree.HelpText("", "vrooli "+phase, fmt.Sprintf("Run the %s lifecycle when defined.", phase), commandtree.Help{}, commandtree.ArgSchema{})
}

func LifecycleHelpText() string {
	return commandtree.HelpText("", "vrooli lifecycle", "Internal lifecycle command plumbing.", commandtree.Help{
		Usage: "vrooli lifecycle protect -- <command> [args...]",
	}, commandtree.ArgSchema{})
}

func LifecycleProtectHelpText() string {
	return commandtree.HelpText("", "vrooli lifecycle protect", "Run a command under lifecycle protection.", commandtree.Help{
		Usage: "vrooli lifecycle protect -- <command> [args...]",
	}, commandtree.ArgSchema{})
}

func LifecycleProtectErrorMessage() string {
	return "This UI must be run through the Vrooli lifecycle system.\n\nInstead, use:\n   vrooli scenario start <scenario-name>\n\nThe lifecycle system provides environment variables, port allocation,\nand dependency management automatically. Direct execution is not supported.\n"
}

func RenderStatusResponse(w io.Writer, format cliout.Format, resp StatusResponse) error {
	return RenderStatusReport(w, format, resp)
}

func RenderDoctorResponse(w io.Writer, format cliout.Format, resp project.DoctorReport) error {
	return RenderDoctorReport(w, format, resp)
}

func RenderStopResponse(w io.Writer, format cliout.Format, report control.StopReport) error {
	return RenderStopReport(w, format, report)
}

func RenderOrphansHelp(w io.Writer)   { commandtree.WriteHelp(w, OrphansHelpText()) }
func RenderLocksHelp(w io.Writer)     { commandtree.WriteHelp(w, LocksHelpText()) }
func RenderCleanupHelp(w io.Writer)   { commandtree.WriteHelp(w, CleanupHelpText) }
func RenderBuildHelp(w io.Writer)     { commandtree.WriteHelp(w, BuildHelpText()) }
func RenderSetupHelp(w io.Writer)     { commandtree.WriteHelp(w, SetupHelpText()) }
func RenderDevelopHelp(w io.Writer)   { commandtree.WriteHelp(w, DevelopHelpText()) }
func RenderLifecycleHelp(w io.Writer) { commandtree.WriteHelp(w, LifecycleHelpText()) }
func RenderLifecycleProtectHelp(w io.Writer) {
	commandtree.WriteHelp(w, LifecycleProtectHelpText())
}

func RenderProjectPhaseHelp(w io.Writer, phase string) {
	commandtree.WriteHelp(w, ProjectPhaseHelpText(phase))
}
