package main

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
)

func requestIdentity(r *http.Request) (string, string) {
	if auth, ok := r.Context().Value(ownerAuthContextKey{}).(ownerAuthContext); ok {
		return auth.WorkspaceID, auth.PrincipalID
	}
	return requestIdentityFromHeaders(r)
}

func (h *passwordManagerHandlers) authorize(r *http.Request) error {
	if local, _ := r.Context().Value(privateOwnerKey{}).(bool); local {
		return nil
	}
	if authorizationPolicy.Current().Open() {
		// Open mode is the deliberate testing and pre-maturity mode: the
		// policy has already decided every caller is the owner, so the boundary
		// has nothing left to verify here.
		workspace, actor := requestIdentityFromHeaders(r)
		setOwnerAuthContext(r, authorizationPolicy.Current().OpenPrincipal(workspace, actor))
		return nil
	}
	auth, _ := r.Context().Value(ownerAuthContextKey{}).(ownerAuthContext)
	worker := auth.Role == "agent" || auth.Role == "machine"
	if h.manager.memory {
		if !worker {
			workspace, actor := requestIdentity(r)
			setOwnerAuthContext(r, ownerAuthContext{WorkspaceID: workspace, PrincipalID: actor, Role: "owner"})
		}
		return nil
	}
	if auth.PrincipalID != "" {
		if worker || auth.Role == "owner" {
			return nil
		}
		if auth.Role == "" {
			return h.authorizeMember(r, auth)
		}
	}
	return h.authorizeOwnerToken(r)
}

func (h *passwordManagerHandlers) authorizeMember(r *http.Request, auth ownerAuthContext) error {
	if !workspaceAllowed(auth.WorkspaceID) || h.manager.db == nil {
		return errAccessDenied
	}
	var role, status string
	if err := h.manager.db.QueryRowContext(r.Context(), `SELECT role,status FROM pm_workspace_members WHERE workspace_id=$1 AND principal_id=$2`, auth.WorkspaceID, auth.PrincipalID).Scan(&role, &status); err != nil {
		return errAccessDenied
	}
	if status != "active" || !supportedWorkspaceRole(role) {
		return errAccessDenied
	}
	setOwnerAuthContext(r, ownerAuthContext{WorkspaceID: auth.WorkspaceID, PrincipalID: auth.PrincipalID, Role: role, AuthenticatedAt: auth.AuthenticatedAt})
	return nil
}

func (h *passwordManagerHandlers) authorizeOwnerToken(r *http.Request) error {
	workspace, _ := requestIdentityFromHeaders(r)
	if !workspaceAllowed(workspace) {
		return errAccessDenied
	}
	configured, _ := configuredSecretsManagerOwnerToken()
	raw := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer "))
	if raw == "" {
		return errAccessDenied
	}
	if configured != "" {
		if subtle.ConstantTimeCompare([]byte(raw), []byte(configured)) != 1 {
			return errAccessDenied
		}
		setOwnerAuthContext(r, ownerAuthContext{WorkspaceID: workspace, PrincipalID: "local-owner", Role: "owner"})
		return nil
	}
	if h.manager.db == nil {
		return errOwnerAuthMissing
	}
	digest := ownerTokenDigest(raw)
	var principalID, role, status string
	if err := h.manager.db.QueryRowContext(r.Context(), `SELECT principal_id,role,status FROM pm_owner_tokens WHERE token_digest=$1 AND workspace_id=$2`, digest, workspace).Scan(&principalID, &role, &status); err != nil {
		return errAccessDenied
	}
	if status != "active" || !supportedWorkspaceRole(role) {
		return errAccessDenied
	}
	setOwnerAuthContext(r, ownerAuthContext{WorkspaceID: workspace, PrincipalID: principalID, Role: role})
	return nil
}

func supportedWorkspaceRole(role string) bool {
	switch role {
	case "owner", "admin", "member", "viewer", "security-operator":
		return true
	default:
		return false
	}
}

type workspaceCapability string

const (
	capabilityMetadataRead workspaceCapability = "metadata.read"
	capabilityItemWrite    workspaceCapability = "item.write"
	capabilitySecretReveal workspaceCapability = "secret.reveal"
	capabilityGrantManage  workspaceCapability = "grant.manage"
	capabilityAuditRead    workspaceCapability = "audit.read"
	capabilityMemberManage workspaceCapability = "member.manage"
	capabilityVaultManage  workspaceCapability = "vault.manage"
)

func requireCapability(r *http.Request, capability workspaceCapability) error {
	auth, ok := r.Context().Value(ownerAuthContextKey{}).(ownerAuthContext)
	if !ok || auth.PrincipalID == "" {
		return errAccessDenied
	}
	if authorizationPolicy.Current().capabilityAllowed(auth.Role, capability) {
		return nil
	}
	return errAccessDenied
}

func requestIdentityFromHeaders(r *http.Request) (string, string) {
	workspace := strings.TrimSpace(r.Header.Get("X-Workspace-ID"))
	if workspace == "" {
		workspace = "local"
	}
	actor := strings.TrimSpace(r.Header.Get("X-Actor-ID"))
	if actor == "" {
		actor = "local-owner"
	}
	return workspace, actor
}

func setOwnerAuthContext(r *http.Request, auth ownerAuthContext) {
	*r = *r.WithContext(context.WithValue(r.Context(), ownerAuthContextKey{}, auth))
}
