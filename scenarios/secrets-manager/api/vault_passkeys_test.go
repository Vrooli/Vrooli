package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
)

const (
	passkeyLocal = "http://localhost:19191"
	passkeyEdge  = "https://private.example.test"
)

type passkeyFixture struct {
	*deviceFixture
	handler http.Handler
	key     *ecdsa.PrivateKey
	owner   string
}

func newPasskeyFixture(t *testing.T) *passkeyFixture {
	t.Helper()
	t.Setenv("SECRETS_MANAGER_VAULT_HTTPS_ORIGIN", passkeyEdge)
	f := newDeviceFixture(t)
	owner, _ := f.unlock(fixturePassphrase, nil)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	x := &passkeyFixture{deviceFixture: f, key: key, owner: owner["Authorization"]}
	x.site()
	return x
}

func (f *passkeyFixture) site() {
	h, err := privateSite(f.h, fstest.MapFS{"index.html": {Data: []byte("<head></head>")}}, "127.0.0.1:19191")
	if err != nil {
		f.t.Fatal(err)
	}
	f.handler = h
}

func (f *passkeyFixture) request(origin, endpoint, auth string, in any, status int) map[string]any {
	f.t.Helper()
	method := "POST"
	if in == nil {
		method = "GET"
	}
	result := vaultRequestWithHeaders(f.t, f.handler, method, origin+"/api/v1/passkeys"+endpoint, in, map[string]string{"Origin": origin, "Authorization": auth})
	if result.Code != status {
		f.t.Fatalf("%s %s returned %d, expected %d", method, endpoint, result.Code, status)
	}
	var body map[string]any
	if err := json.Unmarshal(result.Body.Bytes(), &body); err != nil {
		f.t.Fatal(err)
	}
	return body
}

// A disposable platform authenticator. All keys are generated in this test.
func (f *passkeyFixture) response(start map[string]any, origin string, create, verified bool, counter byte) map[string]any {
	f.t.Helper()
	kind := "webauthn.get"
	flags := byte(1)
	if create {
		kind = "webauthn.create"
		flags |= 64
	}
	if verified {
		flags |= 4
	}
	options := start["publicKey"].(map[string]any)
	client, _ := json.Marshal(map[string]any{"type": kind, "origin": origin, "challenge": options["challenge"]})
	rp := sha256.Sum256([]byte("localhost"))
	data := append(rp[:], flags, 0, 0, 0, counter)
	id := []byte("test-platform-id")
	encode := base64.RawURLEncoding.EncodeToString
	response := map[string]any{"clientDataJSON": encode(client)}
	if create {
		public, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: f.key.X.FillBytes(make([]byte, 32)), -3: f.key.Y.FillBytes(make([]byte, 32))})
		if err != nil {
			f.t.Fatal(err)
		}
		data = append(data, make([]byte, 16)...)
		data = append(data, 0, byte(len(id)))
		data = append(data, id...)
		data = append(data, public...)
		blob, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": data})
		if err != nil {
			f.t.Fatal(err)
		}
		response["attestationObject"] = encode(blob)
	} else {
		clientHash := sha256.Sum256(client)
		digest := sha256.Sum256(append(data, clientHash[:]...))
		signature, err := ecdsa.SignASN1(rand.Reader, f.key, digest[:])
		if err != nil {
			f.t.Fatal(err)
		}
		response["authenticatorData"] = encode(data)
		response["signature"] = encode(signature)
	}
	credential := map[string]any{"type": "public-key", "id": encode(id), "rawId": encode(id), "authenticatorAttachment": "platform", "response": response, "clientExtensionResults": map[string]any{}}
	return map[string]any{"ceremony_id": start["ceremony_id"], "credential": credential}
}

func (f *passkeyFixture) enroll() string {
	f.t.Helper()
	start := f.request(passkeyLocal, "/enroll/start", f.owner, map[string]string{"passphrase": fixturePassphrase, "label": "Test passkey"}, 200)
	f.request(passkeyLocal, "/enroll/finish", f.owner, f.response(start, passkeyLocal, true, true, 0), 200)
	list := f.request(passkeyLocal, "", f.owner, nil, 200)["passkeys"].([]any)
	if len(list) != 1 {
		f.t.Fatal("enrollment not saved")
	}
	return list[0].(map[string]any)["id"].(string)
}

// [REQ:SEC-PROOF-001]
func TestPrivatePasskeyUnlock(t *testing.T) {
	f := newPasskeyFixture(t)
	empty := map[string]string{}
	f.request(passkeyLocal, "/enroll/start", "", empty, 403)
	f.request(passkeyLocal, "/enroll/start", f.owner, empty, 428)
	id := f.enroll()
	f.request(passkeyEdge, "/unlock/start", "", empty, 404)
	f.request("http://127.0.0.1:19191", "/unlock/start", "", empty, 403)
	var sealed string
	if err := f.dbManager.db.QueryRowContext(t.Context(), `SELECT sealed FROM pm_private_passkeys WHERE id=$1`, id).Scan(&sealed); err != nil || strings.Contains(sealed, "Test passkey") {
		t.Fatal("passkey record not sealed")
	}
	restarted, err := isolatedVaultHandler(f.dbManager.db, f.custody)
	if err != nil {
		t.Fatal(err)
	}
	f.h = restarted
	f.site()
	start := f.request(passkeyLocal, "/unlock/start", "", empty, 200)
	if start["publicKey"].(map[string]any)["userVerification"] != "required" {
		t.Fatal("UV missing")
	}
	finish := f.response(start, passkeyLocal, false, true, 1)
	token := f.request(passkeyLocal, "/unlock/finish", "", finish, 200)["owner_token"].(string)
	f.request(passkeyLocal, "/unlock/finish", "", finish, 403)
	auth := "Bearer " + token
	f.request(passkeyLocal, "", auth, nil, 200)
	f.request(passkeyLocal, "/remove", auth, map[string]string{"id": id}, 428)
	removal := f.request(passkeyLocal, "/remove", auth, map[string]string{"id": id, "passphrase": fixturePassphrase}, 200)
	if removal["signed_out"] != true {
		t.Fatal("old session retained")
	}
	f.request(passkeyLocal, "", auth, nil, 403)
	f.request(passkeyLocal, "/unlock/start", "", empty, 404)
}

// [REQ:SEC-PROOF-001]
func TestPrivatePasskeyRefusesInvalidProof(t *testing.T) {
	f := newPasskeyFixture(t)
	f.enroll()
	start := func() map[string]any { return f.request(passkeyLocal, "/unlock/start", "", map[string]string{}, 200) }
	missingUV := start()
	f.request(passkeyLocal, "/unlock/finish", "", f.response(missingUV, passkeyLocal, false, false, 1), 403)
	f.request(passkeyLocal, "/unlock/finish", "", f.response(missingUV, passkeyLocal, false, true, 1), 403)
	f.request(passkeyLocal, "/unlock/finish", "", f.response(start(), passkeyEdge, false, true, 1), 403)
	expired := start()
	v := f.h.(*privateVault)
	id := expired["ceremony_id"].(string)
	c := v.ceremonies[id]
	c.expires = time.Now().Add(-time.Minute)
	v.ceremonies[id] = c
	f.request(passkeyLocal, "/unlock/finish", "", f.response(expired, passkeyLocal, false, true, 1), 403)
	f.request(passkeyLocal, "/unlock/finish", "", f.response(start(), passkeyLocal, false, true, 2), 200)
	f.request(passkeyLocal, "/unlock/finish", "", f.response(start(), passkeyLocal, false, true, 1), 403)
}

// [REQ:SEC-PROOF-001]
func TestPrivatePasskeyRevocation(t *testing.T) {
	for _, event := range []string{"device", "recovery", "strict"} {
		t.Run(event, func(t *testing.T) {
			f := newPasskeyFixture(t)
			f.enroll()
			owner := map[string]string{"Authorization": f.owner}
			proof := map[string]string{"passphrase": fixturePassphrase}
			start := f.request(passkeyLocal, "/unlock/start", "", map[string]string{}, 200)
			switch event {
			case "device":
				var device string
				if err := f.dbManager.db.QueryRowContext(t.Context(), `SELECT device_id FROM pm_private_passkeys`).Scan(&device); err != nil {
					t.Fatal(err)
				}
				f.call("POST", "/devices/"+device+"/revoke", owner, proof, 200)
			case "recovery":
				issue := f.call("POST", "/devices/recovery", owner, proof, 201)
				f.call("POST", "/devices/recover", nil, map[string]string{"code": issue["code"].(string), "passphrase": "replacement synthetic fixture"}, 200)
			case "strict":
				f.call("PUT", "/settings/authorization", owner, map[string]string{"mode": "open"}, 200)
				f.request(passkeyLocal, "/enroll/start", f.owner, proof, 403)
				f.call("PUT", "/settings/authorization", nil, map[string]string{"mode": "strict"}, 200)
			}
			f.request(passkeyLocal, "/unlock/finish", "", f.response(start, passkeyLocal, false, true, 1), 403)
			if event == "strict" {
				f.request(passkeyLocal, "", f.owner, nil, 403)
				fresh := f.request(passkeyLocal, "/unlock/start", "", map[string]string{}, 200)
				f.request(passkeyLocal, "/unlock/finish", "", f.response(fresh, passkeyLocal, false, true, 1), 200)
				return
			}
			f.request(passkeyLocal, "/unlock/start", "", map[string]string{}, 404)
		})
	}
}

// [REQ:SEC-PROOF-001]
func TestPrivatePasskeyEnrollmentBinding(t *testing.T) {
	f := newPasskeyFixture(t)
	second, _ := f.unlock(fixturePassphrase, nil)
	start := f.request(passkeyLocal, "/enroll/start", f.owner, map[string]string{"passphrase": fixturePassphrase, "label": "platform"}, 200)
	finish := f.response(start, passkeyLocal, true, true, 0)
	f.request(passkeyLocal, "/enroll/finish", second["Authorization"], finish, 403)
	f.request(passkeyLocal, "/enroll/finish", f.owner, finish, 403)
	f.request(passkeyLocal, "/unlock/start", "", map[string]string{}, 404)
	for _, headers := range []map[string]string{
		{"Authorization": f.owner},
		{"Origin": passkeyEdge, "Authorization": f.owner},
		{"Origin": passkeyLocal, "Authorization": f.owner, nativeTransportHeader: "test"},
		{"Origin": passkeyLocal, "Authorization": f.owner, "X-Agent-Identity-Token": "test"},
	} {
		result := vaultRequestWithHeaders(t, f.handler, "POST", passkeyLocal+"/api/v1/passkeys/enroll/start", map[string]string{"passphrase": fixturePassphrase, "label": "test"}, headers)
		if result.Code != 403 {
			t.Fatalf("unexpected origin or identity accepted: %d", result.Code)
		}
	}
}
