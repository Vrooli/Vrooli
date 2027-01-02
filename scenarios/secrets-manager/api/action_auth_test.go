package main

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"
	"time"
)

// [REQ:SEC-PROOF-001]
func TestActionProofIsFreshForLocalAndFederatedOwners(t *testing.T) {
	manager := newPasswordManager(nil)
	for _, scenario := range []struct {
		role, passphrase string
		recent, allowed  bool
	}{
		{"owner", fixturePassphrase, false, true},
		{"owner", fixturePassphrase, true, true},
		{"owner", "", true, false},
		{"owner", "incorrect", false, false},
		{"machine", fixturePassphrase, true, false},
		{"agent", fixturePassphrase, true, false},
		{"viewer", fixturePassphrase, true, false},
	} {
		r := httptest.NewRequest("POST", "/api/v1/assurance", nil)
		auth := ownerAuthContext{PrincipalID: "fixture", WorkspaceID: "local", Role: scenario.role}
		if scenario.recent {
			auth.AuthenticatedAt = time.Now()
		}
		setOwnerAuthContext(r, auth)
		err := manager.verifyActionProof(r, scenario.passphrase)
		if (err == nil) != scenario.allowed {
			t.Fatalf("role %s recent session %v expected allowed %v: %v", scenario.role, scenario.recent, scenario.allowed, err)
		}
	}
}

// [REQ:SEC-AUTH-001]
func TestOpenProofCannotBeUsedAfterRestoringStrictMode(t *testing.T) {
	store := &PolicyStore{policy: AuthorizationPolicy{mode: PolicyModeOpen}}
	withPolicyMode(t, store)
	router := newAPIServer(nil, NewLogger("test")).routes()
	result := vaultRequest(t, router, "POST", "/api/v1/assurance", map[string]string{"operation": "reveal:item"})
	var issued struct {
		Token string `json:"assurance_token"`
	}
	if result.Code != 201 || json.Unmarshal(result.Body.Bytes(), &issued) != nil || issued.Token != "open" {
		t.Fatal("open mode minted a proof or rejected an anonymous request")
	}
	manager := newPasswordManager(nil)
	if err := manager.consumeAssurance(t.Context(), "local", "fixture", "reveal:item", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetMode(PolicyModeStrict, false); err != nil {
		t.Fatal(err)
	}
	if err := manager.consumeAssurance(t.Context(), "local", "fixture", "reveal:item", "", issued.Token); !errors.Is(err, errAssuranceRequired) {
		t.Fatal("strict mode accepted a proof from open mode")
	}
}
