package domains

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"

	"device-control/cli/domains/control"
	"device-control/cli/domains/verification"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

func CommandGroups(_ *cliapp.ScenarioApp) []cliapp.CommandGroup {
	return []cliapp.CommandGroup{{Title: "Studio", Commands: []cliapp.Command{studio()}}}
}

// studio is a convenience. Device Control works by itself in any browser on
// this machine, so this only finds the interface address and optionally opens it.
func studio() cliapp.Command {
	return cliapp.Command{
		Name:        "studio",
		Description: "Print the Device Control address, or open it with --open",
		Args:        cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "open", Bool: true, Description: "Open Device Control in the default browser"}}},
		RunCtx: func(run cliapp.RunContext) error {
			address, err := studioAddress(context.Background())
			if err != nil {
				return err
			}
			if run.BoolFlag("open") {
				if err := openBrowser(address); err != nil {
					return fmt.Errorf("open %s in a browser: %w", address, err)
				}
			}
			_, err = fmt.Fprintln(run.Stdout(), address)
			return err
		},
	}
}

func studioAddress(ctx context.Context) (string, error) {
	target := cliutil.ResolveShadowTarget("device-control")
	if os.Getenv("VROOLI_DESKTOP_MODE") == "true" {
		target = cliutil.BareScenarioName("device-control")
	}
	port := cliutil.LookupScenarioPort(ctx, target, "UI_PORT", cliutil.PortCachePolicy{})
	if !port.Resolved() {
		return "", fmt.Errorf("Device Control is not running; start it with `vrooli scenario start device-control`: %v", port.Err)
	}
	return "http://" + net.JoinHostPort("localhost", port.Port) + "/", nil
}

func openBrowser(address string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", address)
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", address)
	default:
		cmd = exec.Command("xdg-open", address)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func SubcommandGroups(core *cliapp.ScenarioApp, manifest *cliapp.Manifest) ([]cliapp.SubcommandGroup, error) {
	verify, err := verification.Group(manifest)
	if err != nil {
		return nil, err
	}
	return []cliapp.SubcommandGroup{verify, control.DesktopGroup(), control.Group(core), control.AuthGroup(core), control.StrategyGroup(core), control.SubstrateGroup(core), control.SessionGroup(core), control.FleetGroup(core), control.FlowGroup(core), control.BenchmarkGroup(core), control.AgentSessionGroup(core), control.SkillGroup(core), control.AuditGroup(core), control.AgentGroup(core), control.ConformanceGroup(core), control.PackGroup(core), control.BluetoothGroup(core)}, nil
}
