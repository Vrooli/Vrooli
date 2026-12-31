package main

import (
	"context"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
)

type passwordManagerHandlers struct {
	manager        *PasswordManager
	backupEvidence func(context.Context) recoveryEvidenceSnapshot
	mailCodes      mailCodeClient
	// hostCredentials resolves the host credential inventory for the public
	// discovery surface. In open testing mode the rows include the credential
	// value; in strict mode they are metadata only. It is nil in tests that do
	// not want to read the machine authority, and a nil resolver yields an
	// empty list.
	hostCredentials func(context.Context) ([]projectCredential, error)
}

func newPasswordManagerHandlers(db *database.RoutedDB) *passwordManagerHandlers {
	manager := newPasswordManager(db)
	manager.SetTrustedBrowserExecutor(newBrowserDriverExecutor())
	return &passwordManagerHandlers{manager: manager, hostCredentials: hostCredentialInventory}
}

func (h *passwordManagerHandlers) RegisterRoutes(r *mux.Router) {
	r.HandleFunc(sharedItemsPath, h.sharedItems).Methods(http.MethodGet)
	r.HandleFunc(sharedBrowserPath, h.sharedBrowser).Methods(http.MethodPost)
	r.HandleFunc("/enrollment/start", h.startPersonal).Methods(http.MethodPost)
	r.HandleFunc("/enrollment/status", h.enrollmentStatus).Methods(http.MethodGet)
	r.HandleFunc("/enrollment/complete", h.completeEnrollment).Methods(http.MethodPost)
	r.HandleFunc("/vaults/{vault}/status", h.status).Methods(http.MethodGet)
	r.HandleFunc("/vaults/{vault}/unlock", h.unlock).Methods(http.MethodPost)
	r.HandleFunc("/vaults/{vault}/lock", h.lock).Methods(http.MethodPost)
	r.HandleFunc("/vaults/{vault}/items", h.list).Methods(http.MethodGet)
	r.HandleFunc("/vaults/{vault}/items", h.create).Methods(http.MethodPost)
	r.HandleFunc("/vaults/{vault}/items/{id}", h.get).Methods(http.MethodGet)
	r.HandleFunc("/vaults/{vault}/items/{id}", h.confirmPassword(h.update)).Methods(http.MethodPut)
	r.HandleFunc("/vaults/{vault}/items/{id}/rotation", h.rotation).Methods(http.MethodGet, http.MethodPost)
	r.HandleFunc("/vaults/{vault}/items/{id}/provider", h.keyProvider).Methods(http.MethodGet, http.MethodPost)
	r.HandleFunc("/credential-use/account-chore", h.accountChore).Methods(http.MethodPost)
	r.HandleFunc("/vaults/{vault}/items/{id}/limit", h.keyLimit).Methods(http.MethodGet)
	r.HandleFunc("/vaults/{vault}/items/{id}/limit", h.confirmPassword(h.keyLimit)).Methods(http.MethodPut)
	r.HandleFunc("/vaults/{vault}/items/{id}/who", h.confirmPassword(h.setItemWho)).Methods(http.MethodPut)
	r.HandleFunc("/vaults/{vault}/items/{id}", h.confirmPassword(h.trash)).Methods(http.MethodDelete)
	r.HandleFunc("/vaults/{vault}/items/{id}/restore", h.confirmPassword(h.restore)).Methods(http.MethodPost)
	r.HandleFunc("/vaults/{vault}/items/{id}/reveal", h.reveal).Methods(http.MethodPost)
	r.HandleFunc("/vaults/{vault}/items/{id}/totp", h.totpCode).Methods(http.MethodPost)
	r.HandleFunc("/vaults/{vault}/items/{id}/history/{version}/restore", h.confirmPassword(h.restoreVersion)).Methods(http.MethodPost)
	r.HandleFunc("/vaults/{vault}/items/{id}/history", h.history).Methods(http.MethodGet)
	r.HandleFunc("/vaults/{vault}/export", h.export).Methods(http.MethodPost)
	r.HandleFunc("/exports/{id}/redeem", h.redeemExport).Methods(http.MethodPost)
	r.HandleFunc("/vaults/{vault}/imports/env", h.importEnvironment).Methods(http.MethodPost)
	r.HandleFunc("/vaults/{vault}/imports/preview", h.previewImport).Methods(http.MethodPost)
	r.HandleFunc("/vaults/{vault}/imports", h.confirmPassword(h.commitImport)).Methods(http.MethodPost)
	r.HandleFunc("/recovery/status", h.recoveryStatus).Methods(http.MethodGet)
	r.HandleFunc("/recovery/activate", h.confirmPassword(h.activateRecovery)).Methods(http.MethodPost)
	r.HandleFunc("/assurance", h.assurance).Methods(http.MethodPost)
	r.HandleFunc("/password/generate", h.generate).Methods(http.MethodPost)
	r.HandleFunc("/grants", h.confirmPassword(h.createGrant)).Methods(http.MethodPost)
	r.HandleFunc("/grants", h.listGrants).Methods(http.MethodGet)
	r.HandleFunc("/grants/{id}", h.getGrant).Methods(http.MethodGet)
	r.HandleFunc("/grants/{id}/effective-access", h.effectiveGrantAccess).Methods(http.MethodGet)
	r.HandleFunc("/grants/{id}/revoke", h.revokeGrant).Methods(http.MethodPost)
	r.HandleFunc("/access-requests", h.createAccessRequest).Methods(http.MethodPost)
	r.HandleFunc("/access-requests", h.listAccessRequests).Methods(http.MethodGet)
	r.HandleFunc("/access-requests/{id}", h.getAccessRequest).Methods(http.MethodGet)
	r.HandleFunc("/access-requests/{id}/consume", h.consumeReceipt).Methods(http.MethodPost)
	r.HandleFunc("/access-requests/{id}/give-back", h.giveBack).Methods(http.MethodPost)
	r.HandleFunc("/access-requests/{id}/finish", h.finishJob).Methods(http.MethodPost)
	r.HandleFunc("/access-requests/{id}/wait", h.waitAccessRequest).Methods(http.MethodPost)
	r.HandleFunc("/access-requests/{id}/approve", h.approveAccessRequest).Methods(http.MethodPost)
	r.HandleFunc("/access-requests/{id}/deny", h.denyAccessRequest).Methods(http.MethodPost)
	r.HandleFunc("/audit", h.audit).Methods(http.MethodGet)
	r.HandleFunc("/audit/export", h.auditExport).Methods(http.MethodGet)
	r.HandleFunc("/members", h.listMembers).Methods(http.MethodGet)
	r.HandleFunc("/members", h.confirmPassword(h.addMember)).Methods(http.MethodPost)
	r.HandleFunc("/members/{principal}", h.confirmPassword(h.removeMember)).Methods(http.MethodDelete)
	r.HandleFunc("/machine-principals", h.confirmPassword(h.enrollMachinePrincipal)).Methods(http.MethodPost)
	r.HandleFunc("/machine-principals", h.listMachinePrincipals).Methods(http.MethodGet)
	r.HandleFunc("/machine-principals/{id}", h.confirmPassword(h.revokeMachinePrincipal)).Methods(http.MethodDelete)
	r.HandleFunc("/sources", h.confirmPassword(h.createSource)).Methods(http.MethodPost)
	r.HandleFunc("/sources", h.listSources).Methods(http.MethodGet)
	r.HandleFunc("/project-credentials", h.projectCredentials).Methods(http.MethodGet)
	r.HandleFunc("/project-credentials/value", h.setProjectCredentialValue).Methods(http.MethodPut)
	r.HandleFunc("/sources/{id}/health", h.sourceHealth).Methods(http.MethodGet)
	r.HandleFunc("/vaults/{vault}/items/{id}/source-binding", h.confirmPassword(h.bindSource)).Methods(http.MethodPost)
	h.brokerRegisterRoutes(r)
	h.nativeHostRegisterRoutes(r)
	h.credentialUseRegisterRoutes(r)
	h.registerAuthorizationSettingsRoutes(r)
	h.registerAccessControlRoutes(r)
	h.registerAgentRoutes(r)
	r.HandleFunc("/vaults/{vault}/checkup", h.checkup).Methods(http.MethodGet)
}
