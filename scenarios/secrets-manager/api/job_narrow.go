package main

import (
	"context"
	"net/http"

	"github.com/gorilla/mux"
)

// Narrowing is a proposal. Only a fresh decision on the replacement digest
// can issue grants, and the original deadline cannot be extended.
func (p *PasswordManager) narrowJob(ctx context.Context, ws, id, digest string, positions []int) (accessRequest, error) {
	old, err := p.getAccessRequest(ctx, ws, id)
	if err != nil {
		return accessRequest{}, err
	}
	if old.Status != "pending" || old.RequestDigest != digest || old.GrantID != "" || len(positions) == 0 || len(positions) >= len(old.Places) {
		return accessRequest{}, errDecisionConflict
	}
	input := createAccessRequestInput{Kind: "scope_change", ReplacesID: id, narrowDeadline: old.ExpiresAt, Reason: old.Reason, SensitiveAction: old.SensitiveAction}
	prev := -1
	for _, i := range positions {
		if i <= prev || i >= len(old.Places) {
			return accessRequest{}, errAccessDenied
		}
		input.Places = append(input.Places, old.Places[i])
		prev = i
	}
	return p.createAccessRequest(ctx, ws, old.RequestedBy, input)
}

func (p *PasswordManager) replacementID(ctx context.Context, r accessRequest) (string, error) {
	if p.memory {
		p.mu.RLock()
		defer p.mu.RUnlock()
		for _, n := range p.requests {
			if n.ReplacesID == r.ID && n.RequestedBy == r.RequestedBy && n.WorkspaceID == r.WorkspaceID {
				return n.ID, nil
			}
		}
		return "", nil
	}
	var id string
	err := p.db.QueryRowContext(ctx, `SELECT id FROM pm_access_requests WHERE workspace_id=$1 AND requested_by=$2 AND replaces_id=$3`, r.WorkspaceID, r.RequestedBy, r.ID).Scan(&id)
	return id, err
}

func (h *passwordManagerHandlers) narrowJobHandler(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeWorkspaceDetails(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireApprover(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var input struct {
		Digest    string `json:"request_digest"`
		Positions []int  `json:"positions"`
	}
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	ws, actor := requestIdentity(r)
	req, err := h.manager.narrowJob(r.Context(), ws, mux.Vars(r)["id"], input.Digest, input.Positions)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: ws, ActorID: actor, Action: "access.narrowed", RequestID: req.ID, Outcome: "success"})
	writeJSON(w, 200, req)
}
