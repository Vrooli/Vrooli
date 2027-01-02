package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

// The fixture is the SHA-256 of "invented local test password", without a newline.
const fixtureBreachRow = "256ec07e0c8e860dccf7c77b1e0f2de737e0e15eb2d141b0f2711d04af8dadd0"

// [REQ:SEC-CHECKUP-001]
func TestLocalBreachCheckReturnsOnlyMatchingIDs(t *testing.T) {
	t.Run("memory", func(t *testing.T) { exerciseBreachLookup(t, newPasswordManager(nil)) })
	t.Run("sqlite", func(t *testing.T) { exerciseBreachLookup(t, sqliteJobManager(t)) })
}

func exerciseBreachLookup(t *testing.T, p *PasswordManager) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fictional-list")
	t.Setenv(breachCorpusEnv, path)
	if err := os.WriteFile(path, []byte(strings.ToUpper(fixtureBreachRow)+"\r\n"+fixtureBreachRow), 0o600); err != nil {
		t.Fatal(err)
	}
	const password = "invented local test password"
	a := seedCheckupItem(t, p, "Mail", password)
	b := seedCheckupItem(t, p, "Calendar", password)
	seedCheckupItem(t, p, "Different", password+" ")
	handlers := &passwordManagerHandlers{manager: p}
	request := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/api/v1/vaults/personal/checkup", nil), map[string]string{"vault": "personal"})
	if !p.memory {
		t.Setenv("SECRETS_MANAGER_WORKSPACE_ID", "local")
		seedWorkspacePrincipal(t, p.db, "local", "owner-a", "owner", "synthetic-owner", "active")
		seedWorkspacePrincipal(t, p.db, "local", "viewer-a", "viewer", "synthetic-viewer", "active")
		viewer := request.Clone(request.Context())
		setOwnerAuthContext(viewer, ownerAuthContext{WorkspaceID: "local", PrincipalID: "viewer-a"})
		denied := httptest.NewRecorder()
		handlers.checkup(denied, viewer)
		if denied.Code != http.StatusForbidden || strings.Contains(denied.Body.String(), a.ID) {
			t.Fatal("viewer gained access to Checkup")
		}
	}
	setOwnerAuthContext(request, ownerAuthContext{WorkspaceID: "local", PrincipalID: "owner-a"})
	response := httptest.NewRecorder()
	handlers.checkup(response, request)
	var report checkupReport
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(response.Body.Bytes(), &report) != nil {
		t.Fatalf("invalid Checkup response, HTTP %d", response.Code)
	}
	want := []string{a.ID, b.ID}
	slices.Sort(want)
	if report.BreachCheck != "checked" || !slices.Equal(report.BreachedPasswords, want) || len(report.ReusedPasswords) != 1 {
		t.Fatal("expected each matching login once and the shared-password group")
	}
	for _, forbidden := range []string{password, fixtureBreachRow, p.passwordFingerprint(password), path} {
		if strings.Contains(strings.ToLower(response.Body.String()), strings.ToLower(forbidden)) {
			t.Fatal("sensitive lookup details in response")
		}
	}
	if err := p.lock(t.Context(), "local", "personal", true); err != nil {
		t.Fatal(err)
	}
	if _, err := p.runCheckup(t.Context(), "local", "personal"); !errors.Is(err, errVaultLocked) {
		t.Fatal("locked Checkup allowed")
	}
}

// [REQ:SEC-CHECKUP-001]
func TestLocalBreachCheckDistinguishesNoMatchesFromUnavailable(t *testing.T) {
	p := newPasswordManager(nil)
	item := seedCheckupItem(t, p, "Synthetic", "invented local test password")
	path := filepath.Join(t.TempDir(), "corpus")
	check := func(path, status string) {
		t.Helper()
		t.Setenv(breachCorpusEnv, path)
		report, err := p.runCheckup(t.Context(), "local", "personal")
		if err != nil || report.Scanned != 1 || report.BreachCheck != status || report.BreachedPasswords == nil || len(report.BreachedPasswords) != 0 {
			t.Fatalf("expected %s without partial matches", status)
		}
	}
	check("", "not_configured")
	check("relative", "unavailable")
	check(path, "unavailable")
	check(filepath.Dir(path), "unavailable")
	for _, data := range []string{"", fixtureBreachRow + "\nmalformed", strings.Repeat("x", 64), strings.Repeat("x", 70000)} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		check(path, "unavailable")
	}
	if err := os.Truncate(path, maxCorpusBytes+1); err != nil {
		t.Fatal(err)
	}
	check(path, "unavailable")
	if err := os.WriteFile(path, []byte(strings.Repeat("a", 64)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(path, "checked")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.runCheckup(ctx, "local", "personal"); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled lookup returned results")
	}
	record := p.items[item.ID]
	record.Ciphertext = "damaged"
	p.items[item.ID] = record
	check(path, "unavailable")
}
