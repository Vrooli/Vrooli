package projectcli

import (
	"fmt"
	"strconv"
	"strings"

	projectapp "github.com/vrooli/vrooli/internal/app/project"
	"github.com/vrooli/vrooli/internal/cli/clipolicy"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
	projectsetup "github.com/vrooli/vrooli/internal/setup"
	"github.com/vrooli/vrooli/internal/vroolierr"
)

const projectLifecycleExplain = "explain"

const (
	lifecycleHelp   = "--help"
	lifecycleStatus = "status"
)

func HelpOnlyWithoutRoot(args []string) bool {
	return len(args) == 0 || commandtree.WantsHelp(args)
}

type NoArgsRequest struct{}

type DoctorRequest struct {
	RepairFilePermissions bool
}

type StatusRequest = projectapp.StatusRequest

type StopRequest = projectapp.StopRequest

type OrphansRequest = projectapp.OrphansRequest

type LocksRequest = projectapp.LocksRequest

type DiagnosePortRequest = projectapp.DiagnosePortRequest

type CleanupRequest struct {
	Target string
	Args   []string
}

type TemplateValidationCleanupRequest = projectapp.TemplateValidationCleanupRequest

type LifecycleRequest struct {
	Subcommand string
	Args       []string
}

type ProjectPhaseRequest struct {
	Args []string
}

func ParseStatusRequest(args []string) (StatusRequest, error) {
	parsed, err := commandtree.ParseArgs(lifecycleStatus, StatusHelpText(), statusArgSchema(), args)
	if err != nil {
		return StatusRequest{}, err
	}
	req := StatusRequest{
		ResourcesOnly: parsed.HasFlag("--resources"),
		ScenariosOnly: parsed.HasFlag("--scenarios"),
		Live:          parsed.HasFlag("--live"),
	}
	if req.ResourcesOnly && req.ScenariosOnly {
		return StatusRequest{}, clipolicy.UsageErrorf(lifecycleStatus, "status accepts only one of --resources or --scenarios")
	}
	return req, nil
}

func ParseDoctorRequest(args []string) (DoctorRequest, error) {
	parsed, err := commandtree.ParseArgs("doctor", DoctorHelpText(), commandtree.ArgSchema{Options: []commandtree.OptionArg{
		{Name: "--repair-file-permissions", Description: "Repair bounded runtime-home ownership mismatches after explicit opt-in"},
	}}, args)
	if err != nil {
		return DoctorRequest{}, err
	}
	return DoctorRequest{RepairFilePermissions: parsed.HasFlag("--repair-file-permissions")}, nil
}

func ParseStopRequest(args []string) (StopRequest, error) {
	parsed, err := commandtree.ParseArgs("stop", StopHelpText(), stopArgSchema(), args)
	if err != nil {
		return StopRequest{}, err
	}
	return StopRequest{Targets: append([]string(nil), parsed.Positionals...)}, nil
}

func ParseOrphansRequest(args []string) (OrphansRequest, error) {
	parsed, err := commandtree.ParseArgs("orphans", OrphansHelpText(), commandtree.ArgSchema{
		Positionals: []commandtree.PositionalArg{{Name: "action"}},
		Options: []commandtree.OptionArg{
			{Name: "--dry-run", Description: "With `kill`: list processes that would be terminated without sending signals"},
		},
	}, args)
	if err != nil {
		return OrphansRequest{}, err
	}
	req := OrphansRequest{DryRun: parsed.HasFlag("--dry-run")}
	if len(parsed.Positionals) == 1 {
		switch parsed.Positionals[0] {
		case "kill":
			req.Kill = true
		case lifecycleHelp:
			return OrphansRequest{}, clipolicy.CommandHelpOnly(OrphansHelpText())
		default:
			return OrphansRequest{}, clipolicy.UnknownOptionError("orphans", parsed.Positionals[0])
		}
	}
	if req.DryRun && !req.Kill {
		return OrphansRequest{}, clipolicy.UsageErrorf("orphans", "--dry-run is only meaningful with `kill`")
	}
	return req, nil
}

func ParseLocksRequest(args []string) (LocksRequest, error) {
	parsed, err := commandtree.ParseArgs("locks", LocksHelpText(), commandtree.ArgSchema{
		Positionals: []commandtree.PositionalArg{{Name: "action"}},
		Options: []commandtree.OptionArg{
			{Name: "--all", Description: "Include expired claims in the table (JSON always includes them)"},
		},
	}, args)
	if err != nil {
		return LocksRequest{}, err
	}
	req := LocksRequest{ShowAll: parsed.HasFlag("--all")}
	if len(parsed.Positionals) == 1 {
		switch parsed.Positionals[0] {
		case "clean":
			req.Clean = true
			if req.ShowAll {
				return LocksRequest{}, clipolicy.UsageErrorf("locks", "--all is only meaningful when listing claims, not with `clean`")
			}
		case lifecycleHelp:
			return LocksRequest{}, clipolicy.CommandHelpOnly(LocksHelpText())
		default:
			return LocksRequest{}, clipolicy.UnknownOptionError("locks", parsed.Positionals[0])
		}
	}
	return req, nil
}

func ParseDiagnosePortRequest(args []string) (DiagnosePortRequest, error) {
	parsed, err := commandtree.ParseArgs("diagnose-port", DiagnosePortHelpText(), diagnosePortArgSchema(), args)
	if err != nil {
		return DiagnosePortRequest{}, err
	}
	port, err := strconv.Atoi(strings.TrimSpace(parsed.Positionals[0]))
	if err != nil || port < 1 || port > 65535 {
		return DiagnosePortRequest{}, clipolicy.UsageErrorf("diagnose-port", "invalid port %q: must be an integer in [1, 65535]", parsed.Positionals[0])
	}
	req := DiagnosePortRequest{Port: port}
	if len(parsed.Positionals) > 1 {
		req.ScenarioName = parsed.Positionals[1]
	}
	return req, nil
}

func ParseCleanupRequest(args []string) (CleanupRequest, error) {
	parsed, err := commandtree.ParseArgs("cleanup", CleanupHelpText, commandtree.ArgSchema{
		Positionals: []commandtree.PositionalArg{
			{Name: "target", Required: true},
			{Name: "argument", Repeatable: true},
		},
		Options: []commandtree.OptionArg{
			{Name: "--dry-run", Description: "For `orphans`: list the processes that would be killed without sending signals"},
			{Name: "--older-than", ValueName: "duration", Description: "For `template-validation`: clean broad matches older than this Go duration"},
			{Name: "--include-retained", Description: "For `template-validation`: allow broad cleanup to remove retained debugging runs"},
			{Name: "--run", ValueName: "run-id", Description: "For `template-validation`: clean one explicit run id"},
		},
	}, args)
	if err != nil {
		return CleanupRequest{}, err
	}
	target := strings.TrimSpace(parsed.Positionals[0])
	forwarded := append([]string(nil), parsed.Positionals[1:]...)
	if parsed.HasFlag("--dry-run") {
		forwarded = append(forwarded, "--dry-run")
	}
	if value := strings.TrimSpace(parsed.FlagValue("--older-than")); value != "" {
		forwarded = append(forwarded, "--older-than", value)
	}
	if parsed.HasFlag("--include-retained") {
		forwarded = append(forwarded, "--include-retained")
	}
	if value := strings.TrimSpace(parsed.FlagValue("--run")); value != "" {
		forwarded = append(forwarded, "--run", value)
	}
	switch target {
	case lifecycleHelp:
		return CleanupRequest{}, clipolicy.CommandHelpOnly(CleanupHelpText)
	case "orphans", "locks", "template-validation":
		return CleanupRequest{Target: target, Args: forwarded}, nil
	default:
		return CleanupRequest{}, &vroolierr.Error{
			Err:         fmt.Errorf("unknown cleanup target: %s", target),
			Category:    clipolicy.ErrorCategoryUsage,
			Hint:        clipolicy.UsageHint("cleanup"),
			Suggestions: []string{"orphans", "locks", "template-validation"},
		}
	}
}

func ParseTemplateValidationCleanupRequest(args []string) (TemplateValidationCleanupRequest, error) {
	parsed, err := commandtree.ParseArgs("cleanup template-validation", CleanupHelpText, commandtree.ArgSchema{
		Options: []commandtree.OptionArg{
			{Name: "--dry-run", Description: "Preview cleanup without deleting files"},
			{Name: "--older-than", ValueName: "duration", Description: "Clean broad matches older than this Go duration; defaults to 24h"},
			{Name: "--include-retained", Description: "Allow broad cleanup to remove retained debugging runs"},
			{Name: "--run", ValueName: "run-id", Description: "Clean one explicit run id regardless of age or retained status"},
		},
	}, args)
	if err != nil {
		return TemplateValidationCleanupRequest{}, err
	}
	return TemplateValidationCleanupRequest{
		DryRun:          parsed.HasFlag("--dry-run"),
		OlderThan:       strings.TrimSpace(parsed.FlagValue("--older-than")),
		IncludeRetained: parsed.HasFlag("--include-retained"),
		RunID:           strings.TrimSpace(parsed.FlagValue("--run")),
	}, nil
}

func ParseSetupOptions(args []string) (projectsetup.Options, error) {
	if sub, rest, ok := extractSetupSubcommand(args); ok {
		switch sub {
		case lifecycleStatus:
			parsed, err := commandtree.ParseArgs("setup status", SetupStatusHelpText(), setupStatusArgSchema(), rest)
			if err != nil {
				return projectsetup.Options{}, err
			}
			opts, err := parseLifecycleOptions("setup status", withoutOption(rest, "--phase"), SetupStatusHelpText())
			if err != nil {
				return projectsetup.Options{}, err
			}
			opts.Subcommand = lifecycleStatus
			opts.Phase = strings.ToLower(strings.TrimSpace(parsed.FlagValue("--phase")))
			return opts, nil
		case projectLifecycleExplain:
			parsed, err := commandtree.ParseArgs("setup explain", SetupExplainHelpText(), setupExplainArgSchema(), rest)
			if err != nil {
				return projectsetup.Options{}, err
			}
			if len(parsed.Positionals) != 1 {
				return projectsetup.Options{}, clipolicy.UsageErrorf("setup explain", "setup explain requires exactly one requirement name")
			}
			opts, err := parseLifecycleOptionsWithSchema("setup explain", rest, SetupExplainHelpText(), setupExplainArgSchema())
			if err != nil {
				return projectsetup.Options{}, err
			}
			opts.Subcommand = "explain"
			opts.ExplainName = strings.TrimSpace(parsed.Positionals[0])
			opts.Verbose = parsed.HasFlag("--verbose")
			return opts, nil
		case "profiles":
			parsed, err := commandtree.ParseArgs("setup profiles", SetupProfilesHelpText(), setupProfilesArgSchema(), rest)
			if err != nil {
				return projectsetup.Options{}, err
			}
			return projectsetup.Options{Subcommand: "profiles", JSON: parsed.HasFlag("--json")}, nil
		case "broker":
			parsed, err := commandtree.ParseArgs("setup broker", SetupBrokerHelpText(), setupBrokerArgSchema(), rest)
			if err != nil {
				return projectsetup.Options{}, err
			}
			mode := parsed.FlagValue("--sudo-mode")
			if mode != "" && mode != "ask" && mode != "skip" && mode != "error" {
				return projectsetup.Options{}, clipolicy.UsageErrorf("setup broker", "invalid --sudo-mode %q", mode)
			}
			return projectsetup.Options{Subcommand: "broker", DryRun: parsed.HasFlag("--dry-run"), SudoMode: mode, JSON: parsed.HasFlag("--json")}, nil
		case "scenario":
			parsed, err := commandtree.ParseArgs("setup scenario", SetupScenarioHelpText(), setupScenarioArgSchema(), rest)
			if err != nil {
				return projectsetup.Options{}, err
			}
			if len(parsed.Positionals) != 1 {
				return projectsetup.Options{}, clipolicy.UsageErrorf("setup scenario", "setup scenario requires exactly one scenario name")
			}
			mode := parsed.FlagValue("--sudo-mode")
			if mode != "" && mode != "ask" && mode != "skip" && mode != "error" {
				return projectsetup.Options{}, clipolicy.UsageErrorf("setup scenario", "invalid --sudo-mode %q", mode)
			}
			return projectsetup.Options{Subcommand: "scenario", ScenarioName: strings.TrimSpace(parsed.Positionals[0]), DryRun: parsed.HasFlag("--dry-run"), SudoMode: mode, IncludeOptional: parsed.HasFlag("--include-optional")}, nil
		case "account":
			parsed, err := commandtree.ParseArgs("setup account", SetupAccountHelpText(), setupAccountArgSchema(), rest)
			if err != nil {
				return projectsetup.Options{}, err
			}
			profileName := strings.TrimSpace(parsed.FlagValue("--profile"))
			if profileName == "" {
				return projectsetup.Options{}, clipolicy.UsageErrorf("setup account", "setup account requires --profile <development|production>")
			}
			profile, err := projectsetup.ResolveAccount(profileName)
			if err != nil {
				return projectsetup.Options{}, err
			}
			return projectsetup.Options{Subcommand: "account", Profile: profile.Name}, nil
		}
	}
	return parseLifecycleOptions("setup", args, SetupHelpText())
}

// extractSetupSubcommand detects a leading setup subcommand.
// Args before any flag are inspected; once a `--flag` appears we stop scanning.
func extractSetupSubcommand(args []string) (string, []string, bool) {
	for i, arg := range args {
		if strings.HasPrefix(arg, "-") {
			return "", nil, false
		}
		switch arg {
		case lifecycleStatus, "explain", "broker", "scenario", "profiles", "account":
			rest := append([]string(nil), args[:i]...)
			rest = append(rest, args[i+1:]...)
			return arg, rest, true
		}
	}
	return "", nil, false
}

func setupScenarioArgSchema() commandtree.ArgSchema {
	return commandtree.ArgSchema{
		Positionals: []commandtree.PositionalArg{{Name: "scenario", Required: true}},
		Options: []commandtree.OptionArg{
			{Name: "--dry-run", Description: "Preview only the selected scenario's declared host requirements"},
			{Name: "--include-optional", Description: "Opt in to this scenario's optional declared host requirements"},
			{Name: "--sudo-mode", ValueName: "mode", Description: "Privilege policy for declared host requirements (ask|skip|error)"},
		},
	}
}

func SetupScenarioHelpText() string {
	return commandtree.HelpText("", "vrooli setup scenario", "Apply one scenario's declared host requirements and signed setup assets through canonical setup.", commandtree.Help{
		Usage: "vrooli setup scenario <name> [--dry-run] [--include-optional] [--sudo-mode ask|skip|error]",
		Notes: []string{"This focused mode excludes project-wide requirements, resources, onboarding, and setup completion side effects. Scenario asset plans are stored in `.vrooli/setup-assets.json` and use the shared bounded setup asset owner."},
	}, setupScenarioArgSchema())
}

func setupAccountArgSchema() commandtree.ArgSchema {
	return commandtree.ArgSchema{Options: []commandtree.OptionArg{
		{Name: "--profile", ValueName: "name", Description: "Account profile (development|production)"},
	}}
}

func SetupAccountHelpText() string {
	return commandtree.HelpText("", "vrooli setup account", "Verify the live source checkout and required toolchain for an account without host setup.", commandtree.Help{
		Usage: "vrooli setup account --profile <development|production>",
		Notes: []string{"Checks only host support, the live source checkout, and the selected profile's required tools. It does not install tools, change PATH or privilege, configure services, or write setup state."},
	}, setupAccountArgSchema())
}

func setupProfilesArgSchema() commandtree.ArgSchema {
	return commandtree.ArgSchema{Options: []commandtree.OptionArg{commandtree.JSONOption()}}
}

func SetupProfilesHelpText() string {
	return commandtree.HelpText("", "vrooli setup profiles", "List canonical setup profiles and the host posture each owns.", commandtree.Help{
		Usage: "vrooli setup profiles [--json]",
		Notes: []string{"Installers and Bridge onboarding name one profile instead of coordinating environment, resource, scenario, and phase-skipping flags by hand."},
	}, setupProfilesArgSchema())
}

func setupExplainArgSchema() commandtree.ArgSchema {
	options := setupSelectionOptions()
	options = append(options, commandtree.OptionArg{Name: "--verbose", Description: "Show the detailed per-item block"})
	return commandtree.ArgSchema{
		Positionals: []commandtree.PositionalArg{{Name: "name", Required: true, Description: "Requirement name"}},
		Options:     options,
	}
}

func SetupStatusHelpText() string {
	return commandtree.HelpText("", "vrooli setup status", "Inspect host requirements without applying changes.", commandtree.Help{}, setupStatusArgSchema())
}

// setupStatusArgSchema is the lifecycle schema plus the inspection-only
// --phase selector. `--json` is a global flag and needs no entry here.
func setupStatusArgSchema() commandtree.ArgSchema {
	schema := lifecycleOptionsSchema()
	schema.Options = append(schema.Options, commandtree.OptionArg{Name: "--phase", ValueName: "name", Description: "Safeguard phase to inspect (setup|readiness); readiness re-inspects the boot-path safeguards only"})
	return schema
}

// withoutOption drops one value-carrying option from args so the shared
// lifecycle parser never sees it.
func withoutOption(args []string, name string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == name {
			i++
			continue
		}
		if strings.HasPrefix(args[i], name+"=") {
			continue
		}
		out = append(out, args[i])
	}
	return out
}

func SetupExplainHelpText() string {
	return commandtree.HelpText("", "vrooli setup explain <name> [options]", "Show full reasons, notes, and provenance for one requirement under the selected setup profile.", commandtree.Help{}, setupExplainArgSchema())
}

func setupBrokerArgSchema() commandtree.ArgSchema {
	return commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--dry-run", Description: "Inspect broker state and preview its setup-managed installation"}, {Name: "--sudo-mode", ValueName: "mode", Description: "Sudo policy (ask|skip|error)"}, commandtree.JSONOption()}}
}

func SetupBrokerHelpText() string {
	return commandtree.HelpText("", "vrooli setup broker", "Install or upgrade only the setup-managed privilege broker and saved local-service policy.", commandtree.Help{}, setupBrokerArgSchema())
}

func ParseDevelopOptions(args []string) (projectsetup.Options, error) {
	return parseLifecycleOptions("develop", args, DevelopHelpText())
}

func ParseBuildRequest(args []string) (NoArgsRequest, error) {
	if _, err := commandtree.ParseArgs("build", BuildHelpText(), commandtree.ArgSchema{}, args); err != nil {
		return NoArgsRequest{}, err
	}
	return NoArgsRequest{}, nil
}

func ParseProjectPhaseRequest(phase string, args []string) (ProjectPhaseRequest, error) {
	if len(args) > 0 && (args[0] == lifecycleHelp || args[0] == "-h") {
		return ProjectPhaseRequest{}, clipolicy.CommandHelpOnly(ProjectPhaseHelpText(phase))
	}
	return ProjectPhaseRequest{Args: append([]string(nil), args...)}, nil
}

func ParseLifecycleRequest(args []string) (LifecycleRequest, error) {
	if len(args) == 0 || args[0] == lifecycleHelp || args[0] == "-h" {
		return LifecycleRequest{}, clipolicy.CommandHelpOnly(LifecycleHelpText())
	}
	switch args[0] {
	case "protect":
		return LifecycleRequest{Subcommand: "protect", Args: append([]string(nil), args[1:]...)}, nil
	default:
		return LifecycleRequest{}, clipolicy.UsageErrorf("lifecycle", "unknown lifecycle subcommand: %s", args[0])
	}
}

func ParseLifecycleProtectArgs(args []string) ([]string, error) {
	if len(args) == 0 {
		return nil, clipolicy.CommandHelpOnly(LifecycleProtectHelpText())
	}
	if args[0] == lifecycleHelp || args[0] == "-h" {
		return nil, clipolicy.CommandHelpOnly(LifecycleProtectHelpText())
	}
	if args[0] != "--" {
		return nil, clipolicy.UsageErrorf("lifecycle protect", "lifecycle protect requires '--' before the protected command")
	}
	if len(args) == 1 {
		return nil, clipolicy.UsageErrorf("lifecycle protect", "lifecycle protect requires a command after '--'")
	}
	return append([]string(nil), args[1:]...), nil
}
