package main

import (
	"net/http"

	"golang.org/x/crypto/bcrypt"
)

const proofHashEnv = "SECRETS_MANAGER_PASSPHRASE_HASH"

// Limit concurrent expensive checks independently of the item and session locks.
var proofSlots = make(chan struct{}, 2)

func (p *PasswordManager) proofConfigured() bool {
	p.proofMu.RLock()
	defer p.proofMu.RUnlock()
	return len(p.proofHash) > 0
}

func (p *PasswordManager) verifyPassphrase(passphrase string) error {
	p.proofMu.RLock()
	defer p.proofMu.RUnlock()
	if len(passphrase) == 0 || len(passphrase) > 72 || len(p.proofHash) == 0 {
		return errAssuranceRequired
	}
	select {
	case proofSlots <- struct{}{}:
		defer func() { <-proofSlots }()
	default:
		return errAssuranceRequired
	}
	if bcrypt.CompareHashAndPassword(p.proofHash, []byte(passphrase)) != nil {
		return errAssuranceRequired
	}
	return nil
}

func (p *PasswordManager) checkProof(r *http.Request, action, passphrase string) error {
	if authorizationPolicy.Current().Open() {
		return nil
	}
	return p.verifyAndRecordProof(r, action, passphrase)
}

func (p *PasswordManager) verifyAndRecordProof(r *http.Request, action, passphrase string) error {
	if err := p.verifyPassphrase(passphrase); err != nil {
		workspace, actor := requestIdentity(r)
		p.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: action, Outcome: "denied", Detail: "passphrase verification failed"})
		return err
	}
	return nil
}

func configuredProofHash() []byte {
	value, _ := resolveSecretsManagerCredential(proofHashEnv, "vrooli/secrets-manager/owner", "passphrase-hash")
	hash := []byte(value)
	if _, err := bcrypt.Cost(hash); err != nil {
		return nil
	}
	return hash
}
