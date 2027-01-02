package capacitycli

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/vrooli/api-core/schedule"
	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	"github.com/vrooli/vrooli/internal/cli/clipolicy"
	"github.com/vrooli/vrooli/internal/cliout"
)

func ParseMaintenanceRequest(args []string) (capacityapp.MaintenanceRequest, error) {
	const command = "vrooli capacity maintenance"
	parsed, err := parse(CommandMaintenance, command, args)
	if err != nil {
		return capacityapp.MaintenanceRequest{}, err
	}
	req := capacityapp.MaintenanceRequest{Action: parsed.Positionals[0], Path: parsed.FlagValue("--file")}
	switch req.Action {
	case "status", "clear":
		if parsed.HasFlag("--start") || parsed.HasFlag("--end") || parsed.HasFlag("--allow-interactive") || parsed.HasFlag("--unload-idle") {
			return req, clipolicy.UsageErrorf(command, "window options require set")
		}
	case "set":
		req.Window.AllowInteractive = parsed.HasFlag("--allow-interactive")
		for _, value := range parsed.FlagValues("--unload-idle") {
			resource, model, ok := strings.Cut(value, "=")
			if !ok || resource == "" || model == "" {
				return req, clipolicy.UsageErrorf(command, "--unload-idle requires resource=model")
			}
			req.Window.IdleModels = append(req.Window.IdleModels, schedule.IdleModel{Resource: resource, Model: model})
		}
		req.Window.Start, err = time.Parse(time.RFC3339, parsed.FlagValue("--start"))
		if err != nil {
			return req, clipolicy.UsageErrorf(command, "--start requires an RFC3339 timestamp")
		}
		req.Window.End, err = time.Parse(time.RFC3339, parsed.FlagValue("--end"))
		if err != nil {
			return req, clipolicy.UsageErrorf(command, "--end requires an RFC3339 timestamp")
		}
	default:
		return req, clipolicy.UsageErrorf(command, "expected status, set or clear")
	}
	return req, nil
}

func RenderMaintenance(w io.Writer, format cliout.Format, out capacityapp.MaintenanceOutput) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, out) }, func(w io.Writer) error {
		if out.Window == nil {
			_, err := fmt.Fprintf(w, "No compute maintenance window at %s\n", out.Path)
			return err
		}
		_, err := fmt.Fprintf(w, "Compute maintenance %s to %s (active=%t, allow_interactive=%t)\n  %s\n",
			out.Window.Start.Format(time.RFC3339), out.Window.End.Format(time.RFC3339), out.Window.Active, out.Window.AllowInteractive, out.Path)
		if err != nil {
			return err
		}
		for _, target := range out.Window.IdleModels {
			if _, err := fmt.Fprintf(w, "  release idle model %s=%s\n", target.Resource, target.Model); err != nil {
				return err
			}
		}
		return nil
	})
}
