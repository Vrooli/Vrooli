package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// [REQ:SEC-KEY-001]
func TestKeyProvider(t *testing.T) {
	f := newDeviceFixture(t)
	owner, _ := f.unlock(fixturePassphrase, nil)
	p := f.dbManager
	const source = "synthetic-original"
	const limited = "synthetic-issued"
	const replacement = "synthetic-replacement"
	var mu sync.Mutex
	calls := 0
	issued := map[string]string{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch r.URL.Path {
		case "/inspect":
			scopes := []string{"write", "read"}
			if token == limited && calls > 3 {
				scopes = []string{"read"}
			}
			if token != source && token != limited && token != replacement {
				http.Error(w, "invalid", 401)
				return
			}
			_ = json.NewEncoder(w).Encode(keyInspection{Account: "owner", Active: true, Scopes: scopes})
		case "/issue":
			var input struct {
				Account string
				Scopes  []string
			}
			id := r.Header.Get("Idempotency-Key")
			if id == "" || token != source || json.NewDecoder(r.Body).Decode(&input) != nil || input.Account != "owner" {
				http.Error(w, "invalid", 400)
				return
			}
			key := replacement
			if strings.Join(input.Scopes, ",") == "read" {
				key = limited
			}
			issued[id] = key
			_ = json.NewEncoder(w).Encode(map[string]string{"token": key})
		default:
			t.Error("unexpected route")
		}
	}))
	defer server.Close()
	p.providerTransport = server.Client().Transport
	item, err := p.createItem(t.Context(), "local", "personal", "local-owner", "", createItemInput{Name: "Key", Type: "api_credential", URI: server.URL, Username: "owner", Fields: map[string]string{"token": source, "notes": "keep private"}})
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/vaults/personal/items/" + item.ID + "/provider"
	call := func(input any, status int) providerReceipt {
		t.Helper()
		method := "POST"
		if input == nil {
			method = "GET"
		}
		res := vaultRequestWithHeaders(t, f.h, method, path, input, owner)
		if res.Code != status || strings.Contains(res.Body.String(), "synthetic-") {
			t.Fatalf("provider status %d, expected %d, or secret escaped", res.Code, status)
		}
		var result providerReceipt
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	a := keyAdapter{"local", "personal", item.ID, "other", server.URL, "/issue", "/inspect"}
	configure := func() { b, _ := json.Marshal(a); t.Setenv("SECRETS_MANAGER_KEY_ADAPTER", string(b)) }
	configure()
	if call(nil, 200).Available {
		t.Fatal("wrong account")
	}
	a.Account = "owner"
	a.Issue = "//another"
	configure()
	if call(nil, 200).Available {
		t.Fatal("invalid path")
	}
	a.Issue = "/issue"
	configure()
	if !call(nil, 200).Available {
		t.Fatal("missing adapter")
	}
	req := providerInput{"read_only", 1, "wrong"}
	call(req, 428)
	req.Passphrase = fixturePassphrase
	read := func(id string) map[string]string {
		rec, err := p.loadItemRecord(t.Context(), "local", "personal", id)
		if err != nil {
			t.Fatal(err)
		}
		fields, err := p.decrypt("personal", id, rec.Ciphertext)
		if err != nil {
			t.Fatal(err)
		}
		return fields
	}
	pending := call(req, 502)
	if pending.ID == "" || read(item.ID)["token"] != source || call(nil, 200).Status != "pending" {
		t.Fatal("scope mismatch committed")
	}
	child := call(req, 200)
	if child.ID != pending.ID || child.Status != "issued" || child.Item == item.ID || read(child.Item)["token"] != limited || read(child.Item)["notes"] != "" || read(item.ID)["token"] != source {
		t.Fatal("invalid child")
	}
	if replay := call(req, 200); replay != child {
		t.Fatal("issuance replay")
	}
	req.Action = "replace"
	// Simulate a local commit failure after the provider verified a candidate.
	if _, err := p.db.ExecContext(t.Context(), `CREATE TRIGGER fail_provider BEFORE UPDATE ON pm_provider_receipts BEGIN SELECT RAISE(ABORT,'rollback'); END`); err != nil {
		t.Fatal(err)
	}
	call(req, 500)
	if read(item.ID)["token"] != source {
		t.Fatal("lost original key on rollback")
	}
	if _, err := p.db.ExecContext(t.Context(), `DROP TRIGGER fail_provider`); err != nil {
		t.Fatal(err)
	}
	result := call(req, 200)
	if result.Status != "replaced" || result.Revision != 2 || result.Item != item.ID || read(item.ID)["token"] != replacement || read(item.ID)["notes"] != "keep private" {
		t.Fatal("replacement")
	}
	if replay := call(req, 200); replay != result {
		t.Fatal("replacement replay")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(issued) != 2 || calls != 12 {
		t.Fatalf("distinct requests %d calls %d", len(issued), calls)
	}
}

func TestPrivateReturnToStrict(t *testing.T) {
	f := newDeviceFixture(t)
	owner, _ := f.unlock(fixturePassphrase, nil)
	f.call("PUT", "/settings/authorization", owner, map[string]string{"mode": "open"}, 200)
	token, _, err := f.dbManager.issueAssurance(t.Context(), "local", "local-owner", "reveal:item", "digest")
	if err != nil {
		t.Fatal(err)
	}
	f.call("PUT", "/settings/authorization", nil, map[string]string{"mode": "strict"}, 200)
	f.call("GET", "/settings/authorization", owner, nil, 401)
	if !errors.Is(f.dbManager.checkVaultRead(t.Context(), "local", "personal"), errVaultLocked) {
		t.Fatal("vault remained unlocked")
	}
	fresh, _ := f.unlock(fixturePassphrase, nil)
	f.call("GET", "/settings/authorization", fresh, nil, 200)
	if f.dbManager.consumeAssurance(t.Context(), "local", "local-owner", "reveal:item", "digest", token) == nil {
		t.Fatal("old assurance valid")
	}
}

func TestProviderRejectsRedirectAndAccountMismatch(t *testing.T) {
	for _, redirect := range []bool{false, true} {
		var calls atomic.Int32
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if redirect {
				http.Redirect(w, r, "/wrong", http.StatusTemporaryRedirect)
				return
			}
			_ = json.NewEncoder(w).Encode(keyInspection{Account: "unapproved", Active: true, Scopes: []string{"read"}})
		}))
		a := keyAdapter{Account: "approved", Origin: server.URL, Issue: "/issue", Inspect: "/inspect"}
		result := a.exchange(t.Context(), server.Client().Transport, "fixture", "read_only", "receipt")
		server.Close()
		if result != "" || calls.Load() != 1 {
			t.Fatal("provider request continued")
		}
	}
}
