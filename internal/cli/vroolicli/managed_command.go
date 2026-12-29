package vroolicli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/nodebootstrap"
)

const managedHelp = `Vrooli for Windows

This installation connects this computer to a Bridge controller. Its access
is fixed at look-only. It supports inventory checks and does not allow
desktop control, software provisioning or access to stored credentials.

  vrooli node plan --control-plane-url URL --limit look-only
  vrooli node join --control-plane-url URL --limit look-only
  vrooli node status [--check] [--json]
  vrooli node limit
  vrooli host inventory --json
  vrooli node disconnect [--reviewed-sha256 SHA256]
  vrooli node recover-runtime --from CURRENT_MANIFEST_SHA256 --to PREVIOUS_MANIFEST_SHA256

Review the plan before joining. Approve only when the words agree on both
computers. Joining registers a background task for this Windows account.
Disconnect previews removal of that task. Confirm only the reviewed digest.
This keeps the pairing and saved work. Revoke access on the controller.
`

// RunManaged uses the ordinary parser, policy, handlers and output contracts.
// The independent installation does not own a source tree or a developer
// setup. A command cannot select this mode with an argument or environment.
func (app *App) RunManaged(args []string, stdout, stderr io.Writer) int {
	return app.runner(true).Run(args, stdout, stderr)
}

func managedCommand(parsed rootcli.ParsedArgs) error {
	args := parsed.Args
	switch parsed.Command {
	case "help", "version":
		return nil
	case "host":
		if len(args) == 1 && args[0] == "inventory" {
			return nil
		}
	case "node":
		if len(args) == 0 {
			return nil
		}
		switch args[0] {
		case "help", "-h", "--help", "recover-runtime":
			return nil
		case "status", "plan", "join", "disconnect":
			if os.Getenv("BRIDGE_AGENT_STATE_DIR") != "" {
				return errors.New("remove the BRIDGE_AGENT_STATE_DIR override to use this account's connection")
			}
			for _, arg := range args[1:] {
				if name, _, _ := strings.Cut(arg, "="); name == "--state-dir" {
					return errors.New("this connection uses the current account's private state folder")
				}
			}
			return nil
		case "limit":
			if len(args) == 1 {
				return nil
			}
			return errors.New("access for this connection is fixed at look-only")
		}
	}
	return fmt.Errorf("%q is unavailable in this installed connection. Run vrooli --help for supported commands", parsed.Command)
}

func (ctx *AppContext) nodeUsage() string {
	if ctx.managed {
		return managedHelp
	}
	return nodebootstrap.UsageText()
}
