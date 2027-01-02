package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

func (p *PasswordManager) enrollMachinePrincipal(ctx context.Context, workspace, actor string, input machinePrincipalInput) (machinePrincipalRecord, string, error) {
	input.MachineID = strings.TrimSpace(input.MachineID)
	input.Label = strings.TrimSpace(input.Label)
	if input.MachineID == "" || len(input.MachineID) > 128 || input.Label == "" || len(input.Label) > 128 {
		return machinePrincipalRecord{}, "", errors.New("machine_id and label are required and must be at most 128 characters")
	}
	raw := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, raw); err != nil {
		return machinePrincipalRecord{}, "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	record := machinePrincipalRecord{ID: "machine:" + uuid.NewString(), WorkspaceID: workspace, MachineID: input.MachineID, Label: input.Label, TokenDigest: ownerTokenDigest(token), Status: "active", CreatedBy: actor, CreatedAt: time.Now().UTC()}
	if p.memory {
		if err := p.insertMemoryMachine(record); err != nil {
			return machinePrincipalRecord{}, "", err
		}
		return record, token, nil
	}
	_, err := p.db.ExecContext(ctx, `INSERT INTO pm_machine_principals(id,workspace_id,machine_id,label,token_digest,status,created_by) VALUES($1,$2,$3,$4,$5,'active',$6)`, record.ID, record.WorkspaceID, record.MachineID, record.Label, record.TokenDigest, record.CreatedBy)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return machinePrincipalRecord{}, "", errMachineExists
		}
		return machinePrincipalRecord{}, "", err
	}
	return record, token, nil
}

// AuthenticateMachinePrincipal verifies a one-time-disclosed machine token.
// It returns a machine actor context; it never creates an Agent Manager
// identity and never accepts a caller-supplied principal ID.
func (p *PasswordManager) AuthenticateMachinePrincipal(ctx context.Context, workspace, token string) (ownerAuthContext, error) {
	workspace = strings.TrimSpace(workspace)
	token = strings.TrimSpace(token)
	if workspace == "" || token == "" {
		return ownerAuthContext{}, errAccessDenied
	}
	digest := ownerTokenDigest(token)
	if p.memory {
		p.mu.RLock()
		defer p.mu.RUnlock()
		for _, record := range p.machines {
			if record.WorkspaceID == workspace && record.TokenDigest == digest && record.Status == "active" {
				return ownerAuthContext{WorkspaceID: workspace, PrincipalID: record.ID, Role: "machine"}, nil
			}
		}
		return ownerAuthContext{}, errAccessDenied
	}
	var principalID, status string
	if err := p.db.QueryRowContext(ctx, `SELECT id,status FROM pm_machine_principals WHERE token_digest=$1 AND workspace_id=$2`, digest, workspace).Scan(&principalID, &status); err != nil || status != "active" {
		return ownerAuthContext{}, errAccessDenied
	}
	return ownerAuthContext{WorkspaceID: workspace, PrincipalID: principalID, Role: "machine"}, nil
}

func (h *passwordManagerHandlers) enrollMachinePrincipal(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireApprover(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var input machinePrincipalInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	record, token, err := h.manager.enrollMachinePrincipal(r.Context(), workspace, actor, input)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "machine_principal.enroll", Outcome: "success", Detail: "token disclosed once"})
	writeJSON(w, http.StatusCreated, map[string]any{"id": record.ID, "workspace_id": workspace, "machine_id": record.MachineID, "label": record.Label, "status": record.Status, "enrollment_token": token, "token_once": true})
}

func (h *passwordManagerHandlers) listMachinePrincipals(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMemberManage); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	principals := make([]map[string]any, 0)
	if h.manager.memory {
		h.manager.mu.RLock()
		for _, record := range h.manager.machines {
			if record.WorkspaceID == workspace {
				principals = append(principals, map[string]any{"id": record.ID, "workspace_id": workspace, "machine_id": record.MachineID, "label": record.Label, "status": record.Status, "created_at": record.CreatedAt})
			}
		}
		h.manager.mu.RUnlock()
	} else {
		rows, err := h.manager.db.QueryContext(r.Context(), `SELECT id,workspace_id,machine_id,label,status,created_at FROM pm_machine_principals WHERE workspace_id=$1 ORDER BY created_at`, workspace)
		if err != nil {
			writeVaultError(w, err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var id, workspaceID, machineID, label, status string
			var createdAt time.Time
			if err := rows.Scan(&id, &workspaceID, &machineID, &label, &status, &createdAt); err != nil {
				writeVaultError(w, err)
				return
			}
			principals = append(principals, map[string]any{"id": id, "workspace_id": workspaceID, "machine_id": machineID, "label": label, "status": status, "created_at": createdAt})
		}
		if err := rows.Err(); err != nil {
			writeVaultError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"machine_principals": principals})
}

func (h *passwordManagerHandlers) revokeMachinePrincipal(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireApprover(r); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	id := mux.Vars(r)["id"]
	if h.manager.memory {
		h.manager.mu.Lock()
		record, ok := h.manager.machines[id]
		if !ok || record.WorkspaceID != workspace {
			h.manager.mu.Unlock()
			writeVaultError(w, sql.ErrNoRows)
			return
		}
		record.Status = "revoked"
		record.RevokedAt = time.Now().UTC()
		h.manager.machines[id] = record
		h.manager.mu.Unlock()
	} else {
		result, err := h.manager.db.ExecContext(r.Context(), `UPDATE pm_machine_principals SET status='revoked',revoked_at=CURRENT_TIMESTAMP WHERE id=$1 AND workspace_id=$2 AND status='active'`, id, workspace)
		if err != nil {
			writeVaultError(w, err)
			return
		}
		if count, _ := result.RowsAffected(); count == 0 {
			writeVaultError(w, sql.ErrNoRows)
			return
		}
	}
	h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "machine_principal.revoke", Outcome: "success", Detail: "machine token revoked"})
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "status": "revoked"})
}

func (p *PasswordManager) insertMemoryMachine(record machinePrincipalRecord) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, existing := range p.machines {
		if existing.WorkspaceID == record.WorkspaceID && existing.MachineID == record.MachineID && existing.Status == "active" {
			return errMachineExists
		}
	}
	p.machines[record.ID] = record
	return nil
}
