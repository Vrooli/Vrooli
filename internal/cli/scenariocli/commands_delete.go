package scenariocli

import (
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/internal/cli/clipolicy"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/lifecycle"
)

func ParseDeleteRequest(globalsJSON bool, args []string) (DeleteRequest, error) {
	spec := commandSpec(CommandDelete)
	parsed, err := commandtree.ParseArgs("scenario delete", commandHelpText(CommandDelete), spec.Args, args)
	if err != nil {
		return DeleteRequest{}, err
	}
	if len(parsed.Positionals) == 0 {
		return DeleteRequest{}, clipolicy.UsageErrorf("scenario delete", "scenario delete requires a scenario name")
	}
	if !parsed.HasFlag("--yes") {
		return DeleteRequest{}, clipolicy.UsageErrorf("scenario delete", "scenario delete requires --yes")
	}
	name := strings.TrimSpace(parsed.Positionals[0])
	if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, `/\\@`) {
		return DeleteRequest{}, clipolicy.UsageErrorf("scenario delete", "scenario name must be a plain live scenario name")
	}
	return DeleteRequest{Name: name, JSON: globalsJSON || parsed.HasFlag("--json"), Yes: true}, nil
}

func ParseScreenshotRequest(globalsJSON bool, args []string) (ScreenshotRequest, error) {
	spec := commandSpec(CommandScreenshot)
	parsed, err := commandtree.ParseArgs("scenario screenshot", commandHelpText(CommandScreenshot), spec.Args, args)
	if err != nil {
		return ScreenshotRequest{}, err
	}
	output := strings.TrimSpace(parsed.FlagValue("--output"))
	if output == "" {
		return ScreenshotRequest{}, clipolicy.UsageErrorf("scenario screenshot", "--output is required")
	}
	return ScreenshotRequest{Output: output, JSON: globalsJSON || parsed.HasFlag("--json")}, nil
}

func ParseRestartRequest(globalsJSON bool, args []string) (RestartRequest, error) {
	for _, arg := range args {
		if arg == commandsHelp || arg == "-h" {
			return RestartRequest{}, clipolicy.CommandHelpOnly(commandHelpText(CommandRestart))
		}
	}
	args, deployReport := stripRestartDeployReportFlag(args)
	parsed, err := ParseScenarioSingleStartArgs("restart", globalsJSON, args)
	if err != nil {
		return RestartRequest{}, err
	}
	return RestartRequest{Name: parsed.Names[0], Options: parsed.Options, JSON: parsed.JSON, OpenAfter: parsed.OpenAfter, TimeoutSeconds: parsed.TimeoutSeconds, DeployReport: deployReport}, nil
}

func ParseWaitRequest(globalsJSON bool, args []string) (WaitRequest, error) {
	spec := commandSpec(CommandWait)
	parsed, err := commandtree.ParseArgs("scenario wait", waitHelpText(), spec.Args, args)
	if err != nil {
		return WaitRequest{}, err
	}
	if len(parsed.Positionals) == 0 {
		return WaitRequest{}, clipolicy.UsageErrorf("scenario wait", "scenario wait requires a scenario name")
	}
	slug, err := resolveAddressArg("wait", parsed.Positionals[0], parsed.FlagValue("--instance"), parsed.FlagValue("--node"))
	if err != nil {
		return WaitRequest{}, err
	}
	timeoutSeconds := 0
	if raw := strings.TrimSpace(parsed.FlagValue("--timeout")); raw != "" {
		timeoutSeconds, err = strconv.Atoi(raw)
		if err != nil || timeoutSeconds <= 0 {
			return WaitRequest{}, clipolicy.UsageErrorf("scenario wait", "--timeout must be a positive number of seconds, got %q", raw)
		}
	}
	id := strings.TrimSpace(parsed.FlagValue("--operation-id"))
	if parsed.HasFlag("--operation-id") && (id == "" || strings.HasPrefix(id, "-")) {
		return WaitRequest{}, clipolicy.UsageErrorf("scenario wait", "--operation-id requires an operation ID")
	}
	return WaitRequest{Name: slug, OperationID: id, TimeoutSeconds: timeoutSeconds, JSON: globalsJSON || parsed.HasFlag("--json")}, nil
}

func ParseListRequest(globalsJSON bool, args []string) (ListRequest, error) {
	spec := commandSpec(CommandList)
	parsed, err := commandtree.ParseArgs("scenario list", commandHelpText(CommandList), spec.Args, args)
	if err != nil {
		return ListRequest{}, err
	}
	return ListRequest{
		JSON:         globalsJSON || parsed.HasFlag("--json"),
		IncludePorts: parsed.HasFlag("--include-ports"),
	}, nil
}

func ParseStatusRequest(globalsJSON bool, args []string) (StatusRequest, error) {
	spec := commandSpec(CommandStatus)
	parsed, err := commandtree.ParseArgs("scenario status", commandHelpText(CommandStatus), spec.Args, args)
	if err != nil {
		return StatusRequest{}, err
	}
	name := ""
	if len(parsed.Positionals) == 1 {
		if name, err = resolveAddressArg("status", parsed.Positionals[0], parsed.FlagValue("--instance"), parsed.FlagValue("--node")); err != nil {
			return StatusRequest{}, err
		}
	} else if parsed.FlagValue("--instance") != "" || parsed.FlagValue("--node") != "" {
		return StatusRequest{}, clipolicy.UsageErrorf("scenario status", "scenario status --instance/--node requires a scenario name")
	}
	return StatusRequest{Name: name, JSON: globalsJSON || parsed.HasFlag("--json")}, nil
}

func ParseFreshnessRequest(globalsJSON bool, args []string) (FreshnessRequest, error) {
	spec := commandSpec(CommandFreshness)
	parsed, err := commandtree.ParseArgs("scenario freshness", commandHelpText(CommandFreshness), spec.Args, args)
	if err != nil {
		return FreshnessRequest{}, err
	}
	if len(parsed.Positionals) == 0 {
		return FreshnessRequest{}, clipolicy.UsageErrorf("scenario freshness", "scenario freshness requires a scenario name")
	}
	return FreshnessRequest{
		Name:    parsed.Positionals[0],
		Path:    parsed.FlagValue("--path"),
		JSON:    globalsJSON || parsed.HasFlag("--json"),
		Explain: parsed.HasFlag("--explain"),
		Inputs:  parsed.HasFlag("--inputs"),
	}, nil
}

func ParseValidateEnvRequest(globalsJSON bool, args []string) (ValidateEnvRequest, error) {
	name, jsonFlag, err := parseOptionalScenarioNameAndJSONWithHelp("validate-env", globalsJSON, commandHelpText(CommandValidateEnv), args)
	if err != nil {
		return ValidateEnvRequest{}, err
	}
	if name == "" {
		return ValidateEnvRequest{}, clipolicy.UsageErrorf("scenario validate-env", "scenario validate-env requires a scenario name")
	}
	return ValidateEnvRequest{Name: name, JSON: jsonFlag}, nil
}

func RenderValidateEnvResponse(w io.Writer, format cliout.Format, resp ValidateEnvResponse) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteProtoJSON(w, ScenarioEnvValidationResponse(resp.Report)) }, func(w io.Writer) error {
		status := "passed"
		if !resp.Report.Passed {
			status = "failed"
		}
		if _, err := fmt.Fprintf(w, "Scenario env validation %s for %s\n", status, resp.Report.Scenario); err != nil {
			return err
		}
		for _, issue := range resp.Report.Issues {
			if _, err := fmt.Fprintf(w, "- [%s] %s\n", issue.Severity, issue.Message); err != nil {
				return err
			}
		}
		return nil
	})
}

func ParsePhaseArgs(command string, args []string) (string, lifecycle.PhaseOptions, error) {
	name := ""
	opts := lifecycle.PhaseOptions{}
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch arg {
		case "--path":
			if index+1 >= len(args) {
				return "", lifecycle.PhaseOptions{}, clipolicy.UsageErrorf("scenario "+command, "scenario %s --path requires a value", command)
			}
			index++
			opts.CustomPath = args[index]
		case "--json":
			// Setup's command spec accepts --json. Ignore the output flag while
			// extracting lifecycle arguments.
		default:
			if strings.HasPrefix(arg, "-") {
				return "", lifecycle.PhaseOptions{}, clipolicy.UsageErrorf("scenario "+command, "scenario %s does not accept %s", command, arg)
			}
			if name == "" {
				name = arg
			} else {
				return "", lifecycle.PhaseOptions{}, clipolicy.UsageErrorf("scenario "+command, "scenario %s accepts only a scenario name and --path", command)
			}
		}
	}
	if name == "" {
		return "", lifecycle.PhaseOptions{}, clipolicy.UsageErrorf("scenario "+command, "scenario %s requires a scenario name", command)
	}
	return name, opts, nil
}

func ParseInfoRequest(globalsJSON bool, args []string) (InfoRequest, error) {
	name, jsonFlag, err := parseOptionalScenarioNameAndJSONWithHelp("info", globalsJSON, commandHelpText(CommandInfo), args)
	if err != nil {
		return InfoRequest{}, err
	}
	if name == "" {
		return InfoRequest{}, clipolicy.UsageErrorf("scenario info", "scenario info requires a scenario name")
	}
	return InfoRequest{Name: name, JSON: jsonFlag}, nil
}

func ParseSetupRequest(globalsJSON bool, args []string) (SetupRequest, error) {
	jsonFlag := globalsJSON
	for _, arg := range args {
		switch arg {
		case commandsHelp, "-h":
			return SetupRequest{}, clipolicy.CommandHelpOnly(commandHelpText(CommandSetup))
		case "--json":
			jsonFlag = true
		}
	}
	name, opts, err := ParsePhaseArgs("setup", args)
	if err != nil {
		return SetupRequest{}, err
	}
	return SetupRequest{Name: name, Opts: opts, JSON: jsonFlag}, nil
}

func ParseTestArgs(_, _ bool, args []string) (TestRequest, error) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return TestRequest{}, clipolicy.UsageErrorf("scenario test", "scenario test requires a scenario name")
	}
	return TestRequest{Name: args[0], Args: append([]string(nil), args[1:]...)}, nil
}

func ParseTestRequest(globalsJSON, globalsVerbose bool, args []string) (TestRequest, error) {
	if len(args) > 0 && (args[0] == commandsHelp || args[0] == "-h") {
		return TestRequest{}, clipolicy.CommandHelpOnly(TestHelpText())
	}
	return ParseTestArgs(globalsJSON, globalsVerbose, args)
}

func ParseStartAllRequest(globalsJSON bool, args []string) (StartAllRequest, error) {
	spec := commandSpec(CommandStartAll)
	parsed, err := commandtree.ParseArgs("scenario start-all", commandHelpText(CommandStartAll), spec.Args, args)
	if err != nil {
		return StartAllRequest{}, err
	}
	return StartAllRequest{JSON: globalsJSON || parsed.HasFlag("--json")}, nil
}

func ParseStopAllRequest(globalsJSON bool, args []string) (StopAllRequest, error) {
	spec := commandSpec(CommandStopAll)
	parsed, err := commandtree.ParseArgs("scenario stop-all", commandHelpText(CommandStopAll), spec.Args, args)
	if err != nil {
		return StopAllRequest{}, err
	}
	return StopAllRequest{JSON: globalsJSON || parsed.HasFlag("--json")}, nil
}

func ParsePortRequest(globalsJSON bool, args []string) (PortRequest, error) {
	spec := commandSpec(CommandPort)
	parsed, err := commandtree.ParseArgs("scenario port", commandHelpText(CommandPort), spec.Args, args)
	if err != nil {
		return PortRequest{}, err
	}
	slug, err := resolveAddressArg("port", parsed.Positionals[0], parsed.FlagValue("--instance"), parsed.FlagValue("--node"))
	if err != nil {
		return PortRequest{}, err
	}
	req := PortRequest{
		ScenarioName: slug,
		Path:         parsed.FlagValue("--path"),
		JSON:         globalsJSON || parsed.HasFlag("--json"),
	}
	if len(parsed.Positionals) > 1 {
		req.PortName = parsed.Positionals[1]
	}
	return req, nil
}

func ParseOpenRequest(globalsJSON bool, args []string) (OpenRequest, error) {
	spec := commandSpec(CommandOpen)
	parsed, err := commandtree.ParseArgs("scenario open", commandHelpText(CommandOpen), spec.Args, args)
	if err != nil {
		return OpenRequest{}, err
	}
	req := OpenRequest{
		ScenarioName: parsed.Positionals[0],
		PortName:     "UI_PORT",
		PrintURL:     parsed.HasFlag("--print-url"),
		JSON:         globalsJSON || parsed.HasFlag("--json"),
	}
	if value := parsed.FlagValue("--port"); value != "" {
		req.PortName = value
	}
	return req, nil
}

func RenderRequirementsResponse(w io.Writer, format cliout.Format, _ struct{}) error { return nil }

func ParseRequirementsRequest(args []string) (RequirementsRequest, error) {
	if len(args) == 0 || args[0] == "help" || args[0] == commandsHelp || args[0] == "-h" {
		return RequirementsRequest{}, clipolicy.CommandHelpOnly(RequirementsHelpText())
	}
	req := RequirementsRequest{Args: append([]string(nil), args...)}
	if args[0] == "snapshot" {
		req.Snapshot = true
	}
	return req, nil
}

func ParseHealFromSandboxRequest(defaultMergedPath string, args []string) (HealFromSandboxRequest, error) {
	spec := commandSpec(CommandHealFromSandbox)
	parsed, err := commandtree.ParseArgs("scenario heal-from-sandbox", commandHelpText(CommandHealFromSandbox), spec.Args, args)
	if err != nil {
		return HealFromSandboxRequest{}, err
	}
	req := HealFromSandboxRequest{
		MergedPath: strings.TrimSpace(defaultMergedPath),
		DryRun:     parsed.HasFlag("--dry-run"),
	}
	if value := parsed.FlagValue("--merged-path"); value != "" {
		req.MergedPath = value
	}
	if strings.TrimSpace(req.MergedPath) == "" {
		return HealFromSandboxRequest{}, clipolicy.UsageErrorf("scenario heal-from-sandbox", "heal-from-sandbox requires SANDBOX_MERGED_DIR or --merged-path")
	}
	return req, nil
}

func RenderHealFromSandboxResponse(w io.Writer, format cliout.Format, resp HealFromSandboxResponse) error {
	if len(resp.Affected) == 0 {
		return nil
	}
	if resp.DryRun {
		_, _ = fmt.Fprintf(w, "heal-from-sandbox: dry-run mode, would stop and restart: %s\n", strings.Join(resp.Affected, ", "))
		return nil
	}
	_, _ = fmt.Fprintf(w, "heal-from-sandbox: stopped and relaunched %d scenario(s)\n", len(resp.Affected))
	return nil
}
