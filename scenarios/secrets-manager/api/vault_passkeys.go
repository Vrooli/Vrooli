package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

type privateOwner struct {
	handle      []byte
	credentials []webauthn.Credential
}

func (u privateOwner) WebAuthnID() []byte                         { return u.handle }
func (u privateOwner) WebAuthnName() string                       { return "local-owner" }
func (u privateOwner) WebAuthnDisplayName() string                { return "Vault owner" }
func (u privateOwner) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

func privateRP(origin, host string) (*webauthn.WebAuthn, error) {
	return webauthn.New(&webauthn.Config{
		RPID: host, RPDisplayName: "Private vault", RPOrigins: []string{origin},
		AttestationPreference:  protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{AuthenticatorAttachment: protocol.Platform, ResidentKey: protocol.ResidentKeyRequirementRequired, UserVerification: protocol.VerificationRequired},
	})
}

const passkeySchema = `
CREATE TABLE IF NOT EXISTS pm_private_owner (
 id INTEGER PRIMARY KEY CHECK(id=1), handle BLOB NOT NULL
);
INSERT OR IGNORE INTO pm_private_owner(id,handle) VALUES(1,randomblob(32));
CREATE TABLE IF NOT EXISTS pm_private_passkeys (
 id TEXT PRIMARY KEY, device_id TEXT NOT NULL REFERENCES pm_private_devices(id),
 origin TEXT NOT NULL, sealed TEXT NOT NULL
);`

type privateOriginKey struct{}

func localVaultHost(got, configured string) bool {
	return got == configured || strings.HasPrefix(configured, "127.0.0.1:") && got == "localhost:"+strings.TrimPrefix(configured, "127.0.0.1:")
}

// Only the installed site can supply an origin. Forwarding headers never
// participate in RP selection. An IP address cannot be a WebAuthn RP ID.
func withPrivateOrigin(r *http.Request, host, edge string) *http.Request {
	var origin string
	switch {
	case localVaultHost(r.Host, host) && strings.HasPrefix(r.Host, "localhost:"):
		origin = "http://" + r.Host
	case edge != "" && edge == "https://"+r.Host:
		u, err := url.Parse(edge)
		if err == nil && net.ParseIP(u.Hostname()) == nil {
			origin = edge
		}
	}
	return r.WithContext(context.WithValue(r.Context(), privateOriginKey{}, origin))
}

func passkeysAvailable(r *http.Request) bool {
	origin, _ := r.Context().Value(privateOriginKey{}).(string)
	return origin != "" && !authorizationPolicy.Current().Open()
}

type passkeyCeremony struct {
	intent                       passkeyIntent
	session                      *webauthn.SessionData
	origin, owner, label, device string
	expires                      time.Time
}

type passkeyInput struct {
	Operation     string          `json:"operation"`
	RequestDigest string          `json:"request_digest"`
	ID            string          `json:"id"`
	Label         string          `json:"label"`
	Passphrase    string          `json:"passphrase"`
	Ceremony      string          `json:"ceremony_id"`
	Credential    json.RawMessage `json:"credential"`
}

type passkeyLabel struct {
	device string
	ID     string `json:"id"`
	Label  string `json:"label"`
}

type passkeyRequest struct {
	origin, endpoint, owner, device string
	input                           passkeyInput
	user                            privateOwner
	labels                          []passkeyLabel
	rp                              *webauthn.WebAuthn
}

func (v *privateVault) passkeys(w http.ResponseWriter, r *http.Request, open bool) {
	origin, _ := r.Context().Value(privateOriginKey{}).(string)
	if open || origin == "" || !passkeyBrowserRequest(r, origin) {
		writeVaultError(w, errAccessDenied)
		return
	}
	q := passkeyRequest{origin: origin, endpoint: strings.TrimPrefix(r.URL.Path, "/api/v1/passkeys")}
	if r.Method == "POST" && decodeBoundedJSON(r, &q.input, 65536) != nil {
		writeVaultError(w, errAccessDenied)
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.preparePasskeyRequest(r, &q); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := v.runPasskeyRequest(w, r, q); err != nil {
		v.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: "local", ActorID: "local-owner", Action: "passkey.verify", Outcome: "denied"})
		writeVaultError(w, err)
	}
}

func passkeyBrowserRequest(r *http.Request, origin string) bool {
	if r.Header.Get(nativeTransportHeader) != "" || r.Header.Get("X-Agent-Identity-Token") != "" || r.Header.Get("X-Machine-Principal-Token") != "" {
		return false
	}
	if r.Method == "GET" {
		return r.URL.Path == "/api/v1/passkeys"
	}
	return r.Method == "POST" && len(r.Header.Values("Origin")) == 1 && r.Header.Get("Origin") == origin
}

func (v *privateVault) preparePasskeyRequest(r *http.Request, q *passkeyRequest) error {
	if q.endpoint != "/unlock/start" && q.endpoint != "/unlock/finish" {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		q.owner = ownerTokenDigest(token)
		session := v.sessions[q.owner]
		if !ok || token == "" || session.native || !time.Now().Before(session.expires) {
			return errAccessDenied
		}
		q.device = session.device
		setOwnerAuthContext(r, ownerAuthContext{WorkspaceID: "local", PrincipalID: "local-owner", Role: "owner"})
	}
	if q.endpoint == "/enroll/start" || q.endpoint == "/remove" {
		if err := v.manager.verifyAndRecordProof(r, "passkey.manage", q.input.Passphrase); err != nil {
			return err
		}
	}
	return v.loadPasskeys(r.Context(), q)
}

func (v *privateVault) loadPasskeys(ctx context.Context, q *passkeyRequest) error {
	u, err := url.Parse(q.origin)
	if err != nil {
		return errAccessDenied
	}
	q.rp, err = privateRP(q.origin, u.Hostname())
	if err != nil {
		return errAccessDenied
	}
	if err := v.manager.db.QueryRowContext(ctx, `SELECT handle FROM pm_private_owner WHERE id=1`).Scan(&q.user.handle); err != nil {
		return err
	}
	rows, err := v.manager.db.QueryContext(ctx, `SELECT p.id,p.sealed,p.device_id FROM pm_private_passkeys p JOIN pm_private_devices d ON p.device_id=d.id WHERE d.revoked_at IS NULL AND p.origin=$1 ORDER BY p.id`, q.origin)
	if err != nil {
		return err
	}
	defer rows.Close()
	q.labels = []passkeyLabel{}
	for rows.Next() {
		var id, sealed, device string
		if err := rows.Scan(&id, &sealed, &device); err != nil {
			return err
		}
		fields, err := v.manager.decrypt("personal", "passkey/"+id, sealed)
		var credential webauthn.Credential
		if err != nil || json.Unmarshal([]byte(fields["record"]), &credential) != nil || id != passkeyID(q.origin, &credential) {
			return errAccessDenied
		}
		q.labels = append(q.labels, passkeyLabel{ID: id, Label: fields["label"], device: device})
		q.user.credentials = append(q.user.credentials, credential)
	}
	return rows.Err()
}

func (v *privateVault) runPasskeyRequest(w http.ResponseWriter, r *http.Request, q passkeyRequest) error {
	switch q.endpoint {
	case "":
		if r.Method != "GET" {
			return errAccessDenied
		}
		writeJSON(w, 200, map[string]any{"passkeys": q.labels})
	case "/approval/start":
		if err := v.manager.validatePasskeyApproval(r.Context(), q.input); err != nil {
			return err
		}
		return v.beginPasskey(w, q)
	case "/enroll/start", "/unlock/start":
		return v.beginPasskey(w, q)
	case "/enroll/finish", "/unlock/finish", "/approval/finish":
		return v.finishPasskey(w, r, q)
	case "/remove":
		return v.removePasskey(w, r, q)
	default:
		return errAccessDenied
	}
	return nil
}

func (v *privateVault) beginPasskey(w http.ResponseWriter, q passkeyRequest) error {
	now := time.Now()
	if v.ceremonies == nil {
		v.ceremonies = map[string]passkeyCeremony{}
	}
	for key, c := range v.ceremonies {
		if !now.Before(c.expires) {
			delete(v.ceremonies, key)
		}
	}
	if len(v.ceremonies) >= 64 {
		return errAccessDenied
	}
	id, _, err := randomCapability()
	if err != nil {
		return err
	}
	options, data, err := q.options()
	if err != nil {
		return err
	}
	v.ceremonies[id] = passkeyCeremony{intent: q.intent(), session: data, owner: q.owner, origin: q.origin, label: strings.TrimSpace(q.input.Label), device: q.device, expires: now.Add(2 * time.Minute)}
	writeJSON(w, 200, map[string]any{"ceremony_id": id, "publicKey": options})
	return nil
}

func (q passkeyRequest) options() (any, *webauthn.SessionData, error) {
	if q.endpoint != "/enroll/start" {
		if len(q.user.credentials) == 0 {
			return nil, nil, sql.ErrNoRows
		}
		options, session, err := q.rp.BeginLogin(q.user, webauthn.WithUserVerification(protocol.VerificationRequired))
		if err != nil {
			return nil, nil, errAccessDenied
		}
		return options.Response, session, nil
	}
	if strings.TrimSpace(q.input.Label) == "" || len(q.input.Label) > 80 || len(q.labels) >= 16 {
		return nil, nil, errAccessDenied
	}
	options, session, err := q.rp.BeginRegistration(q.user, webauthn.WithExclusions(webauthn.Credentials(q.user.credentials).CredentialDescriptors()))
	if err != nil {
		return nil, nil, errAccessDenied
	}
	return options.Response, session, nil
}

func passkeyID(origin string, key *webauthn.Credential) string {
	return ownerTokenDigest(origin + "\x00" + string(key.ID))
}

func (c passkeyCeremony) validFor(q passkeyRequest) bool {
	return c.intent == q.intent() && c.owner == q.owner && c.device == q.device && c.origin == q.origin && time.Now().Before(c.expires)
}

func (v *privateVault) finishPasskey(w http.ResponseWriter, r *http.Request, q passkeyRequest) error {
	c, ok := v.ceremonies[q.input.Ceremony]
	delete(v.ceremonies, q.input.Ceremony)
	if !ok || !c.validFor(q) {
		return errAccessDenied
	}
	if q.endpoint == "/enroll/finish" {
		key, err := q.register(c.session)
		if err != nil {
			return err
		}
		if err := v.savePasskey(r.Context(), q, key, c.label); err != nil {
			return err
		}
		v.passkeyChanged(w, r, "passkey.enroll", false)
		return nil
	}
	key, err := q.assertion(c.session)
	if err != nil {
		return err
	}
	return v.applyPasskeyAssertion(w, r, q, key)
}

func (v *privateVault) applyPasskeyAssertion(w http.ResponseWriter, r *http.Request, q passkeyRequest, key *webauthn.Credential) error {
	id := passkeyID(q.origin, key)
	for _, entry := range q.labels {
		if entry.ID != id {
			continue
		}
		if err := v.savePasskey(r.Context(), q, key, entry.Label); err != nil {
			return err
		}
		if q.endpoint == "/approval/finish" {
			return v.issuePasskeyApproval(w, r, q.input)
		}
		v.startOwnerSession(w, r, "", entry)
		return nil
	}
	return errAccessDenied
}

func (q passkeyRequest) register(session *webauthn.SessionData) (*webauthn.Credential, error) {
	parsed, err := protocol.ParseCredentialCreationResponseBytes(q.input.Credential)
	if err != nil || parsed.AuthenticatorAttachment != protocol.Platform || parsed.Response.CollectedClientData.Origin != q.origin || parsed.Response.CollectedClientData.CrossOrigin {
		return nil, errAccessDenied
	}
	key, err := q.rp.CreateCredential(q.user, *session, parsed)
	if err != nil || !key.Flags.UserVerified || !key.Flags.UserPresent {
		return nil, errAccessDenied
	}
	return key, nil
}

func (q passkeyRequest) assertion(session *webauthn.SessionData) (*webauthn.Credential, error) {
	parsed, err := protocol.ParseCredentialRequestResponseBytes(q.input.Credential)
	if err != nil || parsed.AuthenticatorAttachment != protocol.Platform || parsed.Response.CollectedClientData.Origin != q.origin || parsed.Response.CollectedClientData.CrossOrigin {
		return nil, errAccessDenied
	}
	key, err := q.rp.ValidateLogin(q.user, *session, parsed)
	if err != nil || key.Authenticator.CloneWarning {
		return nil, errAccessDenied
	}
	return key, nil
}

// Credentials contain a public key and signature counter. Seal them and
// their labels under the vault key. The authenticator keeps the private key.
func (v *privateVault) savePasskey(ctx context.Context, q passkeyRequest, key *webauthn.Credential, label string) error {
	id := passkeyID(q.origin, key)
	record, err := json.Marshal(key)
	if err != nil {
		return errAccessDenied
	}
	sealed, err := v.manager.encrypt("personal", "passkey/"+id, map[string]string{"record": string(record), "label": label})
	if err != nil {
		return errAccessDenied
	}
	if q.endpoint == "/enroll/finish" {
		_, err = v.manager.db.ExecContext(ctx, `INSERT INTO pm_private_passkeys(id,device_id,origin,sealed) VALUES($1,$2,$3,$4)`, id, q.device, q.origin, sealed)
	} else {
		var updated sql.Result
		updated, err = v.manager.db.ExecContext(ctx, `UPDATE pm_private_passkeys SET sealed=$1 WHERE id=$2 AND origin=$3`, sealed, id, q.origin)
		if err == nil {
			if n, _ := updated.RowsAffected(); n != 1 {
				return errAccessDenied
			}
		}
	}
	if err != nil {
		return errAccessDenied
	}
	return nil
}

func (v *privateVault) passkeyChanged(w http.ResponseWriter, r *http.Request, action string, signedOut bool) {
	v.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: "local", ActorID: "local-owner", Action: action, Outcome: "success"})
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "signed_out": signedOut})
}

func (v *privateVault) removePasskey(w http.ResponseWriter, r *http.Request, q passkeyRequest) error {
	result, err := v.manager.db.ExecContext(r.Context(), `DELETE FROM pm_private_passkeys WHERE id=$1 AND origin=$2`, q.input.ID, q.origin)
	if err != nil {
		return errAccessDenied
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return errAccessDenied
	}
	clear(v.ceremonies)
	for digest, session := range v.sessions {
		if session.passkey.ID == q.input.ID {
			delete(v.sessions, digest)
		}
	}
	_, active := v.sessions[q.owner]
	v.passkeyChanged(w, r, "passkey.remove", !active)
	return nil
}
