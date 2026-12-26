package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

func ownerTokenDigest(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

func workspaceAllowed(workspace string) bool {
	workspace = strings.TrimSpace(workspace)
	if workspace == "" {
		return false
	}
	configured := strings.TrimSpace(getEnv("SECRETS_MANAGER_WORKSPACE_ID"))
	if configured == "" {
		configured = "local"
	}
	if workspace == configured {
		return true
	}
	for _, candidate := range strings.Split(getEnv("SECRETS_MANAGER_ALLOWED_WORKSPACES"), ",") {
		if strings.TrimSpace(candidate) == workspace {
			return true
		}
	}
	return false
}

type enrollmentInput struct {
	BootstrapToken string `json:"bootstrap_token"`
}

func (h *passwordManagerHandlers) enrollmentStatus(w http.ResponseWriter, r *http.Request) {
	workspace, _ := requestIdentityFromHeaders(r)
	if !workspaceAllowed(workspace) {
		writeVaultError(w, errAccessDenied)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	owner, _ := configuredSecretsManagerOwnerToken()
	status := map[string]any{
		"owner_token_configured": owner != "",
		"passphrase_configured":  h.manager.proofConfigured(),
		"key_available":          len(h.manager.key) == 32,
		"member_configured":      false,
		"workspace_id":           workspace,
		"bootstrap_configured":   strings.TrimSpace(getEnv("SECRETS_MANAGER_OWNER_BOOTSTRAP_TOKEN")) != "",
		"role_model":             []string{"owner", "admin", "member", "viewer"},
		"enrolled":               false,
	}
	if h.manager.memory {
		h.manager.mu.RLock()
		_, status["enrolled"] = h.manager.enrollments[workspace]
		for _, m := range h.manager.members {
			if m.WorkspaceID == workspace && m.Status == "active" && m.PrincipalID != "owner" {
				status["member_configured"] = true
				break
			}
		}
		h.manager.mu.RUnlock()
		writeJSON(w, http.StatusOK, status)
		return
	}
	var enrolled, members bool
	err := h.manager.db.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM pm_workspace_enrollments WHERE workspace_id=$1 AND status='enrolled'),
		EXISTS(SELECT 1 FROM pm_workspace_members WHERE workspace_id=$1 AND status='active' AND principal_id <> 'owner')`, workspace).Scan(&enrolled, &members)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	if entry := h.manager.personalEntry(r); entry != "" {
		status["personal_entry"] = entry
	}
	status["enrolled"] = enrolled
	status["member_configured"] = members
	writeJSON(w, http.StatusOK, status)
}

func (h *passwordManagerHandlers) completeEnrollment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input enrollmentInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	configured := strings.TrimSpace(getEnv("SECRETS_MANAGER_OWNER_BOOTSTRAP_TOKEN"))
	provided := strings.TrimSpace(input.BootstrapToken)
	if configured == "" || provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(configured)) != 1 {
		writeVaultError(w, errOwnerAuthMissing)
		return
	}
	workspace, _ := requestIdentityFromHeaders(r)
	if !workspaceAllowed(workspace) {
		writeVaultError(w, errAccessDenied)
		return
	}
	ownerToken, _, err := randomCapability()
	if err != nil {
		writeVaultError(w, err)
		return
	}
	digest := ownerTokenDigest(ownerToken)
	principalID := "owner"
	if h.manager.memory {
		h.manager.mu.Lock()
		defer h.manager.mu.Unlock()
		if _, exists := h.manager.enrollments[workspace]; exists {
			writeVaultError(w, errWorkspaceEnrolled)
			return
		}
		h.manager.enrollments[workspace] = workspaceEnrollment{WorkspaceID: workspace, Status: "enrolled", EnrolledBy: principalID, EnrolledAt: time.Now().UTC()}
		h.manager.members[workspace+":"+principalID] = workspaceMember{ID: uuid.NewString(), WorkspaceID: workspace, PrincipalID: principalID, Role: "owner", Status: "active", CreatedAt: time.Now().UTC()}
		h.manager.ownerTokens[digest] = ownerTokenRecord{WorkspaceID: workspace, PrincipalID: principalID, Role: "owner", Status: "active"}
		writeJSON(w, http.StatusCreated, map[string]any{"workspace_id": workspace, "principal_id": principalID, "role": "owner", "owner_token": ownerToken, "token_once": true})
		return
	}
	if err := h.manager.persistEnrollment(r.Context(), workspace, principalID, digest); err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"workspace_id": workspace, "principal_id": principalID, "role": "owner", "owner_token": ownerToken, "token_once": true})
}

func (p *PasswordManager) persistEnrollment(ctx context.Context, workspace, principalID, digest string) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `INSERT INTO pm_workspace_enrollments(workspace_id,status,enrolled_by) VALUES($1,'enrolled',$2) ON CONFLICT (workspace_id) DO NOTHING`, workspace, principalID)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return errWorkspaceEnrolled
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO pm_workspace_members(id,workspace_id,principal_id,role,status) VALUES($1,$2,$3,'owner','active')`, uuid.NewString(), workspace, principalID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO pm_owner_tokens(token_digest,workspace_id,principal_id,role,status) VALUES($1,$2,$3,'owner','active')`, digest, workspace, principalID); err != nil {
		return err
	}
	return tx.Commit()
}
