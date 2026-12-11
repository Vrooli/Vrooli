package main

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
)

// [REQ:SEC-VLT-001] Repository secret manifest discovery
func TestDeclarativeReadersUseSyntheticBundledCatalog(t *testing.T) {
	catalog := t.TempDir()
	resourceDir := filepath.Join(catalog, "resources", "demo")
	scenarioDir := filepath.Join(catalog, "scenarios", "demo", ".vrooli")
	if err := os.MkdirAll(resourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(scenarioDir, 0o755); err != nil {
		t.Fatal(err)
	}
	resourceManifest := `{"credentials":{"descriptors":[{"logical_id":"demo/key","field":"value","env":"DEMO_KEY","description":"Synthetic demo key","required":true}]}}`
	serviceManifest := `{"dependencies":{"resources":{"demo":{"enabled":true,"required":true},"disabled":{"enabled":false}}}}`
	if err := os.WriteFile(filepath.Join(resourceDir, "resource.json"), []byte(resourceManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "service.json"), []byte(serviceManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(catalog, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(catalog, ".vrooli", "service.json"), []byte(serviceManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "resource.json"), []byte(resourceManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "resource.json"), filepath.Join(resourceDir, "escaped.json")); err != nil {
		t.Fatal(err)
	}

	t.Setenv("VROOLI_RESOURCE_ROOT", catalog)
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("VROOLI_SOURCE_ROOT", "")

	declarations := make(credentialDeclarations)
	descriptor, err := declarations.lookup("demo", "DEMO_KEY")
	if err != nil {
		t.Fatalf("declaration lookup error = %v", err)
	}
	if descriptor.LogicalID != "demo/key" || descriptor.Field != "value" {
		t.Fatalf("descriptor = %+v", descriptor)
	}
	db := openDesktopTestDatabase(t)
	for _, persisted := range []bool{false, true} {
		var detail *ResourceDetail
		if persisted {
			detail, err = fetchResourceDetail(t.Context(), db, "demo")
		} else {
			detail, err = fetchResourceDetail(t.Context(), nil, "demo")
		}
		if err != nil || len(detail.Secrets) != 1 {
			t.Fatalf("persisted=%t: resource detail = %+v, err = %v", persisted, detail, err)
		}
		secret := detail.Secrets[0]
		if persisted {
			if _, err := uuid.Parse(secret.ID); err != nil {
				t.Fatalf("persisted inventory ID %q is not portable: %v", secret.ID, err)
			}
		} else if secret.ID != "demo/key:value" {
			t.Fatalf("direct declaration ID = %q", secret.ID)
		}
		if secret.SecretKey != "DEMO_KEY" ||
			secret.SecretType != "env_var" || secret.Classification != "service" ||
			secret.Description != "Synthetic demo key" || !secret.Required {
			t.Errorf("persisted=%t: declaration metadata = %+v", persisted, secret)
		}
	}
	if got := listKnownResources(); len(got) != 1 || got[0] != "demo" {
		t.Fatalf("listKnownResources() = %v, want [demo]", got)
	}

	t.Run("coverage distinguishes missing from authority failure", func(t *testing.T) {
		prior := credentialStatusCommand
		t.Cleanup(func() { credentialStatusCommand = prior })
		var authorityErr error
		credentialStatusCommand = func(_ context.Context, _, _ string) (bool, error) {
			return false, authorityErr
		}
		coverage, err := getNativeCredentialCoverage(t.Context(), "demo")
		if err != nil || coverage == nil || len(coverage.MissingSecrets) != 1 {
			t.Fatalf("unconfigured credential coverage = %+v, %v", coverage, err)
		}
		authorityErr = errors.New("fixture status unavailable")
		if coverage, err = getNativeCredentialCoverage(t.Context(), "demo"); coverage != nil || !errors.Is(err, authorityErr) {
			t.Fatalf("unavailable credential coverage = %+v, %v", coverage, err)
		}
	})

	resolver := NewResourceResolver(nil)
	scope, err := resolver.ResolveResources(t.Context(), "demo", nil)
	if err != nil || strings.Join(scope.Effective, ",") != "demo" {
		t.Fatalf("ResolveResources() = %+v, %v, want [demo]", scope, err)
	}
	if got := newOverrideDependencies([]scenarioSummary{{Name: "demo"}}).status("demo", "disabled"); got != overrideDependencyDeclared {
		t.Fatalf("disabled declaration lost override ownership: %v", got)
	}
	entries := []DeploymentSecretEntry{{ResourceName: "demo", SecretKey: "DEMO_KEY"}}
	entries = resolveDeclarationEntries("", entries, "demo", nil)
	entry := entries[0]
	if entry.LogicalID != "demo/key" || entry.Field != "value" {
		t.Fatalf("enriched entry = %+v", entry)
	}
	if _, err := credentialDescriptorsForResource("../demo"); err == nil {
		t.Fatal("accepted a non-canonical resource identifier")
	}
	if _, err := readManifest(catalog, filepath.Join(resourceDir, "escaped.json")); err == nil {
		t.Fatal("read a manifest through a symlink outside the staged catalog")
	}

	updatedManifest := strings.Replace(resourceManifest, "demo/key", "demo/updated", 1)
	if err := os.WriteFile(filepath.Join(resourceDir, "resource.json"), []byte(updatedManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := declarations.lookup("demo", "DEMO_KEY"); err != nil || got.LogicalID != "demo/key" {
		t.Fatalf("same batch observed a catalog change: %+v, %v", got, err)
	}
	if got, err := make(credentialDeclarations).lookup("demo", "DEMO_KEY"); err != nil || got.LogicalID != "demo/updated" {
		t.Fatalf("new batch missed a catalog change: %+v, %v", got, err)
	}
}

func TestDeclarativeReadersDoNotFallBackWhenCatalogIsAbsent(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "catalog")
	t.Setenv("VROOLI_RESOURCE_ROOT", missing)
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("VROOLI_SOURCE_ROOT", "")

	if _, err := credentialDescriptorsForResource("demo"); err == nil || !strings.Contains(err.Error(), "declarative manifest catalog unavailable") {
		t.Fatalf("credentialDescriptorsForResource() error = %v, want unavailable catalog", err)
	}
	if got := listKnownResources(); len(got) != 0 {
		t.Fatalf("listKnownResources() = %v, want no arbitrary-repository resources", got)
	}
	if got := findServiceJSON("demo"); got != nil {
		t.Fatalf("findServiceJSON() returned data from an ambient repository: %q", got)
	}
	if _, err := getVrooliPaths(); err == nil || !strings.Contains(err.Error(), "source scanning unavailable") {
		t.Fatalf("getVrooliPaths() error = %v, want source-scanning unavailable", err)
	}
}

func TestSQLiteResourceDeclarationsHaveIndependentStorageIDs(t *testing.T) {
	db := openDesktopTestDatabase(t)
	assertIndependentDeclarationIDs(t, db)
}

func TestPostgresResourceDeclarationsHaveIndependentStorageIDs(t *testing.T) {
	db := openPostgresTestDatabase(t)
	assertIndependentDeclarationIDs(t, db)
}

func assertIndependentDeclarationIDs(t *testing.T, db *database.RoutedDB) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("VROOLI_RESOURCE_ROOT", root)
	t.Setenv("VROOLI_SOURCE_ROOT", "")
	t.Setenv("VROOLI_ROOT", "")
	ctx := t.Context()
	store := NewSQLSecretStore(db, nil)
	seen := make(map[string]bool)
	for range 2 {
		resource := "fixture-" + uuid.NewString()
		path := resourceManifestPath(root, resource)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`{"credentials":{"descriptors":[
			{"logical_id":"demo/shared","field":"value","env":"demo_token","description":"superseded"},
			{"logical_id":"demo/shared","field":"value","env":"DEMO_TOKEN","description":" canonical ","required":true}
		]}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := db.ExecContext(context.Background(), `DELETE FROM resource_secrets WHERE resource_name = $1`, resource); err != nil {
				t.Errorf("remove synthetic inventory: %v", err)
			}
		}()
		pending, err := store.FetchSecrets(ctx, "fixture", defaultDeploymentTier, []string{resource}, false)
		if err != nil || len(pending) != 1 || pending[0].SecretKey != "DEMO_TOKEN" || !pending[0].Required ||
			pending[0].HandlingStrategy != unspecifiedDeploymentStrategy || pending[0].LogicalID != "demo/shared" || pending[0].Description != "canonical" {
			t.Fatalf("deployment omitted or misrepresented an unseeded declaration: %+v, %v", pending, err)
		}
		if _, err := fetchSingleSecretDetail(ctx, db, resource, "DEMO_TOKEN"); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("deployment lookup changed inventory: %v", err)
		}
		detail, err := fetchResourceDetail(ctx, db, resource)
		if err != nil || len(detail.Secrets) != 1 || detail.Secrets[0].SecretKey != "DEMO_TOKEN" ||
			!detail.Secrets[0].Required || detail.Secrets[0].Description != "canonical" {
			t.Fatalf("seeded %s = %+v, %v", resource, detail, err)
		}
		id := detail.Secrets[0].ID
		if _, err := uuid.Parse(id); err != nil || seen[id] {
			t.Fatalf("resource %s has invalid or shared database ID %q", resource, id)
		}
		seen[id] = true
		if _, err := db.ExecContext(ctx, `UPDATE resource_secrets SET classification = 'user', required = FALSE
			WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
		plans, err := store.FetchSecrets(ctx, "fixture", defaultDeploymentTier, []string{resource}, false)
		if err != nil || len(plans) != 0 {
			t.Fatalf("declaration shadowed the stored optional classification: %+v, %v", plans, err)
		}
		revised := `{"credentials":{"descriptors":[
			{"logical_id":"demo/shared","field":"value","env":"DEMO_TOKEN","required":true},
			{"logical_id":"demo/new","field":"value","env":"NEW_TOKEN","required":true}
		]}}`
		if err := os.WriteFile(path, []byte(revised), 0o600); err != nil {
			t.Fatal(err)
		}
		detail, err = fetchResourceDetail(ctx, db, resource)
		if err != nil || len(detail.Secrets) != 2 || detail.Secrets[1].SecretKey != "NEW_TOKEN" {
			t.Fatalf("resource detail did not seed the new declaration: %+v, %v", detail, err)
		}
		if _, err := uuid.Parse(detail.Secrets[1].ID); err != nil {
			t.Fatalf("new inventory row ID %q: %v", detail.Secrets[1].ID, err)
		}
		if detail, err = fetchResourceDetail(ctx, db, resource); err != nil || len(detail.Secrets) != 2 {
			t.Fatalf("resource detail retry changed the inventory: %+v, %v", detail, err)
		}
		again, err := fetchSingleSecretDetail(ctx, db, resource, "DEMO_TOKEN")
		if err != nil || again.ID != id || again.Classification != "user" || again.Required {
			t.Fatalf("seed retry changed persisted inventory %q: %+v, %v", id, again, err)
		}
	}
}
