package designfonts

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

func TestDefaultRegistryResolvesPinnedLocalFont(t *testing.T) {
	registry, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	for id, family := range map[string]string{"archivo": "Archivo", "andika": "Andika", "literata": "Literata"} {
		resolved, err := registry.Resolve(id)
		if err != nil {
			t.Fatal(err)
		}
		if resolved.Family != family || len(resolved.Bytes) == 0 {
			t.Fatalf("unexpected resolved font %s: family=%q bytes=%d", id, resolved.Family, len(resolved.Bytes))
		}
		if err := registry.VerifyEmbeddedFamily(id, family); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDefaultTypographyCatalogHasEveryList04Table(t *testing.T) {
	catalog, err := DefaultTypographyCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Tables) != 11 {
		t.Fatalf("expected 11 curated typography tables, got %d", len(catalog.Tables))
	}
	rows := 0
	for i, table := range catalog.Tables {
		wantID := "L04.T" + strconv.Itoa(i+1)
		if table.ID != wantID {
			t.Fatalf("table[%d] id = %q, want %q", i, table.ID, wantID)
		}
		rows += len(table.Rows)
	}
	if rows != 98 {
		t.Fatalf("expected 98 reference rows, got %d", rows)
	}
	if _, ok := catalog.Table("L04.T7"); !ok {
		t.Fatal("catalog omitted the reflex-font warning data")
	}
	if len(catalog.Shortlists) != 1 || catalog.Shortlists[0].ID != "L04.14" || !strings.Contains(catalog.Shortlists[0].LicenseStatus, "verify") {
		t.Fatalf("reference shortlist must defer bundling to the licensed registry: %+v", catalog.Shortlists)
	}
}

func TestResolveRejectsWrongSHA(t *testing.T) {
	registry := fixtureRegistry(t, func(font *Font) { font.SHA256 = strings.Repeat("0", 64) })
	_, err := registry.Resolve("fixture")
	requireDiagnostic(t, err, "design_fonts_sha256_mismatch")
}

func TestLoadRejectsMissingLicense(t *testing.T) {
	_, err := newFixtureRegistry(t, func(font *Font) { font.License = "" })
	requireDiagnostic(t, err, "design_fonts_license_missing")
}

func TestResolveRejectsUnknownID(t *testing.T) {
	registry := fixtureRegistry(t, nil)
	_, err := registry.Resolve("unknown")
	requireDiagnostic(t, err, "design_fonts_unknown_id")
}

func TestVerifyEmbeddedFamilyRejectsMismatch(t *testing.T) {
	registry := fixtureRegistry(t, nil)
	err := registry.VerifyEmbeddedFamily("fixture", "Substitute Sans")
	requireDiagnostic(t, err, "design_fonts_family_mismatch")
}

func fixtureRegistry(t *testing.T, mutate func(*Font)) *Registry {
	t.Helper()
	registry, err := newFixtureRegistry(t, mutate)
	if err != nil {
		t.Fatal(err)
	}
	return registry
}

func newFixtureRegistry(t *testing.T, mutate func(*Font)) (*Registry, error) {
	t.Helper()
	data := []byte("locally pinned fixture font")
	digest := sha256.Sum256(data)
	font := Font{
		ID: "fixture", Family: "Fixture Sans", Roles: []string{"body"},
		License: "OFL-1.1", LicenseFile: "fonts/fixture-OFL.txt", File: "fonts/fixture.ttf",
		SHA256: hex.EncodeToString(digest[:]),
		Source: Source{URL: "https://example.test/font", Revision: strings.Repeat("a", 40), File: "fixture.ttf"},
	}
	if mutate != nil {
		mutate(&font)
	}
	manifest, err := json.Marshal(Manifest{SchemaVersion: 1, Fonts: []Font{font}})
	if err != nil {
		t.Fatal(err)
	}
	local := fstest.MapFS{
		"fonts/manifest.json":   &fstest.MapFile{Data: manifest},
		"fonts/fixture.ttf":     &fstest.MapFile{Data: data},
		"fonts/fixture-OFL.txt": &fstest.MapFile{Data: []byte("fixture license")},
	}
	registry, err := Load(local, "fonts/manifest.json")
	return registry, err
}

func requireDiagnostic(t *testing.T, err error, diagnostic string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), diagnostic) {
		t.Fatalf("expected %s, got %v", diagnostic, err)
	}
}
