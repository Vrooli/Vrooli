package scenariocli

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliutil"
	scenarioapp "github.com/vrooli/vrooli/internal/app/scenario"
	"github.com/vrooli/vrooli/internal/cli/clipolicy"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

const (
	commandsHelp = "--help"
)

// instanceOption is the shared `--instance <variant>` flag that lets every
// scenario-addressing command target a named instance (e.g. a shadow). It is
// sugar for the canonical `name@variant` argument; both resolve through the one
// scenarioruntime.ParseInstanceKey parser (§1a), and supplying them with
// conflicting values is a hard error.
func instanceOption() commandtree.OptionArg {
	return commandtree.OptionArg{Name: "--instance", ValueName: "variant", Description: "Target a named instance/variant (e.g. shadow); equivalent to name@variant"}
}

// nodeOption is the explicit node selector shared by every command that
// already accepts --instance. A node/ prefix in the scenario address wins
// over this flag. There is deliberately no ambient node environment signal.
func nodeOption() commandtree.OptionArg {
	return commandtree.OptionArg{Name: "--node", ValueName: "name", Description: "Target a connected node; address prefix wins; node is never selected implicitly"}
}

// resolveAddressArg resolves the instance axis and preserves the explicit
// node axis in the canonical address string. Existing local callers receive
// the same scenario[@variant] slug they received before node addressing was
// added. A node prefix is authoritative when both forms are present.
func resolveAddressArg(command, name, instanceFlag, nodeFlag string) (string, error) {
	prefixNode, scenario, suffixVariant, err := cliutil.SplitAddress(name)
	if err != nil {
		return "", clipolicy.UsageErrorf("scenario "+command, "%s", err.Error())
	}
	instanceName := scenario
	if suffixVariant != "" {
		instanceName += "@" + suffixVariant
	}
	key, err := scenarioruntime.ParseInstanceKey(instanceName, instanceFlag)
	if err != nil {
		return "", clipolicy.UsageErrorf("scenario "+command, "%s", err.Error())
	}
	node := strings.TrimSpace(prefixNode)
	if node == "" {
		node = strings.TrimSpace(nodeFlag)
	}
	if node == "" {
		return key.Slug(), nil
	}
	return node + "/" + key.Slug(), nil
}

type CommandID string

const (
	CommandList             CommandID = "list"
	CommandInfo             CommandID = "info"
	CommandStatus           CommandID = "status"
	CommandValidate         CommandID = "validate"
	CommandValidateEnv      CommandID = "validate-env"
	CommandFreshness        CommandID = "freshness"
	CommandTimings          CommandID = "timings"
	CommandRun              CommandID = "run"
	CommandStart            CommandID = "start"
	CommandStartAll         CommandID = "start-all"
	CommandSetup            CommandID = "setup"
	CommandRestart          CommandID = "restart"
	CommandCaptureRuntime   CommandID = "capture-runtime"
	CommandVerifyRuntime    CommandID = "verify-runtime"
	CommandStop             CommandID = "stop"
	CommandDelete           CommandID = "delete"
	CommandWait             CommandID = "wait"
	CommandStopAll          CommandID = "stop-all"
	CommandTest             CommandID = "test"
	CommandLogs             CommandID = "logs"
	CommandProfile          CommandID = "profile"
	CommandScreenshot       CommandID = "screenshot"
	CommandOpen             CommandID = "open"
	CommandPort             CommandID = "port"
	CommandRequirements     CommandID = "requirements"
	CommandCompleteness     CommandID = "completeness"
	CommandHealFromSandbox  CommandID = "heal-from-sandbox"
	CommandDemand           CommandID = "demand"
	CommandOffers           CommandID = "offers"
	CommandAdd              CommandID = "add"
	CommandUpdate           CommandID = "update"
	CommandGoBack           CommandID = "go-back"
	CommandRemove           CommandID = "remove"
	CommandPackage          CommandID = "package"
	CommandSourceInspect    CommandID = "source-inspect"
	CommandSourceProvenance CommandID = "source-provenance"
	CommandMode             CommandID = "mode"
	CommandWake             CommandID = "wake"
)

func CommandSpecs() []commandtree.Spec[CommandID] {
	return append([]commandtree.Spec[CommandID]{
		runtimeReleaseSpec(CommandCaptureRuntime),
		runtimeReleaseSpec(CommandVerifyRuntime),
		{
			Name: string(CommandProfile), Group: "Read-only Commands", Summary: "Collect a bounded CPU profile from one exact local component launch", Handler: CommandProfile, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{Positionals: []commandtree.PositionalArg{{Name: "scenario name", Required: true}}, Options: []commandtree.OptionArg{
				commandtree.JSONOption(), instanceOption(), nodeOption(),
				{Name: "--seconds", ValueName: "1..30", Description: "Profile duration in seconds (default 10; maximum 30)"},
				{Name: "--step", ValueName: "name", Description: "Exact lifecycle component step (default start-api)"},
				{Name: "--out", ValueName: "path", Description: "New owner-only CPU profile file (required; never overwrites)"},
			}},
		},
		{
			Name: string(CommandList), Group: "Read-only Commands", Summary: "List discovered scenarios", Handler: CommandList, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{commandtree.JSONOption(), {Name: "--include-ports", Description: "Include port mappings in the list output"}}},
		},
		{
			Name: string(CommandInfo), Group: "Read-only Commands", Summary: "Show scenario metadata and runtime summary", Handler: CommandInfo, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{Positionals: []commandtree.PositionalArg{{Name: "scenario name", Required: true}}, Options: []commandtree.OptionArg{commandtree.JSONOption()}},
		},
		{
			Name: string(CommandStatus), Group: "Read-only Commands", Summary: "Snapshot runtime status; after start/restart, call `vrooli scenario wait <name>` once", Handler: CommandStatus, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{Positionals: []commandtree.PositionalArg{{Name: "scenario name"}}, Options: []commandtree.OptionArg{commandtree.JSONOption(), instanceOption(), nodeOption()}},
		},
		{
			Name: string(CommandValidate), Group: "Read-only Commands", Summary: "Validate every scenario manifest and derived supervision intent", Handler: CommandValidate, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{commandtree.JSONOption()}},
		},
		{
			Name: string(CommandValidateEnv), Group: "Read-only Commands", Summary: "Validate resource-derived environment injection for a scenario", Handler: CommandValidateEnv, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{Positionals: []commandtree.PositionalArg{{Name: "scenario name", Required: true}}, Options: []commandtree.OptionArg{commandtree.JSONOption()}},
		},
		{
			Name: string(CommandFreshness), Group: "Read-only Commands", Summary: "Explain why a scenario's build artifacts are fresh or stale", Handler: CommandFreshness, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{
				Positionals: []commandtree.PositionalArg{{Name: "scenario name", Required: true}},
				Options:     []commandtree.OptionArg{commandtree.JSONOption(), {Name: "--explain", Description: "Print every check (fresh and stale) plus resolved dependency policies"}, {Name: "--inputs", Description: "Resolve declared build input closure and keys without evaluating artifacts"}, {Name: "--path", ValueName: "path"}},
			},
		},
		deployReportSpec(),
		{
			Name: string(CommandTimings), Group: "Read-only Commands", Summary: "Show retained start and restart timing aggregates", Handler: CommandTimings, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--scenario", ValueName: "name", Description: "Limit timing rows to one scenario"}, {Name: "--since", ValueName: "date", Description: "Include records on or after YYYY-MM-DD or RFC3339"}, commandtree.JSONOption()}},
		},
		{Name: string(CommandRun), Group: "Lifecycle and Utility Commands", Summary: "Run a scenario directly (alias of start)", Handler: CommandRun, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot}},
		{
			Name: string(CommandStart), Group: "Lifecycle and Utility Commands", Summary: "Start a scenario", Handler: CommandStart, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{
				Positionals: []commandtree.PositionalArg{{Name: "scenario name", Required: true, Repeatable: true}},
				Options:     []commandtree.OptionArg{{Name: "--path", ValueName: "path"}, {Name: "--best-effort"}, {Name: "--clean-stale"}, {Name: "--demand-managed", Description: "Tie this instance to renewable demand leases"}, {Name: "--force", Description: "Rebuild artifacts even when their inputs are fresh"}, {Name: "--accept-credential-loss", Description: "Explicitly permit witnessed generated-credential replacement"}, {Name: "--variant-dependencies", ValueName: "scenarios", Description: "Comma-separated dependencies this non-live instance resolves at its own variant instead of live (no live fallback)"}, {Name: "--open"}, {Name: "--timeout", ValueName: "seconds", Description: "Ceiling for the whole start (not the expected duration); on expiry exit 124 — the operation record stays honest and the next start/wait resumes"}, commandtree.JSONOption(), instanceOption(), nodeOption()},
			},
		},
		{
			Name: string(CommandStartAll), Group: "Lifecycle and Utility Commands", Summary: "Start every scenario that is kept up on this computer", Handler: CommandStartAll, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{commandtree.JSONOption()}},
		},
		{
			Name: string(CommandSetup), Group: "Lifecycle and Utility Commands", Summary: "Run the setup lifecycle", Handler: CommandSetup, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{Positionals: []commandtree.PositionalArg{{Name: "scenario name", Required: true}}, Options: []commandtree.OptionArg{{Name: "--path", ValueName: "path"}, commandtree.JSONOption()}},
		},
		{
			Name: string(CommandRestart), Group: "Lifecycle and Utility Commands", Summary: "Restart a scenario", Handler: CommandRestart, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{
				Positionals: []commandtree.PositionalArg{{Name: "scenario name", Required: true}},
				Options:     []commandtree.OptionArg{{Name: "--path", ValueName: "path"}, {Name: "--best-effort"}, {Name: "--clean-stale"}, {Name: "--demand-managed", Description: "Tie this instance to renewable demand leases"}, {Name: "--force", Description: "Rebuild artifacts even when their inputs are fresh"}, {Name: "--accept-credential-loss", Description: "Explicitly permit witnessed generated-credential replacement"}, {Name: "--variant-dependencies", ValueName: "scenarios", Description: "Comma-separated dependencies this non-live instance resolves at its own variant instead of live (no live fallback)"}, {Name: "--runtime-release", ValueName: "id|source", Description: "Select a verified retained runtime, or working source"}, {Name: "--expected-runtime-release", ValueName: "id|source", Description: "Required current selection when changing runtime release"}, {Name: "--force-lifecycle", Description: "Accept lifecycle replacement risk, including missing owner proof"}, {Name: "--lifecycle-override-reason", ValueName: "reason", Description: "Audited reason required with --force-lifecycle"}, {Name: "--open"}, {Name: "--timeout", ValueName: "seconds", Description: "Ceiling for the whole restart; on expiry exit 124 — the operation record stays honest and the next start/wait resumes"}, {Name: restartDeployReportFlag, Description: "Print the deploy report (changes since the running build) to stderr before restarting"}, commandtree.JSONOption(), instanceOption(), nodeOption()},
			},
		},
		{
			Name: string(CommandWait), Group: "Lifecycle and Utility Commands", Summary: "Block once until a scenario's in-flight start finishes (anti-polling)", Handler: CommandWait, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{
				Positionals: []commandtree.PositionalArg{{Name: "scenario name", Required: true}},
				Options: []commandtree.OptionArg{
					{Name: "--operation-id", ValueName: "id", Description: "Follow this exact attempt, even after another operation starts"},
					{Name: "--timeout", ValueName: "seconds", Description: "Wait CEILING in seconds (not the expected duration); on expiry exit 124 and the start keeps running. Size it as ETA + 75% buffer."},
					commandtree.JSONOption(),
					instanceOption(),
					nodeOption(),
				},
			},
		},
		{
			Name: string(CommandStop), Group: "Lifecycle and Utility Commands", Summary: "Stop a running scenario", Handler: CommandStop, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{Positionals: []commandtree.PositionalArg{{Name: "scenario name", Required: true}}, Options: []commandtree.OptionArg{commandtree.JSONOption(), instanceOption(), nodeOption(), {Name: "--path", ValueName: "path", Description: "Resolve a running scenario started from this physical scenario directory"}}},
		},
		{
			Name: string(CommandDelete), Group: "Lifecycle and Utility Commands", Summary: "Delete a scenario and its installed CLI triple", Handler: CommandDelete, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{Positionals: []commandtree.PositionalArg{{Name: "scenario name", Required: true}}, Options: []commandtree.OptionArg{commandtree.JSONOption(), {Name: "--yes", Description: "Confirm deletion of the scenario source and installed CLI artifacts"}}},
		},
		{
			Name: string(CommandStopAll), Group: "Lifecycle and Utility Commands", Summary: "Stop all running scenarios", Handler: CommandStopAll, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{commandtree.JSONOption()}},
		},
		{Name: string(CommandTest), Group: "Lifecycle and Utility Commands", Summary: "Run scenario tests", Handler: CommandTest, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot}},
		{Name: string(CommandLogs), Group: "Lifecycle and Utility Commands", Summary: "View logs for a scenario", Handler: CommandLogs, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot}},
		{
			Name: string(CommandScreenshot), Group: "Lifecycle and Utility Commands", Summary: "Capture a screenshot without a shell", Handler: CommandScreenshot, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--output", ValueName: "path", Description: "Output PNG path"}, commandtree.JSONOption()}},
		},
		{
			Name: string(CommandOpen), Group: "Lifecycle and Utility Commands", Summary: "Open a scenario in the browser", Handler: CommandOpen, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{
				Positionals: []commandtree.PositionalArg{{Name: "scenario name", Required: true}},
				Options:     []commandtree.OptionArg{{Name: "--port", ValueName: "name"}, {Name: "--print-url"}, commandtree.JSONOption()},
			},
		},
		{
			Name: string(CommandPort), Group: "Lifecycle and Utility Commands", Summary: "Show running port assignments", Handler: CommandPort, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{
				Positionals: []commandtree.PositionalArg{{Name: "scenario name", Required: true}, {Name: "port name"}},
				Options:     []commandtree.OptionArg{commandtree.JSONOption(), instanceOption(), nodeOption(), {Name: "--path", ValueName: "path", Description: "Resolve a running scenario started from this physical scenario directory"}},
			},
		},
		{
			Name: string(CommandDemand), Group: "Lifecycle and Utility Commands", Summary: "Acquire, renew, release, or inspect history of bounded scenario demand leases", Handler: CommandDemand, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{Positionals: []commandtree.PositionalArg{{Name: "operation", Required: true}}, Options: demandOptions()},
		},
		{Name: string(CommandRequirements), Group: "Lifecycle and Utility Commands", Summary: "Manage scenario requirements", Handler: CommandRequirements, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot}},
		{Name: string(CommandCompleteness), Group: "Lifecycle and Utility Commands", Summary: "Calculate a completeness score", Handler: CommandCompleteness, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot}},
		{
			Name: string(CommandHealFromSandbox), Group: "Lifecycle and Utility Commands", Summary: "Relaunch sandbox-rooted scenario processes", Handler: CommandHealFromSandbox, Suggestable: true, RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--merged-path", ValueName: "path"}, {Name: "--dry-run"}}},
		},
	}, append(houseSpecs(), appSpecs()...)...)
}

func HelpOnlyWithoutRoot(args []string) bool { return commandtree.WantsHelp(args) }

func RenderCommandHelp(w io.Writer) {
	commandtree.RenderHelp(w, commandtree.Help{
		Title:        "Vrooli Scenario Commands",
		Usage:        "vrooli scenario <subcommand> [options]",
		DefaultGroup: "Scenario Management",
	}, CommandSpecs())
}

func commandSpec(id CommandID) commandtree.Spec[CommandID] {
	for _, spec := range CommandSpecs() {
		if spec.Handler == id {
			return spec
		}
	}
	panic("unknown scenario command spec: " + string(id))
}

func commandHelpText(id CommandID) string {
	spec := commandSpec(id)
	return commandtree.SpecHelpText("", "vrooli scenario "+spec.Name, spec)
}

type StartRequest = scenarioapp.StartRequest
type (
	StopRequest    = scenarioapp.StopRequest
	RestartRequest = scenarioapp.RestartRequest
)

type ScreenshotRequest struct {
	Output string
	JSON   bool
}

type WaitRequest = scenarioapp.WaitRequest

type (
	ListRequest        = scenarioapp.ListRequest
	InfoRequest        = scenarioapp.InfoRequest
	StatusRequest      = scenarioapp.StatusRequest
	ValidateEnvRequest = scenarioapp.ValidateEnvRequest
	SetupRequest       = scenarioapp.SetupRequest
	TestRequest        struct {
		Name string
		Args []string
	}
	StartAllRequest = scenarioapp.StartAllRequest
	StopAllRequest  = scenarioapp.StopAllRequest
	DeleteRequest   struct {
		Name string
		JSON bool
		Yes  bool
	}
	DeleteResponse struct {
		Name             string   `json:"name"`
		ScenarioPath     string   `json:"scenario_path,omitempty"`
		RemovedArtifacts int      `json:"removed_artifacts"`
		SkippedArtifacts []string `json:"skipped_artifacts,omitempty"`
	}
	PortRequest             = scenarioapp.PortRequest
	OpenRequest             = scenarioapp.OpenRequest
	RequirementsRequest     = scenarioapp.RequirementsRequest
	HealFromSandboxRequest  = scenarioapp.HealFromSandboxRequest
	HealFromSandboxResponse = scenarioapp.HealFromSandboxResponse
)

type ValidateEnvResponse = scenarioapp.ValidateEnvResponse

func RenderDeleteResponse(w io.Writer, format cliout.Format, resp DeleteResponse) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, resp) }, func(w io.Writer) error {
		_, err := fmt.Fprintf(w, "Deleted scenario %s; removed %d installed CLI artifact(s).\n", resp.Name, resp.RemovedArtifacts)
		if err == nil && len(resp.SkippedArtifacts) > 0 {
			_, err = fmt.Fprintf(w, "Skipped locked CLI artifact(s): %s\n", strings.Join(resp.SkippedArtifacts, ", "))
		}
		return err
	})
}

func ParseScenarioNameAndJSON(command string, defaultJSON bool, args []string) (string, bool, error) {
	name, jsonFlag, err := parseOptionalScenarioNameAndJSONWithHelp(command, defaultJSON, "", args)
	if err != nil {
		return "", false, fmt.Errorf("parse scenario %s arguments: %w", command, err)
	}
	if name == "" {
		return "", false, clipolicy.UsageErrorf("scenario "+command, "scenario %s requires a scenario name", command)
	}
	return name, jsonFlag, nil
}

func ParseOptionalScenarioNameAndJSON(command string, defaultJSON bool, args []string) (string, bool, error) {
	return parseOptionalScenarioNameAndJSONWithHelp(command, defaultJSON, "", args)
}

func parseOptionalScenarioNameAndJSONWithHelp(command string, defaultJSON bool, helpText string, args []string) (string, bool, error) {
	parsed, err := commandtree.ParseArgs("scenario "+command, helpText, commandtree.ArgSchema{
		Positionals: []commandtree.PositionalArg{{Name: "scenario name"}},
		Options: []commandtree.OptionArg{
			{Name: "--json"},
		},
	}, args)
	if err != nil {
		return "", false, fmt.Errorf("parse scenario %s arguments: %w", command, err)
	}
	name := ""
	if len(parsed.Positionals) == 1 {
		name = parsed.Positionals[0]
	}
	return name, defaultJSON || parsed.HasFlag("--json"), nil
}

// ScenarioStartArgs is the parsed shape shared by start/restart/run.
type ScenarioStartArgs struct {
	Names          []string
	Options        lifecycle.StartOptions
	JSON           bool
	OpenAfter      bool
	TimeoutSeconds int
}

// splitListFlag splits a comma- or space-separated flag value into its
// non-empty entries. The lifecycle validates the names.
func splitListFlag(value string) []string {
	out := []string{}
	for _, field := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' }) {
		if trimmed := strings.TrimSpace(field); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func ParseScenarioStartArgs(defaultJSON bool, args []string) (ScenarioStartArgs, error) {
	return parseScenarioStartArgs("start", CommandStart, defaultJSON, args)
}

func parseScenarioStartArgs(command string, commandID CommandID, defaultJSON bool, args []string) (ScenarioStartArgs, error) {
	spec := commandSpec(commandID)
	parsed, err := commandtree.ParseArgs("scenario "+command, commandHelpText(commandID), spec.Args, args)
	if err != nil {
		return ScenarioStartArgs{}, err
	}
	out := ScenarioStartArgs{
		Options: lifecycle.StartOptions{
			BestEffort:                parsed.HasFlag("--best-effort"),
			CleanStale:                parsed.HasFlag("--clean-stale"),
			ForceSetup:                parsed.HasFlag("--force"),
			ForceLifecycle:            parsed.HasFlag("--force-lifecycle"),
			LifecycleOverrideReason:   parsed.FlagValue("--lifecycle-override-reason"),
			AcceptCredentialLoss:      parsed.HasFlag("--accept-credential-loss"),
			VariantDependencies:       splitListFlag(parsed.FlagValue("--variant-dependencies")),
			DemandManaged:             parsed.HasFlag("--demand-managed"),
			CustomPath:                parsed.FlagValue("--path"),
			RetainedReleaseID:         parsed.FlagValue("--runtime-release"),
			ExpectedRetainedReleaseID: parsed.FlagValue("--expected-runtime-release"),
		},
		JSON:      defaultJSON || parsed.HasFlag("--json"),
		OpenAfter: parsed.HasFlag("--open"),
	}
	if parsed.HasFlag("--runtime-release") || parsed.HasFlag("--expected-runtime-release") {
		if strings.TrimSpace(parsed.FlagValue("--runtime-release")) == "" || strings.TrimSpace(parsed.FlagValue("--expected-runtime-release")) == "" {
			return ScenarioStartArgs{}, clipolicy.UsageErrorf("scenario "+command, "--runtime-release and --expected-runtime-release must both name an exact release ID or source")
		}
	}
	if out.Options.ForceLifecycle && strings.TrimSpace(out.Options.LifecycleOverrideReason) == "" {
		return ScenarioStartArgs{}, clipolicy.UsageErrorf("scenario "+command, "--lifecycle-override-reason is required with --force-lifecycle")
	}
	if raw := strings.TrimSpace(parsed.FlagValue("--timeout")); raw != "" {
		out.TimeoutSeconds, err = strconv.Atoi(raw)
		if err != nil || out.TimeoutSeconds <= 0 {
			return ScenarioStartArgs{}, clipolicy.UsageErrorf("scenario start", "--timeout must be a positive number of seconds, got %q", raw)
		}
	}
	instanceFlag := parsed.FlagValue("--instance")
	nodeFlag := parsed.FlagValue("--node")
	out.Names = make([]string, 0, len(parsed.Positionals))
	for _, positional := range parsed.Positionals {
		slug, err := resolveAddressArg("start", positional, instanceFlag, nodeFlag)
		if err != nil {
			return ScenarioStartArgs{}, err
		}
		out.Names = append(out.Names, slug)
	}
	return out, nil
}

func ParseScenarioSingleStartArgs(command string, defaultJSON bool, args []string) (ScenarioStartArgs, error) {
	commandID := CommandStart
	if command == "restart" {
		commandID = CommandRestart
	}
	parsed, err := parseScenarioStartArgs(command, commandID, defaultJSON, args)
	if err != nil {
		return ScenarioStartArgs{}, err
	}
	if command != "restart" && parsed.Options.ForceLifecycle {
		return ScenarioStartArgs{}, clipolicy.UsageErrorf("scenario "+command, "--force-lifecycle is only valid for restart")
	}
	if len(parsed.Names) == 0 {
		return ScenarioStartArgs{}, clipolicy.UsageErrorf("scenario "+command, "scenario %s requires a scenario name", command)
	}
	if len(parsed.Names) > 1 {
		return ScenarioStartArgs{}, clipolicy.UsageErrorf("scenario "+command, "scenario %s accepts exactly one scenario name", command)
	}
	return parsed, nil
}

func ParseStartRequest(globalsJSON bool, args []string) (StartRequest, error) {
	for _, arg := range args {
		if arg == commandsHelp || arg == "-h" {
			return StartRequest{}, clipolicy.CommandHelpOnly(commandHelpText(CommandStart))
		}
	}
	parsed, err := ParseScenarioStartArgs(globalsJSON, args)
	if err != nil {
		return StartRequest{}, err
	}
	if parsed.Options.ForceLifecycle {
		return StartRequest{}, clipolicy.UsageErrorf("scenario start", "--force-lifecycle is only valid for restart")
	}
	if len(parsed.Names) == 0 {
		return StartRequest{}, clipolicy.UsageErrorf("scenario start", "scenario start requires at least one scenario name")
	}
	if parsed.Options.CustomPath != "" && len(parsed.Names) != 1 {
		return StartRequest{}, clipolicy.UsageErrorf("scenario start", "scenario start with --path accepts exactly one scenario name")
	}
	return StartRequest(parsed), nil
}

func ParseStopRequest(globalsJSON bool, args []string) (StopRequest, error) {
	spec := commandSpec(CommandStop)
	parsed, err := commandtree.ParseArgs("scenario stop", commandHelpText(CommandStop), spec.Args, args)
	if err != nil {
		return StopRequest{}, err
	}
	if len(parsed.Positionals) == 0 {
		return StopRequest{}, clipolicy.UsageErrorf("scenario stop", "scenario stop requires a scenario name")
	}
	slug, err := resolveAddressArg("stop", parsed.Positionals[0], parsed.FlagValue("--instance"), parsed.FlagValue("--node"))
	if err != nil {
		return StopRequest{}, err
	}
	return StopRequest{Name: slug, CustomPath: parsed.FlagValue("--path"), JSON: globalsJSON || parsed.HasFlag("--json")}, nil
}
