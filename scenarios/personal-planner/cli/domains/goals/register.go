package goals

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
	goalsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/goals"
	"personal-planner/cli/internal/protobind"
)

// Commands whose request is exactly their flags use cli-core's
// descriptor-driven bindings, keeping manifest flags and proto fields coupled.
var (
	generatedMethods = []string{"UpdateGoal", "CompleteGoal", "SetGoalTargetDate", "ListGoalTargetDateHistory", "ListGoalOutlooks", "GetGoalOutlook"}
	readMethods      = map[string]bool{"ListGoalTargetDateHistory": true, "ListGoalOutlooks": true, "GetGoalOutlook": true}
)

const GroupName = "goals"

func Register(c *cliapp.ScenarioApp, m []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(c)
	b := map[string]cliapp.PrimitiveHandler{
		"GoalsService.ListGoals":             cliapp.Action(h.listCall, h.listReport),
		"GoalsService.CreateGoal":            cliapp.Action(h.createCall, h.createReport),
		"GoalsService.UpdateGoalProgress":    cliapp.ProtoMutation(h.progressCall, h.progressReport),
		"GoalsService.ListMilestones":        cliapp.ProtoList(h.milestonesCall, h.milestonesReport),
		"GoalsService.CreateMilestone":       cliapp.ProtoMutation(h.createMilestoneCall, h.createMilestoneReport),
		"GoalsService.UpdateMilestoneStatus": cliapp.ProtoMutation(h.completeMilestoneCall, h.completeMilestoneReport),
	}
	service := goalsv1.File_personal_planner_v1_goals_goals_proto.Services().ByName("GoalsService").FullName()
	if e := protobind.Bind(c, service, b, generatedMethods, readMethods); e != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("goals: %w", e)
	}
	g, e := cliapp.LoadFromManifestPrimitives(m, GroupName, b)
	if e != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("goals: load from manifest: %w", e)
	}
	return g, nil
}
