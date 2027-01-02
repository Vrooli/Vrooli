package vroolicli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/agentscope"
	"github.com/vrooli/vrooli/internal/cli/clipolicy"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/nodebootstrap"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	projectsetup "github.com/vrooli/vrooli/internal/setup"
)

const nodeHelpText = `Vrooli Node Commands

Provision and inspect this machine as a Vrooli Bridge fleet node.

Usage:
  vrooli node plan [--json] [join options]
  vrooli node join [--control-plane-url URL] [options]
  vrooli node status [--state-dir DIR] [--check] [--json]
  vrooli node limit [look-only|operate|full-control] [--state-dir DIR]
  vrooli node install-release --release-base-url URL --manifest PATH --signature PATH --public-key PATH --binary PATH [options]

Subcommands:
  plan           Preview what "vrooli node join" will attempt (platform, profile, posture, pairing,
                 service, ordered steps, prerequisites, artifacts) without running commands or changing state.
  join           Join this machine to a Bridge control plane (setup, pairing, service, online verification).
                 The first run finds Bridge on the local network or takes --control-plane-url; a bare re-run reuses the saved non-secret join intent.
  status         Show local node state, operational checks, and exact next steps without contacting the control plane.
                 --check exits non-zero when the node is unhealthy.
  limit          Show or set what the first computer may do here. It has full control unless a
                 person at this computer limits it. Counts at once, without a restart.
  install-release  Review or install an authenticated Vrooli release
  recover-runtime  Return to the retained, verified Windows runtime

Run "vrooli node join --help" for join flags.
`

func (app *App) runNodeCommand(ctx *AppContext, args []string) error {
	if ctx.managed && (len(args) == 0 || args[0] == "help" || slices.Contains(args, "--help") || slices.Contains(args, "-h")) {
		_, err := fmt.Fprint(ctx.Stdout, managedHelp)
		return err
	}
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		_, err := fmt.Fprint(ctx.Stdout, nodeHelpText)
		return err
	}
	switch args[0] {
	case "plan":
		return app.runNodePlan(ctx, args[1:])
	case "join":
		return app.runNodeJoin(ctx, args[1:])
	case "status":
		return app.runNodeStatus(ctx, args[1:])
	case "limit":
		return app.runNodeLimit(ctx, args[1:])
	case "disconnect":
		return app.runNodeDisconnect(ctx, args[1:])
	case "recover-runtime":
		return app.runNodeRecoverRuntime(ctx, args[1:])
	case "install-release":
		return app.runNodeInstallRelease(ctx, args[1:])
	default:
		return clipolicy.UsageErrorf("node", "unsupported node subcommand %q (supported: plan, join, status, limit, install-release, recover-runtime)", args[0])
	}
}

func (app *App) nodeRuntime(ctx *AppContext) nodebootstrap.Runtime {
	rt := nodebootstrap.DefaultRuntime()
	rt.RequireControllerFlag = ctx.managed
	rt.Stdout = ctx.Stdout
	rt.Stderr = ctx.Stderr
	rt.Stdin = ctx.Stdin
	if ctx.app != nil && ctx.app.HomeDirFn != nil {
		if home, err := ctx.HomeDir(); err == nil && strings.TrimSpace(home) != "" {
			rt.Home = home
		}
	}
	return rt
}

const nodePlanHelpText = `Preview what a node join will attempt without executing it.

Usage:
  vrooli node plan [--json] [join options]

Accepts the same flags, environment defaults, and saved join intent as
"vrooli node join". The plan reports the resolved platform, setup profile and
low-resource posture, source mode, pairing mode, native service manager, the
canonical ordered bootstrap steps (with static skip reasons), prerequisites,
expected artifacts, and warnings. It runs no commands and writes no files.

Run "vrooli node join --help" for the complete flag surface.
`

func (app *App) runNodePlan(ctx *AppContext, args []string) error {
	rt := app.nodeRuntime(ctx)
	jsonOutput := ctx.Globals.JSON
	filtered := make([]string, 0, len(args))
	for _, arg := range args {
		switch arg {
		case "-h", "--help":
			_, err := fmt.Fprint(ctx.Stdout, nodePlanHelpText)
			return err
		case "--json":
			jsonOutput = true
		default:
			filtered = append(filtered, arg)
		}
	}
	plan, err := nodebootstrap.PlanOptions(filtered, rt)
	if err != nil {
		if errors.Is(err, nodebootstrap.ErrHelp) {
			_, writeErr := fmt.Fprint(ctx.Stdout, ctx.nodeUsage())
			return writeErr
		}
		_, _ = fmt.Fprintf(ctx.Stderr, "node plan: %v\n", err)
		_, _ = fmt.Fprint(ctx.Stderr, ctx.nodeUsage())
		return rootcli.ExitCodeError{Code: nodebootstrap.ExitUsage, Silent_: true}
	}
	if jsonOutput {
		encoded, marshalErr := json.MarshalIndent(plan, "", "  ")
		if marshalErr != nil {
			return marshalErr
		}
		_, err = fmt.Fprintln(ctx.Stdout, string(encoded))
		return err
	}
	_, err = fmt.Fprint(ctx.Stdout, nodebootstrap.RenderNodePlan(plan))
	return err
}

func (app *App) runNodeJoin(ctx *AppContext, args []string) error {
	rt := app.nodeRuntime(ctx)
	err := nodebootstrap.RunOptions(ctx.OperationContext(), args, rt)
	if err == nil {
		return nil
	}
	if errors.Is(err, nodebootstrap.ErrHelp) {
		_, writeErr := fmt.Fprint(ctx.Stdout, ctx.nodeUsage())
		return writeErr
	}
	var exitErr *nodebootstrap.ExitError
	if errors.As(err, &exitErr) {
		return rootcli.ExitCodeError{Code: exitErr.Code, Silent_: true}
	}
	_, _ = fmt.Fprintf(ctx.Stderr, "error: %v\n", err)
	_, _ = fmt.Fprint(ctx.Stderr, ctx.nodeUsage())
	return rootcli.ExitCodeError{Code: nodebootstrap.ExitUsage, Silent_: true}
}

// callerIsAgent is why the caller counts as an agent, or empty for a person.
var callerIsAgent = agentscope.CallerSessionEvidence

func requireLocalPerson(action string) error {
	if os.Getenv(nodestate.CarriedEnv) != "" {
		return fmt.Errorf("only a person at this computer can %s. This command came from another computer", action)
	}
	if why := callerIsAgent(); why != "" {
		return fmt.Errorf("only a person at this computer can %s (%s)", action, why)
	}
	return nil
}

// runNodeLimit shows or changes what the first computer may do here. Only a
// person at this computer changes it: not an agent, and not the first computer.
func (app *App) runNodeLimit(ctx *AppContext, args []string) error {
	if ctx.managed {
		_, err := fmt.Fprintf(ctx.Stdout, "%s: The controller can request approved inventory checks. It cannot change this computer or control the desktop.\n", nodestate.LevelLook)
		return err
	}
	rt := app.nodeRuntime(ctx)
	stateDir, level := nodebootstrap.StateDirFromRuntime(rt), ""
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "--state-dir" && i+1 < len(args):
			i++
			stateDir = args[i]
		case strings.HasPrefix(arg, "--state-dir="):
			stateDir = strings.TrimPrefix(arg, "--state-dir=")
		case strings.HasPrefix(arg, "-") || level != "":
			return clipolicy.UsageErrorf("node limit", "unknown argument %q", arg)
		default:
			level = arg
		}
	}
	stateDir = nodebootstrap.ExpandHome(stateDir, rt.Home)
	if level != "" {
		if err := requireLocalPerson("change its limit"); err != nil {
			return err
		}
		if err := nodestate.LimitAccess(stateDir, level, nodebootstrap.CurrentUserName(), rt.Now()); err != nil {
			return err
		}
	}
	allowed, err := nodestate.AllowedLevel(stateDir)
	if err != nil {
		_, _ = fmt.Fprintln(ctx.Stderr, err)
	}
	_, err = fmt.Fprintf(ctx.Stdout, "%s: %s\n", allowed, nodebootstrap.LevelInWords(allowed))
	return err
}

func (app *App) runNodeStatus(ctx *AppContext, args []string) error {
	rt := app.nodeRuntime(ctx)
	stateDir := nodebootstrap.StateDirFromRuntime(rt)
	jsonOutput := ctx.Globals.JSON
	checkOnly := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-h" || arg == "--help":
			_, err := fmt.Fprint(ctx.Stdout, nodeHelpText)
			return err
		case arg == "--json":
			jsonOutput = true
		case arg == "--check":
			checkOnly = true
		case arg == "--state-dir":
			if i+1 >= len(args) {
				return clipolicy.UsageErrorf("node status", "missing value for --state-dir")
			}
			i++
			stateDir = args[i]
		case strings.HasPrefix(arg, "--state-dir="):
			stateDir = strings.TrimPrefix(arg, "--state-dir=")
		default:
			return clipolicy.UsageErrorf("node status", "unknown argument %q", arg)
		}
	}
	stateDir = nodebootstrap.ExpandHome(stateDir, rt.Home)
	status, err := nodebootstrap.InspectNodeStatus(stateDir, rt.Now(), nodebootstrap.NodeInspectOptions{
		Home: rt.Home,
		GOOS: rt.GOOS,
	})
	if err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "node status: %v\n", err)
		return rootcli.ExitCodeError{Code: 1, Silent_: true}
	}
	if jsonOutput {
		encoded, marshalErr := json.MarshalIndent(status, "", "  ")
		if marshalErr != nil {
			return marshalErr
		}
		_, err = fmt.Fprintln(ctx.Stdout, string(encoded))
		if err == nil && checkOnly && !status.Healthy {
			return rootcli.ExitCodeError{Code: 1, Silent_: true}
		}
		return err
	}
	state := status.State
	if state == "" {
		state = "unknown"
	}
	freshness := ""
	if status.State == "connected" {
		if status.Fresh {
			freshness = " (fresh)"
		} else {
			freshness = " (stale)"
		}
	}
	pairing := "unpaired"
	if status.PairingComplete {
		pairing = "paired"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Node state: %s%s\n", state, freshness)
	nodeID := status.NodeID
	if nodeID == "" {
		nodeID = "-"
	}
	fmt.Fprintf(&b, "Node ID: %s (%s)\n", nodeID, pairing)
	if status.NodeName != "" {
		fmt.Fprintf(&b, "Node name: %s\n", status.NodeName)
	}
	if status.SetupProfile != "" {
		fmt.Fprintf(&b, "Setup profile: %s\n", status.SetupProfile)
	}
	if status.Release != nil {
		label := status.Release.Version
		var details []string
		if status.Release.Channel != "" {
			details = append(details, status.Release.Channel)
		}
		if status.Release.Revision != "" {
			revision := status.Release.Revision
			if len(revision) > 12 {
				revision = revision[:12]
			}
			if status.Release.Dirty {
				revision += "+dirty"
			}
			details = append(details, "revision "+revision)
		}
		if len(details) > 0 {
			label += " (" + strings.Join(details, ", ") + ")"
		}
		fmt.Fprintf(&b, "Installed release: %s\n", label)
	}
	if status.ControlPlaneURL != "" {
		fmt.Fprintf(&b, "Control plane: %s\n", status.ControlPlaneURL)
	}
	if status.UpdatedAt != "" {
		fmt.Fprintf(&b, "Status updated: %s\n", status.UpdatedAt)
	}
	if status.LastConnectedAt != "" {
		fmt.Fprintf(&b, "Last connected: %s\n", status.LastConnectedAt)
	}
	if status.Detail != "" {
		fmt.Fprintf(&b, "Detail: %s\n", status.Detail)
	}
	if status.LastJoinOutcome != "" {
		lastJoin := status.LastJoinOutcome
		if status.LastJoinAt != "" {
			lastJoin += " at " + status.LastJoinAt
		}
		fmt.Fprintf(&b, "Last join: %s\n", lastJoin)
		if status.LastJoinDetail != "" {
			fmt.Fprintf(&b, "Last join detail: %s\n", status.LastJoinDetail)
		}
	}
	if status.SourceRoot != "" {
		fmt.Fprintf(&b, "Source root: %s\n", status.SourceRoot)
	}
	fmt.Fprintf(&b, "State dir: %s\n", status.StateDir)
	fmt.Fprintf(&b, "Status file: %s\n", status.StatusFile)
	health := "unhealthy"
	if status.Healthy {
		health = "healthy"
	}
	fmt.Fprintf(&b, "Node health: %s\n", health)
	if len(status.Checks) > 0 {
		fmt.Fprintln(&b, "Checks:")
		for _, check := range status.Checks {
			fmt.Fprintf(&b, "  [%s] %s: %s\n", check.Status, check.ID, check.Detail)
		}
	}
	if len(status.NextSteps) > 0 {
		fmt.Fprintln(&b, "Next steps:")
		for _, step := range status.NextSteps {
			fmt.Fprintf(&b, "  - %s\n", step)
		}
	}
	_, err = fmt.Fprint(ctx.Stdout, b.String())
	if err == nil && checkOnly && !status.Healthy {
		return rootcli.ExitCodeError{Code: 1, Silent_: true}
	}
	return err
}

const nodeInstallReleaseHelpBase = `Install an authenticated Vrooli release bundle.

The focused installer shims verify the signed release manifest and the
downloaded Vrooli binary, then invoke this command with those verified files.
It installs the CLI, optional Bridge node bundle, managed-service artifacts,
matching source tree, and optionally runs setup.

Usage:
  vrooli node install-release --release-base-url URL --manifest PATH --signature PATH \
    --public-key PATH --binary PATH [--sidecar PATH] [options]

Options:
  --runtime-target OS/ARCH  Select the independently installed Windows runtime (windows/amd64)
  --release-tag vX.Y.Z   Pin the runtime to this fixed clean release
  --runtime-files DIR    Use local signed release files instead of --release-base-url
  --review-runtime       Return a JSON plan without installing anything
  --reviewed-sha256 HEX  Confirm the digest of that exact plan
  --repair-runtime       Restore the selected fixed release if its installed bytes are damaged (review both times)
  --install-dir DIR      Install the CLI here (default: $VROOLI_INSTALL_DIR or ~/.vrooli/bin)
  --no-source            Install only binaries/artifacts, not the source archive
  --no-resources         Skip prebuilt managed-service resource artifacts
  --cli-only             Install only the Vrooli CLI (used by source-build bootstrap)
  --run-setup            Run the installed CLI's setup against the installed source
  --profile NAME         {PROFILE_HELP} (also controls the release artifact footprint)
`

func nodeInstallReleaseHelpText() string {
	return strings.Replace(nodeInstallReleaseHelpBase, "{PROFILE_HELP}", projectsetup.ProfileFlagDescription(), 1)
}

func (app *App) runNodeInstallRelease(ctx *AppContext, args []string) error {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			_, err := fmt.Fprint(ctx.Stdout, nodeInstallReleaseHelpText())
			return err
		}
	}
	opts := releaseinstall.Options{
		InstallDir:          strings.TrimSpace(os.Getenv("VROOLI_INSTALL_DIR")),
		SourceDir:           strings.TrimSpace(os.Getenv("VROOLI_SOURCE_DIR")),
		ResourceArtifactDir: strings.TrimSpace(os.Getenv("VROOLI_RESOURCE_ARTIFACT_DIR")),
		InstallSource:       os.Getenv("VROOLI_INSTALL_SOURCE") != "0",
		NoPathUpdate:        os.Getenv("VROOLI_NO_PATH_UPDATE") == "1",
		Stdout:              ctx.Stdout,
		Stderr:              ctx.Stderr,
		Stdin:               ctx.Stdin,
	}
	if ctx.app != nil && ctx.app.HomeDirFn != nil {
		if home, err := ctx.HomeDir(); err == nil {
			opts.Home = strings.TrimSpace(home)
		}
	}
	profile := ""
	parseValue := func(index *int, arg, name string) (string, error) {
		if value, ok := strings.CutPrefix(arg, name+"="); ok {
			return value, nil
		}
		if *index+1 >= len(args) {
			return "", clipolicy.UsageErrorf("node install-release", "missing value for %s", name)
		}
		(*index)++
		return args[*index], nil
	}
	runtime := runtimeFlags{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		ok, err := runtime.consume(arg, func(name string) (string, error) { return parseValue(&i, arg, name) })
		if err != nil {
			return err
		}
		if ok {
			continue
		}
		switch {
		case arg == "--no-source":
			opts.InstallSource = false
		case arg == "--no-resources":
			opts.NoResources = true
		case arg == "--cli-only":
			opts.CLIOnly = true
		case arg == "--run-setup":
			opts.RunSetup = true
		case arg == "--release-base-url" || strings.HasPrefix(arg, "--release-base-url="):
			value, err := parseValue(&i, arg, "--release-base-url")
			if err != nil {
				return err
			}
			opts.ReleaseBaseURL = value
		case arg == "--manifest" || strings.HasPrefix(arg, "--manifest="):
			value, err := parseValue(&i, arg, "--manifest")
			if err != nil {
				return err
			}
			opts.ManifestPath = value
		case arg == "--signature" || strings.HasPrefix(arg, "--signature="):
			value, err := parseValue(&i, arg, "--signature")
			if err != nil {
				return err
			}
			opts.SignaturePath = value
		case arg == "--public-key" || strings.HasPrefix(arg, "--public-key="):
			value, err := parseValue(&i, arg, "--public-key")
			if err != nil {
				return err
			}
			opts.PublicKeyPath = value
		case arg == "--binary" || strings.HasPrefix(arg, "--binary="):
			value, err := parseValue(&i, arg, "--binary")
			if err != nil {
				return err
			}
			opts.BinaryPath = value
		case arg == "--sidecar" || strings.HasPrefix(arg, "--sidecar="):
			value, err := parseValue(&i, arg, "--sidecar")
			if err != nil {
				return err
			}
			opts.SidecarPath = value
		case arg == "--install-dir" || strings.HasPrefix(arg, "--install-dir="):
			value, err := parseValue(&i, arg, "--install-dir")
			if err != nil {
				return err
			}
			opts.InstallDir = value
		case arg == "--source-dir" || strings.HasPrefix(arg, "--source-dir="):
			value, err := parseValue(&i, arg, "--source-dir")
			if err != nil {
				return err
			}
			opts.SourceDir = value
		case arg == "--profile" || strings.HasPrefix(arg, "--profile="):
			value, err := parseValue(&i, arg, "--profile")
			if err != nil {
				return err
			}
			profile = value
		default:
			return clipolicy.UsageErrorf("node install-release", "unknown argument %q", arg)
		}
	}
	if strings.TrimSpace(profile) != "" {
		resolved, err := projectsetup.ResolveProfile(profile)
		if err != nil {
			return clipolicy.UsageErrorf("node install-release", "%v", err)
		}
		opts.Profile = resolved.Name
	}
	if opts.Home != "" {
		opts.InstallDir = nodebootstrap.ExpandHome(opts.InstallDir, opts.Home)
		opts.SourceDir = nodebootstrap.ExpandHome(opts.SourceDir, opts.Home)
		opts.ResourceArtifactDir = nodebootstrap.ExpandHome(opts.ResourceArtifactDir, opts.Home)
	}
	if opts.CLIOnly {
		opts.InstallSource = false
	}
	if err := runtime.apply(&opts); err != nil {
		return err
	}
	result, err := releaseinstall.Install(ctx.OperationContext(), opts)
	if opts.Runtime != nil && result.Plan != nil {
		if writeErr := writeRuntimeResult(ctx, result, err == nil && !opts.Runtime.ReviewOnly); writeErr != nil {
			return errors.Join(err, writeErr)
		}
	}
	if err == nil {
		return nil
	}
	var setupExit *releaseinstall.SetupExitError
	if errors.As(err, &setupExit) {
		return rootcli.ExitCodeError{Code: setupExit.Code, Silent_: true}
	}
	_, _ = fmt.Fprintf(ctx.Stderr, "node install-release: %v\n", err)
	return rootcli.ExitCodeError{Code: 1, Silent_: true}
}
