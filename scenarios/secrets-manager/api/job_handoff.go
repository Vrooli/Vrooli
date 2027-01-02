package main

import (
	"context"
	"net/http"
	"time"

	"github.com/gorilla/mux"
)

// A handoff pauses the protected executor. It does not export a driver
// handle, impersonate a remote tab or claim that a human check succeeded.
// Callers hold credentialUseMu through the decision and state change.
func (p *PasswordManager) handoffSession(ctx context.Context, r accessRequest, returning bool) (browserSession, error) {
	s, err := p.browserSessionFor(r.WorkspaceID, r.RequestedBy, r.SessionID)
	if err != nil || !s.matchesHandoff(r, returning) {
		return browserSession{}, errAccessDenied
	}
	if err := p.authorizeHandoff(ctx, s); err != nil {
		return browserSession{}, err
	}
	executor, err := p.handoffExecutor(s)
	if err != nil {
		return browserSession{}, err
	}
	if !returning && len(s.Filled) > 0 {
		if err := executor.Clear(ctx, s, s.Filled); err != nil {
			_, _ = p.closeBrowserSessionLocked(ctx, r.WorkspaceID, s.Actor, s.ID, "handoff_clear_failed")
			return browserSession{}, errAccessDenied
		}
		s.Filled = nil
	}
	return s, nil
}

func (p *PasswordManager) setHandoff(s browserSession, id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s.Paused = id != ""
	s.HandoffID = id
	p.browsers[s.ID] = s
}

func (p *PasswordManager) giveBack(ctx context.Context, workspace, actor, id, digest string) (accessRequest, error) {
	p.policyMu.Lock()
	defer p.policyMu.Unlock()
	req, err := p.getAccessRequest(ctx, workspace, id)
	if err != nil {
		return accessRequest{}, err
	}
	if req.Kind != "hands" || req.Status != "owner_turn" || actor == req.RequestedBy && !authorizationPolicy.Current().selfApprovalAllowed() {
		return accessRequest{}, errAccessDenied
	}
	var s browserSession
	if req.SessionID != "" {
		p.credentialUseMu.Lock()
		defer p.credentialUseMu.Unlock()
		s, err = p.handoffSession(ctx, req, true)
		if err != nil {
			return accessRequest{}, err
		}
	}
	returned, err := p.completeStep(ctx, req, actor, digest, "owner_turn", "returned")
	if err == nil && req.SessionID != "" {
		p.setHandoff(s, "")
	}
	return returned, err
}

func (h *passwordManagerHandlers) giveBack(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeWorkspaceDetails(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireApprover(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var b struct {
		Digest     string `json:"request_digest"`
		Passphrase string `json:"passphrase"`
	}
	if err := decodeJSON(r, &b); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := h.manager.checkProof(r, "access.give_back", b.Passphrase); err != nil {
		writeVaultError(w, err)
		return
	}
	ws, actor := requestIdentity(r)
	req, err := h.manager.giveBack(r.Context(), ws, actor, mux.Vars(r)["id"], b.Digest)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, 200, req)
}

func (p *PasswordManager) authorizeHandoff(ctx context.Context, s browserSession) error {
	grant, err := p.getGrant(ctx, s.Workspace, s.GrantID)
	if err != nil || !p.grantAllows(ctx, grant, s.Actor, s.ItemID, "inject", time.Now()) || grant.Target != s.Origin {
		return errAccessDenied
	}
	meta, err := p.metadata(ctx, s.Workspace, grant.VaultID, s.ItemID)
	if err != nil || meta.Trashed || s.ItemRevision != meta.Revision || p.nativeVaultAvailable(ctx, s.Workspace, grant.VaultID) != nil {
		return errAccessDenied
	}
	return nil
}

func (p *PasswordManager) handoffExecutor(s browserSession) (trustedBrowserExecutor, error) {
	p.mu.RLock()
	executor := p.browserExec
	p.mu.RUnlock()
	if executor == nil {
		return nil, errCredentialExecutorUnsupported
	}
	if driver, ok := executor.(*browserDriverExecutor); ok {
		binding, bound := driver.binding(s.ID)
		if !bound || binding.document.DocumentID != s.DocumentID || binding.document.Origin != s.Origin {
			return nil, errBrowserDocumentMismatch
		}
	}
	return executor, nil
}

func (s browserSession) matchesHandoff(r accessRequest, returning bool) bool {
	return s.Origin == r.Origin && s.DocumentID != "" && s.Paused == returning && (!returning || s.HandoffID == r.ID)
}
