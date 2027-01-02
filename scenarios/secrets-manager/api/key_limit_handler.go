package main

import (
	"errors"
	"net/http"
	"time"

	"github.com/gorilla/mux"
)

func (h *passwordManagerHandlers) keyLimit(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeVault(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireApprover(r); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	vars := mux.Vars(r)
	item, err := h.manager.metadata(r.Context(), workspace, vars["vault"], vars["id"])
	if err != nil {
		writeVaultError(w, err)
		return
	}
	if item.Type != "api_credential" || item.Trashed {
		writeVaultError(w, errAccessDenied)
		return
	}
	var change *keyLimit
	if r.Method == http.MethodPut {
		var input struct {
			Limit *int64 `json:"limit_micros"`
			Cost  *int64 `json:"cost_micros"`
		}
		if err := decodeJSON(r, &input); err != nil {
			writeVaultError(w, err)
			return
		}
		if input.Limit == nil || input.Cost == nil {
			writeVaultError(w, errors.New("limit_micros and cost_micros are required"))
			return
		}
		change = &keyLimit{Limit: *input.Limit, Cost: *input.Cost}
	}
	b, err := h.manager.keyBudget(r.Context(), workspace, item.ID, change, time.Now())
	if err != nil {
		writeVaultError(w, err)
		return
	}
	if change != nil {
		h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, ItemID: item.ID, Action: "key.limit.set", Outcome: "success"})
	}
	writeJSON(w, http.StatusOK, b)
}
