// Package cmdrunner declares the seam for executing local control-plane
// commands (resource operations, including cloudflared restarts). Production wires
// cmdrunner.Default, which shells out via exec.CommandContext; tests
// substitute testutil/mocks.FakeCmdRunner to assert the exact argv and
// stub output without touching the host.
//
// The tunnel, config, and recovery domains all actuate the host through
// this one boundary — querying and changing managed-resource state — so it is
// declared once here rather than reinvented per domain.
package cmdrunner

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Runner executes a system command and returns its combined output.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

var scenarioID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// Default only accepts complete lifecycle and listener inspection operations.
// A caller cannot add flags or substitute an executable path.
func Default(ctx context.Context, name string, args ...string) ([]byte, error) {
	argv := command(name, args)
	if argv == nil {
		return nil, fmt.Errorf("unsupported tunnel manager command %q", name)
	}
	return exec.CommandContext(ctx, argv[0], argv[1:]...).CombinedOutput()
}

// Construct commands from fixed executables and flags. Only validated
// scenario identifiers, listener ports and process IDs vary.
func command(name string, args []string) []string {
	switch name {
	case "vrooli":
		return lifecycleCommand(args)
	case "lsof":
		return listenerCommand(args)
	case "ps":
		if len(args) == 6 && args[0] == "-p" && slices.Equal(args[2:], []string{"-o", "lstart=", "-o", "comm="}) {
			if pid := positive(args[1], 31); pid != "" {
				return []string{"ps", "-p", pid, "-o", "lstart=", "-o", "comm="}
			}
		}
	}
	return nil
}

func positive(s string, bits int) string {
	n, err := strconv.ParseUint(s, 10, bits)
	if err != nil || n == 0 {
		return ""
	}
	return strconv.FormatUint(n, 10)
}

func lifecycleCommand(args []string) []string {
	switch {
	case slices.Equal(args, []string{"resource", "status", "cloudflared", "--json"}):
		return []string{"vrooli", "resource", "status", "cloudflared", "--json"}
	case slices.Equal(args, []string{"resource", "restart", "cloudflared"}):
		return []string{"vrooli", "resource", "restart", "cloudflared"}
	case len(args) == 3 && args[0] == "scenario":
		id := scenarioID.FindString(args[2])
		if id == "" {
			return nil
		}
		switch args[1] {
		case "restart":
			return []string{"vrooli", "scenario", "restart", id}
		case "wait":
			return []string{"vrooli", "scenario", "wait", id}
		}
	}
	return nil
}
func listenerCommand(args []string) []string {
	if len(args) == 4 && args[0] == "-nP" && slices.Equal(args[2:], []string{"-sTCP:LISTEN", "-Fpn"}) {
		raw, ok := strings.CutPrefix(args[1], "-iTCP:")
		if port := positive(raw, 16); ok && port != "" {
			return []string{"lsof", "-nP", "-iTCP:" + port, "-sTCP:LISTEN", "-Fpn"}
		}
	}
	return nil
}
