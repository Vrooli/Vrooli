package main

import (
	"net/http"

	"github.com/gorilla/mux"
)

func (h *passwordManagerHandlers) status(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	id := mux.Vars(r)["vault"]
	v, err := h.manager.ensureVault(r.Context(), workspace, id)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"vault_id": id, "workspace_id": workspace, "status": v.Status, "open": authorizationPolicy.Current().Open(), "passphrase_configured": h.manager.proofConfigured(), "key_available": len(h.manager.key) == 32, "supports_recovery": true, "passkeys_available": passkeysAvailable(r)})
}

// recoveryStatus reports local custody and the evidence actually available to
// this scenario. Backup and replacement-host restore are owned by Data Backup
// Manager; they must not be presented as complete until that owner supplies a
// verified receipt.
func (h *passwordManagerHandlers) recoveryStatus(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	epoch, epochErr := h.manager.currentRecoveryEpoch(r.Context(), workspace)
	if epochErr != nil {
		writeVaultError(w, epochErr)
		return
	}
	if h.backupEvidence != nil {
		evidence := h.backupEvidence(r.Context())
		writeJSON(w, http.StatusOK, map[string]any{
			"key_available":      len(h.manager.key) == 32,
			"backup_status":      evidence.BackupStatus,
			"restore_status":     evidence.RestoreStatus,
			"recovery_epoch":     epoch,
			"activation_status":  "active",
			"stale_capabilities": "rejected",
			"evidence_owner":     "data-backup-manager",
			"recovery_ready":     evidence.RecoveryReady,
			"evidence":           evidence.Evidence,
			"remediation":        evidence.Remediation,
			"evidence_updated":   evidence.UpdatedAt,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"key_available":      len(h.manager.key) == 32,
		"backup_status":      "not_configured",
		"restore_status":     "not_run",
		"recovery_epoch":     epoch,
		"activation_status":  "active",
		"stale_capabilities": "rejected",
		"evidence_owner":     "data-backup-manager",
		"recovery_ready":     false,
	})
}

func (h *passwordManagerHandlers) unlock(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityVaultManage); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	id := mux.Vars(r)["vault"]
	var body struct {
		Passphrase string `json:"passphrase"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			writeVaultError(w, err)
			return
		}
	}
	if err := h.manager.checkProof(r, "vault.unlock", body.Passphrase); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := h.manager.lock(r.Context(), workspace, id, false); err != nil {
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "vault.unlock", Outcome: "success", Detail: "vault state changed"})
	writeJSON(w, http.StatusOK, map[string]any{"vault_id": id, "status": "unlocked", "unlocked_by": actor})
}

func (h *passwordManagerHandlers) lock(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityVaultManage); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	id := mux.Vars(r)["vault"]
	if err := h.manager.lock(r.Context(), workspace, id, true); err != nil {
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "vault.lock", Outcome: "success", Detail: "vault state changed"})
	http.SetCookie(w, &http.Cookie{Name: "pherkad_later", Path: "/", HttpOnly: true, MaxAge: -1, SameSite: http.SameSiteStrictMode})
	writeJSON(w, http.StatusOK, map[string]any{"vault_id": id, "status": "locked"})
}
