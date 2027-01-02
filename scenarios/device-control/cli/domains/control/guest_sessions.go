package control

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
)

// deviceGuestOpenCommand boots a persistent isolated Android guest on the node
// under a Bridge-confirmed reach token so a remote control plane can drive it
// through the normal device verbs (D-073).
func deviceGuestOpenCommand(core *cliapp.ScenarioApp) cliapp.Command {
	return command("guest-open", "Open a persistent node-side isolated Android guest under a Bridge-confirmed reach", cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "reach", Required: true, Description: "reach identifier held with Bridge for this guest"}},
		Flags: []cliapp.Flag{
			{Name: "lease", Required: true, Description: "Bridge-confirmed reach token"},
			{Name: "actor", Default: "cli", Description: "lease actor"},
		},
	}, func(ctx cliapp.RunContext) error {
		body, err := json.Marshal(map[string]any{
			"reach_id": ctx.Positional("reach"), "actor": ctx.Flag("actor"), "lease_token": ctx.Flag("lease"),
		})
		if err != nil {
			return err
		}
		data, err := core.APIClient.WithTimeout(170*time.Second).Request(http.MethodPost, core.APIPath("/routed-guests"), nil, body)
		if err != nil {
			return err
		}
		return emit(ctx, data, "Routed Android guest")
	})
}

func deviceGuestCloseCommand(core *cliapp.ScenarioApp) cliapp.Command {
	return command("guest-close", "Close a persistent node-side isolated Android guest", cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "reach", Required: true, Description: "reach identifier from guest-open"}},
		Flags: []cliapp.Flag{
			{Name: "lease", Required: true, Description: "Bridge-confirmed reach token"},
			{Name: "actor", Default: "cli", Description: "lease actor"},
		},
	}, func(ctx cliapp.RunContext) error {
		reach := strings.TrimSpace(ctx.Positional("reach"))
		body, err := json.Marshal(map[string]any{
			"actor": ctx.Flag("actor"), "lease_token": ctx.Flag("lease"),
		})
		if err != nil {
			return err
		}
		data, err := core.APIClient.WithTimeout(20*time.Second).Request(http.MethodPost, core.APIPath("/routed-guests/"+url.PathEscape(reach)+"/close"), nil, body)
		if err != nil {
			return err
		}
		return emit(ctx, data, "Routed Android guest")
	})
}

func deviceGuestStatusCommand(core *cliapp.ScenarioApp) cliapp.Command {
	return command("guest-status", "Report whether a routed Android guest is still alive", cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "reach", Required: true, Description: "reach identifier from guest-open"}},
		Flags: []cliapp.Flag{
			{Name: "lease", Required: true, Description: "Bridge-confirmed reach token"},
			{Name: "actor", Default: "cli", Description: "lease actor"},
		},
	}, func(ctx cliapp.RunContext) error {
		reach := strings.TrimSpace(ctx.Positional("reach"))
		body, err := json.Marshal(map[string]any{
			"actor": ctx.Flag("actor"), "lease_token": ctx.Flag("lease"),
		})
		if err != nil {
			return err
		}
		data, err := core.APIClient.WithTimeout(20*time.Second).Request(http.MethodPost, core.APIPath("/routed-guests/"+url.PathEscape(reach)+"/status"), nil, body)
		if err != nil {
			return err
		}
		return emit(ctx, data, "Routed Android guest")
	})
}
