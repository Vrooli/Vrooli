package main

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"secrets-manager-api/internal/testutil/mocks"
)

type deviceFixture struct {
	t         *testing.T
	h         http.Handler
	dbManager *PasswordManager
	custody   vaultCustody
}

func newDeviceFixture(t *testing.T) *deviceFixture {
	withPolicyMode(t, newPolicyStore(mocks.FakeEnv{PolicySettingsEnvironment: filepath.Join(t.TempDir(), "policy")}))
	t.Setenv("APP_DATA_DIR", t.TempDir())
	db, err := openDesktopDatabase(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	c := vaultCustody{Key: []byte("01234567890123456789012345678901"), Verifier: string(configuredProofHash())}
	h, err := isolatedVaultHandler(db, c)
	if err != nil {
		t.Fatal(err)
	}
	return &deviceFixture{t, h, h.(*privateVault).manager, c}
}

func (f *deviceFixture) call(method, path string, headers, body map[string]string, want int) map[string]any {
	f.t.Helper()
	var input any
	if body != nil {
		input = body
	}
	res := vaultRequestWithHeaders(f.t, f.h, method, "/api/v1"+path, input, headers)
	if res.Code != want {
		f.t.Fatalf("%s %s status %d, expected %d", method, path, res.Code, want)
	}
	var out map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func (f *deviceFixture) unlock(phrase string, headers map[string]string) (map[string]string, string) {
	result := f.call("POST", "/vaults/personal/unlock", headers, map[string]string{"passphrase": phrase}, 200)
	return map[string]string{"Authorization": "Bearer " + result["owner_token"].(string)}, result["emergency_key"].(string)
}

func (f *deviceFixture) pair(kind string, owner map[string]string) (string, string) {
	pending := f.call("POST", "/devices/pair", nil, map[string]string{"kind": kind}, 201)
	claimPath := "/devices/pair/" + pending["id"].(string) + "/claim"
	claim := map[string]string{"claim_token": pending["claim_token"].(string)}
	f.call("POST", claimPath, nil, claim, 202)
	f.call("POST", claimPath, nil, map[string]string{"claim_token": "wrong"}, 403)
	approval := map[string]string{"kind": kind, "label": "Finch", "code": "wrong", "passphrase": fixturePassphrase}
	f.call("POST", "/devices/approve", owner, approval, 400)
	approval["code"] = pending["code"].(string)
	f.call("POST", "/devices/approve", nil, approval, 401)
	f.call("POST", "/devices/approve", owner, approval, 200)
	result := f.call("POST", claimPath, nil, claim, 200)
	f.call("POST", claimPath, nil, claim, 403)
	return result["id"].(string), result["device_token"].(string)
}

// [REQ:SEC-ACCESS-002]
func TestLinkedBrowserEmergencyIsCountsAndExitOnly(t *testing.T) {
	f := newDeviceFixture(t)
	owner, key := f.unlock(fixturePassphrase, nil)
	id, token := f.pair("browser", owner)
	f.call("POST", "/vaults/personal/lock", owner, nil, 200)
	f.call("GET", "/access/summary", nil, nil, 401)
	f.call("POST", "/access/exit-all", nil, nil, 401)
	if _, err := f.dbManager.db.ExecContext(t.Context(), `INSERT INTO pm_grants(id,workspace_id,vault_id,principal_type,principal_id,expires_at,created_by) VALUES('test','local','personal','agent','synthetic-name','2099-01-01','owner')`); err != nil {
		t.Fatal(err)
	}
	for index, device := range []string{key, token} {
		headers := map[string]string{deviceHeader: device}
		summary := f.call("GET", "/access/summary", headers, nil, 200)
		if len(summary) != 4 || summary["inside_agents"] != float64(0) {
			t.Fatal("locked view returned more than counts")
		}
		if summary["active_grants"] != float64(1-index) {
			t.Fatal("wrong locked grant count")
		}
		report := f.call("POST", "/access/exit-all", headers, nil, 200)
		if report["revoked_grants"] != float64(1-index) {
			t.Fatal("emergency stop did not revoke access")
		}
		f.call("GET", "/vaults/personal/items", headers, nil, 401)
		f.call("PUT", "/settings/authorization", headers, map[string]string{"mode": "open"}, 401)
	}
	owner, _ = f.unlock(fixturePassphrase, map[string]string{deviceHeader: key})
	other, _ := f.unlock(fixturePassphrase, map[string]string{deviceHeader: token})
	f.call("POST", "/devices/"+id+"/revoke", owner, map[string]string{"passphrase": fixturePassphrase}, 200)
	f.call("GET", "/devices", other, nil, 401)
	f.call("GET", "/access/summary", map[string]string{deviceHeader: token}, nil, 401)
}

func TestPairedNativeHostIsBoundToTheOwnerSession(t *testing.T) {
	f := newDeviceFixture(t)
	owner, _ := f.unlock(fixturePassphrase, nil)
	id, transport := f.pair("extension", owner)
	headers := map[string]string{nativeTransportHeader: transport}
	f.call("POST", "/native-host/window", headers, nil, 401)
	native, emergency := f.unlock(fixturePassphrase, headers)
	if emergency != "" {
		t.Fatal("host received a browser key")
	}
	f.call("GET", "/settings/authorization", native, nil, 401)
	native[nativeTransportHeader] = transport
	f.call("GET", "/settings/authorization", native, nil, 403)
	f.call("POST", "/assurance", native, map[string]string{"passphrase": fixturePassphrase, "operation": "approve-access-request:fixture", "request_digest": "request"}, 201)
	f.call("POST", "/devices/"+id+"/revoke", owner, map[string]string{"passphrase": fixturePassphrase}, 200)
	f.call("POST", "/native-host/window", native, nil, 401)
	f.call("GET", "/access/summary", headers, nil, 401)
}

func TestPairedAgentStartsWithNoGrantAndCanBeRemoved(t *testing.T) {
	f := newDeviceFixture(t)
	owner, _ := f.unlock(fixturePassphrase, nil)
	id, key := f.pair("agent", owner)
	actor, err := f.dbManager.AuthenticateMachinePrincipal(t.Context(), "local", key)
	if err != nil || actor.PrincipalID != id {
		t.Fatal("paired worker missing")
	}
	a, err := f.dbManager.getPlanet(t.Context(), "local", id)
	if err != nil || a.Name != "Finch" {
		t.Fatal("agent did not retain its name")
	}
	summary, err := f.dbManager.summarizeAccess(t.Context(), "local")
	if err != nil || summary.ActiveGrants != 0 {
		t.Fatal("pairing must not grant access")
	}
	f.call("POST", "/devices/"+id+"/revoke", owner, map[string]string{"passphrase": fixturePassphrase}, 200)
	if _, err = f.dbManager.AuthenticateMachinePrincipal(t.Context(), "local", key); err == nil {
		t.Fatal("removed agent authenticated")
	}
}

func TestPrintedRecoveryResetsOnceAndInvalidatesLinkedDevices(t *testing.T) {
	f := newDeviceFixture(t)
	owner, key := f.unlock(fixturePassphrase, nil)
	issue := f.call("POST", "/devices/recovery", owner, map[string]string{"passphrase": fixturePassphrase}, 201)
	code := issue["code"].(string)
	f.call("POST", "/devices/test", owner, map[string]string{"code": "incorrect"}, 400)
	f.call("POST", "/devices/test", owner, map[string]string{"code": code}, 200)
	if f.call("GET", "/devices", owner, nil, 200)["tested"] != true {
		t.Fatal("practice not saved")
	}
	input := map[string]string{"code": code, "passphrase": "invented replacement passphrase"}
	f.call("POST", "/devices/recover", nil, input, 200)
	f.call("POST", "/devices/recover", nil, input, 403)
	f.call("GET", "/devices", owner, nil, 401)
	f.call("GET", "/access/summary", map[string]string{deviceHeader: key}, nil, 401)
	h, err := isolatedVaultHandler(f.dbManager.db, f.custody)
	if err != nil {
		t.Fatal(err)
	}
	f.h = h
	f.call("POST", "/vaults/personal/unlock", nil, map[string]string{"passphrase": fixturePassphrase}, 428)
	f.unlock(input["passphrase"], nil)
}
