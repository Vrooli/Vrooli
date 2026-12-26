package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/database"
)

// [REQ:SEC-VLT-001] Credential declarations come from the selected repository.
func TestCredentialDescriptorsResolveFromRepositoryRoot(t *testing.T) {
	root := newManifestFixtureRoot(t)
	writeResourceManifest(t, root, "demo", `{"credentials":{"descriptors":[{"logical_id":"demo/key","field":"","env":"DEMO_KEY","description":"Synthetic demo key","required":true}]}}`)
	t.Setenv("VROOLI_SOURCE_ROOT", root)
	t.Setenv("VROOLI_ROOT", "")

	descriptors, err := credentialDescriptorsForResource("demo")
	if err != nil || len(descriptors) != 1 || descriptors[0].LogicalID != "demo/key" || descriptors[0].Env != "DEMO_KEY" {
		t.Fatalf("credential descriptors = %+v, %v", descriptors, err)
	}
	resolved, err := credentialDescriptorForEnv("demo", "demo_key")
	if err != nil || resolved.Field != "value" || !resolved.Required {
		t.Fatalf("case-insensitive descriptor lookup/default field = %+v, %v", resolved, err)
	}
}

func TestSelectedRootWithoutManifestDoesNotDiscoverAmbientResources(t *testing.T) {
	root := newManifestFixtureRoot(t)
	t.Setenv("VROOLI_SOURCE_ROOT", root)
	t.Setenv("VROOLI_ROOT", "")
	if _, err := credentialDescriptorsForResource("absent"); err == nil || !strings.Contains(err.Error(), "read credential descriptors") {
		t.Fatalf("absent manifest error = %v, want a read failure from selected root", err)
	}
	if resources := listKnownResources(); len(resources) != 0 {
		t.Fatalf("resources from empty selected root = %v, want none", resources)
	}
}

func TestSQLiteManifestInventoryIDsAreIndependent(t *testing.T) {
	db := openDesktopTestDatabase(t)
	assertManifestInventoryIDsAreIndependent(t, db)
}

func TestPostgresManifestInventoryIDsAreIndependent(t *testing.T) {
	db := openPostgresTestDatabase(t) // Skips unless TEST_DATABASE_URL names an isolated test database.
	assertManifestInventoryIDsAreIndependent(t, db)
}

func assertManifestInventoryIDsAreIndependent(t *testing.T, db *database.RoutedDB) {
	t.Helper()
	root := newManifestFixtureRoot(t)
	t.Setenv("VROOLI_SOURCE_ROOT", root)
	t.Setenv("VROOLI_ROOT", "")
	ctx := t.Context()
	ids := make(map[string]bool)
	resources := []string{"fixture-alpha", "fixture-beta"}
	t.Cleanup(func() {
		for _, resource := range resources {
			if _, err := db.ExecContext(context.Background(), `DELETE FROM resource_secrets WHERE resource_name = $1`, resource); err != nil {
				t.Errorf("remove synthetic inventory for %s: %v", resource, err)
			}
		}
	})
	for i, resource := range resources {
		logicalID := fmt.Sprintf("fixture/%s", resource)
		manifest := fmt.Sprintf(`{"credentials":{"descriptors":[{"logical_id":%q,"field":"value","env":"%s_TOKEN","description":"Fixture credential","required":true}]}}`, logicalID, strings.ToUpper(strings.ReplaceAll(resource, "-", "_")))
		writeResourceManifest(t, root, resource, manifest)
		if err := seedResourceSecretsFromManifest(ctx, db, resource); err != nil {
			t.Fatalf("seed %s: %v", resource, err)
		}
		detail, err := fetchResourceDetail(ctx, db, resource)
		if err != nil || len(detail.Secrets) != 1 {
			t.Fatalf("resource %s detail = %+v, %v", resource, detail, err)
		}
		id := detail.Secrets[0].ID
		if id == "" || ids[id] {
			t.Fatalf("resource %s has empty or shared storage ID %q", resource, id)
		}
		ids[id] = true
		if detail.Secrets[0].Required != true || detail.Secrets[0].Description != "Fixture credential" {
			t.Fatalf("resource %s declaration metadata = %+v", resource, detail.Secrets[0])
		}
		if i == 0 {
			// Persisted user choices remain authoritative after repeating the declaration seed.
			if _, err := db.ExecContext(ctx, `UPDATE resource_secrets SET classification = 'user', required = FALSE WHERE id = $1`, id); err != nil {
				t.Fatal(err)
			}
			if err := seedResourceSecretsFromManifest(ctx, db, resource); err != nil {
				t.Fatal(err)
			}
			again, err := fetchSingleSecretDetail(ctx, db, resource, detail.Secrets[0].SecretKey)
			if err != nil || again.ID != id || again.Classification != "user" || again.Required {
				t.Fatalf("repeat seed changed persisted inventory %q: %+v, %v", id, again, err)
			}
		}
	}
}

func newManifestFixtureRoot(t *testing.T) string {
	t.Helper()
	repositoryRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	contractBytes, err := os.ReadFile(filepath.Join(repositoryRoot, ".vrooli", "repo-contract.json"))
	if err != nil {
		t.Fatal(err)
	}
	var contract struct {
		Root struct {
			Markers struct {
				RequiredDirs  []string `json:"required_dirs"`
				RequiredFiles []string `json:"required_files"`
			} `json:"markers"`
		} `json:"root"`
	}
	if err := json.Unmarshal(contractBytes, &contract); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".vrooli", "repo-contract.json"), contractBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range contract.Root.Markers.RequiredDirs {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range contract.Root.Markers.RequiredFiles {
		path := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func writeResourceManifest(t *testing.T, root, resource, manifest string) {
	t.Helper()
	path := filepath.Join(root, "resources", resource, "resource.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
}

// [REQ:SEC-VLT-005]
func TestProvisionRejectsUndeclaredFieldBeforeAuthorityWrite(t *testing.T) {
	root := newManifestFixtureRoot(t)
	writeResourceManifest(t, root, "demo", `{"credentials":{"descriptors":[{"logical_id":"demo/key","field":"value","env":"DEMO_KEY"}]}}`)
	t.Setenv("VROOLI_SOURCE_ROOT", root)
	t.Setenv("VROOLI_ROOT", "")
	original := provisionCredential
	t.Cleanup(func() { provisionCredential = original })
	provisionCredential = func(context.Context, credentialDescriptor, string) error {
		t.Fatal("undeclared field reached the authority")
		return nil
	}
	results, err := (&CredentialHandlers{}).provisionCredentials(context.Background(), "demo", map[string]string{"OTHER_KEY": "invented"})
	if err == nil || len(results) != 1 || results[0].Status != "failed" || results[0].EnvKey != "OTHER_KEY" {
		t.Fatalf("expected failure for OTHER_KEY, got %v, %v", results, err)
	}
}
