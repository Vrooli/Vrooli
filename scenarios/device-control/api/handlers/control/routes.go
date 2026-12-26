package control

import (
	"net/http"
	"strings"

	"github.com/gorilla/mux"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// deviceRoutes projects the server-owned route plan for one device. Without an
// operation it returns the standard operation set; with `operation` it resolves
// one exact request (transport pin, key, property, state domain, media action)
// and reports every candidate with the reason it is or is not selected. It
// never probes a device and never takes a lease.
func (h *handler) deviceRoutes(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if _, err := h.service.DescribeDevice(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "device_not_found", err.Error())
		return
	}
	query := r.URL.Query()
	operation := strings.TrimSpace(query.Get("operation"))
	if operation == "" {
		plans, err := h.service.RoutePlans(r.Context(), id)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_route", err.Error())
			return
		}
		write(w, http.StatusOK, map[string]any{"device_id": id, "plans": plans})
		return
	}
	writable := strings.EqualFold(strings.TrimSpace(query.Get("writable")), "1") || strings.EqualFold(strings.TrimSpace(query.Get("writable")), "true")
	request := strategy.RouteRequest{
		Operation:   operation,
		Transport:   strings.TrimSpace(query.Get("transport")),
		Key:         strings.TrimSpace(query.Get("key")),
		Property:    strings.TrimSpace(query.Get("property")),
		StateDomain: strings.TrimSpace(query.Get("state_domain")),
		Writable:    writable,
		MediaAction: strings.TrimSpace(query.Get("media_action")),
	}
	plan, err := h.service.PlanDeviceRoute(r.Context(), id, request)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_route", err.Error())
		return
	}
	write(w, http.StatusOK, map[string]any{"device_id": id, "plan": plan})
}
