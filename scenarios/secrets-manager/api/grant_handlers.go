package main

import (
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"
)

func (h *passwordManagerHandlers) createGrant(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireApprover(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var input createGrantInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	h.noteAgentPlanet(r, workspace, actor)
	grant, err := h.manager.createGrant(r.Context(), workspace, actor, input)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, grant)
}

func requireApprover(r *http.Request) error {
	if auth, ok := r.Context().Value(ownerAuthContextKey{}).(ownerAuthContext); ok && authorizationPolicy.Current().approverAllowed(auth.Role) {
		return nil
	}
	return errAccessDenied
}

func (h *passwordManagerHandlers) getGrant(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeWorkspaceDetails(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	grant, err := h.manager.getGrant(r.Context(), workspace, mux.Vars(r)["id"])
	if err != nil {
		writeVaultError(w, err)
		return
	}
	grant.ExpiresAt = grant.ExpiresAt.UTC()
	writeJSON(w, http.StatusOK, grant)
}

func (h *passwordManagerHandlers) effectiveGrantAccess(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeWorkspaceDetails(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	grant, err := h.manager.getGrant(r.Context(), workspace, mux.Vars(r)["id"])
	if err != nil {
		writeVaultError(w, err)
		return
	}
	operation := strings.TrimSpace(r.URL.Query().Get("operation"))
	if operation == "" {
		operation = "use"
	}
	itemID := strings.TrimSpace(r.URL.Query().Get("item_id"))
	if itemID == "" {
		itemID = grant.ItemID
	}
	allowed := grantAvailable(grant) && h.manager.grantAllows(r.Context(), grant, actor, itemID, operation, time.Now().UTC())
	reason := "selector, operation, target, and lifetime permit the requested use"
	if !allowed {
		reason = "grant is expired, revoked, outside its item or operation scope, or actor membership is unavailable"
	}
	writeJSON(w, http.StatusOK, grantAccessExplanation{
		GrantID: grant.ID, WorkspaceID: grant.WorkspaceID, Actor: actor, ItemID: itemID, Operation: operation,
		Decision: map[bool]string{true: "allow", false: "deny"}[allowed], Reason: reason,
		SelectorMode: grant.SelectorMode, FutureMembers: grant.SelectorMode == "dynamic", RawReadPermitted: contains(grant.Operations, "reveal") || contains(grant.Operations, "export"),
	})
}

func (h *passwordManagerHandlers) listGrants(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeWorkspaceDetails(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	grants, err := h.manager.listGrants(r.Context(), workspace)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"grants": grants})
}

func (h *passwordManagerHandlers) revokeGrant(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireApprover(r); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	id := mux.Vars(r)["id"]
	if h.manager.memory {
		h.manager.mu.Lock()
		grant, ok := h.manager.grants[id]
		if !ok || grant.WorkspaceID != workspace {
			h.manager.mu.Unlock()
			writeVaultError(w, sql.ErrNoRows)
			return
		}
		grant.Status = "revoked"
		h.manager.grants[id] = grant
		for requestID, access := range h.manager.requests {
			if access.GrantID == id && access.Status == "pending" {
				access.Status = "denied"
				h.manager.requests[requestID] = access
			}
		}
		for sessionID, session := range h.manager.brokers {
			if session.GrantID == id && session.Status == "active" {
				session.Status = "revoked"
				h.manager.brokers[sessionID] = session
			}
		}
		h.manager.mu.Unlock()
		h.manager.terminateCredentialUse(r.Context(), workspace, id, "", "grant_revoked")
		writeJSON(w, http.StatusOK, map[string]any{"grant_id": id, "status": "revoked", "remote_purge": "not_applicable"})
		return
	}
	if _, err := h.manager.getGrant(r.Context(), workspace, id); err != nil {
		writeVaultError(w, err)
		return
	}
	if _, err := h.manager.db.ExecContext(r.Context(), `UPDATE pm_grants SET status='revoked' WHERE id=$1 AND workspace_id=$2`, id, workspace); err != nil {
		writeVaultError(w, err)
		return
	}
	_, _ = h.manager.db.ExecContext(r.Context(), `UPDATE pm_broker_sessions SET status='revoked' WHERE grant_id=$1 AND workspace_id=$2 AND status='active'`, id, workspace)
	h.manager.terminateCredentialUse(r.Context(), workspace, id, "", "grant_revoked")
	writeJSON(w, http.StatusOK, map[string]any{"grant_id": id, "status": "revoked", "remote_purge": "pending"})
}
