package ops

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
)

// Register builds the ops subcommand group. `list` is bound from the manifest
// to the OpsService.ListOperations Connect RPC; generated REST run operations
// use the manifest's handler-family bindings and argument declarations.
func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(core)
	bindings := map[string]func(cliapp.RunContext) error{
		"OpsService.ListOperations": h.list,
		"import-link":               h.importLink,
	}
	group, err := cliapp.LoadFromManifestWithHandlerFamilies(manifest, GroupName, bindings, map[string]cliapp.ManifestHandlerFamily{
		"ops-run": h.runFamily,
		"layers":  func(op string) (func(cliapp.RunContext) error, bool) { return h.layeredHandler(op), true },
	})
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("ops: load from manifest: %w", err)
	}
	return group, nil
}

func (h *handlers) runFamily(operation string) (func(cliapp.RunContext) error, bool) {
	for _, spec := range generatedRunSpecs {
		if spec.Op == operation {
			return h.run(spec), true
		}
	}
	return nil, false
}
