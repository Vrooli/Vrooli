package vroolicli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/vrooli/vrooli/internal/cli/clipolicy"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/nodebootstrap"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	projectsetup "github.com/vrooli/vrooli/internal/setup"
)

const nodeHelpText = `Vrooli Node Commands

Provision and inspect this machine as a Vrooli Bridge fleet node.

Usage:
  vrooli node join --control-plane-url URL [options]
  vrooli node status [--state-dir DIR] [--json]
  vrooli node install-release --release-base-url URL --manifest PATH --signature PATH --public-key PATH --binary PATH [options]

Subcommands:
  join           Join this machine to a Bridge control plane (setup, pairing, service, online verification)
  status         Show local node state, pairing files, and node-status freshness without contacting the control plane
  install-release  Install an already-authenticated Vrooli release bundle (used by the installer shims)

Run "vrooli node join --help" for join flags.
`

func (app *App) runNodeCommand(ctx *AppContext, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		_, err := fmt.Fprint(ctx.Stdout, nodeHelpText)
		return err
	}
	switch args[0] {
	case "join":
		return app.runNodeJoin(ctx, args[1:])
	case "status":
		return app.runNodeStatus(ctx, args[1:])
	case "install-release":
		return app.runNodeInstallRelease(ctx, args[1:])
	default:
		return clipolicy.UsageErrorf("node", "unsupported node subcommand %q (supported: join, status, install-release)", args[0])
	}
}

func (app *App) nodeRuntime(ctx *AppContext) nodebootstrap.Runtime {
	rt := nodebootstrap.DefaultRuntime()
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

func (app *App) runNodeJoin(ctx *AppContext, args []string) error {
	rt := app.nodeRuntime(ctx)
	err := nodebootstrap.RunOptions(ctx.OperationContext(), args, rt)
	if err == nil {
		return nil
	}
	if errors.Is(err, nodebootstrap.ErrHelp) {
		_, writeErr := fmt.Fprint(ctx.Stdout, nodebootstrap.UsageText())
		return writeErr
	}
	var exitErr *nodebootstrap.ExitError
	if errors.As(err, &exitErr) {
		return rootcli.ExitCodeError{Code: exitErr.Code, Silent_: true}
	}
	_, _ = fmt.Fprintf(ctx.Stderr, "error: %v\n", err)
	_, _ = fmt.Fprint(ctx.Stderr, nodebootstrap.UsageText())
	return rootcli.ExitCodeError{Code: nodebootstrap.ExitUsage, Silent_: true}
}

func (app *App) runNodeStatus(ctx *AppContext, args []string) error {
	rt := app.nodeRuntime(ctx)
	stateDir := nodebootstrap.StateDirFromRuntime(rt)
	jsonOutput := ctx.Globals.JSON
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-h" || arg == "--help":
			_, err := fmt.Fprint(ctx.Stdout, nodeHelpText)
			return err
		case arg == "--json":
			jsonOutput = true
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
	status, err := nodebootstrap.ReadNodeStatus(stateDir, rt.Now())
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
	fmt.Fprintf(&b, "State dir: %s\n", status.StateDir)
	fmt.Fprintf(&b, "Status file: %s\n", status.StatusFile)
	_, err = fmt.Fprint(ctx.Stdout, b.String())
	return err
}

const nodeInstallReleaseHelpText = `Install an authenticated Vrooli release bundle.

The focused installer shims verify the signed release manifest and the
downloaded Vrooli binary, then invoke this command with those verified files.
It installs the CLI, optional Bridge node bundle, managed-service artifacts,
matching source tree, and optionally runs setup.

Usage:
  vrooli node install-release --release-base-url URL --manifest PATH --signature PATH \
    --public-key PATH --binary PATH [--sidecar PATH] [options]

Options:
  --install-dir DIR      Install the CLI here (default: $VROOLI_INSTALL_DIR or ~/.vrooli/bin)
  --no-source            Install only binaries/artifacts, not the source archive
  --cli-only             Install only the Vrooli CLI (used by source-build bootstrap)
  --run-setup            Run the installed CLI's setup against the installed source
  --profile NAME         Canonical setup profile (development|production|minimal; aliases accepted)
`

func (app *App) runNodeInstallRelease(ctx *AppContext, args []string) error {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			_, err := fmt.Fprint(ctx.Stdout, nodeInstallReleaseHelpText)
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
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--no-source":
			opts.InstallSource = false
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
	if opts.CLIOnly {
		opts.InstallSource = false
	}
	_, err := releaseinstall.Install(ctx.OperationContext(), opts)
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
