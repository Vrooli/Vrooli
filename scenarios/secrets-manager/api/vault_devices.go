package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Private installation state stays in its own SQLite store. A pairing request
// lives only in memory. Restarting cancels every unfinished exchange.
const privateSchema = `
CREATE TABLE IF NOT EXISTS pm_private_devices (
 id TEXT PRIMARY KEY, kind TEXT NOT NULL, label TEXT NOT NULL,
 digest TEXT NOT NULL UNIQUE, created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 revoked_at TIMESTAMP
);
CREATE TABLE IF NOT EXISTS pm_private_setup (
 id INTEGER PRIMARY KEY CHECK(id=1), recovery_digest TEXT NOT NULL DEFAULT '',
 tested BOOLEAN NOT NULL DEFAULT FALSE, completed BOOLEAN NOT NULL DEFAULT FALSE,
 verifier TEXT NOT NULL DEFAULT ''
);
INSERT OR IGNORE INTO pm_private_setup(id) VALUES(1);` + passkeySchema

const (
	deviceHeader          = "X-Secrets-Manager-Device"
	nativeTransportHeader = "X-Secrets-Manager-Native-Host-Token"
)

type devicePair struct {
	kind, code, digest, label string
	expires                   time.Time
}
type privateSession struct {
	passkey passkeyLabel
	native  bool
	expires time.Time
	device  string
}
type pairedHostKey struct{}

func pairedNativeHost(r *http.Request) bool {
	verified, _ := r.Context().Value(pairedHostKey{}).(bool)
	return verified
}

func (v *privateVault) deviceID(ctx context.Context, kind, token string) string {
	if token == "" {
		return ""
	}
	var id string
	if v.manager.db.QueryRowContext(ctx, `SELECT id FROM pm_private_devices WHERE digest=$1 AND kind=$2 AND revoked_at IS NULL`, ownerTokenDigest(token), kind).Scan(&id) != nil {
		return ""
	}
	return id
}

func (v *privateVault) addDevice(ctx context.Context, kind, label string) (string, string, error) {
	token, _, err := randomCapability()
	if err != nil {
		return "", "", err
	}
	id := uuid.NewString()
	if kind == "agent" {
		id = "machine:" + id
	}
	tx, err := v.manager.db.BeginTx(ctx, nil)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = tx.Rollback() }()
	digest := ownerTokenDigest(token)
	if _, err = tx.ExecContext(ctx, `INSERT INTO pm_private_devices(id,kind,label,digest) VALUES($1,$2,$3,$4)`, id, kind, label, digest); err != nil {
		return "", "", err
	}
	if kind == "agent" {
		if _, err = tx.ExecContext(ctx, `INSERT INTO pm_machine_principals(id,workspace_id,machine_id,label,token_digest,status,created_by) VALUES($1,'local',$1,$2,$3,'active','local-owner')`, id, label, digest); err != nil {
			return "", "", err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO pm_planets(id,workspace_id,tool,project,principal_id,name,status,confirmed_at) VALUES($1,'local','paired',$1,$1,$2,'named',CURRENT_TIMESTAMP)`, id, label); err != nil {
			return "", "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", "", err
	}
	v.manager.recordAudit(ctx, auditEvent{WorkspaceID: "local", ActorID: "local-owner", Action: "device.join", Outcome: "success", RequestID: id, Detail: kind + " joined"})
	return id, token, nil
}

func (v *privateVault) pairing(w http.ResponseWriter, r *http.Request, id string) {
	var input struct {
		Kind  string `json:"kind"`
		Claim string `json:"claim_token"`
	}
	if err := decodeBoundedJSON(r, &input, 1024); err != nil {
		writeVaultError(w, errAccessDenied)
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	now := time.Now().UTC()
	codes := map[string]bool{}
	for key, p := range v.pairs {
		if !now.Before(p.expires) {
			delete(v.pairs, key)
		} else {
			codes[p.code] = true
		}
	}
	if id == "" {
		v.startPairing(w, input.Kind, codes, now)
		return
	}
	p := v.pairs[id]
	if p == nil || p.digest != ownerTokenDigest(input.Claim) {
		writeVaultError(w, errAccessDenied)
		return
	}
	if p.label == "" {
		writeJSON(w, 202, map[string]string{"status": "pending"})
		return
	}
	device, token, err := v.addDevice(r.Context(), p.kind, p.label)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	delete(v.pairs, id)
	writeJSON(w, 200, map[string]string{"id": device, "device_token": token, "kind": p.kind})
}

func (v *privateVault) devices(w http.ResponseWriter, r *http.Request) {
	endpoint := strings.TrimPrefix(r.URL.Path, "/api/v1/devices")
	if endpoint == "" && r.Method == "GET" {
		v.listDevices(w, r)
		return
	}
	if r.Method != "POST" {
		http.NotFound(w, r)
		return
	}
	var in struct {
		Code       string `json:"code"`
		Label      string `json:"label"`
		Kind       string `json:"kind"`
		Passphrase string `json:"passphrase"`
	}
	if err := decodeBoundedJSON(r, &in, 2048); err != nil {
		writeVaultError(w, errAccessDenied)
		return
	}
	if deviceActionNeedsProof(endpoint) {
		if err := v.manager.checkProof(r, "device.manage", in.Passphrase); err != nil {
			writeVaultError(w, err)
			return
		}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	switch {
	case endpoint == "/approve":
		v.approvePairing(w, in.Kind, in.Label, in.Code)
	case strings.HasSuffix(endpoint, "/revoke"):
		id := strings.TrimSuffix(strings.TrimPrefix(endpoint, "/"), "/revoke")
		if err := v.removeDevice(r.Context(), id); err != nil {
			writeVaultError(w, err)
			return
		}
		writeJSON(w, 200, map[string]string{"status": "done"})
	default:
		v.recoverySetup(w, r, endpoint, in.Code)
	}
}

func (v *privateVault) removeDevice(ctx context.Context, id string) error {
	tx, err := v.manager.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE pm_private_devices SET revoked_at=CURRENT_TIMESTAMP WHERE id=$1 AND revoked_at IS NULL`, id)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return errAccessDenied
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM pm_private_passkeys WHERE device_id=$1`, id); err != nil {
		return err
	}
	var grants []string
	if strings.HasPrefix(id, "machine:") {
		grants, err = revokeLinkedMachine(ctx, tx, id)
		if err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	clear(v.ceremonies)
	v.finishDeviceRevocation(ctx, id, grants)
	return nil
}

func (v *privateVault) finishDeviceRevocation(ctx context.Context, id string, grants []string) {
	for key, session := range v.sessions {
		if session.device == id || session.passkey.device == id {
			delete(v.sessions, key)
		}
	}
	v.manager.recordAudit(ctx, auditEvent{WorkspaceID: "local", ActorID: "local-owner", Action: "device.revoke", Outcome: "success", RequestID: id, Detail: "device removed"})
	if strings.HasPrefix(id, "machine:") {
		v.manager.signalAccessRequestChange()
		for _, grant := range grants {
			v.manager.terminateCredentialUse(ctx, "local", grant, "", "device_revoked")
		}
	}
}

// Emergency authority is deliberately dispatched directly. It never supplies
// an owner role to the ordinary router and cannot read a name or mint proof.
func (v *privateVault) emergency(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method == "GET" {
		counts, err := v.manager.summarizeAccess(r.Context(), "local")
		if err != nil {
			writeVaultError(w, err)
			return
		}
		writeJSON(w, 200, counts)
		return
	}
	report, err := v.manager.exitEveryone(r.Context(), "local")
	if err != nil {
		writeVaultError(w, err)
		return
	}
	v.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: "local", ActorID: id, Action: "access.exit_all", Outcome: "success", Detail: "emergency stop from a linked browser"})
	writeJSON(w, 200, report)
}

func privateExtensionRoute(r *http.Request) bool {
	p := r.URL.Path
	if strings.HasPrefix(p, "/api/v1/native-host/") || p == "/api/v1/vaults/personal/status" {
		return true
	}
	if r.Method != "POST" {
		return false
	}
	if p == "/api/v1/vaults/personal/lock" || p == "/api/v1/assurance" {
		return true
	}
	parts := strings.Split(strings.TrimPrefix(p, "/api/v1/"), "/")
	return extensionDecisionRoute(parts)
}

func extensionDecisionRoute(parts []string) bool {
	if len(parts) != 3 || parts[1] == "" || parts[1] == "." || parts[1] == ".." {
		return false
	}
	return parts[0] == "grants" && parts[2] == "revoke" || parts[0] == "access-requests" && (parts[2] == "approve" || parts[2] == "deny" || parts[2] == "give-back")
}

// Caller holds v.mu while reserving a unique, short-lived display code.
func (v *privateVault) startPairing(w http.ResponseWriter, kind string, codes map[string]bool, now time.Time) {
	if len(v.pairs) >= 64 {
		http.Error(w, "Try again in a few minutes.", 429)
		return
	}
	switch kind {
	case "browser", "extension", "agent":
	default:
		writeVaultError(w, errAccessDenied)
		return
	}
	claim, _, err := randomCapability()
	if err != nil {
		writeVaultError(w, err)
		return
	}
	var code string
	for code == "" || codes[code] {
		n, err := rand.Int(rand.Reader, big.NewInt(1000000))
		if err != nil {
			writeVaultError(w, err)
			return
		}
		code = fmt.Sprintf("%06d", n)
	}
	id := uuid.NewString()
	p := &devicePair{kind: kind, code: code, digest: ownerTokenDigest(claim), expires: now.Add(5 * time.Minute)}
	v.pairs[id] = p
	writeJSON(w, 201, map[string]any{"id": id, "claim_token": claim, "code": code, "expires_at": p.expires})
}

func (v *privateVault) listDevices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var done, tested bool
	if err := v.manager.db.QueryRowContext(ctx, `SELECT completed,tested FROM pm_private_setup WHERE id=1`).Scan(&done, &tested); err != nil {
		writeVaultError(w, err)
		return
	}
	current := v.deviceID(ctx, "browser", r.Header.Get(deviceHeader))
	rows, err := v.manager.db.QueryContext(ctx, `SELECT id,kind,label FROM pm_private_devices WHERE revoked_at IS NULL ORDER BY created_at,id`)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id, kind, label string
		if err := rows.Scan(&id, &kind, &label); err != nil {
			writeVaultError(w, err)
			return
		}
		list = append(list, map[string]any{"id": id, "kind": kind, "label": label, "current": id == current})
	}
	if err := rows.Err(); err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"devices": list, "completed": done, "tested": tested})
}

func (v *privateVault) approvePairing(w http.ResponseWriter, kind, name, code string) {
	label := strings.TrimSpace(name)
	if label == "" || len(label) > 80 {
		writeVaultError(w, errors.New("name required, at most 80 bytes"))
		return
	}
	for _, p := range v.pairs {
		if p.kind == kind && p.label == "" && p.code == code && time.Now().Before(p.expires) {
			p.label = label
			writeJSON(w, 200, map[string]string{"status": "approved"})
			return
		}
	}
	writeJSON(w, 400, map[string]string{"message": "Wrong number. Look at the other screen again."})
}

func (v *privateVault) recoverySetup(w http.ResponseWriter, r *http.Request, endpoint, printedCode string) {
	ctx := r.Context()
	var err error
	switch endpoint {
	case "/recovery":
		code := rand.Text()
		_, err = v.manager.db.ExecContext(ctx, `UPDATE pm_private_setup SET recovery_digest=$1,tested=FALSE,completed=FALSE WHERE id=1`, ownerTokenDigest(code))
		if err == nil {
			writeJSON(w, 201, map[string]string{"code": code})
			return
		}
	case "/test":
		result, e := v.manager.db.ExecContext(ctx, `UPDATE pm_private_setup SET tested=TRUE,completed=TRUE WHERE id=1 AND recovery_digest=$1`, ownerTokenDigest(strings.TrimSpace(printedCode)))
		if e != nil {
			writeVaultError(w, e)
			return
		}
		if n, _ := result.RowsAffected(); n != 1 {
			writeJSON(w, 400, map[string]string{"message": "That doesn’t match the printed code."})
			return
		}
	case "/finish":
		_, err = v.manager.db.ExecContext(ctx, `UPDATE pm_private_setup SET completed=TRUE WHERE id=1`)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "done"})
}

// Revoke the linked principal and all of its active access in the same
// transaction as the device. Return grants for post-commit session cleanup.
func revokeLinkedMachine(ctx context.Context, tx *sql.Tx, id string) ([]string, error) {
	var grants []string
	rows, e := tx.QueryContext(ctx, `SELECT id FROM pm_grants WHERE workspace_id='local' AND principal_id=$1 AND status='active'`, id)
	if e != nil {
		return nil, e
	}
	for rows.Next() {
		var grant string
		if err := rows.Scan(&grant); err != nil {
			rows.Close()
			return nil, err
		}
		grants = append(grants, grant)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, q := range []string{
		`UPDATE pm_machine_principals SET status='revoked',revoked_at=CURRENT_TIMESTAMP WHERE id=$1 AND workspace_id='local'`,
		`UPDATE pm_planets SET status='stopped',stopped_at=CURRENT_TIMESTAMP WHERE workspace_id='local' AND principal_id=$1`,
		`UPDATE pm_grants SET status='revoked' WHERE workspace_id='local' AND principal_id=$1 AND status='active'`,
		`UPDATE pm_broker_sessions SET status='revoked' WHERE workspace_id='local' AND actor_id=$1 AND status='active'`,
		`UPDATE pm_access_requests SET status='denied',decided_at=CURRENT_TIMESTAMP,decided_by='local-owner',decision_reason='device removed' WHERE workspace_id='local' AND requested_by=$1 AND status='pending'`,
	} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return nil, err
		}
	}
	return grants, nil
}

// Only setup completion and a printed code check may reuse the owner session.
func deviceActionNeedsProof(endpoint string) bool {
	return endpoint != "/test" && endpoint != "/finish"
}
