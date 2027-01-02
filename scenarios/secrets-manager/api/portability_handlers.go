package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"
)

func (h *passwordManagerHandlers) export(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeVault(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilitySecretReveal); err != nil {
		writeVaultError(w, err)
		return
	}
	var input exportInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	handle, token, err := h.manager.exportBundle(r.Context(), workspace, actor, mux.Vars(r)["vault"], input, r.Header.Get("X-Assurance-Token"))
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"download_handle": handle.ID, "download_token": token, "expires_at": handle.Expires, "format": handle.Format, "secret_bearing": handle.Format == "plaintext"})
}

func (h *passwordManagerHandlers) redeemExport(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilitySecretReveal); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	bundle, err := h.manager.redeemExport(r.Context(), workspace, mux.Vars(r)["id"], r.Header.Get("X-Download-Token"))
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bundle)
}

func (h *passwordManagerHandlers) previewImport(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeVault(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	var input importPreviewInput
	if err := decodeBoundedJSON(r, &input, 2*maxPortablePayload+1024); err != nil || len(input.Bundle) > maxPortablePayload {
		writeVaultError(w, errors.New("bounded import payload is required"))
		return
	}
	var bundle portableBundle
	if err := json.Unmarshal([]byte(input.Bundle), &bundle); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	preview, err := h.manager.previewImport(r.Context(), workspace, mux.Vars(r)["vault"], bundle)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (h *passwordManagerHandlers) commitImport(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeVault(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityItemWrite); err != nil {
		writeVaultError(w, err)
		return
	}
	var input importCommitInput
	if err := decodeBoundedJSON(r, &input, 2*maxPortablePayload+1024); err != nil || len(input.Bundle) > maxPortablePayload {
		writeVaultError(w, errors.New("bounded import payload is required"))
		return
	}
	var bundle portableBundle
	if err := json.Unmarshal([]byte(input.Bundle), &bundle); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	result, err := h.manager.importNative(r.Context(), workspace, mux.Vars(r)["vault"], actor, bundle, input.DuplicatePolicy)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type recoveryActivationInput struct {
	ExpectedEpoch  uint64 `json:"expected_epoch"`
	AssuranceToken string `json:"assurance_token"`
}

func (h *passwordManagerHandlers) activateRecovery(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityVaultManage); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireApprover(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var input recoveryActivationInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	if err := h.manager.consumeAssurance(r.Context(), workspace, actor, "recovery:activate", strconv.FormatUint(input.ExpectedEpoch, 10), input.AssuranceToken); err != nil {
		writeVaultError(w, err)
		return
	}
	epoch, err := h.manager.activateRecovery(r.Context(), workspace, actor, input.ExpectedEpoch)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"recovery_epoch": epoch,
		"status":         "active",
		"grants":         "review_required",
		"sessions":       "invalidated",
		"remediation":    "reconcile current membership and provider state, then issue new grants",
	})
}
