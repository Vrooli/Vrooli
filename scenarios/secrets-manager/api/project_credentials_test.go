package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
)

type fixtureKeyring map[[2]string]string

func (s fixtureKeyring) Get(service, key string) (string, error) {
	value, ok := s[[2]string{service, key}]
	if !ok {
		return "", credentialauthority.ErrNotFound
	}
	return value, nil
}

func (s fixtureKeyring) Put(service, key, value string) error {
	s[[2]string{service, key}] = value
	return nil
}

func (s fixtureKeyring) Delete(service, key string) error {
	delete(s, [2]string{service, key})
	return nil
}

// [REQ:SEC-CRED-001]
func TestProjectAuthorityRotationAndCoverage(t *testing.T) {
	ctx := context.Background()
	t.Setenv("PHERKAD_TEST_KEY", "")
	authority, err := credentialauthority.NewAuthority(fixtureKeyring{})
	if err != nil {
		t.Fatal(err)
	}
	open := func() (*credentialauthority.Authority, error) { return authority, nil }
	scope := credentialclient.Scope{IncludeProject: true, Scenarios: []string{}, Resources: []string{}}
	client, err := credentialclient.NewClient(credentialclient.ClientOptions{Authority: authority, Root: getVrooliRoot(), DescriptorScope: &scope})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := projectCredentialInventory(ctx, client, false)
	if err != nil || len(rows) == 0 {
		t.Fatalf("project inventory missing: %v", err)
	}
	refs, err := client.List(ctx)
	if err != nil || len(refs) != len(rows) {
		t.Fatal("declarations missing from inventory")
	}
	for i, ref := range refs {
		if strings.Join(rows[i].Consumers, "|") != strings.Join(uniqueStrings(ref.ConsumerRefs), "|") {
			t.Fatal("lost project consumers")
		}
	}
	target := rows[0]
	if target.State != "missing" {
		t.Fatal("empty authority should report missing")
	}
	for _, value := range []string{"synthetic-test-first", "synthetic-test-next"} {
		_, err = client.Provision(ctx, credentialclient.ProvisionRequest{Identity: target.Identity, Field: target.Field, Value: value})
		if err != nil {
			t.Fatal(err)
		}
		got, err := resolveWithAuthority("PHERKAD_TEST_KEY", target.Identity, target.Field, open)
		if err != nil || got != value {
			t.Fatalf("scenario did not observe active project credential: %v", err)
		}
		rows, err = projectCredentialInventory(ctx, client, false)
		if err != nil || len(rows) == 0 || rows[0].State != "configured" {
			t.Fatalf("expected configured declaration: %v", err)
		}
		payload, err := json.Marshal(rows)
		if err != nil || strings.Contains(string(payload), "synthetic-test") {
			t.Fatal("unsafe inventory response")
		}
	}
}

// [REQ:SEC-CRED-001]
func TestProjectCredentialInventoryIncludesValuesOnlyWhenAsked(t *testing.T) {
	ctx := context.Background()
	t.Setenv("PHERKAD_TEST_KEY", "")
	authority, err := credentialauthority.NewAuthority(fixtureKeyring{})
	if err != nil {
		t.Fatal(err)
	}
	scope := credentialclient.Scope{IncludeProject: true, Scenarios: []string{}, Resources: []string{}}
	client, err := credentialclient.NewClient(credentialclient.ClientOptions{Authority: authority, Root: getVrooliRoot(), DescriptorScope: &scope})
	if err != nil {
		t.Fatal(err)
	}
	refs, err := client.List(ctx)
	if err != nil || len(refs) == 0 {
		t.Fatalf("no declarations: %v", err)
	}
	target := refs[0]
	if _, err := client.Provision(ctx, credentialclient.ProvisionRequest{Identity: target.LogicalID, Field: target.Field, Value: "open-mode-value"}); err != nil {
		t.Fatal(err)
	}
	find := func(rows []projectCredential) projectCredential {
		for _, row := range rows {
			if row.Identity == target.LogicalID && row.Field == target.Field {
				return row
			}
		}
		t.Fatalf("row %s:%s missing", target.LogicalID, target.Field)
		return projectCredential{}
	}
	open, err := projectCredentialInventory(ctx, client, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := find(open).Value; got != "open-mode-value" {
		t.Fatalf("open mode must expose the credential value, got %q", got)
	}
	strict, err := projectCredentialInventory(ctx, client, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := find(strict).Value; got != "" {
		t.Fatalf("metadata-only mode must not expose the credential value, got %q", got)
	}
}

// [REQ:SEC-CRED-001]
func TestProjectCredentialInventoryCarriesTheDeclaredAttentionFlag(t *testing.T) {
	ctx := context.Background()
	authority, err := credentialauthority.NewAuthority(fixtureKeyring{})
	if err != nil {
		t.Fatal(err)
	}
	client, err := credentialclient.NewClient(credentialclient.ClientOptions{
		Authority: authority,
		Descriptors: func() ([]credentialclient.CredentialRef, error) {
			return []credentialclient.CredentialRef{{
				LogicalID: "vrooli/flagged", Field: "admin-password", Label: "Flagged key",
				Required: false, Attention: "rotation-advised",
			}}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := projectCredentialInventory(ctx, client, false)
	if err != nil || len(rows) != 1 {
		t.Fatalf("inventory: err=%v rows=%+v", err, rows)
	}
	if rows[0].Attention != "rotation-advised" {
		t.Fatalf("attention lost between the declaration and the row: %+v", rows[0])
	}
	payload, err := json.Marshal(rows)
	if err != nil || !strings.Contains(string(payload), `"attention":"rotation-advised"`) {
		t.Fatalf("attention missing from the response: %s", payload)
	}
}

// [REQ:SEC-CRED-001]
func TestSetProjectCredentialValueWritesThroughInOpenMode(t *testing.T) {
	withPolicyMode(t, &PolicyStore{policy: AuthorizationPolicy{mode: PolicyModeOpen}, source: "settings"})
	t.Setenv("SECRETS_MANAGER_WORKSPACE_ID", "local")
	original := projectCredentialProvision
	t.Cleanup(func() { projectCredentialProvision = original })
	var gotIdentity, gotField, gotValue string
	calls := 0
	projectCredentialProvision = func(_ context.Context, identity, field, value string) error {
		calls++
		gotIdentity, gotField, gotValue = identity, field, value
		return nil
	}
	p := newPasswordManager(nil)
	handlers := &passwordManagerHandlers{manager: p}
	router := mux.NewRouter()
	handlers.RegisterRoutes(router.PathPrefix("/api/v1").Subrouter())
	api := ownerAuthBoundary(router, nil, nil, p)
	body := strings.NewReader(`{"identity":"vrooli/production-vps","field":"root-password","value":"synthetic-written-value"}`)
	request := httptest.NewRequest(http.MethodPut, "/api/v1/project-credentials/value", body)
	request.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	api.ServeHTTP(w, request)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if calls != 1 || gotIdentity != "vrooli/production-vps" || gotField != "root-password" || gotValue != "synthetic-written-value" {
		t.Fatalf("provision not wired: calls=%d identity=%q field=%q value_matches=%t", calls, gotIdentity, gotField, gotValue == "synthetic-written-value")
	}
	if strings.Contains(w.Body.String(), "synthetic-written-value") {
		t.Fatal("value echoed in response")
	}
}

// [REQ:SEC-CRED-001]
func TestTestLeaseCannotReachHostPolicyOrProjectCredentials(t *testing.T) {
	for method, path := range map[string]string{"GET": "project-credentials", "PUT": "settings/authorization"} {
		if testModeRouteIsolated(httptest.NewRequest(method, "/api/v1/"+path, nil)) {
			t.Fatalf("test lease permits %s", path)
		}
	}
}

// [REQ:SEC-CRED-001]
func TestProvisionPreservesExactValuesAndRejectsAmbiguousNames(t *testing.T) {
	const supplied = "  invented\nsecond line\n"
	original := provisionCredential
	t.Cleanup(func() { provisionCredential = original })
	calls := 0
	provisionCredential = func(_ context.Context, _ credentialDescriptor, value string) error {
		calls++
		if value != supplied {
			t.Fatal("provisioning altered credential bytes")
		}
		return nil
	}
	router := newAPIServer(nil, NewLogger("test")).routes()
	provision := func(fields map[string]string) int {
		res := vaultRequest(t, router, "POST", "/api/v1/credentials/secrets/provision", map[string]any{"resource_name": "openrouter", "secrets": fields})
		if strings.Contains(res.Body.String(), "invented") {
			t.Fatal("value in response")
		}
		return res.Code
	}
	if provision(map[string]string{"openrouter_api_key": supplied, "OPENROUTER API KEY": "different"}) != 400 || calls != 0 {
		t.Fatal("ambiguous update reached authority")
	}
	if provision(map[string]string{"openrouter_api_key": supplied}) != 200 || calls != 1 {
		t.Fatal("valid credential did not reach authority once")
	}
}
