package control

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type androidConformanceRequest struct {
	DeviceID   string `json:"device_id"`
	Actor      string `json:"actor"`
	LeaseToken string `json:"lease_token,omitempty"`
}

func (h *handler) androidConformancePlan(w http.ResponseWriter, _ *http.Request) {
	write(w, http.StatusOK, h.service.AndroidCapabilitySelfTestPlan())
}

func (h *handler) runAndroidConformance(w http.ResponseWriter, r *http.Request) {
	var in androidConformanceRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	result, err := h.service.RunAndroidCapabilitySelfTest(r.Context(), in.DeviceID, in.Actor, in.LeaseToken)
	if err != nil {
		if strings.HasPrefix(err.Error(), "unknown device ") {
			writeError(w, http.StatusBadRequest, "unknown_device", err.Error())
			return
		}
		writeError(w, http.StatusConflict, leaseErrorCode(err), err.Error())
		return
	}
	write(w, http.StatusOK, result)
}

func (h *handler) listStrategies(w http.ResponseWriter, r *http.Request) {
	decls := h.service.Strategies(r.Context())
	// Resolve the fleet inventory once for the whole list rather than once per
	// strategy, so a large fleet is not read N times.
	verdicts := h.service.PlacementVerdicts(r.Context(), decls)
	out := make([]map[string]any, 0, len(decls))
	for _, d := range decls {
		// Tiers are derived from the declared capabilities. Some strategies
		// intentionally leave Declaration.Tiers empty so the capability model
		// remains the single source of truth.
		profile, _ := h.service.StrategyProfile(d.StrategyID)
		out = append(out, map[string]any{"id": d.StrategyID, "description": d.Description, "status": d.Status, "reason": d.Reason, "profile": profile, "substrates": append([]string{}, d.Substrates...), "placement": verdicts[d.StrategyID], "capabilities": d.Capabilities, "tiers": strategy.Tiers(d), "executable_step_kinds": h.service.ExecutableSteps(d), "unavailable_step_kinds": h.service.UnavailableSteps(d), "next_actions": append([]string{}, d.NextActions...), "promotable": d.Promotable, "evidence_class": d.EvidenceClass, "minimum_useful_fps": d.MinimumUsefulFPS})
	}
	// The static catalogue and this host's own substrates are returned beside
	// the live verdicts, so a consumer can answer "what substrates exist, what
	// does each need, and what does this machine offer" from one call instead of
	// hard-coding the table.
	write(w, http.StatusOK, map[string]any{
		"strategies":          out,
		"substrate_catalogue": substrate.Catalogue(),
		"local_node":          h.service.LocalPlacementNode(),
		"host_tools":          hosttools.Readiness(hosttools.Tools()...),
		"components":          h.service.ComponentReadiness(r.Context(), false),
		"actions":             strategy.Actions(),
	})
}

func (h *handler) verifyStrategy(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	report, err := h.service.Verify(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	write(w, http.StatusOK, report)
}
