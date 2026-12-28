package control

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/gorilla/mux"

	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
)

// listSkills returns the declared coordinate-free skill catalog. It is static
// data and never probes a device. Read-only.
func (h *handler) listSkills(w http.ResponseWriter, _ *http.Request) {
	catalog := h.service.SkillCatalog()
	write(w, http.StatusOK, map[string]any{
		"schema": catalog.Schema, "catalog_version": catalog.Version,
		"notice": catalog.Notice, "skills": catalog.Skills,
	})
}

func (h *handler) getSkill(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	skill, ok := h.service.Skill(id)
	if !ok {
		writeError(w, http.StatusNotFound, "skill_not_found", fmt.Sprintf("device skill %q is not declared", id))
		return
	}
	write(w, http.StatusOK, map[string]any{"skill": skill})
}

func (h *handler) agentSessionSkills(w http.ResponseWriter, r *http.Request) {
	owner, ok := operator.Authorize(r)
	if !ok {
		writeError(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
		return
	}
	result, err := h.service.AgentSessionSkills(r.Context(), owner, mux.Vars(r)["id"])
	if err != nil {
		writeAgentSessionError(w, err)
		return
	}
	write(w, http.StatusOK, result)
}

func (h *handler) runAgentSessionSkill(w http.ResponseWriter, r *http.Request) {
	owner, ok := operator.Authorize(r)
	if !ok {
		writeError(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
		return
	}
	var input internal.AgentSessionSkillInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_request", "skill request is not valid JSON: "+err.Error())
		return
	}
	result, err := h.service.RunCatalogAgentSessionSkill(r.Context(), owner, mux.Vars(r)["id"], input)
	if err != nil {
		writeAgentSessionError(w, err)
		return
	}
	write(w, http.StatusOK, result)
}
