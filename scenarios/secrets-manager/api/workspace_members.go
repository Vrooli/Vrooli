package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

func memberKey(workspace, principal string) string {
	return workspace + "\x00" + principal
}

func (p *PasswordManager) removePrincipalFromGrantSnapshots(ctx context.Context, workspace, principal string) {
	if p.memory {
		p.removeSnapshotMemberInMemory(workspace, principal)
		return
	}
	rows, err := p.db.QueryContext(ctx, `SELECT id,members FROM pm_grants WHERE workspace_id=$1 AND selector_mode='current_snapshot'`, workspace)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id, encoded string
		if rows.Scan(&id, &encoded) != nil {
			continue
		}
		var members []string
		if json.Unmarshal([]byte(encoded), &members) != nil || !contains(members, principal) {
			continue
		}
		filtered := make([]string, 0, len(members))
		for _, member := range members {
			if member != principal {
				filtered = append(filtered, member)
			}
		}
		updated, _ := json.Marshal(filtered)
		_, _ = p.db.ExecContext(ctx, `UPDATE pm_grants SET members=$1 WHERE id=$2 AND workspace_id=$3`, string(updated), id, workspace)
	}
}

func (h *passwordManagerHandlers) listMembers(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	if h.manager.memory {
		writeJSON(w, http.StatusOK, map[string]any{"members": h.manager.listActiveMembers(workspace)})
		return
	}
	rows, err := h.manager.db.QueryContext(r.Context(), `SELECT id,workspace_id,principal_id,role,status,created_at,COALESCE(revoked_at,'') FROM pm_workspace_members WHERE workspace_id=$1 ORDER BY created_at`, workspace)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	defer rows.Close()
	members := make([]workspaceMember, 0)
	for rows.Next() {
		var member workspaceMember
		var created, revoked string
		if err := rows.Scan(&member.ID, &member.WorkspaceID, &member.PrincipalID, &member.Role, &member.Status, &created, &revoked); err != nil {
			writeVaultError(w, err)
			return
		}
		member.CreatedAt, member.RevokedAt = parseTime(created), parseTime(revoked)
		members = append(members, member)
	}
	if err := rows.Err(); err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": members})
}

func (h *passwordManagerHandlers) addMember(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeMemberChange(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var input workspaceMemberInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	input.PrincipalID = strings.TrimSpace(input.PrincipalID)
	input.Role = strings.TrimSpace(input.Role)
	if input.PrincipalID == "" || !supportedWorkspaceRole(input.Role) || input.Role == "owner" {
		writeVaultError(w, errors.New("principal_id and a non-owner workspace role are required"))
		return
	}
	workspace, actor := requestIdentity(r)
	member := workspaceMember{ID: uuid.NewString(), WorkspaceID: workspace, PrincipalID: input.PrincipalID, Role: input.Role, Status: "active", CreatedAt: time.Now().UTC()}
	if err := h.manager.insertMember(r.Context(), member); err != nil {
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "workspace.member.add", Outcome: "success", Detail: "member capability granted"})
	writeJSON(w, http.StatusCreated, member)
}

func (h *passwordManagerHandlers) removeMember(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeMemberChange(r); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	principal := strings.TrimSpace(mux.Vars(r)["principal"])
	if principal == "" {
		writeVaultError(w, errors.New("principal is required"))
		return
	}
	if h.manager.memory {
		if err := h.manager.revokeMemoryMember(workspace, principal); err != nil {
			writeVaultError(w, err)
			return
		}
		h.manager.removePrincipalFromGrantSnapshots(r.Context(), workspace, principal)
		writeJSON(w, http.StatusOK, map[string]any{"principal_id": principal, "status": "revoked"})
		return
	}
	var role, status string
	if err := h.manager.db.QueryRowContext(r.Context(), `SELECT role,status FROM pm_workspace_members WHERE workspace_id=$1 AND principal_id=$2`, workspace, principal).Scan(&role, &status); err != nil {
		writeVaultError(w, err)
		return
	}
	if status != "active" || role == "owner" {
		writeVaultError(w, errAccessDenied)
		return
	}
	result, err := h.manager.db.ExecContext(r.Context(), `UPDATE pm_workspace_members SET status='revoked',revoked_at=CURRENT_TIMESTAMP WHERE workspace_id=$1 AND principal_id=$2 AND status='active'`, workspace, principal)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	if count, _ := result.RowsAffected(); count != 1 {
		writeVaultError(w, errAccessDenied)
		return
	}
	_, _ = h.manager.db.ExecContext(r.Context(), `UPDATE pm_owner_tokens SET status='revoked',revoked_at=CURRENT_TIMESTAMP WHERE workspace_id=$1 AND principal_id=$2 AND status='active'`, workspace, principal)
	h.manager.removePrincipalFromGrantSnapshots(r.Context(), workspace, principal)
	h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "workspace.member.remove", Outcome: "success", Detail: "member capability revoked"})
	writeJSON(w, http.StatusOK, map[string]any{"principal_id": principal, "status": "revoked"})
}

func (p *PasswordManager) removeSnapshotMemberInMemory(workspace, principal string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, grant := range p.grants {
		if grant.WorkspaceID != workspace || grant.SelectorMode != "current_snapshot" || !contains(grant.Members, principal) {
			continue
		}
		members := make([]string, 0, len(grant.Members))
		for _, member := range grant.Members {
			if member != principal {
				members = append(members, member)
			}
		}
		grant.Members = members
		p.grants[id] = grant
	}
}

func (p *PasswordManager) listActiveMembers(workspace string) []workspaceMember {
	p.mu.RLock()
	members := make([]workspaceMember, 0)
	for _, member := range p.members {
		if member.WorkspaceID == workspace && member.Status == "active" {
			members = append(members, member)
		}
	}
	p.mu.RUnlock()
	return members
}

func (p *PasswordManager) insertMemoryMember(member workspaceMember) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := memberKey(member.WorkspaceID, member.PrincipalID)
	if existing, ok := p.members[key]; ok && existing.Status == "active" {
		return errMemberExists
	}
	p.members[key] = member
	return nil
}

func (p *PasswordManager) revokeMemoryMember(workspace, principal string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := memberKey(workspace, principal)
	member, ok := p.members[key]
	if !ok || member.Status != "active" || member.Role == "owner" {
		return errAccessDenied
	}
	now := time.Now().UTC()
	member.Status, member.RevokedAt = "revoked", now
	p.members[key] = member
	return nil
}

func (h *passwordManagerHandlers) authorizeMemberChange(r *http.Request) error {
	if err := h.authorize(r); err != nil {
		return err
	}
	return requireCapability(r, capabilityMemberManage)
}

func (p *PasswordManager) insertMember(ctx context.Context, member workspaceMember) error {
	if p.memory {
		return p.insertMemoryMember(member)
	}
	_, err := p.db.ExecContext(ctx, `INSERT INTO pm_workspace_members(id,workspace_id,principal_id,role,status) VALUES($1,$2,$3,$4,'active')`, member.ID, member.WorkspaceID, member.PrincipalID, member.Role)
	if err != nil {
		message := strings.ToLower(err.Error())
		if strings.Contains(message, "unique") || strings.Contains(message, "constraint") {
			return errMemberExists
		}
	}
	return err
}
