package main

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

func (h *passwordManagerHandlers) credentialUseRegisterRoutes(r *mux.Router) {
	r.HandleFunc("/credential-use/runs/{run_id}/revoke", h.revokeRunCredentialUse).Methods(http.MethodPost)
	r.HandleFunc("/credential-use/browser/sessions", h.createBrowserSession).Methods(http.MethodPost)
	r.HandleFunc("/credential-use/browser/sessions/{id}/actions", h.browserAction).Methods(http.MethodPost)
	r.HandleFunc("/credential-use/browser/sessions/{id}/close", h.closeBrowserSession).Methods(http.MethodPost)
	r.HandleFunc("/credential-use/ssh/signers", h.createSSHSigner).Methods(http.MethodPost)
	r.HandleFunc("/credential-use/ssh/signers/{id}/sign", h.signSSH).Methods(http.MethodPost)
	r.HandleFunc("/credential-use/mail/verification-code", h.mailCodeWait).Methods(http.MethodPost)
}

func (h *passwordManagerHandlers) revokeRunCredentialUse(w http.ResponseWriter, r *http.Request) {
	auth, ok := r.Context().Value(ownerAuthContextKey{}).(ownerAuthContext)
	if !ok || auth.Role != "agent" || auth.RunID == "" || auth.RunID != strings.TrimSpace(mux.Vars(r)["run_id"]) {
		writeVaultError(w, errAccessDenied)
		return
	}
	h.manager.terminateCredentialUseForRun(r.Context(), auth.WorkspaceID, auth.RunID, "run_terminal")
	writeJSON(w, http.StatusOK, map[string]any{"run_id": auth.RunID, "status": "revoked"})
}

func (p *PasswordManager) matchesRunLogin(ctx context.Context, grant grantRecord, actor, origin string) bool {
	if grant.Target != origin || grant.PrincipalID != actor || grant.PrincipalType != "agent" || grant.SelectorMode != "current_snapshot" || grant.ParentGrantID != "" || grant.ItemID == "" {
		return false
	}
	return p.grantAllows(ctx, grant, actor, grant.ItemID, "inject", time.Now().UTC())
}

func (p *PasswordManager) uniqueRunLogin(ctx context.Context, workspace, actor, origin string) (*grantRecord, error) {
	grants, err := p.listGrants(ctx, workspace)
	// The workspace listing is capped at 200 rows. Never infer uniqueness from a partial result.
	if err != nil || len(grants) >= 200 {
		return nil, errAccessDenied
	}
	var selected *grantRecord
	for i := range grants {
		grant := &grants[i]
		if !p.matchesRunLogin(ctx, *grant, actor, origin) {
			continue
		}
		if selected != nil {
			return nil, errAccessDenied
		}
		selected = grant
	}
	if selected == nil {
		return nil, errAccessDenied
	}
	return selected, nil
}

// resolveRunLogin supports phone approvals without exchanging item or grant IDs.
// It requires the request's declared run to be the run the boundary verified,
// then a unique direct owner grant for the agent and the exact origin. The
// normal session admission checks still apply after resolution.
func (p *PasswordManager) resolveRunLogin(ctx context.Context, workspace, runID, actor string, input *browserUseInput) error {
	if strings.TrimSpace(input.RunID) == "" || strings.TrimSpace(input.RunID) != strings.TrimSpace(runID) {
		return errAccessDenied
	}
	origin, err := normalizeCredentialOrigin(input.Origin)
	if err != nil {
		return errAccessDenied
	}
	selected, err := p.uniqueRunLogin(ctx, workspace, actor, origin)
	if err != nil {
		return err
	}
	item, err := p.loadItemRecord(ctx, workspace, selected.VaultID, selected.ItemID)
	if err != nil || item.Meta.Trashed || item.Meta.Type != "login" {
		return errAccessDenied
	}
	input.GrantID, input.ItemID, input.Account = selected.ID, selected.ItemID, item.Meta.Username
	return nil
}

func (h *passwordManagerHandlers) createBrowserSession(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var input browserUseInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	if auth, ok := r.Context().Value(ownerAuthContextKey{}).(ownerAuthContext); ok && auth.Role == "agent" {
		input.RunID = auth.RunID
		if input.GrantID == "" && input.ItemID == "" && input.Account == "" {
			if err := h.manager.resolveRunLogin(r.Context(), workspace, auth.RunID, actor, &input); err != nil {
				writeVaultError(w, err)
				return
			}
		}
	}
	session, err := h.manager.createBrowserSession(r.Context(), workspace, actor, input)
	if err != nil {
		h.manager.recordAudit(r.Context(), credentialUseAuditEvent(r, workspace, actor, "credential_use.browser.session", input.ItemID, "failure", err.Error()))
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), credentialUseAuditEvent(r, workspace, actor, "credential_use.browser.session", input.ItemID, "success", "session issued"))
	writeJSON(w, http.StatusCreated, map[string]any{"session_id": session.ID, "origin": session.Origin, "account": session.Account, "document_id": session.DocumentID, "exposure_class": session.Exposure, "expires_at": session.Expires})
}

func (h *passwordManagerHandlers) browserAction(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var input browserActionInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	result, err := h.manager.browserAction(r.Context(), workspace, actor, mux.Vars(r)["id"], input)
	if err != nil {
		h.manager.recordAudit(r.Context(), credentialUseAuditEvent(r, workspace, actor, "credential_use.browser."+input.Action, "", "failure", err.Error()))
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), credentialUseAuditEvent(r, workspace, actor, "credential_use.browser."+input.Action, "", "success", result.OperationClass))
	writeJSON(w, http.StatusOK, result)
}

func (h *passwordManagerHandlers) closeBrowserSession(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	result, err := h.manager.closeBrowserSession(r.Context(), workspace, actor, mux.Vars(r)["id"], "explicit_close")
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *passwordManagerHandlers) createSSHSigner(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var input sshSignerInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	if auth, ok := r.Context().Value(ownerAuthContextKey{}).(ownerAuthContext); ok && auth.Role == "agent" {
		input.RunID = auth.RunID
	}
	session, err := h.manager.createSSHSigner(r.Context(), workspace, actor, input)
	if err != nil {
		h.manager.recordAudit(r.Context(), credentialUseAuditEvent(r, workspace, actor, "credential_use.ssh.signer", input.ItemID, "failure", err.Error()))
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), credentialUseAuditEvent(r, workspace, actor, "credential_use.ssh.signer", input.ItemID, "success", "signer issued"))
	writeJSON(w, http.StatusCreated, map[string]any{"signer_id": session.ID, "destination": session.Destination, "principal": session.Principal, "expires_at": session.Expires, "secret_exposure": "sign_only"})
}

func (h *passwordManagerHandlers) signSSH(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var input sshSignInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	result, err := h.manager.signSSH(r.Context(), workspace, actor, mux.Vars(r)["id"], input)
	if err != nil {
		h.manager.recordAudit(r.Context(), credentialUseAuditEvent(r, workspace, actor, "credential_use.ssh.sign", "", "failure", err.Error()))
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), credentialUseAuditEvent(r, workspace, actor, "credential_use.ssh.sign", "", "success", "signature issued"))
	writeJSON(w, http.StatusOK, result)
}

func credentialUseAuditEvent(r *http.Request, workspace, actor, action, itemID, outcome, detail string) auditEvent {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		key = strings.TrimSpace(r.Header.Get("X-Request-ID"))
	}
	if key == "" {
		key = uuid.NewString()
	}
	return auditEvent{WorkspaceID: workspace, ActorID: actor, Action: action, ItemID: itemID, RequestID: key, CorrelationID: key, EventKey: action + ":" + key, Outcome: outcome, Detail: detail}
}
