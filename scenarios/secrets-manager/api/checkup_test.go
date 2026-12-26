package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

func seedCheckupItem(t *testing.T, manager *PasswordManager, name, password string) VaultItem {
	t.Helper()
	item, err := manager.createItem(context.Background(), "local", "personal", "owner-a", "checkup-"+name, createItemInput{Type: "login", Name: name, Fields: map[string]string{"password": password}})
	if err != nil {
		t.Fatalf("seed %s: %v", name, err)
	}
	return item
}

// [REQ:SEC-CHECKUP-001]
func TestCheckupFindsLoginsThatShareAPassword(t *testing.T) {
	manager := newPasswordManager(nil)
	first := seedCheckupItem(t, manager, "Notion", "shared-secret")
	second := seedCheckupItem(t, manager, "Figma", "shared-secret")
	seedCheckupItem(t, manager, "GitHub", "a-different-secret")

	report, err := manager.runCheckup(context.Background(), "local", "personal")
	if err != nil {
		t.Fatal(err)
	}
	if report.Scanned != 3 {
		t.Fatalf("scanned = %d, want 3", report.Scanned)
	}
	if len(report.ReusedPasswords) != 1 {
		t.Fatalf("reused groups = %+v", report.ReusedPasswords)
	}
	group := report.ReusedPasswords[0]
	if group.Count != 2 {
		t.Fatalf("group count = %d, want 2", group.Count)
	}
	want := map[string]bool{first.ID: true, second.ID: true}
	if len(group.ItemIDs) != 2 || !want[group.ItemIDs[0]] || !want[group.ItemIDs[1]] {
		t.Fatalf("group ids = %v, want {%s %s}", group.ItemIDs, first.ID, second.ID)
	}
}

// [REQ:SEC-CHECKUP-001]
func TestCheckupNamesOldPasswords(t *testing.T) {
	manager := newPasswordManager(nil)
	old := seedCheckupItem(t, manager, "Bank", "old-secret")
	seedCheckupItem(t, manager, "Fresh", "new-secret")

	manager.mu.Lock()
	record := manager.items[old.ID]
	record.PasswordChangedAt = time.Now().UTC().Add(-2 * 365 * 24 * time.Hour)
	manager.items[old.ID] = record
	manager.mu.Unlock()

	report, err := manager.runCheckup(context.Background(), "local", "personal")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.OldPasswords) != 1 || report.OldPasswords[0] != old.ID {
		t.Fatalf("old passwords = %v, want [%s]", report.OldPasswords, old.ID)
	}
}

// [REQ:SEC-CHECKUP-001]
func TestCheckupNeverReturnsASecret(t *testing.T) {
	manager := newPasswordManager(nil)
	seedCheckupItem(t, manager, "Notion", "sup3r-s3cret-value")
	seedCheckupItem(t, manager, "Figma", "sup3r-s3cret-value")

	report, err := manager.runCheckup(context.Background(), "local", "personal")
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "sup3r-s3cret-value") {
		t.Fatalf("the report leaked a password: %s", encoded)
	}
}

// [REQ:SEC-CHECKUP-001]
func TestCheckupRefusesALockedVault(t *testing.T) {
	manager := newPasswordManager(nil)
	seedCheckupItem(t, manager, "Notion", "shared-secret")
	if err := manager.lock(context.Background(), "local", "personal", true); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.runCheckup(context.Background(), "local", "personal"); !errors.Is(err, errVaultLocked) {
		t.Fatalf("locked checkup error = %v, want vault locked", err)
	}
}

// [REQ:SEC-CHECKUP-001]
func TestCheckupRequiresTheRevealCapability(t *testing.T) {
	// Checkup compares passwords, so it is gated by the reveal capability, not
	// metadata read. Memory mode treats every non-agent caller as the owner, so
	// the capability is checked directly for the viewer role.
	viewer := httptest.NewRequest(http.MethodGet, "/api/v1/vaults/personal/checkup", nil)
	setOwnerAuthContext(viewer, ownerAuthContext{WorkspaceID: "local", PrincipalID: "viewer-a", Role: "viewer"})
	if err := requireCapability(viewer, capabilitySecretReveal); err == nil {
		t.Fatal("a viewer must not hold the reveal capability")
	}

	manager := newPasswordManager(nil)
	seedCheckupItem(t, manager, "Notion", "shared-secret")
	handlers := &passwordManagerHandlers{manager: manager}
	request := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/api/v1/vaults/personal/checkup", nil), map[string]string{"vault": "personal"})
	setOwnerAuthContext(request, ownerAuthContext{WorkspaceID: "local", PrincipalID: "owner-a", Role: "owner"})
	response := httptest.NewRecorder()
	handlers.checkup(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("owner checkup = %d %s", response.Code, response.Body.String())
	}
}

// [REQ:SEC-CHECKUP-001]
func TestCheckupRouteIsRegistered(t *testing.T) {
	manager := newPasswordManager(nil)
	seedCheckupItem(t, manager, "Notion", "shared-secret")
	handlers := &passwordManagerHandlers{manager: manager}
	router := mux.NewRouter()
	handlers.RegisterRoutes(router.PathPrefix("/api/v1").Subrouter())

	request := httptest.NewRequest(http.MethodGet, "/api/v1/vaults/personal/checkup", nil)
	setOwnerAuthContext(request, ownerAuthContext{WorkspaceID: "local", PrincipalID: "owner-a", Role: "owner"})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("checkup route = %d %s", response.Code, response.Body.String())
	}
}
