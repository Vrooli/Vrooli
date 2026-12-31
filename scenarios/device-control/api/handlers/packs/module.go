// Package packs exposes the data-driven device capability pack store. Packs
// are local data: this module lets the workspace, CLI and agents query them,
// verify their declarations and fixtures, activate a reviewed subset of
// capabilities, and invoke bounded tool actions under the ordinary operator
// check.
package packs

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gorilla/mux"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/packs"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "packs_list", Path: "/api/v1/packs", Method: "GET", Summary: "List device capability packs with activation and validation state", Category: "packs", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "pack_get", Path: "/api/v1/packs/{id}", Method: "GET", Summary: "Read one device capability pack and its activation", Category: "packs", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "pack_verify", Path: "/api/v1/packs/{id}/verify", Method: "POST", Summary: "Verify one pack's declaration and optionally replay its fixtures", Category: "packs", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "pack_activate", Path: "/api/v1/packs/{id}/activate", Method: "POST", Summary: "Activate a verified pack and select the capabilities the operator enables", Category: "packs", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "pack_deactivate", Path: "/api/v1/packs/{id}/deactivate", Method: "POST", Summary: "Remove a pack from the active set without touching any device", Category: "packs", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "pack_invoke", Path: "/api/v1/packs/{id}/capabilities/{capability}/actions/{action}", Method: "POST", Summary: "Invoke one bounded pack capability action under its safety policy", Category: "packs", RESTException: module.ThirdPartyJSONREST("POST")},
}

const maxBody = 1 << 20

func Module(store *internal.Store) module.Module {
	handler := &handler{store: store}
	return module.Module{Name: "packs", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		r.HandleFunc("/api/v1/packs", handler.list).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/packs/{id}", handler.get).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/packs/{id}/verify", handler.verify).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/packs/{id}/activate", handler.activate).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/packs/{id}/deactivate", handler.deactivate).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/packs/{id}/capabilities/{capability}/actions/{action}", handler.invoke).Methods(http.MethodPost)
	}}
}

type handler struct{ store *internal.Store }

func authorize(w http.ResponseWriter, r *http.Request) bool {
	if _, ok := operator.Authorize(r); !ok {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"status": "failed", "code": "owner_required",
			"message": "Open Device Control from an authorized operator session.",
		})
		return false
	}
	return true
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	if !authorize(w, r) {
		return
	}
	if h.store == nil {
		writeJSON(w, http.StatusOK, map[string]any{"packs": []internal.Entry{}})
		return
	}
	entries, err := h.store.List()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "pack_list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"packs": entries, "root": h.store.Root()})
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	if !authorize(w, r) {
		return
	}
	id := mux.Vars(r)["id"]
	if h.store == nil {
		writeProblem(w, http.StatusNotFound, "pack_not_found", "No pack has that id.")
		return
	}
	pack, _, err := h.store.Load(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pack": pack, "activation": h.store.Activation(id), "root": h.store.Root(),
	})
}

func (h *handler) verify(w http.ResponseWriter, r *http.Request) {
	if !authorize(w, r) {
		return
	}
	if h.store == nil {
		writeProblem(w, http.StatusNotFound, "pack_not_found", "No pack has that id.")
		return
	}
	var input struct {
		ReplayFixtures bool `json:"replay_fixtures"`
		Record         bool `json:"record"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
			writeProblem(w, http.StatusBadRequest, "invalid_request", "request body must be valid JSON")
			return
		}
	}
	report, err := h.store.Verify(mux.Vars(r)["id"], internal.VerifyOptions{ReplayFixtures: input.ReplayFixtures, Record: input.Record})
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h *handler) activate(w http.ResponseWriter, r *http.Request) {
	if !authorize(w, r) {
		return
	}
	if h.store == nil {
		writeProblem(w, http.StatusNotFound, "pack_not_found", "No pack has that id.")
		return
	}
	var input struct {
		Capabilities []string `json:"capabilities"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
			writeProblem(w, http.StatusBadRequest, "invalid_request", "request body must be valid JSON")
			return
		}
	}
	entry, err := h.store.Activate(mux.Vars(r)["id"], input.Capabilities)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pack": entry})
}

func (h *handler) deactivate(w http.ResponseWriter, r *http.Request) {
	if !authorize(w, r) {
		return
	}
	if h.store == nil {
		writeProblem(w, http.StatusNotFound, "pack_not_found", "No pack has that id.")
		return
	}
	id := mux.Vars(r)["id"]
	if err := h.store.Deactivate(id); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "active": false})
}

func (h *handler) invoke(w http.ResponseWriter, r *http.Request) {
	if !authorize(w, r) {
		return
	}
	if h.store == nil {
		writeProblem(w, http.StatusNotFound, "pack_not_found", "No pack has that id.")
		return
	}
	var input struct {
		Arguments     map[string]any `json:"arguments"`
		AllowPhysical bool           `json:"allow_physical"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
			writeProblem(w, http.StatusBadRequest, "invalid_request", "request body must be valid JSON")
			return
		}
	}
	vars := mux.Vars(r)
	result, err := h.store.Invoke(r.Context(), vars["id"], vars["capability"], vars["action"], input.Arguments, internal.InvokeOptions{AllowPhysical: input.AllowPhysical})
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, internal.ErrNotFound):
		writeProblem(w, http.StatusNotFound, "pack_not_found", err.Error())
	case errors.Is(err, internal.ErrActionNotFound):
		writeProblem(w, http.StatusNotFound, "action_not_found", err.Error())
	case errors.Is(err, internal.ErrGrantRequired):
		writeProblem(w, http.StatusForbidden, "physical_grant_required", err.Error())
	case errors.Is(err, internal.ErrRefused):
		writeProblem(w, http.StatusForbidden, "safety_refused", err.Error())
	case errors.Is(err, internal.ErrNotActive), errors.Is(err, internal.ErrCapabilityDisabled):
		writeProblem(w, http.StatusConflict, "pack_unavailable", err.Error())
	case errors.Is(err, internal.ErrInvalid):
		writeProblem(w, http.StatusBadRequest, "pack_invalid", err.Error())
	default:
		message := strings.TrimSpace(err.Error())
		if message == "" {
			message = "pack operation failed"
		}
		writeProblem(w, http.StatusBadGateway, "pack_action_failed", message)
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeProblem(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"status": "failed", "code": code, "message": message})
}
