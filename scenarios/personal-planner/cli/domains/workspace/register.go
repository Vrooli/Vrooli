package workspace

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace"
	"personal-planner/cli/internal/protobind"
)

// Commands whose request is exactly their flags use cli-core's
// descriptor-driven bindings, keeping manifest flags and proto fields coupled.
var (
	generatedMethods = []string{"GetPreferences", "UpdatePreferences"}
	readMethods      = map[string]bool{"GetPreferences": true}
)

const GroupName = "workspace"

func Register(c *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(c)
	b := map[string]cliapp.PrimitiveHandler{
		"WorkspaceService.GetProfile":          cliapp.ProtoList(h.profileCall, h.profileReport),
		"WorkspaceService.UpdateProfile":       cliapp.ProtoMutation(h.updateCall, h.updateReport),
		"WorkspaceService.ListAvailability":    cliapp.ProtoList(h.availabilityCall, h.availabilityReport),
		"WorkspaceService.ReplaceAvailability": cliapp.ProtoMutation(h.replaceAvailabilityCall, h.replaceAvailabilityReport),
	}
	service := workspacev1.File_personal_planner_v1_workspace_workspace_proto.Services().ByName("WorkspaceService").FullName()
	if err := protobind.Bind(c, service, b, generatedMethods, readMethods); err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("workspace: %w", err)
	}
	g, err := cliapp.LoadFromManifestPrimitives(manifest, GroupName, b)
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("workspace: load from manifest: %w", err)
	}
	return g, nil
}
