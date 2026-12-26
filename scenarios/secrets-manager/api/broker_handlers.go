package main

import (
	"context"
	"net/http"

	"github.com/gorilla/mux"
)

func (h *passwordManagerHandlers) brokerRegisterRoutes(r *mux.Router) {
	r.HandleFunc("/broker/sessions", h.createBrokerSession).Methods(http.MethodPost)
	r.HandleFunc("/broker/sessions/{id}/operations", h.runBrokerOperation).Methods(http.MethodPost)
	r.HandleFunc("/broker/sessions/{id}/revoke", h.revokeBrokerSession).Methods(http.MethodPost)
}

func (h *passwordManagerHandlers) createBrokerSession(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilitySecretReveal); err != nil {
		writeVaultError(w, err)
		return
	}
	var input brokerSessionInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	if auth, ok := r.Context().Value(ownerAuthContextKey{}).(ownerAuthContext); ok && auth.Role == "agent" {
		input.RunID = auth.RunID
	}
	session, token, err := h.manager.createBrokerSession(r.Context(), workspace, actor, input)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"session_id": session.ID, "session_token": token, "expires_at": session.Expires, "target_origin": session.Origin, "secret_exposure": "brokered"})
}

func (h *passwordManagerHandlers) runBrokerOperation(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilitySecretReveal); err != nil {
		writeVaultError(w, err)
		return
	}
	var input brokerOperationInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	response, err := h.manager.brokerOperation(r.Context(), workspace, actor, mux.Vars(r)["id"], r.Header.Get("X-Broker-Session"), input)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *passwordManagerHandlers) revokeBrokerSession(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	id := mux.Vars(r)["id"]
	if err := h.manager.revokeBrokerSession(r.Context(), workspace, actor, id); err != nil {
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "broker.session.revoke", Outcome: "success", Detail: "session capability revoked"})
	writeJSON(w, http.StatusOK, map[string]any{"session_id": id, "status": "revoked"})
}

func (p *PasswordManager) revokeBrokerSession(ctx context.Context, workspace, actor, id string) error {
	if p.memory {
		p.mu.Lock()
		session, ok := p.brokers[id]
		if !ok || session.Workspace != workspace || session.Actor != actor {
			p.mu.Unlock()
			return errAccessDenied
		}
		session.Status = "revoked"
		p.brokers[id] = session
		p.mu.Unlock()
		return nil
	}
	result, err := p.db.ExecContext(ctx, `UPDATE pm_broker_sessions SET status='revoked' WHERE id=$1 AND workspace_id=$2 AND actor_id=$3 AND status='active'`, id, workspace, actor)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return errAccessDenied
	}
	return nil
}
