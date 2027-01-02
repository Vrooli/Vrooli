package main

import (
	"encoding/json"
	authority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestPersonalEntry(t *testing.T) {
	db := openWorkspaceSecurityDB(t)
	for _, key := range []string{proofHashEnv, "SECRETS_MANAGER_OWNER_TOKEN", "SECRETS_MANAGER_OWNER_BOOTSTRAP_TOKEN"} {
		t.Setenv(key, "")
	}
	t.Setenv("API_PORT", "18843")
	t.Setenv("UI_PORT", "24834")
	a, err := authority.OpenEncryptedFile(filepath.Join(t.TempDir(), "credentials"), "disposable store")
	if err != nil {
		t.Fatal(err)
	}
	server := newAPIServer(db, NewLogger("test"))
	p := server.handlers.passwordManager.manager
	p.proofHash = nil
	p.personal.store = func() (*authority.Authority, error) { return a, nil }
	router := ownerAuthBoundary(server.routes(), nil, nil, p)
	var cookie *http.Cookie
	call := func(path, body, token string, want int) map[string]any {
		t.Helper()
		method := http.MethodGet
		if body != "" {
			method = http.MethodPost
		}
		r := httptest.NewRequest(method, "http://127.0.0.1:18843/api/v1/"+path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:12345"
		r.Header.Set("X-Forwarded-Host", "localhost:24834")
		r.Header.Set("X-Forwarded-For", "127.0.0.1")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.Header.Set("Content-Type", "application/json")
		if method == "POST" {
			r.Header.Set("Origin", "http://localhost:24834")
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: got %d expected %d", path, w.Code, want)
		}
		for _, c := range w.Result().Cookies() {
			if c.Name == "pherkad_later" {
				cookie = c
			}
		}
		out := map[string]any{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	const start = "enrollment/start"
	const status = "vaults/personal/status"
	const first = `{"action":"create","passphrase":"password only in test"}`
	if call("enrollment/status", "", "", 200)["personal_entry"] != "create" {
		t.Fatal("missing first visit")
	}
	skipped := call(start, `{"action":"skip"}`, "", 200)["owner_token"].(string)
	if call("enrollment/status", "", "", 200)["personal_entry"] != "resume" {
		t.Fatal("missing return path")
	}
	if call(status, "", skipped, 200)["status"] != "unlocked" || p.proofConfigured() {
		t.Fatal("skip must give access without creating a password")
	}
	call(start, `{"action":"create","passphrase":"short"}`, skipped, 400)
	created := call(start, first, skipped, 200)["owner_token"].(string)
	call(status, "", skipped, 401)
	call(status, "", created, 200)
	if call("enrollment/status", "", "", 200)["personal_entry"] != "open" {
		t.Fatal("trusted returning browser should open directly")
	}
	browsing := call(start, `{"action":"open"}`, "", 200)["owner_token"].(string)
	call(status, "", browsing, 200)
	if call("members", "{}", browsing, 403)["error"] != "password_required" {
		t.Fatal("privileged operation needs proof")
	}
	confirmed := call(start, `{"action":"unlock","passphrase":"password only in test"}`, browsing, 200)["owner_token"].(string)
	call(status, "", confirmed, 200)
	call(start, first, "", 403)
	call(start, `{"action":"skip"}`, "", 403)
	call("vaults/personal/lock", "{}", created, 200)
	call(status, "", created, 401)
	call(status, "", browsing, 401)
	call(start, `{"action":"open"}`, "", 403)
	if call("enrollment/status", "", "", 200)["personal_entry"] != "unlock" {
		t.Fatal("missing unlock")
	}
	call(start, `{"action":"unlock","passphrase":"wrong"}`, "", 401)
	unlocked := call(start, `{"action":"unlock","passphrase":"password only in test"}`, "", 200)["owner_token"].(string)
	call(status, "", unlocked, 200)
	t.Setenv("SECRETS_MANAGER_OWNER_BOOTSTRAP_TOKEN", "admin-only")
	call(start, first, "", 403)
}
