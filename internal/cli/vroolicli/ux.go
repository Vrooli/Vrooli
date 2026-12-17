package vroolicli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cli/topcli"
	"github.com/vrooli/vrooli/internal/shell"
)

const uxReportOwner = "packages/api-base/dist/experience/cli.js"

const uxCorrectionsHelp = `Review a private correction through its authorized UI Health inbox.

  vrooli ux corrections list --owner <scenario>
  vrooli ux corrections read --owner <scenario> --id <correction-id> --json
  vrooli ux corrections ack  --owner <scenario> --id <correction-id> --event-sha256 <digest>

List shows receipt metadata. Read returns the exact correction in private JSON.
After reviewing, use the digest from that receipt to acknowledge it for your actor.
Acknowledgement records review. Keep the correction text and evidence in its private owner store.

Run a subcommand with --help for UI Health’s full arguments.
`

func (app *App) runUXCommand(ctx *AppContext, args []string) error {
	if len(args) == 0 || isUXHelp(args[0]) {
		_, err := fmt.Fprintln(commandStdout(ctx), topcli.UXHelpText())
		return err
	}
	if args[0] == "corrections" && (len(args) == 1 || len(args) == 2 && isUXHelp(args[1])) {
		_, err := fmt.Fprint(commandStdout(ctx), uxCorrectionsHelp)
		return err
	}
	switch args[0] {
	case "report", "trace", "doctor":
		return app.runUXEvidence(ctx, args[0], args[1:])
	case "timeline":
		return app.runUXTimeline(ctx, args[1:])
	case "check":
		return app.runUXCheck(ctx, args[1:])
	default:
		for _, route := range topcli.UXOwnerRoutes() {
			if route.Verb == args[0] {
				return app.runUXOwner(ctx, route, args[1:])
			}
		}
		return rootcli.UsageErrorf("ux", "unsupported subcommand %q; run `vrooli ux --help` for available routes", args[0])
	}
}

func (app *App) runUXCheck(ctx *AppContext, args []string) error {
	if len(args) == 0 || isUXHelp(args[0]) {
		_, err := fmt.Fprintln(commandStdout(ctx), topcli.UXCheckHelpText())
		return err
	}
	if args[0] == "regions" && (len(args) == 1 || isUXHelp(args[1])) {
		_, err := fmt.Fprint(commandStdout(ctx), topcli.UXRegionsHelp)
		return err
	}
	routes := topcli.UXCheckRoutes()
	for _, route := range routes {
		if args[0] == route.Verb {
			return app.runUXOwner(ctx, route, args[1:])
		}
	}
	return app.runUXOwner(ctx, routes[0], args)
}

func isUXHelp(arg string) bool {
	return arg == "help" || arg == "-h" || arg == "--help"
}

func (app *App) runUXOwner(ctx *AppContext, route topcli.UXOwnerRoute, args []string) error {
	executable, err := app.LookPathFn(route.Command)
	if err != nil {
		return rootcli.ExitCodeError{Code: 127, Message: fmt.Sprintf("UX %s requires %s: %v", route.Verb, route.Command, err)}
	}
	owner := route.Owner
	if route.Command == "node" {
		// Resolve the script against the repository, preserving the caller's
		// working directory for both the source and preview paths.
		root, err := app.uxRoot(ctx)
		if err != nil {
			return err
		}
		owner = []string{filepath.Join(root, filepath.FromSlash(owner[0]))}
	}
	if route.Verb == "corrections" && len(args) > 0 {
		switch args[0] {
		case "list", "read", "ack":
			owner = []string{"corrections", args[0]}
			args = args[1:]
		}
	}
	ownerArgs := append(append([]string(nil), owner...), args...)
	if ctx.Globals.JSON && !rootcli.ContainsArg(args, "--json") {
		ownerArgs = append(ownerArgs, "--json")
	}
	return app.runUXSubprocess(ctx, executable, ownerArgs, "")
}

func (app *App) uxRoot(ctx *AppContext) (string, error) {
	if root := strings.TrimSpace(ctx.Root); root != "" {
		return root, nil
	}
	return app.resolveRoot()
}

func (app *App) runUXEvidence(ctx *AppContext, operation string, args []string) error {
	root, err := app.uxRoot(ctx)
	if err != nil {
		return fmt.Errorf("resolve Vrooli root for UX evidence: %w", err)
	}
	owner := filepath.Join(root, filepath.FromSlash(uxReportOwner))
	info, err := os.Stat(owner)
	if err != nil || !info.Mode().IsRegular() {
		if err == nil {
			err = fmt.Errorf("not a regular file")
		}
		return rootcli.ExitCodeError{Code: 127, Message: fmt.Sprintf("UX evidence owner is unavailable at %s: %v (build @vrooli/api-base first)", owner, err)}
	}
	node, err := app.LookPathFn("node")
	if err != nil {
		return rootcli.ExitCodeError{Code: 127, Message: fmt.Sprintf("UX evidence owner requires Node.js: %v", err)}
	}
	ownerArgs := []string{owner, operation}
	// The root parser consumes these flags before this handler runs. They also
	// belong to api-base's experience CLI, so preserve their owner-level behavior.
	if ctx.Globals.JSON && !rootcli.ContainsArg(args, "--json") {
		ownerArgs = append(ownerArgs, "--json")
	}
	if ctx.Globals.Quiet && !rootcli.ContainsArg(args, "--quiet") && !rootcli.ContainsArg(args, "-q") {
		ownerArgs = append(ownerArgs, "--quiet")
	}
	ownerArgs = append(ownerArgs, args...)
	return app.runUXSubprocess(ctx, node, ownerArgs, root)
}

func (app *App) runUXSubprocess(ctx *AppContext, executable string, args []string, dir string) error {
	err := app.RunScenarioSubprocess(shell.Spec{
		Context: ctx.OperationContext(),
		Name:    executable,
		Args:    args,
		Dir:     dir,
		Stdin:   ctx.Stdin,
		Stdout:  ctx.Stdout,
		Stderr:  ctx.Stderr,
	})
	if err == nil {
		return nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return rootcli.ExitCodeError{Code: exitErr.ExitCode(), Silent_: true}
	}
	return err
}
