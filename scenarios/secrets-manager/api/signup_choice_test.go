package main

import (
	"encoding/json"
	"net/http"
	"testing"
)

// [REQ:SEC-SIGNIN-001]
func TestMissingLoginNeedsDistinctProofForSignup(t *testing.T) {
	router := newAPIServer(nil, NewLogger("test")).routes()
	post := func(path string, body any, actor string) (int, []byte) {
		r := vaultRequestWithHeaders(t, router, http.MethodPost, "/api/v1/"+path, body, map[string]string{"X-Workspace-ID": "local", "X-Actor-ID": actor})
		return r.Code, r.Body.Bytes()
	}
	code, data := post("access-requests", map[string]string{"kind": "missing_login", "origin": "https://example.invalid", "username": "test", "reason": "sign in"}, "worker")
	var req accessRequest
	if code != 201 || json.Unmarshal(data, &req) != nil {
		t.Fatal("ask", code)
	}
	for _, suffix := range []string{"", ":new_account"} {
		code, data = post("assurance", map[string]string{"passphrase": fixturePassphrase, "operation": approvalAssuranceOperation(req.ID) + suffix, "request_digest": req.RequestDigest}, "owner")
		var proof struct {
			Token string `json:"assurance_token"`
		}
		if code != 201 || json.Unmarshal(data, &proof) != nil {
			t.Fatal("proof", code)
		}
		code, data = post("access-requests/"+req.ID+"/approve", map[string]any{"request_digest": req.RequestDigest, "assurance_token": proof.Token, "vault_id": "personal", "login_new_account": true}, "owner")
		if suffix == "" {
			if code < 400 {
				t.Fatal("login proof accepted for sign-up")
			}
			continue
		}
		var approved accessRequest
		if code != 200 || json.Unmarshal(data, &approved) != nil || approved.ItemID == "" || approved.DecisionReason != "new_account" || approved.Kind != "missing_login" {
			t.Fatal("signup", code)
		}
	}
}
