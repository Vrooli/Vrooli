//nolint:gofumpt // golangci-lint's bundled formatter disagrees with the pinned formatter.
package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"secrets-manager-api/internal/testutil/mocks"
)

// withPolicyMode installs a policy for the duration of one test and restores
// the previous one, so a case that unlocks the product cannot leak into another.
func withPolicyMode(t *testing.T, store *PolicyStore) {
	t.Helper()
	previous := authorizationPolicy
	authorizationPolicy = store
	t.Cleanup(func() { authorizationPolicy = previous })
}

// [REQ:SEC-AUTH-001]
func TestParsePolicyModeRejectsMisspellings(t *testing.T) {
	if mode, err := parsePolicyMode(""); err != nil || mode != PolicyModeStrict {
		t.Fatalf("empty mode = %q, %v, want strict", mode, err)
	}
	if mode, err := parsePolicyMode("OPEN"); err != nil || mode != PolicyModeOpen {
		t.Fatalf("OPEN = %q, %v, want open", mode, err)
	}
	if _, err := parsePolicyMode("everyone"); err == nil {
		t.Fatal("a misspelled mode must be rejected, not silently treated as strict")
	}
}

func TestPolicyStoreResolvesSettingsOverEnvironment(t *testing.T) {
	settingsPath := filepath.Join(t.TempDir(), "authorization.json")
	if err := os.WriteFile(settingsPath, []byte(`{"mode":"open"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store := newPolicyStore(mocks.FakeEnv{
		PolicyModeEnvironment:     "strict",
		PolicySettingsEnvironment: settingsPath,
	})
	if !store.Current().Open() {
		t.Fatal("a persisted settings override must win over the environment")
	}
	if store.Source() != "settings" {
		t.Fatalf("source = %q, want settings", store.Source())
	}
}

func TestPolicyStoreIgnoresMalformedSettings(t *testing.T) {
	settingsPath := filepath.Join(t.TempDir(), "authorization.json")
	if err := os.WriteFile(settingsPath, []byte(`{"mode":"unlocked"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store := newPolicyStore(mocks.FakeEnv{PolicySettingsEnvironment: settingsPath})
	if store.Current().Mode() != PolicyModeStrict {
		t.Fatal("a malformed override must leave the strict default in force")
	}
}

// [REQ:SEC-AUTH-002]
func TestPolicyStoreSetModePersistsAndReloads(t *testing.T) {
	settingsPath := filepath.Join(t.TempDir(), "authorization.json")
	store := newPolicyStore(mocks.FakeEnv{PolicySettingsEnvironment: settingsPath})
	if _, err := store.SetMode(PolicyModeOpen, true); err != nil {
		t.Fatal(err)
	}
	if !store.Current().Open() {
		t.Fatal("SetMode did not activate open mode")
	}
	reloaded := newPolicyStore(mocks.FakeEnv{PolicySettingsEnvironment: settingsPath})
	if !reloaded.Current().Open() {
		t.Fatal("open mode did not survive a reload from disk")
	}
}

// [REQ:SEC-AUTH-001]
func TestStrictCapabilitiesAreLeastPrivilege(t *testing.T) {
	policy := AuthorizationPolicy{mode: PolicyModeStrict}
	cases := []struct {
		role       string
		capability workspaceCapability
		want       bool
	}{
		{"owner", capabilityMemberManage, true},
		{"viewer", capabilityMetadataRead, true},
		{"viewer", capabilitySecretReveal, false},
		{"viewer", capabilityGrantManage, false},
		{"member", capabilitySecretReveal, true},
		{"member", capabilityGrantManage, false},
		{"security-operator", capabilityAuditRead, true},
		{"security-operator", capabilitySecretReveal, false},
		{"agent", capabilitySecretReveal, true},
		{"agent", capabilityMemberManage, false},
		{"machine", capabilityMetadataRead, true},
		{"machine", capabilityAuditRead, true},
		{"unknown", capabilityMetadataRead, false},
	}
	for _, tc := range cases {
		if got := policy.capabilityAllowed(tc.role, tc.capability); got != tc.want {
			t.Errorf("strict capabilityAllowed(%q, %q) = %v, want %v", tc.role, tc.capability, got, tc.want)
		}
	}
	if policy.approverAllowed("member") || !policy.approverAllowed("admin") {
		t.Fatal("strict approver rule is wrong")
	}
	if policy.selfApprovalAllowed() {
		t.Fatal("strict mode must forbid self-approval")
	}
}

// [REQ:SEC-AUTH-001]
func TestOpenPolicyGrantsEverythingAndVerifiesNothing(t *testing.T) {
	policy := AuthorizationPolicy{mode: PolicyModeOpen}
	// Open mode grants every capability to a person (the disabled broader-auth
	// path). An agent keeps its trust-first default in every mode, so it does not
	// depend on the open test mode; it never administers workspace membership.
	for _, capability := range []workspaceCapability{capabilitySecretReveal, capabilityVaultManage, capabilityGrantManage, capabilityAuditRead, capabilityItemWrite} {
		if !policy.capabilityAllowed("member", capability) || !policy.capabilityAllowed("agent", capability) {
			t.Errorf("open mode denied %q", capability)
		}
	}
	if policy.capabilityAllowed("agent", capabilityMemberManage) {
		t.Error("an agent must never administer workspace membership, in any mode")
	}
	if !policy.approverAllowed("agent") || !policy.selfApprovalAllowed() {
		t.Fatal("open mode must let any caller approve, including their own request")
	}
	principal := policy.OpenPrincipal("workspace-a", "echo")
	if principal.Role != "owner" || principal.PrincipalID != "echo" || principal.WorkspaceID != "workspace-a" {
		t.Fatalf("open principal = %+v, want owner echo in workspace-a", principal)
	}
	if fallback := policy.OpenPrincipal("", ""); fallback.PrincipalID != defaultOpenPrincipal {
		t.Fatalf("open principal without an actor = %+v, want the local owner", fallback)
	}
}

// The agent is a trusted principal by default; withholding a specific secret is
// an explicit opt-in, and the registry is empty until an owner names one.
func TestAgentTrustIsDefaultAndProtectionIsOptIn(t *testing.T) {
	policy := AuthorizationPolicy{mode: PolicyModeStrict}
	for _, capability := range []workspaceCapability{capabilityMetadataRead, capabilityItemWrite, capabilitySecretReveal, capabilityGrantManage, capabilityVaultManage} {
		if !policy.capabilityAllowed("agent", capability) {
			t.Errorf("trusted agent denied %q by default", capability)
		}
	}
	if policy.capabilityAllowed("agent", capabilityMemberManage) {
		t.Error("workspace membership stays a human administration action")
	}

	if SecretProtected("vault-a/item-1") {
		t.Fatal("protection is opt-in and empty by default")
	}
	release := ProtectSecret("vault-a/item-1")
	if !SecretProtected("vault-a/item-1") || SecretProtected("vault-a/item-2") {
		t.Fatal("only the named secret is protected")
	}
	release()
	if SecretProtected("vault-a/item-1") {
		t.Fatal("releasing the exception reopens the named secret")
	}
}

// [REQ:SEC-AUTH-001]
func TestOpenBoundaryAdmitsUnauthenticatedRequests(t *testing.T) {
	store := &PolicyStore{policy: AuthorizationPolicy{mode: PolicyModeOpen}, source: "settings"}
	withPolicyMode(t, store)

	var seen ownerAuthContext
	boundary := ownerAuthBoundary(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen, _ = r.Context().Value(ownerAuthContextKey{}).(ownerAuthContext)
	}), nil, nil, nil)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/vaults/vault-a/items", nil)
	request.Header.Set("X-Workspace-ID", "workspace-a")
	recorder := httptest.NewRecorder()
	boundary.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("open boundary status = %d, want 200 without any token", recorder.Code)
	}
	if seen.Role != "owner" || seen.WorkspaceID != "workspace-a" {
		t.Fatalf("open boundary context = %+v, want owner in workspace-a", seen)
	}
}

// [REQ:SEC-AUTH-001]
func TestStrictBoundaryRequiresAToken(t *testing.T) {
	store := &PolicyStore{policy: AuthorizationPolicy{mode: PolicyModeStrict}, source: "settings"}
	withPolicyMode(t, store)

	boundary := ownerAuthBoundary(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), nil, nil)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/vaults/vault-a/items", nil)
	request.Header.Set("X-Workspace-ID", "workspace-a")
	recorder := httptest.NewRecorder()
	boundary.ServeHTTP(recorder, request)

	if recorder.Code == http.StatusOK {
		t.Fatal("strict boundary admitted a request with no owner token")
	}
}

// [REQ:SEC-AUTH-002]
func TestAuthorizationSettingsRoundTrip(t *testing.T) {
	store := &PolicyStore{policy: AuthorizationPolicy{mode: PolicyModeStrict}, source: "default"}
	withPolicyMode(t, store)

	router := newAPIServer(nil, NewLogger("test")).routes()

	read := vaultRequest(t, router, http.MethodGet, "/api/v1/settings/authorization", nil)
	if read.Code != http.StatusOK {
		t.Fatalf("read settings status = %d: %s", read.Code, read.Body.String())
	}
	var view authorizationSettingsView
	if err := json.Unmarshal(read.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.Mode != PolicyModeStrict {
		t.Fatalf("initial mode = %q, want strict", view.Mode)
	}

	unlock := vaultRequest(t, router, http.MethodPut, "/api/v1/settings/authorization", map[string]string{"mode": "open"})
	if unlock.Code != http.StatusOK {
		t.Fatalf("unlock status = %d: %s", unlock.Code, unlock.Body.String())
	}
	if !store.Current().Open() {
		t.Fatal("the settings endpoint did not unlock the product")
	}

	relock := vaultRequest(t, router, http.MethodPut, "/api/v1/settings/authorization", map[string]string{"mode": "strict"})
	if relock.Code != http.StatusOK || store.Current().Open() {
		t.Fatalf("relock status = %d, open = %v, want 200 and strict", relock.Code, store.Current().Open())
	}

	invalid := vaultRequest(t, router, http.MethodPut, "/api/v1/settings/authorization", map[string]string{"mode": "unlocked"})
	if invalid.Code == http.StatusOK {
		t.Fatal("a misspelled mode must not be accepted")
	}
}

func TestAuthorizationSettingsLiveWithTheOtherData(t *testing.T) {
	for want, environment := range map[string]mocks.FakeEnv{
		"/kept/data/authorization.json": {"SCENARIO_DATA_DIR": "/kept/data", "VROOLI_SCENARIO_DIR": "/release/scenarios/secrets-manager"},
		"/chosen.json":                  {"SCENARIO_DATA_DIR": "/kept/data", PolicySettingsEnvironment: "/chosen.json"},
		"":                              {"VROOLI_SCENARIO_DIR": "/release/scenarios/secrets-manager"},
	} {
		if got := resolveAuthorizationSettingsPath(environment); got != filepath.FromSlash(want) {
			t.Errorf("path = %q, want %q", got, want)
		}
	}
}

// [REQ:SEC-AUTH-002]
func TestFailedSettingsCommitKeepsStrictPolicy(t *testing.T) {
	store := &PolicyStore{policy: AuthorizationPolicy{mode: PolicyModeStrict}, source: "default", path: t.TempDir(), persist: true}
	if _, err := store.SetMode(PolicyModeOpen, true); err == nil {
		t.Fatal("replacing a directory must fail")
	}
	if store.Current().Open() || store.Source() != "default" {
		t.Fatal("failed persistence changed live authorization")
	}
}

// [REQ:SEC-AUTH-002]
func TestPolicyRefreshDropsStaleOpenOverride(t *testing.T) {
	path := filepath.Join(t.TempDir(), "authorization.json")
	store := newPolicyStore(mocks.FakeEnv{PolicySettingsEnvironment: path})
	for _, invalid := range []bool{true, false} {
		if _, err := store.SetMode(PolicyModeOpen, true); err != nil {
			t.Fatal(err)
		}
		store.Refresh()
		if !store.Current().Open() {
			t.Fatal("valid open setting ignored")
		}
		if invalid {
			if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
		} else if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		store.Refresh()
		if store.Current().Open() {
			t.Fatal("retained stale open override")
		}
	}
}
