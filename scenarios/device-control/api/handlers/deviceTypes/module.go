// Package deviceTypes exposes device type setup tasks: an operator describes a
// device, reviews a fixed grant and submits the reviewed Agent Manager
// capability-setup workflow. The handler only records and reconciles tasks;
// Agent Manager owns execution and receipts.
package deviceTypes

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gorilla/mux"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/setups"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "device_type_setups_list", Path: "/api/v1/device-types/setup", Method: "GET", Summary: "List device type setup tasks newest first", Category: "device-types", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "device_type_setup_create", Path: "/api/v1/device-types/setup", Method: "POST", Summary: "Submit a described device type and reviewed fixed grant to the capability-setup agent", Category: "device-types", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "device_type_setup_get", Path: "/api/v1/device-types/setup/{id}", Method: "GET", Summary: "Read one setup task and refresh its status from Agent Manager", Category: "device-types", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "device_type_setup_cancel", Path: "/api/v1/device-types/setup/{id}", Method: "DELETE", Summary: "Stop one active setup task", Category: "device-types", RESTException: module.ThirdPartyJSONREST("DELETE")},
}

func Module(service *internal.Service) module.Module {
	h := &handler{service: service}
	return module.Module{Name: "device-types", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		r.HandleFunc("/api/v1/device-types/setup", h.list).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/device-types/setup", h.create).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/device-types/setup/{id}", h.get).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/device-types/setup/{id}", h.cancel).Methods(http.MethodDelete)
	}}
}

type handler struct{ service *internal.Service }

func authorize(w http.ResponseWriter, r *http.Request) (string, bool) {
	owner, ok := operator.Authorize(r)
	if !ok {
		writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
		return "", false
	}
	return owner, true
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	owner, ok := authorize(w, r)
	if !ok {
		return
	}
	if h.service == nil {
		writeProblem(w, http.StatusServiceUnavailable, "setup_unavailable", "Device type setup is unavailable.")
		return
	}
	tasks, err := h.service.List(r.Context(), owner)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "setup_list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	owner, ok := authorize(w, r)
	if !ok {
		return
	}
	if h.service == nil {
		writeProblem(w, http.StatusServiceUnavailable, "setup_unavailable", "Device type setup is unavailable.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var request internal.Request
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid_request", "request body must be valid JSON")
		return
	}
	if problems := internal.Validate(request); len(problems) > 0 {
		writeProblem(w, http.StatusBadRequest, "invalid_request", joinProblems(problems))
		return
	}
	task, err := h.service.Create(r.Context(), owner, r, request)
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "setup_start_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"task": task})
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	owner, ok := authorize(w, r)
	if !ok {
		return
	}
	if h.service == nil {
		writeProblem(w, http.StatusServiceUnavailable, "setup_unavailable", "Device type setup is unavailable.")
		return
	}
	task, err := h.service.Get(r.Context(), owner, r, mux.Vars(r)["id"])
	if err != nil {
		if errors.Is(err, internal.ErrNotFound) {
			writeProblem(w, http.StatusNotFound, "setup_not_found", "No setup task has that id.")
			return
		}
		writeProblem(w, http.StatusBadGateway, "setup_refresh_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": task})
}

func (h *handler) cancel(w http.ResponseWriter, r *http.Request) {
	owner, ok := authorize(w, r)
	if !ok {
		return
	}
	if h.service == nil {
		writeProblem(w, http.StatusServiceUnavailable, "setup_unavailable", "Device type setup is unavailable.")
		return
	}
	id := mux.Vars(r)["id"]
	if err := h.service.Cancel(r.Context(), owner, r, id); err != nil {
		if errors.Is(err, internal.ErrNotFound) {
			writeProblem(w, http.StatusNotFound, "setup_not_found", "No setup task has that id.")
			return
		}
		writeProblem(w, http.StatusBadGateway, "setup_cancel_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "status": "cancelled"})
}

func joinProblems(problems []string) string {
	out := ""
	for index, problem := range problems {
		if index > 0 {
			out += "; "
		}
		out += problem
	}
	return out
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeProblem(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"status": "failed", "code": code, "message": message})
}
