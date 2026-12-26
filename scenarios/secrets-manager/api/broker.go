package main

import (
	"context"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
)

type brokerSession struct {
	ID, TokenDigest, Workspace, Actor, RunID, GrantID, ItemID, Origin, Status string
	ResolvedIPs                                                               []string
	OneUse                                                                    bool
	UseCount                                                                  int
	RecoveryEpoch                                                             uint64
	Expires                                                                   time.Time
}

type brokerSessionInput struct {
	GrantID       string `json:"grant_id"`
	ItemID        string `json:"item_id"`
	RunID         string `json:"run_id,omitempty"`
	TargetOrigin  string `json:"target_origin"`
	AllowInternal bool   `json:"allow_internal"`
	DurationSec   int    `json:"duration_seconds"`
	OneUse        bool   `json:"one_use"`
}

type brokerOperationInput struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

type brokerOperationResponse struct {
	Status        int               `json:"status"`
	Headers       map[string]string `json:"headers"`
	Body          string            `json:"body,omitempty"`
	BodyTruncated bool              `json:"body_truncated"`
	Projection    string            `json:"projection"`
}

func (p *PasswordManager) createBrokerSession(ctx context.Context, workspace, actor string, input brokerSessionInput) (brokerSession, string, error) {
	grant, err := p.getGrant(ctx, workspace, input.GrantID)
	if err != nil {
		return brokerSession{}, "", err
	}
	if !p.grantAllows(ctx, grant, actor, input.ItemID, "use", time.Now().UTC()) || !grantAvailable(grant) {
		return brokerSession{}, "", errAccessDenied
	}
	origin, resolvedIPs, err := input.resolveTarget(grant)
	if err != nil {
		return brokerSession{}, "", err
	}
	// DNS resolution can block. Recheck after it, under the same lock
	// used by Everyone out, before publishing a new handle.
	p.credentialUseMu.Lock()
	defer p.credentialUseMu.Unlock()
	grant, err = p.getGrant(ctx, workspace, input.GrantID)
	if err != nil || !p.grantAllows(ctx, grant, actor, input.ItemID, "use", time.Now()) || !grantAvailable(grant) {
		return brokerSession{}, "", errAccessDenied
	}
	if input.DurationSec <= 0 || input.DurationSec > 300 {
		input.DurationSec = 120
	}
	if grant.OneUse {
		input.OneUse = true
		if err := p.consumeGrantUse(ctx, workspace, grant.ID); err != nil {
			return brokerSession{}, "", errAccessDenied
		}
	}
	return p.issueBroker(ctx, workspace, actor, input, origin, resolvedIPs)
}

func (input brokerSessionInput) resolveTarget(grant grantRecord) (string, []string, error) {
	origin, resolvedIPs, err := resolveBrokerOrigin(input.TargetOrigin, input.AllowInternal)
	if err != nil {
		return "", nil, err
	}
	if strings.TrimSpace(grant.Target) == "" {
		return "", nil, errors.New("broker grant must pin a target origin")
	}
	grantOrigin, _, err := resolveBrokerOrigin(grant.Target, input.AllowInternal)
	if err != nil || grantOrigin != origin {
		return "", nil, errAccessDenied
	}
	return origin, resolvedIPs, nil
}

func (p *PasswordManager) issueBroker(ctx context.Context, workspace, actor string, input brokerSessionInput, origin string, resolvedIPs []string) (brokerSession, string, error) {
	recoveryEpoch, err := p.currentRecoveryEpoch(ctx, workspace)
	if err != nil {
		return brokerSession{}, "", err
	}
	raw := make([]byte, 32)
	if _, err := io.ReadFull(cryptorand.Reader, raw); err != nil {
		return brokerSession{}, "", err
	}
	// The session token is returned once as a capability. Only its digest is
	// stored, so a metadata read cannot recreate it.
	token := hex.EncodeToString(raw)
	digest := sha256.Sum256([]byte(token))
	session := brokerSession{ID: uuid.NewString(), TokenDigest: hex.EncodeToString(digest[:]), Workspace: workspace, Actor: actor, RunID: strings.TrimSpace(input.RunID), GrantID: input.GrantID, ItemID: input.ItemID, Origin: origin, ResolvedIPs: resolvedIPs, Status: "active", OneUse: input.OneUse, RecoveryEpoch: recoveryEpoch, Expires: time.Now().UTC().Add(time.Duration(input.DurationSec) * time.Second)}
	if p.memory {
		p.mu.Lock()
		p.brokers[session.ID] = session
		p.mu.Unlock()
		p.recordAudit(ctx, auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "broker.session.create", ItemID: session.ItemID, Outcome: "success", Detail: "origin-bound bounded session"})
		return session, token, nil
	}
	_, err = p.db.ExecContext(ctx, `INSERT INTO pm_broker_sessions(id,token_digest,workspace_id,actor_id,run_id,grant_id,item_id,target_origin,resolved_ips,expires_at,status,one_use,use_count,recovery_epoch) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'active',$11,0,$12)`, session.ID, session.TokenDigest, session.Workspace, session.Actor, session.RunID, session.GrantID, session.ItemID, session.Origin, strings.Join(session.ResolvedIPs, ","), session.Expires, session.OneUse, session.RecoveryEpoch)
	if err == nil {
		p.recordAudit(ctx, auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "broker.session.create", ItemID: session.ItemID, Outcome: "success", Detail: "origin-bound bounded session"})
	}
	return session, token, err
}

func (p *PasswordManager) brokerSessionFor(ctx context.Context, workspace, actor, token string) (brokerSession, error) {
	digest := sha256.Sum256([]byte(token))
	digestText := hex.EncodeToString(digest[:])
	session, err := p.loadBroker(ctx, digestText)
	if err != nil || session.ID == "" || session.Workspace != workspace || session.Actor != actor {
		return brokerSession{}, errAccessDenied
	}
	current, err := p.currentRecoveryEpoch(ctx, workspace)
	if err != nil || session.RecoveryEpoch != current || session.Status != "active" || (session.OneUse && session.UseCount > 0) || !time.Now().Before(session.Expires) {
		return brokerSession{}, errAccessDenied
	}
	return session, nil
}

func (p *PasswordManager) loadBroker(ctx context.Context, digestText string) (brokerSession, error) {
	if p.memory {
		p.mu.RLock()
		var found brokerSession
		for _, session := range p.brokers {
			if session.TokenDigest == digestText {
				found = session
				break
			}
		}
		p.mu.RUnlock()
		return found, nil
	}
	var session brokerSession
	var resolvedIPs string
	err := p.db.QueryRowContext(ctx, `SELECT id,token_digest,workspace_id,actor_id,run_id,grant_id,item_id,target_origin,resolved_ips,expires_at,status,one_use,use_count,recovery_epoch FROM pm_broker_sessions WHERE token_digest=$1`, digestText).Scan(&session.ID, &session.TokenDigest, &session.Workspace, &session.Actor, &session.RunID, &session.GrantID, &session.ItemID, &session.Origin, &resolvedIPs, &session.Expires, &session.Status, &session.OneUse, &session.UseCount, &session.RecoveryEpoch)
	session.ResolvedIPs = splitResolvedIPs(resolvedIPs)
	return session, err
}

func (p *PasswordManager) brokerItem(ctx context.Context, workspace, itemID string) (vaultRecord, error) {
	var record vaultRecord
	if p.memory {
		p.mu.RLock()
		record = p.items[itemID]
		p.mu.RUnlock()
		if record.ID() == "" || record.Workspace != workspace || record.Meta.Trashed {
			return vaultRecord{}, errAccessDenied
		}
	} else {
		var encrypted, vaultID, uri string
		if err := p.db.QueryRowContext(ctx, `SELECT vault_id,encrypted_payload,COALESCE(uri,'') FROM pm_items WHERE id=$1 AND workspace_id=$2 AND trashed=FALSE`, itemID, workspace).Scan(&vaultID, &encrypted, &uri); err != nil {
			return vaultRecord{}, err
		}
		record = vaultRecord{Meta: VaultItem{ID: itemID, VaultID: vaultID, URI: uri}, Workspace: workspace, Ciphertext: encrypted}
	}
	return record, nil
}

func (p *PasswordManager) brokerSecret(ctx context.Context, workspace, itemID, origin string) (string, error) {
	record, err := p.brokerItem(ctx, workspace, itemID)
	if err != nil {
		return "", err
	}
	// Older API keys may only have a grant target. Where the item also
	// names an origin, both must still agree at the point of use.
	if record.Meta.URI != "" {
		current, err := browserTargetOrigin(record.Meta.URI)
		if err != nil || current != origin {
			return "", errAccessDenied
		}
	}
	vault, err := p.ensureVault(ctx, workspace, record.Meta.VaultID)
	if err != nil {
		return "", err
	}
	if vault.Status == "locked" {
		return "", errVaultLocked
	}
	fields, err := p.decrypt(record.Meta.VaultID, itemID, record.Ciphertext)
	if err != nil {
		return "", err
	}
	for _, field := range []string{"token", "api_key", "password", "secret"} {
		if value := fields[field]; value != "" {
			return value, nil
		}
	}
	return "", errors.New("item has no supported broker credential field")
}

// ID gives broker code a metadata-safe existence check without exposing a
// payload or adding a second item representation.
func (r vaultRecord) ID() string { return r.Meta.ID }
