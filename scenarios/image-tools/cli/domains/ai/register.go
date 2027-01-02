package ai

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
)

// Register builds the ai subcommand group. `list` is bound from the manifest to
// the AIService.ListAIOperations Connect RPC; generated REST submit operations
// use the manifest's handler-family bindings and argument declarations.
func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(core)
	bindings := map[string]func(cliapp.RunContext) error{
		"AIService.ListAIOperations": h.list,
		"AIService.SubmitStoredAI":   h.submitStored,
	}
	group, err := cliapp.LoadFromManifestWithHandlerFamilies(manifest, GroupName, bindings, map[string]cliapp.ManifestHandlerFamily{
		"ai-submit": h.submitFamily,
	})
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("ai: load from manifest: %w", err)
	}
	return group, nil
}

func (h *handlers) submitFamily(operation string) (func(cliapp.RunContext) error, bool) {
	for _, spec := range generatedSubmitSpecs {
		if spec.Op == operation {
			return h.submit(spec), true
		}
	}
	return nil, false
}

// submitSpec binds required uploads and any multi-step execution.
type submitSpec struct {
	Controls                              []controlSpec
	Op                                    string
	NeedsInput, NeedsMask, NeedsReference bool
	Stages                                []string
}
