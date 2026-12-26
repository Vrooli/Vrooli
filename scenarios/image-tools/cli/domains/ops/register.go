package ops

import (
	"fmt"

	"image-tools/cli/internal/cmdmerge"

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
	})
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("ops: load from manifest: %w", err)
	}
	group = cmdmerge.Overlay(group, h.layeredCommands())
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

// inputArg is the shared required input positional.
func inputArg() cliapp.Positional {
	return cliapp.Positional{Name: "input", Required: true, Description: "Path to the input image"}
}

func outFlag() cliapp.Flag {
	return cliapp.Flag{Name: "out", Description: "Path to write the result (required for image outputs)"}
}

func (h *handlers) layeredCommands() []cliapp.Command {
	return []cliapp.Command{
		h.layeredCommand("composite", "Compose prepared depth layers into one PNG view"),
		h.layeredCommand("parallax", "Render prepared layers into a lossless parallax PNG sequence ZIP"),
	}
}
