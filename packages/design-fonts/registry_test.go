package designfonts

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"
)

func TestDefaultRegistryResolvesPinnedLocalFont(t *testing.T) {
	registry, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := registry.Resolve("archivo")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Family != "Archivo" || len(resolved.Bytes) == 0 {
		t.Fatalf("unexpected resolved font: family=%q bytes=%d", resolved.Family, len(resolved.Bytes))
	}
	if err := registry.VerifyEmbeddedFamily("archivo", "Archivo"); err != nil {
		t.Fatal(err)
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
