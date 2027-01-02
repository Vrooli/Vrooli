// Package domains binds the command groups under device-control browser.
package domains

import (
	"fmt"

	"device-control/cli/browser/ai"
	"device-control/cli/browser/capture"
	"device-control/cli/browser/executions"
	"device-control/cli/browser/internal/appctx"
	"device-control/cli/browser/measures"
	"device-control/cli/browser/playbooks"
	"device-control/cli/browser/status"
	"device-control/cli/browser/uxcapture"
	"device-control/cli/browser/workflows"

	"github.com/vrooli/cli-core/cliapp"
	aiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/ai"
	consumerdeclarationsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/consumer_declarations"
	drillsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/drills"
	observabilityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/observability"
	projectfilesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/project_files"
	projectsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/projects"
	readinessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/readiness"
	scenariosv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/scenarios"
	schemav1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/schema"
	sessionprofilesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/session_profiles"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// CommandGroups returns the flat local command groups. Their behavior stays
// hand-coded because they own operational reports, workspace mutations, or
// multipart upload, while their discoverability/governance lives in the
// manifest. Connect-RPC subcommand groups are surfaced below.
func CommandGroups(ctx *appctx.Context) []cliapp.CommandGroup {
	return []cliapp.CommandGroup{
		status.Commands(ctx),
		playbooks.Commands(ctx),
		capture.Commands(ctx),
		uxcapture.Commands(ctx),
	}
}

// These services use plain Connect dispatch. The manifest selects the
// group names, ordering, flags and exposed subset of each service.
var services = []protoreflect.ServiceDescriptor{
	aiv1.File_browser_automation_studio_v1_ai_ai_proto.Services().ByName("VisionNavigationService"),
	consumerdeclarationsv1.File_browser_automation_studio_v1_consumer_declarations_consumer_declarations_proto.Services().ByName("ConsumerDeclarationsService"),
	drillsv1.File_browser_automation_studio_v1_drills_drills_proto.Services().ByName("FailureDrillService"),
	observabilityv1.File_browser_automation_studio_v1_observability_observability_proto.Services().ByName("ObservabilityService"),
	projectfilesv1.File_browser_automation_studio_v1_project_files_project_files_proto.Services().ByName("ProjectFilesService"),
	projectsv1.File_browser_automation_studio_v1_projects_project_proto.Services().ByName("ProjectsService"),
	readinessv1.File_browser_automation_studio_v1_readiness_readiness_proto.Services().ByName("ReadinessService"),
	scenariosv1.File_browser_automation_studio_v1_scenarios_scenarios_proto.Services().ByName("ScenariosService"),
	schemav1.File_browser_automation_studio_v1_schema_schema_proto.Services().ByName("SchemaService"),
	sessionprofilesv1.File_browser_automation_studio_v1_session_profiles_session_profiles_proto.Services().ByName("SessionProfilesService"),
}

// Only commands with custom input, local actions or output need code.
var custom = map[string]func(*cliapp.ScenarioApp, *cliapp.Manifest) (cliapp.SubcommandGroup, error){
	ai.GroupName:         ai.Register,
	executions.GroupName: executions.Register,
	measures.GroupName:   measures.Register,
	workflows.GroupName:  workflows.Register,
}

func SubcommandGroups(ctx *appctx.Context, manifest *cliapp.Manifest) ([]cliapp.SubcommandGroup, error) {
	root := manifest.FindGroup("browser")
	if root == nil {
		return nil, fmt.Errorf("browser commands missing from manifest")
	}
	groups := make([]cliapp.SubcommandGroup, 0, len(root.Groups))
	for _, definition := range root.Groups {
		if definition.Flat {
			continue
		}
		group, err := bind(ctx.Core, manifest, definition)
		if err != nil {
			return nil, fmt.Errorf("browser %s: %w", definition.Name, err)
		}
		groups = append(groups, group)
	}
	return groups, nil
}

func bind(core *cliapp.ScenarioApp, manifest *cliapp.Manifest, definition cliapp.ManifestGroup) (cliapp.SubcommandGroup, error) {
	if register := custom[definition.Name]; register != nil {
		return register(core, manifest)
	}
	if len(definition.Commands) == 0 {
		return cliapp.SubcommandGroup{}, fmt.Errorf("empty command group")
	}
	name := definition.Commands[0].Binding.Service
	for _, svc := range services {
		if svc != nil && string(svc.Name()) == name {
			return manifest.BindProtoGroup(core, svc.FullName(), "browser/"+definition.Name, cliapp.ProtoBindingOptions{})
		}
	}
	return cliapp.SubcommandGroup{}, fmt.Errorf("no service registered for %q", name)
}
