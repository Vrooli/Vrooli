package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	gossh "golang.org/x/crypto/ssh"
)

type sshSignerSession struct {
	VaultID                                                                      string
	ItemRevision                                                                 int
	ID, Workspace, Actor, RunID, GrantID, ItemID, Destination, Principal, Status string
	RecoveryEpoch                                                                uint64
	Expires                                                                      time.Time
}

type sshSignerInput struct {
	GrantID         string `json:"grant_id"`
	ItemID          string `json:"item_id"`
	RunID           string `json:"run_id,omitempty"`
	Destination     string `json:"destination"`
	Principal       string `json:"principal"`
	DurationSeconds int    `json:"duration_seconds"`
}

type sshSignInput struct {
	Challenge string `json:"challenge"`
}

type sshSignResult struct {
	SignerID  string    `json:"signer_id"`
	Algorithm string    `json:"algorithm"`
	Signature string    `json:"signature"`
	ExpiresAt time.Time `json:"expires_at"`
}

func validateSSHDestination(destination, principal, target string) error {
	if destination == "" || principal == "" || strings.ContainsAny(destination, "\r\n") || strings.ContainsAny(principal, "\r\n") || target == "" || !strings.EqualFold(strings.TrimSpace(target), destination) {
		return errSSHDestinationDenied
	}
	return nil
}

func (p *PasswordManager) decryptSSHFields(ctx context.Context, workspace, vaultID, itemID string, item vaultRecord) (map[string]string, error) {
	vault, err := p.ensureVault(ctx, workspace, vaultID)
	if err != nil {
		return nil, err
	}
	if vault.Status == "locked" {
		return nil, errVaultLocked
	}
	fields, err := p.decrypt(vaultID, itemID, item.Ciphertext)
	if err != nil {
		return nil, errAccessDenied
	}
	return fields, nil
}

func validateSSHBinding(fields map[string]string, item vaultRecord, destination, principal string) error {
	boundPrincipal := strings.TrimSpace(fields["principal"])
	if boundPrincipal == "" {
		boundPrincipal = strings.TrimSpace(fields["username"])
	}
	for key := range fields {
		fields[key] = ""
	}
	if boundPrincipal == "" || boundPrincipal != principal {
		return errSSHDestinationDenied
	}
	target, err := credentialTarget(item.Meta.URI)
	if err != nil || !strings.EqualFold(target, destination) || item.Meta.Trashed || item.Meta.Type != "ssh" {
		return errSSHDestinationDenied
	}
	return nil
}

func (p *PasswordManager) createSSHSigner(ctx context.Context, workspace, actor string, input sshSignerInput) (sshSignerSession, error) {
	grant, err := p.getGrant(ctx, workspace, input.GrantID)
	if err != nil || !grantAvailable(grant) || !p.grantAllows(ctx, grant, actor, input.ItemID, "sign", time.Now().UTC()) {
		return sshSignerSession{}, errAccessDenied
	}
	destination, principal := strings.TrimSpace(input.Destination), strings.TrimSpace(input.Principal)
	if err := validateSSHDestination(destination, principal, grant.Target); err != nil {
		return sshSignerSession{}, err
	}
	input.DurationSeconds = credentialLifetime(input.DurationSeconds)
	recoveryEpoch, err := p.currentRecoveryEpoch(ctx, workspace)
	if err != nil {
		return sshSignerSession{}, err
	}
	item, err := p.loadItemRecord(ctx, workspace, grant.VaultID, input.ItemID)
	if err != nil {
		return sshSignerSession{}, err
	}
	fields, err := p.decryptSSHFields(ctx, workspace, grant.VaultID, input.ItemID, item)
	if err != nil {
		return sshSignerSession{}, err
	}
	if err := validateSSHBinding(fields, item, destination, principal); err != nil {
		return sshSignerSession{}, err
	}
	session := sshSignerSession{
		VaultID: grant.VaultID, ItemRevision: item.Meta.Revision, ID: uuid.NewString(),
		Workspace: workspace, Actor: actor, RunID: strings.TrimSpace(input.RunID),
		GrantID: grant.ID, ItemID: input.ItemID, Destination: destination, Principal: principal,
		Status: "active", RecoveryEpoch: recoveryEpoch, Expires: time.Now().UTC().Add(time.Duration(input.DurationSeconds) * time.Second),
	}
	p.mu.Lock()
	p.sshSigners[session.ID] = session
	p.mu.Unlock()
	return session, nil
}

func (p *PasswordManager) activeSSHSigner(ctx context.Context, workspace, actor, id string) (sshSignerSession, error) {
	p.mu.RLock()
	session, ok := p.sshSigners[id]
	p.mu.RUnlock()
	currentEpoch, epochErr := p.currentRecoveryEpoch(ctx, workspace)
	if epochErr != nil || !ok || session.Workspace != workspace || session.Actor != actor || session.Status != "active" || session.RecoveryEpoch != currentEpoch || time.Now().UTC().After(session.Expires) {
		return sshSignerSession{}, errAccessDenied
	}
	return session, nil
}

func parseSSHSigner(fields map[string]string) (gossh.Signer, error) {
	privateKey := []byte(fields["private_key"])
	if len(privateKey) == 0 {
		privateKey = []byte(fields["key"])
	}
	var signer gossh.Signer
	var err error
	if passphrase := fields["passphrase"]; passphrase != "" {
		signer, err = gossh.ParsePrivateKeyWithPassphrase(privateKey, []byte(passphrase))
	} else {
		signer, err = gossh.ParsePrivateKey(privateKey)
	}
	for i := range privateKey {
		privateKey[i] = 0
	}
	for key := range fields {
		fields[key] = ""
	}
	if err != nil {
		return nil, errAccessDenied
	}
	return signer, nil
}

// Recheck both the lease and the item revision before opening a private key.
func (p *PasswordManager) authorizedSSHSigner(ctx context.Context, session sshSignerSession) (gossh.Signer, grantRecord, error) {
	grant, err := p.getGrant(ctx, session.Workspace, session.GrantID)
	if err != nil || !p.grantAllows(ctx, grant, session.Actor, session.ItemID, "sign", time.Now().UTC()) {
		return nil, grantRecord{}, errAccessDenied
	}
	item, err := p.loadItemRecord(ctx, session.Workspace, grant.VaultID, session.ItemID)
	if err != nil || item.Meta.Trashed || item.Meta.Revision != session.ItemRevision {
		return nil, grantRecord{}, errAccessDenied
	}
	fields, err := p.decryptSSHFields(ctx, session.Workspace, grant.VaultID, session.ItemID, item)
	if err != nil {
		return nil, grantRecord{}, err
	}
	signer, err := parseSSHSigner(fields)
	return signer, grant, err
}

func (p *PasswordManager) signSSH(ctx context.Context, workspace, actor, id string, input sshSignInput) (sshSignResult, error) {
	p.credentialUseMu.Lock()
	defer p.credentialUseMu.Unlock()
	session, err := p.activeSSHSigner(ctx, workspace, actor, id)
	if err != nil {
		return sshSignResult{}, err
	}
	challenge, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(input.Challenge))
	if err != nil || len(challenge) == 0 || len(challenge) > 64*1024 {
		return sshSignResult{}, errors.New("ssh challenge must be base64url and between 1 byte and 64 KiB")
	}
	signer, grant, err := p.authorizedSSHSigner(ctx, session)
	if err != nil {
		return sshSignResult{}, err
	}
	if err := p.consumeCredentialGrant(ctx, workspace, grant); err != nil {
		return sshSignResult{}, err
	}
	signature, err := signer.Sign(rand.Reader, challenge)
	if err != nil {
		return sshSignResult{}, errAccessDenied
	}
	encoded := base64.RawStdEncoding.EncodeToString(append([]byte(signature.Format), signature.Blob...))
	return sshSignResult{SignerID: session.ID, Algorithm: signer.PublicKey().Type(), Signature: encoded, ExpiresAt: session.Expires}, nil
}
