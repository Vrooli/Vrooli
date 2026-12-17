package workflow

import (
	"errors"
	"regexp"

	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	workflow "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
)

var simulationNode = regexp.MustCompile(`^[a-zA-Z0-9._:-]{1,128}$`)

// ValidateRunSimulation is shared by Studio review and execution admission.
// Conditions belong to a single anonymous run, never an authored program.
func ValidateRunSimulation(flow *workflow.WorkflowDefinitionV2, simulation *base.BrowserSimulation) error {
	settings := flow.GetSettings()
	if settings.GetBrowserProfile().GetSimulation() != nil {
		return errors.New("choose network or CPU conditions at run time, outside the saved program")
	}
	if simulation == nil {
		return nil
	}
	if settings.GetFakeMedia() != nil || settings.GetBrowserProfile().GetProxy() != nil || len(settings.GetBrowserProfile().GetExtraHeaders()) > 0 {
		return errors.New("use an anonymous browser without media, proxy or header overrides")
	}
	switch simulation.CpuSlowdown {
	case 0, 1, 4, 6:
	default:
		return errors.New("choose native, 4× or 6× CPU slowdown")
	}
	interrupt := simulation.Network == base.BrowserNetworkMode_BROWSER_NETWORK_MODE_INTERRUPT
	switch simulation.Network {
	case base.BrowserNetworkMode_BROWSER_NETWORK_MODE_ONLINE,
		base.BrowserNetworkMode_BROWSER_NETWORK_MODE_HIGH_LATENCY,
		base.BrowserNetworkMode_BROWSER_NETWORK_MODE_SLOW_3G,
		base.BrowserNetworkMode_BROWSER_NETWORK_MODE_OFFLINE:
		if simulation.OnlineNodeId != "" || simulation.OfflineNodeId != "" {
			return errors.New("only interrupted connections accept step boundaries")
		}
	case base.BrowserNetworkMode_BROWSER_NETWORK_MODE_INTERRUPT:
		if !simulationNode.MatchString(simulation.OfflineNodeId) || !simulationNode.MatchString(simulation.OnlineNodeId) ||
			simulation.OfflineNodeId == simulation.OnlineNodeId {
			return errors.New("choose separate steps to disconnect and reconnect")
		}
	default:
		return errors.New("choose an available network condition")
	}
	// Latency and CPU emulation are target-scoped. A new tab, subflow or
	// conflicting network interception cannot inherit the same guarantees.
	loaded, disconnected, restored := false, false, false
	for i, n := range flow.GetNodes() {
		a := n.GetAction()
		if a.GetTabSwitch() != nil || a.GetSubflow() != nil || a.GetNetworkMock() != nil {
			return errors.New("use one tab without subflows or network mocks for this simulation")
		}
		if !interrupt {
			continue
		}
		if len(flow.Edges) != len(flow.Nodes)-1 || n.GetExecutionSettings().GetContinueOnError() ||
			a.GetLoop() != nil || a.GetConditional() != nil {
			return errors.New("an interrupted connection needs one linear sequence of browser steps")
		}
		if i > 0 {
			edge := flow.Edges[i-1]
			if edge.GetSource() != flow.Nodes[i-1].GetId() || edge.GetTarget() != n.GetId() || edge.GetSourceHandle() != "" || edge.GetTargetHandle() != "" || edge.GetType() != 0 {
				return errors.New("put steps and transitions in execution order before choosing connection changes")
			}
		}
		if n.GetId() == simulation.OfflineNodeId || n.GetId() == simulation.OnlineNodeId {
			// Both boundaries must be actual driver instructions.
			if a.GetClick() == nil && a.GetInput() == nil && a.GetNavigate() == nil && a.GetWait() == nil && a.GetAssert() == nil &&
				a.GetScreenshot() == nil && a.GetScroll() == nil && a.GetSelectOption() == nil && a.GetKeyboard() == nil && a.GetHover() == nil {
				return errors.New("choose browser interactions, waits or assertions for connection changes")
			}
			if n.GetId() == simulation.OfflineNodeId && loaded && !disconnected {
				disconnected = true
			} else if n.GetId() == simulation.OnlineNodeId && disconnected && !restored {
				restored = true
			} else {
				return errors.New("disconnect after navigation and reconnect at a later step")
			}
		}
		loaded = loaded || a.GetNavigate() != nil
	}
	if interrupt && !restored {
		return errors.New("choose both connection steps from this revision")
	}
	return nil
}
