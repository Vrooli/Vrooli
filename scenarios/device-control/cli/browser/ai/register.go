package ai

import (
	"fmt"

	aiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/ai"

	"github.com/vrooli/cli-core/cliapp"
)

// GroupName is the manifest group this register package owns.
const GroupName = "ai"

// Register builds the ai subcommand group by binding every manifest
// command to a generic protodispatch handler resolved against the
// generated AIService descriptor.
func Register(core *cliapp.ScenarioApp, manifest *cliapp.Manifest) (cliapp.SubcommandGroup, error) {
	svc := aiv1.File_browser_automation_studio_v1_ai_ai_proto.Services().ByName("AIService")
	if svc == nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("%s: AIService descriptor not found", GroupName)
	}
	bindings, err := cliapp.ProtoBindings(core, svc.FullName(), cliapp.ProtoBindingOptions{})
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("%s: %w", GroupName, err)
	}
	group, err := manifest.BindGroup("browser/"+GroupName, bindings)
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("%s: load from manifest: %w", GroupName, err)
	}
	for index := range group.Subcommands {
		if group.Subcommands[index].Name == "preview-screenshot" {
			group.Subcommands[index] = previewScreenshotCommand(core)
			break
		}
	}
	return group, nil
}
