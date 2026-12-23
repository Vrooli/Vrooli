package control

import (
	"net/http"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// listOperations returns the queryable native-operation catalog: every step
// kind a flow may use, with its requirement, planner label and execution rules.
// It is the machine-readable twin of the capabilities reference and never
// probes a device. Read-only.
func (h *handler) listOperations(w http.ResponseWriter, _ *http.Request) {
	write(w, http.StatusOK, map[string]any{
		"operations":           strategy.OperationCatalog(),
		"route_operations":     strategy.RouteOperations(),
		"capture_profiles":     strategy.CaptureProfiles(),
		"capabilities":         strategy.Capabilities(),
		"capability_contracts": strategy.CapabilityContracts(),
	})
}
