package executor

import (
	"strings"

	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"google.golang.org/protobuf/proto"
)

// rewriteAppTargetScenarioNavigation keeps a typed scenario destination inside
// the renderer admitted by the target-owned app session. The compiler
// resolves scenario destinations through the lifecycle registry, which is the
// right behavior for normal browser execution but points at the live scenario
// port during an Electron validation run. The typed scenario identity remains
// the source of truth for this remap; direct URL actions are never rewritten.
func rewriteAppTargetScenarioNavigation(instruction contracts.CompiledInstruction, target *driver.AppTarget) (contracts.CompiledInstruction, error) {
	if target == nil || instruction.Action == nil || instruction.Action.GetType() != basactions.ActionType_ACTION_TYPE_NAVIGATE {
		return instruction, nil
	}
	navigate := instruction.Action.GetNavigate()
	if navigate == nil {
		return instruction, nil
	}
	if navigate.GetDestinationType() != basactions.NavigateDestinationType_NAVIGATE_DESTINATION_TYPE_SCENARIO && strings.TrimSpace(navigate.GetScenario()) == "" {
		return instruction, nil
	}
	// @scenario/self is the scenario bound to this renderer, including in
	// a nested workflow. It must never resolve to an ordinary live UI port.
	scenario := strings.TrimSpace(navigate.GetScenario())
	admitted := strings.TrimSpace(target.ScenarioName)
	if admitted == "" || (scenario != "@scenario/self" && scenario != admitted) {
		return instruction, nil
	}

	policy, err := driver.ResolveTargetURLPolicy(target.TargetKind)
	if err != nil {
		return instruction, err
	}
	route := strings.TrimSpace(navigate.GetScenarioPath())
	if route == "" {
		route = "/"
	}
	mapped, err := policy.Resolve(target.RendererURL, route)
	if err != nil {
		return instruction, err
	}

	cloned := proto.CloneOf(instruction.Action)
	cloned.GetNavigate().Url = mapped
	instruction.Action = cloned
	return instruction, nil
}
