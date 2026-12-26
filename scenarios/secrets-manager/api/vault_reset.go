package main

import (
	"context"
	"net/http"
	"strings"
)

// The printed code is consumed once. Keep the installation key intact so that
// encrypted items remain readable. A replacement verifier belongs to the same
// private database as the reset record. It wins over the installation verifier.
func (v *privateVault) resetPassphrase(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code       string `json:"code"`
		Passphrase string `json:"passphrase"`
	}
	if err := decodeBoundedJSON(r, &in, 2048); err != nil {
		writeVaultError(w, errAccessDenied)
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	ctx := r.Context()
	digest := ownerTokenDigest(strings.TrimSpace(in.Code))
	var matched bool
	if err := v.manager.db.QueryRowContext(ctx, `SELECT recovery_digest=$1 FROM pm_private_setup WHERE id=1`, digest).Scan(&matched); err != nil || !matched {
		v.manager.recordAudit(ctx, auditEvent{WorkspaceID: "local", ActorID: "unknown", Action: "recovery.reset", Outcome: "denied", Detail: "printed code rejected"})
		writeVaultError(w, errAccessDenied)
		return
	}
	hash, err := readVerifier(strings.NewReader(in.Passphrase))
	if err != nil {
		writeJSON(w, 400, map[string]string{"message": "Use a new passphrase of 12 to 72 bytes."})
		return
	}
	if _, err := v.manager.activateRecovery(ctx, "local", "local-owner", 0); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := v.manager.lock(ctx, "local", "personal", true); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := v.replaceVerifier(ctx, hash, digest); err != nil {
		writeVaultError(w, err)
		return
	}
	clear(v.sessions)
	clear(v.ceremonies)
	clear(v.pairs)
	v.manager.proofMu.Lock()
	v.manager.proofHash = []byte(hash)
	v.manager.proofMu.Unlock()
	v.manager.recordAudit(ctx, auditEvent{WorkspaceID: "local", ActorID: "local-owner", Action: "recovery.reset", Outcome: "success", Detail: "printed code consumed and devices removed"})
	writeJSON(w, 200, map[string]string{"status": "locked"})
}

func (v *privateVault) replaceVerifier(ctx context.Context, hash, digest string) error {
	tx, err := v.manager.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE pm_private_setup SET verifier=$1,recovery_digest='',tested=FALSE,completed=FALSE WHERE id=1 AND recovery_digest=$2`, hash, digest)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return errAccessDenied
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM pm_private_passkeys; UPDATE pm_private_devices SET revoked_at=CURRENT_TIMESTAMP WHERE revoked_at IS NULL;
 UPDATE pm_machine_principals SET status='revoked',revoked_at=CURRENT_TIMESTAMP WHERE workspace_id='local' AND status='active'`); err != nil {
		return err
	}
	return tx.Commit()
}
