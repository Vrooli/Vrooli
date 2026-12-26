package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// The window can search names before approving an address. It never receives
// encrypted fields, grants, tokens or a URL path (which can itself be secret).
func (h *passwordManagerHandlers) nativeWindow(w http.ResponseWriter, r *http.Request) {
	if h.requireNativeAccess(r, capabilityMemberManage, capabilityMetadataRead) != nil {
		writeVaultError(w, errAccessDenied)
		return
	}
	var in struct {
		nativeHostEnrollmentInput
		Page int `json:"page"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := validateNativeHostIdentity(in.ExtensionID, in.Origin); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	ctx := r.Context()
	vault, err := h.manager.ensureVault(ctx, workspace, "personal")
	if err != nil {
		writeVaultError(w, err)
		return
	}
	state := map[string]any{"workspace": workspace, "locked": vault.Status == "locked", "open": authorizationPolicy.Current().Open()}
	if vault.Status != "locked" {
		if err := h.manager.nativeWindowPage(ctx, workspace, in.Origin, in.Page, state); err != nil {
			writeVaultError(w, err)
			return
		}
	}
	data, err := json.Marshal(state)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"window": string(data)})
}

const nativePageSize = 20

func nativePage[T any](items []T, page int) ([]T, bool) {
	first := min((page-1)*nativePageSize, len(items))
	last := min(first+nativePageSize, len(items))
	return items[first:last], last < len(items)
}

func (p *PasswordManager) nativeWindowPage(ctx context.Context, workspace, origin string, page int, state map[string]any) error {
	if page < 1 || page > 1000000 {
		page = 1
	}
	items, err := p.listItems(ctx, workspace, "personal", "", false, page, nativePageSize)
	if err != nil {
		return err
	}
	state["items"] = p.nativeWindowRows(ctx, workspace, origin, items)
	requests, err := p.listAccessRequests(ctx, workspace)
	if err != nil {
		return err
	}
	asks, moreAsks := nativePage(nativeDecisions(requests), page)
	state["asks"] = asks
	// Project the owner's names onto the popup copies only. Decisions use
	// the original request ID and digest, never these display labels.
	for i := range asks {
		asks[i].RequestedBy = p.nativeAgentName(ctx, workspace, asks[i].RequestedBy)
	}
	grants, err := p.listGrants(ctx, workspace)
	if err != nil {
		return err
	}
	access, moreGrants := nativePage(nativeAccess(grants, p.driverStates(workspace)), page)
	for _, row := range access {
		row["actor"] = p.nativeAgentName(ctx, workspace, row["actor"])
	}
	state["access"] = access
	state["more"] = len(items) == nativePageSize || moreAsks || moreGrants
	return nil
}

func (p *PasswordManager) nativeWindowRows(ctx context.Context, workspace, origin string, items []VaultItem) []nativeHostMetadataRecord {
	rows := make([]nativeHostMetadataRecord, 0, len(items))
	for _, item := range items {
		if item.Trashed || (item.Type == "api_credential" && p.brokerOnly(ctx, workspace, item.ID)) {
			continue
		}
		row := nativeHostMetadataRecord{ItemID: item.ID, VaultID: item.VaultID, Type: item.Type, Revision: item.Revision, Name: item.Name, Username: item.Username, URI: nativeItemOrigin(item)}
		if row.URI == origin && item.Type == "login" {
			if fields, err := p.nativeFields(ctx, workspace, item.VaultID, item.ID, item.Revision); err == nil {
				row.HasCode = fields["totp"] != ""
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func nativeDecisions(requests []accessRequest) []accessRequest {
	asks := []accessRequest{}
	for _, ask := range requests {
		if ask.Status == "pending" || ask.Status == "owner_turn" {
			// The signed request digest binds the protected session. Chrome receives
			// only the owner decision and never a driver identifier.
			ask.SessionID = ""
			asks = append(asks, ask)
		}
	}
	return asks
}

func (p *PasswordManager) nativeAgentName(ctx context.Context, workspace, id string) string {
	if strings.HasPrefix(id, planetPrincipalPrefix) {
		if planet, err := p.getPlanet(ctx, workspace, id); err == nil && planet.Name != "" {
			return planet.Name
		}
	}
	return id
}

func nativeAccess(grants []grantRecord, drivers map[string]string) []map[string]string {
	active := []map[string]string{}
	now := time.Now()
	for _, g := range grants {
		if (g.PrincipalType == "agent" || g.PrincipalType == "workspace-agent") && g.Status == "active" && (grantAvailable(g) || drivers[g.ID] != "") && g.ExpiresAt.After(now) {
			origin, _ := normalizeCredentialOrigin(g.Target)
			active = append(active, map[string]string{"origin": origin, "id": g.ID, "actor": g.PrincipalID, "item": g.ItemID, "driver": drivers[g.ID]})
		}
	}
	return active
}

func (in nativeHostUnlockInput) matchesOwnerPage(r *http.Request, p *PasswordManager) bool {
	workspace, actor := requestIdentity(r)
	return in.WorkspaceID == workspace && in.FrameID == "frame-0" && in.TabID != "" && in.DocumentID != "" && p.nativeHostEnrolled(r.Context(), workspace, actor, in.ExtensionID, in.Origin)
}

func (in nativeHostUnlockInput) ownerFieldAllowed(kind string) bool {
	switch kind {
	case "login":
		return in.Field == "totp" || in.Field == "password"
	case "api_credential":
		return in.Field == "token"
	case "card":
		return in.Field == "card" && strings.HasPrefix(in.Origin, "https://")
	}
	return false
}

// A deliberate row press asks for one use by this human. The normal unlock
// and fill path consumes the grant with the same address and revision checks.
func (h *passwordManagerHandlers) nativeOwnerUse(w http.ResponseWriter, r *http.Request) {
	if h.requireNativeAccess(r, capabilitySecretReveal) != nil || requireApprover(r) != nil {
		writeVaultError(w, errAccessDenied)
		return
	}
	var in nativeHostUnlockInput
	if err := decodeJSON(r, &in); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	if !in.matchesOwnerPage(r, h.manager) {
		writeVaultError(w, errAccessDenied)
		return
	}
	item, err := h.manager.nativeReleaseItem(r.Context(), "personal", in)
	if err == errItemConflict {
		err = errAccessDenied
	}
	if err != nil {
		writeVaultError(w, err)
		return
	}
	if !in.ownerFieldAllowed(item.Type) {
		writeVaultError(w, errAccessDenied)
		return
	}
	grant, err := h.manager.createGrant(r.Context(), workspace, actor, createGrantInput{VaultID: item.VaultID, ItemID: item.ID, PrincipalType: "human", PrincipalID: actor, Operations: []string{"use"}, Target: in.Origin, OneUse: true, ExpiresAt: time.Now().UTC().Add(time.Minute)})
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"grant_id": grant.ID})
}

// A protected Device Control lease is a different browser from the person's
// Chrome profile. Pause the dispatcher that owns that lease. Do not export a
// session id, selectors, page data, driver credentials or cookies to Chrome.
func (p *PasswordManager) driverStates(workspace string) map[string]string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	states := map[string]string{}
	for _, session := range p.browsers {
		if session.Workspace != workspace || session.Status != "active" || !session.Expires.After(time.Now()) {
			continue
		}
		if session.HandoffID != "" {
			states[session.GrantID] = "owner_turn"
		} else if session.Paused {
			states[session.GrantID] = "paused"
		} else {
			states[session.GrantID] = "driving"
		}
	}
	return states
}

func (h *passwordManagerHandlers) nativeDrive(w http.ResponseWriter, r *http.Request) {
	if h.requireNativeAccess(r) != nil || requireApprover(r) != nil {
		writeVaultError(w, errAccessDenied)
		return
	}
	var input struct {
		Grant      string `json:"grant_id"`
		Action     string `json:"action"`
		Passphrase string `json:"passphrase"`
	}
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	if input.Action != "pause" && input.Action != "resume" {
		writeVaultError(w, errAccessDenied)
		return
	}
	workspace, actor := requestIdentity(r)
	if input.Action == "resume" {
		if err := h.manager.checkProof(r, "native_host.resume", input.Passphrase); err != nil {
			writeVaultError(w, err)
			return
		}
	}
	if err := h.manager.setDrivingPaused(r.Context(), workspace, input.Grant, input.Action == "pause"); err != nil {
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "browser." + input.Action, Outcome: "success", RequestID: input.Grant, Detail: "owner changed protected browser access"})
	writeJSON(w, 200, map[string]string{"action": input.Action})
}

func (p *PasswordManager) setDrivingPaused(ctx context.Context, workspace, grantID string, paused bool) error {
	p.credentialUseMu.Lock()
	defer p.credentialUseMu.Unlock()
	grant, err := p.getGrant(ctx, workspace, grantID)
	if err != nil || grant.Status != "active" || !grant.ExpiresAt.After(time.Now()) {
		return errAccessDenied
	}
	if !paused {
		if err := p.nativeVaultAvailable(ctx, workspace, grant.VaultID); err != nil {
			return err
		}
	}
	changed, executor := p.changeDriverState(workspace, grantID, paused)
	if len(changed) == 0 {
		return errAccessDenied
	}
	if paused {
		p.clearPausedForms(ctx, changed, executor)
	}
	return nil
}

// The caller holds credentialUseMu through the scrub, including any close.
func (p *PasswordManager) changeDriverState(workspace, grantID string, paused bool) ([]browserSession, trustedBrowserExecutor) {
	var changed []browserSession
	p.mu.Lock()
	executor := p.browserExec
	for id, s := range p.browsers {
		if s.Workspace == workspace && s.GrantID == grantID && s.Status == "active" && s.Expires.After(time.Now()) && s.Paused != paused && s.HandoffID == "" {
			changed = append(changed, s)
			s.Paused = paused
			s.Filled = nil
			p.browsers[id] = s
		}
	}
	p.mu.Unlock()

	return changed, executor
}

func (p *PasswordManager) clearPausedForms(ctx context.Context, changed []browserSession, executor trustedBrowserExecutor) {
	for _, s := range changed {
		if len(s.Filled) == 0 {
			continue
		}
		if executor == nil || executor.Clear(ctx, s, s.Filled) != nil {
			// A failed scrub must not leave a resumable, half-filled form.
			_, _ = p.closeBrowserSessionLocked(ctx, s.Workspace, s.Actor, s.ID, "pause_clear_failed")
		}
	}
}
