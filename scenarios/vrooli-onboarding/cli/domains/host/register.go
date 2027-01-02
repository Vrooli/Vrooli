// Package host changes how this computer protects itself.
package host

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"vrooli-onboarding/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
)

// ManifestHandlers binds the host commands that are more than one call.
func ManifestHandlers(core *cliapp.ScenarioApp) map[string]cliapp.PrimitiveHandler {
	return map[string]cliapp.PrimitiveHandler{"host.set-config": cliapp.ExternalDelegation(func(ctx cliapp.RunContext) error {
		return setConfigValue(core, ctx.Flag("name"), ctx.Flag("key"), ctx.Flag("value-json"))
	})}
}

func setConfigValue(core *cliapp.ScenarioApp, name, key, valueJSON string) error {
	name, key, valueJSON = strings.TrimSpace(name), strings.TrimSpace(key), strings.TrimSpace(valueJSON)
	if name == "" || key == "" || valueJSON == "" {
		return fmt.Errorf("--name, --key, and --value-json are required")
	}
	var decoded any
	if err := json.Unmarshal([]byte(valueJSON), &decoded); err != nil {
		return fmt.Errorf("parse --value-json: %w", err)
	}
	permissionID := "onboarding/host-safeguard/" + name
	payload, err := json.Marshal(map[string]any{"config_key": key, "value": decoded})
	if err != nil {
		return err
	}
	if _, err := support.WriteCurrentPermission(core, permissionID, "vrooli-onboarding", "cli-host-safeguard", "host safeguard permission", nil, payload); err != nil {
		return err
	}
	return cliapp.RenderMutationReport(os.Stdout, cliapp.MutationReport{Result: []string{"Host safeguard configuration committed"}, NextCommand: []string{support.CLIName + " host list"}})
}
