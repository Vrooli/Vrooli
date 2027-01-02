package work

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
)

const GroupName = "work"

// Commands whose request is exactly their flags and whose response is a work
// record use cli-core's descriptor-driven bindings, so the manifest flags and
// the proto fields stay mechanically coupled.
var generatedMethods = []string{
	"CaptureWork", "UpdateWorkItem", "SetWorkEstimate", "CompleteWork", "ReopenWork", "SnoozeWork", "DropWork",
	"UndoWorkCommand", "ReplaceWorkSteps", "SetWorkStepDone", "ListWorkHistory",
}

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(core)
	bindings := map[string]cliapp.PrimitiveHandler{
		"WorkService.GetWorkPrerequisites": cliapp.ProtoList(h.getPrerequisites, h.prerequisitesReport),
		"WorkService.SetWorkPrerequisites": cliapp.ProtoMutation(h.setPrerequisites, h.setPrerequisitesReport),
		"WorkService.GetWorkSessionPolicy": cliapp.ProtoList(h.getSessionPolicy, h.sessionPolicyReport),
		"WorkService.SetWorkSessionPolicy": cliapp.ProtoMutation(h.setSessionPolicy, h.setSessionPolicyReport),
		"WorkService.ListWorkItems":        cliapp.ProtoList(h.listCall, h.listReport),
		"WorkService.CreateWorkItem":       cliapp.ProtoMutation(h.createCall, h.createReport),
		"WorkService.GetWorkItem":          cliapp.ProtoList(h.getCall, h.getReport),
	}
	service := workv1.File_personal_planner_v1_work_work_proto.Services().ByName("WorkService").FullName()
	generated, err := cliapp.ProtoPrimitiveBindings(core, service, cliapp.ProtoBindingOptions{}, map[string]bool{"ListWorkHistory": true})
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("work: proto bindings: %w", err)
	}
	for _, method := range generatedMethods {
		key := "WorkService." + method
		handler, ok := generated[key]
		if !ok {
			return cliapp.SubcommandGroup{}, fmt.Errorf("work: %s is not on the proto service", key)
		}
		bindings[key] = handler
	}
	group, err := cliapp.LoadFromManifestPrimitives(manifest, GroupName, bindings)
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("work: load from manifest: %w", err)
	}
	return group, nil
}
