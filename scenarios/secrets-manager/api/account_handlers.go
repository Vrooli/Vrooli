package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"
)

func (h *passwordManagerHandlers) authorizeVault(r *http.Request) error {
	if err := h.authorize(r); err != nil {
		return err
	}
	workspace, _ := requestIdentity(r)
	return h.manager.checkVaultRead(r.Context(), workspace, mux.Vars(r)["vault"])
}

func (h *passwordManagerHandlers) restoreVersion(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeVault(r); err != nil {
		writeVaultError(w, err)
		return
	}
	for _, capability := range []workspaceCapability{capabilityItemWrite, capabilitySecretReveal} {
		if err := requireCapability(r, capability); err != nil {
			writeVaultError(w, err)
			return
		}
	}
	var input struct {
		Revision int `json:"revision"`
	}
	vars := mux.Vars(r)
	version, err := strconv.Atoi(vars["version"])
	if err != nil || version < 1 || decodeJSON(r, &input) != nil || input.Revision < 1 {
		writeVaultError(w, errors.New("positive version and revision required"))
		return
	}
	workspace, actor := requestIdentity(r)
	updated, err := h.manager.restoreVersion(r.Context(), workspace, vars["vault"], actor, vars["id"], version, input.Revision)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// checkup returns the design's "What to put right". It compares passwords, so
// it is an owner/admin action (secret reveal), not a metadata-only read.
func (h *passwordManagerHandlers) checkup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilitySecretReveal); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	report, err := h.manager.runCheckup(r.Context(), workspace, mux.Vars(r)["vault"])
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h *passwordManagerHandlers) rotation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := h.authorizeVault(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireApprover(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var input rotationInput
	if r.Method == http.MethodPost {
		if err := decodeJSON(r, &input); err != nil {
			writeVaultError(w, err)
			return
		}
		if err := h.manager.checkProof(r, "rotation."+validRotationAction(input.Action), input.Passphrase); err != nil {
			writeVaultError(w, err)
			return
		}
		if validRotationAction(input.Action) == "invalid" {
			writeVaultError(w, errors.New("invalid rotation action"))
			return
		}
	}
	workspace, actor := requestIdentity(r)
	vars := mux.Vars(r)
	result, err := h.manager.rotate(r.Context(), workspace, actor, vars["vault"], vars["id"], input, nil)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func validRotationAction(action string) string {
	switch action {
	case "stage", "verify", "cancel":
		return action
	}
	return "invalid"
}

func (h *passwordManagerHandlers) accountChore(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	auth, _ := r.Context().Value(ownerAuthContextKey{}).(ownerAuthContext)
	if auth.Role != "agent" {
		writeVaultError(w, errAccessDenied)
		return
	}
	var request struct {
		GrantID   string `json:"grant_id"`
		Operation string `json:"operation"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	grant, err := h.manager.getGrant(r.Context(), workspace, request.GrantID)
	if err != nil || !h.manager.canRunAccountChore(r.Context(), grant, actor, request.Operation) {
		writeVaultError(w, errAccessDenied)
		return
	}
	var result rotationReceipt
	if request.Operation == "rotate_password" {
		result, err = h.manager.rotate(r.Context(), workspace, actor, grant.VaultID, grant.ItemID, rotationInput{Action: "stage"}, &grant)
	} else {
		result, err = h.manager.runAccountChore(r.Context(), grant, actor, request.Operation)
	}
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (p *PasswordManager) canRunAccountChore(ctx context.Context, grant grantRecord, actor, operation string) bool {
	return accountOperation(operation) && grant.PrincipalType == "agent" && grant.PrincipalID == actor &&
		!grant.Rolling && grant.ParentGrantID == "" && grantAvailable(grant) &&
		p.grantAllows(ctx, grant, actor, grant.ItemID, operation, time.Now())
}
